# petInVet

One place to keep every vet visit for every pet: visits, treatments, vaccines, weight, documents and reminders.
Web, iOS and Android from one Angular + Capacitor code base, backed by a Go API and PostgreSQL.

- Design doc: https://claude.ai/artifact/CrC8Rx4avr2btuAbZpryYZ
- Task board (Notion): https://app.notion.com/p/438fe0af6ea7817ea189d820d451ea85

This repo is built by Claude agents that take tasks from the Notion board. [How the software factory works](#the-software-factory) explains every step and every GitHub workflow below; [FACTORY.md](FACTORY.md) has the one-time setup and the controls.

## Repository layout

| Path | What it is |
| --- | --- |
| `api/` | Go API (`cmd/server`) and reminder worker (`cmd/worker`), one Go module and one image (`api/Dockerfile`) |
| `web/` | Angular app; Capacitor native projects in `web/ios` and `web/android` |
| `openapi/openapi.yaml` | The API contract. Go and Angular code is generated from it (`make gen`) |
| `deploy/` | Container images and deployment config |
| `docker-compose.yml` | Local development stack: PostgreSQL 16, MinIO, Mailpit |
| `.env.example` | Every environment variable, with local defaults |
| `Makefile` | `dev`, `test`, `lint`, `gen` |
| `scripts/dev/` | Repo-level checks run by `make test` |

## Local setup

You need:

- Docker with the Compose plugin (`docker compose version`)
- GNU Make
- Node.js 22+ (repo checks, and the web app)
- Go 1.26+ (the API, and `make gen`)
- Java 11+ (`make gen` and `make lint` run openapi-generator, which is a Java tool)

Then:

```sh
make dev
```

On the first run this copies `.env.example` to `.env`. Edit `.env` if a port is taken. `make dev` then starts the stack
and waits until every service is healthy:

| Service | Address | Login (local only) |
| --- | --- | --- |
| PostgreSQL 16 | `localhost:5432`, database `petinvet` | `petinvet` / `petinvet` |
| MinIO S3 API | http://localhost:9000, bucket `petinvet-documents` (created automatically) | `petinvet` / `petinvet-secret` |
| MinIO console | http://localhost:9001 | same as above |
| Mailpit SMTP | `localhost:1025` | none |
| Mailpit web UI | http://localhost:8025, shows every mail the app sends | none |

The API and worker read `DATABASE_URL`, `S3_*`, `SMTP_*` and `MAIL_FROM` from the environment. `.env.example` lists them all.

To run the API itself in its container against this stack, use the `app` profile:
`docker compose --profile app up -d --build --wait`, then `curl http://localhost:8080/healthz`
(port `API_PORT`). The image and each Dockerfile line are explained in
[docs/devops/00-containers.md](docs/devops/00-containers.md).

Stop the stack with `make dev-down`. Data stays in Docker volumes. To start from scratch, run `docker compose down -v`.

The MinIO service uses the community `pgsty/minio` image because official `minio/minio` images are no longer published.

## Make targets

| Target | What it does |
| --- | --- |
| `make dev` | Start the local stack and wait until it is healthy |
| `make dev-down` | Stop the local stack (keeps data) |
| `make gen` | Generate code from `openapi/openapi.yaml`: Go server types in `api/internal/apigen`, Angular client in `web/src/app/api` |
| `make gen-check` | Regenerate, compile the generated code and fail if it differs from what is committed (CI runs this) |
| `make lint` | Check the compose file, validate the contract and lint it with Spectral (warnings fail), then lint `api/` and `web/` |
| `make test` | Repo checks (`node --test scripts/dev/test/*.test.mjs`), then `api/` and `web/` tests |
| `make dev-check` | Check that the running stack answers: a Postgres 16 query, MinIO health and bucket, Mailpit SMTP and UI |

The `api/` and `web/` steps run only when those projects exist (`api/go.mod`, `web/package.json`), so the targets work
as the code base grows.

## API contract and generated code

`openapi/openapi.yaml` is the contract. Change it first, run `make gen`, and commit the contract together with the
generated code. Never edit generated files by hand.

| Output | Generator | Pinned in |
| --- | --- | --- |
| `api/internal/apigen/api.gen.go`: Go models, chi server interface, strict handlers, embedded spec | oapi-codegen | `api/go.mod` (`tool` directive), config in `api/internal/apigen/oapi-codegen.yaml` |
| `web/src/app/api/`: Angular services and models (`provideApi`) | openapi-generator `typescript-angular` | `openapi/openapitools.json`, `openapi/package.json` |

The contract already holds the shared building blocks endpoints reuse: the `bearerAuth` JWT scheme (the default for
every operation) and the `refreshCookie` scheme, the RFC 9457 `Problem` schema with ready-made error responses
(`BadRequest`, `Unauthorized`, `NotFound`, `ValidationFailed`, ...), and cursor pagination (`Cursor` and `Limit`
parameters, `PageInfo` in list responses).

CI runs `make lint-contract` and `make gen-check`, so a pull request fails if the contract is invalid, the generated code
does not compile, or it was not regenerated.

## The software factory

petInVet is built by an **AI software factory**. A human writes the plan and approves the result. Everything in between is
done by Claude agents running in GitHub Actions.

- **Notion is the storyboard and the source of truth.** The task board says what to build, the Notion docs say how the app
  behaves and why, and the factory reads both on every run.
- **GitHub Actions is the conveyor belt.** Small workflows, each with one job, start each other.
- **Claude agents are the workers.** A builder writes code, a reviewer checks it, a fixer repairs it, a resolver merges
  conflicts and an impact checker guards business logic. All of them run Claude Sonnet 5.5 on the owner's Claude subscription.
- **You are the only one who can merge.** Nothing reaches `main` without a human merge (auto-merge is off by default).

### The idea in one picture

```mermaid
flowchart TD
    N[(Notion task board)] -->|tasks with Done dependencies become Ready| D[factory-dispatch]
    DOCS[(Notion docs: rules and decisions)] -->|read by every agent| D
    D -->|workflow_dispatch, one run per task| B[factory-build: builder agent]
    B -->|push branch, open PR, task In review| PR{{Pull request}}
    PR --> CI[ci: lint, tests, build, docker, android]
    PR --> PC[factory-pr-check: task exists?]
    PR --> R[factory-review: reviewer agent + CI gate]
    R -->|approve| A[label factory:approved]
    R -->|changes requested, max 2 rounds| F[fixer agent pushes a fix]
    F --> R
    R -->|still failing| H[label factory:needs-human]
    A -->|you merge| M[main]
    M --> FM[factory-merged: task Done]
    M --> D
    M -->|PR no longer merges cleanly| RS[factory-resolve: resolver agent]
    RS --> R
    DOCS -->|rule edited in Notion| I[factory-impact: impact agent]
    I -->|conflicting tasks go on Hold| N
```

### Life of one task

1. **Planned.** A task is a card on the Notion board *Pet Vet History: Tasks* with an ID (`BE-03`), area, size, milestone,
   description, acceptance criteria and `Depends on`. One task is one branch (`agent/<id>-<slug>`) and one pull request.
2. **Ready.** `factory-dispatch` promotes a task from *Not started* to *Ready* when every task it depends on is *Done*.
3. **In progress.** Dispatch picks Ready tasks (earliest milestone first, then smallest size) until `wipLimit` (3) tasks are in flight,
   sets them to *In progress* and starts one `factory-build` run each.
4. **Built.** The builder agent works on its branch, writes code and tests, runs `make lint test`, commits and writes
   `.factory/out/result.json`. The workflow checks its guardrails, pushes, opens the PR (labelled `factory`, assigned to the
   co-author) and sets the task to *In review* with the PR link.
5. **Checked.** CI runs on the PR, `factory-pr-check` confirms it has a task, and `factory-review` starts the reviewer agent.
6. **Approved or fixed.** If the reviewer finds problems, a fixer agent pushes a fix and the review runs again (at most 2 rounds).
   After that, a human looks (`factory:needs-human`).
7. **Merged.** You merge the PR. `factory-merged` sets the task to *Done*, and the push to `main` runs dispatch again, which
   unlocks the tasks that depended on it.

Task status in Notion: **Not started** → **Ready** → **In progress** → **In review** → **Done**. A task can also be on **Hold**
(a checkbox): the factory never touches it.

### Notion: what the factory reads and writes

| Where | What | Who writes it |
| --- | --- | --- |
| Task board (*Pet Vet History: Tasks*) | Task, ID, Status, Area, Size, Milestone, Depends on, Description, Acceptance criteria, PR | You, and the factory for Status and PR |
| Task board | **Hold** (checkbox), **Attempts**, **Agent notes** (the last word of an agent: summary, blocker, review verdict) | The factory; you untick Hold |
| Task board | **Business rules** and **Decisions** (relations) | You and the agents that propose rules |
| [Docs hub](https://app.notion.com/p/43bfe0af6ea7813c8c1be929757ed519) | Product overview, how the system works, working agreement | You |
| Docs: **Business rules** (BR-xx) | The behaviour of the app. Status *Accepted* binds agents, *Proposed* does not. Has *Last impact check* and *Impact notes* | You; builders can add Proposed rules |
| Docs: **Architecture decisions** (ADR-xxx) | Why the system is built the way it is | You |

Everything goes through Notion: every task and every PR is on the board, and the docs live in Notion, not in this repo.
Agents get the docs in their prompt (`{{DOCS}}`), with the rules linked to their task first.

### Rules for logic: docs, proposals and the impact check

- **Agents never invent business logic.** If a task needs behaviour that no Accepted rule covers, the builder implements the
  simplest reading and lists it as `rulesProposed` in `result.json`. The factory creates a *Proposed* rule in Notion linked
  to the task. You accept, change or reject it there.
- **If a task conflicts with an Accepted rule**, the builder stops (`status: blocked`) and names the rule. The reviewer also
  checks code against the Accepted rules.
- **When you change a rule or decision, the factory checks the open tasks.** Dispatch compares each Accepted rule's last
  edit with its *Last impact check*. If it is newer, new builders pause and `factory-impact` runs: an agent reads the change
  and every task that is not *Done*. Each task that would now contradict the rule is put on **Hold** with the note
  `LOGIC CHANGE BR-xx: <reason>`, its PR (if any) gets `factory:needs-human`, and the rule's *Impact notes* list the result.
  Then dispatch resumes. To release a task, update it and untick Hold.
- **Docs gate.** If the docs cannot be read (for example the Notion integration is not connected to the docs page),
  dispatch starts no new builder and fails with an error that says what to do. Reviewers, fixers and resolvers carry on with a warning.

### Every GitHub workflow

| Workflow | Starts when | What it does |
| --- | --- | --- |
| [`ci`](.github/workflows/ci.yml) | Every PR and every push to `main` | Jobs: **repo** (compose config, repo checks), **contract** (Spectral lint of `openapi.yaml`), **api** (go vet, golangci-lint, go test), **web** (lint, test, build), **docker** (API image: size, non-root, `/healthz`), **android** (cap sync, debug APK). Same checks as `make lint test` |
| [`factory-dispatch`](.github/workflows/factory-dispatch.yml) | Every 30 min, every push to `main`, by hand, after an impact check | Verifies secrets, scans for changed rules (impact), promotes tasks to Ready, picks up to `wipLimit` and starts one `factory-build` each. Also starts `factory-resolve` for factory PRs that no longer merge cleanly |
| [`factory-build`](.github/workflows/factory-build.yml) | Started by dispatch, or by hand with a task ID | Checks out the task branch, runs the **builder agent**, then guardrails: no edits to factory files, at least one commit, `make lint test`, `make gen-check`. Pushes, opens the PR, sets the task *In review*. Proposed rules go to Notion. On failure the task goes back to *Ready* (after 3 attempts: Hold) |
| [`factory-pr-check`](.github/workflows/factory-pr-check.yml) | A PR is opened, edited or reopened | Every PR needs a task. Title `XX-NN: …` naming an existing task: fine. Unknown ID: fails. No ID: registers a new task and renames the PR |
| [`factory-review`](.github/workflows/factory-review.yml) | A factory PR (`agent/*` branch) is opened or updated | **Reviewer agent** checks each acceptance criterion and the Accepted rules. A **CI gate** waits for all checks: it never approves while CI is red. Approve → `factory:approved`; otherwise `factory:fix-N` and the **fixer agent** pushes a fix, which triggers a new review. After 2 rounds → `factory:needs-human` |
| [`factory-resolve`](.github/workflows/factory-resolve.yml) | Started by dispatch for conflicting PRs, or by hand with a PR number | Merges `main` into the PR branch. If git cannot, the **resolver agent** combines both sides and runs the checks. The push sends the PR back through review. A conflict that needs a product decision gets `factory:needs-human` |
| [`factory-impact`](.github/workflows/factory-impact.yml) | Started by dispatch when a rule or decision changed | Runs the **impact agent** (see above), holds conflicting tasks, stamps the rules as checked, restarts dispatch |
| [`factory-merged`](.github/workflows/factory-merged.yml) | A factory PR is merged | Sets the task *Done* in Notion. The push to `main` then runs dispatch |

Why builds start with `workflow_dispatch`: the Claude action does not run on `push` events, so dispatch starts each build
with `gh workflow run`.

### PR labels

| Label | Meaning |
| --- | --- |
| `factory` | The PR was opened by the factory |
| `factory:approved` | The reviewer approved and CI is green. Ready for you to merge |
| `factory:fix-1`, `factory:fix-2` | The fixer is working on review round 1 or 2 |
| `factory:conflict-human` | A conflict needs a product decision; dispatch stops retrying the resolver until you resolve it |
| `factory:needs-human` | (removed automatically when a later review approves or sends it to the fixer) The factory gave up or needs a decision: read the PR comment and the task's *Agent notes* |

### The agents

| Agent | Prompt | Can do | Cannot do |
| --- | --- | --- | --- |
| Builder | `.factory/prompts/builder.md` + `.factory/areas/<area>.md` | Edit code, run make/go/npm/docker, commit | Push, open PRs, edit factory files, weaken tests |
| Reviewer | `.factory/prompts/reviewer.md` | Read, comment on the PR, run tests | Push commits |
| Fixer | `.factory/prompts/fixer.md` | Fix the reviewer's and CI's issues | Anything outside those issues |
| Resolver | `.factory/prompts/resolver.md` | Merge conflicts, run checks | Change behaviour a rule defines |
| Impact checker | `.factory/prompts/impact.md` | Read docs and tasks, write `impact.json` | Edit the repo |

The model is set with `--model` in each workflow step. Every agent commit is co-authored by the owner (`coAuthor` in
`.factory/config.json`).

### The code behind it

| Path | What it does |
| --- | --- |
| `.factory/config.json` | Notion IDs, WIP limit, attempts, fix rounds, auto-merge, docs and impact settings, area to agent map |
| `scripts/factory/factory.mjs` | The CLI the workflows call: `dispatch`, `prompt`, `info`, `in-review`, `done`, `fail`, `block`, `note`, `id-from-branch`, `docs`, `impact-scan`, `impact-prompt`, `apply-impact`, `propose-rules`, `adopt-pr` |
| `scripts/factory/plan.mjs` | Scheduling: dependencies, WIP limit, priority |
| `scripts/factory/docs.mjs`, `impact.mjs` | Read the Notion docs for prompts; impact check logic |
| `scripts/factory/notion.mjs` | Minimal Notion REST client |
| `scripts/factory/ci-gate.mjs` | Waits for CI on a PR and overrides an approval when a check is red |
| `scripts/factory/local.sh` | Runs the factory on a laptop, one git worktree per task |

Tests: `node --test scripts/factory/test/*.test.mjs`. Agents may never edit `.factory/`, `scripts/factory/` or
`.github/workflows/factory-*.yml`; the workflows fail a PR that does.

### Day to day

1. Open the **Factory board** view in Notion and watch tasks move.
2. Review PRs labelled `factory:approved` and merge them. Merging is what moves the board forward.
3. Add or edit tasks in Notion: one task, one PR, clear acceptance criteria, `Depends on` with task IDs.
4. Accept or reject Proposed rules in the Business rules database.
5. When a task is on Hold or a PR has `factory:needs-human`, read *Agent notes*, fix the card, untick Hold.

### Controls and troubleshooting

| I want to… | Do this |
| --- | --- |
| Pause everything | Set the repo variable `FACTORY_PAUSED` to `true` |
| Skip one task | Tick **Hold** on its Notion card |
| Run one task now | Actions → *factory-build* → task ID (or `scripts/factory/local.sh BE-03`) |
| Start dispatch now | Actions → *factory-dispatch* → Run workflow |
| Change throughput | `wipLimit` in `.factory/config.json` |
| Auto-merge small PRs | `"autoMerge": true` (size S only, after CI) |
| Fix "Notion docs are not reachable" | Notion: open *petInVet: Docs* → ••• → Connections → add the factory integration |
| Fix "Missing repository secrets" | Add `NOTION_TOKEN`, `CLAUDE_CODE_OAUTH_TOKEN`, `FACTORY_GH_TOKEN` in repo Settings → Secrets → Actions |
| Fix "Credit balance is too low" | `CLAUDE_CODE_OAUTH_TOKEN` must come from `claude setup-token` signed in with the subscription account, not a Console account |
| Fix a red `gen-check` | Run `make gen` (it pins the Go version from `api/go.mod`), commit the result |

Required secrets: `NOTION_TOKEN` (Notion integration), `CLAUDE_CODE_OAUTH_TOKEN` (Claude subscription),
`FACTORY_GH_TOKEN` (fine-grained token: Contents, Pull requests, Issues, Workflows read and write; needed because pushes made
with the default Actions token do not start other workflows). Setup steps are in [FACTORY.md](FACTORY.md#setup-about-20-minutes-once).
