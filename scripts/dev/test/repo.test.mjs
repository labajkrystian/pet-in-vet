// Repo-level checks for INF-01: layout, local stack definition, .env.example and Makefile targets.
// Run with `make test` (node --test scripts/dev/test/). Needs Docker with the Compose plugin.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync, statSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..', '..');
const read = (p) => readFileSync(join(root, p), 'utf8');

function composeConfig() {
  const out = execFileSync('docker', ['compose', '--env-file', '.env.example', 'config', '--format', 'json'], {
    cwd: root,
    encoding: 'utf8',
  });
  return JSON.parse(out);
}

function envExampleKeys() {
  return new Set(
    read('.env.example')
      .split('\n')
      .map((l) => l.trim())
      .filter((l) => l && !l.startsWith('#'))
      .map((l) => l.split('=')[0]),
  );
}

test('layout matches the design doc', () => {
  for (const dir of ['api', 'web', 'openapi', 'deploy']) {
    assert.ok(existsSync(join(root, dir)) && statSync(join(root, dir)).isDirectory(), `${dir}/ is missing`);
  }
  for (const file of ['openapi/openapi.yaml', 'docker-compose.yml', 'Makefile', '.env.example', 'README.md']) {
    assert.ok(existsSync(join(root, file)), `${file} is missing`);
  }
  assert.match(read('openapi/openapi.yaml'), /^openapi: 3\.1\.\d+$/m, 'openapi.yaml must be an OpenAPI 3.1 document');
});

test('compose defines PostgreSQL 16, MinIO and Mailpit with healthchecks', () => {
  const { services } = composeConfig();
  assert.match(services.postgres?.image ?? '', /^postgres:16[.-]/, 'postgres must run PostgreSQL 16');
  assert.match(services.minio?.image ?? '', /minio/, 'minio service is missing');
  assert.match(services.mailpit?.image ?? '', /^axllent\/mailpit:/, 'mailpit service is missing');
  for (const name of ['postgres', 'minio', 'mailpit']) {
    assert.ok(services[name].healthcheck?.test, `${name} needs a healthcheck so make dev can wait for it`);
    assert.ok(!/:latest$/.test(services[name].image), `${name} image must be pinned, not :latest`);
  }
  assert.equal(services['minio-init']?.depends_on?.minio?.condition, 'service_healthy', 'bucket job must wait for MinIO');
});

test('compose publishes the documented ports', () => {
  const { services } = composeConfig();
  const published = (svc) => services[svc].ports.map((p) => `${p.published}:${p.target}`);
  assert.deepEqual(published('postgres'), ['5432:5432']);
  assert.deepEqual(published('minio').sort(), ['9000:9000', '9001:9001']);
  assert.deepEqual(published('mailpit').sort(), ['1025:1025', '8025:8025']);
});

test('.env.example lists every variable docker-compose.yml uses', () => {
  const keys = envExampleKeys();
  const used = [...read('docker-compose.yml').matchAll(/(?<!\$)\$\{([A-Z0-9_]+)/g)].map((m) => m[1]);
  assert.ok(used.length > 0);
  const missing = [...new Set(used)].filter((k) => !keys.has(k));
  assert.deepEqual(missing, [], `missing from .env.example: ${missing.join(', ')}`);
  for (const k of ['DATABASE_URL', 'S3_ENDPOINT', 'S3_BUCKET', 'S3_ACCESS_KEY', 'S3_SECRET_KEY', 'SMTP_HOST', 'SMTP_PORT']) {
    assert.ok(keys.has(k), `${k} missing from .env.example`);
  }
});

test('.env is git-ignored', () => {
  assert.match(read('.gitignore'), /^\.env$/m);
});

test('Makefile has dev, test, lint and gen, and make dev waits for a healthy stack', () => {
  // `make -n <target>` (dry run) fails with "No rule to make target" if the target is missing.
  for (const t of ['dev', 'test', 'lint', 'gen']) {
    assert.doesNotThrow(() => execFileSync('make', ['-n', t], { cwd: root, stdio: 'pipe' }), `make ${t} is missing`);
  }
  const dryRun = execFileSync('make', ['-n', 'dev'], { cwd: root, encoding: 'utf8' });
  assert.match(dryRun, /docker compose up -d --wait postgres minio mailpit/);
  assert.match(dryRun, /docker compose run --rm minio-init/);
});
