#!/bin/sh
# Rebuild ui/dist on top of the current tip of main and push it (F-0652).
#
# Unlike the docs.lock pin (pin-push.sh), the dist is a function of main's TREE
# (ui/src), so a retry after a rejected push cannot just re-run the command: it
# resets to the new origin/main and rebuilds before committing again.
#
# The commit carries no skip-ci marker: the CI must run on the commit a tag may land
# on (N-0290). It does not retrigger ui-dist-build.yml, whose paths exclude
# ui/dist/**.
set -eu

UI_DIST_CMD="${UI_DIST_CMD:-cd ui && npm ci && npm run build}"
UI_DIST_ATTEMPTS="${UI_DIST_ATTEMPTS:-3}"
UI_DIST_PAUSE="${UI_DIST_PAUSE:-5}"

git config user.name "cerne-ci"
git config user.email "cerne-ci@users.noreply.github.com"

attempt=1
while [ "$attempt" -le "$UI_DIST_ATTEMPTS" ]; do
  sh -c "$UI_DIST_CMD"
  git add -A ui/dist
  other="$(git status --porcelain | grep -v ' ui/dist/' || true)"
  if [ -n "$other" ]; then
    echo "refusing to commit: unexpected changed paths:"
    echo "$other"
    exit 1
  fi
  if git diff --cached --quiet -- ui/dist; then
    echo "ui/dist already matches a fresh build of ui/src"
    exit 0
  fi
  git commit -m "chore(ui): rebuild ui/dist for $(git rev-parse --short HEAD)"
  log="$(mktemp)"
  if git push origin HEAD:main 2>"$log"; then
    cat "$log"
    exit 0
  fi
  cat "$log"
  # Only a rejection because main moved is retried; anything else (ruleset,
  # pre-receive, auth, a leftover ref lock) will not heal by retrying. The last
  # two texts are main moving during the push (B-0209): git up to 2.50 and
  # GitHub, then git 2.51 on.
  if ! grep -Eq 'fetch first|non-fast-forward|cannot lock ref .*: is at [0-9a-f]+ but expected|incorrect old value provided' "$log"; then
    echo "push was refused (not because main advanced); see git's error above"
    exit 1
  fi
  if [ "$attempt" -lt "$UI_DIST_ATTEMPTS" ]; then
    echo "push rejected (attempt $attempt of $UI_DIST_ATTEMPTS): main advanced; fetching and rebuilding on the new tip"
    sleep "$UI_DIST_PAUSE"
    git fetch origin main
    git reset --hard origin/main
    git clean -fdq ui/dist
  fi
  attempt=$((attempt + 1))
done
echo "giving up: main kept advancing after $UI_DIST_ATTEMPTS attempts; ui/dist was not pushed"
exit 1
