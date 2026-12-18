// Pure scheduling logic: given every task on the board, decide what changes.
// No I/O here, so it is easy to test (see test/plan.test.mjs).

export function plan(tasks, config, { mergedPrs = new Set() } = {}) {
  const byId = new Map(tasks.map((t) => [t.id, t]));
  const updates = []; // { task, status?, notes?, ... }
  const status = new Map(tasks.map((t) => [t.id, t.status]));

  // 1. In review + PR merged -> Done (backup for the on-merge workflow).
  for (const t of tasks) {
    if (t.status === 'In review' && t.pr && mergedPrs.has(t.pr)) {
      updates.push({ task: t, status: 'Done', notes: 'PR merged.' });
      status.set(t.id, 'Done');
    }
  }

  // 2. Not started + every dependency Done -> Ready.
  for (const t of tasks) {
    if (status.get(t.id) !== 'Not started' || t.hold) continue;
    const missing = t.dependsOn.filter((d) => !byId.has(d));
    if (missing.length) {
      if (!t.notes.startsWith('Unknown dependency')) {
        updates.push({ task: t, notes: `Unknown dependency ${missing.join(', ')}: fix "Depends on".` });
      }
      continue;
    }
    if (t.dependsOn.every((d) => status.get(d) === 'Done')) {
      updates.push({ task: t, status: 'Ready' });
      status.set(t.id, 'Ready');
    }
  }

  // 3. Fill free slots with Ready tasks, most-unblocking first.
  const inFlight = tasks.filter((t) => status.get(t.id) === 'In progress').length;
  const slots = Math.max(0, config.wipLimit - inFlight);
  const dependents = countDependents(tasks);
  const ms = (m) => {
    const i = config.milestoneOrder.indexOf(m);
    return i === -1 ? 99 : i;
  };

  const candidates = tasks
    .filter((t) => status.get(t.id) === 'Ready' && !t.hold && t.attempts < config.maxAttempts && config.areas[t.area])
    .sort(
      (a, b) =>
        ms(a.milestone) - ms(b.milestone) ||
        (dependents.get(b.id) ?? 0) - (dependents.get(a.id) ?? 0) ||
        a.id.localeCompare(b.id, 'en', { numeric: true }),
    );

  const picks = candidates.slice(0, slots).map((t) => ({
    pageId: t.pageId,
    id: t.id,
    title: t.title,
    area: t.area,
    size: t.size,
    agent: config.areas[t.area].agent,
    attempt: t.attempts + 1,
  }));

  return { updates, picks, inFlight, slots };
}

function countDependents(tasks) {
  // Transitive count: how many tasks are (directly or indirectly) waiting on each task.
  const direct = new Map();
  for (const t of tasks) for (const d of t.dependsOn) direct.set(d, [...(direct.get(d) ?? []), t.id]);
  const memo = new Map();
  const walk = (id, seen = new Set()) => {
    if (memo.has(id)) return memo.get(id);
    const out = new Set();
    for (const c of direct.get(id) ?? []) {
      if (seen.has(c)) continue;
      out.add(c);
      for (const x of walk(c, new Set([...seen, c]))) out.add(x);
    }
    memo.set(id, out);
    return out;
  };
  return new Map(tasks.map((t) => [t.id, walk(t.id).size]));
}

export function slug(s) {
  return s
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '')
    .slice(0, 40);
}

export function branchFor(task, prefix = 'agent/') {
  return `${prefix}${task.id.toLowerCase()}-${slug(task.title)}`;
}

export function idFromBranch(branch, prefix = 'agent/') {
  if (!branch.startsWith(prefix)) return null;
  const m = branch.slice(prefix.length).match(/^([a-z]+-\d+)/);
  return m ? m[1].toUpperCase() : null;
}
