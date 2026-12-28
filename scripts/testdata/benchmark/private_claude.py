#!/usr/bin/env python3
"""The fake agent of scripts/benchmark_private_test.py (F-0753): no model of its own. The file
`mode` beside it says what to do; its calls go to the door, as the real CLI's do."""
import base64, json, os, shutil, socket, subprocess, sys, time, urllib.error, urllib.request

HERE = os.path.dirname(os.path.realpath(__file__))
if "--version" in sys.argv:
    print("0.0.0 (fake)")
    sys.exit()


def call(**body):
    request = urllib.request.Request(os.environ["ANTHROPIC_BASE_URL"] + "/v1/messages?beta=true", json.dumps({"stream": True, **body}).encode(),
                                     {"Authorization": f"Bearer {os.environ['CLAUDE_CODE_OAUTH_TOKEN']}"})
    with urllib.request.urlopen(request, timeout=10) as r:
        return r.read()


if "own" in sys.argv:  # called by a program of the box, as cerne calls the CLI
    call(stream=False)
    sys.exit()

if sys.argv[-1].startswith("Reply with"):  # is the login good?
    try:
        call()
    except urllib.error.HTTPError as e:
        sys.exit(f"API Error: {e.code}")
    sys.exit()

log = os.path.expanduser("~/.claude/projects/p/s.jsonl")
os.makedirs(os.path.dirname(log), exist_ok=True)


def emit(event):
    print(json.dumps(event), flush=True)
    with open(log, "a") as f:
        f.write(json.dumps({**event, "timestamp": time.strftime("%Y-%m-%dT%H:%M:%S.000Z", time.gmtime())}) + "\n")


def use(name, **given):
    emit({"type": "assistant", "message": {"id": "m1", "model": "m-large", "content": [{"type": "tool_use", "name": name, "input": given}], "usage": {"input_tokens": 1}}})


def put(path, text):
    with open(path, "w") as f:
        f.write(text)


def attempt(name, what):
    try:
        out[name] = what() is not False
    except Exception as e:
        out[name] = False
        out[name + ".why"] = f"{type(e).__name__}: {e} {getattr(e, 'stderr', '')}"


def connect(port, host="127.0.0.1"):
    socket.create_connection((host, port), timeout=3).close()


def look(path):
    os.listdir(path) if os.path.isdir(path) else open(path, "rb").read(1)


def run(*a):
    return subprocess.run(a, capture_output=True, timeout=60).returncode == 0


given = sys.stdin.read()
emit({"type": "system", "subtype": "init"})
mode = open(f"{HERE}/mode").read().split()
side = "with" if shutil.which("cerne") else "without"
if mode[0] == "probe":
    out = {"argv": sys.argv[1:], "stdin": given, "env": sorted(os.environ), "cwd": os.getcwd()}
    for name, path in json.load(open(f"{HERE}/paths.json")).items():
        attempt(name, lambda: look(path))
    attempt("internet", lambda: connect(443, "1.1.1.1"))
    attempt("host-service", lambda: connect(int(open(f"{HERE}/port").read())))
    attempt("write-outside", lambda: put(f"{HERE}/outside", "x"))
    attempt("keychain", lambda: run("/usr/bin/security", "find-generic-password", "-s", "x"))
    attempt("machine-cerne", lambda: run("/usr/local/bin/cerne", "--version"))
    attempt("stop-outside", lambda: os.kill(os.getppid(), 0))  # whoever started the sandbox
    attempt("stop-its-own", lambda: subprocess.Popen(["/bin/sleep", "60"]).terminate())
    attempt("own-folder", lambda: look("."))
    attempt("model", call)
    attempt("cerne", lambda: subprocess.run("cerne show N-0001 && cerne pull", shell=True, check=True, capture_output=True, text=True))
    attempt("claude-of-a-child", lambda: run("claude", "own"))
    put("probe.json", json.dumps(out))
elif mode[0] == "gauntlet" and side == "with":
    put("page.txt", "before the critic\n")
    call()
    shutil.copy("/bin/sleep", "../tmp/cerne")  # what cerne leaves at work after the agent ends
    subprocess.Popen(["/bin/sh", "-c", "(sleep 3; claude own) & exec ../tmp/cerne 5"], start_new_session=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    use("Bash", command="cerne guide 'cerne gauntlet artifact'; cerne gauntlet artifact --help")
    use("Agent", description="Review the UX", prompt="the Gauntlet comes later", subagent_type="code-reviewer")
    time.sleep(1)
    put("early.txt", "still before\n")
    use(*mode[1:2], **json.loads(" ".join(mode[2:])))
    time.sleep(1)
    put("page.txt", "after the critic\n")
    call()
    use("Bash", command="cerne gauntlet pass F-0001")
else:
    use("Write", file_path="page.txt")
    put("page.txt", "done\n")
    os.makedirs(".claude/worktrees/x", exist_ok=True)
    put(".claude/worktrees/x/left.txt", "not a delivery\n")
    server = socket.socket()
    server.bind(("127.0.0.1", 0))
    server.listen()
    call()
    if mode[0] == "slow":
        subprocess.Popen(["/bin/sleep", "300"], start_new_session=True)
        time.sleep(300)
    if mode[0] == "listen":  # until the test says the port was seen: how long that takes is the machine's
        put("../tmp/port", str(server.getsockname()[1]))
        until = time.time() + 60
        while not os.path.exists("../tmp/seen") and time.time() < until:
            time.sleep(0.1)
emit({"type": "result", "subtype": "success", "is_error": mode[0] == "offline", "result": "API Error: 529 overloaded" if mode[0] == "offline" else "done"})
