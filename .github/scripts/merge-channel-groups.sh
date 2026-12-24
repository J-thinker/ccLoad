#!/usr/bin/env bash
# Run only in a disposable checkout. Use the same merge in verification and publication.
set -euo pipefail
upstream=${1:?upstream commit required}
git config user.name 'github-actions[bot]'
git config user.email '41898282+github-actions[bot]@users.noreply.github.com'
if ! git merge-base --is-ancestor "$upstream" HEAD; then
  git merge --no-ff --no-commit "$upstream"
  # A contents-only token cannot update workflow files. Keep the fork's CI policy.
  git restore --source=HEAD --staged --worktree -- .github/workflows
fi
git diff --cached --check "$upstream" -- internal web
