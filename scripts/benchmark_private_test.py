#!/usr/bin/env python3
"""Tests of scripts/benchmark_private.py with an invented project, a fake agent and a
fake model (F-0753). No model is called.
  python3 scripts/benchmark_private_test.py [Class[.test]]
The isolation is macOS sandbox-exec: elsewhere there is nothing to test."""
import base64, http.client, http.server, json, os, shutil, subprocess, sys, tempfile, threading, time, unittest

HERE = os.path.dirname(os.path.realpath(__file__))
sys.path.insert(0, HERE)
import benchmark_private as bp  # noqa: E402

ENV = dict(os.environ, GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1", GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com",
           GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com")
URL = "git@example.com:acme/docs.git"


def git(repo, *a):
    return subprocess.run(["git", "-C", repo, *a], check=True, env=ENV, capture_output=True, text=True).stdout.strip()


def put(path, text, mode=0o644):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        f.write(text)
    os.chmod(path, mode)


def commit(repo, msg):
    git(repo, "add", "-A", "-f")
    git(repo, "commit", "-qm", msg)
    return git(repo, "rev-parse", "HEAD")


def got(path):
    with open(path) as f:
        return f.read()


class Project(unittest.TestCase):
    """An invented project with cerne, its documents base and the round's private folder."""

    @classmethod
    def setUpClass(cls):
        # not a tmp.* name: those are what a run may open
        cls.tmp = os.path.realpath(tempfile.mkdtemp(prefix="bench.", dir=os.environ.get("BENCHMARK_TEST_DIR")))
        cls.addClassCleanup(shutil.rmtree, cls.tmp, ignore_errors=True)
        code, base = f"{cls.tmp}/code", f"{cls.tmp}/base"
        git(cls.tmp, "init", "-q", "-b", "main", code)
        put(f"{code}/AGENTS.md", "OLD-CERNE-RULE: cerne governs all work\n")
        put(f"{code}/.docs/old.md", "HISTORY-MARK\n")
        commit(code, "with documents in the tree")
        git(code, "rm", "-rq", ".docs")
        put(f"{code}/.cernerc", f'project_id = "tiny"\nbackend = "{URL}"\n\n[gates]\n  work_gate = "off"\n')
        put(f"{code}/AGENTS.md", "Start with `cerne next`.\n")
        put(f"{code}/CLAUDE.md", "@AGENTS.md\n")
        put(f"{code}/.claude/agents/dev.md", "Read your profile in cerne.\n")
        put(f"{code}/.claude/hooks/cerne-next.sh", "cerne next\n")
        put(f"{code}/.claude/hooks/lint.sh", "echo lint\n")
        hook = lambda name: {"hooks": [{"type": "command", "command": f'sh "$CLAUDE_PROJECT_DIR/.claude/hooks/{name}"'}]}
        put(f"{code}/.claude/settings.json", json.dumps({"env": {"CERNE_ACTOR": "agent", "KEEP": "1"}, "permissions": {"allow": ["Bash(cerne show *)", "Bash(ls)"]},
            "enabledPlugins": {"x@y": True}, "extraKnownMarketplaces": {"y": {}},
            "hooks": {"SessionStart": [hook("cerne-next.sh")], "PostToolUse": [hook("lint.sh")]}}))
        put(f"{code}/.gitignore", ".docs/\ndeps/\n")
        put(f"{code}/product/cerne-service.txt", "the product talks to cerne\n")
        put(f"{code}/page.txt", "before\n")
        cls.start = commit(code, "the starting point")
        put(f"{code}/page.txt", "LATER-MARK\n")
        commit(code, "after the starting point")
        git(cls.tmp, "init", "-q", "-b", "main", base)
        stamp = {"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z"}
        put(f"{base}/project.json", '{"name": "Tiny", "modules": null}\n')
        put(f"{base}/entities/notes/N-0001.json", json.dumps({"id": "N-0001", "title": "A lesson", "state": "active", "components": ["store"], **stamp}))
        put(f"{base}/content/notes/N-0001.md", "# A lesson\n\nLESSON-MARK\n")
        cls.cut = commit(base, "until the cut")
        put(f"{base}/content/notes/N-0002.md", "# The answer\n\nAFTER-CUT-MARK\n")
        commit(base, "after the cut")
        cls.binary = f"{cls.tmp}/cerne"
        subprocess.run(["go", "build", "-o", cls.binary, "./cmd/cerne"], cwd=os.path.dirname(HERE), check=True)
        r = f"{cls.tmp}/private"
        put(f"{r}/requests/A.md", "Troque a cor do título.\nCom acento, sem quebra no fim.")
        with open(f"{r}/requests/A.png", "wb") as f:
            f.write(b"\x89PNG\x00\x01")
        put(f"{r}/requests/B.md", "Outro pedido.\n")
        put(f"{r}/system.md", "Ninguém responde perguntas. Você tem {limit} minutos.\n")
        put(f"{r}/rules/AGENTS.md", "The whole set of rules.\n")
        put(f"{r}/rules/.claude/agents/dev.md", "A profile with its rules.\n")
        put(f"{r}/setup.sh", 'mkdir -p deps && echo "$SIDE" >deps/side && echo ready >deps/ready\n')
        put(f"{r}/round.json", json.dumps({
            "code": code, "commit": cls.start, "base": base, "base_commit": cls.cut, "cerne": cls.binary, "claude": f"{cls.tmp}/fake/claude",
            "model": "fake-model", "effort": "medium", "limit_min": 180, "system": "system.md", "instructions": "rules", "setup": "setup.sh",
            "cerne_paths": [".cernerc", ".docs", ".claude/hooks/cerne-*", ".claude/agents", "AGENTS.md", "CLAUDE.md"],
            "tasks": {"A": {"request": "requests/A.md", "image": "requests/A.png"}, "B": {"request": "requests/B.md"}},
            "price": "B0", "order": ["A2", "B1", "A1"]}))
        git(cls.tmp, "init", "-q", "-b", "main", r)
        cls.private = commit(r, "frozen before the round")
        cls.work = f"{cls.tmp}/runs"
        cls.round = bp.Round(f"{r}/round.json", cls.work)


class Copies(Project):  # F-0753 crit. 18, 19, 20
    @classmethod
    def setUpClass(cls):
        super().setUpClass()
        for side in bp.SIDES:
            cls.round.prepare(side)

    def side(self, side):
        return f"{self.work}/ready/{side}/box"

    def test_both_start_from_the_same_code_and_nothing_later(self):
        for side in bp.SIDES:
            w = f"{self.side(side)}/work"
            self.assertEqual(got(f"{w}/page.txt"), "before\n")
            self.assertEqual(git(w, "remote"), "")
            self.assertEqual(git(w, "status", "--short"), "")
            self.assertNotIn("LATER-MARK", git(w, "log", "--all", "-p"))
            self.assertFalse(self.git_objects(w, "LATER-MARK"))
            self.assertEqual(got(f"{w}/product/cerne-service.txt"), "the product talks to cerne\n")
            self.assertEqual(got(f"{w}/deps/side").strip(), side)
            self.assertGreater(int(git(w, "rev-list", "--count", "HEAD")), 1)  # a project without cerne has a history too

    def git_objects(self, repo, mark):
        """Whether any object, reachable or not, holds the mark."""
        return mark in subprocess.run(["git", "-C", repo, "cat-file", "--batch-all-objects", "--batch"], env=ENV, check=True, capture_output=True).stdout.decode(errors="replace")

    def test_without_has_nothing_of_cerne(self):
        w = f"{self.side('without')}/work"
        for path in (".cernerc", ".docs", ".claude/hooks/cerne-next.sh"):
            self.assertFalse(os.path.exists(f"{w}/{path}"), path)
        self.assertEqual(got(f"{w}/AGENTS.md"), "The whole set of rules.\n")
        self.assertEqual(got(f"{w}/.claude/agents/dev.md"), "A profile with its rules.\n")
        for mark in ("HISTORY-MARK", "OLD-CERNE-RULE", "cerne next", "profile in cerne", URL):
            self.assertFalse(self.git_objects(w, mark), mark)
        settings = json.loads(got(f"{w}/.claude/settings.json"))
        self.assertEqual(settings, {"env": {"KEEP": "1"}, "permissions": {"allow": ["Bash(ls)"]},
                                    "hooks": {"PostToolUse": [{"hooks": [{"type": "command", "command": 'sh "$CLAUDE_PROJECT_DIR/.claude/hooks/lint.sh"'}]}]}})
        for path in ("base.git", "bin/cerne", "cache"):
            self.assertFalse(os.path.exists(f"{self.side('without')}/{path}"), path)

    def test_with_is_the_project_as_it_is(self):
        w = f"{self.side('with')}/work"
        self.assertEqual(got(f"{w}/AGENTS.md"), "Start with `cerne next`.\n")
        settings = json.loads(got(f"{w}/.claude/settings.json"))
        self.assertIn("SessionStart", settings["hooks"])
        self.assertNotIn("enabledPlugins", settings)  # a plugin of the network: neither side can have it
        rc = got(f"{w}/.cernerc")
        self.assertIn(URL, rc)
        self.assertIn('approve = "auto"', rc)
        self.assertIn('accept = "auto"', rc)
        self.assertIn('work_gate = "off"', rc)
        self.assertIn("LESSON-MARK", "".join(got(os.path.join(d, n)) for d, _, names in os.walk(f"{w}/.docs") for n in names if n.endswith(".md")))

    def test_the_base_stops_at_the_cut(self):
        b = f"{self.side('with')}/base.git"
        self.assertEqual(git(b, "rev-parse", "main"), self.cut)
        self.assertFalse(self.git_objects(b, "AFTER-CUT-MARK"))
        self.assertTrue(self.git_objects(b, "LESSON-MARK"))
        self.assertEqual(git(b, "remote"), "")

    def test_a_leak_stops_the_preparation(self):
        shutil.rmtree(f"{self.work}/ready/without")
        self.addCleanup(self.round.prepare, "without")  # cleanups run from the last to the first
        put(f"{self.tmp}/private/rules/AGENTS.md", "Start with `cerne next`.\n")
        self.addCleanup(put, f"{self.tmp}/private/rules/AGENTS.md", "The whole set of rules.\n")
        with self.assertRaisesRegex(SystemExit, "AGENTS.md"):
            self.round.prepare("without")
        self.assertFalse(os.path.exists(f"{self.work}/ready/without"))


class Model(http.server.BaseHTTPRequestHandler):
    """A made-up model: answers a stream, or what the path asks for, and keeps what it was sent."""
    protocol_version = "HTTP/1.1"
    seen = []

    def log_message(self, *_):
        pass

    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        Model.seen.append((self.path, dict(self.headers), body))
        if self.headers.get("Authorization") != f"Bearer {TOKEN}":
            return self.reply(401, "application/json", b'{"type":"error"}')
        if b"overload" in body:
            return self.reply(529, "application/json", b'{"type":"error","error":{"type":"overloaded_error"}}')
        if b'"stream": true' not in body:
            return self.reply(200, "application/json", json.dumps({"model": "m-small", "usage": {"input_tokens": 3, "output_tokens": 4}}).encode())
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Transfer-Encoding", "chunked")
        self.end_headers()
        start = {"type": "message_start", "message": {"model": "m-large", "usage": {"input_tokens": 10, "output_tokens": 1, "cache_read_input_tokens": 100,
                 "cache_creation_input_tokens": 30, "cache_creation": {"ephemeral_5m_input_tokens": 10, "ephemeral_1h_input_tokens": 20}}}}
        # cut in the middle of a line, as the network does
        text = f"event: message_start\ndata: {json.dumps(start)}\n\n" + 'data: {"type":"message_delta","usage":{"output_tokens":50}}\n\ndata: {"type":"message_stop"}\n\n'
        for part in (text[:90], text[90:]):
            self.wfile.write(f"{len(part.encode()):x}\r\n{part}\r\n".encode())
            self.wfile.flush()
        self.wfile.write(b"0\r\n\r\n")

    def reply(self, code, kind, body):
        self.send_response(code)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


TOKEN = "made-up-" "login-753"


class Door(unittest.TestCase):  # F-0753 crit. 20, 28
    def setUp(self):
        self.work = os.path.realpath(tempfile.mkdtemp(prefix="bench."))
        self.addCleanup(shutil.rmtree, self.work)
        Model.seen.clear()
        model = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Model)
        threading.Thread(target=model.serve_forever, daemon=True).start()
        self.addCleanup(model.server_close)
        self.addCleanup(model.shutdown)
        self.door = bp.Door(self.work, TOKEN, f"http://127.0.0.1:{model.server_address[1]}")
        self.door.start()
        self.addCleanup(self.door.stop)
        self.address = json.loads(got(f"{self.work}/door.json"))

    def ask(self, body, path="/v1/messages?beta=true", key=None, method="POST"):
        c = http.client.HTTPConnection("127.0.0.1", self.address["port"], timeout=10)
        self.addCleanup(c.close)
        c.request(method, path, json.dumps(body), {"Authorization": f"Bearer {key or self.address['secret'] + '.run1'}", "anthropic-beta": "oauth-1,x", "Accept-Encoding": "gzip"})
        r = c.getresponse()
        return r.status, r.read().decode()

    def usage(self, run="run1"):
        path = f"{self.work}/usage/{run}.ndjson"
        return [json.loads(line) for line in got(path).splitlines()] if os.path.exists(path) else []

    def test_the_login_is_added_outside_and_the_rest_goes_as_it_came(self):
        body = {"stream": True, "system": [{"text": "ação"}]}
        code, text = self.ask(body)
        self.assertEqual(code, 200)
        self.assertIn('"message_stop"', text)
        path, headers, sent = Model.seen[0]
        self.assertEqual((path, json.loads(sent)), ("/v1/messages?beta=true", body))
        self.assertEqual(headers["anthropic-beta"], "oauth-1,x")

    def test_every_call_is_counted_by_type_with_its_time(self):
        before = time.time()
        self.ask({"stream": True})
        self.ask({"stream": False})
        a, b = self.usage()
        self.assertEqual({k: a[k] for k in ("model", "input", "output", "write_5m", "write_1h", "cache_read", "status")},
                         {"model": "m-large", "input": 10, "output": 50, "write_5m": 10, "write_1h": 20, "cache_read": 100, "status": 200})
        self.assertEqual((b["model"], b["input"], b["output"]), ("m-small", 3, 4))
        self.assertTrue(before <= a["began"] <= a["ended"] <= time.time())

    def test_a_refusal_of_the_account_is_passed_on_and_recorded(self):
        self.assertEqual(self.ask({"x": "overload"})[0], 529)
        self.assertEqual([(u["status"], u["output"]) for u in self.usage()], [(529, 0)])

    def test_nothing_else_goes_through(self):
        secret = self.address["secret"]
        for key in ("wrong.run1", secret, f"{secret}.", f"{secret}.../../x", TOKEN):
            self.assertEqual(self.ask({"stream": True}, key=key)[0], 401, key)
        for path in ("/v1/files", "/api/oauth/profile", "/v1/messages/../files", "http://example.com/v1/messages"):
            self.assertEqual(self.ask({}, path=path)[0], 403, path)
        self.assertEqual(self.ask({}, method="DELETE")[0], 501)
        self.assertEqual(Model.seen, [])

    def test_the_login_is_in_no_file(self):
        self.ask({"stream": True})
        self.assertEqual(os.stat(f"{self.work}/door.json").st_mode & 0o777, 0o600)
        for d, _, names in os.walk(self.work):
            for n in names:
                self.assertNotIn(TOKEN, got(os.path.join(d, n)))
        self.door.stop()
        self.assertFalse(os.path.exists(f"{self.work}/door.json"))


if __name__ == "__main__":
    if not shutil.which("sandbox-exec"):
        print("skip: scripts/benchmark_private.py needs macOS sandbox-exec")
        sys.exit()
    unittest.main()
