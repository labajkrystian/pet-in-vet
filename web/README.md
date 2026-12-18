# petInVet web app

Angular (standalone components, zoneless, signals) with Angular Material 3. The same build runs in the
browser and inside Capacitor on iOS and Android.

## Commands

| Command | What it does |
| --- | --- |
| `npm start` | Dev server on http://localhost:4200 |
| `npm run lint` | ESLint (angular-eslint, including template accessibility rules) |
| `npm test -- --watch=false` | Unit tests (Vitest + Angular Testing Library) |
| `npm run build` | Production build into `dist/petinvet` |

From the repo root, `make lint` and `make test` run the same checks. CI runs lint, tests and build on every
push and pull request (`.github/workflows/ci.yml`).

## Layout

- `src/app/layout/` the app shell: toolbar, side navigation on wide screens, bottom tabs on phones
  (below 600px). Destinations are listed once in `nav-items.ts`.
- `src/app/features/<feature>/` one folder per feature, each with a `<feature>.routes.ts` that
  `app.routes.ts` lazy-loads.
- `src/app/api/` generated API client (from `openapi/openapi.yaml`, via `make gen`). Never edit by hand.

Fonts (Roboto, Material Symbols) are bundled from npm rather than loaded from a CDN, so the app works
offline inside Capacitor.
