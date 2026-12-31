#!/bin/sh
# Tests for scripts/note-relevance.sh against an invented backend (F-0715).
#   sh scripts/note-relevance_test.sh
# Fake binaries read the backend the script rebuilt for each card, so what they
# print shows what a card could see at its start. The last block runs the real
# cerne, built here, to pin the JSON the script reads.
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fail=1; }
has() { # has <name> <file> <exact line>
  grep -qxF -- "$3" "$2" && ok "$1" || { bad "$1: no line '$3'"; sed 's/^/     | /' "$2"; }
}

# Built while the fake rounds run.
command -v go >/dev/null && { (cd "$root" && go build -ldflags="-s -w" -o "$tmp/cerne" ./cmd/cerne) & }

# --- the invented backend: one commit per step, a day apart ---
python3 - "$tmp" <<'PY'
import json, os, subprocess, sys
tmp = sys.argv[1]
cache = f"{tmp}/cache/fix"
repo = f"{cache}/repo"
os.makedirs(repo)
env = dict(os.environ, GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1",
           GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com", GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com")
day = 0

def write(path, text):
    os.makedirs(os.path.dirname(f"{repo}/{path}"), exist_ok=True)
    open(f"{repo}/{path}", "w").write(text)

def git(*a):
    subprocess.run(["git", "-C", repo, *a], check=True, env=env, stdout=subprocess.DEVNULL)

def commit(msg):
    global day
    day += 1
    env["GIT_AUTHOR_DATE"] = env["GIT_COMMITTER_DATE"] = f"2026-01-{day:02d}T12:00:00Z"
    git("add", "-A")
    git("commit", "-qm", msg)

def event(kind, entity, **payload):
    path = f"{repo}/events/2026-01.ndjson"
    os.makedirs(os.path.dirname(path), exist_ok=True)
    line = {"id": f"e{os.path.getsize(path) if os.path.exists(path) else 0}", "at": f"2026-01-{day + 1:02d}T12:00:00Z",
            "entity_id": entity, "type": kind, "payload": payload or None}
    open(path, "a").write(json.dumps(line) + "\n")

STAMP = {"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z"}

def note(n, state="active", informs=(), components=("store",)):
    n += 20  # the ids under N-0010 are what every fixture mints
    write(f"entities/notes/N-{n:04d}.json", json.dumps({"id": f"N-{n:04d}", "title": f"Note {n}", "state": state,
          "informs": list(informs), "components": list(components), **STAMP}))
    write(f"content/notes/N-{n:04d}.md", f"# Note {n}\n\nBody of note {n}.\n")

def card(id, state, components=("store",)):
    write(f"entities/features/{id}.json", json.dumps({"id": id, "title": f"Card {id}", "state": state, "components": list(components), **STAMP}))

def doc(id, name, text):
    write(f"content/features/{id}/{name}.md", f"---\ncerne_id: {id}\n---\n\n{text}\n")

def start(id):
    card(id, "in_development"); event("feature.started", id); commit(f"start {id}")

def deliver(id, result):
    card(id, "done"); doc(id, "result", result); event("feature.completed", id); commit(f"complete {id}")

git("init", "-q", "-b", "main")
write("project.json", json.dumps({"name": "Fix", "modules": None}))
for n in (1, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12):
    note(n)
for id in ("F-0001", "F-0002", "F-0003", "B-0004", "F-0005"):
    card(id, "approved"); doc(id, "spec", "# Spec\n\n## Problem\n\nx\n"); doc(id, "plan", "# Plan\n\nSee [[n-0023]].\n")
note(9, informs=["F-0005"])
note(-19, components=("other",)); note(-18, components=("other",))
commit("seed")
note(4, state="obsolete"); commit("retire N-0024")
start("F-0001")
note(2); commit("N-0022 is born after the start")
doc("F-0001", "plan", "# Plan\n\nSee [[N-0023]] and, since the work began, [[N-0021]].")
start("F-0001")  # again, after a revert: the first start is the one that counts
event("feature.note_feedback", "F-0001", helped="N-0028", noise="N-0021")
event("feature.note_feedback", "F-0001", helped="N-0027,N-0022", noise="")
deliver("F-0001", "## Result\n\nUsed N-0021 and [[N-0025]], N-0021 again; N-0022, N-0023 and N-0024 too.\n"
        "Ran `cerne show N-0029`; the fixture's N-0001 and N-0002 are examples.\n\n```\nN-0031 created\n```\n\n| N-0032 | a listed note |\n\n<!-- N-0030 -->\n\n"
        "## Custo\n\nN-0006 in a stamp.\n\n## Entrega\n\nPR.")
note(5, informs=["F-0001"]); commit("link N-0025 to the delivered card")
start("F-0002"); deliver("F-0002", "## Result\n\nNo note here.")
deliver("F-0003", "## Result\n\nDelivered with no start: N-0021.")
start("B-0004"); deliver("B-0004", "## Result\n\nUsed N-0031.")
start("F-0005"); deliver("F-0005", "## Result\n\nUsed N-0029 and N-0032.")
start("F-0007")  # never delivered
start("F-0006"); note(7, state="obsolete"); deliver("F-0006", "## Result\n\nBorn already started: N-0021.")
# After the cut-off date: another edit of a result, and another card.
doc("F-0005", "result", "## Result\n\nUsed N-0029 and N-0032; then N-0021, later [[N-0002]].")
event("feature.note_feedback", "F-0005", helped="N-0031", noise=""); commit("late edit")
write("content/features/F-0002/result.md", "Used N-0021."); commit("late edit 2")
# The delivery log: F-0001 starts on the 3rd, so only the first line is its own.
open(f"{cache}/notedelivery.ndjson", "w").write('{"ts":"2026-01-02T08:00:00.123456789Z","note":"N-0021"}\n'
                                                '{"ts":"2026-01-04T08:00:00Z","note":"N-0025"}\n{"note":"N-0027"}\nnot json\n')
PY
[ -d "$tmp/cache/fix/repo/.git" ] || { bad "the fixture was not built"; exit 1; }

# --- fake binaries: the notes of the rebuilt backend, linked ones in ring a ---
cat >"$tmp/fake.py" <<'PY'
import glob, json, os, sys, time
mode, args = sys.argv[1], sys.argv[2:]
assert not [k for k in os.environ if k.startswith("CERNE_") and k != "CERNE_CACHE_DIR"], "the caller's environment leaked"
repo = os.environ["CERNE_CACHE_DIR"] + "/fix/repo"
if args[0] == "search":
    if mode == "noindex":
        print("no index", file=sys.stderr); sys.exit(4)
    open(os.environ["CERNE_CACHE_DIR"] + "/fix/index.db", "x").write("index of b" if mode == "b" else "index")  # refuses a leftover one
    open(os.path.dirname(os.path.abspath(__file__)) + "/builds", "a").write(mode + "\n")
    sys.exit()
assert args[0] == "context" and "--json" in args
assert open(os.environ["CERNE_CACHE_DIR"] + "/fix/index.db").read() == ("index of b" if mode == "b" else "index"), "another binary's index"
log = os.environ["CERNE_CACHE_DIR"] + "/fix/notedelivery.ndjson"
seen = open(log).read() if os.path.exists(log) else ""
assert "delivered" not in seen, "another binary's delivery log"
id = args[1]
if id == "B-0004" and mode != "steady":
    print("boom in " + os.getcwd(), file=sys.stderr); sys.exit(3)
open(os.environ["CERNE_CACHE_DIR"] + "/fix/notedelivery.ndjson", "a").write("delivered\n")
if mode == "slow":
    open(os.path.join(os.environ["CERNE_CACHE_DIR"], "fix", "started"), "w").close(); time.sleep(3); sys.exit(1)
if mode == "odd":
    print("[]"); sys.exit()
card = json.load(open(f"{repo}/entities/features/{id}.json"))
notes = [json.load(open(f)) for f in sorted(glob.glob(f"{repo}/entities/notes/*.json"))]
notes = [n for n in notes if n["state"] == "active" and n["id"] > "N-0010"]
if mode == "b":  # another order; N-0032 gained, N-0021 lost
    notes = [n for n in reversed(notes) if n["id"] != "N-0021"]
else:
    notes = [n for n in notes if n["id"] != "N-0032"]
if mode == "log":  # the notes of the delivery log it can see
    notes = [n for n in notes if f'"{n["id"]}"' in seen]
items = [{"id": "D-0001", "kind": "decision", "ring": "a"}]
items += [{"id": n["id"], "kind": "note", "ring": "a"} for n in notes if id in n["informs"]]
items += [{"id": n["id"], "kind": "note", "ring": "c"} for n in notes if id not in n["informs"]]
covered = []
if mode == "covered" and os.path.exists("sub/guard.sh"):  # N-0021 and N-0032, by the marked file and the check
    covered = [os.path.basename(f)[:-5] for f in glob.glob(f"{repo}/entities/rule-checks/*.json")]
    items = [i for i in items if i["id"] not in covered]
print(json.dumps({"id": card["id"], "items": items, "covered": covered}))
PY
for m in a b steady odd slow noindex log covered; do
  printf '#!/bin/sh\nexec python3 "%s" %s "$@"\n' "$tmp/fake.py" "$m" >"$tmp/bin-$m"
  chmod +x "$tmp/bin-$m"
done
snap() { (cd "$tmp/cache" && find . -type f -exec cksum {} + | sort -k3); }
run() { CERNE_SESSION=leak bash "$here/note-relevance.sh" "$@"; }
until=2026-01-17

snap >"$tmp/before"
run "$tmp/cache/fix" "$tmp/bin-a" --until $until >"$tmp/one" 2>"$tmp/one.err" || { bad "one binary: exit $?"; cat "$tmp/one.err"; }

# F-0715 crit. 1: N-0022 (born later), N-0023 (in the plan), N-0024 (retired),
# N-0026 (cost section), N-0028 (an older feedback) and N-0030 (a comment) are
# not expected, though a later plan cites N-0021 and N-0027 is retired later;
# F-0002, F-0003 and F-0007 are no case.
# B-0153: an id in code, in a table row or minted by a fixture is an example:
# N-0029, N-0031, N-0032, N-0001 and N-0002 are not expected of F-0001. A low id
# counts as a wikilink (N-0002, in the late edit of F-0005).
# F-0715 crit. 3: position among the notes, "-" for a missing one, and the ring.
# F-0715 crit. 2: N-0025, linked to the card after the delivery, is in ring c.
has "expected notes and positions" "$tmp/one" "F-0001  N-0021 1c  N-0025 3c  N-0027 5c"
has "a linked note and a missing one" "$tmp/one" "F-0005  N-0029 1a  N-0032 - unknown"
grep -qE '^(F-0002|F-0003|F-0007) ' "$tmp/one" && bad "a card that is no case was measured" || ok "only started and delivered cards with expected notes"
has "top 3" "$tmp/one" "expected notes in the top 3: 3/5 (60.0%)"
has "top 5" "$tmp/one" "expected notes in the top 5: 4/5 (80.0%)"
has "top 10" "$tmp/one" "expected notes in the top 10: 4/5 (80.0%)"
has "whole package" "$tmp/one" "expected notes in the package: 4/5 (80.0%)"
# F-0001 sees 9 notes (12 seeded less N-0022, N-0024 and N-0032), F-0005 10.
has "notes per card" "$tmp/one" "notes delivered per card: 9.5"
has "by ring" "$tmp/one" "expected notes by ring: a 1, c 3, missing 1"

# F-0715 crit. 5
has "cut-off and cases" "$tmp/one" "until 2026-01-17 (UTC): 2 cases measured, 2 left out"
run "$tmp/cache/fix" "$tmp/bin-a" --until $until --jobs 1 >"$tmp/again" 2>/dev/null
cmp -s "$tmp/one" "$tmp/again" && ok "the same round prints the same bytes" || bad "a second round differs"
run "$tmp/cache/fix" "$tmp/bin-a" --until 2026-01-31 2>/dev/null | grep -q '^F-0005  N-0002 - unknown  N-0021 2c  N-0029 1a  N-0031 10c  N-0032 - unknown$' \
  && ok "a later cut-off reads the later result and feedback" || bad "a later cut-off does not read the later result"
run "$tmp/cache/fix" "$tmp/bin-a" >"$tmp/out" 2>&1 && bad "no --until was accepted" || ok "--until is required"
run "$tmp/cache/fix" "$tmp/bin-a" --until yesterday >"$tmp/out" 2>&1 && bad "a bad date was accepted" || ok "a bad date is refused"

# A sample is always the same cards, so its command repeats its figures.
run "$tmp/cache/fix" "$tmp/bin-steady" --until $until --sample 2 >"$tmp/sample" 2>/dev/null
has "a sample says its size" "$tmp/sample" "sample: 2 of 3 cases (the same ones for the same --sample)"
[ "$(grep -cE '^[BF]-[0-9]+  ' "$tmp/sample")" = 2 ] && ok "a sample measures that many cards" || bad "a sample of 2 measured another number"
run "$tmp/cache/fix" "$tmp/bin-steady" --until $until --sample 2 --jobs 1 2>/dev/null | cmp -s "$tmp/sample" - && ok "the same sample prints the same bytes" || bad "a second sample differs"
run "$tmp/cache/fix" "$tmp/bin-steady" --until $until --sample 9 2>/dev/null | grep -q '^sample' && bad "a sample larger than the cases" || ok "a sample larger than the cases is the whole round"
run "$tmp/cache/fix" "$tmp/bin-a" --until $until --sample 0 >"$tmp/out" 2>&1 && bad "a sample of 0 was accepted" || ok "a sample of 0 is refused"

# Stopped halfway: nothing is left behind.
mkdir -p "$tmp/term"
TMPDIR="$tmp/term" bash "$here/note-relevance.sh" "$tmp/cache/fix" "$tmp/bin-slow" --until $until >/dev/null 2>&1 &
slow=$!
i=0; until ls -d "$tmp"/term/*/[0-9]*/cache/fix/started >/dev/null 2>&1 || [ $i = 100 ]; do sleep 0.1; i=$((i + 1)); done
[ $i = 100 ] && bad "the slow round never started"
kill $slow; wait $slow && bad "a stopped round exits 0"
[ -z "$(ls -A "$tmp/term")" ] && ok "a stopped round leaves no copy behind" || bad "a stopped round left its copies"

# F-0715 crit. 7: named with the reason, counted apart, and the rest goes on.
has "a failing binary leaves the card out" "$tmp/one" "left out: B-0004: A failed: boom in <tmp>/proj"
run "$tmp/cache/fix" "$tmp/bin-odd" --until $until >"$tmp/odd" 2>/dev/null
has "an answer in another shape leaves the card out" "$tmp/odd" "left out: F-0001: A failed: unexpected answer (TypeError)"
has "a card the start commit does not hold" "$tmp/one" "left out: F-0006: the backend did not hold the card before its start"

# F-0715 crit. 4: the same cases, totals side by side, gains and losses per cut.
run "$tmp/cache/fix" "$tmp/bin-a" "$tmp/bin-b" --until $until >"$tmp/two" 2>/dev/null || bad "two binaries: exit $?"
has "both positions" "$tmp/two" "F-0001  N-0021 1c/- unknown  N-0025 3c/8c  N-0027 5c/6c"
has "totals side by side" "$tmp/two" "expected notes in the top 3: A 3/5 (60.0%)  B 2/5 (40.0%) diff -20.0 [-66.7, +50.0]"
has "a gain and a loss in the same total" "$tmp/two" "expected notes in the package: A 4/5 (80.0%)  B 4/5 (80.0%) diff +0.0 [-33.3, +50.0]"
has "how many packages changed" "$tmp/two" "B kept the same notes in the same order in 0 of 2 cards; notes in 2, out 2; changed: F-0001 F-0005"
run "$tmp/cache/fix" "$tmp/bin-a" "$tmp/bin-a" --until $until 2>/dev/null | grep -qx 'B kept the same notes in the same order in 2 of 2 cards' && ok "a binary against itself changes no package" || bad "a binary against itself"
has "gained" "$tmp/two" "  B gained: F-0005 N-0032 (2c)"
has "lost" "$tmp/two" "  B lost: F-0001 N-0021 (1c)"
# One round takes several binaries, each against the first, and binaries that
# build the same index share it: 3 cards and the check on one of them (B-0004
# fails in bin-a, before bin-b builds).
: >"$tmp/builds"
run "$tmp/cache/fix" "$tmp/bin-steady" "$tmp/bin-b" "$tmp/bin-a" --until $until >"$tmp/three" 2>/dev/null || bad "three binaries: exit $?"
has "each binary against the first" "$tmp/three" "expected notes in the top 3: A 3/5 (60.0%)  B 2/5 (40.0%) diff -20.0 [-66.7, +50.0]  C 3/5 (60.0%) diff +0.0 [+0.0, +0.0]"
[ "$(sort "$tmp/builds" | uniq -c | tr -s ' \n' ' ')" = " 1 a 3 b 4 steady " ] && ok "equal indexes are built once, another one apart" || { bad "index builds"; sort "$tmp/builds" | uniq -c; }
grep -q 'bin-a (same index as A)$' "$tmp/three" && grep -q 'bin-b$' "$tmp/three" && ok "says which index is shared" || bad "does not say which index is shared"
# F-0715 crit. 7: a binary that cannot build its index is named, card by card.
run "$tmp/cache/fix" "$tmp/bin-a" "$tmp/bin-noindex" --until $until >"$tmp/noindex" 2>/dev/null && bad "a round with no case exits 0"
has "a binary with no index" "$tmp/noindex" "left out: F-0001: B failed: no index"
# F-0715 crit. 7: the card that fails in one leaves both.
run "$tmp/cache/fix" "$tmp/bin-steady" --until $until 2>/dev/null | grep -q '^B-0004 ' && ok "the steady binary measures B-0004" || bad "steady lost B-0004"
run "$tmp/cache/fix" "$tmp/bin-steady" "$tmp/bin-b" --until $until >"$tmp/mixed" 2>/dev/null
grep -q '^B-0004 ' "$tmp/mixed" && bad "a card that failed in B was measured" || ok "a card that fails in one leaves both"
has "names the side that failed" "$tmp/mixed" "left out: B-0004: B failed: boom in <tmp>/proj"

# F-0743 crit. 8, 9: each card sees the delivery log as it was at its start,
# --since keeps the later starts, and the notes delivered are counted by ring.
run "$tmp/cache/fix" "$tmp/bin-log" --until $until >"$tmp/log" 2>/dev/null
has "a card sees only the log before its start" "$tmp/log" "F-0001  N-0021 1c  N-0025 - unknown  N-0027 - unknown"
has "a later card sees more of it" "$tmp/log" "F-0005  N-0029 - unknown  N-0032 - unknown"
has "the log is named" "$tmp/log" "each card sees the delivery log lines dated before its start"
has "notes by ring" "$tmp/log" "notes delivered by ring: c 3"
run "$tmp/cache/fix" "$tmp/bin-a" "$tmp/bin-steady" --until $until >"$tmp/rings" 2>/dev/null
grep -qE '^B notes delivered by ring: a [0-9]+, c [0-9]+$' "$tmp/rings" && ok "notes by ring, per binary" || bad "no notes by ring per binary"
run "$tmp/cache/fix" "$tmp/bin-a" --until $until --since 2026-01-04 >"$tmp/since" 2>/dev/null
grep -q '^F-0001 ' "$tmp/since" && bad "--since measured an earlier start" || ok "--since drops the earlier starts"
has "--since keeps the later ones" "$tmp/since" "since 2026-01-04: only the cards started from then"
grep -q '^F-0005 ' "$tmp/since" && ok "--since measures the later start" || bad "--since lost F-0005"
# F-0743 crit. 9: --since also takes an instant; F-0001 starts on the 3rd at 12:00.
run "$tmp/cache/fix" "$tmp/bin-a" --until $until --since 2026-01-03T12:00:00Z 2>/dev/null | grep -q '^F-0001 ' && ok "--since keeps a start at the instant" || bad "--since lost the start at the instant"
run "$tmp/cache/fix" "$tmp/bin-a" --until $until --since 2026-01-03T12:00:01Z >"$tmp/instant" 2>/dev/null
grep -q '^F-0001 ' "$tmp/instant" && bad "--since measured a start before the instant" || ok "--since drops a start before the instant"
has "the instant is named" "$tmp/instant" "since 2026-01-03T12:00:01Z: only the cards started from then"
run "$tmp/cache/fix" "$tmp/bin-a" --until $until --since 2026-01-03 2>/dev/null | grep -q '^F-0001 ' && ok "--since a day keeps the whole day" || bad "--since lost a start of its day"
run "$tmp/cache/fix" "$tmp/bin-a" --until $until --since 2026-01-03T12:00:00 >"$tmp/out" 2>&1 && bad "an instant with no offset was accepted" || ok "an instant with no offset is refused"
mv "$tmp/cache/fix/notedelivery.ndjson" "$tmp/log.kept"
run "$tmp/cache/fix" "$tmp/bin-a" --until $until >"$tmp/nolog" 2>/dev/null
has "no log is said" "$tmp/nolog" "no delivery log in the cache: measured without one"
mv "$tmp/log.kept" "$tmp/cache/fix/notedelivery.ndjson"

# F-0754 crit. 14: a note the package leaves out because a check enforces it is
# counted apart. The marked files of the folder the round runs from, and the
# checks recorded until the cut-off, reach every card.
cp -R "$tmp/cache" "$tmp/cache4"
mkdir -p "$tmp/code/sub"
echo "# cerne:enforces N-0021" >"$tmp/code/sub/guard.sh"
(
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t \
    GIT_COMMITTER_EMAIL=t@example.com GIT_AUTHOR_DATE=2026-01-30T12:00:00Z GIT_COMMITTER_DATE=2026-01-30T12:00:00Z
  git -C "$tmp/code" init -q && git -C "$tmp/code" add .
  printf '#!/bin/sh\necho >"%s/asked"\n' "$tmp" >"$tmp/watcher" && chmod +x "$tmp/watcher"
  git -C "$tmp/code" config core.fsmonitor "$tmp/watcher"
  mkdir -p "$tmp/cache4/fix/repo/entities/rule-checks"
  echo '{}' >"$tmp/cache4/fix/repo/entities/rule-checks/N-0021.json"
  git -C "$tmp/cache4/fix/repo" add -A && git -C "$tmp/cache4/fix/repo" commit -qm "check N-0021"
)
(cd "$tmp/code" && run "$tmp/cache4/fix" "$tmp/bin-a" "$tmp/bin-covered" --until 2026-01-31) >"$tmp/covered" 2>/dev/null || bad "covered: exit $?"
[ -e "$tmp/asked" ] && bad "git asked its file watcher, which can hang (B-0194)" || ok "git does not ask its file watcher"
has "a covered note is named" "$tmp/covered" "covered by a check, out of the count: F-0001 N-0021"
has "and is no miss" "$tmp/covered" "F-0001  N-0025 3c/2c  N-0027 5c/4c"
grep -q '^covered by a check' "$tmp/one" && bad "a round with no mark covers a note" || ok "with no mark nothing is covered"

# --- F-0747: a second backend, one card per rule of the answer key ---
python3 - "$tmp" <<'PY2'
import json, os, subprocess, sys
cache = f"{sys.argv[1]}/cache2/fix"
repo = f"{cache}/repo"
os.makedirs(repo)
day = 0
def write(path, text):
    os.makedirs(os.path.dirname(f"{repo}/{path}"), exist_ok=True)
    open(f"{repo}/{path}", "w").write(text)
def git(*a):
    at = f"2026-01-{day:02d}T12:00:00Z"
    subprocess.run(["git", "-C", repo, *a], check=True, stdout=subprocess.DEVNULL, env=dict(os.environ, GIT_CONFIG_GLOBAL="/dev/null",
        GIT_CONFIG_NOSYSTEM="1", GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com", GIT_COMMITTER_NAME="t",
        GIT_COMMITTER_EMAIL="t@example.com", GIT_AUTHOR_DATE=at, GIT_COMMITTER_DATE=at))
def commit(msg):
    global day
    day += 1
    git("add", "-A"); git("commit", "-qm", msg)
def event(kind, entity, **payload):
    os.makedirs(f"{repo}/events", exist_ok=True)
    with open(f"{repo}/events/2026-01.ndjson", "a") as f:
        f.write(json.dumps({"id": f"e{f.tell()}", "at": f"2026-01-{day + 1:02d}T12:00:00Z", "entity_id": entity, "type": kind, "payload": payload or None}) + "\n")
def note(id, state="active", informs=(), **more):
    write(f"entities/notes/{id}.json", json.dumps({"id": id, "title": id, "state": state, "informs": list(informs), **more, "components": ["store"],
          "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z"}))
def card(id, state):
    write(f"entities/features/{id}.json", json.dumps({"id": id, "title": id, "state": state, "components": ["store"],
          "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z"}))
def start(id):
    card(id, "in_development"); event("feature.started", id); commit(f"start {id}")
def deliver(id, result):
    card(id, "done"); write(f"content/features/{id}/result.md", result); event("feature.completed", id); commit(f"complete {id}")
git("init", "-q", "-b", "main")
write("project.json", json.dumps({"name": "Fix", "modules": None}))
for n in (*range(21, 32), 33, 40, 41, 42, 43):  # N-0032 is what the fake binary never delivers
    note(f"N-{n:04d}")
note("N-0032")
write("entities/works/W-0001.json", json.dumps({"id": "W-0001", "refs": ["F-0002", "D-0001"]}))
write("entities/works/W-0002.json", json.dumps({"id": "W-0002", "refs": ["F-0006"]}))
for n in range(1, 8):
    card(f"F-{n:04d}", "approved"); write(f"content/features/F-{n:04d}/spec.md", "# Spec\n")
write("content/features/F-0005/spec.md", "# Spec\n\nSee [[N-0033]].\n")
commit("seed")  # day 1
start("F-0001")  # day 2
event("feature.note_feedback", "F-0001", helped="N-0029,N-0040")
note("N-0051", informs=["F-0001"])
note("N-0031", "superseded", superseded_by="N-0051", reason="a new rule")
for n in ("N-0040", "N-0043"):
    note(n, "obsolete", reason="F-0001 dropped it")
note("N-0042", "superseded", superseded_by="N-0052", reason="F-0009 changed the rule")  # another card's doing
deliver("F-0001", "## Aceita\u00e7\u00e3o\n\nFollowed N-0021. The judge said \"keeps N-0022 whole\" and \u201cN-0023 too\u201d.\n"
        "Four of them, N-0024 (28), N-0025 (14), [[N-0026]] and N-0029 (8), are general. Also N-0041 and N-0042.\n\nN-0043 is gone.\n\n"
        "## Gauntlet (round 1)\n\nThree samples a side (N-0027), by the recipe of [[N-0028]]; in N-0030 the button waits for a person.\n"
        "Notes that are a route (N-0024, N-0025 e N-0026). Replaced N-0031.\n\n## Entrega\n\nIt dropped N-0031 and N-0040.\n")  # day 3
start("F-0002"); deliver("F-0002", "Used N-0032 and N-0030.")  # days 4, 5
start("F-0003"); deliver("F-0003", "Used N-0032.")  # 6, 7
start("F-0004"); deliver("F-0004", "No note.")  # 8, 9
start("F-0005"); deliver("F-0005", "No note.")  # 10, 11
start("F-0006"); note("N-0050"); event("work.done", "W-0002"); deliver("F-0006", "Used N-0032.")  # 12, 13
start("F-0007"); deliver("F-0007", "No note.")  # 14, 15
event("feature.learnings_triaged", "F-0004", reason="N-0021 went to the code", covered_by="N-0032,N-0030")
event("feature.learnings_triaged", "F-0005", reason="o rank j\u00e1 est\u00e1 na N-0033; a N-0021 n\u00e3o serve; the rest is already in N-0032. Virou N-0022")
event("feature.learnings_triaged", "F-0006", reason="o dur\u00e1vel j\u00e1 virou a N-0050")
event("feature.learnings_triaged", "F-0007", reason="nothing durable, N-0021 aside")
commit("triage")  # 16
def line(**o): return json.dumps(o) + "\n"
with open(f"{cache}/costbind.ndjson", "w") as f:
    f.write(line(session_id="s2", entity_id="W-0001", ts="2026-01-04T12:30:00.123456Z") + "torn\n"
            + line(session_id="s2", entity_id="F-0009", ts="2026-01-04T18:00:00Z")
            + line(session_id="s3", entity_id="F-0003", ts="2026-01-07T18:00:00Z")
            + line(session_id="s7", entity_id="W-0002", ts="2026-01-13T11:00:00Z")
            + line(session_id="s4", entity_id="F-0004", ts="2026-01-08T13:30:00Z")
            + line(session_id="s4", agent_id="a1", entity_id="F-0009", ts="2026-01-08T13:31:00Z")
            + line(session_id="s6", entity_id="F-0006", ts="2026-01-12T12:30:00Z"))
def told(ts, note, session, channel="bash"): return line(ts=ts, note=note, channel=channel, target="go test", session=session)
with open(f"{cache}/notedelivery.ndjson", "w") as f:
    f.write(told("2026-01-01T09:00:00Z", "N-0021", "s0")
            + told("2026-01-04T13:00:00Z", "N-0032", "s2", "edit")
            + told("2026-01-08T13:00:00Z", "N-0032", "s4", "prompt")
            + told("2026-01-12T13:00:00Z", "N-0032", "s6", "use")
            + told("2026-01-12T13:00:00Z", "N-0032", "s6", "context")
            + told("2026-01-14T13:00:00Z", "N-0032", "s6")
            + told("2026-01-13T12:00:01Z", "N-0032", "s7"))
PY2
snap2() { (cd "$tmp/cache2" && find . -type f -exec cksum {} + | sort -k3); }
snap2 >"$tmp/before2"
run "$tmp/cache2/fix" "$tmp/bin-a" --until 2026-01-31 >"$tmp/key" 2>"$tmp/key.err" || { bad "the second backend: exit $?"; cat "$tmp/key.err"; }
# F-0747 crit. 1: out go the quotes, the lists of three notes or more, in the
# Gauntlet what is no source, and the note the card itself replaced (N-0031)
# or retired (N-0043), not the one another card replaced meanwhile (N-0042);
# F-0747 crit. 2: one marked as helped counts wherever it appears (N-0029 in a
# list, N-0040 replaced by the card).
grep -qE '^F-0001  N-0021 [0-9]+c  N-0027 [0-9]+c  N-0028 [0-9]+c  N-0029 [0-9]+c  N-0040 [0-9]+c  N-0041 [0-9]+c  N-0042 [0-9]+c$' "$tmp/key" \
  && ok "a note counts when cited as a source or marked as helped" || { bad "the answer key"; grep '^F-0001' "$tmp/key"; }
# F-0747 crit. 4: by command, file or prompt, in a session bound to the card
# (a work resolves to its one card) before it ended; reads and the package are
# no trigger; a card with no session of its own, or bound only after its end,
# is not known; before the first binding the next one takes the line (s4), and
# a work that closed takes none (s7).
grep -qE '^F-0002  N-0030 [0-9]+c  N-0032 - on time$' "$tmp/key" && ok "a note that came by a trigger is on time" || { bad "on time"; grep '^F-0002' "$tmp/key"; }
has "a card with no record is not known" "$tmp/key" "F-0003  N-0032 - unknown"
has "a delivery after the end is none" "$tmp/key" "F-0006  N-0032 -"
has "on time apart from the package" "$tmp/key" "missing from the package: 3; delivered on time by a command, file or prompt: 1; no record of the card: 1; not delivered: 1"
# F-0747 crit. 5, 6, 7: the id of the triage, or the note its old text says
# already covered it; one born in the card is no repeated learning.
grep -qE '^F-0004  N-0030 [0-9]+c  N-0032 - on time$' "$tmp/key" && ok "the ids of the triage" || { bad "ids of the triage"; grep '^F-0004' "$tmp/key"; }
grep -qE '^F-0005  N-0032 - unknown  N-0033 [0-9]+c$' "$tmp/key" && ok "the notes an old triage says already covered it" || { bad "old triage"; grep '^F-0005' "$tmp/key"; }
has "repeated learnings" "$tmp/key" "learnings a note already said: 4 in 2 cards; in the package 2, on time 1, no record of the card 1, never reached the agent 0"
grep -q '^F-0007 ' "$tmp/key" && bad "a triage that repeats no note was measured" || ok "a triage that repeats no note is no case"
# F-0747 crit. 8: the two counts apart, and what the first cannot see.
has "the limit of the first count" "$tmp/key" "The expected notes are the ones the agent cited or marked, so it already knew them: a note it never heard of shows only among the learnings a note already said."
has "the first count takes only expected notes" "$tmp/key" "expected notes in the package: 8/11 (72.7%)"
snap2 | cmp -s "$tmp/before2" - && ok "the second project is untouched" || bad "the second project changed"

# F-0748 crit. 13: --conditions carries the conditions and gists of the cut-off
# to the binaries after the first, and replays the commands of the transcripts.
run "$tmp/cache/fix" "$tmp/bin-a" --until $until --conditions >"$tmp/out" 2>&1 && bad "--conditions with one binary was accepted" || ok "--conditions takes two binaries"
if command -v go >/dev/null; then
  cp -R "$tmp/cache2" "$tmp/cache3"
  python3 - "$tmp" <<'PY3'
import json, os, subprocess, sys
tmp = sys.argv[1]
repo = f"{tmp}/cache3/fix/repo"
path = f"{repo}/entities/notes/N-0032.json"
note = json.load(open(path))
json.dump({**note, "when": ["bash:git tag"], "gist": "tag the merge commit"}, open(path, "w"))
rule = json.load(open(f"{repo}/entities/notes/N-0051.json"))  # what replaced N-0031 before the card
json.dump({**rule, "when": ["bash:git tag"]}, open(f"{repo}/entities/notes/N-0051.json", "w"))
env = dict(os.environ, GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1", GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com",
           GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com", GIT_AUTHOR_DATE="2026-01-30T12:00:00Z", GIT_COMMITTER_DATE="2026-01-30T12:00:00Z")
subprocess.run(["git", "-C", repo, "commit", "-qam", "conditions"], check=True, env=env)
os.makedirs(f"{tmp}/home/.claude/projects/-x")
with open(f"{tmp}/home/.claude/projects/-x/s2.jsonl", "w") as f:
    f.write(json.dumps({"type": "assistant", "timestamp": "2026-01-04T13:00:00Z", "cwd": "/x", "message": {"content": [
        {"type": "tool_use", "name": "Bash", "input": {"command": "git tag v1"}}]}}, separators=(",", ":")) + "\n")  # compact, as the harness writes it
PY3
  gocache=$(go env GOCACHE) gopath=$(go env GOPATH)
  (cd "$root" && HOME="$tmp/home" CLAUDE_CONFIG_DIR= GOCACHE=$gocache GOPATH=$gopath run "$tmp/cache3/fix" "$tmp/bin-a" "$tmp/bin-steady" --until 2026-01-31 --conditions) >"$tmp/cond" 2>"$tmp/cond.err" \
    || { bad "--conditions: exit $?"; cat "$tmp/cond.err"; }
  grep -q '^with the commands and edits of the 1 cards that have a transcript' "$tmp/cond" && ok "a card with no transcript stays out" || { bad "the cards of the replay"; cat "$tmp/cond"; }
  has "without its condition the note does not come" "$tmp/cond" "  A package or on time: 1/2, 0 of them only on time"
  grep -q '^  B package or on time: 2/2, 1 of them only on time; diff +1 notes$' "$tmp/cond" && ok "with it, the command brings the note" || bad "the replay of the second binary"
  grep -q '^  B notes a shared .* per card: 2.0$' "$tmp/cond" && ok "a note replaced before the card brings nothing" || { bad "a replaced note came"; grep '  B notes a shared' "$tmp/cond"; }
fi

# F-0715 crit. 6
snap >"$tmp/after"
cmp -s "$tmp/before" "$tmp/after" && ok "cache, backend and delivery log untouched" || bad "the measured project changed"

# The real binary: same backend, no network, no agent identity.
if command -v go >/dev/null; then
  wait
  run "$tmp/cache/fix" "$tmp/cerne" --until $until >"$tmp/real" 2>"$tmp/real.err" || { bad "the real cerne: exit $?"; cat "$tmp/real.err"; }
  # F-0715 crit. 2: a note linked later comes by the shared component only; the
  # plan's N-0023 opens ring a, ahead of N-0029, which informs the card.
  grep -qE '^F-0001  N-0021 [0-9]+c  N-0025 [0-9]+c  N-0027 [0-9]+c$' "$tmp/real" && grep -qE '^F-0005  N-0029 2a' "$tmp/real" \
    && ok "the real cerne is measured" || { bad "the real cerne"; cat "$tmp/real"; }
  snap | cmp -s "$tmp/before" - && ok "the real cerne leaves the project untouched" || bad "the real cerne changed the project"
else
  echo "skip the real cerne: no go"
fi

[ $fail = 0 ]
