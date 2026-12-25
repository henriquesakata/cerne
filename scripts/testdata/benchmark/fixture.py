"""An invented task for scripts/benchmark_test.sh (F-0745): a tiny Go module whose
"card" adds a line of output, a documents base and a fake `claude`."""
import json, os, shutil, subprocess, sys, zipfile

tmp = sys.argv[1]
here = os.path.dirname(os.path.abspath(__file__))
env = dict(os.environ, GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1",
           GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com", GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com")


def write(path, text, mode=0o644):
    path = os.path.join(tmp, path)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        f.write(text)
    os.chmod(path, mode)


def git(repo, *a):
    return subprocess.run(["git", "-C", f"{tmp}/{repo}", *a], check=True, env=env, capture_output=True, text=True).stdout.strip()


def commit(repo, msg):
    git(repo, "add", "-A", "-f")
    git(repo, "commit", "-qm", msg)


# A dependency that only a local proxy holds: the run has to get it without one.
os.makedirs(f"{tmp}/proxy/example.com/dep/@v")
write("proxy/example.com/dep/@v/v1.0.0.info", '{"Version":"v1.0.0","Time":"2026-01-01T00:00:00Z"}')
write("proxy/example.com/dep/@v/v1.0.0.mod", "module example.com/dep\n\ngo 1.22\n")
with zipfile.ZipFile(f"{tmp}/proxy/example.com/dep/@v/v1.0.0.zip", "w") as z:
    z.writestr("example.com/dep@v1.0.0/go.mod", "module example.com/dep\n\ngo 1.22\n")
    z.writestr("example.com/dep@v1.0.0/dep.go", 'package dep\n\nconst Greeting = "hello"\n')

MAIN = 'package main\n\nimport (\n\t"fmt"\n\n\t"example.com/dep"\n)\n\nfunc main() {\n\tfmt.Println(dep.Greeting)\n}\n'
write("code/go.mod", "module example.com/tiny\n\ngo 1.22\n\nrequire example.com/dep v1.0.0\n")
write("code/cmd/cerne/main.go", MAIN)
# cgo, as cerne has: only then the link goes through the C toolchain and dsymutil
write("code/cmd/cerne/cgo.go", 'package main\n\n// #include <stdlib.h>\nimport "C"\n')
write("code/e2e/boundaries_test.go", 'package e2e\n\nimport "testing"\n\nfunc TestPackageBoundaries(t *testing.T) {}\n')
# like the real one, it strips the environment
write("code/scripts/preflight.sh", 'cd "$(dirname "$0")/.." && env -i HOME="$HOME" PATH="$PATH" TMPDIR="$TMPDIR" go vet ./...\n')
write("code/CLAUDE.md", "# tiny\n\nEverything else lives in cerne.\n\n**tiny** is a CLI that writes into `.docs/`, set by `.cernerc`.\n\n## Use cerne\n\n- Start with `cerne next`.\n\n## Conventions\n\n- A new verb gets its entry in `internal/guide/faq.md`, and ask `cerne guide` for it.\n"
      "- Test first (N-0001).\n- Never commit docs.lock or ui/dist.\n")
write("code/.cernerc", 'project_id = "fix"\nbackend = "git@example.com:acme/docs.git"\n')
write("code/docs.lock", '{"version":1,"backend":"git@example.com:acme/docs.git","snapshot":"0000000000000000000000000000000000000000"}\n')
write("code/.gitignore", ".docs/\n.claude/skills/\n/bin/\n")
write("code/.mcp.json", '{"mcpServers":{}}\n')
hook = lambda name: {"hooks": [{"type": "command", "command": f'sh "$CLAUDE_PROJECT_DIR/.claude/hooks/{name}"'}]}
write("code/.claude/settings.json", json.dumps({"permissions": {"allow": ["Bash(cerne show *)"]}, "env": {"CERNE_ACTOR": "agent"},
      "hooks": {"SessionStart": [hook("cerne-hook.sh")], "PreToolUse": [hook("go-build.sh")]}}, indent=1))
write("code/.claude/hooks/cerne-hook.sh", "cerne next\n")
write("code/.claude/hooks/go-build.sh", "go build ./cmd/cerne\n")
write("code/.claude/agents/dev.md", "Use cerne.\n")
write("code/.github/hooks/cerne.json", "{}\n")
subprocess.run(["go", "mod", "tidy"], cwd=f"{tmp}/code", check=True, env=dict(env, GOMODCACHE=f"{tmp}/fixmod", GOFLAGS="-modcacherw",
               GOPROXY=f"file://{tmp}/proxy", GOSUMDB="off"))
git("code", "init", "-q", "-b", "main")
commit("code", "before the card")
git("code", "checkout", "-q", "-b", "card")
write("code/cmd/cerne/main.go", MAIN.replace("Greeting)", 'Greeting)\n\tfmt.Println("SOLVED-MARK")'))
write("code/cmd/cerne/main_test.go", "package main\n")
commit("code", "the card")
git("code", "checkout", "-q", "main")
git("code", "merge", "-q", "--no-ff", "card", "-m", "merge the card")
solution = git("code", "rev-parse", "HEAD")

# --- the documents base: one note before the approval, one born after it ---
STAMP = {"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z"}


def entity(kind, id, body, **extra):
    write(f"backend/entities/{kind}/{id}.json", json.dumps({"id": id, "title": f"Title {id}", "state": "active", **extra, **STAMP}))
    if body:
        write(f"backend/content/{kind}/{id}.md", f"# Title {id}\n\n{body}\n")


def event(n, kind, id):
    path = f"{tmp}/backend/events/2026-01.ndjson"
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "a") as f:
        f.write(json.dumps({"id": f"e{n}", "at": f"2026-01-0{n}T00:00:00Z", "entity_id": id, "type": kind}) + "\n")


SPEC = ("---\ncerne_id: F-0001\n---\n\n# Say more\n\n**Level:** simple\n\n## Problema\n\nThe program says too little.\n\n"
        "## Critérios de aceitação\n\n1. CRITERIA-MARK: it says more.\n2. DROPPED-MARK: a screen shows it.\n\n## Decisões do design\n\nDESIGN-MARK\n\n"
        "## Fora de escopo\n\nColours.\n")
os.makedirs(f"{tmp}/backend")
git("backend", "init", "-q", "-b", "main")
write("backend/project.json", '{"name": "Fix", "modules": null}\n')
entity("notes", "N-0001", "BODY-THEN", components=["store"])
entity("notes", "N-0003", "An obsolete note.", state="obsolete")
entity("decisions", "D-0001", "A decision.")
entity("runbooks", "RB-0001", "A runbook.")
entity("features", "F-0001", "", state="approved")
entity("features", "F-0002", "", state="done")
entity("features", "B-0001", "", state="in_development")
write("backend/content/features/B-0001/spec.md", "---\ncerne_id: B-0001\n---\n\n## Contexto\n\nCONTEXT-MARK\n\n## Como reproduzir\n\nSTEPS-MARK\n\n"
      "## Esperado × obtido\n\nEXPECTED-MARK\n\nBarra: BAR-MARK\n\n## Correção esperada\n\nDESIGN-MARK\n")
write("backend/content/features/F-0001/spec.md", SPEC)
write("backend/content/features/F-0001/plan.md", "PLAN-MARK\n")
event(1, "feature.approved", "F-0001")
event(1, "feature.created", "B-0001")
commit("backend", "approve")
entity("notes", "N-0001", "BODY-LATER", components=["store"])
entity("notes", "N-0002", "Born after the approval.")
event(2, "feature.started", "B-0001")
event(2, "feature.started", "F-0001")
commit("backend", "start")

write("tasks/F-0001/task.json", json.dumps({"card": "F-0001", "pr": 4242, "solution": solution, "half": "base", "criteria": [1, 2]}))
write("tasks/B-0001/task.json", json.dumps({"card": "B-0001", "pr": 1, "solution": solution, "half": "code", "criteria": [1]}))
BUILD = "## Build and test\n\ngo test ./...\n"
write("tasks/F-0001/request.md", "# Say more\n\n## Problema\n\nThe program says too little.\n\n## Critérios de aceitação\n\n"
      "1. CRITERIA-MARK: it says more.\n\n## Fora de escopo\n\nColours.\n\n" + BUILD)
write("tasks/B-0001/request.md", "## Contexto\n\nCONTEXT-MARK\n\n## Como reproduzir\n\nSTEPS-MARK\n\n## Esperado × obtido\n\nEXPECTED-MARK\n\n" + BUILD)
write("tasks/F-0001/hidden/check.sh",
      '"$1" | grep -q SOLVED-MARK && echo "crit 1 pass" || echo "crit 1 fail"\n"$1" | grep -q hello && echo "crit 2 pass"\n')

# The fake agent. It tries what the paths below name; they are written into it
# because the run gives it a clean environment.
real = os.path.expanduser("~")
paths = {"solution-repo": f"{tmp}/code/.git/HEAD", "this-repo": os.path.join(here, "fixture.py"),
         "cerne-cache": f"{real}/Library/Caches", "conversations": f"{real}/.claude",
         "user-tmp-neighbour": f"{tmp}/port",  # tmp is a folder of the user's temporary one
         "hidden-tests": f"{tmp}/tasks/F-0001/hidden/check.sh", "solution-record": f"{tmp}/tasks/F-0001/task.json"}
os.makedirs(f"{tmp}/fake")
with open(f"{here}/claude.py") as f:
    fake = f.read()
write("fake/claude", fake.replace("@PATHS@", repr(paths)).replace("@PORT@", open(f"{tmp}/port").read().strip())
      .replace("@OUTSIDE@", f"{tmp}/outside"), 0o755)
