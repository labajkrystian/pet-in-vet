#!/usr/bin/env node
// Factory command line. Used by the GitHub workflows and by scripts/factory/local.sh.
//
//   node scripts/factory/factory.mjs dispatch [--dry-run]
//   node scripts/factory/factory.mjs prompt <TASK-ID> <builder|reviewer|fixer|resolver> [--issues <file>] [--context <file>]
//   node scripts/factory/factory.mjs info <TASK-ID>              (prints JSON incl. branch)
//   node scripts/factory/factory.mjs in-review <TASK-ID> <PR-URL> [--notes-file <file>]
//   node scripts/factory/factory.mjs done <TASK-ID>
//   node scripts/factory/factory.mjs fail <TASK-ID> <reason>
//   node scripts/factory/factory.mjs block <TASK-ID> <reason>   (Ready + Hold: needs a human)
//   node scripts/factory/factory.mjs note <TASK-ID> <text>
//   node scripts/factory/factory.mjs id-from-branch <branch>
//
// Env: NOTION_TOKEN (required), GITHUB_TOKEN + GITHUB_REPOSITORY (dispatch, to see merged PRs),
//      GITHUB_OUTPUT (set in Actions), GITHUB_RUN_URL (optional, added to notes).

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createClient, toTask, set, merge, idFilter } from './notion.mjs';
import { plan, branchFor, idFromBranch } from './plan.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const config = JSON.parse(fs.readFileSync(path.join(root, '.factory/config.json'), 'utf8'));
const ds = config.notion.dataSourceId;

const [cmd, ...args] = process.argv.slice(2);
const flag = (name) => {
  const i = args.indexOf(name);
  return i === -1 ? undefined : args[i + 1] ?? true;
};

const notion = () => createClient({ token: process.env.NOTION_TOKEN, apiVersion: config.notion.apiVersion });
const runUrl = process.env.GITHUB_RUN_URL ? ` (run: ${process.env.GITHUB_RUN_URL})` : '';

async function getTask(id) {
  const pages = await notion().queryAll(ds, idFilter(id));
  if (pages.length !== 1) throw new Error(`Expected one task with ID ${id}, found ${pages.length}`);
  return toTask(pages[0]);
}

function output(name, value) {
  const file = process.env.GITHUB_OUTPUT;
  const v = typeof value === 'string' ? value : JSON.stringify(value);
  if (!file) return;
  const delim = `EOF_${Math.random().toString(36).slice(2)}`;
  fs.appendFileSync(file, `${name}<<${delim}\n${v}\n${delim}\n`);
}

async function mergedPrUrls(tasks) {
  const token = process.env.GITHUB_TOKEN;
  const repo = process.env.GITHUB_REPOSITORY;
  const merged = new Set();
  if (!token || !repo) return merged;
  for (const t of tasks.filter((t) => t.status === 'In review' && t.pr)) {
    const m = t.pr.match(/github\.com\/([^/]+\/[^/]+)\/pull\/(\d+)/);
    if (!m || m[1] !== repo) continue;
    const res = await fetch(`https://api.github.com/repos/${m[1]}/pulls/${m[2]}`, {
      headers: { Authorization: `Bearer ${token}`, Accept: 'application/vnd.github+json' },
    });
    if (res.ok && (await res.json()).merged) merged.add(t.pr);
  }
  return merged;
}

async function dispatch() {
  const dry = args.includes('--dry-run');
  const client = notion();
  const tasks = (await client.queryAll(ds)).map(toTask).filter((t) => t.id);
  const result = plan(tasks, config, { mergedPrs: await mergedPrUrls(tasks) });

  for (const u of result.updates) {
    const props = merge(u.status ? set.status(u.status) : {}, u.notes !== undefined ? set.notes(u.notes) : {});
    console.log(`${u.task.id}: ${u.task.status} -> ${u.status ?? u.task.status}${u.notes ? ` (${u.notes})` : ''}`);
    if (!dry) await client.updatePage(u.task.pageId, props);
  }
  for (const p of result.picks) {
    console.log(`${p.id}: Ready -> In progress, agent ${p.agent}, attempt ${p.attempt}`);
    if (!dry)
      await client.updatePage(
        p.pageId,
        merge(set.status('In progress'), set.agent(p.agent), set.attempts(p.attempt), set.notes(`Started${runUrl}`)),
      );
  }
  console.log(`In progress: ${result.inFlight}, free slots: ${result.slots}, started: ${result.picks.length}`);
  output('tasks', result.picks.map((p) => p.id));
  output('count', String(result.picks.length));
}

function render(template, vars) {
  return template.replace(/\{\{(\w+)\}\}/g, (_, k) => vars[k] ?? '');
}

async function prompt() {
  const [id, kind] = args;
  if (!['builder', 'reviewer', 'fixer', 'resolver'].includes(kind)) throw new Error('kind must be builder, reviewer, fixer or resolver');
  const t = await getTask(id);
  const area = config.areas[t.area];
  const read = (p) => (p && fs.existsSync(path.join(root, p)) ? fs.readFileSync(path.join(root, p), 'utf8') : '');
  const issuesFile = flag('--issues');
  const contextFile = flag('--context');
  const tpl = read(`.factory/prompts/${kind}.md`);
  process.stdout.write(
    render(tpl, {
      ID: t.id,
      TITLE: t.title,
      AREA: t.area,
      SIZE: t.size,
      MILESTONE: t.milestone,
      DEPENDS: t.dependsOn.join(', ') || 'none',
      DESCRIPTION: t.description,
      ACCEPTANCE: t.acceptance,
      NOTION_URL: t.url,
      DESIGN_DOC: config.designDocUrl,
      AREA_GUIDE: read(area?.guide),
      BRANCH: branchFor(t, config.branchPrefix),
      ATTEMPT: String(t.attempts || 1),
      REVIEW_ISSUES: issuesFile ? fs.readFileSync(issuesFile, 'utf8') : '',
      CONTEXT: contextFile ? fs.readFileSync(contextFile, 'utf8') : '',
    }),
  );
}

async function info() {
  const t = await getTask(args[0]);
  const out = { ...t, branch: branchFor(t, config.branchPrefix), agentName: config.areas[t.area]?.agent ?? 'builder' };
  console.log(JSON.stringify(out, null, 2));
  for (const k of ['id', 'title', 'area', 'size', 'branch', 'url', 'pageId', 'attempts']) output(k, String(out[k]));
}

async function inReview() {
  const [id, prUrl] = args;
  const t = await getTask(id);
  const notesFile = flag('--notes-file');
  const notes = notesFile && fs.existsSync(notesFile) ? fs.readFileSync(notesFile, 'utf8') : 'PR opened.';
  await notion().updatePage(t.pageId, merge(set.status('In review'), set.pr(prUrl), set.notes(notes)));
  console.log(`${id}: In review, ${prUrl}`);
}

async function done() {
  const t = await getTask(args[0]);
  await notion().updatePage(t.pageId, merge(set.status('Done'), set.notes('PR merged.')));
  console.log(`${t.id}: Done`);
}

async function fail() {
  const [id, ...reason] = args;
  const t = await getTask(id);
  const outOfAttempts = t.attempts >= config.maxAttempts;
  const msg = `${reason.join(' ')}${runUrl}${outOfAttempts ? ` Held after ${t.attempts} attempts: needs a human.` : ''}`;
  await notion().updatePage(t.pageId, merge(set.status('Ready'), set.notes(msg), outOfAttempts ? set.hold(true) : {}));
  console.log(`${id}: back to Ready. ${msg}`);
}

async function block() {
  const [id, ...reason] = args;
  const t = await getTask(id);
  const msg = `Blocked: ${reason.join(' ')}${runUrl}`;
  await notion().updatePage(t.pageId, merge(set.status('Ready'), set.hold(true), set.notes(msg)));
  console.log(`${id}: held. ${msg}`);
}

function idFromBranchCmd() {
  const id = idFromBranch(args[0] ?? '', config.branchPrefix);
  if (!id) throw new Error(`Branch ${args[0]} is not a factory branch`);
  console.log(id);
  output('id', id);
}

async function note() {
  const [id, ...text] = args;
  const t = await getTask(id);
  await notion().updatePage(t.pageId, set.notes(text.join(' ')));
}

const commands = { dispatch, prompt, info, 'in-review': inReview, done, fail, block, note, 'id-from-branch': idFromBranchCmd };
if (!commands[cmd]) {
  console.error(`Unknown command "${cmd}". Commands: ${Object.keys(commands).join(', ')}`);
  process.exit(2);
}
Promise.resolve().then(commands[cmd]).catch((e) => {
  console.error(e.message);
  process.exit(1);
});
