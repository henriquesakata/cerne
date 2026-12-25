#!/usr/bin/env bash
# search-relevance.sh — measure how well `cerne search` finds the entity a
# question is about (F-0367 criterion 9, F-0741). Run it before and after a
# change in the search. Offline and read-only: the backend is measured on a
# throwaway clone whose origin is itself, and each binary builds its own index
# there.
#
# usage: scripts/search-relevance.sh <questions.tsv> <cache-dir> [cerne-binary]... [--jobs N]
#   questions.tsv  "question<TAB>expected-entity-id[<TAB>language]" per line ('#' =
#                  comment); "-" as expected means the backend has no answer
#   cache-dir      a cerne project cache (holds repo/), e.g. ~/Library/Caches/cerne/cerne
#   cerne-binary   defaults to `cerne` on PATH; with more than one, all are measured on
#                  the same commit and each is compared with the first
#   --jobs         questions asked at once (default: half the cores)
#
# Prints the commit measured, then per question the position of the expected
# entity in the group in force (`current`) and in all results (`results`, the
# first 50, each entity once), "-" when absent and "?" when the binary does not
# return the group, then the totals per group. The group only holds notes,
# decisions, runbooks, references and research, so its total counts only the
# questions that expect one of those. Totals come per language too, and the
# questions with no answer count how often the group in force showed something
# anyway. An expected entity that was replaced is followed to its successor; one
# withdrawn with no successor leaves the count.
set -euo pipefail
exec python3 -I - "$@" <<'PY'
import argparse, glob, json, os, shutil, signal, string, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor

GROUPS = ("current", "results")
NAMES = string.ascii_uppercase
WITHDRAWN = ("superseded", "retired", "rejected", "obsolete", "abandoned", "dropped", "cancelled")
IN_FORCE_KINDS = ("notes", "decisions", "runbooks", "references", "research")
TOP = 5

ap = argparse.ArgumentParser(prog="scripts/search-relevance.sh")
ap.add_argument("questions", metavar="questions.tsv")
ap.add_argument("cache", metavar="cache-dir")
ap.add_argument("bins", metavar="cerne-binary", nargs="*")
ap.add_argument("--jobs", type=int, default=max(1, (os.cpu_count() or 2) // 2))
args = ap.parse_intermixed_args()
if args.jobs < 1:
    ap.error("--jobs takes 1 or more")
if len(args.bins) > len(NAMES):
    ap.error("at most 26 binaries")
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
with open(args.questions, encoding="utf-8") as f:
    lines = [(n, l.rstrip("\n")) for n, l in enumerate(f, 1) if l.strip() and not l.startswith("#")]
for n, line in lines:
    if "\t" not in line:
        sys.exit(f"{args.questions}: line {n} has no tab: {line}")
questions = [line.split("\t") for _, line in lines]

signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))  # so a stopped round still removes its copies
work = os.path.realpath(tempfile.mkdtemp(prefix="search-relevance-"))
# A clean environment: no agent identity, no user settings, no network.
env = {"PATH": os.environ["PATH"], "HOME": f"{work}/home", "TMPDIR": f"{work}/tmp", "LANG": "C.UTF-8",
       "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GIT_ALLOW_PROTOCOL": "file",
       "HTTP_PROXY": "http://127.0.0.1:9", "HTTPS_PROXY": "http://127.0.0.1:9"}


def git(repo, *a):
    return subprocess.run(["git", "-C", repo, *a], env=env, check=True, capture_output=True, text=True).stdout.strip()


def make_slot(n, branch, commit):
    """A copy of the backend at `commit` whose origin is itself, and a project that names it."""
    slot = f"{work}/{n}"
    repo = f"{slot}/cache/{project}/repo"
    os.makedirs(os.path.dirname(repo))
    subprocess.run(["git", "clone", "-q", "--shared", "--no-checkout", source, repo], env=env, check=True)
    git(repo, "remote", "set-url", "origin", repo)
    git(repo, "checkout", "-q", "-f", "-B", branch, commit)  # cerne refuses a detached clone
    os.makedirs(f"{slot}/proj")
    with open(f"{slot}/proj/.cernerc", "w") as f:
        f.write(f"project_id = {json.dumps(project)}\nbackend = {json.dumps(repo)}\n")
    return slot


def search(n, question, limit):
    p = subprocess.run(["nice", bins[n], "search", "--json", "--limit", str(limit), "--", question], cwd=f"{work}/{n}/proj",
                       env={**env, "CERNE_CACHE_DIR": f"{work}/{n}/cache"}, stdin=subprocess.DEVNULL,
                       capture_output=True, text=True, errors="replace", timeout=300)
    if p.returncode:
        raise RuntimeError(f"{NAMES[n]} failed on '{question}': {p.stderr.strip() or p.returncode}")
    return json.loads(p.stdout)


def ranked(answer):
    """Per group the distinct entities, or None for a group the binary does not return."""
    return {g: None if g not in answer else list(dict.fromkeys(r["entity_id"] for r in answer[g])) for g in GROUPS}


def entity(repo, id):
    """(directory, fields) of the entity, (None, None) when the backend has no such id."""
    for path in glob.glob(f"{glob.escape(repo)}/entities/*/{glob.escape(id)}.json"):
        with open(path, encoding="utf-8") as f:
            return os.path.basename(os.path.dirname(path)), json.load(f)
    return None, None


def follow(repo, id):
    """(kind, id now, None) after following superseded_by, or (None, None, why it has no answer)."""
    seen, now = set(), id
    while True:
        kind, fields = entity(repo, now)
        if fields is None:
            return None, None, f"{now} is not in the backend"
        successor = fields.get("superseded_by")
        if successor and entity(repo, successor)[1] is not None:
            seen.add(now)
            if successor in seen:
                return None, None, f"{id} is replaced in a circle"
            now = successor
        elif fields.get("state") in WITHDRAWN:
            return None, None, f"{now} is {fields['state']} with no successor"
        else:
            return kind, now, None


try:
    os.makedirs(env["HOME"])
    os.makedirs(env["TMPDIR"])
    # The clone's own branch and commit, read once: every binary measures the same.
    branch, commit = git(source, "branch", "--show-current") or "main", git(source, "rev-parse", "HEAD")
    for n in range(len(bins)):
        make_slot(n, branch, commit)
    repo = f"{work}/0/cache/{project}/repo"
    print("base: " + git(repo, "log", "-1", "--abbrev=12", "--format=%h %cI"))
    rows, left = [], []
    for question, want, *more in questions:
        want = want.upper()  # a case-insensitive disk would find n-0001 and then never match N-0001
        row = {"question": question, "want": want, "shown": want, "lang": (more[:1] or [""])[0] or "?", "kind": None}
        if want != "-":
            row["kind"], now, why = follow(repo, want)
            if why:
                left.append(f"left out: {why}: {question}")
                continue
            if now != want:
                row["want"], row["shown"] = now, f"{want} → {now}"
        rows.append(row)
    with ThreadPoolExecutor(args.jobs) as pool:
        try:
            list(pool.map(lambda n: search(n, "index", 1), range(len(bins))))  # build the indexes, outside the questions
            asked = [(row, n) for row in rows for n in range(len(bins))]
            answers = pool.map(lambda a: ranked(search(a[1], a[0]["question"], 50)), asked)
            for done, ((row, n), got) in enumerate(zip(asked, answers), 1):
                row.setdefault("got", []).append(got)
                print(f"\r{done}/{len(asked)} searches", end="", file=sys.stderr, flush=True)
            print(file=sys.stderr)
        except BaseException as e:  # stopped or failed: do not start the searches still waiting
            pool.shutdown(wait=False, cancel_futures=True)
            if isinstance(e, RuntimeError):
                sys.exit(str(e))
            raise
finally:
    shutil.rmtree(work, ignore_errors=True)

if not rows:
    sys.exit("no question to measure")
several = len(bins) > 1
sides = range(len(bins))
answered = [r for r in rows if r["want"] != "-"]
silent = [r for r in rows if r["want"] == "-"]
grouped = [all(r["got"][n]["current"] is not None for r in rows) for n in sides]


def position(row, n, group):
    ids = row["got"][n][group]
    return None if ids is None or row["want"] not in ids else ids.index(row["want"]) + 1


def cell(row, group):
    return "/".join("?" if row["got"][n][group] is None else str(position(row, n, group) or "-") for n in sides)


def beside(text):
    """text(n) per binary, side by side."""
    return "  ".join((f"{NAMES[n]} " if several else "") + text(n) for n in sides)


def totals(of, group):
    if group == "current":
        of = [r for r in of if r["kind"] in IN_FORCE_KINDS]

    def one(n):
        if group == "current" and not grouped[n]:
            return "not returned by this binary (older than F-0720)"
        found = [p for p in (position(r, n, group) for r in of) if p]
        return f"top {TOP} {sum(p <= TOP for p in found)}/{len(of)}, first {found.count(1)}/{len(of)}"

    return beside(one)


def spoke(of, n):
    return [r for r in of if r["got"][n]["current"]]


if several:
    for n in sides:
        print(f"{NAMES[n]} = {bins[n]}")
for row in rows:
    print("\t".join([cell(row, "current"), cell(row, "results"), row["shown"], row["lang"], row["question"]]))
for line in left:
    print(line)
print()
if left:
    print(f"questions left out of the count: {len(left)}")
note = " (questions that expect a note, decision, runbook, reference or research)" if any(grouped) else ""
print(f"group in force: {totals(answered, 'current')}{note}")
print(f"all results: {totals(answered, 'results')} (every question with an expected entity)")
print("by language:")
for lang in sorted({r["lang"] for r in answered}):
    of = [r for r in answered if r["lang"] == lang]
    group = f"group in force: {totals(of, 'current')}; " if any(grouped) else ""
    print(f"  {lang}: {group}all results: {totals(of, 'results')}")


def false_answers(n):
    if not grouped[n]:
        return "not measured, this binary does not return the group"
    per = ", ".join(f"{lang} {len(spoke([r for r in silent if r['lang'] == lang], n))}/{sum(r['lang'] == lang for r in silent)}"
                    for lang in sorted({r["lang"] for r in silent}))
    return f"{len(spoke(silent, n))}/{len(silent)} ({per})"


if silent and not any(grouped):
    print(f"unanswerable: not measured, this binary does not return the group in force ({len(silent)} questions)")
elif silent:
    print(f"unanswerable: the group in force showed something in {beside(false_answers)}")
    for n in sides:
        if grouped[n]:
            for r in spoke(silent, n):
                print(f"  {NAMES[n] + ' ' if several else ''}{r['question']}: {' '.join(r['got'][n]['current'])}")

for n in sides[1:]:
    name = NAMES[n]
    for group, label in (("current", "the group in force"), ("results", "all results")):
        if group == "current" and not (grouped[0] and grouped[n]):
            continue
        for verb, was, now in (("gained", n, 0), ("lost", 0, n)):
            # gained: in the top for this binary and not for the first; lost: the reverse.
            for r in answered:
                if group == "current" and r["kind"] not in IN_FORCE_KINDS:
                    continue
                if (position(r, was, group) or TOP + 1) <= TOP < (position(r, now, group) or TOP + 1):
                    print(f"  {name} {verb} in {label}: {r['want']} {r['question']} "
                          f"({position(r, 0, group) or '-'} → {position(r, n, group) or '-'})")
    if grouped[0] and grouped[n]:
        for r in silent:
            before, after = r["got"][0]["current"], r["got"][n]["current"]
            if before and not after:
                print(f"  {name} gained on the unanswerable: {r['question']}")
            elif after and not before:
                print(f"  {name} lost on the unanswerable: {r['question']} ({' '.join(after)})")
PY
