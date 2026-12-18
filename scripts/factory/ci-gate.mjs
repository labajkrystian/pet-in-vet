#!/usr/bin/env node
// Waits for the PR's CI checks on <sha> and folds any failure into the reviewer's verdict,
// so a PR is never approved while CI is red.
//
//   node scripts/factory/ci-gate.mjs <repo> <sha> <verdict.json> [--timeout-min 25]
//
// Ignores factory-review's own jobs ("review", "fix"). Needs GH_TOKEN with checks/actions read.
import fs from 'node:fs';
import { execFileSync } from 'node:child_process';

const [repo, sha, verdictFile] = process.argv.slice(2);
const ti = process.argv.indexOf('--timeout-min');
const timeoutMs = (ti > -1 ? Number(process.argv[ti + 1]) : 25) * 60_000;
const OWN = new Set(['review', 'fix']);
const gh = (...args) => execFileSync('gh', args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

export function summarize(runs) {
  const relevant = runs.filter((r) => !OWN.has(r.name));
  const pending = relevant.filter((r) => r.status !== 'completed');
  const failed = relevant.filter((r) => r.status === 'completed' && !['success', 'skipped', 'neutral'].includes(r.conclusion));
  return { relevant, pending, failed };
}

async function main() {
  const start = Date.now();
  let s;
  for (;;) {
    const runs = JSON.parse(gh('api', `repos/${repo}/commits/${sha}/check-runs?per_page=100`)).check_runs;
    s = summarize(runs);
    console.log(`CI: ${s.relevant.length} checks, ${s.pending.length} pending, ${s.failed.length} failed`);
    if (s.pending.length === 0 && (s.relevant.length > 0 || Date.now() - start > 120_000)) break;
    if (Date.now() - start > timeoutMs) {
      s.failed.push(...s.pending.map((r) => ({ ...r, conclusion: 'timed_out' })));
      break;
    }
    await sleep(20_000);
  }
  if (s.failed.length === 0) return console.log('CI is green');

  const v = JSON.parse(fs.readFileSync(verdictFile, 'utf8'));
  const issues = s.failed.map((r) => {
    let log = '';
    const m = (r.details_url || '').match(/actions\/runs\/(\d+)\/job\/(\d+)/);
    if (m) {
      try {
        log = gh('run', 'view', m[1], '-R', repo, '--job', m[2], '--log-failed').split('\n').slice(-60).join('\n');
      } catch { /* log not available */ }
    }
    return {
      file: `CI check "${r.name}"`,
      line: null,
      problem: `The CI check "${r.name}" ${r.conclusion === 'timed_out' ? 'did not finish in time' : 'failed'}.`,
      fix: `Reproduce it locally (see the CI workflow for the exact commands), fix the cause and commit.${log ? `\nLast lines of the failed log:\n${log}` : ''}`,
    };
  });
  const wasApprove = v.verdict === 'APPROVE';
  v.verdict = 'REQUEST_CHANGES';
  v.issues = [...issues, ...(v.issues ?? [])];
  v.summary = `CI is red (${s.failed.map((r) => r.name).join(', ')}).${wasApprove ? ' The code review itself found no other problems.' : ''} ${v.summary ?? ''}`.trim();
  fs.writeFileSync(verdictFile, JSON.stringify(v, null, 2));
  console.log(`CI failed: ${s.failed.map((r) => r.name).join(', ')}. Verdict changed to REQUEST_CHANGES.`);
  if (wasApprove) fs.writeFileSync(`${verdictFile}.ci-override`, '1');
}

if (import.meta.url === `file://${process.argv[1]}`) {
  main().catch((e) => {
    console.error(e.message);
    process.exit(1);
  });
}
