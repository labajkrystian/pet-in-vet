// Checks that the API started by `docker compose --profile app up` answers GET /healthz with 200.
// Retries for up to 60 s while the container starts. Usage: node scripts/dev/check-app.mjs [base-url]
const base = process.argv[2] ?? `http://localhost:${process.env.API_PORT || 8080}`;
const deadline = Date.now() + 60_000;
let last = '';

while (Date.now() < deadline) {
  try {
    const res = await fetch(`${base}/healthz`);
    const body = await res.text();
    if (res.status === 200) {
      console.log(`ok    GET ${base}/healthz -> 200 ${body.trim()}`);
      process.exit(0);
    }
    last = `status ${res.status}`;
  } catch (err) {
    last = err.cause?.code ?? err.message;
  }
  await new Promise((r) => setTimeout(r, 1000));
}
console.error(`fail  GET ${base}/healthz did not return 200 within 60 s (last: ${last})`);
process.exit(1);
