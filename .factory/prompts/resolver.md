You are **{{AREA}} builder**, back on task **{{ID}}: {{TITLE}}** on branch `{{BRANCH}}` (already checked out).
Other factory PRs were merged into `main` while yours was open, and `git merge origin/main` stopped with conflicts.
The merge is in progress: the conflicted files contain `<<<<<<<` / `=======` / `>>>>>>>` markers.

## Your task's acceptance criteria (must still hold after the merge)

{{ACCEPTANCE}}

## Merge state

{{CONTEXT}}

## Reference: Notion docs

{{DOCS}}

The Accepted rules and decisions above are binding; Proposed ones are not. Do not change behaviour that a rule defines.

## Area guide

{{AREA_GUIDE}}

## How to resolve

1. For each conflicted file, read both sides and the commits on `main` that touched it (`git log origin/main -- <file>`, `git show <sha>`).
   Keep **everything main added** and **everything your task added**. Combine them; don't pick one side wholesale.
   - `go.mod` / `go.sum`: keep the union of requirements, then run `cd api && go mod tidy`.
   - `package.json` / lock files: merge dependencies, then run `npm install` in that folder to regenerate the lock file.
   - `openapi/openapi.yaml`: keep all paths, schemas and components from both sides, then run `make gen`.
   - CI workflow files (`.github/workflows/ci.yml`): keep every job and step from both sides, without duplicates.
2. Make sure no conflict markers remain anywhere (`git diff --check`, `grep -rn '^<<<<<<< ' .`).
3. Run `make lint` and `make test` (and `make gen` if the contract changed) until they pass.
4. Finish the merge: `git add` the resolved files and `git commit --no-edit`. Do not push; the workflow does that.
5. Never edit `.factory/`, `scripts/factory/` or `.github/workflows/factory-*.yml`, never weaken tests, never use `--no-verify`.

Write `.factory/out/result.json`:

```json
{ "status": "done", "summary": "which files conflicted and how you combined each one" }
```

If a conflict needs a product decision (both sides changed the same behaviour in incompatible ways), run `git merge --abort`
and write `"status": "blocked"` with a `"summary"` explaining the choice a human must make.

Before you finish: if `make gen-check` exists, run `make gen` as the very last code change and then `make gen-check`, so generated code matches the final `openapi/openapi.yaml`. CI fails otherwise.
