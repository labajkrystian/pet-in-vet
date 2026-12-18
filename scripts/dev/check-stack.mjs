// Checks that the local stack started by `make dev` is reachable from the host.
// Run with `make dev-check`. Reads ports and bucket name from the environment (the Makefile loads .env).
import net from 'node:net';
import { checkBucket } from './s3.mjs';

const env = (k, d) => process.env[k] || d;
const pgPort = Number(env('POSTGRES_PORT', 5432));
const minio = `http://localhost:${env('MINIO_API_PORT', 9000)}`;
const minioConsole = `http://localhost:${env('MINIO_CONSOLE_PORT', 9001)}`;
const smtpPort = Number(env('MAILPIT_SMTP_PORT', 1025));
const mailpit = `http://localhost:${env('MAILPIT_UI_PORT', 8025)}`;
const bucket = env('S3_BUCKET', 'petinvet-documents');
const s3 = {
  endpoint: env('S3_ENDPOINT', minio),
  bucket,
  region: env('S3_REGION', 'us-east-1'),
  accessKey: env('S3_ACCESS_KEY', process.env.MINIO_ROOT_USER),
  secretKey: env('S3_SECRET_KEY', process.env.MINIO_ROOT_PASSWORD),
};

// Opens a TCP connection and resolves with the first bytes the server sends (or '' for silent servers).
function tcp(port, { expectGreeting = false } = {}) {
  return new Promise((resolve, reject) => {
    const sock = net.connect({ host: '127.0.0.1', port });
    const done = (fn, v) => { sock.destroy(); fn(v); };
    sock.setTimeout(3000, () => done(expectGreeting ? reject : resolve, expectGreeting ? new Error('no greeting') : ''));
    sock.on('connect', () => { if (!expectGreeting) done(resolve, ''); });
    sock.on('data', (d) => done(resolve, d.toString()));
    sock.on('error', (e) => done(reject, e));
  });
}

async function status(url, method = 'GET') {
  const res = await fetch(url, { method, signal: AbortSignal.timeout(3000) });
  return res.status;
}

const checks = [
  ['PostgreSQL accepts connections', async () => { await tcp(pgPort); }],
  ['MinIO is live', async () => { if ((await status(`${minio}/minio/health/live`)) !== 200) throw new Error('not live'); }],
  // Signed HEAD with the API's S3 credentials: an anonymous request gets 403 whether or not the bucket exists.
  [`MinIO bucket "${bucket}" exists`, () => checkBucket(s3)],
  ['MinIO console responds', async () => { if ((await status(minioConsole)) >= 500) throw new Error('console error'); }],
  ['Mailpit SMTP greets', async () => {
    const greeting = await tcp(smtpPort, { expectGreeting: true });
    if (!greeting.startsWith('220')) throw new Error(`unexpected greeting: ${greeting.trim()}`);
  }],
  ['Mailpit UI is ready', async () => { if ((await status(`${mailpit}/readyz`)) !== 200) throw new Error('not ready'); }],
];

let failed = 0;
for (const [name, check] of checks) {
  try {
    await check();
    console.log(`ok    ${name}`);
  } catch (e) {
    failed++;
    console.log(`FAIL  ${name}: ${e.message}`);
  }
}
process.exit(failed ? 1 : 0);
