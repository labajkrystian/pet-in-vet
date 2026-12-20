// Impact check: when a business rule or architecture decision changes, find the open tasks
// whose plan could now contradict it. Pure helpers here; Notion and agent calls live in factory.mjs.

const secs = (iso) => Date.parse(iso) / 1000;

// Splits docs into the ones that need a check, the ones to stamp silently (existing when the
// feature was introduced), and the ones that are up to date.
export function classify(items, { baselineBefore, toleranceSeconds = 120 } = {}) {
  const changed = [];
  const baseline = [];
  const upToDate = [];
  for (const it of items) {
    if (!it.lastCheck) {
      (baselineBefore && it.created && secs(it.created) <= secs(baselineBefore) ? baseline : changed).push(it);
    } else if (secs(it.edited) - secs(it.lastCheck) > toleranceSeconds) {
      changed.push(it);
    } else {
      upToDate.push(it);
    }
  }
  return { changed, baseline, upToDate };
}

const field = (v) => (v ? String(v).replace(/\s+/g, ' ').trim() : '');

export function buildImpactContext(changed, tasks) {
  const open = tasks.filter((t) => t.status !== 'Done');
  const lines = ['# Changed rules and decisions', ''];
  for (const c of changed) {
    lines.push(`## ${c.id}: ${c.name} [${c.status}]`);
    if (c.rule) lines.push(`Rule: ${field(c.rule)}`);
    if (c.why) lines.push(`Why: ${field(c.why)}`);
    if (c.decision) lines.push(`Decision: ${field(c.decision)}`);
    if (c.context) lines.push(`Context: ${field(c.context)}`);
    if (c.consequences) lines.push(`Consequences: ${field(c.consequences)}`);
    lines.push('');
  }
  lines.push('# Open tasks (not Done)', '');
  for (const t of open) {
    lines.push(`## ${t.id}: ${t.title} [${t.status}${t.hold ? ', on hold' : ''}] area ${t.area}`);
    if (t.description) lines.push(`Description: ${field(t.description)}`);
    if (t.acceptance) lines.push(`Acceptance: ${field(t.acceptance)}`);
    if (t.pr) lines.push(`PR: ${t.pr}`);
    lines.push('');
  }
  return lines.join('\n');
}

// result = { conflicts: [{ item: "BR-04", task: "BE-05", reason: "..." }] } written by the impact agent.
export function planImpact(result, tasks, changed) {
  const byId = new Map(tasks.map((t) => [t.id, t]));
  const changedIds = new Set(changed.map((c) => c.id));
  const conflicts = (result?.conflicts ?? []).filter(
    (c) => changedIds.has(c.item) && byId.has(c.task) && byId.get(c.task).status !== 'Done',
  );
  const holds = new Map();
  for (const c of conflicts) {
    const list = holds.get(c.task) ?? [];
    list.push(`LOGIC CHANGE ${c.item}: ${field(c.reason)}`);
    holds.set(c.task, list);
  }
  const taskActions = [...holds].map(([id, reasons]) => {
    const t = byId.get(id);
    return { task: t, note: reasons.join(' | '), hold: true, labelPr: t.pr || '' };
  });
  const itemNotes = changed.map((c) => {
    const mine = conflicts.filter((x) => x.item === c.id);
    return {
      item: c,
      note: mine.length
        ? `Checked ${new Date().toISOString().slice(0, 10)}: conflicts with ${mine.map((x) => x.task).join(', ')} (put on hold).`
        : `Checked ${new Date().toISOString().slice(0, 10)}: no open task conflicts.`,
    };
  });
  return { taskActions, itemNotes };
}

export function nextId(existing, prefix, pad = 2) {
  const re = new RegExp(`^${prefix}-(\\d+)$`);
  const max = existing.reduce((m, id) => {
    const x = re.exec(id ?? '');
    return x ? Math.max(m, Number(x[1])) : m;
  }, 0);
  return `${prefix}-${String(max + 1).padStart(pad, '0')}`;
}

export function areaFromFiles(files) {
  if (files.some((f) => f.startsWith('web/ios/') || f.startsWith('web/android/'))) return 'Mobile';
  if (files.some((f) => f.startsWith('api/'))) return 'BE';
  if (files.some((f) => f.startsWith('web/'))) return 'UI';
  return 'Infra';
}

export const AREA_PREFIX = { BE: 'BE', UI: 'UI', Mobile: 'MOB', Infra: 'INF' };

// "BE-03: rotate tokens" -> "BE-03"; anything else -> null
export function extractTaskId(title) {
  const m = /^\s*([A-Z]{2,4}-\d{2,3})\s*:/.exec(title ?? '');
  return m ? m[1] : null;
}
