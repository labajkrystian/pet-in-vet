// Checks the API image built from api/Dockerfile: under 40 MB, runs as a non-root user,
// and the binaries can be picked at run time (`server` by default).
// Usage: node scripts/dev/check-image.mjs [image]   (default petinvet-api:local)
import { execFileSync } from 'node:child_process';

export const MAX_BYTES = 40 * 1000 * 1000;

export function inspectImage(image) {
  const out = execFileSync('docker', ['image', 'inspect', image, '--format', '{{json .}}'], { encoding: 'utf8' });
  const info = JSON.parse(out);
  // With the containerd image store, inspect's .Size is the compressed size. `docker image ls` reports the
  // unpacked size on disk; use whichever is larger so the check never under-reports.
  const ls = JSON.parse(execFileSync('docker', ['image', 'ls', image, '--format', '{{json .}}'], { encoding: 'utf8' }).split('\n')[0]);
  return {
    size: Math.max(info.Size, parseSize(ls.Size)),
    user: info.Config.User ?? '',
    cmd: info.Config.Cmd ?? [],
    entrypoint: info.Config.Entrypoint ?? [],
  };
}

// Parses Docker's human sizes ("18.8MB", "512kB", "1.2GB", decimal units) into bytes. Unknown input gives NaN.
export function parseSize(s) {
  const m = /^([\d.]+)\s*(B|kB|KB|MB|GB|TB)$/.exec(String(s).trim());
  if (!m) return NaN;
  const mult = { B: 1, kB: 1e3, KB: 1e3, MB: 1e6, GB: 1e9, TB: 1e12 }[m[2]];
  return Number(m[1]) * mult;
}

// Returns a list of problems; empty means the image is fine.
export function problems({ size, user, cmd, entrypoint }) {
  const errs = [];
  if (!(size > 0 && size < MAX_BYTES)) errs.push(`image is ${size} bytes, must be under ${MAX_BYTES}`);
  const uid = user.split(':')[0];
  if (uid === '' || uid === '0' || uid === 'root') errs.push(`image runs as "${user || 'root'}", must be non-root`);
  if (entrypoint.length > 0) errs.push(`ENTRYPOINT ${JSON.stringify(entrypoint)} stops choosing the command at run time`);
  if (JSON.stringify(cmd) !== '["server"]') errs.push(`default command is ${JSON.stringify(cmd)}, want ["server"]`);
  return errs;
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const image = process.argv[2] ?? 'petinvet-api:local';
  const info = inspectImage(image);
  const errs = problems(info);
  if (errs.length > 0) {
    for (const e of errs) console.error(`fail  ${e}`);
    process.exit(1);
  }
  console.log(`ok    ${image}: ${(info.size / 1e6).toFixed(1)} MB, user ${info.user}, command ${info.cmd.join(' ')}`);
}
