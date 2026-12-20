#!/usr/bin/env bash
# Safety net for the commit-msg hook: if any commit since <start> lacks the co-author
# trailer (e.g. made with --no-verify), re-run the hook on each of them.
# --first-parent: after "merge main into the branch" only the branch's own commits count, never the
# commits that came in from main (rebasing those over the merge would conflict).
set -euo pipefail
start=$1
email=$(node -e "console.log(require('./.factory/config.json').coAuthor?.email ?? '')")
[ -n "$email" ] || exit 0
missing=0
for c in $(git rev-list --first-parent --no-merges "$start"..HEAD); do
  git log -1 --format=%B "$c" | grep -qF "<$email>" || missing=1
done
if [ "$missing" = 1 ]; then
  echo "Adding the co-author trailer to commits that lack it"
  git -c core.hooksPath="$(git rev-parse --git-path hooks)" rebase -q "$start" --exec 'git commit --amend --no-edit -q'
fi
