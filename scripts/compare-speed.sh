#!/usr/bin/env bash
# compare-speed.sh — run the same cerne commands on the cerne of before and on
# the one of after, and fail when one of them got more expensive (F-0807). A
# delivery measures the command it wants to improve; this measures the others.
#
# usage: scripts/compare-speed.sh [before] [after]
#   before   a tag, branch or commit (default: where this branch left origin/main)
#   after    a tag, branch or commit (default: this checkout, uncommitted changes included)
#
# Each side gets its own copy of the project's base and cache, a clone of the
# project and a local repository as the remote. The commands run with the
# network blocked and cannot write outside that copy, which is removed at the
# end. It compares instructions, the only number that repeats on a loaded
# machine, and the git processes cerne opens. The clock, the output size and
# the calls agents made in the last 7 days are only for reading.
#
# exit 0: nothing got worse. 1: a command got worse. 2: it could not measure,
# or a command failed (even when another one got worse). 130 or 143: it was
# interrupted, and the copies are gone all the same. Needs macOS.
#
# For scripts/compare-speed_test.sh, on any system:
#   --judge <rows.json>      the decision alone, with ready numbers
#   --check-copy <dir>       the refusal of a copy that points outside itself
set -euo pipefail
exec python3 -I - "$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)" "$(uname)" "$@" <<'PY'
import argparse, glob, json, os, re, shutil, signal, subprocess, sys, tempfile, time, traceback
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone

ROUNDS = 3  # the first one warms the caches and does not count
MIN_RATIO, MIN_EXTRA = 10, 200_000_000  # worse: more than 10% AND more than 0.2 billion instructions
TIMEOUT = 600
root, system = sys.argv[1:3]
for name in [k for k in os.environ if k.startswith("GIT_")]:
    del os.environ[name]  # a git hook sets GIT_DIR, which wins over git -C: the copies' git would write the real repository


class Stop(Exception):
    """It could not measure: exit 2, never the 1 of a command that got worse."""


# --- the decision ---

def worse(before, after):
    """Why after is worse than before, one text per reason."""
    was, now = before["instructions"], after["instructions"]
    why = []
    if (now - was) * 100 > was * MIN_RATIO and now - was > MIN_EXTRA:
        why.append(f"instructions {billions(was)} → {billions(now)} billion ({percent(was, now)})")
    if after["git"] > before["git"]:
        why.append(f"git processes {before['git']} → {after['git']}")
    return why


def billions(n):
    return f"{n / 1e9:.2f}"


def percent(was, now):
    return f"{(now - was) / was * 100:+.0f}%" if was else "?"


def judge(rows):
    """Print the table and return the exit code."""
    line = "{:<14} {:>8} {:>8} {:>6}  {:<9} | {:<15} {:<17} {}".format
    print("instructions in billions; right of the bar, only for reading")
    print(line("command", "before", "after", "diff", "git", "time", "output bytes", "agent calls in 7 days"))
    verdicts, code = [], 0
    for r in rows:
        b, a = r["before"], r["after"]
        errors = [f"{side}: {r[side]['error']}" for side in ("before", "after") if "error" in r[side]]
        if errors:
            print(line(r["command"], "-", "-", "-", "-", "not measured", "-", r["calls"]))
            verdicts.append(f"NOT MEASURED {r['command']}: {'; '.join(errors)}")
            code = 2
            continue
        print(line(r["command"], billions(b["instructions"]), billions(a["instructions"]),
                   percent(b["instructions"], a["instructions"]), f"{b['git']} → {a['git']}",
                   f"{b['seconds']:.1f}s → {a['seconds']:.1f}s", f"{b['bytes']} → {a['bytes']}", r["calls"]))
        why = worse(b, a)
        if why:
            verdicts.append(f"WORSE {r['command']}: {'; '.join(why)}")
            code = code or 1
    if not rows:
        raise Stop("nothing was measured")
    print("\n".join([""] + (verdicts or ["no command got worse"])))
    return code


# --- the copies ---

def run(*argv, **kw):
    p = subprocess.run(argv, capture_output=True, text=True, errors="replace", **kw)
    if p.returncode:
        raise Stop(f"{' '.join(argv[:6])}: {p.stderr.strip() or p.returncode}")
    return p.stdout.strip()


def git(repo, *a):
    return run("git", "-C", repo, *a)


def config_value(path, key):
    """Every value of a key of .cernerc, as written (python3 of macOS has no TOML reader)."""
    with open(path, encoding="utf-8") as f:
        return [v.strip().strip("\"'") for v in re.findall(rf"^\s*{key}\s*=\s*([^#\n]*)", f.read(), re.M)]


def check_copy(side):
    """Refuse a side whose base or project would reach anything outside it."""
    side = os.path.realpath(side)

    def inside(url):
        return os.path.isabs(url) and os.path.realpath(url).startswith(side + os.sep)

    rc = f"{side}/project/.cernerc"
    found = [(rc, v) for v in config_value(rc, "backend")] or [(rc, "no backend")]
    clones = glob.glob(f"{glob.escape(side)}/cache/*/repo")
    if not clones:
        raise Stop(f"{side}: no copy of the base")
    for repo in [*clones, f"{side}/project"]:
        # git remote -v gives the address of the fetch and of the push, after any rewrite.
        found += [(repo, l.split("\t")[1].rsplit(" ", 1)[0]) for l in git(repo, "remote", "-v").splitlines()] or [(repo, "no remote")]
    for where, url in found:
        if not inside(url):
            raise Stop(f"{where} points outside the copy: {url}")
    if config_value(rc, "compile_on_push") != ["false"]:
        raise Stop(f"{rc} leaves compile_on_push on")


def copy_base(cache, to):
    """Copy the live cache. Another session may write meanwhile: a copy git cannot read is taken again."""
    for attempt in range(3):
        shutil.rmtree(to, ignore_errors=True)
        # cp fails on a temporary file that vanished meanwhile; the reset says if the base is whole.
        subprocess.run(["cp", "-cR", cache, to], capture_output=True)
        try:
            for lock in glob.glob(f"{glob.escape(to)}/repo/.git/**/*.lock", recursive=True):
                os.remove(lock)
            git(f"{to}/repo", "reset", "-q", "--hard")
            git(f"{to}/repo", "clean", "-qfd")
            return
        except Stop as e:
            why = e
    raise Stop(f"could not copy the base from {cache}: {why}")


def make_side(work, name, project, base):
    side = f"{work}/{name}"
    for d in ("bin", "cache", "home", "tmp", "config"):
        os.makedirs(f"{side}/{d}", exist_ok=True)
    run("cp", "-cR", base, f"{side}/cache/{project}")
    repo = f"{side}/cache/{project}/repo"
    run("git", "clone", "-q", "--bare", repo, f"{side}/origin.git")
    git(repo, "remote", "set-url", "origin", f"{side}/origin.git")
    # A clone, not a copy of the folder: in a worktree .git is a link to the real repository.
    run("git", "clone", "-q", "--shared", root, f"{side}/project")
    git(f"{side}/project", "remote", "set-url", "origin", f"{side}/project")
    rc = f"{side}/project/.cernerc"
    with open(rc, encoding="utf-8") as f:
        text = re.sub(r"^\s*(backend|compile_on_push)\s*=.*\n?", "", f.read(), flags=re.M)
    with open(rc, "w", encoding="utf-8") as f:  # first: a key after a [table] would belong to it
        f.write(f"backend = {json.dumps(side + '/origin.git')}\ncompile_on_push = false\n{text}")
    settings = os.path.join(os.environ.get("CERNE_CONFIG_DIR") or os.path.expanduser("~/Library/Application Support/cerne"), "settings.toml")
    if os.path.exists(settings):  # it turns features off, so it changes what a command does
        shutil.copy(settings, f"{side}/config/")
    return side


def build(work, name, ref):
    """Build cmd/cerne of a ref, or of this checkout when there is none."""
    src = root
    if ref:
        src = f"{work}/src-{name}"
        os.makedirs(src)
        run("git", "-C", root, "archive", "-o", f"{src}.tar", ref)
        run("tar", "-xf", f"{src}.tar", "-C", src)
    out = f"{work}/{name}.bin"
    # No path nor commit in the binary: the same code gives the same bytes.
    run("go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", out, "./cmd/cerne", cwd=src)
    return out


def same_bytes(a, b):
    with open(a, "rb") as x, open(b, "rb") as y:
        return x.read() == y.read()


# --- the measure ---

def sandbox(side):
    allowed = f'(subpath {json.dumps(side)}) (literal "/dev/null") (literal "/dev/tty") (literal "/dev/dtracehelper")'
    return ["sandbox-exec", "-p", f"(version 1)(allow default)(deny network-outbound (remote ip))(deny file-write*)(allow file-write* {allowed})"]


def side_env(side, round_no):
    """A clean environment: an agent, with no setting of the person nor of this session."""
    return {"PATH": f"{side}/bin:{os.environ['PATH']}", "HOME": f"{side}/home", "TMPDIR": f"{side}/tmp", "LANG": "en_US.UTF-8",
            "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_AUTHOR_NAME": "compare-speed", "GIT_AUTHOR_EMAIL": "compare-speed@localhost",
            "GIT_COMMITTER_NAME": "compare-speed", "GIT_COMMITTER_EMAIL": "compare-speed@localhost",
            "CERNE_CACHE_DIR": f"{side}/cache", "CERNE_CONFIG_DIR": f"{side}/config", "CERNE_DATA_DIR": f"{side}/data",
            "CERNE_ACTOR": "agent", "CERNE_SESSION": f"compare-speed-{round_no}", "CERNE_NO_UPDATE_NOTIFIER": "1"}


def check_sandbox(side):
    """Only go on when a write outside the copies is refused, and one inside is not."""
    inside, outside = f"{side}/tmp/probe", os.path.expanduser(f"~/.compare-speed-probe-{os.getpid()}")
    p = subprocess.run([*sandbox(side), "touch", inside], capture_output=True, text=True)
    if p.returncode:
        raise Stop(f"sandbox-exec does not run here: {p.stderr.strip()}")
    subprocess.run([*sandbox(side), "touch", outside], capture_output=True)
    if os.path.exists(outside):
        os.remove(outside)
        raise Stop("the sandbox let a command write outside the copies")


def start(side, round_no, step, argv):
    """Start one command; the function it returns waits for it and gives its numbers."""
    out, usage, trace = (f"{side}/{kind}-{round_no}-{step}" for kind in ("out", "usage", "trace"))
    began = time.monotonic()
    with open(out, "wb") as f:
        # time outside, sandbox-exec inside: it replaces itself with cerne, so the count is cerne's.
        p = subprocess.Popen(["/usr/bin/time", "-l", "-o", usage, *sandbox(side), f"{side}/bin/cerne", *argv],
                             cwd=f"{side}/project", env={**side_env(side, round_no), "GIT_TRACE2_EVENT": trace},
                             stdin=subprocess.DEVNULL, stdout=f, stderr=subprocess.STDOUT)

    def finish():
        try:
            code = p.wait(TIMEOUT)
        except subprocess.TimeoutExpired:
            kill_commands(f"{side}/bin")  # p is only its time
            return {"error": f"no answer in {TIMEOUT}s"}
        seconds = time.monotonic() - began
        with open(out, encoding="utf-8", errors="replace") as f:
            text = f.read()
        if code:
            return {"error": f"exit {code}: {(text.strip().splitlines() or ['no output'])[-1]}"}
        with open(usage, encoding="utf-8") as f:
            count = re.search(r"(\d+)\s+instructions retired", f.read())
        if not count:
            return {"error": "this Mac gives no instruction count"}
        return {"instructions": int(count[1]), "git": git_processes(trace), "seconds": seconds, "bytes": os.path.getsize(out)}

    return finish


def git_processes(trace):
    """The git processes cerne opened itself: a git opened by another one has a / in its sid."""
    if not os.path.exists(trace):
        return 0
    with open(trace, encoding="utf-8", errors="replace") as f:
        events = [json.loads(l) for l in f if l.startswith("{") and l.endswith("}\n")]
    return sum(e.get("event") == "start" and "/" not in e.get("sid", "/") for e in events)


def both(pool, sides, round_no, step, argv):
    """The same command on the two sides at the same time, so the machine's load weighs the same."""
    for side in sides:
        # cerne goes to the remote again 60s after the last contact (safePullWindow). In a slow round one
        # side would get there before the other and open more git, so that contact is always recent.
        for stamp in glob.glob(f"{glob.escape(side)}/cache/*/repo/.git/cerne-synced"):
            os.utime(stamp)
    waits = [start(side, round_no, step, argv) for side in sides]
    return list(pool.map(lambda wait: wait(), waits))


def subjects(repo):
    """The delivered card and the open work the commands are about."""
    def read(kind):
        for path in glob.glob(f"{glob.escape(repo)}/entities/{kind}/*.json"):
            with open(path, encoding="utf-8") as f:
                yield json.load(f)
    cards = [c for c in read("features") if c.get("state") == "done" and c["id"].startswith("F-")
             and os.path.exists(f"{repo}/content/features/{c['id']}/result.md")]
    works = [w for w in read("works") if w.get("state") == "active"]
    if not cards or not works:
        raise Stop(f"the base needs a delivered card and an open work: {len(cards)} and {len(works)} found")
    return max(cards, key=lambda c: c["id"])["id"], max(works, key=lambda w: w["id"])["id"]


def edit_document(sides, round_no):
    """The same line at the end of the same runbook on both sides, for lint --staged and push. False when a side has none."""
    docs = [sorted(glob.glob(f"{glob.escape(s)}/project/.docs/current/runbooks/*.md")) for s in sides]
    if not all(docs):
        return False
    for found in docs:
        with open(found[0], "a", encoding="utf-8") as f:
            f.write(f"\ncompare-speed {round_no}\n")
    return True


def measure(sides, repo):
    card, work = subjects(repo)
    print(f"card: {card}, work: {work}", file=sys.stderr)
    commands = [  # the pull comes first: in the first round it writes the .docs the others read
        ("pull", ["pull"]), ("next", ["next"]), ("context", ["context", card]), ("show", ["show", card]),
        ("search", ["search", "release tag"]), ("guide", ["guide", "how do I hand a task to another session"]),
        ("status", ["status"]), ("work log", ["work", "log", work, "compare-speed"]),
        ("lint --staged", ["lint", "--staged"]), ("push", ["push"])]
    seen = {name: [] for name, _ in commands}
    with ThreadPoolExecutor(2) as pool:
        for round_no in range(ROUNDS):
            edited = False
            for step, (name, argv) in enumerate(commands):
                if sys.stderr.isatty():
                    print(f"\rround {round_no + 1}/{ROUNDS}: {name:<14}", end="", file=sys.stderr, flush=True)
                if name == "lint --staged":
                    edited = edit_document(sides, round_no)
                if name in ("lint --staged", "push") and not edited:
                    seen[name].append([{"error": "the pull left no runbook to edit"}] * 2)
                    continue
                seen[name].append(both(pool, sides, round_no, step, argv))
    if sys.stderr.isatty():
        print(file=sys.stderr)
    return {name: [smallest([r[n] for r in rounds]) for n in range(2)] for name, rounds in seen.items()}


def smallest(rounds):
    """The smallest of each number, without the warm-up; a failure in any round is a failure."""
    failed = [r for r in rounds if "error" in r]
    return failed[0] if failed else {k: min(r[k] for r in rounds[1:]) for k in rounds[0]}


def agent_calls(log, name):
    """How many times agents ran the command in the last 7 days, on any card."""
    command, _, flag = name.partition(" --")
    since, n = (datetime.now(timezone.utc) - timedelta(days=7)).strftime("%Y-%m-%dT%H:%M:%S"), 0
    if not os.path.exists(log):
        return "?"
    with open(log, encoding="utf-8", errors="replace") as f:
        for l in f:
            try:
                r = json.loads(l)
            except ValueError:
                continue
            n += (r.get("ts", "") >= since and r.get("cmd") == command and r.get("actor", "").startswith("agent")
                  and not r.get("bg") and (not flag or flag in (r.get("flags") or [])))
    return n


def compare(before, after):
    began = time.monotonic()
    if system != "Darwin":
        raise Stop("the measure needs macOS: its instruction counter and its sandbox")
    default = before is None
    before = git(root, "rev-parse", "--verify", f"{before}^{{commit}}") if before else git(root, "merge-base", "HEAD", "origin/main")
    after = after and git(root, "rev-parse", "--verify", f"{after}^{{commit}}")
    project = (config_value(f"{root}/.cernerc", "project_id") or [""])[0]
    cache = os.path.join(os.environ.get("CERNE_CACHE_DIR") or os.path.expanduser("~/Library/Caches/cerne"), project)
    if not project or not os.path.isdir(f"{cache}/repo/.git"):
        raise Stop(f"no copy of the base at {cache}/repo: run cerne pull")
    work = os.path.realpath(tempfile.mkdtemp(prefix="compare-speed-"))

    def interrupted(number, _):
        kill_commands(work)  # else the round would wait for the ones running
        sys.exit(128 + number)

    for s in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        signal.signal(s, interrupted)
    try:
        with ThreadPoolExecutor(3) as pool:
            copied = pool.submit(copy_base, cache, f"{work}/base")
            bins = list(pool.map(lambda side: build(work, *side), [("before", before), ("after", after)]))
            if default and same_bytes(*bins):
                raise Stop(f"nothing to compare: this checkout builds the same cerne as {before[:12]}")
            copied.result()
            sides = list(pool.map(lambda name: make_side(work, name, project, f"{work}/base"), ("before", "after")))
        for side, binary in zip(sides, bins):
            os.rename(binary, f"{side}/bin/cerne")
            check_copy(side)
            check_sandbox(side)
        measured = measure(sides, f"{work}/base/repo")
        rows = [{"command": name, "before": b, "after": a, "calls": agent_calls(f"{work}/base/calllog.ndjson", name)}
                for name, (b, a) in measured.items()]
        print(f"before {before[:12]}, after {after[:12] if after else 'this checkout'}, {time.monotonic() - began:.0f}s in all")
        return judge(rows)
    finally:
        remove(work)


def kill_commands(folder):
    """Kill what runs from or on a folder of this round, what cerne left in the background included."""
    subprocess.run(["pkill", "-KILL", "-f", f"{folder}/"], capture_output=True)


def remove(work):
    """Remove the copies, also when the person insists on Ctrl-C."""
    for s in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        signal.signal(s, signal.SIG_IGN)
    for _ in range(5):
        kill_commands(work)  # one still running would write the folder again
        shutil.rmtree(work, ignore_errors=True)
        if not os.path.exists(work):
            return
        time.sleep(0.5)
    print(f"could not remove {work}", file=sys.stderr)


def main():
    ap = argparse.ArgumentParser(prog="scripts/compare-speed.sh")
    ap.add_argument("before", nargs="?")
    ap.add_argument("after", nargs="?")
    ap.add_argument("--judge", metavar="rows.json", help="only decide, with ready numbers")
    ap.add_argument("--check-copy", metavar="dir", help="only check that a copy points at itself")
    args = ap.parse_args(sys.argv[3:])
    if args.judge:
        with open(args.judge, encoding="utf-8") as f:
            return judge(json.load(f))
    if args.check_copy:
        return check_copy(args.check_copy)
    return compare(args.before, args.after)


try:
    sys.exit(main())
except KeyboardInterrupt:
    sys.exit(130)
except Stop as e:
    print(f"compare-speed: {e}", file=sys.stderr)
    sys.exit(2)
except Exception:  # python exits 1 by itself, and 1 means a command got worse
    traceback.print_exc()
    sys.exit(2)
PY
