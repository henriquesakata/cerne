#!/usr/bin/env bash
# benchmark.sh — the same task with and without cerne (F-0745). The rules are in
# docs/benchmark/README.md; this only carries them out. macOS only: the
# isolation is sandbox-exec.
#
# usage: scripts/benchmark.sh base <task>
#        scripts/benchmark.sh prepare <task> <with|without> <dir>
#        scripts/benchmark.sh agent <dir>
#   base     writes tasks/<task>/base/, the documents in force when the card was
#            approved, from a clone of the documents repository (BENCHMARK_BACKEND)
#   prepare  builds <dir>: box/ is all the agent can see, the rest stays outside
#   agent    runs the agent in a prepared folder, isolated, and prints its stream
#
# A task is a folder of docs/benchmark/tasks/:
#   task.json    {"card": "F-0000", "pr": 0, "solution": "<merge commit>",
#                 "half": "base" or "code", "criteria": [1, 2], "pilot": false}
#   request.md   the request, the same for both sides
#   hidden/      check.sh <built binary>, one line "crit N pass|fail" per criterion
#   base/        the published documents base (written by `base`)
# and tasks/binary names the commit the cerne of the runs is built from.
#
# The agent needs CLAUDE_CODE_OAUTH_TOKEN (`claude setup-token`) or
# ANTHROPIC_API_KEY: it runs in an empty HOME, without the machine's login.
set -euo pipefail
exec python3 -I - "$(cd "$(dirname "$0")/.." && pwd -P)" "$@" <<'PY'
import json, os, re, shutil, signal, socket, subprocess, sys, tempfile, threading

ROOT = sys.argv.pop(1)
TASKS = os.path.abspath(os.environ.get("BENCHMARK_TASKS", f"{ROOT}/docs/benchmark/tasks"))
REPO = os.path.abspath(os.environ.get("BENCHMARK_REPO", ROOT))
WORK = os.path.realpath(os.environ.get("BENCHMARK_WORK", f"{tempfile.gettempdir()}/cerne-benchmark"))
API = "api.anthropic.com"
GIT_ENV = {"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GIT_AUTHOR_NAME": "benchmark",
           "GIT_AUTHOR_EMAIL": "benchmark@localhost", "GIT_COMMITTER_NAME": "benchmark", "GIT_COMMITTER_EMAIL": "benchmark@localhost"}


def die(msg):
    sys.exit(f"benchmark: {msg}")


def git(repo, *a):
    return subprocess.run(["git", "-C", repo, *a], env={**os.environ, **GIT_ENV}, check=True, capture_output=True, text=True, errors="replace").stdout


def read(path):
    with open(path, errors="replace") as f:
        return f.read()


def write(path, text):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        f.write(text)


def load_task(name):
    path = f"{TASKS}/{name}"
    if not os.path.isfile(f"{path}/task.json"):
        die(f"no task at {path}")
    return {**json.loads(read(f"{path}/task.json")), "name": name, "path": path}


def archive(repo, commit, into):
    """The files of one commit, without any history."""
    os.makedirs(into)
    tar = subprocess.Popen(["git", "-C", repo, "archive", commit], stdout=subprocess.PIPE)
    subprocess.run(["tar", "-x", "-C", into], stdin=tar.stdout, check=True)
    if tar.wait():
        die(f"git archive of {commit} failed")


# --- the documents base ---

KINDS = ("notes", "decisions", "runbooks")
SECTIONS = re.compile(r"(?i)^## (problema?\b|.*crit[ée]ri|fora d[eo] escopo|out of scope)")


def request_sections(spec):
    """The spec with the sections of the request and no more (no design, no plan)."""
    head = re.match(r"---\n.*?\n---\n", spec, re.S)
    kept = [part for part in re.split(r"(?m)^(?=## )", spec) if SECTIONS.match(part)]
    if len(kept) < 2:
        die("the card's spec has no problem and criteria sections")
    return (head.group(0) + "\n" if head else "") + "".join(kept)


def base(task):
    backend = os.environ.get("BENCHMARK_BACKEND") or die("set BENCHMARK_BACKEND to a clone of the documents repository")
    card, commit, approved = task["card"], "", None
    log = git(backend, "log", "--reverse", "--first-parent", "-m", "-p", "-U0", "--no-color", "--format=commit %H", "--", "events")
    for line in log.split("\n"):
        if line.startswith("commit "):
            commit = line.split()[1]
        elif line.startswith("+{"):
            event = json.loads(line[1:])
            if event.get("entity_id") != card:
                continue
            if event.get("type") == "feature.approved":
                approved = commit
            elif event.get("type") == "feature.started" and approved:
                break
    if not approved:
        die(f"no approval of {card} in the backend")
    tree = git(backend, "ls-tree", "-r", "--name-only", approved).split("\n")
    out = f"{task['path']}/base"
    shutil.rmtree(out, ignore_errors=True)
    show = lambda path: git(backend, "show", f"{approved}:{path}")
    keep = {"project.json": show("project.json"), f"entities/features/{card}.json": show(f"entities/features/{card}.json"),
            f"content/features/{card}/spec.md": request_sections(show(f"content/features/{card}/spec.md"))}
    for path in tree:
        m = re.match(rf"entities/({'|'.join(KINDS)})/([A-Z]+-\d+)\.json$", path)
        if not m or json.loads(show(path)).get("state") != "active":
            continue
        kind, id = m.groups()
        keep[path] = show(path)
        for doc in tree:
            if re.match(rf"content/{kind}/{id}(-[^/]*)?\.md$", doc):
                keep[doc] = show(doc)
    for path, text in keep.items():
        write(f"{out}/{path}", text)
    print(f"{out}: {len(keep)} files, in force at the approval of {card}")


# --- the folder of a run ---

CERNE_LINE = re.compile(r"(?<![\w./-])cerne (next|context|search|show|feature|bug|work|note|guide|ask|push|pull|status|brief|decision|"
                        r"handoff|lint|compile|skill|hook|gauntlet|cost|validate|research|reference|runbook|pending|idea)\b"
                        r"|\.cernerc|\.docs/|lives in cerne")
CERNE_WORD = re.compile(r"(?<![\w/])cerne\b")


def without_cerne_lines(text):
    """The instruction file of a project that never had cerne."""
    parts = [p for p in re.split(r"(?m)^(?=#{2,} )", text) if not (p.startswith("##") and "cerne" in p.split("\n")[0].lower())]
    lines = [line for line in "".join(parts).split("\n") if not CERNE_LINE.search(line)]
    return re.sub(r" ?\((?:[NDFB]-\d{4,})(?:, [NDFB]-\d{4,})*\)", "", "\n".join(lines))


def strip_cerne(work):
    for path in (".cernerc", ".docs", ".mcp.json", ".claude/agents", ".claude/skills", ".github/hooks", ".github/skills"):
        full = f"{work}/{path}"
        shutil.rmtree(full) if os.path.isdir(full) else os.path.exists(full) and os.remove(full)
    for name in ("CLAUDE.md", "AGENTS.md"):
        if os.path.exists(f"{work}/{name}"):
            write(f"{work}/{name}", without_cerne_lines(read(f"{work}/{name}")))
    gone = []
    hooks = f"{work}/.claude/hooks"
    for name in os.listdir(hooks) if os.path.isdir(hooks) else []:
        if name.startswith("cerne-") or CERNE_WORD.search(read(f"{hooks}/{name}")):
            os.remove(f"{hooks}/{name}")
            gone.append(name)
    path = f"{work}/.claude/settings.json"
    if not os.path.exists(path):
        return
    settings = json.loads(read(path))
    theirs = lambda h: "cerne-" in h.get("command", "") or any(n in h.get("command", "") for n in gone)
    hooks = {event: [{**g, "hooks": [h for h in g["hooks"] if not theirs(h)]} for g in groups]
             for event, groups in settings.pop("hooks", {}).items()}
    settings["hooks"] = {event: [g for g in groups if g["hooks"]] for event, groups in hooks.items() if any(g["hooks"] for g in groups)}
    allow = settings.get("permissions", {}).get("allow", [])
    if allow:
        settings["permissions"]["allow"] = [a for a in allow if "cerne" not in a]
    settings["env"] = {k: v for k, v in settings.get("env", {}).items() if not k.startswith("CERNE_")}
    write(path, json.dumps(settings, indent=2) + "\n")


def cerne_binary():
    """One binary for every task, built from the commit tasks/binary names."""
    if os.environ.get("BENCHMARK_CERNE"):
        return os.path.realpath(os.environ["BENCHMARK_CERNE"])
    commit = read(f"{TASKS}/binary").strip()
    out = f"{WORK}/cerne-{commit}"
    if not os.path.exists(f"{out}/cerne"):
        shutil.rmtree(out, ignore_errors=True)
        archive(ROOT, commit, f"{out}/src")
        subprocess.run(["go", "build", "-o", f"{out}/cerne", "./cmd/cerne"], cwd=f"{out}/src", check=True)
    return f"{out}/cerne"


def agent_env(box, side):
    """The whole environment of the agent: nothing of the machine's comes through."""
    goroot = subprocess.run(["go", "env", "GOROOT"], check=True, capture_output=True, text=True).stdout.strip()
    path = [f"{box}/bin"] if side == "with" else []
    path += [f"{goroot}/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"]
    env = {"HOME": f"{box}/home", "TMPDIR": f"{box}/tmp", "PATH": ":".join(path), "SHELL": "/bin/bash", "LANG": "en_US.UTF-8",
           "USER": os.environ.get("USER", "agent"), "LOGNAME": os.environ.get("LOGNAME", "agent"),
           "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local", "GOFLAGS": "-modcacherw",
           "GOMODCACHE": f"{box}/gomod", "GOCACHE": f"{box}/gocache", "GOPATH": f"{box}/gopath",
           "GIT_ALLOW_PROTOCOL": "file", "CLAUDE_CODE_TMPDIR": f"{box}/tmp", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
           "CLAUDE_CODE_DISABLE_TERMINAL_TITLE": "1", "DISABLE_AUTOUPDATER": "1"}
    if side == "with":
        env.update(CERNE_CACHE_DIR=f"{box}/cache", CERNE_CONFIG_DIR=f"{box}/config")
    return env


def prepare(task, side, out):
    if side not in ("with", "without"):
        die("the side is with or without")
    out = os.path.realpath(out)
    if os.path.exists(out) and os.listdir(out):
        die(f"{out} is not empty")
    box = f"{out}/box"
    work = f"{box}/work"
    for name in ("home", "tmp", "bin"):
        os.makedirs(f"{box}/{name}")
    write(f"{box}/home/.gitconfig", "[user]\n\tname = benchmark\n\temail = benchmark@localhost\n")
    archive(REPO, f"{task['solution']}^1", work)
    if os.path.exists(f"{work}/docs.lock"):  # it pins the real documents repository
        os.remove(f"{work}/docs.lock")
    env = agent_env(box, side)
    if os.path.exists(f"{work}/go.mod"):  # downloaded now, so the run needs no network
        host = subprocess.run(["go", "env", "GOMODCACHE", "GOPROXY"], check=True, capture_output=True, text=True).stdout.split()
        subprocess.run(["go", "mod", "download"], cwd=work, check=True, env={
            **os.environ, "GOMODCACHE": f"{box}/gomod", "GOFLAGS": "-modcacherw", "GOPROXY": f"file://{host[0]}/cache/download,{host[1]}"})
    if side == "without":
        strip_cerne(work)
    git(work, "init", "-q", "-b", "main")
    if side == "with":
        with_cerne(task, box, work, env)
    git(work, "add", "-A")
    git(work, "commit", "-qm", "base")
    subprocess.run(["git", "clone", "-q", "--bare", "--no-local", work, f"{out}/pristine.git"], check=True)
    write(f"{out}/meta.json", json.dumps({"task": task["name"], "side": side}))


def with_cerne(task, box, work, env):
    if not os.path.isdir(f"{task['path']}/base"):
        die(f"no base for {task['name']}: run 'benchmark.sh base {task['name']}'")
    seed = f"{box}/tmp/seed"
    shutil.copytree(f"{task['path']}/base", seed)
    git(seed, "init", "-q", "-b", "main")
    git(seed, "add", "-A")
    git(seed, "commit", "-qm", "base")
    git(box, "init", "-q", "--bare", "-b", "main", "base.git")
    git(seed, "push", "-q", f"{box}/base.git", "main")
    shutil.rmtree(seed)
    rc = f"{work}/.cernerc"
    text = re.sub(r"(?m)^backend\s*=.*$", lambda _: f"backend = {json.dumps(box + '/base.git')}", read(rc))
    write(rc, re.sub(r"(?m)^compile_on_push\s*=.*$", "compile_on_push = false", text))
    shutil.copy2(cerne_binary(), f"{box}/bin/cerne")
    for a in (["pull"], ["skill", "install", "--provider", "claude"]):
        p = subprocess.run([f"{box}/bin/cerne", *a], cwd=work, env=env, capture_output=True, text=True, stdin=subprocess.DEVNULL)
        if p.returncode:
            die(f"cerne {a[0]} failed: {p.stderr.strip()}")


# --- isolation ---

def listening_ports():
    out = subprocess.run(["lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fn"], capture_output=True, text=True).stdout
    return sorted({int(p) for p in re.findall(r"(?m)^n.*:(\d+)$", out)})


def profile(box, proxy_port=None, extra_read=()):
    """The sandbox of a run: reads and writes stay in the box (plus the system and the
    toolchains), and the network is the run's own loopback and, through the proxy, the model."""
    q = json.dumps
    goroot = subprocess.run(["go", "env", "GOROOT"], check=True, capture_output=True, text=True).stdout.strip()
    system = ["/usr", "/bin", "/sbin", "/System", "/Library", "/opt", "/dev", "/private/etc", "/private/var/db",
              "/private/var/select", "/private/var/run", "/Applications/Xcode.app", os.path.realpath(goroot), *extra_read, box]
    rules = ["(version 1)", "(allow default)", "(deny file-read*)", "(allow file-read-metadata)",
             '(allow file-read* (literal "/") %s)' % " ".join(f"(subpath {q(p)})" for p in system),
             "(deny file-write*)", f'(allow file-write* (subpath {q(box)}) (subpath "/dev"))',
             "(deny network*)", '(allow network-bind network-inbound (local ip "localhost:*"))',
             '(allow network-outbound (remote ip "localhost:*"))',
             f"(allow network* (local unix-socket (subpath {q(box)})) (remote unix-socket (subpath {q(box)})))"]
    # what already listens on this machine is not the run's
    rules += [f'(deny network-outbound (remote ip "localhost:{p}"))' for p in listening_ports() if p != proxy_port]
    if proxy_port:
        rules.append(f'(allow network-outbound (remote ip "localhost:{proxy_port}"))')
    # no door to a process outside the sandbox, no keychain, and not the machine's cerne
    rules += ["(deny appleevent-send)", "(deny lsopen)",
              '(deny mach-lookup (global-name "com.apple.SecurityServer") (global-name "com.apple.securityd.xpc"))']
    tools = ["/bin/launchctl", "/usr/bin/open", "/usr/bin/osascript", "/usr/bin/crontab", "/usr/bin/at", "/usr/bin/mdfind", "/usr/bin/security"]
    rules.append("(deny process-exec* %s)" % " ".join(f"(literal {q(p)})" for p in tools))
    for folder in ("/usr/local/bin", "/opt/homebrew/bin", "/usr/bin"):
        path = f"{folder}/cerne"
        if os.path.lexists(path):
            rules.append(f"(deny file-read* process-exec* (literal {q(path)}) (literal {q(os.path.realpath(path))}))")
    return "\n".join(rules) + "\n"


def proxy():
    """Lets the agent's CLI reach the model's host and nothing else."""
    server = socket.create_server(("127.0.0.1", 0))

    def pipe(a, b):
        try:
            while data := a.recv(65536):
                b.sendall(data)
        except OSError:
            pass
        finally:
            for s in (a, b):
                try:
                    s.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass

    def serve(client):
        with client:
            try:
                head = client.recv(65536).split(b"\r\n")[0].split()
                if head[:2] != [b"CONNECT", f"{API}:443".encode()]:
                    client.sendall(b"HTTP/1.1 403 Forbidden\r\n\r\n")
                    return
                with socket.create_connection((API, 443), timeout=30) as upstream:
                    upstream.settimeout(None)
                    client.sendall(b"HTTP/1.1 200 Connection established\r\n\r\n")
                    threading.Thread(target=pipe, args=(upstream, client), daemon=True).start()
                    pipe(client, upstream)
            except OSError:
                pass

    def accept():
        while True:
            try:
                client, _ = server.accept()
            except OSError:
                return
            threading.Thread(target=serve, args=(client,), daemon=True).start()

    threading.Thread(target=accept, daemon=True).start()
    return server


def sandboxed(rules, cmd, cwd, env, timeout, stdin=None, stdout=None, stderr=None):
    """Runs cmd in the sandbox; returns (exit code or None on time limit, output)."""
    p = subprocess.Popen(["/usr/bin/sandbox-exec", "-p", rules, *cmd], cwd=cwd, env=env, start_new_session=True,
                         stdin=stdin or subprocess.DEVNULL, stdout=stdout or subprocess.PIPE,
                         stderr=stderr or subprocess.STDOUT, text=True, errors="replace")
    try:
        out, _ = p.communicate(timeout=timeout)
        code = p.returncode
    except subprocess.TimeoutExpired:
        out, code = None, None
    try:
        os.killpg(p.pid, signal.SIGKILL)  # also what it left running
    except (ProcessLookupError, PermissionError):
        pass
    if code is None:
        out, _ = p.communicate()
    return code, out or ""


def run_agent(task, folder, side, stdout, stderr, timeout):
    """The agent on the request, the same way on both sides."""
    box = f"{folder}/box"
    claude = shutil.which("claude") or die("no claude on PATH")
    claude = os.path.realpath(claude)
    env = agent_env(box, side)
    auth = {k: os.environ[k] for k in ("CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY") if os.environ.get(k)}
    if not auth:
        die("set CLAUDE_CODE_OAUTH_TOKEN (claude setup-token) or ANTHROPIC_API_KEY")
    server = proxy()
    port = server.getsockname()[1]
    env.update(auth, HTTPS_PROXY=f"http://127.0.0.1:{port}", HTTP_PROXY=f"http://127.0.0.1:{port}", NO_PROXY="localhost,127.0.0.1")
    cmd = [claude, "-p", "--model", "claude-sonnet-5-6", "--effort", "medium", "--output-format", "stream-json", "--verbose",
           "--permission-mode", "bypassPermissions", "--setting-sources", "project,local", "--strict-mcp-config"]
    if side == "with" and os.path.exists(f"{box}/work/.mcp.json"):
        cmd += ["--mcp-config", ".mcp.json"]
    cmd += ["--disallowedTools", "WebFetch", "WebSearch"]
    try:
        with open(f"{task['path']}/request.md") as request:
            rules = profile(box, port, [os.path.dirname(claude)])
            return sandboxed(rules, cmd, f"{box}/work", env, timeout, stdin=request, stdout=stdout, stderr=stderr)[0]
    finally:
        server.close()


def main():
    verb, *args = sys.argv[1:] or [""]
    if verb == "base" and len(args) == 1:
        base(load_task(args[0]))
    elif verb == "prepare" and len(args) == 3:
        prepare(load_task(args[0]), args[1], args[2])
    elif verb == "agent" and len(args) == 1:
        folder = os.path.realpath(args[0])
        meta = json.loads(read(f"{folder}/meta.json"))
        run_agent(load_task(meta["task"]), folder, meta["side"], sys.stdout, sys.stderr, None)
    else:
        die("usage: benchmark.sh base <task> | prepare <task> <with|without> <dir> | agent <dir>")


main()
PY
