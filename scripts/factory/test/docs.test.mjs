import { test } from 'node:test';
import assert from 'node:assert/strict';
import { blocksToMarkdown, renderDocs } from '../docs.mjs';
import { classify, buildImpactContext, planImpact, nextId, areaFromFiles, extractTaskId } from '../impact.mjs';
import { toDoc, toTask } from '../notion.mjs';

const rt = (t) => [{ plain_text: t }];

test('blocksToMarkdown renders headings, lists, code and tables', async () => {
  const blocks = [
    { id: 'a', type: 'heading_2', heading_2: { rich_text: rt('Title') } },
    { id: 'b', type: 'bulleted_list_item', bulleted_list_item: { rich_text: rt('one') }, has_children: true },
    { id: 'c', type: 'numbered_list_item', numbered_list_item: { rich_text: rt('first') } },
    { id: 'd', type: 'numbered_list_item', numbered_list_item: { rich_text: rt('second') } },
    { id: 'e', type: 'code', code: { rich_text: rt('x=1'), language: 'js' } },
    { id: 't', type: 'table', table: { has_column_header: true }, has_children: true },
  ];
  const kids = {
    b: [{ id: 'b1', type: 'bulleted_list_item', bulleted_list_item: { rich_text: rt('nested') } }],
    t: [
      { type: 'table_row', table_row: { cells: [rt('A'), rt('B')] } },
      { type: 'table_row', table_row: { cells: [rt('1'), rt('2')] } },
    ],
  };
  const md = await blocksToMarkdown(blocks, async (id) => kids[id] ?? []);
  assert.match(md, /## Title/);
  assert.match(md, /- one\n {2}- nested/);
  assert.match(md, /1\. first\n2\. second/);
  assert.match(md, /```js\nx=1\n```/);
  assert.match(md, /\| A \| B \|\n\| --- \| --- \|\n\| 1 \| 2 \|/);
});

const rule = (id, status, o = {}) => ({ pageId: `p-${id}`, id, name: `Name ${id}`, status, area: 'Pets', rule: `rule ${id}`, why: '', ...o });

test('renderDocs separates Accepted from Proposed and puts linked rules first', () => {
  const docs = {
    pages: { overview: { title: 'Overview', markdown: 'hello' } },
    rules: [rule('BR-01', 'Accepted'), rule('BR-02', 'Proposed'), rule('BR-03', 'Accepted')],
    decisions: [{ pageId: 'd1', id: 'ADR-001', name: 'Go', status: 'Accepted', decision: 'Use Go' }, { pageId: 'd2', id: 'ADR-002', name: 'Old', status: 'Superseded', decision: 'x' }],
  };
  const out = renderDocs(docs, { rules: ['p-BR-03'], decisions: [] });
  assert.match(out, /linked to this task[\s\S]*BR-03[\s\S]*Business rules \(Accepted/);
  assert.match(out, /Proposed: NOT binding[\s\S]*BR-02/);
  assert.doesNotMatch(out.split('Proposed: NOT binding')[0], /BR-02/);
  assert.match(out, /ADR-001/);
  assert.doesNotMatch(out, /ADR-002/);
});

test('classify: edited after last check -> changed; within tolerance -> up to date; legacy -> baseline; new -> changed', () => {
  const base = '2026-12-19T12:00:00Z';
  const items = [
    { id: 'A', lastCheck: '2026-12-20T10:00:00Z', edited: '2026-12-20T10:00:00Z', created: '2026-12-01T00:00:00Z' },
    { id: 'B', lastCheck: '2026-12-20T10:00:00Z', edited: '2026-12-20T10:01:00Z', created: '2026-12-01T00:00:00Z' },
    { id: 'C', lastCheck: '2026-12-20T10:00:00Z', edited: '2026-12-20T11:00:00Z', created: '2026-12-01T00:00:00Z' },
    { id: 'D', lastCheck: '', edited: '2026-12-19T11:00:00Z', created: '2026-12-19T11:00:00Z' },
    { id: 'E', lastCheck: '', edited: '2026-12-21T00:00:00Z', created: '2026-12-21T00:00:00Z' },
  ];
  const r = classify(items, { baselineBefore: base, toleranceSeconds: 120 });
  assert.deepEqual(r.upToDate.map((i) => i.id), ['A', 'B']);
  assert.deepEqual(r.changed.map((i) => i.id), ['C', 'E']);
  assert.deepEqual(r.baseline.map((i) => i.id), ['D']);
});

const task = (id, o = {}) => ({ pageId: `p-${id}`, id, title: `T ${id}`, status: 'Ready', area: 'BE', description: 'd', acceptance: 'a', pr: '', hold: false, notes: '', ...o });

test('impact context lists changed items and only open tasks', () => {
  const ctx = buildImpactContext([{ id: 'BR-04', name: 'Invites', status: 'Accepted', rule: 'Email invite only' }], [task('BE-01', { status: 'Done' }), task('BE-02')]);
  assert.match(ctx, /BR-04: Invites/);
  assert.match(ctx, /BE-02/);
  assert.doesNotMatch(ctx, /BE-01/);
});

test('planImpact holds conflicting open tasks, ignores unknown or Done ones, and notes every item', () => {
  const changed = [{ id: 'BR-04', pageId: 'r4' }, { id: 'BR-05', pageId: 'r5' }];
  const tasks = [task('BE-02'), task('BE-03', { status: 'In review', pr: 'https://github.com/o/r/pull/9' }), task('BE-01', { status: 'Done' })];
  const r = planImpact(
    { conflicts: [
      { item: 'BR-04', task: 'BE-02', reason: 'x' },
      { item: 'BR-04', task: 'BE-03', reason: 'y' },
      { item: 'BR-04', task: 'BE-01', reason: 'done' },
      { item: 'BR-04', task: 'NOPE-01', reason: 'unknown' },
      { item: 'BR-99', task: 'BE-02', reason: 'not changed' },
    ] },
    tasks, changed,
  );
  assert.deepEqual(r.taskActions.map((a) => a.task.id), ['BE-02', 'BE-03']);
  assert.equal(r.taskActions[1].labelPr, 'https://github.com/o/r/pull/9');
  assert.match(r.taskActions[0].note, /LOGIC CHANGE BR-04: x/);
  assert.match(r.itemNotes.find((n) => n.item.id === 'BR-04').note, /BE-02, BE-03/);
  assert.match(r.itemNotes.find((n) => n.item.id === 'BR-05').note, /no open task conflicts/);
});

test('nextId, areaFromFiles, extractTaskId', () => {
  assert.equal(nextId(['BR-01', 'BR-37', 'ADR-009'], 'BR'), 'BR-38');
  assert.equal(nextId([], 'UI'), 'UI-01');
  assert.equal(areaFromFiles(['api/main.go', 'web/src/a.ts']), 'BE');
  assert.equal(areaFromFiles(['web/ios/App/x']), 'Mobile');
  assert.equal(areaFromFiles(['web/src/a.ts']), 'UI');
  assert.equal(areaFromFiles(['Makefile']), 'Infra');
  assert.equal(extractTaskId('BE-03: rotate tokens'), 'BE-03');
  assert.equal(extractTaskId('Add landing page'), null);
});

test('toTask and toDoc read relations', () => {
  const t = toTask({ id: 'x', properties: { 'Business rules': { relation: [{ id: 'r1' }] }, Decisions: { relation: [{ id: 'd1' }] } } });
  assert.deepEqual([t.rules, t.decisions], [['r1'], ['d1']]);
  const d = toDoc({ id: 'y', created_time: 'c', last_edited_time: 'e', properties: { ID: { rich_text: rt('BR-01') }, Status: { select: { name: 'Accepted' } }, 'Last impact check': { date: { start: 's' } }, Tasks: { relation: [{ id: 't1' }] } } });
  assert.deepEqual([d.id, d.status, d.lastCheck, d.tasks], ['BR-01', 'Accepted', 's', ['t1']]);
});
