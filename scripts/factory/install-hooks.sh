#!/usr/bin/env bash
# Adds a commit-msg hook so every agent commit carries a Co-authored-by trailer for the
# person in .factory/config.json ("coAuthor"). GitHub then shows them as co-author.
set -euo pipefail
root=$(git rev-parse --show-toplevel)
trailer=$(node -e "const c=require('$root/.factory/config.json').coAuthor; if(c) console.log('Co-authored-by: '+c.name+' <'+c.email+'>')")
[ -n "$trailer" ] || exit 0
hooks=$(git rev-parse --git-path hooks)
mkdir -p "$hooks"
cat > "$hooks/commit-msg" <<HOOK
#!/bin/sh
git interpret-trailers --in-place --if-exists addIfDifferent --trailer "$trailer" "\$1"
HOOK
chmod +x "$hooks/commit-msg"
echo "commit-msg hook adds: $trailer"
