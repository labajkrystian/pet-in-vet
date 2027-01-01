// Tests for the PostgreSQL part of `make dev-check` (INF-06): a wrong version or a failing psql must fail
// the target. Runs the real Makefile in a temp copy of the repo with a stub in place of `docker compose`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { cpSync, mkdtempSync, mkdirSync, rmSync, writeFileSync, chmodSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..', '..');

// `psql` is replaced by a stub that prints `output` and exits with `code`.
// The stack checks are covered elsewhere; by default they pass so only the Postgres check decides.
function devCheck(t, { output, code, stack = "console.log('ok    stack');\n" }) {
  const dir = mkdtempSync(join(tmpdir(), 'dev-check-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  cpSync(join(root, 'Makefile'), join(dir, 'Makefile'));
  cpSync(join(root, '.env.example'), join(dir, '.env'));
  mkdirSync(join(dir, 'scripts', 'dev'), { recursive: true });
  writeFileSync(join(dir, 'scripts', 'dev', 'check-stack.mjs'), stack);
  const stub = join(dir, 'compose-stub');
  writeFileSync(stub, `#!/bin/sh\nprintf '%s\\n' '${output}'\nexit ${code}\n`);
  chmodSync(stub, 0o755);
  const r = spawnSync('make', ['--no-print-directory', 'dev-check', `COMPOSE=${stub}`], { cwd: dir, encoding: 'utf8' });
  return { status: r.status, out: r.stdout + r.stderr };
}

test('dev-check passes on PostgreSQL 16', (t) => {
  const r = devCheck(t, { output: '16.16', code: 0 });
  assert.equal(r.status, 0, r.out);
  assert.match(r.out, /ok    PostgreSQL 16 answers queries \(16\.16\)/);
});

test('dev-check fails when PostgreSQL is not version 16', (t) => {
  const r = devCheck(t, { output: '15.8', code: 0 });
  assert.notEqual(r.status, 0, r.out);
  assert.match(r.out, /FAIL  PostgreSQL 16 answers queries: server reports version '15\.8', expected 16\.x/);
});

test('dev-check fails when psql fails', (t) => {
  const r = devCheck(t, { output: 'psql: error: connection refused', code: 2 });
  assert.notEqual(r.status, 0, r.out);
  assert.match(r.out, /FAIL  PostgreSQL 16 answers queries: psql failed/);
});

test('dev-check fails when Postgres is fine but a stack check fails', (t) => {
  const r = devCheck(t, { output: '16.16', code: 0, stack: "console.log('FAIL  stack'); process.exit(1);\n" });
  assert.notEqual(r.status, 0, r.out);
  assert.match(r.out, /ok    PostgreSQL 16/);
});
