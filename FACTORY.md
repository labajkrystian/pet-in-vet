# petInVet AI software factory

This file covers setup and controls. The full explanation of every step and workflow is in the [README](README.md#the-software-factory).

Notion is the storyboard. Claude agents are the workers. GitHub Actions is the conveyor belt. You approve what ships.

```
 Notion board                      GitHub Actions                                 You
 ────────────                      ──────────────                                 ───
 Not started ─(deps Done)─► Ready ──► factory-dispatch (every 30 min, and on merge)
                                        picks up to 3 Ready tasks
                           In progress ◄─┘
                                        factory-build  (one runner per task)
                                          builder agent: branch → code → tests → commits
                                          guardrails: no factory edits, make lint test
                                          push + open PR
                           In review  ◄─┘
                                        factory-review (on every PR push)
                                          reviewer agent checks each acceptance criterion
                                          ├─ approve ─► label factory:approved ────────► merge (or auto-merge size S)
                                          ├─ changes ─► fixer agent pushes ─► review again (max 2 rounds)
                                          └─ still failing ─► label factory:needs-human ─► you look
                           Done       ◄── factory-merged (PR merged) ─► dispatch unlocks dependants
```

## What is in this kit

| Path | What it does |
| --- | --- |
| `.factory/config.json` | Notion data source, WIP limit (3), attempts, fix rounds, auto-merge, models, area → agent map |
| `.factory/prompts/builder.md`, `reviewer.md`, `fixer.md`, `resolver.md`, `impact.md` | Agent prompts. Filled with the task's description and acceptance criteria from Notion |
| `.factory/areas/*.md` | Conventions per area (BE, UI, Mobile, Infra), pulled from the design doc |
| `CLAUDE.md`, `api/CLAUDE.md`, `web/CLAUDE.md` | Repo rules every agent reads |
| `scripts/factory/factory.mjs` | CLI the workflows call: `dispatch`, `prompt`, `info`, `in-review`, `done`, `fail`, `block`, `note`, `docs`, `impact-scan`, `apply-impact`, `propose-rules`, `adopt-pr` |
| `scripts/factory/plan.mjs` | Scheduling logic (dependencies, WIP limit, priority). Tested in `scripts/factory/test/` |
| `scripts/factory/local.sh` | Run the same factory on your laptop with one git worktree per task |
| `.github/workflows/factory-*.yml` | dispatch (+ conflict scan), build, review (+ fix), resolve, impact, pr-check, merged |

The Notion board already has what the factory needs: Status (Not started, Ready, In progress, In review, Done), Agent, PR,
plus three fields added for the factory: **Hold** (tick to keep the factory away from a task), **Attempts**, **Agent notes**
(the agent's last word: summary, blocker or review verdict). Open the **Factory board** view to watch it run.

## CI gate

The reviewer waits for every CI check on the PR. If any is red, the PR is not approved, whatever the code review says:
the failure and the end of its log go to the fixer agent, and the PR is reviewed again after the fix.

## Merge conflicts

Every push to `main` also checks the open factory PRs. Any that no longer merge cleanly get a *factory-resolve* run: it merges
`main` into the PR branch, and if git can't finish alone, the task's builder agent combines both sides, runs `make lint test`
and commits the merge. The push sends the PR back through review, so `factory:approved` is removed until the reviewer
approves again. If the conflict needs a product decision, the PR gets `factory:needs-human` with an explanation.
To resolve one by hand from the Actions tab: *factory-resolve* → PR number.

## Docs in Notion: the source of truth

Everything goes through Notion: the board, the docs, the rules. Hub: https://app.notion.com/p/43bfe0af6ea7813c8c1be929757ed519

- **Pages** (English, because agents read them): product overview, how the system works, working agreement.
- **Business rules** (BR-xx) and **Architecture decisions** (ADR-xxx) are databases. Each has a status. Only **Accepted** items bind agents; **Proposed** ones are suggestions nobody decided. Rules and decisions link to the tasks they affect.
- Every agent prompt gets the docs (`{{DOCS}}`), with the rules linked to its task first. Builders may not invent logic: new behaviour goes into `rulesProposed` in `result.json` and becomes a Proposed rule in Notion for you to accept.
- **Docs gate:** `factory-dispatch` starts no new builder while the docs are unreachable (it fails with a clear error). Fix: in Notion open the "petInVet: Docs" page, ••• > Connections, add the factory integration. Reviewers and fixers continue with a warning.
- **Every PR has a task.** `factory-pr-check` registers a task for a PR with no task id in the title (and renames the PR), and fails a PR whose title names an unknown task. Every task is on the board.
- **Impact check.** When you edit an Accepted rule or decision, `factory-dispatch` sees it (its edit time is newer than "Last impact check"), pauses new builders, and `factory-impact` runs an agent that compares the change with every task that is not Done. Conflicting tasks go on Hold with a note `LOGIC CHANGE BR-xx: ...`, their PRs get `factory:needs-human`, and the rule's "Impact notes" show the result. Release a task by editing it and unticking Hold. Rules that existed on 2026-12-19 are stamped as the baseline without a check.

## Setup (about 20 minutes, once)

1. **Repo.** Done: this repo, `labajkrystian/pet-in-vet`.
2. **Notion integration.** Go to notion.so/profile/integrations → *New integration* (internal) → copy the secret.
   Open the *Pet Vet History: Tasks* database → `•••` → *Connections* → add the integration.
3. **Claude GitHub App.** Install https://github.com/apps/claude on the repo (the review agent posts comments through it).
4. **GitHub token for the factory.** Create a fine-grained personal access token for this repo only with
   *Contents*, *Pull requests*, *Issues* and *Workflows* set to read and write. (Pushes made with the default Actions token
   do not start other workflows, so CI and review would never run on agent PRs.)
5. **Secrets** (repo → Settings → Secrets and variables → Actions):
   - `NOTION_TOKEN`: the integration secret from step 2
   - `CLAUDE_CODE_OAUTH_TOKEN`: lets the agents run on your Claude subscription (Pro or Max), no API credits needed.
     On your computer, install Claude Code (`npm install -g @anthropic-ai/claude-code`), run `claude setup-token`,
     sign in in the browser, and paste the token it prints (starts with `sk-ant-oat`) as the secret value.
     Agent runs count against your plan's usage limits, so if you hit them, lower `wipLimit` in `.factory/config.json`.
     To pay per use with API credits instead, add `ANTHROPIC_API_KEY` and change `claude_code_oauth_token` to
     `anthropic_api_key` in the three agent steps.
   - `FACTORY_GH_TOKEN`: the token from step 4
6. **Protect `main`**: require a pull request and the CI check (CI itself is task INF-02, which the factory builds).
7. **Start**: Actions → *factory-dispatch* → *Run workflow*. INF-01 (monorepo and local stack) goes to In progress.
   When you merge it, BE-01, INF-03 and UI-01 start automatically.

## Controls

- **Pause everything**: set the repo variable `FACTORY_PAUSED` to `true`.
- **Skip one task**: tick *Hold* on its Notion card. The factory also ticks it when an agent is blocked or runs out of attempts;
  read *Agent notes*, fix the card, untick Hold.
- **Throughput and usage**: `wipLimit` in `.factory/config.json`. Each task is one Claude session (plus review and up to two fix rounds), all on your subscription's usage limits.
- **Auto-merge**: set `"autoMerge": true` to let approved size-S PRs merge themselves once CI passes. Everything else waits for you.
- **Models**: `--model` in the three agent steps (Sonnet 5.5 by default, which keeps usage on your subscription low; switch to `claude-opus-5-5` if quality needs it).
- **Co-author**: `coAuthor` in `.factory/config.json` (Krystian). A git hook adds a `Co-authored-by` trailer to every agent commit, and every factory PR is assigned to them and credits them.
- **Run one task by hand**: Actions → *factory-build* → task ID. Or locally: `NOTION_TOKEN=… scripts/factory/local.sh BE-03`.
  Don't run local and Actions at the same time (pause Actions first).

## Your daily loop

1. Open the Factory board. Anything with *Hold* ticked or a `factory:needs-human` PR needs you.
2. Review PRs labelled `factory:approved` and merge them. Merging is what moves the board forward.
3. Add or edit tasks in Notion: one task = one PR, clear acceptance criteria, `Depends on` with task IDs.

## What needs a human anyway

Tasks that need accounts, money or devices are put on Hold from the start: **MOB-07** (signing keys, TestFlight and Play),
**MOB-08** (store listings) and **INF-04** (production hosting and secrets). Mobile tasks can't run the iOS simulator on
Linux runners, so their agents describe the manual device checks in the PR.

## Testing the factory itself

```
node --test scripts/factory/test/*.test.mjs
NOTION_TOKEN=… node scripts/factory/factory.mjs dispatch --dry-run   # shows what it would do, changes nothing
```
