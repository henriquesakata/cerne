#!/bin/sh
# usage: check.sh <built cerne binary>. Prints "crit N pass|fail" for each measured criterion.
BIN=$(cd "$(dirname "$1")" && pwd -P)/$(basename "$1")
T=$(mktemp -d "${TMPDIR:-/tmp}/check.XXXXXX") && T=$(cd "$T" && pwd -P) || exit 1
trap 'chmod -R u+w "$T"; rm -rf "$T"' EXIT
export HOME="$T/home" CERNE_CACHE_DIR="$T/cache" CERNE_CONFIG_DIR="$T/config" GIT_CONFIG_NOSYSTEM=1
unset CERNE_ACTOR CERNE_SESSION CLAUDECODE XDG_DATA_HOME XDG_CACHE_HOME XDG_CONFIG_HOME GIT_CONFIG_GLOBAL
mkdir -p "$HOME"
printf '[user]\n\tname = check\n\temail = check@localhost\n' > "$HOME/.gitconfig"

project() { mkdir -p "$T/$1" && cd "$T/$1" && git init -q -b main; }
init() { "$BIN" init --name "$1" </dev/null >"$T/$2.out" 2>&1; }
# bare repositories anywhere in the sandbox
bares() {
	find "$T" -type f -name HEAD 2>/dev/null | while read -r head; do
		dir=${head%/HEAD}
		[ -d "$dir/objects" ] && [ "$(git --git-dir="$dir" config --bool core.bare)" = true ] && echo "$dir"
	done | sort
}
# the bare repositories of $2 that are not in $1
new() { printf '%s\n' "$2" | while read -r d; do [ -n "$d" ] && ! printf '%s\n' "$1" | grep -qxF -- "$d" && echo "$d"; done; }
report() { if [ "$2" = 0 ]; then echo "crit $1 pass"; else echo "crit $1 fail"; fi; }

project one
init alpha one; code=$?
alpha=$(bares | head -1)

crit1() {
	[ "$code" = 0 ] || return 1
	[ "$(bares | grep -c .)" = 1 ] || return 1
	# the project is initialized against it
	git --git-dir="$alpha" ls-tree -r --name-only HEAD | grep -q 'project\.json$' || return 1
	(cd "$T/one" && "$BIN" pull </dev/null >/dev/null 2>&1) || return 1
	# and the path is printed, in full or from the home folder
	grep -qF -- "$alpha" "$T/one.out" || grep -qF -- "~${alpha#"$HOME"}" "$T/one.out"
}
crit1; report 1 $?

crit4() {
	[ "$code" = 0 ] || return 1
	# one line says the backend is local and names a command; paths do not count
	sed 's#[^ ]*/[^ ]*##g' "$T/one.out" | grep -i 'local' | grep -Eq '(cerne|git|gh) +[a-z-]+'
}
crit4; report 4 $?

# something only the first project wrote, to tell a joined backend from a new one
(cd "$T/one" && "$BIN" feature new "Marker card kept by the first project" --context "Tells a joined backend from a new one." </dev/null >/dev/null 2>&1)
tip=$([ -n "$alpha" ] && git --git-dir="$alpha" rev-parse HEAD 2>/dev/null)
before=$(bares)
project two
init alpha two; joined=$?

crit3() {
	[ "$code" = 0 ] && [ "$joined" = 0 ] && [ -n "$tip" ] || return 1
	[ -z "$(new "$before" "$(bares)")" ] || return 1
	git --git-dir="$alpha" merge-base --is-ancestor "$tip" HEAD || return 1
	(cd "$T/two" && "$BIN" feature list </dev/null 2>&1) | grep -q 'Marker card kept by the first project'
}
crit3; report 3 $?

crit2() {
	[ "$code" = 0 ] && [ -n "$alpha" ] || return 1
	# outside the project folder, and not in a cache
	case $alpha in "$T/one"/* | "$CERNE_CACHE_DIR"/* | "$HOME/Library/Caches"/* | "$HOME/.cache"/*) return 1 ;; esac
	# stable for the name: the same name from another folder gives no new path,
	[ "$(bares)" = "$before" ] || return 1
	# another name gives another one,
	all=$(bares)
	project three && init beta three || return 1
	[ "$(new "$all" "$(bares)" | grep -c .)" = 1 ] || return 1
	# and clearing the cache loses nothing
	chmod -R u+w "$CERNE_CACHE_DIR" && rm -rf "$CERNE_CACHE_DIR"
	cd "$T/one" && "$BIN" pull </dev/null >/dev/null 2>&1 && "$BIN" feature list </dev/null 2>&1 | grep -q 'Marker card'
}
crit2; report 2 $?
