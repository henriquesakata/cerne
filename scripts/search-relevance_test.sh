#!/bin/sh
# Tests for scripts/search-relevance.sh against an invented backend (F-0741).
#   sh scripts/search-relevance_test.sh
# The fake binaries answer from a table; the last block runs the real cerne,
# built here, which is the one that guards the clone's origin.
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
tab=$(printf '\t')

# Built while the fake rounds run.
command -v go >/dev/null && { (cd "$root" && go build -ldflags="-s -w" -o "$tmp/cerne" ./cmd/cerne) & }

# --- the invented backend: one commit, a clone whose origin is remote ---
python3 - "$tmp" <<'PY'
import json, os, subprocess, sys
tmp = sys.argv[1]
repo = f"{tmp}/cache/fix/repo"
os.makedirs(repo)
env = dict(os.environ, GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1",
           GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com", GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com",
           GIT_AUTHOR_DATE="2026-01-02T12:00:00Z", GIT_COMMITTER_DATE="2026-01-02T12:00:00Z")

def write(path, text):
    os.makedirs(os.path.dirname(f"{repo}/{path}"), exist_ok=True)
    open(f"{repo}/{path}", "w").write(text)

def git(*a):
    subprocess.run(["git", "-C", repo, *a], check=True, env=env, stdout=subprocess.DEVNULL)

def entity(kind, id, title, body, state="active", doc="", **extra):
    write(f"entities/{kind}/{id}.json", json.dumps({"id": id, "title": title, "state": state,
          "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z", **extra}))
    write(f"content/{kind}/{id}{doc}.md", f"# {title}\n\n{body}\n")

git("init", "-q", "-b", "main")
write("project.json", json.dumps({"name": "Fix", "modules": None}))
entity("notes", "N-0021", "Zebra crossing", "The zebra crossing needs a lamp.")
entity("notes", "N-0022", "Otter holt", "The otter holt floods in spring.")
entity("features", "F-0001", "Zebra feature", "Paint the zebra crossing.", state="done", doc="/spec")
entity("notes", "N-0023", "Badger sett old", "Badgers dig here.", state="superseded", superseded_by="N-0024")
entity("notes", "N-0024", "Badger sett", "The badger sett is by the oak.")
entity("notes", "N-0025", "Heron nest", "Gone.", state="superseded")
entity("decisions", "D-0001", "Owl box", "Gone too.", state="retired")
entity("features", "F-0002", "Mole run", "Not wanted.", state="rejected", doc="/spec")
entity("notes", "N-0026", "Loop one", "x", state="superseded", superseded_by="N-0027")
entity("notes", "N-0027", "Loop two", "x", state="superseded", superseded_by="N-0026")
git("add", "-A")
git("commit", "-qm", "seed")
git("remote", "add", "origin", "ssh://git@backend.invalid/fix.git")
PY
[ -d "$tmp/cache/fix/repo/.git" ] || { bad "the fixture was not built"; exit 1; }

# Any try to reach the remote leaves a mark.
mkdir -p "$tmp/path"
printf '#!/bin/sh\necho reached >>"%s/network"\nexit 1\n' "$tmp" >"$tmp/path/ssh"
chmod +x "$tmp/path/ssh"
snap() { (cd "$tmp/cache" && find . -type f -exec cksum {} + | sort -k3); }
run() { CERNE_SESSION=leak GIT_SSH_COMMAND="$tmp/path/ssh" PATH="$tmp/path:$PATH" bash "$here/search-relevance.sh" "$@"; }

# --- fake binaries: each answers from its own table ---
cat >"$tmp/fake.py" <<'PY'
import json, os, signal, sys
mode, args = sys.argv[1], sys.argv[2:]
here = os.path.dirname(os.path.abspath(__file__))
assert not [k for k in os.environ if k.startswith("CERNE_") and k != "CERNE_CACHE_DIR"], "the caller's environment leaked"
assert args[0] == "search" and "--json" in args
question = args[-1]
if question == "index":
    open(here + "/builds", "a").write(mode + "\n")
    open(os.environ["CERNE_CACHE_DIR"] + "/fix/index.db", "x").write(mode)  # refuses a leftover one
    print('{"current": [], "results": []}'); sys.exit()
assert open(os.environ["CERNE_CACHE_DIR"] + "/fix/index.db").read() == mode, "another binary's index"
if question == "fail":
    sys.exit("boom")
if question == "stop":  # the parent is the script: stop it while it waits for this answer
    os.kill(os.getppid(), signal.SIGTERM)
current, results = json.load(open(f"{here}/answers-{'a' if mode == 'old' else mode}.json")).get(question, [[], []])
out = {"current": [{"entity_id": i} for i in current], "results": [{"entity_id": i} for i in results]}
if mode == "old":
    del out["current"]
print(json.dumps(out))
PY
for m in a b old; do
  printf '#!/bin/sh\nexec python3 "%s" %s "$@"\n' "$tmp/fake.py" "$m" >"$tmp/bin-$m"
  chmod +x "$tmp/bin-$m"
done
# question: [the group in force, all results]
cat >"$tmp/answers-a.json" <<'JSON'
{"first in both": [["N-0021", "N-0022"], ["N-0021", "F-0001"]],
 "sixth in results": [["N-0022", "N-0021"], ["F-0001", "F-0001", "N-0026", "N-0027", "N-0023", "N-0025", "N-0022"]],
 "a card": [[], ["N-0021", "F-0001"]],
 "nowhere": [["N-0022"], ["N-0022"]]}
JSON

# F-0741 crit. 2: the group in force is measured on its own, and only over the
# questions that expect a kind it holds.
printf '# a comment\n\nfirst in both\tN-0021\nsixth in results\tN-0022\na card\tF-0001\nnowhere\tN-0021\n' >"$tmp/two-columns.tsv"
run "$tmp/two-columns.tsv" "$tmp/cache/fix" "$tmp/bin-a" >"$tmp/one" 2>"$tmp/one.err" || { bad "one binary: exit $?"; cat "$tmp/one.err"; }
has "first in both groups" "$tmp/one" "1${tab}1${tab}N-0021${tab}?${tab}first in both"
has "one position per group, entities not repeated" "$tmp/one" "1${tab}6${tab}N-0022${tab}?${tab}sixth in results"
has "absent from a group" "$tmp/one" "-${tab}2${tab}F-0001${tab}?${tab}a card"
has "absent from both" "$tmp/one" "-${tab}-${tab}N-0021${tab}?${tab}nowhere"
has "the group in force" "$tmp/one" "group in force: top 5 2/3, first 2/3 (questions that expect a note, decision, runbook, reference or research)"
has "all results" "$tmp/one" "all results: top 5 2/4, first 1/4 (every question with an expected entity)"
run "$tmp/two-columns.tsv" "$tmp/cache/fix" "$tmp/bin-old" >"$tmp/old" 2>&1 || bad "an old binary: exit $?"
has "an old binary has no group, not a zero" "$tmp/old" "group in force: not returned by this binary (older than F-0720)"
has "an old binary still has positions" "$tmp/old" "?${tab}1${tab}N-0021${tab}?${tab}first in both"

# F-0741 crit. 4, 6: the language column, and the questions the base cannot
# answer. Two-column lines still count, their language unknown.
cat >"$tmp/answers-a.json" <<'JSON'
{"one": [["N-0021"], ["N-0021"]], "um": [[], ["N-0021"]], "old": [["N-0022"], ["N-0022"]],
 "none en": [["N-0021", "N-0022"], ["N-0021"]], "nenhuma": [[], ["F-0001"]], "none": [["D-0001"], []]}
JSON
printf 'one\tN-0021\ten\num\tN-0021\tpt\nold\tN-0022\nnone en\t-\ten\nnenhuma\t-\tpt\nnone\t-\n' >"$tmp/lang.tsv"
run "$tmp/lang.tsv" "$tmp/cache/fix" "$tmp/bin-a" >"$tmp/lang" 2>"$tmp/lang.err" || { bad "languages: exit $?"; cat "$tmp/lang.err"; }
has "a row says its language" "$tmp/lang" "1${tab}1${tab}N-0021${tab}en${tab}one"
has "an unknown language" "$tmp/lang" "1${tab}1${tab}N-0022${tab}?${tab}old"
has "an unanswerable row" "$tmp/lang" "-${tab}-${tab}-${tab}pt${tab}nenhuma"
has "unanswerable questions do not count as misses" "$tmp/lang" "all results: top 5 3/3, first 3/3 (every question with an expected entity)"
has "english apart" "$tmp/lang" "  en: group in force: top 5 1/1, first 1/1; all results: top 5 1/1, first 1/1"
has "portuguese apart" "$tmp/lang" "  pt: group in force: top 5 0/1, first 0/1; all results: top 5 1/1, first 1/1"
has "two columns apart" "$tmp/lang" "  ?: group in force: top 5 1/1, first 1/1; all results: top 5 1/1, first 1/1"
has "false answers" "$tmp/lang" "unanswerable: the group in force showed something in 2/3 (? 1/1, en 1/1, pt 0/1)"
has "what each false answer showed" "$tmp/lang" "  none en: N-0021 N-0022"
run "$tmp/lang.tsv" "$tmp/cache/fix" "$tmp/bin-old" >"$tmp/old-lang" 2>&1 || bad "old binary, languages: exit $?"
has "an old binary cannot be judged on false answers" "$tmp/old-lang" "unanswerable: not measured, this binary does not return the group in force (3 questions)"

# F-0741 crit. 7: a replaced entity is followed, a withdrawn one with no
# successor is left out and counted. A done card stays.
cat >"$tmp/answers-a.json" <<'JSON'
{"replaced": [["N-0024"], ["N-0024"]], "gone note": [["N-0025"], ["N-0025"]], "gone decision": [[], []],
 "loop": [[], []], "no such": [[], []], "rejected card": [[], []], "done card": [[], ["F-0001"]]}
JSON
printf 'replaced\tN-0023\ten\ngone note\tN-0025\ten\ngone decision\tD-0001\ten\nloop\tN-0026\ten\nno such\tN-0099\ten\ndone card\tF-0001\ten\nrejected card\tF-0002\ten\n' >"$tmp/gone.tsv"
run "$tmp/gone.tsv" "$tmp/cache/fix" "$tmp/bin-a" >"$tmp/gone" 2>"$tmp/gone.err" || { bad "replaced entities: exit $?"; cat "$tmp/gone.err"; }
has "a replaced entity is followed" "$tmp/gone" "1${tab}1${tab}N-0023 → N-0024${tab}en${tab}replaced"
has "a done card counts" "$tmp/gone" "-${tab}1${tab}F-0001${tab}en${tab}done card"
has "withdrawn with no successor" "$tmp/gone" "left out: N-0025 is superseded with no successor: gone note"
has "a retired decision" "$tmp/gone" "left out: D-0001 is retired with no successor: gone decision"
has "a cycle ends" "$tmp/gone" "left out: N-0026 is replaced in a circle: loop"
has "an unknown id" "$tmp/gone" "left out: N-0099 is not in the backend: no such"
has "a rejected card" "$tmp/gone" "left out: F-0002 is rejected with no successor: rejected card"
has "how many were left out" "$tmp/gone" "questions left out of the count: 5"
has "totals skip them" "$tmp/gone" "all results: top 5 2/2, first 2/2 (every question with an expected entity)"

# F-0741 crit. 8: two binaries on the same copy, each with its own index, and
# what one gained and lost.
cat >"$tmp/answers-a.json" <<'JSON'
{"kept": [["N-0021"], ["N-0021"]], "won": [[], ["F-0001", "N-0026", "N-0027", "N-0023", "N-0025", "N-0022"]],
 "dropped": [["N-0021"], ["N-0021"]], "hushed": [["N-0021"], []], "woken": [[], []],
 "quiet": [[], []], "noisy": [["N-0021"], []]}
JSON
cat >"$tmp/answers-b.json" <<'JSON'
{"kept": [["N-0021"], ["N-0021"]], "won": [["N-0022"], ["N-0022"]],
 "dropped": [[], ["N-0021"]], "hushed": [[], []], "woken": [["N-0022"], []],
 "quiet": [[], []], "noisy": [["N-0021"], []]}
JSON
printf 'kept\tN-0021\ten\nwon\tN-0022\ten\ndropped\tN-0021\tpt\nhushed\t-\ten\nwoken\t-\tpt\nquiet\t-\ten\nnoisy\t-\tpt\n' >"$tmp/two.tsv"
: >"$tmp/builds"
run "$tmp/two.tsv" "$tmp/cache/fix" "$tmp/bin-a" "$tmp/bin-b" >"$tmp/two" 2>"$tmp/two.err" || { bad "two binaries: exit $?"; cat "$tmp/two.err"; }
grep -q '^A = .*/bin-a$' "$tmp/two" && grep -q '^B = .*/bin-b$' "$tmp/two" && ok "names the two binaries" || bad "no A and B"
[ "$(sort "$tmp/builds" | tr '\n' ' ')" = "a b " ] && ok "each binary builds its own index once" || { bad "index builds"; cat "$tmp/builds"; }
has "both positions in a row" "$tmp/two" "-/1${tab}6/1${tab}N-0022${tab}en${tab}won"
has "totals side by side" "$tmp/two" "group in force: A top 5 2/3, first 2/3  B top 5 2/3, first 2/3 (questions that expect a note, decision, runbook, reference or research)"
has "all results side by side" "$tmp/two" "all results: A top 5 2/3, first 2/3  B top 5 3/3, first 3/3 (every question with an expected entity)"
has "gained in the group" "$tmp/two" "  B gained in the group in force: N-0022 won (- → 1)"
has "lost in the group" "$tmp/two" "  B lost in the group in force: N-0021 dropped (1 → -)"
has "gained in all results" "$tmp/two" "  B gained in all results: N-0022 won (6 → 1)"
grep -q 'lost in all results' "$tmp/two" && bad "a loss that did not happen" || ok "no loss in all results"
has "false answers side by side" "$tmp/two" "unanswerable: the group in force showed something in A 2/4 (en 1/2, pt 1/2)  B 2/4 (en 0/2, pt 2/2)"
has "a false answer gone" "$tmp/two" "  B gained on the unanswerable: hushed"
has "a new false answer" "$tmp/two" "  B lost on the unanswerable: woken (N-0022)"
grep -qE 'on the unanswerable: (quiet|noisy)' "$tmp/two" && bad "an unchanged answer was reported as a change" || ok "an unanswerable question that did not change is no gain or loss"
run "$tmp/two.tsv" "$tmp/cache/fix" "$tmp/bin-a" "$tmp/bin-b" --jobs 1 2>/dev/null | cmp -s "$tmp/two" - && ok "the same round prints the same bytes" || bad "a second round differs"
run "$tmp/two.tsv" "$tmp/cache/fix" "$tmp/bin-old" "$tmp/bin-b" >"$tmp/mixed" 2>"$tmp/mixed.err" || { bad "old against new: exit $?"; cat "$tmp/mixed.err"; }
has "old against new" "$tmp/mixed" "group in force: A not returned by this binary (older than F-0720)  B top 5 2/3, first 2/3 (questions that expect a note, decision, runbook, reference or research)"
grep -q 'in the group in force:' "$tmp/mixed" && bad "an old binary was compared on the group" || ok "an old binary is not compared on the group"
run "$tmp/two.tsv" "$tmp/cache/fix" "$tmp/bin-a" --jobs 0 >"$tmp/out" 2>&1 && bad "0 jobs accepted" || ok "0 jobs is refused"

# F-0741 crit. 2: an id typed in lower case is the same entity on any disk.
cat >"$tmp/answers-a.json" <<'JSON'
{"lower": [["N-0021"], ["N-0021"]]}
JSON
printf 'lower\tn-0021\ten\n' >"$tmp/lower.tsv"
run "$tmp/lower.tsv" "$tmp/cache/fix" "$tmp/bin-a" >"$tmp/lower" 2>"$tmp/lower.err" || { bad "lower case: exit $?"; cat "$tmp/lower.err"; }
has "a lower-case id" "$tmp/lower" "1${tab}1${tab}N-0021${tab}en${tab}lower"

# F-0741 crit. 1: a line without a tab is named, not a traceback.
printf '# a comment\nlower\tN-0021\nno tab here\n' >"$tmp/broken.tsv"
run "$tmp/broken.tsv" "$tmp/cache/fix" "$tmp/bin-a" >"$tmp/broken" 2>&1 && bad "a line with no tab was accepted" || ok "a line with no tab is refused"
[ "$(cat "$tmp/broken")" = "$tmp/broken.tsv: line 3 has no tab: no tab here" ] && ok "names the line" || { bad "the message"; cat "$tmp/broken"; }

# F-0741 crit. 1: the copies are removed, whatever ends the round.
mkdir "$tmp/scratch"
clean() { # clean <name>
  ls -d "$tmp"/scratch/search-relevance-* >/dev/null 2>&1 && { bad "$1: copies left behind"; rm -rf "$tmp"/scratch/search-relevance-*; } || ok "$1: no copy left"
}
printf 'lower\tN-0021\n' >"$tmp/ok.tsv"
printf 'fail\tN-0021\n' >"$tmp/fail.tsv"
printf 'stop\tN-0021\n' >"$tmp/stop.tsv"
TMPDIR="$tmp/scratch" run "$tmp/ok.tsv" "$tmp/cache/fix" "$tmp/bin-a" >/dev/null 2>&1 || bad "a round in its own TMPDIR: exit $?"
clean "after a success"
TMPDIR="$tmp/scratch" run "$tmp/fail.tsv" "$tmp/cache/fix" "$tmp/bin-a" >"$tmp/failed" 2>&1 && bad "a failing binary exits 0" || ok "a failing binary fails the round"
grep -q "A failed on 'fail': boom" "$tmp/failed" && ok "names the binary and the question" || { bad "the failure message"; cat "$tmp/failed"; }
clean "after a binary failure"
TMPDIR="$tmp/scratch" run "$tmp/stop.tsv" "$tmp/cache/fix" "$tmp/bin-a" >/dev/null 2>&1
[ $? = 143 ] && ok "SIGTERM stops the round" || bad "SIGTERM did not stop the round"
clean "after SIGTERM"

# --- the real cerne ---
# F-0741 crit. 1, 9
printf 'zebra lamp\tN-0021\n' >"$tmp/real.tsv"
snap >"$tmp/before"
if command -v go >/dev/null; then
  wait
  run "$tmp/real.tsv" "$tmp/cache/fix" "$tmp/cerne" >"$tmp/real" 2>"$tmp/real.err" || { bad "the real cerne: exit $?"; cat "$tmp/real.err"; }
  has "the real cerne is measured" "$tmp/real" "1${tab}1${tab}N-0021${tab}?${tab}zebra lamp"
  grep -qE '^base: [0-9a-f]{12} 2026-01-02' "$tmp/real" && ok "says which base it measured" || bad "no base line"
  snap | cmp -s "$tmp/before" - && ok "the real cache is untouched" || bad "the real cache changed"
  [ ! -e "$tmp/network" ] && ok "the remote is never reached" || bad "the remote was reached"
else
  echo "skip the real cerne: no go"
fi

[ $fail = 0 ]
