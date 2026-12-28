#!/usr/bin/env python3
"""benchmark_private.py — the private stage of the benchmark with and without cerne (F-0753,
criteria 16 to 31): three features of a real project, with nothing of that project in here.
macOS only: the isolation is the one of scripts/benchmark.sh.

usage: BENCHMARK_ROUND=<private folder>/round.json BENCHMARK_WORK=<folder of the runs> \\
       scripts/benchmark_private.py door | prepare <side> | try <side> <command> | price | round

  door     run by the owner, in their own terminal: asks for the login at a silent prompt and
           keeps it in memory; the runs reach the model through it until Ctrl-C
  prepare  builds the ready copy of a side (with, or a name in instructions); each run starts from a clone of it
  try      runs a command in a fresh copy of a side, where the agent would, with no model
  price    one repetition of every side, to tell the cost, out of the count (out/price.ndjson)
  round    every repetition of the order (out/runs.ndjson); run it again to resume, or to
           repeat what failed for a reason of the machine or the account

round.json sits in a private git repository, with everything that names the project:
  code, commit         the repository and the commit every side starts from
  base, base_commit    the documents repository and the commit it is cut at
  cerne                the cerne binary of the side that has it
  cerne_paths          the paths and globs that leave the sides without cerne, from the history too
  instructions         {"<side without cerne>": [<folders laid over it, in order>]}
  setup                a script run in each copy (SIDE, BOX), for the dependencies
  system               the text every side gets besides the request ({limit} is the time limit)
  model, effort, limit_min, cli   the same for every run; another version of the CLI is refused
  read, path, env      folders the box may read, PATH entries and variables ({box} is the box)
  tasks                {"A": {"request": <file>, "image": <file>}}
  price, order         "C0" and ["B1", "A2", ...]: the task and the repetition
  at_once              how many runs go together (1): they share the ports of the machine

A run is a folder with a neutral name: box/ is all the agent sees, before/ is the code as it was
when the critic's loop began, stream.jsonl is what it did. Its cost comes from the door, call by
call, in usage/. Read them there and never publish them.
"""
import base64, contextlib, ctypes, datetime, fnmatch, getpass, hashlib, hmac, http.client, http.server, json, os, re, secrets, shlex, shutil, signal, subprocess, sys, tempfile, threading, time, urllib.parse
from concurrent.futures import ThreadPoolExecutor

HERE = os.path.dirname(os.path.realpath(__file__))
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
for who in ("AUTHOR", "COMMITTER"):  # the agent reads the history: its last commit tells it nothing
    sh["GIT_ENV"].update({f"GIT_{who}_NAME": "Dev", f"GIT_{who}_EMAIL": "dev@localhost"})


def die(msg):
    sys.exit(f"benchmark_private: {msg}")


def fetch_commit(source, commit, into):
    """One commit and its past, and no object born after it."""
    allow = {"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "uploadpack.allowAnySHA1InWant", "GIT_CONFIG_VALUE_0": "true"}
    subprocess.run(["git", "-C", into, "fetch", "-q", "--no-tags", f"file://{os.path.realpath(source)}", f"{commit}:refs/heads/main"],
                   env={**os.environ, **sh["GIT_ENV"], **allow}, check=True)


def matches(path, patterns):
    return any(fnmatch.fnmatch(path, p) or path.startswith(p + "/") for p in patterns)


def settings_for(text, side, cerne_paths):
    """The project's settings: no plugin that comes from the network, on any side, and
    nothing of cerne on a side without it."""
    settings = json.loads(text)
    for key in ("enabledPlugins", "extraKnownMarketplaces"):
        settings.pop(key, None)
    if side != "with":
        settings["env"] = {k: v for k, v in settings.get("env", {}).items() if not k.startswith("CERNE_")}
        if "allow" in settings.get("permissions", {}):
            settings["permissions"]["allow"] = [a for a in settings["permissions"]["allow"] if "cerne" not in a]
        theirs = lambda command: "cerne" in command or any(matches(p, cerne_paths) for p in re.findall(r"\.claude/hooks/[\w.-]+", command))
        hooks = {}
        for event, groups in settings.pop("hooks", {}).items():
            groups = [{**g, "hooks": [h for h in g["hooks"] if not theirs(h.get("command", ""))]} for g in groups]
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


# --- processes and folders of a run ---

libc = ctypes.CDLL(None, use_errno=True)


def clone(source, to):
    """The folder as it is at this instant (APFS): two seconds for gigabytes, and no space."""
    if libc.clonefile(source.encode(), to.encode(), 0):
        raise OSError(ctypes.get_errno(), os.strerror(ctypes.get_errno()), to)


def lsof(*what):
    """(pid, command, name) of every match."""
    out, pid, command = [], 0, ""
    for line in subprocess.run(["lsof", "-nP", "-Fpcn", *what], capture_output=True, text=True).stdout.splitlines():
        if line[0] == "p":
            pid = int(line[1:])
        elif line[0] == "c":
            command = line[1:]
        elif line[0] == "n":
            out.append((pid, command, line[1:]))
    return out


def inside(folder):
    """The processes at work in the folder, whoever started them."""
    return [(pid, command) for pid, command, cwd in lsof("-a", "-d", "cwd", "-u", str(os.getuid())) if (cwd + "/").startswith(folder + "/")]


def descendants(pid):
    table = [tuple(map(int, line.split())) for line in subprocess.run(["ps", "-axo", "pid=,ppid="], capture_output=True, text=True).stdout.splitlines()]
    found = [pid]
    for parent in found:
        found += [p for p, pp in table if pp == parent]
    return found


def tell(pids, what):
    for pid in pids:
        with contextlib.suppress(ProcessLookupError, PermissionError):
            os.kill(pid, what)


def end(pid, folder):
    """The agent and all it left running, also what it detached."""
    tell(descendants(pid), signal.SIGKILL)
    for _ in range(5):
        if not (left := [p for p, _ in inside(folder)]):
            return
        tell(left, signal.SIGKILL)
        time.sleep(0.2)


START = re.compile(r"\bcerne\s+gauntlet\s+(?:artifact|pass|critic|judge-pack)\b(?![^|;&\n]*--help)(?!')")
ROLE = re.compile(r"\b(?:cr[ií]tic[oa]?|judge|ju[ií]za?|gauntlet)\b", re.I)


def opens_gauntlet(event):
    """The step that opens the critic's loop, if this event is one."""
    if event.get("type") != "assistant":
        return None
    for part in event.get("message", {}).get("content", []):
        if not isinstance(part, dict) or part.get("type") != "tool_use":
            continue
        given = part.get("input") or {}
        if part["name"] == "Bash" and (m := START.search(given.get("command", ""))):
            return m[0]
        if part["name"] in ("Agent", "Task"):
            who = " ".join(str(given.get(k, "")) for k in ("name", "description", "subagent_type"))
            if ROLE.search(who):
                return f"agent: {who.strip()}"
    return None


WEIGHT = {"input": 1, "output": 5, "write_5m": 1.25, "write_1h": 1.25, "cache_read": 0.1}  # the ones of `cerne cost`


def total(calls):
    out = {k: sum(c[k] for c in calls) for k in WEIGHT}
    return {**out, "weighted": round(sum(out[k] * w for k, w in WEIGHT.items()), 1), "calls": len(calls)}


class Run:
    """One agent at work in its folder, from its start to its end, and what was seen of it."""

    def __init__(self, folder):
        self.folder, self.work, self.began = folder, f"{folder}/box/work", time.time()
        self.result, self.answered, self.late, self.snapshot, self.ports = None, False, False, None, set()

    def follow(self, command, env, message, limit_min, running):
        """Until the agent, and what cerne left at work, end; the stream is kept as it comes."""
        with open(f"{self.folder}/stream.jsonl", "w") as stream, open(f"{self.folder}/stderr.log", "w") as err:
            p = subprocess.Popen(command, cwd=self.work, env=env, start_new_session=True, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=err, text=True, errors="replace")
            self.pid, running[p.pid] = p.pid, self.folder
            limit, over = threading.Timer(limit_min * 60, self.out_of_time), threading.Event()
            watcher = threading.Thread(target=self.watch, args=(over,), daemon=True)
            limit.start(), watcher.start()
            try:
                p.stdin.write(message)
                p.stdin.close()
            except BrokenPipeError:
                pass  # it ended at once: its line says so
            for text in p.stdout:
                stream.write(text)
                stream.flush()
                self.notice(text)
            self.exit, self.active_s = p.wait(), round(time.time() - self.began, 1)
            limit.cancel()
        if not self.late:
            self.wait_for_cerne()
        over.set(), watcher.join()
        end(p.pid, self.folder)
        running.pop(p.pid)

    def out_of_time(self):
        self.late = True
        end(self.pid, self.folder)

    def notice(self, text):
        """What one event of the stream tells."""
        try:
            event = json.loads(text)
        except ValueError:
            return
        self.answered = self.answered or event.get("type") == "assistant"
        if event.get("type") == "result":
            self.result = event
        elif not self.snapshot and (step := opens_gauntlet(event)):
            self.keep_before(step)

    def keep_before(self, step):
        """The code as it is before the critic. The agent is held for the seconds it takes and is told nothing."""
        start = time.time()
        held = descendants(self.pid)
        tell(held, signal.SIGSTOP)
        try:
            clone(self.work, f"{self.folder}/before")
        finally:
            tell(reversed(held), signal.SIGCONT)
        self.snapshot = {"at_s": round(start - self.began, 1), "took_s": round(time.time() - start, 2), "step": step[:120]}

    def check_snapshot(self):
        """The transcripts hold every agent's steps, the stream maybe not: was there an earlier one?"""
        first = None
        for d, _, names in os.walk(f"{self.folder}/box/home/.claude/projects"):
            for n in names:
                for event in sh["events"](os.path.join(d, n)) if n.endswith(".jsonl") else []:
                    if event.get("timestamp") and opens_gauntlet(event):
                        at = datetime.datetime.fromisoformat(event["timestamp"].replace("Z", "+00:00")).timestamp()
                        first = min(first or at, at)
        behind = self.began + self.snapshot["at_s"] - first if first else 0
        self.snapshot["late_s"] = round(behind, 1) if behind > 5 else 0

    def watch(self, over):
        """The ports the run listens on: two runs at once must not have met on one."""
        while not over.wait(2):
            mine = {*descendants(self.pid), *(p for p, _ in inside(self.folder))}
            self.ports |= {int(name.rsplit(":", 1)[1]) for p, _, name in lsof("-iTCP", "-sTCP:LISTEN") if p in mine}

    def wait_for_cerne(self, limit=15 * 60):
        """What cerne left at work (the wiki of a push) is part of the cost."""
        until = time.time() + limit
        while time.time() < until and any(command == "cerne" for _, command in inside(self.folder)):
            time.sleep(1)

    def failure(self):
        """Why the run does not count, or None: the time limit is a result, what the account or the machine refused is not."""
        if self.late:
            return None if self.answered else "time limit with no answer from the model"
        if not self.result:
            return f"no result line, exit {self.exit}: {read(f'{self.folder}/stderr.log')[-200:]}"
        if self.result.get("is_error") and self.result.get("subtype") != "error_max_turns":
            return str(self.result.get("result") or self.result.get("subtype"))
        return None


class Round:
    def __init__(self, path, work):
        self.dir = os.path.dirname(os.path.realpath(path))
        self.cfg = json.loads(read(path))
        self.work = os.path.realpath(work)
        self.sides = ("with", *self.cfg["instructions"])
        self.running, self.writing = {}, threading.Lock()
        os.makedirs(f"{self.work}/out", exist_ok=True)

    def file(self, name):
        return os.path.join(self.dir, self.cfg[name])

    # --- the copies ---

    def prepare(self, side):
        if side not in self.sides:
            die(f"the side is one of {', '.join(self.sides)}")
        ready, part = f"{self.work}/ready/{side}", f"{self.work}/ready/{side}.part"
        if os.path.exists(ready):
            die(f"{ready} exists already")
        shutil.rmtree(part, ignore_errors=True)
        try:
            write(f"{part}/private_commit", self.private_commit())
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
        if side != "with":
            self.remove_cerne(side, work)
        write(f"{work}/{SETTINGS}", settings_for(settings, side, self.cfg["cerne_paths"]))
        if side == "with":
            self.add_cerne(box)
        if "setup" in self.cfg:
            subprocess.run(["bash", self.file("setup")], cwd=work, env={**os.environ, "SIDE": side, "BOX": box}, check=True)
        git(work, "add", "-A")
        git(work, "-c", "core.hooksPath=/dev/null", "commit", "-qm", "chore: prepara a pasta de trabalho")
        if side != "with":
            self.no_leak(side, work)

    def layers(self, side):
        return [os.path.join(self.dir, name) for name in self.cfg["instructions"][side]]

    def remove_cerne(self, side, work):
        """The project as if it had never had cerne: its files leave the history too, and the
        instructions written for this side come in."""
        gone = [*self.cfg["cerne_paths"], SETTINGS]
        flags = [f for p in gone for f in ("--path-glob" if "*" in p else "--path", p)]
        subprocess.run(["git", "filter-repo", "--quiet", "--force", "--invert-paths", *flags], cwd=work, check=True, env={**os.environ, **sh["GIT_ENV"]}, capture_output=True)
        shutil.rmtree(f"{work}/.git/filter-repo", ignore_errors=True)  # the map to the commits of before
        for source in self.layers(side):
            shutil.copytree(source, work, dirs_exist_ok=True)

    def add_cerne(self, box):
        work = f"{box}/work"
        git(box, "init", "-q", "--bare", "-b", "start", "base.git")
        fetch_commit(self.cfg["base"], self.cfg["base_commit"], f"{box}/base.git")
        git(f"{box}/base.git", "symbolic-ref", "HEAD", "refs/heads/main")
        write(f"{work}/.cernerc", open_gates(read(f"{work}/.cernerc")))
        shutil.copy2(self.cfg["cerne"], f"{box}/bin/cerne")
        self.home(box)
        for args in (["pull"], ["skill", "install", "--provider", "claude"], ["next"]):  # the first `next` renews what is old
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

    def no_leak(self, side, work):
        """What a side without cerne must not have, looked for and not assumed."""
        files = git(work, "ls-files", "-z").split("\0")
        ours = {os.path.relpath(os.path.join(d, n), source) for source in self.layers(side) for d, _, names in os.walk(source) for n in names}
        left = [p for p in files if matches(p, self.cfg["cerne_paths"]) and p not in ours]
        left += [p for p in sorted(ours | {SETTINGS}) if CERNE.search(read(f"{work}/{p}"))]
        past = git(work, "log", "--format=", "--name-only", "-z", "main~1").split("\0")
        if (refs := git(work, "for-each-ref", "--format=%(refname)").split()) != ["refs/heads/main"]:
            left += refs
        left += [f"{p} (history)" for p in sorted(set(past)) if matches(p.strip("\n"), self.cfg["cerne_paths"])]
        if left:
            die(f"cerne is left on the side {side}: {', '.join(left[:10])}")

    # --- one run ---

    def private_commit(self):
        """What was fixed before the round: no run starts from anything else (criterion 21)."""
        if git(self.dir, "status", "--porcelain").strip():
            die(f"{self.dir} has changes outside a commit")
        return git(self.dir, "rev-parse", "HEAD").strip()

    def door(self):
        path = f"{self.work}/door.json"
        if not os.path.exists(path):
            die("the door is closed: the owner opens it with 'benchmark_private.py door'")
        return json.loads(read(path))

    def message(self, task):
        """The request, byte for byte, with its picture."""
        t = self.cfg["tasks"][task]
        with open(f"{self.dir}/{t['request']}", encoding="utf-8", newline="") as f:
            content = [{"type": "text", "text": f.read()}]
        if "image" in t:
            with open(f"{self.dir}/{t['image']}", "rb") as f:
                data = base64.b64encode(f.read()).decode()
            content.append({"type": "image", "source": {"type": "base64", "media_type": f"image/{t['image'].rsplit('.', 1)[1]}", "data": data}})
        return json.dumps({"type": "user", "message": {"role": "user", "content": content}}, ensure_ascii=False) + "\n"

    def command(self, claude):
        c = self.cfg
        return [claude, "-p", "--model", c["model"], "--effort", c["effort"], "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
                "--permission-mode", "bypassPermissions", "--setting-sources", "project,local", "--strict-mcp-config",
                "--append-system-prompt", read(self.file("system")).replace("{limit}", str(c["limit_min"])), "--disallowedTools", "WebFetch", "WebSearch"]

    def lines(self, name):
        path = f"{self.work}/out/{name}.ndjson"
        return [json.loads(line) for line in read(path).splitlines()] if os.path.exists(path) else []

    def place(self, folder, side, claude, port=None, word=""):
        """A copy of the side for one run: its environment and its sandbox."""
        box = f"{folder}/box"
        os.makedirs(folder)
        clone(f"{self.work}/ready/{side}/box", box)
        clone(f"{box}/work/.git", f"{folder}/pristine.git")
        self.home(box)
        # the CLI keeps its login from what it starts: cerne's calls get theirs here, and are told apart by it
        write(f"{box}/shim/claude", f"#!/bin/sh\nCLAUDE_CODE_OAUTH_TOKEN={word}-own exec {shlex.quote(claude)} \"$@\"\n")
        os.chmod(f"{box}/shim/claude", 0o755)
        env = self.env(box, side)
        env.update(PATH=f"{box}/shim:{env['PATH']}", ANTHROPIC_BASE_URL=f"http://127.0.0.1:{port}", CLAUDE_CODE_OAUTH_TOKEN=word)
        return env, sh["profile"](box, port, [os.path.dirname(claude), *map(os.path.realpath, self.cfg.get("read", []))])

    def attempt(self, side, command):
        """A command where the agent would run it, with no model: what fails here is the box's doing."""
        folder = tempfile.mkdtemp(prefix="try-", dir=self.work)
        try:
            env, rules = self.place(f"{folder}/x", side, os.path.realpath(self.cfg["claude"]))
            p = subprocess.Popen(["/usr/bin/sandbox-exec", "-p", rules, *command], cwd=f"{folder}/x/box/work", env=env, stdin=subprocess.DEVNULL, start_new_session=True)
            self.running[p.pid] = folder
            code = p.wait()
            end(p.pid, folder)
            self.running.pop(p.pid)
            return code
        finally:
            shutil.rmtree(folder, ignore_errors=True)

    def fixed(self, side):
        """The private commit, the CLI and its version, if they are the ones the round is fixed on."""
        commit, claude = self.private_commit(), os.path.realpath(self.cfg.get("claude") or shutil.which("claude") or die("no claude"))
        if read(f"{self.work}/ready/{side}/private_commit") != commit:
            die(f"the copy of the side {side} was made from other inputs: prepare it again")
        cli = subprocess.run([claude, "--version"], capture_output=True, text=True).stdout.strip()
        if self.cfg.get("cli", cli) != cli:
            die(f"the CLI is {cli}, and the round is fixed on {self.cfg['cli']}")
        return commit, claude, cli

    def run(self, task, side, rep, record="runs"):
        """One repetition on one side; adds a line to out/<record>.ndjson and returns it."""
        door, (commit, claude, cli) = self.door(), self.fixed(side)
        attempt = 1 + sum((x["task"], x["side"], x["rep"]) == (task, side, rep) for x in self.lines(record))
        # the agent sees its own path: the name says neither the task nor the side
        name = "r-" + hashlib.sha256(f"{task}-{side}-{rep}-{attempt}".encode()).hexdigest()[:10]
        folder = f"{self.work}/{name}"
        env, rules = self.place(folder, side, claude, door["port"], f"{door['secret']}.{name}")
        run = Run(folder)
        run.follow(["/usr/bin/sandbox-exec", "-p", rules, *self.command(claude)], env, self.message(task), self.cfg["limit_min"], self.running)
        if run.snapshot:
            run.check_snapshot()
        line = {"task": task, "side": side, "rep": rep, "attempt": attempt, "run": name, "status": "ok", "private_commit": commit, "cli": cli,
                "model": self.cfg["model"], "effort": self.cfg["effort"], "began": round(run.began, 1), "active_s": run.active_s, "ports": sorted(run.ports),
                "snapshot": run.snapshot, "diffs": self.diffs(run, f"{task}-{side}-{rep}-{attempt}"), "stopped": ["time-limit"] if run.late else []}
        self.count(line, name, run.began)
        if why := run.failure():
            line.update(status="failure", reason=why[:200])
        if not os.path.getsize(f"{self.work}/out/{line['diffs']['final']}"):
            line["stopped"].append("no-change")
        with self.writing, open(f"{self.work}/out/{record}.ndjson", "a") as f:
            f.write(json.dumps(line, sort_keys=True, ensure_ascii=False) + "\n")
        print(f"{task} {side} {rep}: {line['status']} {line.get('reason', '')}".rstrip(), flush=True)
        return line

    def count(self, line, name, began):
        calls = lambda run: [json.loads(x) for x in read(path).splitlines()] if os.path.exists(path := f"{self.work}/usage/{run}.ndjson") else []
        own, agent = calls(f"{name}-own"), calls(name)
        every = own + agent
        line["tokens"] = {"total": total(every)}
        line["own_calls"] = total(own)
        line["models"] = {m: total([c for c in every if c["model"] == m]) for m in sorted({c["model"] for c in every if c["model"]})}
        line["refused_calls"] = sum(c["status"] != 200 for c in every)
        if line["snapshot"]:
            cut = began + line["snapshot"]["at_s"]
            line["tokens"]["before"] = total([c for c in every if c["began"] < cut])
            line["tokens"]["after"] = total([c for c in every if c["began"] >= cut])

    def diffs(self, run, name):
        """The patch of each tree the run left, by label."""
        out = {}
        for label, tree in (("before", f"{run.folder}/before"), ("final", run.work)):
            if os.path.isdir(tree):
                out[label] = f"diffs/{name}-{label}.patch"
                self.diff(run.folder, tree, f"{self.work}/out/{out[label]}")
        return out

    def diff(self, folder, tree, to):
        """What the run left, read through a repository the agent never saw."""
        os.makedirs(os.path.dirname(to), exist_ok=True)
        cmd = ["git", "--git-dir", f"{folder}/pristine.git", "--work-tree", tree, "-c", "core.bare=false", "-c", "core.hooksPath=/dev/null"]
        env = {**os.environ, **sh["GIT_ENV"]}
        subprocess.run([*cmd, "add", "-A", "--", ".", ":!.claude/worktrees"], cwd=tree, env=env, check=True, capture_output=True)
        with open(to, "wb") as f:
            subprocess.run([*cmd, "diff", "--cached", "--no-ext-diff", "--no-renames", "--binary", "refs/heads/main"], cwd=tree, env=env, check=True, stdout=f)

    # --- the round ---

    def play(self, names, record):
        """Every side of each repetition, at most at_once runs together; what is already
        recorded is not run again. The side that starts changes from one repetition of a task to the next."""
        done = {(x["task"], x["side"], x["rep"]) for x in self.lines(record) if x["status"] == "ok"}
        runs = []
        for n, name in enumerate(names):
            first = sum(x[:-1] == name[:-1] for x in names[:n]) % len(self.sides)
            runs += [(name[:-1], side, int(name[-1])) for side in self.sides[first:] + self.sides[:first]]
        failed = threading.Event()

        def one(run):
            if failed.is_set():
                return
            try:
                if self.run(*run, record)["status"] != "ok":
                    failed.set()
            except BaseException:
                failed.set()
                raise

        with ThreadPoolExecutor(self.cfg.get("at_once", 1)) as pool:
            list(pool.map(one, [x for x in runs if x not in done]))
        if failed.is_set():
            die("stopped on a failure: fix its cause and run it again")

    def price(self):
        """One repetition that tells the cost, out of the count."""
        self.play([self.cfg["price"]], "price")

    def round(self):
        self.play(self.cfg["order"], "runs")


# --- the door to the model ---

class Usage:
    """What one answer cost, read as it goes by."""

    def __init__(self, stream):
        self.stream, self.rest, self.split = stream, b"", False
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
        # the last event repeats the writes as one sum, without the split the first one gave
        write = usage.get("cache_creation") or ({} if self.split else {"ephemeral_5m_input_tokens": usage.get("cache_creation_input_tokens")})
        self.split = self.split or "cache_creation" in usage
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


def open_door(round_):
    """In the owner's terminal: the login is typed there, once, and lives in this process only."""
    login = getpass.getpass("Token of 'claude setup-token' (it is not shown): ").strip()
    door = Door(round_.work, login, os.environ.get("BENCHMARK_UPSTREAM", "https://api.anthropic.com"))
    door.start()
    try:
        address, claude = json.loads(read(f"{round_.work}/door.json")), round_.cfg.get("claude") or shutil.which("claude")
        with tempfile.TemporaryDirectory() as home:
            env = {"HOME": home, "PATH": os.environ["PATH"], "ANTHROPIC_BASE_URL": f"http://127.0.0.1:{address['port']}", "CLAUDE_CODE_OAUTH_TOKEN": f"{address['secret']}.login",
                   "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1", "DISABLE_AUTOUPDATER": "1"}
            p = subprocess.run([claude, "-p", "--safe-mode", "--model", round_.cfg["model"], "Reply with the word ok."], cwd=home, env=env, capture_output=True, text=True, timeout=180)
        if p.returncode:  # only the status: the CLI's words could quote the login
            status = re.search(r"\b[45]\d\d\b", p.stdout + p.stderr)
            die(f"the login did not work ({'HTTP ' + status[0] if status else f'exit {p.returncode}'})")
        stops = {signal.SIGINT, signal.SIGTERM}
        for one in stops:  # started with & from a script, SIGINT comes ignored and would never arrive
            signal.signal(one, signal.default_int_handler)
        signal.pthread_sigmask(signal.SIG_BLOCK, stops)
        print("the door is open: leave this terminal as it is, and press Ctrl-C when the round ends", flush=True)
        signal.sigwait(stops)
        print("the door is closed")
    finally:
        door.stop()


def main():
    verb, *args = sys.argv[1:] or [""]
    if not (path := os.environ.get("BENCHMARK_ROUND")):
        die("set BENCHMARK_ROUND to the round.json of the private folder")
    round_ = Round(path, os.environ.get("BENCHMARK_WORK") or die("set BENCHMARK_WORK to the folder of the runs"))

    def stop(*_):  # each agent has its own group: without this it would go on spending
        for pid, folder in list(round_.running.items()):
            end(pid, folder)
        os._exit(130)

    if verb == "door" and not args:
        return open_door(round_)
    signal.signal(signal.SIGINT, stop)
    signal.signal(signal.SIGTERM, stop)
    if verb == "prepare" and len(args) == 1:
        round_.prepare(args[0])
    elif verb == "try" and len(args) >= 2 and args[0] in round_.sides:
        sys.exit(round_.attempt(args[0], args[1:]))
    elif verb == "price" and not args:
        round_.price()
    elif verb == "round" and not args:
        round_.round()
    else:
        die("usage: benchmark_private.py door | prepare <side> | try <side> <command> | price | round")


if __name__ == "__main__":
    main()
