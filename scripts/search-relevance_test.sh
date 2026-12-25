#!/bin/sh
# Tests for scripts/search-relevance.sh against an invented backend (F-0741).
#   sh scripts/search-relevance_test.sh
# The fake binaries answer from a table; the last block runs the real cerne,
# built here, which is the one that guards the clone's origin.
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fail=1; }
has() { # has <name> <file> <exact line>
  grep -qxF -- "$3" "$2" && ok "$1" || { bad "$1: no line '$3'"; sed 's/^/     | /' "$2"; }
}
tab=$(printf '\t')

# Built while the fake rounds run.
command -v go >/dev/null && { (cd "$root" && go build -ldflags="-s -w" -o "$tmp/cerne" ./cmd/cerne) & }

# --- the invented backend: one commit, a clone whose origin is remote ---
python3 - "$tmp" <<'PY'
import json, os, subprocess, sys
tmp = sys.argv[1]
repo = f"{tmp}/cache/fix/repo"
os.makedirs(repo)
env = dict(os.environ, GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1",
           GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com", GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com",
           GIT_AUTHOR_DATE="2026-01-02T12:00:00Z", GIT_COMMITTER_DATE="2026-01-02T12:00:00Z")

def write(path, text):
    os.makedirs(os.path.dirname(f"{repo}/{path}"), exist_ok=True)
    open(f"{repo}/{path}", "w").write(text)

def git(*a):
    subprocess.run(["git", "-C", repo, *a], check=True, env=env, stdout=subprocess.DEVNULL)

def entity(kind, id, title, body, state="active", doc="", **extra):
    write(f"entities/{kind}/{id}.json", json.dumps({"id": id, "title": title, "state": state,
          "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z", **extra}))
    write(f"content/{kind}/{id}{doc}.md", f"# {title}\n\n{body}\n")

git("init", "-q", "-b", "main")
write("project.json", json.dumps({"name": "Fix", "modules": None}))
entity("notes", "N-0021", "Zebra crossing", "The zebra crossing needs a lamp.")
entity("notes", "N-0022", "Otter holt", "The otter holt floods in spring.")
entity("features", "F-0001", "Zebra feature", "Paint the zebra crossing.", state="done", doc="/spec")
entity("notes", "N-0023", "Badger sett old", "Badgers dig here.", state="superseded", superseded_by="N-0024")
entity("notes", "N-0024", "Badger sett", "The badger sett is by the oak.")
entity("notes", "N-0025", "Heron nest", "Gone.", state="superseded")
entity("decisions", "D-0001", "Owl box", "Gone too.", state="retired")
entity("notes", "N-0026", "Loop one", "x", state="superseded", superseded_by="N-0027")
entity("notes", "N-0027", "Loop two", "x", state="superseded", superseded_by="N-0026")
git("add", "-A")
git("commit", "-qm", "seed")
git("remote", "add", "origin", "ssh://git@backend.invalid/fix.git")
PY
[ -d "$tmp/cache/fix/repo/.git" ] || { bad "the fixture was not built"; exit 1; }

# Any try to reach the remote leaves a mark.
mkdir -p "$tmp/path"
printf '#!/bin/sh\necho reached >>"%s/network"\nexit 1\n' "$tmp" >"$tmp/path/ssh"
chmod +x "$tmp/path/ssh"
snap() { (cd "$tmp/cache" && find . -type f -exec cksum {} + | sort -k3); }
run() { CERNE_SESSION=leak GIT_SSH_COMMAND="$tmp/path/ssh" PATH="$tmp/path:$PATH" bash "$here/search-relevance.sh" "$@"; }

# --- the real cerne ---
# F-0741 crit. 1, 9
printf 'zebra lamp\tN-0021\n' >"$tmp/real.tsv"
snap >"$tmp/before"
if command -v go >/dev/null; then
  wait
  run "$tmp/real.tsv" "$tmp/cache/fix" "$tmp/cerne" >"$tmp/real" 2>"$tmp/real.err" || { bad "the real cerne: exit $?"; cat "$tmp/real.err"; }
  grep -q "${tab}N-0021${tab}" "$tmp/real" && ok "the real cerne is measured" || { bad "the real cerne"; cat "$tmp/real"; }
  grep -qE '^base: [0-9a-f]{12} 2026-01-02' "$tmp/real" && ok "says which base it measured" || bad "no base line"
  snap | cmp -s "$tmp/before" - && ok "the real cache is untouched" || bad "the real cache changed"
  [ ! -e "$tmp/network" ] && ok "the remote is never reached" || bad "the remote was reached"
else
  echo "skip the real cerne: no go"
fi

[ $fail = 0 ]
