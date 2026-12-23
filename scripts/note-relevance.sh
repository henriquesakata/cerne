#!/usr/bin/env bash
# note-relevance.sh — measure whether `cerne context` delivers the notes a card
# needed (F-0715). Run it before and after a change in how notes are chosen.
# Offline and read-only: each delivered card is measured on a throwaway copy of
# the backend as it was right before the card started.
#
# usage: scripts/note-relevance.sh <cache-dir> [cerne-binary] [binary-b] --until YYYY-MM-DD [--sample N] [--jobs N]
#   cache-dir      a cerne project cache (holds repo/), e.g. ~/Library/Caches/cerne/cerne
#   cerne-binary   defaults to `cerne` on PATH; with binary-b, both are measured on the same cards
#   --until        cut-off, the whole day in UTC: later commits are ignored, so a round can be repeated
#   --sample       measure only N cards, always the same ones for the same N: a quick
#                  answer whose command repeats its figures (default: every card)
#   --jobs         cards measured at once (default: half the cores); a card costs some 10 s of CPU per binary
#
# The expected notes of a card are the ones its result cites (the cost section
# aside) plus the `helped` of its latest note feedback, when the note was active
# at the start and neither the spec nor the plan of that moment cites it.
#
# Prints, per card, the position of each expected note among the notes of the
# package and its ring ("-" when absent), then the totals. Progress goes to stderr.
set -euo pipefail
exec python3 -I - "$@" <<'PY'
import argparse, collections, datetime, hashlib, json, os, queue, re, shutil, signal, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor

CUTS = (3, 5, 10, None)
NOTE = re.compile(r"\bN-\d{4,}\b", re.I)

ap = argparse.ArgumentParser(prog="scripts/note-relevance.sh")
ap.add_argument("cache", metavar="cache-dir")
ap.add_argument("bins", metavar="cerne-binary", nargs="*")
ap.add_argument("--until", required=True, metavar="YYYY-MM-DD", type=datetime.date.fromisoformat)
ap.add_argument("--jobs", type=int, default=max(1, (os.cpu_count() or 2) // 2))
ap.add_argument("--sample", type=int, metavar="N")
args = ap.parse_intermixed_args()
if args.sample is not None and args.sample < 1:
    ap.error("--sample takes 1 or more")
if len(args.bins) > 2:
    ap.error("at most two binaries")
bins = []
for b in args.bins or ["cerne"]:
    path = shutil.which(b)
    if not path:
        ap.error(f"no such binary: {b}")
    bins.append(os.path.abspath(path))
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


def history(repo, cut):
    """The commit of each card's first start, and its latest note feedback."""
    starts, helped, commit = {}, {}, ""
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
            if ev.get("type") == "feature.started":
                starts.setdefault(ev["entity_id"], commit)
            elif ev.get("type") == "feature.note_feedback":
                helped[ev["entity_id"]] = (ev.get("payload") or {}).get("helped", "")
    if log.wait():
        sys.exit("git log failed on the backend's events")
    return starts, helped


def ids(text):
    return {n.upper() for n in NOTE.findall(text)}


def cited(result):
    """The note ids of a result, without comments and without the cost section."""
    text = re.sub(r"<!--.*?-->", "", result, flags=re.S)
    text = re.sub(r"^## Custo[ \t]*$.*?(?=^## |\Z)", "", text, flags=re.S | re.M)
    return ids(text)


def find_cases(repo, cut):
    """(cases, left out): a case is (card, commit before its start, expected notes), oldest start first."""
    tree, cases, out = Tree(repo), [], []
    starts, helped = history(repo, cut)
    for id, started in starts.items():
        if tree.entity(cut, "features", id).get("state") not in ("implemented", "done"):
            continue
        notes = cited(tree.read(cut, f"content/features/{id}/result.md")) | ids(helped.get(id, ""))
        before = f"{started}^"
        linked = ids(tree.read(before, f"content/features/{id}/spec.md") + tree.read(before, f"content/features/{id}/plan.md"))
        expected = sorted(n for n in notes - linked if tree.entity(before, "notes", n).get("state") == "active")
        if not expected:
            continue
        if not tree.entity(before, "features", id):
            out.append((id, "the backend did not hold the card before its start"))
            continue
        cases.append((id, git(repo, "rev-parse", before).strip(), expected))
    return cases, out


def package(binary, slot, id):
    """The (note, ring) list `binary` delivers for the card, on its own fresh index."""
    cache = f"{slot}/cache/{project}"
    for name in os.listdir(cache):
        if name != "repo":
            path = f"{cache}/{name}"
            shutil.rmtree(path) if os.path.isdir(path) else os.remove(path)

    def run(*a):
        p = subprocess.run(["nice", binary, *a], cwd=f"{slot}/proj", env={**env, "CERNE_CACHE_DIR": f"{slot}/cache"},
                           stdin=subprocess.DEVNULL, capture_output=True, text=True, errors="replace", timeout=300)
        if p.returncode:
            raise RuntimeError((p.stderr.strip() or f"exit {p.returncode}").splitlines()[0])
        return p.stdout

    run("search", "--json", "--limit", "1", "index")  # context reads the index and never builds it
    return [(i["id"], i.get("ring", "?")) for i in json.loads(run("context", id, "--json"))["items"] if i["kind"] == "note"]


def measure(case):
    id, before, _ = case
    slot = slots.get()
    try:
        repo = f"{slot}/cache/{project}/repo"
        git(repo, "checkout", "-q", "-f", "-B", "main", before)
        packs = []
        for name, binary in zip("AB", bins):
            try:
                packs.append(package(binary, slot, id))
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
    cases, left = find_cases(base, cut)
    found = len(cases)
    if args.sample and args.sample < found:
        cases = sorted(cases, key=lambda case: hashlib.sha256(case[0].encode()).digest())[:args.sample]
    slots = queue.Queue()
    jobs = max(1, min(args.jobs, len(cases)))
    for n in range(jobs):
        slot = f"{work}/{n}"
        repo = clone(f"{slot}/cache")
        os.makedirs(f"{slot}/proj")
        with open(f"{slot}/proj/.cernerc", "w") as f:
            f.write(f"project_id = {json.dumps(project)}\nbackend = {json.dumps(repo)}\n")
        slots.put(slot)
    measured = []
    with ThreadPoolExecutor(jobs) as pool:
        try:
            for n, (case, packs) in enumerate(zip(cases, pool.map(measure, cases)), 1):
                print(f"\r{n}/{len(cases)} cards", end="", file=sys.stderr, flush=True)
                if isinstance(packs, str):
                    left.append((case[0], packs))
                else:
                    measured.append((case[0], case[2], packs))
        except BaseException:  # stopped: do not start the cards still waiting
            pool.shutdown(wait=False, cancel_futures=True)
            raise
    print(file=sys.stderr)
finally:
    shutil.rmtree(work, ignore_errors=True)

print(f"until {args.until} (UTC): {len(measured)} cases measured, {len(left)} left out")
if len(cases) < found:
    print(f"sample: {len(cases)} of {found} cases (the same ones for the same --sample)")
print("An agent cites more the notes it received: compare two binaries, do not read a figure as a grade.")
for name, binary in zip("AB", bins):
    print(f"{name} = {binary}")
print()
places = [{} for _ in bins]  # per binary: (card, note) -> (position, ring)
for id, expected, packs in sorted(measured):
    cells = []
    for note in expected:
        got = []
        for side, pack in zip(places, packs):
            pos, ring = side[id, note] = place(pack, note)
            got.append(f"{pos}{ring}" if pos else "-")
        cells.append(f"{note} {'/'.join(got)}")
    print("  ".join([id, *cells]))
for id, why in sorted(left):
    print(f"left out: {id}: {why}")
if not measured:
    sys.exit("no case to measure")
print()

total = len(places[0])
for top in CUTS:
    hits = [{k for k, (pos, _) in side.items() if pos and (top is None or pos <= top)} for side in places]
    where = f"top {top}" if top else "package"
    shares = [f"{len(h)}/{total} ({100 * len(h) / total:.1f}%)" for h in hits]
    if len(bins) == 1:
        print(f"expected notes in the {where}: {shares[0]}")
        continue
    a, b = hits
    print(f"expected notes in the {where}: A {shares[0]}  B {shares[1]}  diff {100 * (len(b) - len(a)) / total:+.1f} points")
    for verb, keys in (("gained", b - a), ("lost", a - b)):
        if keys:
            print(f"  B {verb}: " + ", ".join(f"{id} {note}" for id, note in sorted(keys)))
if len(bins) == 2:
    same = sum(a == b for a, b in ([[id for id, _ in pack] for pack in packs] for _, _, packs in measured))
    print(f"same notes in the same order: {same} of {len(measured)} cards")
labels = ["A ", "B "] if len(bins) == 2 else [""]
means = [sum(len(packs[n]) for _, _, packs in measured) / len(measured) for n in range(len(bins))]
print("notes delivered per card: " + "  ".join(f"{label}{mean:.1f}" for label, mean in zip(labels, means)))
for label, side in zip(labels, places):
    rings = collections.Counter(ring or "missing" for _, ring in side.values())
    print(f"{label}expected notes by ring: " + ", ".join(f"{r} {n}" for r, n in sorted(rings.items(), key=lambda x: (x[0] == "missing", x[0]))))
PY
