**Web (Angular, TypeScript) — lives in `web/`**

- Angular 19+ standalone components, lazy-loaded feature routes under `web/src/app/features/<feature>/`.
- Signals for local state; RxJS for HTTP streams. Typed reactive forms (`FormGroup<...>`) for pets, visits, vaccines.
- Angular Material, responsive layout with bottom tabs on small screens. The same code runs inside Capacitor on iOS and Android, so avoid browser-only APIs without a fallback.
- API client is **generated** from `openapi/openapi.yaml` into `web/src/app/api/`. Never hand-write request types or edit generated files; change the contract and run `make gen`.
- The HTTP interceptor adds the access token and refreshes on 401. Web keeps the refresh token in an HttpOnly cookie; never put tokens in localStorage.
- Accessibility: labels on every form control, keyboard reachable, visible focus.
- Tests: component and service unit tests (Angular Testing Library); Playwright E2E for flows named in acceptance criteria (`web/e2e/`).
- Checks: `cd web && npm run lint && npm test -- --watch=false && npm run build` (or `make lint test`).
