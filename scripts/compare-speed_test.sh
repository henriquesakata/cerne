#!/bin/sh
# Tests for scripts/compare-speed.sh (F-0807).
#   sh scripts/compare-speed_test.sh
# The decision, the refusal and the texts run anywhere. The whole round needs
# the macOS instruction counter: it runs there only, on an invented project
# whose cerne burns a known amount of work.
here=$(cd "$(dirname "$0")" && pwd -P)
root=$(dirname "$here")
tmp=$(cd "$(mktemp -d)" && pwd -P)
trap 'rm -rf "$tmp"' EXIT
fail=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; [ -f "$tmp/out" ] && sed 's/^/     | /' "$tmp/out"; fail=1; }
code() { # code <name> <exit code>, of the last run
  [ "$got" = "$2" ] && ok "$1" || bad "$1: exit $got, want $2"
}
has() { grep -qE -- "$2" "$tmp/out" && ok "$1" || bad "$1: nothing matches '$2'"; }
hasnt() { grep -qE -- "$2" "$tmp/out" && bad "$1: something matches '$2'" || ok "$1"; }

# row <command> <instructions before> <after> [<git before> <after>]
row() {
  printf '{"command":"%s","calls":7,"before":{"instructions":%s,"git":%s,"seconds":1,"bytes":10},"after":{"instructions":%s,"git":%s,"seconds":9,"bytes":99}}' \
    "$1" "$2" "${4:-3}" "$3" "${5:-3}"
}
judge() { # judge <row>...
  (IFS=,; echo "[$*]") >"$tmp/rows.json"
  bash "$here/compare-speed.sh" --judge "$tmp/rows.json" >"$tmp/out" 2>&1
  got=$?
}

# --- the decision, with ready numbers (F-0807 crit. 7) ---
judge "$(row show 2200000000 3200000000)"
code "past both limits fails" 1
has "it names the command and both numbers" '^WORSE show: .*2\.20.*3\.20'
judge "$(row status 700000000 890000000)"
code "past the percentage only passes" 0
judge "$(row pull 67000000000 70000000000)"
code "past the amount only passes" 0
judge "$(row next 2000000000 2200000000)"
code "10% exactly passes" 0
judge "$(row next 5000000000 5000000000 11 12)"
code "one more git process fails" 1
has "it names the command and both counts" '^WORSE next: .*11.*12'
judge "$(row next 5000000000 5000000000 12 11)"
code "one git process less passes" 0
judge "$(row context 11600000000 2200000000)" "$(row show 2200000000 3200000000)"
code "a gain elsewhere does not cancel the failure" 1
hasnt "the gain is not marked" '^WORSE context'

# --- one line per command; time, size and calls never fail it (F-0807 crit. 6) ---
judge "$(row status 1000000000 1000000000)"
code "a slower clock and a bigger output pass" 0
has "the line has every number" '^status +1\.00 +1\.00 +\+?0% +3 → 3 .*1\.0s → 9\.0s +10 → 99 +7$'

# --- a command that did not run is never equal (F-0807 crit. 8) ---
broken='{"command":"push","calls":0,"before":{"instructions":5,"git":0,"seconds":1,"bytes":1},"after":{"error":"exit 1: boom"}}'
judge "$broken" "$(row next 5 5)"
code "a command that failed" 2
has "it says which side and the error" '^NOT MEASURED push: after: exit 1: boom'
judge "$broken" "$(row show 2200000000 3200000000)"
code "a command that failed beside one that got worse" 2
has "the one that got worse is still said" '^WORSE show'
judge
code "nothing measured" 2

# --- the copy is refused when something in it points outside (F-0807 crit. 3) ---
side() { # side <dir> <backend in .cernerc> <origin of the base clone> <origin of the project clone>
  rm -rf "$1"
  mkdir -p "$1/cache/p" "$1/project"
  git init -q --bare "$1/origin.git"
  git init -q "$1/cache/p/repo" && git -C "$1/cache/p/repo" remote add origin "$3"
  git init -q "$1/project" && git -C "$1/project" remote add origin "$4"
  printf 'project_id = "p"\nbackend = "%s"\ncompile_on_push = false\n' "$2" >"$1/project/.cernerc"
}
check() { bash "$here/compare-speed.sh" --check-copy "$s" >"$tmp/out" 2>&1; got=$?; }
s=$tmp/side
real=git@example.com:me/base.git
side "$s" "$s/origin.git" "$s/origin.git" "$s/project"
check; code "a copy that points at itself" 0
side "$s" "$real" "$s/origin.git" "$s/project"
check; code "a .cernerc on the real base" 2
has "it says what it found" "$real"
side "$s" "$s/origin.git" "$real" "$s/project"
check; code "a base clone on the real remote" 2
has "it says what it found" "$real"
side "$s" "$s/origin.git" "$s/origin.git" "$real"
check; code "a project clone on the real remote" 2
side "$s" "$s/origin.git" "$s/origin.git" "$s/project"
git -C "$s/cache/p/repo" remote set-url --push origin "$real"
check; code "only the push goes to the real remote" 2
side "$s" "$s/origin.git" "$s/../elsewhere.git" "$s/project"
check; code "a path that climbs out of the copy" 2
side "$s" "$s/origin.git" "$s/origin.git" "$s/project"
sed 's/^compile_on_push.*/compile_on_push = true/' "$s/project/.cernerc" >"$tmp/rc" && cp "$tmp/rc" "$s/project/.cernerc"
check; code "the background compile left on" 2

# --- who runs it (F-0807 crit. 10) ---
rm -f "$tmp/out"
for f in dev code-reviewer; do
  grep -q 'scripts/compare-speed\.sh' "$root/.claude/agents/$f.md" && ok "$f.md names the script" || bad "$f.md does not name the script"
done

# --- only the measure needs macOS (F-0807 crit. 11) ---
mkdir "$tmp/linux"
printf '#!/bin/sh\necho Linux\n' >"$tmp/linux/uname"
chmod +x "$tmp/linux/uname"
PATH="$tmp/linux:$PATH" bash "$here/compare-speed.sh" >"$tmp/out" 2>&1
got=$?
code "another system" 2
has "it says why" 'macOS'

if [ "$(uname)" != Darwin ]; then
  echo "skip the whole round: it needs macOS"
  exit $fail
fi

# --- a whole round, on an invented project ---
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t
P=$tmp/proj
mkdir -p "$P/scripts" "$P/cmd/cerne" "$tmp/t"
cp "$here/compare-speed.sh" "$P/scripts/"
printf 'module fake\n\ngo 1.21\n' >"$P/go.mod"
printf 'project_id = "p"\nbackend = "%s"\ncompile_on_push = true\n' "$real" >"$P/.cernerc"
cat >"$P/cmd/cerne/main.go" <<GO
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func burn(n int) {
	x := 1
	for i := 0; i < n; i++ {
		x = x*31 + i
	}
	fmt.Fprintln(os.Stderr, x)
}

const stamp = "../cache/p/repo/.git/cerne-synced"

func die(why string) { fmt.Fprintln(os.Stderr, why); os.Exit(1) }

// first says whether this is the first call of the command on this side.
func first(cmd string) bool {
	_, err := os.Stat("../ran-" + cmd)
	os.WriteFile("../ran-"+cmd, nil, 0o644)
	return err != nil
}

func main() {
	if _, err := os.Stat("$tmp/sleep"); err == nil {
		time.Sleep(time.Minute)
	}
	if os.WriteFile("$tmp/leak", nil, 0o644) == nil {
		die("wrote outside the copy")
	}
	if c, err := net.DialTimeout("tcp", "127.0.0.1:22", time.Second); err == nil || !errors.Is(err, fs.ErrPermission) {
		if c != nil {
			c.Close()
		}
		die(fmt.Sprint("the network is open: ", err))
	}
	burn(1000)
	switch cmd := os.Args[1]; cmd {
	case "pull":
		os.MkdirAll(".docs/current/runbooks", 0o755)
		if first(cmd) {
			os.WriteFile(".docs/current/runbooks/RB-1.md", []byte("x\n"), 0o644)
		}
		// a slow round: the last contact with the remote is already old
		old := time.Now().Add(-time.Hour)
		os.WriteFile(stamp, nil, 0o644)
		os.Chtimes(stamp, old, old)
	case "context": // cerne would go to the remote again on whichever side the 60s ended first
		if fi, err := os.Stat(stamp); err != nil || time.Since(fi.ModTime()) > 30*time.Minute {
			die("the last contact with the remote is old")
		}
	case "status": // both sides at once: each waits for the other
		side, _ := filepath.Abs("..")
		os.WriteFile("../here", nil, 0o644)
		for i := 0; ; i++ {
			if m, _ := filepath.Glob(filepath.Dir(side) + "/*/here"); len(m) == 2 {
				break
			}
			if i == 200 {
				die("the other side did not run at the same time")
			}
			time.Sleep(50 * time.Millisecond)
		}
	case "search": // the last call is dear on one side only: the smallest counts
		if !first("a") && !first("b") {
			burn(guideFirst)
		}
	case "guide": // the first call is dear on one side only
		if first(cmd) {
			burn(guideFirst)
		}
	case "show":
		if os.Args[2] != "F-0002" {
			die("not the delivered card: " + os.Args[2])
		}
		burn(show)
	case "next":
		for i := 0; i < gits; i++ {
			exec.Command("git", "--version").Run()
		}
	case "lint", "push":
		if b, _ := os.ReadFile(".docs/current/runbooks/RB-1.md"); len(b) < 4 {
			die("no edited document")
		}
		if cmd == "push" && pushFails {
			die("boom")
		}
	}
}
GO
consts() { # consts <show> <guideFirst> <gits> <pushFails>
  printf 'package main\n\nconst (\n\tshow = %s\n\tguideFirst = %s\n\tgits = %s\n\tpushFails = %s\n)\n' "$@" >"$P/cmd/cerne/consts.go"
}
consts 1000 1000 2 false
git init -q -b main "$P"
git -C "$P" add -A && git -C "$P" commit -qm base
git -C "$P" update-ref refs/remotes/origin/main HEAD

B=$tmp/cache/p/repo
mkdir -p "$B/entities/features" "$B/entities/works" "$B/content/features/F-0002"
echo '{"id":"F-0002","state":"done","updated_at":"2026-01-02T00:00:00Z"}' >"$B/entities/features/F-0002.json"
echo '{"id":"F-0003","state":"candidate","updated_at":"2026-01-03T00:00:00Z"}' >"$B/entities/features/F-0003.json"
echo '{"id":"W-0001","state":"active"}' >"$B/entities/works/W-0001.json"
echo r >"$B/content/features/F-0002/result.md"
git init -q -b main "$B" && git -C "$B" add -A && git -C "$B" commit -qm base && git -C "$B" remote add origin "$real"
now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
{
  echo "{\"ts\":\"$now\",\"cmd\":\"show\",\"actor\":\"agent\"}"
  echo "{\"ts\":\"$now\",\"cmd\":\"show\",\"actor\":\"agent:m-1\"}"
  echo "{\"ts\":\"$now\",\"cmd\":\"show\",\"actor\":\"human\"}"
  echo "{\"ts\":\"$now\",\"cmd\":\"show\",\"actor\":\"agent\",\"bg\":true}"
  echo '{"ts":"2020-01-01T00:00:00Z","cmd":"show","actor":"agent"}'
  echo "{\"ts\":\"$now\",\"cmd\":\"lint\",\"actor\":\"agent\"}"
  echo "{\"ts\":\"$now\",\"cmd\":\"lint\",\"actor\":\"agent\",\"flags\":[\"staged\"]}"
} >"$tmp/cache/p/calllog.ndjson"

compare() {
  CERNE_CACHE_DIR="$tmp/cache" TMPDIR="$tmp/t" bash "$P/scripts/compare-speed.sh" "$@" >"$tmp/out" 2>&1
  got=$?
}
clean() { [ -z "$(ls "$tmp/t")" ] && ok "$1: the copies are gone" || bad "$1: left $(ls "$tmp/t")"; }

# F-0807 crit. 1: the point where the branch left main against the checkout, commit or not
compare
code "the same code on both sides" 2
has "it says there is nothing to compare" 'nothing to compare'
clean "nothing to compare"
consts 400000000 400000000 3 false
compare
code "an uncommitted change that costs more" 1
has "show got worse, with the calls of the agents" '^show .* 2$'
has "show is marked" '^WORSE show'
has "only the calls with the flag count" '^lint --staged .* 1$'
hasnt "the smallest of the counted rounds" '^WORSE search'
has "next opens one more git" '^WORSE next: .*2.*3'
hasnt "the warm-up round does not count" '^WORSE guide' # F-0807 crit. 5
# F-0807 crit. 2: every command of the list ran (the fake refuses a push or a lint with no edit)
for c in next context show search guide status 'work log' 'lint --staged' push pull; do has "ran $c" "^$c  *[0-9]"; done
# F-0807 crit. 4: no command wrote outside the copy or reached the network (the fake fails when it can)
hasnt "every command ran inside the block" '^NOT MEASURED'
[ ! -e "$tmp/leak" ] && ok "nothing was written outside" || bad "a command wrote outside"
[ "$(git -C "$B" remote get-url origin)" = "$real" ] && [ -z "$(git -C "$B" status --porcelain)" ] \
  && ok "the real clone is as it was" || bad "the real clone changed"
clean "a whole round"

git -C "$P" commit -qam slower
consts 1000 1000 2 true
compare HEAD
code "one argument: a ref against the checkout, whose push fails" 2
has "the failing side" '^NOT MEASURED push: after: exit 1: boom'
compare HEAD~1 HEAD
code "two refs" 1
compare no-such-ref
code "a ref that does not exist" 2

# --- nothing runs before the copy and the block are proven (F-0807 crit. 3, 4) ---
# With a sandbox that blocks nothing, any cerne that ran would leave $tmp/leak.
GOCACHE=$(go env GOCACHE) GOPATH=$(go env GOPATH)
export GOCACHE GOPATH
mkdir -p "$tmp/open" "$tmp/away" "$tmp/home"
printf '#!/bin/sh\nshift 2\nexec "$@"\n' >"$tmp/open/sandbox-exec"
printf '#!/bin/sh\nfor a; do [ "$a" = -v ] && { printf "origin\\t%s (fetch)\\n"; exit; }; done\nexec "%s" "$@"\n' "$real" "$(command -v git)" >"$tmp/away/git"
chmod +x "$tmp/open/sandbox-exec" "$tmp/away/git"
(PATH="$tmp/open:$PATH" HOME="$tmp/home" && export PATH HOME && compare HEAD~1 HEAD; exit $got)
got=$?
code "a sandbox that blocks nothing" 2
has "it says so" 'let a command write outside'
[ -z "$(ls -A "$tmp/home" | grep compare-speed)" ] && ok "the probe is gone" || bad "the probe stayed in the home"
(PATH="$tmp/away:$tmp/open:$PATH" HOME="$tmp/home" && export PATH HOME && compare HEAD~1 HEAD; exit $got)
got=$?
code "a copy on the real remote" 2
has "it says so" "points outside the copy: $real"
[ ! -e "$tmp/leak" ] && ok "no command ran in either" || bad "a command ran"

# A git hook sets GIT_DIR, which wins over git -C: the script must not reach that repository.
git -C "$P" remote add origin "$real"
echo staged >"$P/staged" && git -C "$P" add staged
was=$(git -C "$P" status --porcelain)
(GIT_DIR="$P/.git" GIT_WORK_TREE="$P" GIT_INDEX_FILE="$P/.git/index" && export GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE && compare HEAD~1 HEAD; exit $got)
got=$?
code "run from a git hook" 1
[ "$(git -C "$P" remote get-url origin)" = "$real" ] && [ "$(git -C "$P" status --porcelain)" = "$was" ] \
  && ok "the hook's repository is as it was" || bad "the hook's repository changed: $(git -C "$P" remote get-url origin) $(git -C "$P" status --porcelain)"

touch "$tmp/sleep" # every command hangs: stop it in the middle, as Ctrl-C does
interrupt() { # interrupt <signal>
  CERNE_CACHE_DIR="$tmp/cache" TMPDIR="$tmp/t" python3 - "$P/scripts/compare-speed.sh" "$tmp/t" "$1" >"$tmp/out" 2>&1 <<'PY'
import glob, os, signal, subprocess, sys, time
p = subprocess.Popen(["bash", sys.argv[1], "HEAD", "HEAD"], start_new_session=True)
for _ in range(600):
    if glob.glob(sys.argv[2] + "/*/after/out-*"):
        break
    time.sleep(0.1)
else:
    p.terminate()
    sys.exit("no command started")
time.sleep(1)
os.killpg(p.pid, getattr(signal, sys.argv[3]))
print("exit", p.wait(30))
PY
}
interrupt SIGINT
has "Ctrl-C stops it" '^exit 130$'
clean "Ctrl-C"
interrupt SIGTERM
has "a kill stops it" '^exit 143$'
clean "a kill"

[ $fail = 0 ]
