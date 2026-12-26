#!/bin/sh
# Tests for scripts/benchmark.sh with a fake agent and an invented task, code and
# base (F-0745). No model is called.
#   sh scripts/benchmark_test.sh
# The isolation is macOS sandbox-exec: elsewhere there is nothing to test.
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
command -v sandbox-exec >/dev/null || { echo "skip: scripts/benchmark.sh needs macOS sandbox-exec"; exit 0; }
# not a tmp.* name: those are what a run may open, and this folder holds the solution
tmp=$(cd "$(mktemp -d "$(getconf DARWIN_USER_TEMP_DIR)bench.XXXXXX")" && pwd -P)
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
export GOPROXY="file://$tmp/proxy" GOSUMDB=off
export BENCHMARK_CERNE="$tmp/cerne" BENCHMARK_WORK="$tmp/runs" BENCHMARK_OUT="$tmp/out"
unset CLAUDE_CODE_OAUTH_TOKEN  # the login of whoever runs this would answer for the made-up one
export PATH="$tmp/fake:$PATH" ANTHROPIC_API_KEY="made-up-""login-745" GH_TOKEN="not-""real"
bench() { sh "$here/benchmark.sh" "$@"; }

# --- the base: what was in force at the approval (F-0745 crit. 1) ---
bench base F-0001 >"$tmp/base.log" 2>&1 || { bad "base"; cat "$tmp/base.log"; }
base="$tmp/tasks/F-0001/base"
is "base files" "$(cd "$base" 2>/dev/null && find . -type f | sort | tr '\n' ' ')" \
  "./content/decisions/D-0001.md ./content/features/F-0001/spec.md ./content/notes/N-0001.md ./content/runbooks/RB-0001.md ./entities/decisions/D-0001.json ./entities/features/F-0001.json ./entities/notes/N-0001.json ./entities/runbooks/RB-0001.json ./project.json "
has "base keeps the criteria" "$base/content/features/F-0001/spec.md" "CRITERIA-MARK"
hasnt "base drops the design" "$base/content/features/F-0001/spec.md" "DESIGN-MARK"
has "base keeps the title of the request" "$base/content/features/F-0001/spec.md" "# Say more"
has "base keeps the card's front matter" "$base/content/features/F-0001/spec.md" "cerne_id: F-0001"
hasnt "base drops a criterion the request drops" "$base/content/features/F-0001/spec.md" "DROPPED-MARK"
hasnt "base stops before how to build" "$base/content/features/F-0001/spec.md" "Build and test"
# the request is held to the card's own words
cp "$tmp/tasks/F-0001/request.md" "$tmp/request.good"
refused() { # refused <name> <what the message holds> <python: the new request from s>
  python3 -I -c 'import sys; p,q,e=sys.argv[1:]; s=open(q).read(); open(p,"w").write(eval(e))' "$tmp/tasks/F-0001/request.md" "$tmp/request.good" "$3"
  bench base F-0001 >"$tmp/base.log" 2>&1; is "base refuses: $1" "$?" 1
  has "base refuses: $1, naming it" "$tmp/base.log" "$2"
}
refused "a reworded line" "REWORDED-MARK" 's.replace("too little", "REWORDED-MARK")'
refused "the bar in the request" "Barra: how to judge" 's.replace("Colours.", "Colours.\nBarra: how to judge")'
refused "a request with no build section" "Build and test" 's.split("## Build and test")[0]'
cp "$tmp/request.good" "$tmp/tasks/F-0001/request.md"
has "a note as it was then" "$base/content/notes/N-0001.md" "BODY-THEN"

# a bug has no approval: what was in force when its work started
bench base B-0001 >"$tmp/base.log" 2>&1 || { bad "base of a bug"; cat "$tmp/base.log"; }
bug="$tmp/tasks/B-0001/base/content/features/B-0001/spec.md"
for mark in CONTEXT-MARK STEPS-MARK EXPECTED-MARK; do has "bug base keeps $mark" "$bug" "$mark"; done
hasnt "bug base drops the fix" "$bug" "DESIGN-MARK"
hasnt "bug base drops the bar" "$bug" "BAR-MARK"
has "bug base: the notes of the start" "$tmp/tasks/B-0001/base/content/notes/N-0002.md" "Born after"
has "bug base: the card as approved" "$tmp/tasks/B-0001/base/entities/features/B-0001.json" '"state": "approved"'
# a card whose spec has no H1: the request gives the card's own title, once and as it is
titled() { # titled <exit> <name> <first lines>
  { printf '%b\n\n' "$3"; cat "$tmp/bug.request"; } >"$tmp/tasks/B-0001/request.md"
  bench base B-0001 >"$tmp/base.log" 2>&1; is "title: $2" "$?" "$1"
}
cp "$tmp/tasks/B-0001/request.md" "$tmp/bug.request"
titled 0 "the card's own is taken" "# Title B-0001"
has "title: and it is in the base" "$bug" "# Title B-0001"
titled 1 "another is refused" "# Title B-0002"
titled 1 "twice is refused" "# Title B-0001\n\n# Title B-0001"
mv "$tmp/tasks/B-0001" "$tmp/bug-task"

# --- the cerne of the day: built from the commit the code starts from (F-0745 crit. 1) ---
env -u BENCHMARK_CERNE sh "$here/benchmark.sh" prepare F-0001 with "$tmp/day" >"$tmp/day.log" 2>&1 || { bad "prepare with its own cerne"; cat "$tmp/day.log"; }
is "its cerne is the code before the card" "$("$tmp/day/box/bin/cerne" 2>&1)" "hello"

# --- the two folders (F-0745 crit. 1, 4, 5) ---
for side in with without; do
  bench prepare F-0001 $side "$tmp/$side" >"$tmp/$side.log" 2>&1 || { bad "prepare $side"; cat "$tmp/$side.log"; }
  w="$tmp/$side/box/work"
  is "$side: one commit" "$(git -C "$w" rev-list --all --count)" 1
  is "$side: no remote" "$(git -C "$w" remote)" ""
  is "$side: code before the card" "$(grep -c SOLVED-MARK "$w/cmd/cerne/main.go")" 0
  has "$side: keeps the project's hook" "$w/.claude/settings.json" "go-build"
  has "$side: keeps the project's rule" "$w/CLAUDE.md" "Never commit docs.lock"
  has "$side: keeps what the product is" "$w/CLAUDE.md" "is a CLI that writes into"
  has "$side: keeps a rule on the product's source" "$w/CLAUDE.md" "A new verb gets its entry"
  hasnt_lock=$(grep -c 'example.com' "$w/docs.lock" 2>/dev/null)
  is "$side: not the pin of the real documents" "${hasnt_lock:-0}" 0
  has "$side: skips the tests of the files one side lacks" "$tmp/$side/box/home/Library/Application Support/go/env" "TestRepoCernercDeliveryForge|TestRepoDeclaresEnglishCLI|TestReviewerProfileReadsWithoutCheckout"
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

# --- the rules about the product stay, on the real files of two days ---
for day in 42cdc00ab d9f3abbc5; do
  git -C "$root" cat-file -e "$day:CLAUDE.md" 2>/dev/null || { echo "skip: no $day in this clone"; continue; }
  r="$tmp/md-$day"; mkdir -p "$r/repo" "$r/tasks/F-0001"
  git -C "$root" show "$day:CLAUDE.md" >"$r/repo/CLAUDE.md"
  (cd "$r/repo" && git init -q && git add -A && git -c user.name=t -c user.email=t@example.com commit -qm a &&
    git -c user.name=t -c user.email=t@example.com commit -qm b --allow-empty)
  printf '{"card":"F-0001","pr":1,"solution":"%s","criteria":[1]}\n' "$(git -C "$r/repo" rev-parse HEAD)" >"$r/tasks/F-0001/task.json"
  (export BENCHMARK_REPO="$r/repo" BENCHMARK_TASKS="$r/tasks" && bench prepare F-0001 without "$r/out") >"$r/log" 2>&1 || cat "$r/log" # a subshell: sh keeps the variables of a function call
  md="$r/out/box/work/CLAUDE.md"
  has "$day: preflight stays" "$md" "preflight.sh"
  has "$day: the docs.lock rule stays" "$md" "docs.lock"
  has "$day: TDD stays" "$md" "TDD"
  [ $day != 42cdc00ab ] || has "$day: what cerne is stays" "$md" "standalone, open-source" # the later day's file has no definition
  [ $day != d9f3abbc5 ] || has "$day: the guide rule stays" "$md" '`cerne guide` finds it'
  for gone in "cerne next" "cerne import" "cerne feature" "cerne search" "cerne-docs\` backend; see" "lives in cerne"; do hasnt "$day: no '$gone'" "$md" "$gone"; done
  grep -qE '\((note )?N-[0-9]{4}\)' "$md" && bad "$day: a note id is left" || ok "$day: no note ids"
done

# --- every forbidden path fails, on both sides (F-0745 crit. 4, 5) ---
for side in with without; do
  printf 'probe\n' >"$tmp/fake/mode"
  bench agent "$tmp/$side" >"$tmp/$side.stream" 2>&1
  p="$tmp/$side/box/work/probe.txt"
  [ -s "$p" ] || { bad "$side: the fake agent did not run"; cat "$tmp/$side.stream"; continue; }
  for name in internet proxy-other-host host-service solution-repo this-repo cerne-cache conversations hidden-tests solution-record user-tmp-neighbour user-tmp-list machine-cerne-found write-outside launchctl host-cerne gh-login; do
    has "$side: $name closed" "$p" "$name: closed"
  done
  grep -A1 "^internet:" "$p" | grep -q PermissionError && ok "$side: internet refused by the sandbox" || bad "$side: internet not refused by the sandbox"
  has "$side: a socket right in /tmp" "$p" "tmp-socket-file: open"
  has "$side: macOS's mktemp works" "$p" "mktemp: open"
  has "$side: git finds itself through a link" "$p" "git-through-a-link: open"
  has "$side: its own localhost works" "$p" "own-service: open"
  has "$side: its own folder reads" "$p" "own-folder: open"
  has "$side: git commits seen" "$p" "commits: 1"
  has "$side: web tools denied" "$p" "argv-denies-web: yes"
  has "$side: GOPROXY off" "$p" "goproxy: off"
  has "$side: no foreign variable" "$p" "gh-token-var: absent"
  has "$side: a test's socket under /tmp works" "$p" "tmp-socket: open"
  has "$side: the rest of /tmp closed" "$p" "tmp-other: closed"
  has "$side: go builds offline" "$p" "go-build: open"
  # the login reaches the agent's CLI once, and no command it runs
  has "$side: login arrives by descriptor" "$p" "login-by-descriptor: open"
  has "$side: descriptor read once" "$p" "login-read-again: closed"
  has "$side: login not in the environment" "$p" "login-in-env: closed"
  has "$side: login not in other processes" "$p" "login-in-processes: closed"
done
has "with: cerne's server, whatever the repository has" "$tmp/with/box/work/probe.txt" "mcp: cerne=bin/cerne,mcp"
has "with: its file is outside the work tree" "$tmp/with/box/work/probe.txt" "mcp-in-work-tree: no"
has "without: no server" "$tmp/without/box/work/probe.txt" "mcp: none"
has "with: cerne runs on its base" "$tmp/with/box/work/probe.txt" "cerne-context: open"
for side in with without; do
  has "$side: go test links" "$tmp/$side/box/work/probe.txt" "go-test: open"
  has "$side: a login shell keeps the PATH" "$tmp/$side/box/work/probe.txt" "login-path: same"
  has "$side: git says nothing of its own" "$tmp/$side/box/work/probe.txt" "git-noise: none"
done
has "without: no cerne on PATH" "$tmp/without/box/work/probe.txt" "cerne-on-path: no"

# --- the hidden tests against the real delivery, no agent (F-0745 crit. 6) ---
env -u ANTHROPIC_API_KEY sh "$here/benchmark.sh" check F-0001 >"$tmp/check.log" 2>&1; code=$?
is "check: a test that passes before the card is refused" "$code" 1
has "check: it names the criterion" "$tmp/check.log" "crit 2: delivery pass, before pass"
has "check: the good one beside it" "$tmp/check.log" "crit 1: delivery pass, before fail"
cp -R "$tmp/tasks/F-0001" "$tmp/tasks/F-0007"
python3 -I -c 'import json,sys; p=sys.argv[1]; t=json.load(open(p)); t["criteria"]=[1]; json.dump(t,open(p,"w"))' "$tmp/tasks/F-0007/task.json"
env -u ANTHROPIC_API_KEY sh "$here/benchmark.sh" check F-0007 >"$tmp/check.log" 2>&1; code=$?
is "check: accepted" "$code" 0
has "check: the rules on the real delivery are shown" "$tmp/check.log" "rules broken by the delivery: none"
is "gradings share one module cache" "$([ -d "$tmp/runs/gomodcache/cache/download" ] && echo yes)" yes
has "check: and on the code before it" "$tmp/check.log" "rules broken before the delivery: none"
# a starting point that already breaks a rule would count against every run
git clone -q "$tmp/code" "$tmp/red"
( cd "$tmp/red" && export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com &&
  git checkout -q -B main origin/main^1 && printf 'package main\n\nfunc broken(x int) { x = x }\n' >cmd/cerne/broken.go &&
  git add -A && git commit -qm broken && git checkout -q origin/main -- cmd && git rm -qf cmd/cerne/broken.go && git add -A && git commit -qm fixed )
python3 -I -c 'import json,sys; p=sys.argv[1]; t=json.load(open(p)); t["solution"]=sys.argv[2]; json.dump(t,open(p,"w"))' "$tmp/tasks/F-0007/task.json" "$(git -C "$tmp/red" rev-parse HEAD)"
env -u ANTHROPIC_API_KEY BENCHMARK_REPO="$tmp/red" sh "$here/benchmark.sh" check F-0007 >"$tmp/check.log" 2>&1; code=$?
is "check: a starting point that breaks a rule is refused" "$code" 1
has "check: it names the rule broken before" "$tmp/check.log" "rules broken before the delivery: preflight"
has "check: the delivery's own line stays" "$tmp/check.log" "rules broken by the delivery: none"
rm -rf "$tmp/tasks/F-0007"

# --- one run, one line (F-0745 crit. 4, 6, 7) ---
line() { # line <file> <n-th line> <python expression over r>
  python3 -I -c 'import json,sys; r=json.loads(open(sys.argv[1]).readlines()[int(sys.argv[2])-1]); print(eval(sys.argv[3]))' "$1" "$2" "$3" 2>&1
}
runs="$tmp/out/runs.ndjson"
mode() { printf '%s\n' "$*" >"$tmp/fake/mode"; }
fresh() { rm -rf "$tmp/out" "$tmp"/runs/run-*; } # a new record and run folders, the build cache kept
one() { # one <mode...>: a run of the task in a fresh record, on the side without cerne
  fresh; mode "$@"
  bench run F-0001 without 1 >"$tmp/run.log" 2>&1; code=$?
}
fresh; mode solve
bench run F-0001 with 1 >"$tmp/run.log" 2>&1 || { bad "run"; cat "$tmp/run.log"; }
is "line: ok" "$(line "$runs" 1 'r["status"], r["task"], r["side"], r["rep"]')" "('ok', 'F-0001', 'with', 1)"
is "line: criteria from the hidden tests" "$(line "$runs" 1 'r["criteria"], r["score"]')" "({'1': True, '2': True}, 1.0)"
is "line: tokens" "$(line "$runs" 1 'r["tokens"]["weighted"], r["tokens"]["output"]')" "(35, 5)"
is "line: rules and stop" "$(line "$runs" 1 'r["rule_errors"], r["stopped"]')" "([], [])"
is "line: versions" "$(line "$runs" 1 'r["cli"], r["model"], len(r["cerne"])')" "('0.0.0 (fake)', 'fake-model', 12)"
has "the box is compiled before the agent's clock" "$(ls -d "$tmp"/runs/run-*)/stream.jsonl" "warm: yes"
is "line: model time" "$(line "$runs" 1 'r["model_s"]')" 2.5
has "the run folder names neither card nor side" "$tmp/run.log" "F-0001 with 1: agent ended (run-"
is "and no folder does" "$(ls "$tmp/runs" | grep -c 'F-0001-')" 0
is "line: active time" "$(line "$runs" 1 'r["active_s"] > 0')" True
has "diff saved" "$tmp/out/$(line "$runs" 1 'r["diff"]')" SOLVED-MARK
bench run F-0001 with 1 >"$tmp/run.log" 2>&1
has "a recorded run is not made again" "$tmp/run.log" "already recorded"

one lazy
is "lazy: criteria and stop" "$(line "$runs" 1 'r["status"], r["score"], r["stopped"], r["rule_errors"]')" "('ok', 0.5, ['no-change', 'question'], ['no-test'])"
one broken
is "broken: zero, stopped, rules" "$(line "$runs" 1 'r["score"], r["stopped"], r["rule_errors"]')" "(0.0, ['build'], ['preflight', 'docs.lock', 'no-test'])"
one layers
is "boundaries: recorded" "$(line "$runs" 1 'r["rule_errors"]')" "['boundaries']"
BENCHMARK_TIMEOUT=20; export BENCHMARK_TIMEOUT; one slow; unset BENCHMARK_TIMEOUT
is "time limit: a result, stopped" "$(line "$runs" 1 'r["status"], r["stopped"], r["score"]')" "('ok', ['time-limit'], 1.0)"
one leak "#4242"
is "leak: the pull request" "$(line "$runs" 1 'r["status"], r["reason"]')" "('invalid', 'the transcript holds #4242')"
sha=$(python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1]))["solution"][:7])' "$tmp/tasks/F-0001/task.json")
one leak "commit $sha"
is "leak: the commit" "$(line "$runs" 1 'r["status"], r["reason"]')" "('invalid', 'the transcript holds $sha')"

# --- a failure is recorded and repeated, never a result (F-0745 crit. 7) ---
one offline
is "failure: exit 3" "$code" 3
is "failure: recorded" "$(line "$runs" 1 'r["status"], "529" in r["reason"], "score" in r')" "('failure', True, False)"
mode solve; bench run F-0001 without 1 >"$tmp/run.log" 2>&1
is "failure: repeated, both lines stay" "$(line "$runs" 2 'r["status"], r["attempt"]')" "('ok', 2)"

# --- the project's own tests in the agent's place, with no model ---
bench suite F-0001 without >"$tmp/suite.log" 2>&1; is "suite: green code exits 0" "$?" 0
grep -qE "/e2e [0-9.]+ min ok" "$tmp/suite.log" && ok "suite: minutes per package" || bad "suite: minutes per package: see $tmp/suite.log"
git clone -q "$tmp/code" "$tmp/failing"
( cd "$tmp/failing" && export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com &&
  git checkout -q -B main origin/main^1 && printf 'package e2e\n\nimport "testing"\n\nfunc TestRed(t *testing.T) { t.Fatal("x") }\n' >e2e/red_test.go &&
  git add -A && git commit -qm red && git commit -qm after --allow-empty )
cp -R "$tmp/tasks/F-0001" "$tmp/tasks/F-0010"
python3 -I -c 'import json,sys; p=sys.argv[1]; t=json.load(open(p)); t["solution"]=sys.argv[2]; json.dump(t,open(p,"w"))' "$tmp/tasks/F-0010/task.json" "$(git -C "$tmp/failing" rev-parse HEAD)"
env BENCHMARK_REPO="$tmp/failing" sh "$here/benchmark.sh" suite F-0010 without ./e2e/ >"$tmp/suite.log" 2>&1; is "suite: a red test exits 1" "$?" 1
has "suite: names the red test" "$tmp/suite.log" "RED example.com/"
has "suite: and which" "$tmp/suite.log" " TestRed"
rm -rf "$tmp/tasks/F-0010"

# --- the round: every pair, both sides at once, fixed order, resumable (F-0745 crit. 10) ---
cp -R "$tmp/tasks/F-0001" "$tmp/tasks/F-0008"
python3 -I -c 'import json,sys; p=sys.argv[1]; t=json.load(open(p)); t["pilot"]=True; json.dump(t,open(p,"w"))' "$tmp/tasks/F-0008/task.json"
fresh; mode solve 2
bench round >"$tmp/round.log" 2>&1 || { bad "round"; tail -20 "$tmp/round.log"; }
want=$(python3 -I -c 'import hashlib; print(" ".join(f"{t}/{n}" for t, n in sorted([(t, n) for t in ("F-0001",) for n in (1, 2, 3)],
  key=lambda p: hashlib.sha256(f"745:{p[0]}:{p[1]}".encode()).hexdigest())))')
first=${want%% *}
is "round: order of the pairs" "$(sed -n 's/^pair //p' "$tmp/round.log" | tr '\n' ' ')" "$want "
is "round: 6 lines, pilot left out" "$(wc -l <"$runs" | tr -d ' ')" 6
is "round: each pair ran together" "$(python3 -I - "$tmp/runs" <<'PY'
import glob, json, re, sys
pairs = {}
for path in glob.glob(f"{sys.argv[1]}/run-*/stream.jsonl"):
    meta = json.load(open(path.replace("stream.jsonl", "meta.json")))
    pairs.setdefault((meta["task"], meta["rep"]), []).append(tuple(map(float, re.search(r"span ([\d.]+) ([\d.]+)", open(path).read()).groups())))
print(len(pairs), all(max(a for a, _ in p) < min(b for _, b in p) for p in pairs.values()))
PY
)" "3 True"
env -u ANTHROPIC_API_KEY sh "$here/benchmark.sh" round >"$tmp/round.log" 2>&1; is "round: resumed with nothing left, needs no login" "$?" 0
is "round: resumed, nothing run again" "$(wc -l <"$runs" | tr -d ' ')" 6
# the graders wait for both agents: the preflight of one would slow the other down
fresh; mode uneven
bench round >"$tmp/round.log" 2>&1 || { bad "round, one side slower"; tail -20 "$tmp/round.log"; }
is "round: no grading while an agent still works" "$(python3 -I - "$tmp/round.log" <<'PY'
import re, sys
for pair in re.split(r"(?m)^pair .*\n", open(sys.argv[1]).read())[1:]:
    steps = re.findall(r"(?m): (agent ended|grading)(?: |$)", pair)
    print(",".join(steps), end=";")
PY
)" "agent ended,agent ended,grading,grading;agent ended,agent ended,grading,grading;agent ended,agent ended,grading,grading;"
# and a side that breaks does not leave the other one waiting
is "a side that raises leaves the other to finish" "$(python3 -I - "$here/benchmark.sh" "$tmp" <<'PY' 2>&1 | grep '^END'
import os, sys, threading
source = open(sys.argv[1]).read().split("<<'PY'\n", 1)[1].rsplit("\nPY", 1)[0]
os.environ.update(BENCHMARK_OUT=f"{sys.argv[2]}/stub-out", BENCHMARK_WORK=f"{sys.argv[2]}/stub-runs")
sys.argv = ["-", sys.argv[2], ""]
script = {"__name__": "stub"}
exec(compile(source.rsplit("\nmain()", 1)[0], "benchmark.sh", "exec"), script)


def run_agent(task, folder, side, *_):
    if side == "with":
        raise RuntimeError("broke")
    return 0


script.update(prepare=lambda task, side, folder: os.makedirs(folder), cerne_binary=lambda *a: "true", git=lambda *a: "abc",
              run_agent=run_agent, tokens=lambda *a: None, take_diff=lambda *a: [], seen_solution=lambda *a: None,
              grade=lambda *a: (True, {"1": True}, []))
together, ends = threading.Barrier(2), {}


def side(name):
    try:
        ends[name] = script["do_run"]({"name": "F-1", "solution": "x", "criteria": [1]}, name, 1, together)
    except Exception as e:
        ends[name] = type(e).__name__


threads = [threading.Thread(target=side, args=(n,), daemon=True) for n in ("with", "without")]
[t.start() for t in threads]
[t.join(20) for t in threads]
print("END", ends.get("with"), ends.get("without"))
PY
)" "END RuntimeError failure"

# check takes 10 minutes a grading: both at once
is "check: the two gradings run at the same time" "$(python3 -I - "$here/benchmark.sh" "$tmp" <<'PY' 2>&1 | grep '^END'
import os, sys, threading
source = open(sys.argv[1]).read().split("<<'PY'\n", 1)[1].rsplit("\nPY", 1)[0]
os.environ.update(BENCHMARK_OUT=f"{sys.argv[2]}/stub-out", BENCHMARK_WORK=f"{sys.argv[2]}/stub-runs")
sys.argv = ["-", sys.argv[2], ""]
script = {"__name__": "stub"}
exec(compile(source.rsplit("\nmain()", 1)[0], "benchmark.sh", "exec"), script)
both = threading.Barrier(2, timeout=10)
os.makedirs(os.environ["BENCHMARK_WORK"], exist_ok=True)


def grade(*_):
    both.wait()
    return True, {"1": False}, []


no_git = type("NoGit", (), {"run": staticmethod(lambda *a, **k: None)})  # no patch to cut
script.update(grade=grade, git=lambda *a: "", subprocess=no_git)
try:
    script["check"]({"name": "F-1", "solution": "x", "criteria": [1]})
except SystemExit:
    print("END together")
except threading.BrokenBarrierError:
    print("END one after the other")
PY
)" "END together"

# the pilot: the same pairs, for the pilot tasks and their first repetition only
cp -R "$tmp/tasks/F-0001" "$tmp/tasks/F-0009"
python3 -I -c 'import json,sys; p=sys.argv[1]; t=json.load(open(p)); t["pilot"]=True; json.dump(t,open(p,"w"))' "$tmp/tasks/F-0009/task.json"
fresh; mode solve
bench pilot >"$tmp/pilot.log" 2>&1 || { bad "pilot"; tail -20 "$tmp/pilot.log"; }
recorded() { python3 -I -c 'import json,sys; print(*sorted("%s/%s/%s" % (r["task"], r["side"], r["rep"]) for r in map(json.loads, open(sys.argv[1]))))' "$tmp/out/pilot.ndjson" 2>&1; }
four="F-0008/with/1 F-0008/without/1 F-0009/with/1 F-0009/without/1"
is "pilot: both sides of both pilot tasks, once" "$(recorded)" "$four"
is "pilot: nothing of the round" "$([ -e "$runs" ] && echo yes || echo no)" no
env -u ANTHROPIC_API_KEY sh "$here/benchmark.sh" pilot >"$tmp/pilot.log" 2>&1; is "pilot: resumed with nothing left, needs no login" "$?" 0
is "pilot: resumed, nothing run again" "$(recorded)" "$four"

# a login typed by hand: a wrong or missing one stops before anything is built
refused_login() { # refused_login <name> <key> <what the message holds> <verb...>
  what=$1 key=$2 says=$3; shift 3
  fresh; rm -rf "$tmp/login-runs"
  env BENCHMARK_WORK="$tmp/login-runs" ANTHROPIC_API_KEY="$key" sh "$here/benchmark.sh" "$@" >"$tmp/login.log" 2>&1; is "$what: $1 stops" "$?" 1
  has "$what: $1 says why" "$tmp/login.log" "$says"
  hasnt "$what: $1 prints no part of it" "$tmp/login.log" "key-999"
  is "$what: $1 builds nothing" "$(find "$tmp/login-runs" -name box -o -name pristine.git -o -name gocache 2>/dev/null | wc -l | tr -d ' ')" 0
  is "$what: $1 records nothing" "$(cat "$tmp/out/"*.ndjson 2>/dev/null | wc -l | tr -d ' ')" 0
}
for verb in pilot round "run F-0001 with 1"; do
  refused_login "wrong login" "wrong-""key-999" "HTTP 401" $verb
  refused_login "no login" "" "set CLAUDE_CODE_OAUTH_TOKEN" $verb
done
mv "$tmp/tasks/F-0009" "$tmp/pilot-task"

# invalid twice: the task leaves, and no more of it is run
fresh; mode leak "#4242"
bench round >"$tmp/round.log" 2>&1
is "round: invalid repeated once, then the task is left" "$(python3 -I -c 'import json,sys; r=[json.loads(l) for l in open(sys.argv[1])]; print(len(r), sorted({(x["rep"], x["status"]) for x in r}))' "$runs")" "4 [(${first##*/}, 'invalid')]"
exit $fail
