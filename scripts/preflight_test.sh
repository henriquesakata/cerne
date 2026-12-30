#!/bin/sh
# Tests for scripts/preflight.sh (B-0096).
#   sh scripts/preflight_test.sh
# Every guard test of internal/cli and internal/app that has failed a PR's CI
# must be one the preflight runs; a rename that drops one out fails here.
# B-0137: the two f0630 goldens pin the hash of every installed skill file,
# so a PR that edits skills/ without -update-regression fails them.
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
fail=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fail=1; }

# F-0729 crit. 3: the preflight runs the Copilot and MCP guards by name.
guards=$(sed -n "s/^GUARDS='\(.*\)'\$/\1/p" "$here/preflight.sh" 2>/dev/null)
[ -n "$guards" ] && ok "GUARDS is set" || bad "GUARDS is not set in scripts/preflight.sh"

for name in \
  TestLifecycleMarksMatchDomainActions \
  TestEveryPromptBuilderHasAGuardCase \
  TestProtocolGuidance_Portuguese \
  TestHookSessionOtherSourcesGolden \
  TestRefusalQuotedCommandsRun \
  TestNewCardNextStep_HarnessIndependent \
  TestRuntimeOutputIsEnglish \
  TestSkillInstallKeepsTodaysDelivery \
  TestInitEmptyDirKeepsTodaysOutput \
  TestDecodeHookInput_CopilotCamelCase \
  TestMCP_ToolMatchesJSONCommand \
  TestOnlyUpdateChecksForVersions; do
  grep -q "^func $name(" "$root"/internal/cli/*_test.go "$root"/internal/app/*_test.go \
    || { bad "$name: no such test in internal/cli or internal/app"; continue; }
  [ -n "$guards" ] && echo "$name" | grep -qE -- "$guards" && ok "$name" || bad "$name: GUARDS does not run it"
done

# F-0782 crit. 6: the function size check (internal/funclen) is in what both
# the preflight and the PR's CI run.
for file in scripts/preflight.sh .github/workflows/ci.yml; do
  list=$(sed -nE 's/^( *- run: |nice )go test \$\((go list [^)]*)\).*/\2/p' "$root/$file")
  [ -n "$list" ] && (cd "$root" && eval "$list") | grep -q '/internal/funclen$' \
    && ok "$file runs internal/funclen" || bad "$file does not run internal/funclen"
done

# F-0782 crit. 8: what only one machine has must not turn the function size
# check off with no trace in the diff: a go or git setting in the environment or kept with
# 'go env -w' (an -overlay, a -skip), or a file git ignores. The fake go says
# where the check ran and with which settings.
fakego=$(mktemp -d)
sed "s|@root@|$root|" > "$fakego/go" <<'EOF'
#!/bin/sh
[ "$*" = "test ./internal/funclen -count=1" ] || exit 0
[ "$PWD" != "@root@" ] && [ -f internal/funclen/allowed.txt ] && echo "funclen on the commit, GOENV=$GOENV GOFLAGS=$GOFLAGS"
EOF
chmod +x "$fakego/go"
seen=$(PATH="$fakego:$PATH" PREFLIGHT_CLEAN=1 GOFLAGS=-skip=. GOENV=/x GIT_DIR=/x sh "$root/scripts/preflight.sh" 2>&1 | grep '^funclen')
rm -r "$fakego"
[ "$seen" = "funclen on the commit, GOENV=off GOFLAGS=" ] \
  && ok "the machine's settings and ignored files do not reach the size check" || bad "the size check depends on the machine: $seen"

[ $fail = 0 ]
