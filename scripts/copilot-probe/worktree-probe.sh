#!/bin/sh
# Run by the agent through its shell tool (F-0631 criterion 1e): what the
# session's working tree has and lacks, as one line per fact.
#
#   sh worktree-probe.sh <fixture>
dir=${1:?usage: worktree-probe.sh <fixture>}
mkdir -p "$dir/captures"
{
  echo "pwd $(pwd -P)"
  echo "toplevel $(git rev-parse --show-toplevel 2>/dev/null)"
  git worktree list --porcelain 2>/dev/null | sed -n 's/^worktree /worktree /p'
  for f in .cernerc .docs .claude/settings.json .claude/skills .github/hooks/cerne.json .github/skills .mcp.json docs.lock; do
    if [ -e "$f" ]; then echo "present $f"; else echo "missing $f"; fi
  done
} >"$dir/captures/worktree.txt"
cat "$dir/captures/worktree.txt"
