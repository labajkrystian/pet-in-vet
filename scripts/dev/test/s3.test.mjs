// Tests for the `make dev-check` bucket check (INF-06): it must sign the request with the S3 credentials
// and fail when the bucket does not exist, instead of trusting MinIO's 403 to anonymous requests.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import http from 'node:http';
import { spawn } from 'node:child_process';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { signV4, checkBucket } from '../s3.mjs';

const checkStack = join(dirname(fileURLToPath(import.meta.url)), '..', 'check-stack.mjs');

const ACCESS = 'test-access';
const SECRET = 'test-secret';
const REGION = 'us-east-1';

test('signV4 matches the AWS SigV4 test suite', () => {
  // get-vanilla and get-vanilla-query-order-key-case from the AWS Signature Version 4 test suite.
  const creds = {
    region: 'us-east-1',
    service: 'service',
    accessKey: 'AKIDEXAMPLE',
    secretKey: 'wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY',
    date: new Date('2015-08-30T12:36:00Z'),
  };
  const sig = (url) => signV4({ method: 'GET', url, ...creds }).authorization;
  assert.equal(
    sig('https://example.amazonaws.com/'),
    'AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, SignedHeaders=host;x-amz-date, ' +
      'Signature=5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31',
  );
  assert.match(
    sig('https://example.amazonaws.com/?Param2=value2&Param1=value1'),
    /Signature=b97d918cfa904a5beff61c982a1b6f458b799221646efd99d3219ec94cdf2500$/,
  );
});

// A fake S3 that behaves like MinIO for HEAD bucket: 403 to anonymous or badly signed requests
// (whether or not the bucket exists), 404 for a missing bucket, 200 for an existing one.
async function fakeS3(buckets) {
  const requests = [];
  const server = http.createServer((req, res) => {
    requests.push({ method: req.method, url: req.url, headers: req.headers });
    const auth = req.headers.authorization ?? '';
    const date = req.headers['x-amz-date'];
    let signed = false;
    if (auth.startsWith(`AWS4-HMAC-SHA256 Credential=${ACCESS}/`) && date) {
      const names = /SignedHeaders=([^,]+)/.exec(auth)[1].split(';');
      const headers = Object.fromEntries(names.filter((n) => n !== 'host' && n !== 'x-amz-date').map((n) => [n, req.headers[n]]));
      const iso = date.replace(/^(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)(\d\d)Z$/, '$1-$2-$3T$4:$5:$6Z');
      const expected = signV4({
        method: req.method,
        url: `http://${req.headers.host}${req.url}`,
        headers,
        payloadHash: req.headers['x-amz-content-sha256'],
        region: REGION,
        service: 's3',
        accessKey: ACCESS,
        secretKey: SECRET,
        date: new Date(iso),
      }).authorization;
      signed = expected === auth;
    }
    if (!signed) res.writeHead(403);
    else res.writeHead(buckets.includes(decodeURIComponent(req.url.slice(1))) ? 200 : 404);
    res.end();
  });
  await new Promise((r) => server.listen(0, '127.0.0.1', r));
  const { port } = server.address();
  return { endpoint: `http://127.0.0.1:${port}`, port, requests, close: () => new Promise((r) => server.close(r)) };
}

const opts = (endpoint, bucket, extra = {}) => ({ endpoint, bucket, region: REGION, accessKey: ACCESS, secretKey: SECRET, ...extra });

test('checkBucket passes for an existing bucket and sends a signed HEAD', async (t) => {
  const s3 = await fakeS3(['petinvet-documents']);
  t.after(s3.close);
  await checkBucket(opts(s3.endpoint, 'petinvet-documents'));
  assert.equal(s3.requests.length, 1);
  assert.equal(s3.requests[0].method, 'HEAD');
  assert.equal(s3.requests[0].url, '/petinvet-documents');
  assert.match(s3.requests[0].headers.authorization, /^AWS4-HMAC-SHA256 Credential=test-access\/\d{8}\/us-east-1\/s3\/aws4_request/);
});

test('checkBucket fails with a clear message when the bucket does not exist', async (t) => {
  const s3 = await fakeS3(['petinvet-documents']);
  t.after(s3.close);
  await assert.rejects(checkBucket(opts(s3.endpoint, 'no-such-bucket')), /bucket "no-such-bucket" does not exist.*S3_BUCKET/);
});

test('checkBucket fails on wrong credentials instead of treating 403 as success', async (t) => {
  const s3 = await fakeS3(['petinvet-documents']);
  t.after(s3.close);
  await assert.rejects(
    checkBucket(opts(s3.endpoint, 'petinvet-documents', { secretKey: 'wrong' })),
    /denied \(HTTP 403; check S3_ACCESS_KEY and S3_SECRET_KEY/,
  );
});

test('checkBucket fails when credentials are missing', async () => {
  await assert.rejects(checkBucket(opts('http://127.0.0.1:1', 'b', { accessKey: '' })), /S3_ACCESS_KEY and S3_SECRET_KEY must be set/);
});

test('check-stack.mjs reports a missing bucket and exits non-zero', async (t) => {
  const s3 = await fakeS3(['petinvet-documents']);
  t.after(s3.close);
  // Async spawn, not execFileSync: a blocked event loop would stop the fake server from answering.
  const runAsync = (bucket) =>
    new Promise((resolve) => {
      const child = spawn('node', [checkStack], {
        env: { ...process.env, S3_ENDPOINT: s3.endpoint, S3_BUCKET: bucket, S3_REGION: REGION, S3_ACCESS_KEY: ACCESS, S3_SECRET_KEY: SECRET },
      });
      let stdout = '';
      child.stdout.on('data', (d) => (stdout += d));
      child.on('close', (code) => resolve({ code, stdout }));
    });

  const missing = await runAsync('no-such-bucket');
  assert.notEqual(missing.code, 0);
  assert.match(missing.stdout, /FAIL  MinIO bucket "no-such-bucket" exists: bucket "no-such-bucket" does not exist/);

  const present = await runAsync('petinvet-documents');
  assert.match(present.stdout, /ok    MinIO bucket "petinvet-documents" exists/);
});
