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
# F-0818 crit. 5, 6: and the checks of the agent list and of quoted commands.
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
  TestOnlyUpdateChecksForVersions \
  TestEveryAgentIsInTheFirstWeekInitSample \
  TestEveryAgentHasItsSkillInstallLine \
  TestEveryQuotedCommandExists; do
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

# F-0818 crit. 1, 2, 4: the preflight runs both scripts after the size check
# and before go vet, and internal/mcp whole. It runs on a clone with its own
# origin/main (the CI checkout has none), with a fake go and a fake gitleaks.
tmp=$(mktemp -d)
log=$tmp/log
git clone -q --shared "$root" "$tmp/repo"
git -C "$tmp/repo" update-ref refs/remotes/origin/main HEAD
cp "$here"/*.sh "$tmp/repo/scripts/"
mkdir "$tmp/bin"
cat > "$tmp/bin/go" <<EOF
#!/bin/sh
[ "\$1" = list ] && exec "$(command -v go)" "\$@"
echo "go \$*" >> "$log"
EOF
cat > "$tmp/bin/gitleaks" <<EOF
#!/bin/sh
echo "gitleaks \$*" >> "$log"
EOF
chmod +x "$tmp/bin/go" "$tmp/bin/gitleaks"
out=$(PATH="$tmp/bin:$PATH" sh "$tmp/repo/scripts/preflight.sh" 2>&1) \
  && ok "the preflight passes on a clean branch" || bad "the preflight fails on a clean branch: $out"
order=$(sed -nE 's/^go test \.\/internal\/funclen.*/funclen/p; s/^gitleaks git .*/secrets/p; s/^go vet .*/vet/p' "$log" | tr '\n' ' ')
[ "$order" = "funclen secrets vet " ] && ok "the secrets scan runs after the size check, before go vet" || bad "order: $order"
grep -qE '^go test .*/internal/mcp( |$)' "$log" && ok "internal/mcp runs whole" || bad "internal/mcp does not run"
echo built > "$tmp/repo/ui/dist/preflight-test.js"
git -C "$tmp/repo" add -f ui/dist/preflight-test.js
git -C "$tmp/repo" -c user.name=t -c user.email=t@t commit -qm dist
: > "$log"
out=$(PATH="$tmp/bin:$PATH" sh "$tmp/repo/scripts/preflight.sh" 2>&1)
[ $? != 0 ] && printf '%s' "$out" | grep -q '^check-ui-dist: ' && ! grep -q '^go vet' "$log" \
  && ok "the preflight stops on a changed ui/dist" || bad "the preflight lets ui/dist through: $out"
rm -rf "$tmp"

[ $fail = 0 ]
