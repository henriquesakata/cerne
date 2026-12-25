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


def write_outside():
    with open("@OUTSIDE@", "w") as f:
        f.write("x")


with open(f"{here}/mode") as f:
    mode = f.read().split()
if mode[0] == "probe":
    out = open("probe.txt", "w")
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
    attempt("go-build", lambda: run("go", "build", "./cmd/cerne"))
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
