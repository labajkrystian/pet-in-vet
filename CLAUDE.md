# petInVet — agent guide

This repo is built mostly by Claude agents driven by the Notion board
"Pet Vet History: Tasks". One task = one branch `agent/<id>-<slug>` = one PR. The design doc is the source of truth:
https://claude.ai/artifact/CrC8Rx4avr2btuAbZpryYZ

## Layout

- `api/` Go API and worker — see `api/CLAUDE.md`
- `web/` Angular app, plus Capacitor `web/ios` and `web/android` — see `web/CLAUDE.md`
- `openapi/openapi.yaml` the contract between Go and Angular; generated code comes from it (`make gen`)
- `.factory/`, `scripts/factory/`, `.github/workflows/factory-*.yml` the factory itself. **Agents never edit these.**

## Rules for every agent

- Stay inside your task's scope and acceptance criteria. Note other ideas as follow-ups.
- Contract first: change `openapi/openapi.yaml`, run `make gen`, then code.
- Tests are part of the task. Never skip, delete or weaken a test to go green.
- `make lint` and `make test` must pass before you finish.
- No secrets in the repo. Medical data, tokens and passwords never appear in logs.
- Small commits prefixed with the task ID, e.g. `BE-03: rotate refresh tokens`.
