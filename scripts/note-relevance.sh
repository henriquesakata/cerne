#!/usr/bin/env bash
# note-relevance.sh — measure whether `cerne context` delivers the notes a card
# needed (F-0715). Run it before and after a change in how notes are chosen.
# Offline and read-only: each delivered card is measured on a throwaway copy of
# the backend as it was right before the card started.
#
# usage: scripts/note-relevance.sh <cache-dir> [cerne-binary]... --until YYYY-MM-DD [--since YYYY-MM-DD|INSTANT] [--sample N] [--jobs N] [--conditions]
#   cache-dir      a cerne project cache (holds repo/), e.g. ~/Library/Caches/cerne/cerne
#   cerne-binary   defaults to `cerne` on PATH; with more than one, all are measured on
#                  the same cards and each is compared with the first
#   --until        cut-off, the whole day in UTC: later commits are ignored, so a round can be repeated
#   --since        only the cards started from then on: a day (from its first instant,
#                  UTC) or an RFC 3339 instant with its offset
#   --sample       measure only N cards, always the same ones for the same N: a quick
#                  answer whose command repeats its figures (default: every card)
#   --jobs         cards measured at once (default: half the cores); a card costs some 9 s
#                  of CPU for the search index, once for the binaries that build the same one,
#                  and 2 s per binary
#   --conditions   after a change of conditions (cerne note when): the binaries after the
#                  first see each note with the condition and the gist it has at the cut-off
#                  (the ones of the note that replaced it, when it was rewritten or merged),
#                  and the commands and edits of each card, from this machine's transcripts,
#                  are replayed on both, to count what a condition brings on time (F-0748).
#                  Optimistic when the conditions came from what these cards missed. Run it
#                  from a checkout of cerne: the replay is ./tools/notereplay
#
# The cache's notedelivery.ndjson, when there is one, is part of what a card
# could see: each card is measured with the lines dated before its start, so a
# binary that cuts by the log and the answers is measured cutting (F-0743).
# ponytail: the binary's 30-day window counts from the day the round runs, not
# from the card's start; a round run long after its cards no longer cuts by
# the context group. A clock the binary takes would fix it.
#
# The expected notes of a card are the ones its result cites (the cost section
# aside) plus the `helped` of its latest note feedback, when the note was active
# at the start and neither the spec nor the plan of that moment cites it. An id
# in code or in a table row is an example, and so is a plain id under N-0010,
# which every fixture mints: write [[N-0003]] for the real one (B-0153). So is
# one inside quotation marks or in a list of three notes or more; in the
# Gauntlet section only a source counts, an id in parentheses or as [[N-0098]].
# A note the card itself retired or replaced (the reason names the card, or the
# new note informs it) is not one it needed. `helped`
# counts wherever the id appears (F-0747). scripts/relevance/note-cases.tsv
# holds 25 cases two readers classified: after a change of these rules, compare
# the pairs of a full round with it.
#
# A missing note is marked "on time" when the log says a command, a file or a
# prompt brought it to a session bound to the card before the card ended, and
# "unknown" when this machine has no record of the card (F-0747).
#
# An expected note that a check of the current checkout enforces, and that a
# package therefore leaves out, is counted apart and not as a miss (F-0754): the
# marked files of the folder this runs from and the checks recorded until the
# cut-off are given to every card.
#
# The second count is the learnings a note already said: the notes the triage
# names (cerne feature learnings --skip F-NNNN --covered-by N-NNNN) or, in an
# older one, that its reason says "already" ("já") hold it, when they were
# active at the start.
#
# Prints, per card, the position of each expected note among the notes of the
# package and its ring ("-" when absent), then the totals, with the notes
# delivered by ring; a difference comes with
# its 95% interval (bootstrap over the cards). Progress goes to stderr.
set -euo pipefail
exec python3 -I - "$@" <<'PY'
import argparse, collections, datetime, hashlib, json, os, queue, random, re, shutil, signal, string, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor

CUTS = (3, 5, 10, None)
NAMES = string.ascii_uppercase
NOTE = re.compile(r"\bN-\d{4,}\b", re.I)

def moment(stamp):
    """An RFC 3339 time, to the second."""
    return datetime.datetime.fromisoformat(re.sub(r"\.\d+", "", stamp).replace("Z", "+00:00"))


def since(text):
    """A day or an RFC 3339 instant, as the instant it starts."""
    if "T" not in text:
        return datetime.datetime.combine(datetime.date.fromisoformat(text), datetime.time(), datetime.timezone.utc)
    at = moment(text)
    if at.tzinfo is None:
        raise ValueError(text)
    return at


ap = argparse.ArgumentParser(prog="scripts/note-relevance.sh")
ap.add_argument("cache", metavar="cache-dir")
ap.add_argument("bins", metavar="cerne-binary", nargs="*")
ap.add_argument("--until", required=True, metavar="YYYY-MM-DD", type=datetime.date.fromisoformat)
ap.add_argument("--since", metavar="YYYY-MM-DD|INSTANT", type=str)
ap.add_argument("--jobs", type=int, default=max(1, (os.cpu_count() or 2) // 2))
ap.add_argument("--conditions", action="store_true")
ap.add_argument("--sample", type=int, metavar="N")
args = ap.parse_intermixed_args()
try:
    start = since(args.since) if args.since else None
except ValueError:
    ap.error("--since takes a day (YYYY-MM-DD) or an RFC 3339 instant with its offset")
if args.sample is not None and args.sample < 1:
    ap.error("--sample takes 1 or more")
if len(args.bins) > 26:
    ap.error("at most 26 binaries")
bins = []
for b in args.bins or ["cerne"]:
    path = shutil.which(b)
    if not path:
        ap.error(f"no such binary: {b}")
    bins.append(os.path.abspath(path))
if args.conditions and len(bins) < 2:
    ap.error("--conditions compares two binaries or more")
source = os.path.abspath(os.path.join(args.cache, "repo"))
if not os.path.isdir(os.path.join(source, ".git")):
    ap.error(f"no backend clone at {source}")
project = os.path.basename(os.path.abspath(args.cache))

signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))  # so a stopped round still removes its copies
work = os.path.realpath(tempfile.mkdtemp(prefix="note-relevance-"))
# A clean environment: no agent identity, no user settings, no network.
env = {"PATH": os.environ["PATH"], "HOME": f"{work}/home", "TMPDIR": f"{work}/tmp", "LANG": "C.UTF-8",
       "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GIT_ALLOW_PROTOCOL": "file",
       "HTTP_PROXY": "http://127.0.0.1:9", "HTTPS_PROXY": "http://127.0.0.1:9"}


def ndjson(name):
    """The objects of one of the cache's logs that carry a time, torn lines aside."""
    try:
        with open(os.path.join(args.cache, name), errors="replace") as f:
            lines = f.readlines()
    except FileNotFoundError:
        return
    for line in lines:
        try:
            o = json.loads(line)
            yield moment(o["ts"]), o
        except (ValueError, KeyError, TypeError):
            continue


def delivery_log():
    """(time, line) per dated line of the source's delivery log, or None without one."""
    try:
        with open(os.path.join(args.cache, "notedelivery.ndjson"), errors="replace") as f:
            lines = f.readlines()
    except FileNotFoundError:
        return None
    out = []
    for line in lines:
        try:
            out.append((moment(json.loads(line)["ts"]), line))
        except (ValueError, KeyError, TypeError):
            continue  # a torn or undated line is none a card saw
    return out


def git(repo, *a):
    return subprocess.run(["git", "-C", repo, *a], env=env, check=True, capture_output=True, text=True, errors="replace").stdout


class Tree:
    """Reads files of any commit through one git process."""

    def __init__(self, repo):
        self.p = subprocess.Popen(["git", "-C", repo, "cat-file", "--batch"], env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE)

    def read(self, commit, path):
        self.p.stdin.write(f"{commit}:{path}\n".encode())
        self.p.stdin.flush()
        head = self.p.stdout.readline().split()
        if head[-1] == b"missing":
            return ""
        body = self.p.stdout.read(int(head[2]))
        self.p.stdout.read(1)
        return body.decode(errors="replace")

    def entity(self, commit, kind, id):
        return json.loads(self.read(commit, f"entities/{kind}/{id}.json") or "{}")


def clone(cache):
    """A copy of the backend whose origin is itself, so nothing is ever fetched."""
    repo = f"{cache}/{project}/repo"
    os.makedirs(os.path.dirname(repo))
    subprocess.run(["git", "clone", "-q", "--shared", "--no-checkout", source, repo], env=env, check=True)
    git(repo, "remote", "set-url", "origin", repo)
    return repo


CLOSES = {"work.done", "work.abandoned", "feature.completed", "feature.superseded", "feature.rejected", "feature.accepted", "feature.reverted"}


def history(repo, cut):
    """Per card: the commit and time of its first start and of its latest
    completion, its latest note feedback and its latest learnings triage; and
    when each card or work closed, which ends the bindings of its sessions."""
    starts, ends, helped, triaged, closes, commit = {}, {}, {}, {}, collections.defaultdict(list), ""
    log = subprocess.Popen(["git", "-C", repo, "log", "--reverse", "--first-parent", "-m", "-p", "-U0", "--no-color", "--no-ext-diff",
                            "--format=commit %H", cut, "--", "events"], env=env, stdout=subprocess.PIPE, text=True, errors="replace")
    for line in log.stdout:
        if line.startswith("commit "):
            commit = line.split()[1]
        elif line.startswith("+{"):
            try:
                ev = json.loads(line[1:])
            except ValueError:
                continue
            if ev.get("type") in CLOSES:
                closes[ev["entity_id"]].append(moment(ev["at"]))
            if ev.get("type") == "feature.started":
                starts.setdefault(ev["entity_id"], (commit, moment(ev["at"])))
            elif ev.get("type") == "feature.note_feedback":
                helped[ev["entity_id"]] = (ev.get("payload") or {}).get("helped", "")
            elif ev.get("type") == "feature.completed":
                ends[ev["entity_id"]] = (commit, moment(ev["at"]))
            elif ev.get("type") == "feature.learnings_triaged":
                triaged[ev["entity_id"]] = ev.get("payload") or {}
    if log.wait():
        sys.exit("git log failed on the backend's events")
    return starts, ends, helped, triaged, closes


def ids(text):
    return {n.upper() for n in NOTE.findall(text)}


ONE = r"(?:\[\[)?N-\d{4,}(?:\]\])?(?:\s*\(\d+[^()\n]{0,12}\))?"
LISTED = re.compile(ONE + r"(?:\s*(?:,\s*(?:e|and)\b|,|\be\b|\band\b)\s*(?:(?:a|the)\s+)?" + ONE + r"){2,}", re.I)


def cited(result):
    """The notes a result says it used: not its comments, its cost section, its
    quotes, its lists or its examples, and of its Gauntlet the sources only."""
    text = re.sub(r"<!--.*?-->", "", result, flags=re.S)
    text = re.sub(r"^## Custo[ \t]*$.*?(?=^## |\Z)", "", text, flags=re.S | re.M)
    text = re.sub(r"^[ \t]*(```+|~~~+).*?(?:^[ \t]*\1[ \t]*$|\Z)", "", text, flags=re.S | re.M)
    text = re.sub(r"(`+)(?!`)[^\n]*?(?<!`)\1(?!`)", "", text)
    text = re.sub(r"^[ \t]*\|.*$", "", text, flags=re.M)
    text = re.sub(r'"[^"\n]*"|“[^”\n]*”', "", text)
    text = LISTED.sub(lambda m: "" if len(ids(m[0])) > 2 else m[0], text)
    text = re.sub(r"^## Gauntlet\b[^\n]*$.*?(?=^## |\Z)",
                  lambda m: " ".join(re.findall(r"\([^()\n]*\)|\[\[N-\d{4,}\]\]", m[0], re.I)) + "\n", text, flags=re.S | re.M)
    # ponytail: every fixture and demo mints its notes from N-0001 on, so a plain
    # low id is taken for an example; a real one counts when written [[N-0003]].
    return {n for n in ids(text) if int(n[2:]) >= 10 or f"[[{n}" in text.upper()}


def repeated(triage):
    """The notes a learnings triage says already held it."""
    if triage.get("covered_by"):
        return ids(triage["covered_by"])
    # ponytail: the older triages say it in free text; a clause with "already"
    # (or "já") and a note counts, and the note's age drops the ones just born;
    # a clause that says "already" of something else counts its note too.
    return {n for clause in re.split(r"[;\n]|\.\s", triage.get("reason", "")) if re.search(r"\b(?:já|already)\b", clause, re.I)
            for n in ids(clause)}


def triggered(tree, cut, starts, ends, closes):
    """A function (card, note) -> "on time", "unknown" or "": whether a command,
    a file or a prompt brought the note to a session bound to the card, by the
    rule of internal/cost (Binder.EntityAtOrNext)."""
    told = sorted(((at, o) for at, o in ndjson("notedelivery.ndjson") if o.get("channel") in ("bash", "edit", "prompt") and o.get("session")), key=lambda x: x[0])
    binds, bound, works = collections.defaultdict(list), set(), {}
    for at, o in sorted(ndjson("costbind.ndjson"), key=lambda x: x[0]):
        id = bind = o.get("entity_id", "")
        if o.get("agent_id") or not id:
            continue  # the log carries no subagent: its lines follow the session's own binding
        if id.startswith("W-"):  # a work stands for the one card it refers to
            if id not in works:
                refs = [r for r in tree.entity(cut, "works", id).get("refs") or [] if re.match(r"[FTBE]-", r)]
                works[id] = refs[0] if len(refs) == 1 else id
            id = works[id]
        binds[o.get("session_id")].append((at, id, min((c for c in closes.get(bind, ()) if c >= at), default=None), o.get("retro")))
        if id in ends and at <= ends[id][1]:
            bound.add(id)
    came = set()
    for at, o in told:
        mine = binds[o["session"]]
        card = next((id if closed is None or closed > at else "" for since, id, closed, _ in reversed(mine) if since <= at), "")
        card = card or next((id for since, id, _, retro in mine if since > at and not retro), "")
        if card in ends and at <= ends[card][1]:
            came.add((card, str(o.get("note", "")).upper()))

    def of(card, note):
        if (card, note) in came:
            return "on time"
        return "" if card in bound and told and told[0][0] <= starts[card][1] else "unknown"
    return of


def dropped(tree, end, card, note):
    """Whether the card itself retired or replaced the note: out of force at its
    end, for a reason that names the card or by a note that informs it."""
    was = tree.entity(end, "notes", note)
    if was.get("state") == "active":
        return False
    by = tree.entity(end, "notes", was.get("superseded_by") or "-")
    return card in was.get("reason", "") or card in (by.get("informs") or [])


def find_cases(repo, cut):
    """(cases, left out, on time): a case is (card, commit before its start,
    expected notes, start, notes that already held a learning), oldest start first."""
    tree, cases, out = Tree(repo), [], []
    starts, ends, helped, triaged, closes = history(repo, cut)
    for id, (started, at) in starts.items():
        if start and at < start:
            continue
        if tree.entity(cut, "features", id).get("state") not in ("implemented", "done"):
            continue
        before, marked = f"{started}^", ids(helped.get(id, ""))
        notes = {n for n in cited(tree.read(cut, f"content/features/{id}/result.md"))
                 if id not in ends or not dropped(tree, ends[id][0], id, n)} | marked
        linked = ids(tree.read(before, f"content/features/{id}/spec.md") + tree.read(before, f"content/features/{id}/plan.md"))
        expected = sorted(n for n in notes - linked if tree.entity(before, "notes", n).get("state") == "active")
        held = sorted(n for n in repeated(triaged.get(id, {})) if tree.entity(before, "notes", n).get("state") == "active")
        if not expected and not held:
            continue
        if not tree.entity(before, "features", id):
            out.append((id, "the backend did not hold the card before its start"))
            continue
        cases.append((id, git(repo, "rev-parse", before).strip(), expected, at, held))
    return cases, out, triggered(tree, cut, starts, ends, closes)


def run(binary, slot, *a):
    p = subprocess.run(["nice", binary, *a], cwd=f"{slot}/proj", env={**env, "CERNE_CACHE_DIR": f"{slot}/cache"},
                       stdin=subprocess.DEVNULL, capture_output=True, text=True, errors="replace", timeout=300)
    if p.returncode:
        raise RuntimeError((p.stderr.strip() or f"exit {p.returncode}").splitlines()[0])
    return p.stdout


def clean(slot, *keep):
    cache = f"{slot}/cache/{project}"
    for name in os.listdir(cache):
        if name not in ("repo", *keep):
            path = f"{cache}/{name}"
            shutil.rmtree(path) if os.path.isdir(path) else os.remove(path)


def build_index(binary, slot):
    clean(slot)
    run(binary, slot, "search", "--json", "--limit", "1", "index")  # context reads the index and never builds it


def package(binary, slot, id, at):
    """The (note, ring) list `binary` delivers for the card, on the slot's index
    and the delivery log of its start."""
    clean(slot, "index.db")
    seen = [line for ts, line in log or [] if ts < at]
    if seen:
        with open(f"{slot}/cache/{project}/notedelivery.ndjson", "w") as f:
            f.writelines(seen)
    answer = json.loads(run(binary, slot, "context", id, "--json"))
    notes = [(i["id"], i.get("ring", "?")) for i in answer["items"] if i["kind"] == "note"]
    enforced[id] |= set(answer.get("covered") or []) - {note for note, _ in notes}
    return notes


def marked_code(proj):
    """Gives proj, as a repository, the files of this checkout that mark a check."""
    p = subprocess.run(["git", "-c", "core.fsmonitor=false", "grep", "-lIz", "cerne:enforces"], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
    for name in filter(None, p.stdout.split("\0")):
        os.makedirs(os.path.dirname(f"{proj}/{name}"), exist_ok=True)
        shutil.copyfile(name, f"{proj}/{name}")
    git(proj, "init", "-q")
    git(proj, "add", "-f", ".")


def index_builders(slot, before):
    """Per binary, the first one that builds the same index, byte for byte.

    ponytail: compared on one card's backend; a binary whose index differs only
    on other content would share one that is not its own.
    """
    seen, builders = {}, []
    for n, binary in enumerate(bins):
        try:
            git(f"{slot}/cache/{project}/repo", "checkout", "-q", "-f", "-B", "main", before)
            build_index(binary, slot)
            with open(f"{slot}/cache/{project}/index.db", "rb") as f:
                key = hashlib.sha256(f.read()).digest()
        except (RuntimeError, OSError, subprocess.SubprocessError):
            key = n  # the measurement names the failure
        builders.append(seen.setdefault(key, n))
    return builders


def conditions(tree, commit, note):
    """What --conditions carries to an older backend: when a note holds and its gist."""
    n = tree.entity(commit, "notes", note)
    for _ in range(9):  # a note rewritten or merged since holds when the one in its place does
        if n.get("state") == "active" or not n.get("superseded_by"):
            break
        n = tree.entity(commit, "notes", n["superseded_by"])
    return {"when": n.get("when") or [], "gist": n.get("gist") or ""} if n.get("state") == "active" else None


def carry(repo):
    """Gives the notes in force in repo the conditions and gists of the cut-off."""
    folder = f"{repo}/entities/notes"
    for name in os.listdir(folder):
        now = latest.get(name.removesuffix(".json"))
        with open(f"{folder}/{name}") as f:
            note = json.load(f)
        if now and note.get("state") == "active":
            with open(f"{folder}/{name}", "w") as f:
                json.dump({**note, **now}, f)


def replayed(cases):
    """(card, side) -> the notes the card's own commands and edits bring, for the
    cards with a transcript: the first side by the conditions of the card's
    start, the second by the ones of the cut-off."""
    tree, cards = Tree(base), {}
    for id, before, *_ in cases:
        active = []
        for path in git(base, "ls-tree", "-r", "--name-only", before, "entities/notes").split():
            note = os.path.basename(path).removesuffix(".json")
            was = conditions(tree, before, note)
            if was and tree.entity(before, "notes", note).get("state") == "active":  # one already replaced brings nothing
                active.append((note, was["when"], (latest.get(note) or was)["when"]))
        cards[id] = [[{"id": note, "when": w[side]} for note, *w in active] for side in (0, 1)]
    p = subprocess.run(["go", "run", "./tools/notereplay", os.path.abspath(args.cache), os.getcwd()], input=json.dumps(cards), stdout=subprocess.PIPE, text=True)
    if p.returncode:
        sys.exit("the replay of the transcripts failed")
    return {(id, side): set(notes) for id, sides in json.loads(p.stdout).items() for side, notes in enumerate(sides)}


def measure(case):
    id, before, _, at, _ = case
    slot = slots.get()
    try:
        repo = f"{slot}/cache/{project}/repo"
        git(repo, "checkout", "-q", "-f", "-B", "main", before)
        for name, text in checks.items():
            os.makedirs(f"{repo}/entities/rule-checks", exist_ok=True)
            with open(f"{repo}/entities/rule-checks/{name}", "w") as f:
                f.write(text)
        packs, built, carried = [None] * len(bins), None, False
        for now, builder, n in sorted((args.conditions and n > 0, b, n) for n, b in enumerate(builders)):  # one build per distinct index
            name = NAMES[n]
            try:
                if now and latest and not carried:
                    carry(repo)
                    built, carried = None, True
                if built != builder:
                    build_index(bins[builder], slot)
                    built = builder
                packs[n] = package(bins[n], slot, id, at)
            except subprocess.TimeoutExpired:
                return f"{name} failed: no answer in 300 s"
            except (RuntimeError, OSError) as e:  # the slot varies from round to round
                return f"{name} failed: {e}".replace(slot, "<tmp>")
            except (ValueError, KeyError, TypeError, AttributeError) as e:
                return f"{name} failed: unexpected answer ({type(e).__name__})"
        return packs
    except subprocess.CalledProcessError as e:
        return f"cannot rebuild the backend: {(e.stderr or str(e)).strip().splitlines()[0]}"
    finally:
        slots.put(slot)


def place(pack, note):
    for pos, (id, ring) in enumerate(pack, 1):
        if id == note:
            return pos, ring
    return None, ""


try:
    os.makedirs(env["HOME"])
    os.makedirs(env["TMPDIR"])
    base = clone(f"{work}/base")
    cut = git(base, "rev-list", "-1", "--first-parent", f"--before={args.until}T23:59:59Z", "HEAD").strip()
    if not cut:
        sys.exit(f"the backend has no commit until {args.until}")
    log = delivery_log()
    cases, left, on_time = find_cases(base, cut)
    found, newest = len(cases), cases[-1:]
    latest = {}
    if args.conditions:
        tree = Tree(base)
        for path in git(base, "ls-tree", "-r", "--name-only", cut, "entities/notes").split():
            note = os.path.basename(path).removesuffix(".json")
            latest[note] = conditions(tree, cut, note)
        latest = {note: now for note, now in latest.items() if now}
    if args.sample and args.sample < found:
        cases = sorted(cases, key=lambda case: hashlib.sha256(case[0].encode()).digest())[:args.sample]
    enforced, tree = collections.defaultdict(set), Tree(base)
    checks = {os.path.basename(path): tree.read(cut, path)
              for path in git(base, "ls-tree", "-r", "--name-only", cut, "entities/rule-checks").split()}
    slots = queue.Queue()
    jobs = max(1, min(args.jobs, len(cases)))
    for n in range(jobs):
        slot = f"{work}/{n}"
        repo = clone(f"{slot}/cache")
        os.makedirs(f"{slot}/proj")
        with open(f"{slot}/proj/.cernerc", "w") as f:
            f.write(f"project_id = {json.dumps(project)}\nbackend = {json.dumps(repo)}\n")
        marked_code(f"{slot}/proj")
        slots.put(slot)
    builders = index_builders(slot, newest[0][1]) if len(bins) > 1 and newest else [0]
    came = replayed(cases) if args.conditions else {}
    measured, learned, covered = [], [], []
    with ThreadPoolExecutor(jobs) as pool:
        try:
            for n, (case, packs) in enumerate(zip(cases, pool.map(measure, cases)), 1):
                print(f"\r{n}/{len(cases)} cards", end="", file=sys.stderr, flush=True)
                if isinstance(packs, str):
                    left.append((case[0], packs))
                else:
                    covered += [(case[0], note) for note in case[2] if note in enforced[case[0]]]
                    if missed := [note for note in case[2] if note not in enforced[case[0]]]:
                        measured.append((case[0], missed, packs))
                    if case[4]:
                        learned.append((case[0], case[4], packs))
        except BaseException:  # stopped: do not start the cards still waiting
            pool.shutdown(wait=False, cancel_futures=True)
            raise
    print(file=sys.stderr)
finally:
    shutil.rmtree(work, ignore_errors=True)

print(f"until {args.until} (UTC): {len(measured)} cases measured, {len(left)} left out")
if args.since:
    print(f"since {args.since}: only the cards started from then")
print("no delivery log in the cache: measured without one" if log is None else "each card sees the delivery log lines dated before its start")
if len(cases) < found:
    print(f"sample: {len(cases)} of {found} cases (the same ones for the same --sample)")
print("An agent cites more the notes it received: compare two binaries, do not read a figure as a grade.")
for n, (name, binary, builder) in enumerate(zip(NAMES, bins, builders)):
    print(f"{name} = {binary}" + (f" (same index as {NAMES[builder]})" if builder != n else ""))
print()


def show(cases):
    """Prints each card's notes; per binary, (card, note) -> (position, ring)."""
    places = [{} for _ in bins]
    for id, notes, packs in sorted(cases):
        cells = []
        for note in notes:
            got = []
            for side, pack in zip(places, packs):
                pos, ring = side[id, note] = place(pack, note)
                got.append(f"{pos}{ring}" if pos else "-")
            why = on_time(id, note) if "-" in got else ""
            cells.append(f"{note} {'/'.join(got)}" + (f" {why}" if why else ""))
        print("  ".join([id, *cells]))
    return places


def missing(side):
    """How the notes missing from a binary's packages fared: on time, unknown, not delivered."""
    fared = collections.Counter(on_time(*key) for key, (pos, _) in side.items() if not pos)
    return fared["on time"], fared["unknown"], fared[""]


places = show(measured)
for id, note in sorted(covered):
    print(f"covered by a check, out of the count: {id} {note}")
for id, why in sorted(left):
    print(f"left out: {id}: {why}")
if not measured:
    sys.exit("no case to measure")
print()

total = len(places[0])


def margin(gain):
    """The 95% interval of a difference, in points, over resampled cards."""
    draw, points = random.Random(0), []
    for _ in range(2000):
        cards = draw.choices(measured, k=len(measured))
        points.append(100 * sum(gain[c[0]] for c in cards) / sum(len(c[1]) for c in cards))
    points.sort()
    return f"[{points[50]:+.1f}, {points[-51]:+.1f}]"


for top in CUTS:
    hits = [{k for k, (pos, _) in side.items() if pos and (top is None or pos <= top)} for side in places]
    first = hits[0]
    cells, moves = [], []
    for n, (name, hit) in enumerate(zip(NAMES, hits)):
        cell = f"{len(hit)}/{total} ({100 * len(hit) / total:.1f}%)"
        if len(bins) > 1:
            cell = f"{name} {cell}"
        if n:
            gain = collections.Counter(id for id, _ in hit)
            gain.subtract(id for id, _ in first)
            cell += f" diff {100 * (len(hit) - len(first)) / total:+.1f} {margin(gain)}"
            for verb, keys, side in (("gained", hit - first, places[n]), ("lost", first - hit, places[0])):
                if keys:
                    moves.append(f"  {name} {verb}: " + ", ".join("{} {} ({}{})".format(*k, *side[k]) for k in sorted(keys)))
        cells.append(cell)
    print(f"expected notes in the {f'top {top}' if top else 'package'}: " + "  ".join(cells))
    for move in moves:
        print(move)
if args.conditions:
    told = [c for c in measured if (c[0], 0) in came]
    keys = [(id, note) for id, notes, _ in told for note in notes]
    got = [{k for k in keys if side[k][0] or k[1] in came[k[0], min(n, 1)]} for n, side in enumerate(places)]
    print(f"with the commands and edits of the {len(told)} cards that have a transcript ({len(measured) - len(told)} have none and stay out):")
    for n, (name, hit) in enumerate(zip(NAMES, got)):
        line = f"  {name} package or on time: {len(hit)}/{len(keys)}, {sum(1 for k in hit if not places[n][k][0])} of them only on time"
        if n:
            line += f"; diff {len(hit) - len(got[0]):+d} notes"
            for verb, moved in (("gained", hit - got[0]), ("lost", got[0] - hit)):
                if moved:
                    line += f"\n    {verb}: " + ", ".join(" ".join(k) for k in sorted(moved))
        print(line)
    for n in range(len(bins)):
        shared = [sum(ring == "c" for _, ring in packs[m]) for _, _, packs in measured for m in (0, n)]
        first, mine = sum(shared[::2]), sum(shared[1::2])
        brought = sum(len(came[c[0], min(n, 1)]) for c in told) / max(1, len(told))
        print(f"  {NAMES[n]} notes a shared component alone brings: {mine}" + (f" ({100 * (mine - first) / first:+.1f}%)" if n and first else "") + f"; notes a condition brings on time, per card: {brought:.1f}")
for n in range(1, len(bins)):
    pairs = [(id, [note for note, _ in packs[0]], [note for note, _ in packs[n]]) for id, _, packs in sorted(measured)]
    changed = [id for id, a, b in pairs if a != b]
    line = f"{NAMES[n]} kept the same notes in the same order in {len(pairs) - len(changed)} of {len(pairs)} cards"
    if changed:
        line += f"; notes in {sum(len({*b} - {*a}) for _, a, b in pairs)}, out {sum(len({*a} - {*b}) for _, a, b in pairs)}; changed: {' '.join(changed)}"
    print(line)
labels = [f"{name} " for name in NAMES[:len(bins)]] if len(bins) > 1 else [""]
for n, label in enumerate(labels):
    rings = collections.Counter(ring for _, _, packs in measured for _, ring in packs[n])
    print(f"{label}notes delivered by ring: " + ", ".join(f"{r} {c}" for r, c in sorted(rings.items())))
means = [sum(len(packs[n]) for _, _, packs in measured) / len(measured) for n in range(len(bins))]
print("notes delivered per card: " + "  ".join(f"{label}{mean:.1f}" for label, mean in zip(labels, means)))
for label, side in zip(labels, places):
    rings = collections.Counter(ring or "missing" for _, ring in side.values())
    print(f"{label}expected notes by ring: " + ", ".join(f"{r} {n}" for r, n in sorted(rings.items(), key=lambda x: (x[0] == "missing", x[0]))))
for label, side in zip(labels, places):
    came, unknown, never = missing(side)
    print(f"{label}missing from the package: {came + unknown + never}; delivered on time by a command, file or prompt: {came}; no record of the card: {unknown}; not delivered: {never}")
print("The expected notes are the ones the agent cited or marked, so it already knew them: a note it never heard of shows only among the learnings a note already said.")
print("\nlearnings a note already said, by card:")
for label, side in zip(labels, show(learned)):
    came, unknown, never = missing(side)
    print(f"{label}learnings a note already said: {len(side)} in {len(learned)} cards; in the package {len(side) - came - unknown - never}, "
          f"on time {came}, no record of the card {unknown}, never reached the agent {never}")
PY
