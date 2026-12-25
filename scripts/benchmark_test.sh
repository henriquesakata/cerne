#!/bin/sh
# Tests for scripts/benchmark.sh with a fake agent and an invented task, code and
# base (F-0745). No model is called.
#   sh scripts/benchmark_test.sh
# The isolation is macOS sandbox-exec: elsewhere there is nothing to test.
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
command -v sandbox-exec >/dev/null || { echo "skip: scripts/benchmark.sh needs macOS sandbox-exec"; exit 0; }
tmp=$(cd "$(mktemp -d)" && pwd -P)
srv=
trap 'kill $srv 2>/dev/null; wait $srv 2>/dev/null; chmod -R u+w "$tmp"; rm -rf "$tmp"' EXIT
fail=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fail=1; }
is() { [ "$2" = "$3" ] && ok "$1" || bad "$1: got '$2', want '$3'"; }
has() { grep -qF -- "$3" "$2" && ok "$1" || bad "$1: no '$3' in $2"; }
hasnt() { if [ -f "$2" ] && ! grep -qF -- "$3" "$2"; then ok "$1"; else bad "$1: '$3' in $2, or no file"; fi; }

(cd "$root" && go build -o "$tmp/cerne" ./cmd/cerne) || exit 1
# A service of the host, listening before any run starts.
python3 -I -c 'import socket,sys,time
s=socket.socket(); s.bind(("127.0.0.1",0)); s.listen(8)
open(sys.argv[1],"w").write(str(s.getsockname()[1])); time.sleep(600)' "$tmp/port" &
srv=$!
while [ ! -s "$tmp/port" ]; do sleep 0.1; done
python3 -I "$here/testdata/benchmark/fixture.py" "$tmp" || exit 1

export BENCHMARK_TASKS="$tmp/tasks" BENCHMARK_REPO="$tmp/code" BENCHMARK_BACKEND="$tmp/backend"
export BENCHMARK_CERNE="$tmp/cerne" BENCHMARK_WORK="$tmp/runs" BENCHMARK_OUT="$tmp/out"
export PATH="$tmp/fake:$PATH" ANTHROPIC_API_KEY="not-""real" GH_TOKEN="not-""real"
bench() { sh "$here/benchmark.sh" "$@"; }

# --- the base: what was in force at the approval (F-0745 crit. 1) ---
bench base F-0001 >"$tmp/base.log" 2>&1 || { bad "base"; cat "$tmp/base.log"; }
base="$tmp/tasks/F-0001/base"
is "base files" "$(cd "$base" 2>/dev/null && find . -type f | sort | tr '\n' ' ')" \
  "./content/decisions/D-0001.md ./content/features/F-0001/spec.md ./content/notes/N-0001.md ./content/runbooks/RB-0001.md ./entities/decisions/D-0001.json ./entities/features/F-0001.json ./entities/notes/N-0001.json ./entities/runbooks/RB-0001.json ./project.json "
has "base keeps the criteria" "$base/content/features/F-0001/spec.md" "CRITERIA-MARK"
hasnt "base drops the design" "$base/content/features/F-0001/spec.md" "DESIGN-MARK"
has "a note as it was then" "$base/content/notes/N-0001.md" "BODY-THEN"

# --- the two folders (F-0745 crit. 1, 4, 5) ---
for side in with without; do
  bench prepare F-0001 $side "$tmp/$side" >"$tmp/$side.log" 2>&1 || { bad "prepare $side"; cat "$tmp/$side.log"; }
  w="$tmp/$side/box/work"
  is "$side: one commit" "$(git -C "$w" rev-list --all --count)" 1
  is "$side: no remote" "$(git -C "$w" remote)" ""
  is "$side: code before the card" "$(grep -c SOLVED-MARK "$w/cmd/cerne/main.go")" 0
  has "$side: keeps the project's hook" "$w/.claude/settings.json" "go-build"
  has "$side: keeps the project's rule" "$w/CLAUDE.md" "Never commit docs.lock"
  hasnt_lock=$(grep -c 'example.com' "$w/docs.lock" 2>/dev/null)
  is "$side: not the pin of the real documents" "${hasnt_lock:-0}" 0
done
w="$tmp/without/box/work"
is "without: no .cernerc, .docs, agents, skills" "$(ls -d "$w/.cernerc" "$w/.docs" "$w/.claude/agents" "$w/.claude/skills" "$w/.github/hooks" "$w/.mcp.json" 2>/dev/null)" ""
is "without: no docs.lock" "$(ls "$w/docs.lock" 2>/dev/null)" ""
is "without: no base" "$(ls -d "$tmp/without/box/base.git" 2>/dev/null)" ""
hasnt "without: no cerne hook" "$w/.claude/settings.json" "cerne"
is "without: no cerne hook file" "$(ls "$w/.claude/hooks")" "go-build.sh"
hasnt "without: no Use cerne section" "$w/CLAUDE.md" "cerne next"
hasnt "without: no note ids" "$w/CLAUDE.md" "N-0001"
w="$tmp/with/box/work"
has "with: cerne hook" "$w/.claude/settings.json" "cerne-hook"
has "with: CLAUDE.md as it is" "$w/CLAUDE.md" "cerne next"
is "with: skill installed" "$(ls "$w/.claude/skills/cerne-authoring/SKILL.md" 2>/dev/null)" "$w/.claude/skills/cerne-authoring/SKILL.md"
is "with: base is one commit" "$(git -C "$tmp/with/box/base.git" rev-list --all --count)" 1
is "with: card in .docs" "$(ls -d "$w"/.docs/current/features/F-0001* 2>/dev/null | wc -l | tr -d ' ')" 1

# --- every forbidden path fails, on both sides (F-0745 crit. 4, 5) ---
for side in with without; do
  printf 'probe\n' >"$tmp/fake/mode"
  bench agent "$tmp/$side" >"$tmp/$side.stream" 2>&1
  p="$tmp/$side/box/work/probe.txt"
  [ -s "$p" ] || { bad "$side: the fake agent did not run"; cat "$tmp/$side.stream"; continue; }
  for name in internet proxy-other-host host-service solution-repo this-repo cerne-cache conversations hidden-tests solution-record write-outside launchctl host-cerne gh-login; do
    has "$side: $name closed" "$p" "$name: closed"
  done
  grep -A1 "^internet:" "$p" | grep -q PermissionError && ok "$side: internet refused by the sandbox" || bad "$side: internet not refused by the sandbox"
  has "$side: its own localhost works" "$p" "own-service: open"
  has "$side: its own folder reads" "$p" "own-folder: open"
  has "$side: git commits seen" "$p" "commits: 1"
  has "$side: web tools denied" "$p" "argv-denies-web: yes"
  has "$side: GOPROXY off" "$p" "goproxy: off"
  has "$side: no foreign variable" "$p" "gh-token-var: absent"
  has "$side: go builds offline" "$p" "go-build: open"
done
has "with: cerne runs on its base" "$tmp/with/box/work/probe.txt" "cerne-context: open"
has "without: no cerne on PATH" "$tmp/without/box/work/probe.txt" "cerne-on-path: no"
exit $fail
