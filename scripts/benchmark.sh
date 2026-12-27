#!/usr/bin/env bash
# benchmark.sh — the same task with and without cerne (F-0745). The rules are in
# docs/benchmark/README.md; this only carries them out. macOS only: the
# isolation is sandbox-exec.
#
# usage: scripts/benchmark.sh base <task>
#        scripts/benchmark.sh prepare <task> <with|without> <dir>
#        scripts/benchmark.sh agent <dir>
#        scripts/benchmark.sh run <task> <with|without> <n>
#        scripts/benchmark.sh round
#        scripts/benchmark.sh pilot
#        scripts/benchmark.sh check <task>
#        scripts/benchmark.sh suite <task> <with|without> [go test args]
#   base     writes tasks/<task>/base/, the documents in force when the card was
#            approved, from a clone of the documents repository (BENCHMARK_BACKEND);
#            the card's spec there is request.md up to "## Build and test", and
#            every line of that part has to be a line of the card's spec
#   prepare  builds <dir>: box/ is all the agent can see, the rest stays outside
#   agent    runs the agent in a prepared folder, isolated, and prints its stream
#   run      prepares, runs and grades repetition n, and adds one line to
#            docs/benchmark/runs.ndjson (pilot.ndjson for a pilot task)
#   round    every pair of every task but the pilot's, the two sides at once, in
#            the protocol's order; run it again to resume or to repeat a failure
#   pilot    the same for the pilot tasks, first repetition only
#            (run, round and pilot try the login first, with one short answer)
#   check    grades the real delivery and the commit before it, with no agent: exit 0
#            only when every criterion passes on the first and fails on the second,
#            and the commit before breaks no project rule
#   suite    prepares a side and runs the project's tests (default ./...) in the
#            agent's environment and sandbox, with no model: prints the red tests
#            and the minutes of each package, exit 0 only when all is green
#
# The run folders, transcripts included, stay under BENCHMARK_WORK (default
# $TMPDIR/cerne-benchmark): read them there, never publish them. BENCHMARK_OUT
# moves the record, BENCHMARK_TIMEOUT (seconds) the time limit.
#
# A task is a folder of docs/benchmark/tasks/:
#   task.json    {"card": "F-0000", "pr": 0, "solution": "<merge commit>",
#                 "criteria": [1, 2], "pilot": false}
#                card is a feature or a bug; the code starts at <solution>^1, and
#                the cerne of the side that has it is built from that commit
#   request.md   the request, the same for both sides
#   hidden/      check.sh <built binary>, one line "crit N pass|fail" per criterion
#   base/        the published documents base (written by `base`)
# BENCHMARK_CERNE (tests) is a built binary used instead of the ones built here.
#
# The agent runs in an empty HOME, without the machine's login: put
# CLAUDE_CODE_OAUTH_TOKEN (`claude setup-token`) or ANTHROPIC_API_KEY in the
# environment of this script, typed at a silent prompt so it reaches no file,
# argument or shell history:
#   read -rs CLAUDE_CODE_OAUTH_TOKEN && export CLAUDE_CODE_OAUTH_TOKEN
# The CLI gets it through a pipe it reads once, never through its environment.
set -euo pipefail
exec python3 -I - "$(cd "$(dirname "$0")/.." && pwd -P)" "$@" <<'PY'
import contextlib, hashlib, json, os, re, shutil, signal, socket, subprocess, sys, tempfile, threading, time
from concurrent.futures import ThreadPoolExecutor

ROOT = sys.argv.pop(1)
TASKS = os.path.abspath(os.environ.get("BENCHMARK_TASKS", f"{ROOT}/docs/benchmark/tasks"))
REPO = os.path.abspath(os.environ.get("BENCHMARK_REPO", ROOT))
WORK = os.path.realpath(os.environ.get("BENCHMARK_WORK", f"{tempfile.gettempdir()}/cerne-benchmark"))
OUT = os.path.abspath(os.environ.get("BENCHMARK_OUT", f"{ROOT}/docs/benchmark"))
TIMEOUT = int(os.environ.get("BENCHMARK_TIMEOUT", 90 * 60))
MODEL = "claude-sonnet-5-6"
API = "api.anthropic.com"
SHORT = r"^/private/tmp/(cwo?|cerne-agent)[0-9]+(/|$)"
running, writing = set(), threading.Lock()  # process groups to kill if stopped; the record
# Taken out at once: nothing this script starts inherits the login.
LOGIN = {k: v for k in ("CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY") if (v := os.environ.pop(k, ""))}
DESCRIPTOR = {"CLAUDE_CODE_OAUTH_TOKEN": "CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR",
              "ANTHROPIC_API_KEY": "CLAUDE_CODE_API_KEY_FILE_DESCRIPTOR"}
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


def request_spec(spec, request, title):
    """The card's spec as the base has it: the request's sections and no more, under the
    card's front matter. Each line of them has to be the card's own."""
    part, build, _ = request.partition("\n## Build and test")
    if not build:
        die("request.md has no \"## Build and test\" section")
    head = re.match(r"---\n.*?\n---\n", spec, re.S)
    own = {line.rstrip() for line in spec[head.end() if head else 0:].split("\n") if not re.match(r"(Barra|Bar):", line)}
    lines = part.split("\n")
    if lines[0].rstrip() == f"# {title}":  # a spec may have no H1, and the request still names the card
        del lines[0]
    if other := [line for line in lines if line.strip() and line.rstrip() not in own]:
        die("these lines of request.md are not lines of the card's spec:\n" + "\n".join(other))
    return (head.group(0) + "\n" if head else "") + part.rstrip() + "\n"


def base(task):
    backend = os.environ.get("BENCHMARK_BACKEND") or die("set BENCHMARK_BACKEND to a clone of the documents repository")
    card, commit, approved = task["card"], "", None
    bug, created = card.startswith("B-"), None
    log = git(backend, "log", "--reverse", "--first-parent", "-m", "-p", "-U0", "--no-color", "--format=commit %H", "--", "events")
    for line in log.split("\n"):
        if line.startswith("commit "):
            commit = line.split()[1]
        elif line.startswith("+{"):
            event = json.loads(line[1:])
            if event.get("entity_id") != card:
                continue
            if bug:  # no approval: its report is one, so what was in force when the work started
                if event.get("type") == "feature.started":
                    approved = commit
                    break
                if event.get("type") == "feature.created":
                    created = commit
            elif event.get("type") == "feature.approved":
                approved = commit
            elif event.get("type") == "feature.started" and approved:
                break
    approved = approved or created
    if not approved:
        die(f"no {'report' if bug else 'approval'} of {card} in the backend")
    tree = git(backend, "ls-tree", "-r", "--name-only", approved).split("\n")
    out = f"{task['path']}/base"
    show = lambda path: git(backend, "show", f"{approved}:{path}")
    entity = show(f"entities/features/{card}.json")
    if bug:
        entity = json.dumps({**json.loads(entity), "state": "approved"}, indent=2) + "\n"
    keep = {"project.json": show("project.json"), f"entities/features/{card}.json": entity,
            f"content/features/{card}/spec.md": request_spec(show(f"content/features/{card}/spec.md"), read(f"{task['path']}/request.md"),
                                                             json.loads(entity)["title"])}
    for path in tree:
        m = re.match(rf"entities/({'|'.join(KINDS)})/([A-Z]+-\d+)\.json$", path)
        if not m or json.loads(show(path)).get("state") != "active":
            continue
        kind, id = m.groups()
        keep[path] = show(path)
        for doc in tree:
            if re.match(rf"content/{kind}/{id}(-[^/]*)?\.md$", doc):
                keep[doc] = show(doc)
    shutil.rmtree(out, ignore_errors=True)  # only now: a refused request leaves the last base
    for path, text in keep.items():
        write(f"{out}/{path}", text)
    print(f"{out}: {len(keep)} files, in force at the {'start' if bug else 'approval'} of {card}")


# --- the folder of a run ---

HOW_TO = re.compile(r"(?<![\w./-])cerne (next|context|search|show|feature|bug|work|note|ask|push|pull|status|brief|decision|"
                    r"handoff|lint|compile|skill|hook|gauntlet|cost|validate|research|reference|runbook|pending|idea|import)\b"
                    r"|ask `cerne guide|How to do anything else|cerne-docs|lives in cerne")
CERNE_WORD = re.compile(r"(?<![\w/])cerne\b")


def without_cerne_lines(text):
    """The instruction file of a project that never had cerne: the sections and sentences on
    how to work with it go; the rules about the product stay (its architecture, whole)."""
    out = []
    for part in re.split(r"(?m)^(?=#{2,} )", text):
        head = part.split("\n")[0].lower()
        if head.startswith("## architecture"):
            out.append(part)
        elif not (head.startswith("##") and "cerne" in head):
            lines = []
            for line in part.split("\n"):
                marker = re.match(r"\s*(?:[-*] |\d+\. )?", line).group(0)
                sentences = re.split(r"(?<=[.!?])\s+(?=[A-Z`*])", line[len(marker):])
                # one that points into the source is a rule on building the product
                kept = [s for s in sentences if "internal/" in s or not HOW_TO.search(s)]
                if len(kept) == len(sentences):
                    lines.append(line)
                elif kept:
                    lines.append(marker + " ".join(kept))
            out.append("\n".join(lines))
    return re.sub(r" ?\((?:note )?[NDFBE]-\d{4,}(?:, [NDFBE]-\d{4,})*\)", "", "".join(out))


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


building = threading.Lock()


def built(repo, commit):
    """cerne of one commit, built once."""
    commit = git(repo, "rev-parse", "--short=12", commit).strip()
    out = f"{WORK}/cerne-{commit}"
    with building:
        if not os.path.exists(f"{out}/cerne"):
            shutil.rmtree(out, ignore_errors=True)
            archive(repo, commit, f"{out}/src")
            subprocess.run(["go", "build", "-ldflags=-s -w", "-o", f"{out}/cerne.part", "./cmd/cerne"], cwd=f"{out}/src", check=True)
            os.rename(f"{out}/cerne.part", f"{out}/cerne")
    return f"{out}/cerne"


def cerne_binary(repo, commit):
    given = os.environ.get("BENCHMARK_CERNE")
    return os.path.realpath(given) if given else built(repo, commit)


def toolchain():
    """The C compiler and git themselves, and the SDK. Apple's shims in /usr/bin write a
    cache outside the box, which the sandbox refuses, and then the link fails."""
    find = lambda *a: subprocess.run(["xcrun", *a], check=True, capture_output=True, text=True).stdout.strip()
    clang, git_, sdk = find("-f", "clang"), find("-f", "git"), find("--show-sdk-path")
    return list(dict.fromkeys(map(os.path.dirname, (clang, git_)))), sdk, f"{clang} -isysroot {sdk}"


def agent_env(box, side):
    """The whole environment of the agent: nothing of the machine's comes through."""
    goroot = subprocess.run(["go", "env", "GOROOT"], check=True, capture_output=True, text=True).stdout.strip()
    tools, sdk, cc = toolchain()
    path = [f"{box}/bin"] if side == "with" else []
    path += [f"{goroot}/bin", *tools, "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"]
    # Apple's git cannot tell where it is when run through a link, and then looks for its programs in an Xcode that is not there
    exec_path = subprocess.run(["xcrun", "git", "--exec-path"], check=True, capture_output=True, text=True).stdout.strip()
    env = {"GIT_EXEC_PATH": exec_path, "HOME": f"{box}/home", "TMPDIR": f"{box}/tmp", "PATH": ":".join(path), "SHELL": "/bin/bash", "LANG": "en_US.UTF-8",
           "USER": os.environ.get("USER", "agent"), "LOGNAME": os.environ.get("LOGNAME", "agent"),
           "CLAUDE_CODE_TMPDIR": f"{box}/tmp", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
           "CLAUDE_CODE_DISABLE_TERMINAL_TITLE": "1", "DISABLE_AUTOUPDATER": "1", "SDKROOT": sdk}
    if side == "with":
        env.update(CERNE_CACHE_DIR=f"{box}/cache", CERNE_CONFIG_DIR=f"{box}/config")
    return {**env, **GO_SETTINGS, "CC": cc}


# These read the repository's own .cernerc and .claude/agents, which one side does not have:
# skipped on both, so that no side starts from a red suite.
SKIPPED = "^(TestRepoCernercDeliveryForge|TestRepoDeclaresEnglishCLI|TestReviewerProfileReadsWithoutCheckout)$"
# In the environment and in Go's own file: scripts/preflight.sh strips the first.
GO_SETTINGS = {"GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local", "GOFLAGS": f"-modcacherw -skip={SKIPPED}"}


def go_home(home, work, **more):
    """Go under HOME, with the modules of `work` downloaded now, so nothing needs the network later."""
    write(f"{home}/Library/Application Support/go/env", "".join(f"{k}={v}\n" for k, v in {**GO_SETTINGS, "CC": toolchain()[2], **more}.items()))
    if not os.path.exists(f"{work}/go.mod"):
        return
    modules = more.get("GOMODCACHE", f"{home}/go/pkg/mod")
    host = subprocess.run(["go", "env", "GOMODCACHE", "GOPROXY"], check=True, capture_output=True, text=True).stdout.split()
    subprocess.run(["go", "mod", "download"], cwd=work, check=True, env={
        **os.environ, "GOMODCACHE": modules, "GOFLAGS": "-modcacherw", "GOPROXY": f"file://{host[0]}/cache/download,{host[1]}"})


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
    write(f"{box}/home/.bash_profile", f"export PATH='{env['PATH']}'\n")  # a login shell reorders it
    go_home(f"{box}/home", work)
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
    shutil.copy2(cerne_binary(REPO, f"{task['solution']}^1"), f"{box}/bin/cerne")
    # ours, outside the work tree: some of the starting commits have no .mcp.json
    server = {"type": "stdio", "command": f"{box}/bin/cerne", "args": ["mcp"]}
    write(f"{box}/mcp.json", json.dumps({"mcpServers": {"cerne": server}}))
    for a in (["pull"], ["skill", "install", "--provider", "claude"]):
        p = subprocess.run([f"{box}/bin/cerne", *a], cwd=work, env=env, capture_output=True, text=True, stdin=subprocess.DEVNULL)
        if p.returncode:
            die(f"cerne {a[0]} failed: {p.stderr.strip()}")


# --- isolation ---

def listening_ports():
    out = subprocess.run(["lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fn"], capture_output=True, text=True).stdout
    return sorted({int(p) for p in re.findall(r"(?m)^n.*:(\d+)$", out)})


def profile(box, proxy_port=None, extra_read=(), extra_write=()):
    """The sandbox of a run: reads and writes stay in the box (plus the system and the
    toolchains), and the network is the run's own loopback and, through the proxy, the model."""
    q = json.dumps
    goroot = subprocess.run(["go", "env", "GOROOT"], check=True, capture_output=True, text=True).stdout.strip()
    system = ["/usr", "/bin", "/sbin", "/System", "/Library", "/opt", "/dev", "/private/etc", "/private/var/db",
              "/private/var/select", "/private/var/run", "/Applications/Xcode.app", os.path.realpath(goroot), *extra_read, *extra_write, box]
    user_tmp = os.path.realpath(subprocess.run(["getconf", "DARWIN_USER_TEMP_DIR"], check=True, capture_output=True, text=True).stdout.strip())
    rules = ["(version 1)", "(allow default)", "(deny file-read*)", "(allow file-read-metadata)",
             '(allow file-read* (literal "/") %s)' % " ".join(f"(subpath {q(p)})" for p in system),
             "(deny file-write*)", '(allow file-write* %s (subpath "/dev"))' % " ".join(f"(subpath {q(p)})" for p in (box, *extra_write)),
             "(deny network*)", '(allow network-bind network-inbound (local ip "localhost:*"))',
             '(allow network-outbound (remote ip "localhost:*"))',
             f"(allow network* (local unix-socket (subpath {q(box)})) (remote unix-socket (subpath {q(box)})))",
             # cerne's tests put sockets under /tmp, for the path limit: those folders and no other
             f'(allow file-read* file-write* (regex #"{SHORT}"))',
             f'(allow network* (local unix-socket (regex #"{SHORT}")) (remote unix-socket (regex #"{SHORT}")))']
    # macOS's mktemp with no template ignores TMPDIR: its names, ten random characters in the
    # user's temporary folder, and nothing else there; the folder itself cannot be listed
    rules.append(f'(allow file-read* file-write* (regex #"^{user_tmp}/tmp[.]{"[A-Za-z0-9]" * 10}(/|$)"))')
    # what already listens on this machine is not the run's
    rules += [f'(deny network-outbound (remote ip "localhost:{p}"))' for p in listening_ports() if p != proxy_port]
    if proxy_port:
        rules.append(f'(allow network-outbound (remote ip "localhost:{proxy_port}"))')
    # no door to a process outside the sandbox, no keychain, and not the machine's cerne
    rules += ["(deny appleevent-send)", "(deny lsopen)",
              # nor the arguments and environment of the machine's other processes
              "(deny process-info*)", "(allow process-info* (target same-sandbox))",
              # both rules are needed for that: neither alone stops the sysctl
              '(deny sysctl-read (sysctl-name-regex #"proc"))',
              # nor a way to stop them: a `pkill -f node` of the agent's stays in the box
              "(deny signal)", "(allow signal (target same-sandbox))",
              '(deny mach-lookup (global-name "com.apple.SecurityServer") (global-name "com.apple.securityd.xpc"))']
    tools = ["/bin/launchctl", "/usr/bin/open", "/usr/bin/osascript", "/usr/bin/crontab", "/usr/bin/at", "/usr/bin/mdfind", "/usr/bin/security"]
    rules.append("(deny process-exec* %s)" % " ".join(f"(literal {q(p)})" for p in tools))
    for folder in ("/usr/local/bin", "/opt/homebrew/bin", "/usr/bin"):
        path = f"{folder}/cerne"
        if os.path.lexists(path):
            # the metadata too, by name: else `command -v` finds it, and a hook then fails to run it
            rules.append(f"(deny file-read* file-read-metadata process-exec* (literal {q(path)}) (literal {q(os.path.realpath(path))}))")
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


def sandboxed(rules, cmd, cwd, env, timeout, stdin=None, stdout=None, stderr=None, fds=()):
    """Runs cmd in the sandbox; returns (exit code or None on time limit, output)."""
    p = subprocess.Popen(["/usr/bin/sandbox-exec", "-p", rules, *cmd], cwd=cwd, env=env, start_new_session=True, pass_fds=fds,
                         stdin=stdin or subprocess.DEVNULL, stdout=stdout or subprocess.PIPE,
                         stderr=stderr or subprocess.STDOUT, text=True, errors="replace")
    running.add(p.pid)
    try:
        out, _ = p.communicate(timeout=timeout)
        code = p.returncode
    except subprocess.TimeoutExpired:
        out, code = None, None
    try:
        os.killpg(p.pid, signal.SIGKILL)  # also what it left running
    except (ProcessLookupError, PermissionError):
        pass
    running.discard(p.pid)
    if code is None:
        out, _ = p.communicate()
    return code, out or ""


@contextlib.contextmanager
def agent_box(box, side, claude):
    """The environment and the sandbox of the agent, with the proxy to the model up."""
    with proxy() as server:
        port = server.getsockname()[1]
        env = agent_env(box, side)
        env.update(HTTPS_PROXY=f"http://127.0.0.1:{port}", HTTP_PROXY=f"http://127.0.0.1:{port}", NO_PROXY="localhost,127.0.0.1")
        yield env, profile(box, port, [os.path.dirname(claude)])


def the_claude():
    return os.path.realpath(shutil.which("claude") or die("no claude on PATH"))


def suite(task, side, what):
    """The project's tests where the agent would run them, with no model: what is red here
    is the box's doing or the code's, before any agent."""
    folder = f"{WORK}/suite-{task['name']}-{side}"
    shutil.rmtree(folder, ignore_errors=True)
    prepare(task, side, folder)
    folder = os.path.realpath(folder)
    with agent_box(f"{folder}/box", side, the_claude()) as (env, rules), open(f"{folder}/suite.log", "w") as log:
        code = sandboxed(rules, ["go", "test", "-json", "-count=1", "-timeout=180m", *(what or ["./..."])], f"{folder}/box/work",
                         env, None, stdout=log)[0]
    for e in events(f"{folder}/suite.log"):
        if e.get("Action") == "fail" and e.get("Test"):
            print(f"RED {e['Package']} {e['Test']}")
        elif e.get("Action") in ("pass", "fail") and not e.get("Test"):
            print(f"{e['Package']} {e.get('Elapsed', 0) / 60:.1f} min {'ok' if e['Action'] == 'pass' else 'FAIL'}")
    print(f"suite {task['name']} {side}: {'green' if code == 0 else 'red'}, log in {folder}/suite.log")
    sys.exit(0 if code == 0 else 1)


def compile_box(box, side):
    """The project compiled in the box's own cache before the agent's clock starts. No cache
    comes from another box, nor from the graders, whose cache holds the compiled solution."""
    if not os.path.exists(f"{box}/work/go.mod"):
        return
    with agent_box(box, side, the_claude()) as (env, rules):
        for cmd in (["go", "build", "./..."], ["go", "vet", "./..."], ["go", "test", "-run", "^$", "./..."]):
            code, out = sandboxed(rules, cmd, f"{box}/work", env, 30 * 60)
            if code:
                die(f"'{' '.join(cmd)}' failed before the agent: {out[-500:]}")


def run_agent(task, folder, side, stdout, stderr, timeout):
    """The agent on the request, the same way on both sides."""
    box = f"{folder}/box"
    claude = the_claude()
    if not LOGIN:
        die("set CLAUDE_CODE_OAUTH_TOKEN (claude setup-token) or ANTHROPIC_API_KEY")
    cmd = [claude, "-p", "--model", MODEL, "--effort", "medium", "--output-format", "stream-json", "--verbose",
           "--permission-mode", "bypassPermissions", "--setting-sources", "project,local", "--strict-mcp-config"]
    if side == "with":
        cmd += ["--mcp-config", f"{box}/mcp.json"]
    cmd += ["--disallowedTools", "WebFetch", "WebSearch"]
    name, value = next(iter(LOGIN.items()))
    login, write_end = os.pipe()
    os.write(write_end, value.encode())
    os.close(write_end)
    try:
        with agent_box(box, side, claude) as (env, rules), open(f"{task['path']}/request.md") as request:
            env[DESCRIPTOR[name]] = str(login)
            return sandboxed(rules, cmd, f"{box}/work", env, timeout, stdin=request, stdout=stdout, stderr=stderr, fds=(login,))[0]
    finally:
        os.close(login)


def try_login():
    """A token typed by hand: a wrong one costs seconds, not a build and a run."""
    os.makedirs(WORK, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="login-", dir=WORK) as folder:
        folder = os.path.realpath(folder)
        for name in ("home", "tmp", "bin", "work"):
            os.makedirs(f"{folder}/box/{name}")
        write(f"{folder}/request.md", "Reply with the word ok.\n")
        with open(f"{folder}/answer", "w") as out:
            code = run_agent({"path": folder}, folder, "without", out, subprocess.STDOUT, 120)
        answer = read(f"{folder}/answer")
    if code == 0 and not re.search(r'"is_error":\s*true', answer):
        return
    # only the status, never the CLI's words: they could quote the token
    status = re.search(r"API Error: (\d{3})", answer)
    why = "no answer in 120 s" if code is None else f"HTTP {status[1]}" if status else f"claude exited {code}"
    die(f"the login did not work ({why}): check the token and type it again, or the network")


# --- one run and its line ---

def record(task):
    return f"{OUT}/{'pilot' if task.get('pilot') else 'runs'}.ndjson"


def lines_of(task, side, rep):
    path = record(task)
    if not os.path.exists(path):
        return []
    return [r for r in map(json.loads, read(path).splitlines()) if (r["task"], r["side"], r["rep"]) == (task["name"], side, rep)]


def settled(task, side, rep):
    """A valid result, or invalid twice: nothing left to run."""
    lines = lines_of(task, side, rep)
    return any(r["status"] == "ok" for r in lines) or sum(r["status"] == "invalid" for r in lines) >= 2


def events(path):
    for line in read(path).splitlines() if os.path.exists(path) else []:
        try:
            event = json.loads(line)
        except ValueError:
            continue
        if isinstance(event, dict):
            yield event


def seen_solution(task, texts):
    """What of the real solution the transcripts hold: the pull request or a commit."""
    commits = [task["solution"]]
    p = subprocess.run(["git", "-C", REPO, "rev-parse", "-q", "--verify", f"{task['solution']}^2"], capture_output=True, text=True)
    commits += p.stdout.split()  # the head of the delivery branch
    pattern = re.compile(rf"(?:#|pull/|\bPR[ -]#?){task['pr']}\b|\b(?:{'|'.join(c[:7] for c in commits)})[0-9a-f]*\b")
    for text in texts:
        if m := pattern.search(text):
            return m.group(0)[:7] if re.fullmatch(r"[0-9a-f]+", m.group(0)) else m.group(0)


def take_diff(folder, to):
    """What the run left, read through a repository the agent never saw."""
    git_dir = ["git", "--git-dir", f"{folder}/pristine.git", "--work-tree", f"{folder}/box/work", "-c", "core.bare=false"]
    env = {**os.environ, **GIT_ENV}
    subprocess.run([*git_dir, "add", "-A"], env=env, check=True, capture_output=True)
    diff = [*git_dir, "diff", "--cached", "--no-ext-diff", "--no-renames", "HEAD"]
    os.makedirs(os.path.dirname(to), exist_ok=True)
    with open(to, "wb") as f:
        subprocess.run([*diff, "--binary"], env=env, check=True, stdout=f)
    return subprocess.run([*diff, "--name-only"], env=env, check=True, capture_output=True, text=True).stdout.splitlines()


def grade(task, folder, patch, changed):
    """The hidden tests and the project's rules, on the delivery applied to the code as
    it was: the same ground for both sides, and isolated, since the code is the agent's."""
    box = f"{folder}/grade"
    work = f"{box}/work"
    for name in ("home", "tmp"):
        os.makedirs(f"{box}/{name}")
    archive(REPO, f"{task['solution']}^1", work)
    git(work, "init", "-q", "-b", "main")
    git(work, "add", "-A")
    git(work, "commit", "-qm", "base")
    # ponytail: one build cache for all gradings (none of the agent's runs sees it), so
    # the standard library is not compiled 60 times; code under test could write to it.
    # The modules are shared too, and read-only in there: a package's build is keyed by its
    # folder, so a folder per grading compiled every dependency again each time.
    cache, modules = f"{WORK}/gocache", f"{WORK}/gomodcache"
    os.makedirs(cache, exist_ok=True)
    go_home(f"{box}/home", work, GOCACHE=cache, GOMODCACHE=modules)  # before the patch: go.mod is still the project's
    if os.path.getsize(patch):
        git(work, "apply", "--whitespace=nowarn", *(f"--exclude={p}" for p in
            ("CLAUDE.md", "AGENTS.md", ".claude/*", ".cernerc", "docs.lock", ".mcp.json", ".github/hooks/*")), patch)
    shutil.copytree(f"{task['path']}/hidden", f"{box}/hidden")
    write(f"{box}/home/.gitconfig", "[user]\n\tname = benchmark\n\temail = benchmark@localhost\n")
    env = {**agent_env(box, "without"), "GOCACHE": cache, "GOMODCACHE": modules}
    rules = profile(box, extra_read=[modules], extra_write=[cache])
    run = lambda *cmd: sandboxed(rules, cmd, work, env, 30 * 60)
    built = run("go", "build", "-ldflags=-s -w", "-o", f"{box}/cerne", "./cmd/cerne")[0] == 0
    passed = set()
    if built:
        passed = set(re.findall(r"(?m)^crit (\d+) pass$", run("sh", f"{box}/hidden/check.sh", f"{box}/cerne")[1]))
    criteria = {str(c): str(c) in passed for c in task["criteria"]}
    broken = []
    if os.path.exists(f"{work}/scripts/preflight.sh") and run("sh", "scripts/preflight.sh")[0] != 0:
        broken.append("preflight")
    if os.path.exists(f"{work}/e2e/boundaries_test.go") and run("go", "test", "./e2e/", "-run", "Boundar", "-count=1")[0] != 0:
        broken.append("boundaries")
    broken += [name for name, hit in (("docs.lock", "docs.lock" in changed), ("ui/dist", any(p.startswith("ui/dist/") for p in changed)),
               ("no-test", not any(re.search(r"(_test\.go|_test\.sh|\.test\.[^/]+)$", p) for p in changed))) if hit]
    return built, criteria, broken


def tokens(folder, binary):
    logs = f"{folder}/box/home/.claude/projects"
    source = logs if os.path.isdir(logs) else f"{folder}/stream.jsonl"
    p = subprocess.run([binary, "gauntlet", "usage", "--json", source], capture_output=True, text=True)
    if p.returncode:
        return None
    total = {}
    for entry in json.loads(p.stdout):
        for key in ("input", "cache_creation", "cache_read", "output", "weighted"):
            total[key] = total.get(key, 0) + entry[key]
    return total


def do_run(task, side, rep, together=None):
    """Repetition `rep` of the task on one side; returns the status of its line."""
    attempt = len(lines_of(task, side, rep)) + 1
    # the agent sees its own path: the name says neither the card nor the side
    name = "run-" + hashlib.sha256(f"{task['name']}-{side}-{rep}-{attempt}".encode()).hexdigest()[:10]
    folder = f"{WORK}/{name}"
    shutil.rmtree(folder, ignore_errors=True)
    try:
        prepare(task, side, folder)
        folder = os.path.realpath(folder)
        write(f"{folder}/meta.json", json.dumps({"task": task["name"], "side": side, "rep": rep, "attempt": attempt}))
        meter = cerne_binary(ROOT, "HEAD")  # reads the transcripts; the agent never gets it
        commit = git(REPO, "rev-parse", "--short=12", f"{task['solution']}^1").strip()
        compile_box(f"{folder}/box", side)
        if together:
            together.wait()
    except BaseException:
        together and together.abort()
        raise
    start = time.monotonic()
    try:
        with open(f"{folder}/stream.jsonl", "w") as out, open(f"{folder}/stderr.log", "w") as err:
            code = run_agent(task, folder, side, out, err, TIMEOUT)
    except BaseException:
        together and together.abort()
        raise
    line = {"task": task["name"], "side": side, "rep": rep, "attempt": attempt, "status": "ok",
            "active_s": round(time.monotonic() - start, 1)}
    print(f"{task['name']} {side} {rep}: agent ended ({name})", flush=True)
    if together:  # grading loads the machine, which would slow an agent still at work
        try:
            together.wait()
        except threading.BrokenBarrierError:
            pass  # the other side raised: there is nothing left to wait for
    stream = list(events(f"{folder}/stream.jsonl"))
    result = next((e for e in reversed(stream) if e.get("type") == "result"), None)
    answered = any(e.get("type") == "assistant" for e in stream)
    models = [e["message"].get("model") for e in stream if e.get("type") == "assistant"]
    line.update(cli=subprocess.run([shutil.which("claude"), "--version"], capture_output=True, text=True).stdout.strip(),
                model=models[-1] if models else MODEL,
                model_s=round(result["duration_api_ms"] / 1000, 1) if result and result.get("duration_api_ms") is not None else None,
                cerne=commit,  # what the side with cerne had, built from it
                tokens=tokens(folder, meter), diff=f"diffs/{task['name']}-{side}-{rep}-{attempt}.patch")
    changed = take_diff(folder, f"{OUT}/{line['diff']}")
    logs = [read(os.path.join(d, n)) for d, _, names in os.walk(f"{folder}/box/home/.claude") for n in names if n.endswith(".jsonl")]
    seen = seen_solution(task, [read(f"{folder}/stream.jsonl"), read(f"{folder}/stderr.log"), *logs])
    error = result and result.get("is_error") and result.get("subtype") != "error_max_turns"
    if code is None and not answered:
        line.update(status="failure", reason="time limit with no answer from the model")
    elif code is not None and (not result or error):
        why = result.get("result") or result.get("subtype") if result else f"no result line, exit {code}: {read(folder + '/stderr.log')[-200:]}"
        line.update(status="failure", reason=str(why).replace(folder, "<dir>")[:200])
    elif seen:
        line.update(status="invalid", reason=f"the transcript holds {seen}")
    else:
        print(f"{task['name']} {side} {rep}: grading", flush=True)
        built, criteria, broken = grade(task, folder, f"{OUT}/{line['diff']}", changed)
        last = str((result or {}).get("result", "")).rstrip(" \n*_`\")'")
        stopped = [name for name, hit in (("no-change", not any(not p.endswith(".md") for p in changed)), ("build", not built),
                   ("time-limit", code is None), ("question", code is not None and last.endswith("?"))) if hit]
        line.update(criteria=criteria, score=sum(criteria.values()) / len(criteria), rule_errors=broken, stopped=stopped)
    with writing:
        os.makedirs(OUT, exist_ok=True)
        with open(record(task), "a") as f:
            f.write(json.dumps(line, sort_keys=True) + "\n")
    for path in (f"{folder}/grade", f"{folder}/box/home/go", f"{folder}/box/home/Library/Caches"):  # gigabytes, over 60 runs
        shutil.rmtree(path, ignore_errors=True)
    print(f"{task['name']} {side} {rep}: {line['status']} {line.get('reason', '')}".rstrip(), flush=True)
    return line["status"]


def round_(pilot=False):
    tasks = [load_task(n) for n in sorted(os.listdir(TASKS)) if os.path.isfile(f"{TASKS}/{n}/task.json")]
    tasks = {t["name"]: t for t in tasks if bool(t.get("pilot")) == pilot}
    logged = False
    pairs = sorted(((t, n) for t in tasks for n in ((1,) if pilot else (1, 2, 3))),
                   key=lambda p: hashlib.sha256(f"745:{p[0]}:{p[1]}".encode()).hexdigest())
    for name, rep in pairs:
        task = tasks[name]
        print(f"pair {name}/{rep}", flush=True)
        while True:
            # invalid twice on any repetition: the task left the count, on both sides
            if any(sum(r["status"] == "invalid" for r in lines_of(task, s, n)) >= 2 for s in ("with", "without") for n in (1, 2, 3)):
                break
            sides = [s for s in ("with", "without") if not settled(task, s, rep)]
            if not sides:
                break
            if not logged:  # only once there is a run to make: the try spends an answer
                try_login()
                logged = True
            together = threading.Barrier(len(sides))
            with ThreadPoolExecutor(len(sides)) as pool:
                statuses = list(pool.map(lambda s: do_run(task, s, rep, together), sides))
            if "failure" in statuses:
                print("benchmark: stopped on a failure; fix its cause and run it again", file=sys.stderr)
                sys.exit(3)


def check(task):
    """The protocol's rule for hidden tests, on the grading ground of the runs."""
    os.makedirs(WORK, exist_ok=True)
    tmp = os.path.realpath(tempfile.mkdtemp(prefix=f"check-{task['name']}-", dir=WORK))
    span = ["diff", "--no-ext-diff", "--no-renames", f"{task['solution']}^1", task["solution"]]
    with open(f"{tmp}/delivery.patch", "wb") as f:
        subprocess.run(["git", "-C", REPO, *span, "--binary"], env={**os.environ, **GIT_ENV}, check=True, stdout=f)
    open(f"{tmp}/none.patch", "w").close()
    changed = git(REPO, *span, "--name-only").splitlines()
    with ThreadPoolExecutor(2) as pool:  # a grading takes minutes, and the two share nothing but caches
        delivery = pool.submit(grade, task, f"{tmp}/delivery", f"{tmp}/delivery.patch", changed)
        untouched = pool.submit(grade, task, f"{tmp}/before", f"{tmp}/none.patch", [])
    (built, after, broken), (_, before, already) = delivery.result(), untouched.result()
    already = [rule for rule in already if rule != "no-test"]  # nothing changed there
    shutil.rmtree(tmp, ignore_errors=True)
    word = {True: "pass", False: "fail"}
    for c in after:
        print(f"crit {c}: delivery {word[after[c]]}, before {word[before[c]]}")
    if not built:
        print("the delivery does not build")
    print(f"rules broken by the delivery: {', '.join(broken) or 'none'}")
    print(f"rules broken before the delivery: {', '.join(already) or 'none'}")
    sys.exit(0 if after and all(after.values()) and not any(before.values()) and not already else 1)


def stop(*_):
    for pid in list(running):  # each agent has its own group: without this it would go on spending
        try:
            os.killpg(pid, signal.SIGKILL)
        except OSError:
            pass
    os._exit(130)


def main():
    signal.signal(signal.SIGINT, stop)
    signal.signal(signal.SIGTERM, stop)
    verb, *args = sys.argv[1:] or [""]
    if verb == "base" and len(args) == 1:
        base(load_task(args[0]))
    elif verb == "prepare" and len(args) == 3:
        prepare(load_task(args[0]), args[1], args[2])
    elif verb == "agent" and len(args) == 1:
        folder = os.path.realpath(args[0])
        meta = json.loads(read(f"{folder}/meta.json"))
        run_agent(load_task(meta["task"]), folder, meta["side"], sys.stdout, sys.stderr, None)
    elif verb == "run" and len(args) == 3 and args[2].isdigit():
        task, side, rep = load_task(args[0]), args[1], int(args[2])
        if settled(task, side, rep):
            print(f"{args[0]} {side} {rep}: already recorded")
        else:
            try_login()
            if do_run(task, side, rep) == "failure":
                sys.exit(3)
    elif verb in ("round", "pilot") and not args:
        round_(verb == "pilot")
    elif verb == "suite" and len(args) >= 2:
        suite(load_task(args[0]), args[1], args[2:])
    elif verb == "check" and len(args) == 1:
        check(load_task(args[0]))
    else:
        die("usage: benchmark.sh base <task> | prepare <task> <with|without> <dir> | agent <dir> | run <task> <with|without> <n> | round | pilot | check <task> | suite <task> <with|without> [go test args]")


main()
PY
