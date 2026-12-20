#!/usr/bin/env bash
# Run the factory on your own machine instead of GitHub Actions.
# One git worktree per task, so agents never touch each other's files.
#
#   NOTION_TOKEN=... scripts/factory/local.sh            # dispatch, then build every picked task in parallel
#   NOTION_TOKEN=... scripts/factory/local.sh BE-03      # build one task
#
# Needs: git, node 20+, gh (logged in), claude (Claude Code CLI, logged in).
set -euo pipefail
root=$(git rev-parse --show-toplevel)
cd "$root"
F="node $root/scripts/factory/factory.mjs"
base=$(git symbolic-ref --short refs/remotes/origin/HEAD 2>/dev/null | sed 's#^origin/##' || echo main)

build() {
  local task=$1 info branch title wt
  info=$($F info "$task")
  branch=$(node -e "console.log(JSON.parse(process.argv[1]).branch)" "$info")
  title=$(node -e "console.log(JSON.parse(process.argv[1]).title)" "$info")
  wt="$root/.worktrees/$task"
  git fetch -q origin
  if [ ! -d "$wt" ]; then
    if git ls-remote --exit-code --heads origin "$branch" >/dev/null; then
      git worktree add -q "$wt" -B "$branch" "origin/$branch"
    else
      git worktree add -q "$wt" -b "$branch" "origin/$base"
    fi
  fi
  mkdir -p "$wt/.factory/out"
  (cd "$wt" && scripts/factory/install-hooks.sh >/dev/null)
  (
    cd "$wt"
    start=$(git rev-parse HEAD)
    $F prompt "$task" builder | claude -p --model claude-sonnet-5-5 --max-turns 120 \
      --allowedTools "Read,Write,Edit,MultiEdit,Glob,Grep,TodoWrite,Bash(make:*),Bash(go:*),Bash(npm:*),Bash(npx:*),Bash(node:*),Bash(docker compose:*),Bash(git status:*),Bash(git diff:*),Bash(git add:*),Bash(git commit:*),Bash(git log:*)" \
      > ".factory/out/transcript.txt" 2>&1 || true
    status=$(node -e "try{console.log(require('./.factory/out/result.json').status)}catch{console.log('missing')}")
    summary=$(node -e "try{console.log(require('./.factory/out/result.json').summary)}catch{console.log('')}")
    if [ "$status" = "blocked" ]; then $F block "$task" "$summary"; return; fi
    if [ "$status" != "done" ] || [ "$(git rev-list --count "$start"..HEAD)" = 0 ]; then
      $F fail "$task" "Local builder made no usable result. See $wt/.factory/out/transcript.txt"; return
    fi
    if [ -f Makefile ] && ! make lint test; then $F fail "$task" "Local checks failed."; return; fi
    git push -q -u origin "$branch"
    pr=$(gh pr list --head "$branch" --state open --json url --jq '.[0].url')
    [ -n "$pr" ] || pr=$(gh pr create --base "$base" --head "$branch" --title "$task: $title" --body "$summary" \
      --assignee "$(node -e "console.log(require('./.factory/config.json').coAuthor?.github ?? '')")")
    $F in-review "$task" "$pr" --notes-file <(echo "$summary")
    echo "$task -> $pr"
  )
}

if [ $# -gt 0 ]; then
  for t in "$@"; do build "$t" & done
else
  out=$(mktemp)
  GITHUB_OUTPUT=$out GITHUB_TOKEN=$(gh auth token) GITHUB_REPOSITORY=$(gh repo view --json nameWithOwner -q .nameWithOwner) $F dispatch
  tasks=$(sed -n '/^tasks<</,/^EOF_/p' "$out" | sed -n 2p | node -e "let s='';process.stdin.on('data',d=>s+=d).on('end',()=>console.log((JSON.parse(s||'[]')).join(' ')))")
  for t in $tasks; do build "$t" & done
fi
wait
