// Minimal AWS Signature V4 client for `make dev-check`: just enough to ask S3/MinIO whether a bucket
// exists using real credentials. An anonymous request is not enough because MinIO answers 403 to
// anonymous requests whether or not the bucket exists. No dependencies, so the check runs with plain node.
import { createHash, createHmac } from 'node:crypto';

const sha256 = (data) => createHash('sha256').update(data).digest('hex');
const hmac = (key, data) => createHmac('sha256', key).update(data).digest();

// RFC 3986 encoding as SigV4 requires (encodeURIComponent leaves !'()* alone).
const uriEncode = (s) => encodeURIComponent(s).replace(/[!'()*]/g, (c) => `%${c.charCodeAt(0).toString(16).toUpperCase()}`);

// Returns the headers to send, including Authorization, for a SigV4-signed request.
// `headers` must already contain every header to sign except host and x-amz-date, which are added here.
export function signV4({ method, url, headers = {}, payloadHash = sha256(''), region, service, accessKey, secretKey, date = new Date() }) {
  const u = new URL(url);
  const amzDate = date.toISOString().replace(/[-:]/g, '').replace(/\.\d{3}/, '');
  const day = amzDate.slice(0, 8);

  const all = { ...headers, host: u.host, 'x-amz-date': amzDate };
  const names = Object.keys(all).map((k) => k.toLowerCase()).sort();
  const lower = Object.fromEntries(Object.entries(all).map(([k, v]) => [k.toLowerCase(), String(v).trim().replace(/\s+/g, ' ')]));
  const canonicalHeaders = names.map((k) => `${k}:${lower[k]}\n`).join('');
  const signedHeaders = names.join(';');
  const canonicalQuery = [...u.searchParams]
    .map(([k, v]) => [uriEncode(k), uriEncode(v)])
    .sort(([a, x], [b, y]) => (a === b ? (x < y ? -1 : 1) : a < b ? -1 : 1))
    .map(([k, v]) => `${k}=${v}`)
    .join('&');
  const canonicalPath = u.pathname.split('/').map((seg) => uriEncode(decodeURIComponent(seg))).join('/') || '/';

  const canonicalRequest = [method, canonicalPath, canonicalQuery, canonicalHeaders, signedHeaders, payloadHash].join('\n');
  const scope = `${day}/${region}/${service}/aws4_request`;
  const stringToSign = ['AWS4-HMAC-SHA256', amzDate, scope, sha256(canonicalRequest)].join('\n');
  const key = hmac(hmac(hmac(hmac(`AWS4${secretKey}`, day), region), service), 'aws4_request');
  const signature = createHmac('sha256', key).update(stringToSign).digest('hex');

  return {
    ...all,
    authorization: `AWS4-HMAC-SHA256 Credential=${accessKey}/${scope}, SignedHeaders=${signedHeaders}, Signature=${signature}`,
  };
}

// Resolves when `bucket` exists and the credentials can read it; rejects with a message saying what is wrong otherwise.
export async function checkBucket({ endpoint, bucket, region, accessKey, secretKey, timeoutMs = 3000 }) {
  if (!bucket) throw new Error('S3_BUCKET is empty');
  if (!accessKey || !secretKey) throw new Error('S3_ACCESS_KEY and S3_SECRET_KEY must be set to check the bucket');
  const url = `${endpoint.replace(/\/+$/, '')}/${uriEncode(bucket)}`;
  const payloadHash = sha256('');
  const headers = signV4({
    method: 'HEAD',
    url,
    headers: { 'x-amz-content-sha256': payloadHash },
    payloadHash,
    region,
    service: 's3',
    accessKey,
    secretKey,
  });
  delete headers.host; // fetch sets it from the URL
  const res = await fetch(url, { method: 'HEAD', headers, signal: AbortSignal.timeout(timeoutMs) });
  switch (res.status) {
    case 200:
      return;
    case 404:
      throw new Error(`bucket "${bucket}" does not exist at ${endpoint} (run \`make dev\` to create it, or fix S3_BUCKET in .env)`);
    case 301:
    case 400:
      throw new Error(`bucket "${bucket}" is not usable at ${endpoint} (HTTP ${res.status}; check S3_REGION and S3_BUCKET)`);
    case 403:
      throw new Error(`access to bucket "${bucket}" denied (HTTP 403; check S3_ACCESS_KEY and S3_SECRET_KEY in .env)`);
    default:
      throw new Error(`unexpected HTTP ${res.status} for bucket "${bucket}" at ${endpoint}`);
  }
}
