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
  TestMCP_ToolMatchesJSONCommand; do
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

# F-0782 crit. 8: a flag kept with 'go env -w' (an -overlay, a -skip) would turn
# a check off with no trace in the diff, so no go command of the preflight reads
# that file. The fake go says what it was given.
fakego=$(mktemp -d)
printf '#!/bin/sh\necho "GOENV=$GOENV"\n' > "$fakego/go"
chmod +x "$fakego/go"
seen=$(PATH="$fakego:$PATH" sh "$root/scripts/preflight.sh" | grep '^GOENV=' | sort -u)
rm -r "$fakego"
[ "$seen" = "GOENV=off" ] && ok "the preflight ignores the go env file" || bad "the preflight reads the go env file: $seen"

[ $fail = 0 ]
