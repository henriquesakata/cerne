#!/bin/sh
# Tests for scripts/card-sides.py with an invented backend and invented transcripts (F-0787).
#   sh scripts/card-sides_test.sh
here=$(cd "$(dirname "$0")" && pwd)
exec python3 -I - "$here/card-sides.py" <<'PY'
import json, os, subprocess, sys, tempfile

script, root, failed = sys.argv[1], os.path.realpath(tempfile.mkdtemp()), []
SINCE, RECRUIT, UNTIL = "2026-01-10T00:00:00Z", "2026-02-10T00:00:00Z", "2026-02-17T00:00:00Z"


def check(name, got, want):
    ok = got == want
    print(("ok   " if ok else "FAIL ") + name)
    if not ok:
        failed.append(name)
        print(f"     | got  {got!r}\n     | want {want!r}")


def t(day, clock="12:00:00"):
    """Day 1 is 2026-01-01; day 32 is 2026-02-01."""
    return f"2026-{1 + (day - 1) // 31:02d}-{1 + (day - 1) % 31:02d}T{clock}Z"


class World:
    def __init__(self):
        self.dir = tempfile.mkdtemp(dir=root)
        self.backend, self.transcripts, self.repo = (f"{self.dir}/{n}" for n in ("backend", "transcripts", "repo"))
        self.commits, self.events, self.parents, self.runs = {}, [], {}, []

    def doc(self, at, card, name, text):
        self.commits.setdefault(at, {})[f"content/features/{card}/{name}.md"] = text

    def event(self, at, card, kind, **payload):
        self.events.append({"at": at, "entity_id": card, "type": kind, "payload": payload or None})

    def transcript(self, description, at, lines=(), agent="dev", cwd="{repo}/.claude/worktrees/w", brief="build it", project="proj"):
        self.runs.append((project, description, agent, cwd, [{"type": "user", "timestamp": at, "message": {"content": brief}}, *lines]))

    def build(self):
        env = {**os.environ, "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t",
               "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"}
        for d in (self.backend + "/events", self.backend + "/entities/features", self.transcripts, self.repo + "/.git"):
            os.makedirs(d)
        git = lambda *a, at=None: subprocess.run(["git", "-C", self.backend, *a], check=True, capture_output=True,
                                                 env={**env, **({"GIT_AUTHOR_DATE": at, "GIT_COMMITTER_DATE": at} if at else {})})
        git("init", "-q")
        for at, files in sorted(self.commits.items()):
            for path, text in files.items():
                os.makedirs(os.path.dirname(f"{self.backend}/{path}"), exist_ok=True)
                open(f"{self.backend}/{path}", "w").write(text)
            git("add", "-A")
            git("commit", "-qm", "doc", at=at)
        with open(f"{self.backend}/events/2026-01.ndjson", "w") as f:  # not in time order, like the real file
            f.writelines(json.dumps(e) + "\n" for e in reversed(self.events))
        for card in {e["entity_id"] for e in self.events}:
            entity = {"id": card, **({"parent": self.parents[card]} if card in self.parents else {})}
            json.dump(entity, open(f"{self.backend}/entities/features/{card}.json", "w"))
        for n, (project, description, agent, cwd, lines) in enumerate(self.runs):
            d = f"{self.transcripts}/{project}/session/subagents"
            os.makedirs(d, exist_ok=True)
            json.dump({"agentType": agent, "description": description}, open(f"{d}/agent-{n:03d}.meta.json", "w"))
            with open(f"{d}/agent-{n:03d}.jsonl", "w") as f:
                for line in lines:
                    f.write(line if isinstance(line, str) else json.dumps({**line, "cwd": cwd.replace("{repo}", self.repo)}))
                    f.write("\n")
        return self

    def run(self, *extra, backend=None, transcripts=None, repo=None, window=(SINCE, RECRUIT, UNTIL)):
        return subprocess.run([sys.executable, "-I", script, backend or self.backend, transcripts or self.transcripts,
                               repo or self.repo, "--since", window[0], "--recruit-until", window[1], "--until", window[2], *extra],
                              capture_output=True, text=True)


# F-0787 crit. 20
w = World()
w.event(t(11), "F-9002", "feature.created")
w.doc(t(11), "F-9002", "spec", "x\n")
w.transcript("Build F-9002", t(1))
w.build()
p = w.run()
check("valid inputs are accepted", (p.returncode, p.stderr), (0, ""))


def refused(name, message, p):
    check(name, (p.returncode != 0, p.stdout, message in p.stderr or p.stderr), (True, "", True))


refused("no backend folder", "no backend folder", w.run(backend=root + "/nope"))
os.makedirs(w.dir + "/plain")
refused("backend without git", "not a git repository", w.run(backend=w.dir + "/plain"))
refused("no transcripts folder", "no transcripts folder", w.run(transcripts=root + "/nope"))
refused("no repository folder", "no repository folder", w.run(repo=root + "/nope"))
os.makedirs(w.dir + "/wt")
open(w.dir + "/wt/.git", "w").write("gitdir: elsewhere\n")
refused("a worktree as the repository", "is a worktree", w.run(repo=w.dir + "/wt"))
os.makedirs(w.dir + "/other/.git")
refused("no builder run inside the repository", "no builder run", w.run(repo=w.dir + "/other"))
for bad in ("2026-01-10", "2026-01-10T00:00:00", "2026-13-01T00:00:00Z"):
    refused(f"instant {bad}", "not an RFC 3339 instant", w.run(window=(bad, RECRUIT, UNTIL)))
    refused(f"last instant {bad}", "not an RFC 3339 instant", w.run(window=(SINCE, RECRUIT, bad)))

sys.exit(1 if failed else 0)
PY
