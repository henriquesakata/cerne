#!/usr/bin/env bash
# search-relevance.sh — measure how well `cerne search` finds the entity a
# question is about (F-0367 criterion 9, F-0741). Offline and read-only: the
# backend is measured on a throwaway clone whose origin is itself, and the index
# is rebuilt there by the binary under test.
#
# usage: scripts/search-relevance.sh <questions.tsv> <cache-dir> [cerne-binary]
#   questions.tsv  "question<TAB>expected-entity-id[<TAB>language]" per line ('#' =
#                  comment); "-" as expected means the backend has no answer
#   cache-dir      a cerne project cache (holds repo/), e.g. ~/Library/Caches/cerne/cerne
#   cerne-binary   defaults to `cerne` on PATH
#
# Prints the commit measured, then per question the position of the expected
# entity in the group in force (`current`) and in all results (`results`, the
# first 50, each entity once), "-" when absent, then the totals per group. The
# group only holds notes, decisions, runbooks, references and research, so its
# total counts only the questions that expect one of those. Totals come per
# language too, and the questions with no answer count how often the group in
# force showed something anyway. An expected entity that was replaced is followed
# to its successor; one withdrawn with no successor leaves the count.
set -euo pipefail
exec python3 -I - "$@" <<'PY'
import argparse, glob, json, os, shutil, signal, subprocess, sys, tempfile

ap = argparse.ArgumentParser(prog="scripts/search-relevance.sh")
ap.add_argument("questions", metavar="questions.tsv")
ap.add_argument("cache", metavar="cache-dir")
ap.add_argument("bin", metavar="cerne-binary", nargs="?", default="cerne")
args = ap.parse_intermixed_args()
binary = shutil.which(args.bin)
if not binary:
    ap.error(f"no such binary: {args.bin}")
binary = os.path.abspath(binary)
source = os.path.abspath(os.path.join(args.cache, "repo"))
if not os.path.isdir(os.path.join(source, ".git")):
    ap.error(f"no backend clone at {source}")
project = os.path.basename(os.path.abspath(args.cache))
with open(args.questions, encoding="utf-8") as f:
    questions = [l.rstrip("\n").split("\t") for l in f if l.strip() and not l.startswith("#")]

signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))  # so a stopped round still removes its copy
work = os.path.realpath(tempfile.mkdtemp(prefix="search-relevance-"))
# A clean environment: no agent identity, no user settings, no network.
env = {"PATH": os.environ["PATH"], "HOME": f"{work}/home", "TMPDIR": f"{work}/tmp", "LANG": "C.UTF-8",
       "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GIT_ALLOW_PROTOCOL": "file",
       "HTTP_PROXY": "http://127.0.0.1:9", "HTTPS_PROXY": "http://127.0.0.1:9"}


def git(repo, *a):
    return subprocess.run(["git", "-C", repo, *a], env=env, check=True, capture_output=True, text=True).stdout.strip()


GROUPS = ("current", "results")
WITHDRAWN = ("superseded", "retired", "rejected", "obsolete", "abandoned", "dropped", "cancelled")
IN_FORCE_KINDS = ("notes", "decisions", "runbooks", "references", "research")


def search(slot, question, limit):
    p = subprocess.run(["nice", binary, "search", "--json", "--limit", str(limit), "--", question], cwd=f"{slot}/proj",
                       env={**env, "CERNE_CACHE_DIR": f"{slot}/cache"}, stdin=subprocess.DEVNULL,
                       capture_output=True, text=True, errors="replace", timeout=300)
    if p.returncode:
        sys.exit(f"{binary} failed on '{question}': {(p.stderr.strip() or p.returncode)}")
    return json.loads(p.stdout)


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


def ranked(answer):
    """Per group the distinct entities, or None for a group the binary does not return."""
    return {g: None if g not in answer else list(dict.fromkeys(r["entity_id"] for r in answer[g])) for g in GROUPS}


try:
    os.makedirs(env["HOME"])
    os.makedirs(env["TMPDIR"])
    slot = f"{work}/0"
    repo = f"{slot}/cache/{project}/repo"
    os.makedirs(os.path.dirname(repo))
    subprocess.run(["git", "clone", "-q", "--shared", "--no-checkout", source, repo], env=env, check=True)
    git(repo, "remote", "set-url", "origin", repo)
    # The clone's own branch, or cerne refuses a detached one.
    branch = git(source, "branch", "--show-current") or "main"
    git(repo, "checkout", "-q", "-f", "-B", branch, git(source, "rev-parse", "HEAD"))
    os.makedirs(f"{slot}/proj")
    with open(f"{slot}/proj/.cernerc", "w") as f:
        f.write(f"project_id = {json.dumps(project)}\nbackend = {json.dumps(repo)}\n")
    print("base: " + git(repo, "log", "-1", "--abbrev=12", "--format=%h %cI"))
    search(slot, "index", 1)  # build the index once, outside the questions
    rows, left = [], []
    for question, want, *more in questions:
        row = {"question": question, "want": want, "shown": want, "lang": (more[:1] or [""])[0] or "?", "kind": None}
        if want != "-":
            row["kind"], now, why = follow(repo, want)
            if why:
                left.append(f"left out: {why}: {question}")
                continue
            if now != want:
                row["want"], row["shown"] = now, f"{want} → {now}"
        rows.append(row)
    for row in rows:
        row["got"] = ranked(search(slot, row["question"], 50))
finally:
    shutil.rmtree(work, ignore_errors=True)

if not rows:
    sys.exit("no question to measure")


def position(row, group):
    ids = row["got"][group]
    return None if ids is None or row["want"] not in ids else ids.index(row["want"]) + 1


def cell(row, group):
    return "?" if row["got"][group] is None else str(position(row, group) or "-")


for row in rows:
    print("\t".join([cell(row, "current"), cell(row, "results"), row["shown"], row["lang"], row["question"]]))
for line in left:
    print(line)
print()
if left:
    print(f"questions left out of the count: {len(left)}")
answered = [r for r in rows if r["want"] != "-"]
silent = [r for r in rows if r["want"] == "-"]
grouped = all(r["got"]["current"] is not None for r in rows)


def counts(rows, group):
    found = [position(r, group) for r in rows]
    found = [p for p in found if p]
    return f"top 5 {sum(p <= 5 for p in found)}/{len(rows)}, first {found.count(1)}/{len(rows)}"


def held(rows):
    return [r for r in rows if r["kind"] in IN_FORCE_KINDS]


if not grouped:
    print("group in force: not returned by this binary (older than F-0720)")
else:
    print(f"group in force: {counts(held(answered), 'current')} (questions that expect a note, decision, runbook, reference or research)")
print(f"all results: {counts(answered, 'results')} (every question with an expected entity)")
print("by language:")
for lang in sorted({r["lang"] for r in answered}):
    of = [r for r in answered if r["lang"] == lang]
    group = f"group in force: {counts(held(of), 'current')}; " if grouped else ""
    print(f"  {lang}: {group}all results: {counts(of, 'results')}")
if silent and not grouped:
    print(f"unanswerable: not measured, this binary does not return the group in force ({len(silent)} questions)")
elif silent:
    spoke = [r for r in silent if r["got"]["current"]]
    per = ", ".join(f"{lang} {sum(r['lang'] == lang for r in spoke)}/{sum(r['lang'] == lang for r in silent)}"
                    for lang in sorted({r["lang"] for r in silent}))
    print(f"unanswerable: the group in force showed something in {len(spoke)}/{len(silent)} ({per})")
    for r in spoke:
        print(f"  {r['question']}: {' '.join(r['got']['current'])}")
PY
