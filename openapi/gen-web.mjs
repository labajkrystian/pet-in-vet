// Generates the Angular API client in web/src/app/api from openapi.yaml (`npm run gen`, called by `make gen`).
//
// The output folder is wiped first so that removed schemas and endpoints disappear from the client, and the
// generator's packaging files (README, git_push.sh, metadata) are dropped: the client is part of the app, not a package.
import { execFileSync } from 'node:child_process';
import { rmSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const out = join(here, '..', 'web', 'src', 'app', 'api');
const packagingFiles = ['.gitignore', '.openapi-generator-ignore', '.openapi-generator', 'git_push.sh', 'README.md'];

rmSync(out, { recursive: true, force: true });
execFileSync(join(here, 'node_modules', '.bin', 'openapi-generator-cli'), ['generate', '--generator-key', 'web'], {
  cwd: here,
  stdio: ['ignore', 'ignore', 'inherit'],
});
for (const f of packagingFiles) rmSync(join(out, f), { recursive: true, force: true });
console.log(`generated ${out}`);
