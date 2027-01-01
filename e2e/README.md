# End-to-end tests (QA-01)

Playwright drives the real web image against the real API, worker, PostgreSQL, MinIO and Mailpit from
`docker-compose.e2e.yml`. One nginx proxy serves web and API on `http://localhost:8088`.

```sh
cd e2e
npm ci && npx playwright install --with-deps chromium
npm run stack:up     # builds images, runs migrations (needs Go), waits until healthy
npm test
npm run stack:down
```

The flow in `tests/happy-path.spec.ts`: sign up, add a pet, log a visit with a follow-up, upload a
document, invite a partner (invite link read from Mailpit) who accepts, and see the follow-up reminder
after the worker runs. CI runs it in the `e2e` job of `.github/workflows/ci.yml`.
