// Repo-level checks for INF-02: CI runs on every PR and fails on lint, test or contract errors.
// Run with `make test` (node --test scripts/dev/test/). The contract tests fetch the pinned Spectral CLI via npx.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..', '..');
const read = (p) => readFileSync(join(root, p), 'utf8');
const ci = read('.github/workflows/ci.yml');

// Top-level job ids in ci.yml (two-space indented keys under `jobs:`).
function jobs() {
  const body = ci.split(/^jobs:\s*$/m)[1] ?? '';
  return [...body.matchAll(/^ {2}([a-z0-9_-]+):\s*$/gm)].map((m) => m[1]);
}

// The text of one job, up to the next job.
function job(name) {
  const m = ci.match(new RegExp(`^ {2}${name}:\\s*$([\\s\\S]*?)(?=^ {2}[a-z0-9_-]+:\\s*$|(?![\\s\\S]))`, 'm'));
  assert.ok(m, `ci.yml has no ${name} job`);
  return m[1];
}

function lintContract(file) {
  return spawnSync('make', ['-s', 'lint-contract', `OPENAPI=${file}`], { cwd: root, encoding: 'utf8', timeout: 300_000 });
}

test('ci.yml runs on every pull request and on pushes to main', () => {
  const on = ci.match(/^on:\s*$([\s\S]*?)^\S/m)?.[1] ?? '';
  assert.match(on, /^ {2}pull_request:\s*$/m, 'ci must trigger on pull_request with no branch or path filter');
  assert.doesNotMatch(on, /paths(-ignore)?:|branches-ignore:/, 'filters would let some PRs skip CI');
  assert.match(on, /^ {2}push:\s*\n\s+branches: \[main\]/m);
});

test('ci.yml has a job for repo, contract, api, web, the docker image and android', () => {
  assert.deepEqual(jobs().sort(), ['android', 'api', 'contract', 'docker', 'repo', 'web']);
});

test('each job runs the checks the task requires', () => {
  assert.match(job('repo'), /make lint-repo/);
  assert.match(job('repo'), /make test-repo/);
  assert.match(job('contract'), /make lint-contract/);
  const api = job('api');
  assert.match(api, /go vet \.\/\.\.\./);
  assert.match(api, /golangci\/golangci-lint-action@/);
  assert.match(api, /go test .*\.\/\.\.\./);
  const web = job('web');
  assert.match(web, /npm run lint/);
  assert.match(web, /npm test -- --watch=false/);
  assert.match(web, /npm run build/);
  assert.match(web, /npm run test:mobile/);
  assert.match(job('android'), /npm run android:build/);
  const docker = job('docker');
  assert.match(docker, /file: api\/Dockerfile/);
  assert.match(docker, /node scripts\/dev\/check-image\.mjs/);
  assert.match(docker, /docker compose .*--profile app up/);
  assert.match(docker, /node scripts\/dev\/check-app\.mjs/);
});

test('no CI step is allowed to fail silently', () => {
  assert.doesNotMatch(ci, /continue-on-error:\s*true/);
  assert.doesNotMatch(ci, /\|\|\s*true/);
});

test('golangci-lint version is pinned', () => {
  assert.match(ci, /GOLANGCI_LINT_VERSION: v2\.\d+\.\d+/);
  assert.match(read('api/.golangci.yml'), /^version: "2"$/m);
});

test('make lint includes the contract lint, and warnings fail it', () => {
  const mk = read('Makefile');
  assert.match(mk, /^lint: .*\blint-contract\b/m);
  assert.match(mk, /--fail-severity=warn/);
  assert.match(mk, /^SPECTRAL \?= npx --yes @stoplight\/spectral-cli@\d+\.\d+\.\d+$/m, 'Spectral must be pinned');
});

test('API image is distroless', () => {
  assert.match(read('api/Dockerfile'), /^FROM gcr\.io\/distroless\/static[^\s]*:nonroot$/m);
});

test('contract lint passes on openapi/openapi.yaml', () => {
  const r = lintContract('openapi/openapi.yaml');
  assert.equal(r.status, 0, `spectral failed:\n${r.stdout}\n${r.stderr}`);
});

test('contract lint fails on a broken contract', () => {
  const dir = mkdtempSync(join(tmpdir(), 'petinvet-contract-'));
  try {
    const broken = join(dir, 'openapi.yaml');
    // A dangling $ref is an error under spectral:oas.
    writeFileSync(
      broken,
      read('openapi/openapi.yaml').replace("$ref: '#/components/schemas/Health'", "$ref: '#/components/schemas/Missing'"),
    );
    assert.notEqual(read('openapi/openapi.yaml'), readFileSync(broken, 'utf8'), 'fixture did not change the contract');
    const r = lintContract(broken);
    assert.notEqual(r.status, 0, 'spectral accepted a contract with a dangling $ref');
    assert.match(r.stdout + r.stderr, /Missing/);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
