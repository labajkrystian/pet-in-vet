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
//   node scripts/factory/factory.mjs docs --check                (fails when the Notion docs are unreachable)
//   node scripts/factory/factory.mjs impact-scan                 (finds rules/decisions changed since their last impact check)
//   node scripts/factory/factory.mjs impact-prompt               (prompt for the impact agent)
//   node scripts/factory/factory.mjs apply-impact                (reads .factory/out/impact.json, holds conflicting tasks)
//   node scripts/factory/factory.mjs propose-rules <TASK-ID>     (turns result.json rulesProposed into Proposed rules)
//   node scripts/factory/factory.mjs adopt-pr                    (PR without a task -> registers one; env PR_TITLE, PR_NUMBER, PR_URL, PR_FILES)
//
// Env: NOTION_TOKEN (required), GITHUB_TOKEN + GITHUB_REPOSITORY (dispatch, to see merged PRs),
//      GITHUB_OUTPUT (set in Actions), GITHUB_RUN_URL (optional, added to notes).

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createClient, toTask, toDoc, set, merge, idFilter, ruleProps } from './notion.mjs';
import { plan, branchFor, idFromBranch } from './plan.mjs';
import { loadDocs, renderDocs } from './docs.mjs';
import { classify, buildImpactContext, planImpact, nextId, areaFromFiles, AREA_PREFIX, extractTaskId } from './impact.mjs';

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

async function docsReachable(client) {
  try {
    const d = await loadDocs(client, config);
    return { ok: true, docs: d };
  } catch (e) {
    return { ok: false, error: e.message };
  }
}

async function dispatch() {
  const dry = args.includes('--dry-run');
  const holdNew = args.includes('--hold-new');
  const client = notion();
  const tasks = (await client.queryAll(ds)).map(toTask).filter((t) => t.id);
  const result = plan(tasks, config, { mergedPrs: await mergedPrUrls(tasks) });

  // Docs gate: no new builder starts when the agents could not read the docs.
  let blockedReason = '';
  if (config.docs?.required) {
    const d = await docsReachable(client);
    if (!d.ok)
      blockedReason = `The Notion docs are not reachable (${d.error}). Connect the integration to the "petInVet: Docs" page (Notion: ••• > Connections).`;
  }
  if (!blockedReason && holdNew) blockedReason = 'A rule or decision changed and its impact check is still running.';
  if (blockedReason) {
    const msg = `No new builders: ${blockedReason}`;
    console.log(process.env.GITHUB_ACTIONS && !holdNew ? `::error::${msg}` : msg);
    result.picks = [];
    if (!holdNew) process.exitCode = 1;
  }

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
  const docs = await docsFor(t, kind);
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
      DOCS: docs,
    }),
  );
}

// Docs for an agent prompt. Builders need them (hard failure); other agents get a warning instead.
async function docsFor(task, kind) {
  if (!config.docs) return '';
  const d = await docsReachable(notion());
  if (d.ok) return renderDocs(d.docs, task);
  if (kind === 'builder' && config.docs.required) throw new Error(`Cannot build without the docs: ${d.error}`);
  console.error(`::warning::Docs unreachable for ${kind}: ${d.error}`);
  return `> WARNING: the Notion docs could not be loaded (${d.error}). Do not assume business rules; flag anything that looks like a logic decision in your report.`;
}

async function docsCmd() {
  const d = await docsReachable(notion());
  if (!d.ok) {
    console.error(`::error::Docs unreachable: ${d.error}`);
    process.exit(1);
  }
  const { pages, rules, decisions } = d.docs;
  console.log(`Docs OK: ${Object.keys(pages).length} pages, ${rules.length} rules, ${decisions.length} decisions`);
  if (args.includes('--print')) console.log(renderDocs(d.docs));
}

const OUT = path.join(root, '.factory/out');
const readJson = (f) => JSON.parse(fs.readFileSync(path.join(OUT, f), 'utf8'));
const writeOut = (f, v) => {
  fs.mkdirSync(OUT, { recursive: true });
  fs.writeFileSync(path.join(OUT, f), typeof v === 'string' ? v : JSON.stringify(v, null, 2));
};

async function loadItems(client) {
  const rules = (await client.queryAll(config.docs.rulesDataSourceId)).map(toDoc).filter((r) => r.id);
  const decisions = (await client.queryAll(config.docs.decisionsDataSourceId)).map(toDoc).filter((r) => r.id);
  return [...rules, ...decisions].filter((i) => i.status === 'Accepted');
}

async function impactScan() {
  const client = notion();
  const items = await loadItems(client);
  const { changed, baseline } = classify(items, {
    baselineBefore: config.docs.impactBaselineBefore,
    toleranceSeconds: config.docs.impactToleranceSeconds,
  });
  const now = new Date().toISOString();
  for (const b of baseline) {
    await client.updatePage(b.pageId, merge(set.lastCheck(now), set.impactNotes('Baseline: existed before impact checks were introduced.')));
    console.log(`${b.id}: baseline stamped`);
  }
  if (changed.length) {
    const tasks = (await client.queryAll(ds)).map(toTask).filter((t) => t.id);
    writeOut('changed.json', changed);
    writeOut('impact-context.md', buildImpactContext(changed, tasks));
    console.log(`Changed since last impact check: ${changed.map((c) => c.id).join(', ')}`);
  }
  output('changed', String(changed.length));
  output('ids', changed.map((c) => c.id).join(', '));
}

async function impactPrompt() {
  const tpl = fs.readFileSync(path.join(root, '.factory/prompts/impact.md'), 'utf8');
  const d = await docsReachable(notion());
  process.stdout.write(
    render(tpl, {
      CONTEXT: fs.readFileSync(path.join(OUT, 'impact-context.md'), 'utf8'),
      DOCS: d.ok ? renderDocs(d.docs) : `> WARNING: docs unreachable (${d.error})`,
    }),
  );
}

async function labelPr(prUrl, label) {
  const token = process.env.GITHUB_TOKEN;
  const m = prUrl.match(/github\.com\/([^/]+\/[^/]+)\/pull\/(\d+)/);
  if (!token || !m) return;
  const res = await fetch(`https://api.github.com/repos/${m[1]}/issues/${m[2]}/labels`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}`, Accept: 'application/vnd.github+json', 'Content-Type': 'application/json' },
    body: JSON.stringify({ labels: [label] }),
  });
  if (!res.ok) console.error(`::warning::Could not label ${prUrl}: ${res.status}`);
}

async function applyImpact() {
  const client = notion();
  const changed = readJson('changed.json');
  let result;
  try {
    result = readJson('impact.json');
  } catch {
    throw new Error('The impact agent wrote no valid .factory/out/impact.json; nothing was stamped, so the next scan retries.');
  }
  if (!Array.isArray(result.conflicts)) throw new Error('impact.json has no "conflicts" array; nothing was stamped.');
  const tasks = (await client.queryAll(ds)).map(toTask).filter((t) => t.id);
  const { taskActions, itemNotes } = planImpact(result, tasks, changed);
  for (const a of taskActions) {
    const notes = `${a.note}${a.task.notes ? ` || earlier: ${a.task.notes}` : ''}`;
    await client.updatePage(a.task.pageId, merge(set.hold(true), set.notes(notes)));
    console.log(`${a.task.id}: held. ${a.note}`);
    if (a.labelPr) await labelPr(a.labelPr, 'factory:needs-human');
  }
  const now = new Date().toISOString();
  for (const n of itemNotes) await client.updatePage(n.item.pageId, merge(set.lastCheck(now), set.impactNotes(n.note)));
  console.log(`Impact check done: ${taskActions.length} task(s) held, ${itemNotes.length} item(s) stamped.`);
}

async function proposeRules() {
  const t = await getTask(args[0]);
  let result;
  try {
    result = readJson('result.json');
  } catch {
    return;
  }
  const proposals = Array.isArray(result.rulesProposed) ? result.rulesProposed : [];
  if (!proposals.length) return;
  const client = notion();
  const existing = (await client.queryAll(config.docs.rulesDataSourceId)).map(toDoc).map((r) => r.id);
  for (const r of proposals) {
    if (!r?.rule || !r?.name) continue;
    const id = nextId(existing, 'BR');
    existing.push(id);
    await client.createPage(
      config.docs.rulesDataSourceId,
      ruleProps({ id, name: r.name, area: r.area, rule: r.rule, why: r.why, source: `Proposed by the ${t.id} builder agent`, taskPageId: t.pageId }),
    );
    console.log(`${id}: proposed rule "${r.name}" (linked to ${t.id}). A human must accept it in Notion.`);
  }
}

async function ghApi(method, url, body) {
  const res = await fetch(`https://api.github.com${url}`, {
    method,
    headers: { Authorization: `Bearer ${process.env.GITHUB_TOKEN}`, Accept: 'application/vnd.github+json', 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) throw new Error(`GitHub ${method} ${url} -> ${res.status}`);
  return res.json();
}

// Every PR must have a Notion task. A PR with "XX-NN:" in the title must name an existing task;
// a PR without one gets a task registered and its title rewritten.
async function adoptPr() {
  const title = process.env.PR_TITLE ?? '';
  const number = process.env.PR_NUMBER;
  const prUrl = process.env.PR_URL ?? '';
  const files = (process.env.PR_FILES ?? '').split('\n').map((f) => f.trim()).filter(Boolean);
  const client = notion();
  const tasks = (await client.queryAll(ds)).map(toTask).filter((t) => t.id);
  const known = extractTaskId(title);
  if (known) {
    if (!tasks.some((t) => t.id === known)) {
      console.error(`::error::PR title names ${known}, which is not on the Notion board. Create the task first, or fix the title.`);
      process.exit(1);
    }
    console.log(`PR belongs to ${known}.`);
    return;
  }
  const area = areaFromFiles(files);
  const id = nextId(tasks.map((t) => t.id), AREA_PREFIX[area]);
  const clean = title.trim();
  const richText = (v) => [{ type: 'text', text: { content: String(v).slice(0, 1900) } }];
  await client.createPage(ds, {
    Task: { title: richText(clean) },
    ID: { rich_text: richText(id) },
    Status: { status: { name: 'In review' } },
    Area: { select: { name: area } },
    Size: { select: { name: 'M' } },
    PR: { url: prUrl },
    Description: { rich_text: richText('Registered automatically: this PR was opened without a task on the board.') },
    'Agent notes': { rich_text: richText('Auto-registered by factory-pr-check. Edit the task to describe the work.') },
  });
  const newTitle = `${id}: ${clean}`;
  if (process.env.GITHUB_TOKEN && number && process.env.GITHUB_REPOSITORY) {
    await ghApi('PATCH', `/repos/${process.env.GITHUB_REPOSITORY}/pulls/${number}`, { title: newTitle });
    await ghApi('POST', `/repos/${process.env.GITHUB_REPOSITORY}/issues/${number}/comments`, {
      body: `No task was linked, so I registered **${id}** on the Notion board (area ${area}) and renamed this PR. Edit the task in Notion to describe the work.\n\nIf this PR changes business logic, add or update the rule in the Notion docs too.\n\n---\n_Generated by [Claude Code](https://claude.ai/code)_`,
    });
  }
  console.log(`Registered ${id}: ${newTitle}`);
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

const commands = {
  dispatch, prompt, info, 'in-review': inReview, done, fail, block, note, 'id-from-branch': idFromBranchCmd,
  docs: docsCmd, 'impact-scan': impactScan, 'impact-prompt': impactPrompt, 'apply-impact': applyImpact,
  'propose-rules': proposeRules, 'adopt-pr': adoptPr,
};
if (!commands[cmd]) {
  console.error(`Unknown command "${cmd}". Commands: ${Object.keys(commands).join(', ')}`);
  process.exit(2);
}
Promise.resolve().then(commands[cmd]).catch((e) => {
  console.error(e.message);
  process.exit(1);
});
