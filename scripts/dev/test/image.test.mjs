// Repo-level checks for OPS-01: the API/worker container image and the compose app profile.
// Run with `make test` (node --test scripts/dev/test/). Needs Docker with the Compose plugin.
// CI's docker job builds the real image and runs scripts/dev/check-image.mjs and check-app.mjs against it.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { MAX_BYTES, parseSize, problems } from '../check-image.mjs';

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..', '..');
const read = (p) => readFileSync(join(root, p), 'utf8');
const dockerfile = read('api/Dockerfile');

function composeConfig(...args) {
  const out = execFileSync('docker', ['compose', '--env-file', '.env.example', ...args, 'config', '--format', 'json'], {
    cwd: root,
    encoding: 'utf8',
  });
  return JSON.parse(out);
}

test('Dockerfile is multi-stage: Go build stage, distroless static nonroot runtime', () => {
  const froms = [...dockerfile.matchAll(/^FROM (\S+)(?: AS (\S+))?$/gm)];
  assert.equal(froms.length, 2, 'want exactly a build stage and a runtime stage');
  assert.match(froms[0][1], /^golang:\d+\.\d+/);
  assert.equal(froms[0][2], 'build');
  assert.match(froms[1][1], /^gcr\.io\/distroless\/static[^\s]*:nonroot$/);
  assert.match(dockerfile, /CGO_ENABLED=0 .*go build .*\.\/cmd\/\.\.\./, 'must build static binaries for every cmd/');
  assert.match(dockerfile, /^COPY --from=build /m);
});

test('Dockerfile runs as non-root and lets the command be chosen at run time', () => {
  const users = [...dockerfile.matchAll(/^USER (\S+)$/gm)].map((m) => m[1]);
  assert.ok(users.length > 0, 'runtime stage needs a USER');
  assert.doesNotMatch(users.at(-1), /^(0|root)(:|$)/);
  assert.doesNotMatch(dockerfile, /^ENTRYPOINT/m, 'an ENTRYPOINT would pin the server binary');
  assert.match(dockerfile, /^CMD \["server"\]$/m);
});

test('Dockerfile bakes in no configuration or secrets', () => {
  assert.doesNotMatch(dockerfile, /^(ENV|ARG) /m, 'config comes from env vars at run time only');
  const ignore = read('api/.dockerignore');
  assert.match(ignore, /^\.env$/m);
});

test('check-image flags big, root or entrypoint-pinned images', () => {
  const good = { size: 10e6, user: '65532:65532', cmd: ['server'], entrypoint: [] };
  assert.deepEqual(problems(good), []);
  assert.equal(problems({ ...good, size: MAX_BYTES }).length, 1);
  assert.equal(problems({ ...good, user: '' }).length, 1);
  assert.equal(problems({ ...good, user: 'root' }).length, 1);
  assert.equal(problems({ ...good, user: '0:0' }).length, 1);
  assert.equal(problems({ ...good, entrypoint: ['/usr/local/bin/server'] }).length, 1);
});

test('check-image parses docker sizes and fails on unknown ones', () => {
  assert.equal(parseSize('18.8MB'), 18.8e6);
  assert.equal(parseSize('512kB'), 512e3);
  assert.equal(parseSize('1.2GB'), 1.2e9);
  assert.ok(Number.isNaN(parseSize('N/A')));
  assert.equal(problems({ size: NaN, user: '65532', cmd: ['server'], entrypoint: [] }).length, 1);
});

test('api service runs only with the app profile, against the compose services', () => {
  assert.equal(composeConfig().services.api, undefined, 'make dev must not start the api');
  const api = composeConfig('--profile', 'app').services.api;
  assert.ok(api, 'api service missing from the app profile');
  assert.deepEqual(api.profiles, ['app']);
  assert.equal(api.build.context, join(root, 'api'));
  assert.deepEqual(api.command, ['server']);
  assert.deepEqual(api.ports.map((p) => `${p.published}:${p.target}`), ['8080:8080']);
  assert.match(api.environment.DATABASE_URL, /^postgres:\/\/[^@]+@postgres:5432\//);
  assert.equal(api.depends_on.postgres.condition, 'service_healthy');
});

test('make dev-down also stops the app profile', () => {
  const dryRun = execFileSync('make', ['-n', 'dev-down'], { cwd: root, encoding: 'utf8' });
  assert.match(dryRun, /docker compose --profile app down/);
});

test('container lesson exists', () => {
  const lesson = 'docs/devops/00-containers.md';
  assert.ok(existsSync(join(root, lesson)), `${lesson} is missing`);
  const text = read(lesson);
  for (const line of dockerfile.split('\n').filter((l) => /^(FROM|WORKDIR|COPY|RUN|USER|EXPOSE|CMD)\b/.test(l))) {
    const keyword = line.split(' ')[0];
    assert.ok(text.includes(keyword), `lesson does not explain ${keyword}`);
  }
  assert.match(text, /^## .*Exercise/im);
});
