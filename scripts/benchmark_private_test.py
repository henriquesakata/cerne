#!/usr/bin/env python3
"""Tests of scripts/benchmark_private.py with an invented project, a fake agent and a
fake model (F-0753). No model is called.
  python3 scripts/benchmark_private_test.py [Class[.test]]
The isolation is macOS sandbox-exec: elsewhere there is nothing to test."""
import base64, json, os, shutil, subprocess, sys, tempfile, unittest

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


if __name__ == "__main__":
    if not shutil.which("sandbox-exec"):
        print("skip: scripts/benchmark_private.py needs macOS sandbox-exec")
        sys.exit()
    unittest.main()
