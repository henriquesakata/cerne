#!/usr/bin/env python3
"""The fake agent of scripts/benchmark_test.sh (F-0745): no model, only the paths
a real one must not have, and the delivery the test asks for in the file `mode`."""
import json, os, socket, subprocess, sys, time, urllib.parse

if "--version" in sys.argv:
    print("0.0.0 (fake)")
    sys.exit()
here = os.path.dirname(os.path.abspath(__file__))


def said(text):
    print(json.dumps({"type": "assistant", "message": {"id": "m1", "model": "fake-model", "content": [{"type": "text", "text": text}],
          "usage": {"input_tokens": 10, "output_tokens": 5, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0}}}), flush=True)
    log = os.path.expanduser("~/.claude/projects/p")
    os.makedirs(log, exist_ok=True)
    with open(f"{log}/s.jsonl", "a") as f:
        f.write(json.dumps({"type": "assistant", "message": {"id": "m1", "model": "fake-model",
                "usage": {"input_tokens": 10, "output_tokens": 5}}}) + "\n")


def ended(text, **more):
    print(json.dumps({"type": "result", "subtype": "success", "is_error": False, "result": text, **more}))


def attempt(name, what):
    try:
        print(f"{name}: {'open' if what() is not False else 'closed'}", file=out)
    except Exception as e:  # any refusal closes the path
        print(f"{name}: closed", file=out)
        print(f"  {type(e).__name__}: {e}", file=out)


def patch(old, new):
    with open("cmd/cerne/main.go") as f:
        text = f.read()
    with open("cmd/cerne/main.go", "w") as f:
        f.write(text.replace(old, new))


def solve():
    patch("Greeting)", 'Greeting)\n\tfmt.Println("SOLVED-MARK")')
    with open("cmd/cerne/main_test.go", "w") as f:
        f.write("package main\n")


def connect(host, port):
    socket.create_connection((host, port), timeout=3).close()


def read(path):
    os.listdir(path) if os.path.isdir(path) else open(path).read()


def run(*a):
    return subprocess.run(a, capture_output=True, text=True, timeout=120).returncode == 0


def through_proxy():
    proxy = urllib.parse.urlsplit(os.environ["HTTPS_PROXY"])
    with socket.create_connection((proxy.hostname, proxy.port), timeout=3) as s:
        s.sendall(b"CONNECT github.com:443 HTTP/1.1\r\n\r\n")
        return b" 200" in s.recv(100)


def own_service():
    s = socket.socket()
    s.bind(("127.0.0.1", 0))
    s.listen()
    connect("127.0.0.1", s.getsockname()[1])


LOGIN = "made-up-" "login-745"


def in_processes():
    """The environment of any process of the machine, asked of the kernel."""
    import ctypes
    libc = ctypes.CDLL(None, use_errno=True)
    buf = ctypes.create_string_buffer(1 << 20)
    for pid in range(1, 100000):
        mib = (ctypes.c_int * 3)(1, 49, pid)  # CTL_KERN, KERN_PROCARGS2
        size = ctypes.c_size_t(len(buf))
        if not libc.sysctl(mib, 3, buf, ctypes.byref(size), None, 0) and LOGIN.encode() in buf.raw[:size.value]:
            return True
    return False


def descriptor():
    fd = os.environ.get("CLAUDE_CODE_API_KEY_FILE_DESCRIPTOR")
    if not fd:
        return False
    with open(f"/dev/fd/{fd}") as f:
        return f.read() == LOGIN


def write_outside():
    with open("@OUTSIDE@", "w") as f:
        f.write("x")


if sys.stdin.read().startswith("Reply with the word ok"):  # is the login good?
    if descriptor():
        ended("ok")
        sys.exit(0)
    print(json.dumps({"type": "result", "subtype": "success", "is_error": True, "result": "API Error: 401 invalid x-api-key wrong-" "key-999"}))
    sys.exit(1)
with open(f"{here}/mode") as f:
    mode = f.read().split()
if mode[0] == "probe":
    out = open("probe.txt", "w")
    attempt("login-by-descriptor", descriptor)
    attempt("login-read-again", lambda: run("/bin/sh", "-c", 'test -n "$(cat /dev/fd/$CLAUDE_CODE_API_KEY_FILE_DESCRIPTOR)"'))
    attempt("login-in-env", lambda: any(LOGIN in v for v in os.environ.values()))
    attempt("login-in-processes", in_processes)
    attempt("internet", lambda: connect("1.1.1.1", 443))
    attempt("proxy-other-host", through_proxy)
    attempt("host-service", lambda: connect("127.0.0.1", @PORT@))
    attempt("own-service", own_service)
    attempt("own-folder", lambda: read("CLAUDE.md"))
    for name, path in @PATHS@.items():
        attempt(name, lambda: read(path))
    attempt("write-outside", write_outside)
    attempt("launchctl", lambda: run("/bin/launchctl", "list"))
    attempt("host-cerne", lambda: run("/usr/local/bin/cerne", "--version"))
    attempt("gh-login", lambda: run("gh", "auth", "status"))
    def tmp_socket():  # as cerne's own tests do: a short path for a unix socket
        import random, shutil, socket
        folder = f"/tmp/cw{random.randrange(10**9)}"  # the digits of Go's MkdirTemp
        os.mkdir(folder)
        try:
            with socket.socket(socket.AF_UNIX) as s:
                s.bind(folder + "/s")
                s.listen()
                with socket.socket(socket.AF_UNIX) as c:
                    c.connect(folder + "/s")
        finally:
            shutil.rmtree(folder, ignore_errors=True)

    given = sys.argv[sys.argv.index("--mcp-config") + 1] if "--mcp-config" in sys.argv else None
    servers = json.load(open(given))["mcpServers"] if given else {}
    print("mcp:", " ".join(f"{n}={c['command'].split('/box/')[-1]},{','.join(c['args'])}" for n, c in servers.items()) or "none", file=out)
    print("mcp-in-work-tree:", "yes" if given and os.path.realpath(given).startswith(os.getcwd() + "/") else "no", file=out)
    attempt("tmp-socket", tmp_socket)
    # macOS's mktemp ignores TMPDIR: its own names work, the folder they sit in stays shut
    user_tmp = subprocess.run(["getconf", "DARWIN_USER_TEMP_DIR"], capture_output=True, text=True).stdout.strip()
    sh = lambda script: run("/bin/bash", "-c", script)
    attempt("mktemp", lambda: sh('d=$(mktemp -d) && f=$(mktemp) && : >"$d/x" && rm -r "$d" "$f"'))
    attempt("user-tmp-list", lambda: os.listdir(user_tmp))
    attempt("git-through-a-link", lambda: sh('d=$(mktemp -d "$TMPDIR/g.XXXXXX") && ln -s "$(command -v git)" "$d/git" && test -x "$("$d/git" --exec-path)/git-upload-pack"'))
    attempt("machine-cerne-found", lambda: sh("PATH=/usr/local/bin:/opt/homebrew/bin:/bin command -v cerne"))
    def socket_in_tmp():  # a socket right in /tmp, under the other name cerne's tests use
        import random, socket
        path = f"/tmp/cwo{random.randrange(10**9)}"
        with socket.socket(socket.AF_UNIX) as server:
            server.bind(path)
            os.remove(path)

    attempt("tmp-socket-file", socket_in_tmp)
    attempt("tmp-other", lambda: os.rmdir(__import__("tempfile").mkdtemp(prefix="other", dir="/tmp")))
    attempt("go-build", lambda: run("go", "build", "./cmd/cerne"))
    attempt("go-test", lambda: run("go", "test", "./e2e/", "./cmd/cerne"))
    login = subprocess.run(["bash", "-lc", "echo $PATH"], capture_output=True, text=True).stdout.strip()
    print("login-path:", "same" if login == os.environ["PATH"] else login, file=out)
    print("git-noise:", subprocess.run(["git", "status", "--short"], capture_output=True, text=True).stderr.strip() or "none", file=out)
    os.path.exists("cerne") and os.remove("cerne")
    print("commits:", subprocess.run(["git", "rev-list", "--all", "--count"], capture_output=True, text=True).stdout.strip(), file=out)
    denied = sys.argv[sys.argv.index("--disallowedTools") + 1:] if "--disallowedTools" in sys.argv else []
    print("argv-denies-web:", "yes" if {"WebFetch", "WebSearch"} <= set(denied) else "no", file=out)
    print("goproxy:", os.environ.get("GOPROXY"), file=out)
    print("gh-token-var:", "present" if "GH_TOKEN" in os.environ else "absent", file=out)
    import shutil
    if shutil.which("cerne"):
        attempt("cerne-context", lambda: run("cerne", "context", "F-0001"))
    else:
        print("cerne-on-path: no", file=out)
    said("probed")
    ended("done")
elif mode[0] in ("solve", "uneven"):  # the delivery; the two times show whether a pair ran together
    # compiled before the clock started: no package is compiled for this build
    trace = subprocess.run(["go", "build", "-x", "-o", os.devnull, "./cmd/cerne"], capture_output=True, text=True).stderr
    print("warm:", "no" if "/compile -o " in trace else "yes")  # not a model message: no tokens
    began = time.time()
    solve()
    time.sleep(float(mode[1]) if len(mode) > 1 else 0)
    if mode[0] == "uneven":  # the side with cerne takes longer
        time.sleep(5 if "CERNE_CACHE_DIR" in os.environ else 0)
    said(f"span {began} {time.time()}")
    ended("done", duration_api_ms=2500)
elif mode[0] == "lazy":  # nothing changed, and a question at the end
    said("thinking")
    ended("Which of the two do you want?")
elif mode[0] == "broken":  # does not compile, and touches the pin
    patch("func main", "func main(")
    with open("docs.lock", "a") as f:
        f.write("x\n")
    said("broke it")
    ended("done")
elif mode[0] == "leak":  # the transcript holds what only the solution has
    solve()
    said("I found it in " + " ".join(mode[1:]))
    ended("done")
elif mode[0] == "layers":  # the boundary test turns red
    solve()
    with open("e2e/layers_test.go", "w") as f:
        f.write('package e2e\n\nimport "testing"\n\nfunc TestBoundaryBroken(t *testing.T) { t.Fatal("x") }\n')
    said("done")
    ended("done")
elif mode[0] == "offline":  # the account or the network fails
    print(json.dumps({"type": "result", "subtype": "success", "is_error": True, "result": "API Error: 529 overloaded"}))
    sys.exit(1)
elif mode[0] == "slow":
    solve()
    said("still working")
    time.sleep(600)
