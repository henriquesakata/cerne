#!/usr/bin/env python3
"""Compare two groups of delivered cards, split by the parity of their number (F-0787). Reads only.

    python3 scripts/card-sides.py <backend> <transcripts> <repository> --since T --recruit-until T --until T

<backend> is the clone of the documents repository, <transcripts> the Claude Code projects folder and
<repository> the main checkout of the code. The three instants are RFC 3339.
"""
import argparse, datetime, glob, json, os, re, sys

INSTANT = re.compile(r"(\d{4}-\d\d-\d\d)[Tt](\d\d:\d\d:\d\d)(\.\d+)?([Zz]|[+-]\d\d:\d\d)")


def instant(text):
    """RFC 3339 to an aware datetime, keeping the order below a second."""
    m = INSTANT.fullmatch(text or "")
    refusal = ValueError(f"not an RFC 3339 instant: {text!r}")
    if not m:
        raise refusal
    day, clock, fraction, zone = m.groups()
    fraction = (fraction or ".")[1:7].ljust(6, "0")  # python 3.10 takes only 3 or 6 digits
    try:
        return datetime.datetime.fromisoformat(f"{day}T{clock}.{fraction}{'+00:00' if zone in 'Zz' else zone}")
    except ValueError:
        raise refusal from None


def lines_of(path):
    """The JSON objects of a transcript; a torn line is skipped."""
    for line in open(path, encoding="utf-8", errors="replace"):
        try:
            d = json.loads(line)
        except ValueError:
            continue
        if isinstance(d, dict):
            yield d


def first_message(path):
    for d in lines_of(path):
        if d.get("type") == "user":
            try:
                return instant(d.get("timestamp")), d
            except (ValueError, TypeError):
                continue
    return None, None


def builder_runs(transcripts, repo):
    """The builder's runs whose first message came from inside the repository."""
    runs = []
    for meta in sorted(glob.glob(os.path.join(glob.escape(transcripts), "*", "*", "subagents", "agent-*.meta.json"))):
        path = meta[:-len(".meta.json")] + ".jsonl"
        try:
            about = json.load(open(meta, encoding="utf-8"))
            if about.get("agentType") != "dev" or not os.path.isfile(path):
                continue
        except (ValueError, OSError, AttributeError):
            continue
        at, first = first_message(path)
        if at and (os.path.realpath(first.get("cwd") or os.sep) + os.sep).startswith(repo + os.sep):
            runs.append({"path": path, "at": at, "description": about.get("description") or "", "first": first})
    return sorted(runs, key=lambda r: (r["at"], r["path"]))


def read_inputs(args):
    window = [instant(v) for v in (args.since, args.recruit_until, args.until)]
    if not os.path.isdir(args.backend):
        sys.exit(f"no backend folder: {args.backend}")
    if not os.path.exists(os.path.join(args.backend, ".git")):
        sys.exit(f"the backend folder is not a git repository: {args.backend}")
    if not os.path.isdir(args.transcripts):
        sys.exit(f"no transcripts folder: {args.transcripts}")
    if not os.path.isdir(args.repository):
        sys.exit(f"no repository folder: {args.repository}")
    if os.path.isfile(os.path.join(args.repository, ".git")):
        sys.exit(f"the repository folder is a worktree, give the main checkout: {args.repository}")
    runs = builder_runs(args.transcripts, os.path.realpath(args.repository))
    if not runs:
        sys.exit(f"no builder run in {args.transcripts} has its cwd inside {args.repository}")
    return window, runs


def main():
    ap = argparse.ArgumentParser(description="Compare two groups of delivered cards, split by the parity of their number.")
    for name in ("backend", "transcripts", "repository"):
        ap.add_argument(name)
    for name in ("--since", "--recruit-until", "--until"):
        ap.add_argument(name, required=True, help="RFC 3339 instant")
    args = ap.parse_args()
    try:
        read_inputs(args)
    except ValueError as e:
        sys.exit(str(e))


main()
