#!/bin/sh
# Tests for scripts/preflight.sh (B-0096).
#   sh scripts/preflight_test.sh
# Every guard test of internal/cli and internal/app that has failed a PR's CI
# must be one the preflight runs; a rename that drops one out fails here.
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
fail=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fail=1; }

guards=$(sed -n "s/^GUARDS='\(.*\)'\$/\1/p" "$here/preflight.sh" 2>/dev/null)
[ -n "$guards" ] && ok "GUARDS is set" || bad "GUARDS is not set in scripts/preflight.sh"

for name in \
  TestLifecycleMarksMatchDomainActions \
  TestEveryPromptBuilderHasAGuardCase \
  TestProtocolGuidance_Portuguese \
  TestHookSessionOtherSourcesGolden \
  TestRefusalQuotedCommandsRun \
  TestNewCardNextStep_HarnessIndependent \
  TestRuntimeOutputIsEnglish; do
  grep -q "^func $name(" "$root"/internal/cli/*_test.go "$root"/internal/app/*_test.go \
    || { bad "$name: no such test in internal/cli or internal/app"; continue; }
  [ -n "$guards" ] && echo "$name" | grep -qE -- "$guards" && ok "$name" || bad "$name: GUARDS does not run it"
done

[ $fail = 0 ]
