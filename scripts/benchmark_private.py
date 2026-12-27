#!/usr/bin/env python3
"""benchmark_private.py — the private stage of the benchmark with and without cerne (F-0753,
criteria 16 to 31): three features of a real project, with nothing of that project in here.
macOS only: the isolation is the one of scripts/benchmark.sh.

usage: BENCHMARK_ROUND=<private folder>/round.json scripts/benchmark_private.py prepare <with|without>

  prepare  builds the ready copy of a side; each run starts from a clone of it

round.json sits in a private git repository, with everything that names the project:
  code, commit         the repository and the commit both sides start from
  base, base_commit    the documents repository and the commit it is cut at
  cerne                the cerne binary of the side that has it
  cerne_paths          the paths and globs that leave the side without cerne, from the history too
  instructions         the folder laid over the side without cerne
  setup                a script run in each copy (SIDE, BOX), for the dependencies
"""
import contextlib, fnmatch, hmac, http.client, http.server, json, os, re, secrets, shutil, subprocess, sys, threading, time, urllib.parse

HERE = os.path.dirname(os.path.realpath(__file__))
SIDES = ("with", "without")
CERNE = re.compile(r"\bcerne\b|\.docs\b|docs\.lock|gauntlet", re.I)
SETTINGS = ".claude/settings.json"


def shared():
    """The sandbox and the git plumbing of benchmark.sh, whose Python lives in a heredoc."""
    with open(f"{HERE}/benchmark.sh") as f:
        source = f.read().split("<<'PY'\n", 1)[1].rsplit("\nmain()", 1)[0]
    argv, sys.argv = sys.argv, ["-", os.path.dirname(HERE)]
    try:
        names = {"__name__": "benchmark"}
        exec(compile(source, "benchmark.sh", "exec"), names)
    finally:
        sys.argv = argv
    return names


sh = shared()
git, read, write = sh["git"], sh["read"], sh["write"]


def die(msg):
    sys.exit(f"benchmark_private: {msg}")


def fetch_commit(source, commit, into):
    """One commit and its past, and no object born after it."""
    allow = {"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "uploadpack.allowAnySHA1InWant", "GIT_CONFIG_VALUE_0": "true"}
    subprocess.run(["git", "-C", into, "fetch", "-q", "--no-tags", f"file://{os.path.realpath(source)}", f"{commit}:refs/heads/main"],
                   env={**os.environ, **sh["GIT_ENV"], **allow}, check=True)


def matches(path, patterns):
    return any(fnmatch.fnmatch(path, p) or path.startswith(p + "/") for p in patterns)


def settings_for(text, side):
    """The project's settings: no plugin that comes from the network, on either side, and
    nothing of cerne on the side without it."""
    settings = json.loads(text)
    for key in ("enabledPlugins", "extraKnownMarketplaces"):
        settings.pop(key, None)
    if side == "without":
        settings["env"] = {k: v for k, v in settings.get("env", {}).items() if not k.startswith("CERNE_")}
        if "allow" in settings.get("permissions", {}):
            settings["permissions"]["allow"] = [a for a in settings["permissions"]["allow"] if "cerne" not in a]
        hooks = {}
        for event, groups in settings.pop("hooks", {}).items():
            groups = [{**g, "hooks": [h for h in g["hooks"] if "cerne" not in h.get("command", "")]} for g in groups]
            if groups := [g for g in groups if g["hooks"]]:
                hooks[event] = groups
        settings["hooks"] = hooks
    return json.dumps(settings, indent=2, ensure_ascii=False) + "\n"


def open_gates(text):
    """The human gates open, in the copy only: nobody is there to approve."""
    text = re.sub(r"(?m)^\s*(approve|accept)\s*=.*\n", "", text)
    gates = 'approve = "auto"\naccept = "auto"\n'
    if re.search(r"(?m)^\[gates\]\s*$", text):
        return re.sub(r"(?m)^\[gates\]\s*\n", lambda m: m.group(0) + gates, text, count=1)
    return f"{text.rstrip()}\n\n[gates]\n{gates}"


class Round:
    def __init__(self, path, work):
        self.dir = os.path.dirname(os.path.realpath(path))
        self.cfg = json.loads(read(path))
        self.work = os.path.realpath(work)

    def file(self, name):
        return os.path.join(self.dir, self.cfg[name])

    # --- the two copies ---

    def prepare(self, side):
        if side not in SIDES:
            die("the side is with or without")
        ready, part = f"{self.work}/ready/{side}", f"{self.work}/ready/{side}.part"
        if os.path.exists(ready):
            die(f"{ready} exists already")
        shutil.rmtree(part, ignore_errors=True)
        try:
            self.build(side, f"{part}/box")
            os.rename(part, ready)
        finally:
            shutil.rmtree(part, ignore_errors=True)

    def build(self, side, box):
        work = f"{box}/work"
        for name in ("home", "tmp", "bin", "work"):
            os.makedirs(f"{box}/{name}")
        git(work, "init", "-q", "-b", "start")
        fetch_commit(self.cfg["code"], self.cfg["commit"], work)
        git(work, "switch", "-q", "main")
        settings = read(f"{work}/{SETTINGS}") if os.path.exists(f"{work}/{SETTINGS}") else "{}"
        if side == "without":
            self.remove_cerne(work)
        write(f"{work}/{SETTINGS}", settings_for(settings, side))
        if side == "with":
            self.add_cerne(box)
        if "setup" in self.cfg:
            subprocess.run(["bash", self.file("setup")], cwd=work, env={**os.environ, "SIDE": side, "BOX": box}, check=True)
        git(work, "add", "-A")
        git(work, "-c", "core.hooksPath=/dev/null", "commit", "-qm", "chore: prepara a pasta de trabalho")
        if side == "without":
            self.no_leak(work)

    def remove_cerne(self, work):
        """The project as if it had never had cerne: its files leave the history too, and the
        instructions written for this side come in."""
        gone = [*self.cfg["cerne_paths"], SETTINGS]
        flags = [f for p in gone for f in ("--path-glob" if "*" in p else "--path", p)]
        subprocess.run(["git", "filter-repo", "--quiet", "--force", "--invert-paths", *flags], cwd=work, check=True, env={**os.environ, **sh["GIT_ENV"]}, capture_output=True)
        shutil.rmtree(f"{work}/.git/filter-repo", ignore_errors=True)  # the map to the commits of before
        shutil.copytree(self.file("instructions"), work, dirs_exist_ok=True)

    def add_cerne(self, box):
        work = f"{box}/work"
        git(box, "init", "-q", "--bare", "-b", "start", "base.git")
        fetch_commit(self.cfg["base"], self.cfg["base_commit"], f"{box}/base.git")
        git(f"{box}/base.git", "symbolic-ref", "HEAD", "refs/heads/main")
        write(f"{work}/.cernerc", open_gates(read(f"{work}/.cernerc")))
        shutil.copy2(self.cfg["cerne"], f"{box}/bin/cerne")
        self.home(box)
        for args in (["pull"], ["skill", "install", "--provider", "claude"]):
            p = subprocess.run([f"{box}/bin/cerne", *args], cwd=work, env=self.env(box, "with"), capture_output=True, text=True, stdin=subprocess.DEVNULL)
            if p.returncode:
                die(f"cerne {args[0]} failed: {p.stderr.strip()}")

    def home(self, box):
        """The git identity, and the project's documents address answered by the copy in the box."""
        text = "[user]\n\tname = Dev\n\temail = dev@localhost\n"
        rc = f"{box}/work/.cernerc"
        if os.path.exists(rc):
            url = re.search(r'(?m)^backend\s*=\s*"(.*)"', read(rc))[1]
            text += f'[url "{box}/base.git"]\n\tinsteadOf = {url}\n'
        write(f"{box}/home/.gitconfig", text)

    def env(self, box, side):
        """The whole environment of the agent: nothing of the machine's comes through."""
        env = sh["agent_env"](box, side)
        for key in ("GOPROXY", "GOSUMDB", "GOTOOLCHAIN", "GOFLAGS", "CC"):
            env.pop(key)
        first = [f"{box}/bin"] if side == "with" else []
        rest = [p for p in env["PATH"].split(":") if p not in first]
        fill = lambda s: s.replace("{box}", box)
        env["PATH"] = ":".join([*first, *map(fill, self.cfg.get("path", [])), *rest])
        return {**env, **{k: fill(v) for k, v in self.cfg.get("env", {}).items()}}

    def no_leak(self, work):
        """What the side without cerne must not have, looked for and not assumed."""
        files = git(work, "ls-files", "-z").split("\0")
        source = self.file("instructions")
        ours = {os.path.relpath(os.path.join(d, n), source) for d, _, names in os.walk(source) for n in names}
        left = [p for p in files if matches(p, self.cfg["cerne_paths"]) and p not in ours]
        left += [p for p in sorted(ours | {SETTINGS}) if CERNE.search(read(f"{work}/{p}"))]
        past = git(work, "log", "--format=", "--name-only", "-z", "main~1").split("\0")
        if (refs := git(work, "for-each-ref", "--format=%(refname)").split()) != ["refs/heads/main"]:
            left += refs
        left += [f"{p} (history)" for p in sorted(set(past)) if matches(p.strip("\n"), self.cfg["cerne_paths"])]
        if left:
            die(f"cerne is left on the side without it: {', '.join(left[:10])}")

# --- the door to the model ---

class Usage:
    """What one answer cost, read as it goes by."""

    def __init__(self, stream):
        self.stream, self.rest = stream, b""
        self.count = {"model": "", "input": 0, "output": 0, "write_5m": 0, "write_1h": 0, "cache_read": 0}

    def feed(self, data):
        self.rest += data
        if self.stream:
            *lines, self.rest = self.rest.split(b"\n")
            for line in lines:
                if line.startswith(b"data:") and (b'"usage"' in line):
                    self.take(line[5:])

    def close(self):
        if not self.stream:
            self.take(self.rest)
        return self.count

    def take(self, text):
        try:
            event = json.loads(text)
        except ValueError:
            return
        message = event.get("message") or event
        usage = message.get("usage") or {}
        self.count["model"] = message.get("model") or self.count["model"]
        write = usage.get("cache_creation") or {"ephemeral_5m_input_tokens": usage.get("cache_creation_input_tokens")}
        # an event repeats the running total of what it names
        for name, value in (("input", usage.get("input_tokens")), ("output", usage.get("output_tokens")), ("cache_read", usage.get("cache_read_input_tokens")),
                            ("write_5m", write.get("ephemeral_5m_input_tokens")), ("write_1h", write.get("ephemeral_1h_input_tokens"))):
            if value is not None:
                self.count[name] = value


class Door:
    """Holds the login outside the box: the agent's CLI, and cerne's own calls, come here with
    a word that is worth nothing elsewhere, and leave with the login. Each call is counted,
    whoever made it, in usage/<run>.ndjson."""

    PATHS = ("/v1/messages", "/v1/messages/count_tokens")

    def __init__(self, work, login, upstream="https://api.anthropic.com"):
        self.work, self.login, self.upstream = work, login, urllib.parse.urlsplit(upstream)
        self.secret, self.writing, self.server = secrets.token_hex(16), threading.Lock(), None

    def start(self):
        door = self

        class Handler(http.server.BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"
            log_message = lambda *_: None
            do_POST = lambda self: door.serve(self)

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.server.daemon_threads = True
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        os.makedirs(f"{self.work}/usage", exist_ok=True)
        with open(os.open(f"{self.work}/door.json", os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as f:
            json.dump({"port": self.server.server_address[1], "secret": self.secret, "pid": os.getpid()}, f)

    def stop(self):
        if self.server:
            self.server.shutdown()
            self.server.server_close()
            self.server = None
            os.remove(f"{self.work}/door.json")

    def refuse(self, r, code):
        r.close_connection = True
        r.send_response(code)
        r.send_header("Content-Length", "0")
        r.end_headers()

    def serve(self, r):
        began = time.time()
        word, _, run = r.headers.get("Authorization", "").removeprefix("Bearer ").partition(".")
        if not hmac.compare_digest(word, self.secret) or not re.fullmatch(r"[a-z0-9-]+", run):
            return self.refuse(r, 401)
        if r.path.partition("?")[0] not in self.PATHS:
            return self.refuse(r, 403)
        if not (size := r.headers.get("Content-Length", "")).isdigit():
            return self.refuse(r, 411)
        body = r.rfile.read(int(size))
        headers = {k: v for k, v in r.headers.items() if k.lower() not in ("host", "authorization", "x-api-key", "accept-encoding", "connection", "content-length")}
        kind = http.client.HTTPSConnection if self.upstream.scheme == "https" else http.client.HTTPConnection
        c = kind(self.upstream.netloc, timeout=900)
        try:
            c.request("POST", r.path, body, {**headers, "Authorization": f"Bearer {self.login}", "Accept-Encoding": "identity"})
            answer = c.getresponse()
        except OSError:
            c.close()
            self.note(run, r.path, began, 502, Usage(False))
            return self.refuse(r, 502)
        usage = Usage("event-stream" in answer.getheader("Content-Type", ""))
        note = lambda: self.note(run, r.path, began, answer.status, usage)
        try:
            r.send_response(answer.status)
            for k, v in answer.getheaders():
                if k.lower() not in ("connection", "transfer-encoding", "content-length", "server", "date"):
                    r.send_header(k, v)
            r.send_header("Transfer-Encoding", "chunked")
            r.end_headers()
            while data := answer.read1(65536):
                usage.feed(data)
                r.wfile.write(b"%x\r\n%s\r\n" % (len(data), data))
                r.wfile.flush()
        except (OSError, http.client.HTTPException):
            r.close_connection = True  # one of the ends left: what was spent is still written
            return note()
        finally:
            c.close()
        note()  # before the end is sent: whoever waits for the answer finds the line
        with contextlib.suppress(OSError):
            r.wfile.write(b"0\r\n\r\n")

    def note(self, run, path, began, status, usage):
        if path.startswith("/v1/messages/count_tokens"):  # free
            return
        line = {"began": began, "ended": time.time(), "status": status, **usage.close()}
        with self.writing, open(f"{self.work}/usage/{run}.ndjson", "a") as f:
            f.write(json.dumps(line) + "\n")



def main():
    verb, *args = sys.argv[1:] or [""]
    if not (path := os.environ.get("BENCHMARK_ROUND")):
        die("set BENCHMARK_ROUND to the round.json of the private folder")
    round_ = Round(path, os.environ.get("BENCHMARK_WORK") or die("set BENCHMARK_WORK to the folder of the runs"))
    if verb == "prepare" and len(args) == 1:
        round_.prepare(args[0])
    else:
        die("usage: benchmark_private.py prepare <with|without>")


if __name__ == "__main__":
    main()
