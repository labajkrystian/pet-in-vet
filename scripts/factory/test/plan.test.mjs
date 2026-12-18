import { test } from 'node:test';
import assert from 'node:assert/strict';
import { plan, branchFor, idFromBranch } from '../plan.mjs';
import { toTask, createClient } from '../notion.mjs';

const config = {
  wipLimit: 2,
  maxAttempts: 3,
  milestoneOrder: ['M1 Foundation', 'M2 Core records'],
  areas: { BE: { agent: 'be-builder' }, UI: { agent: 'ui-builder' }, Infra: { agent: 'infra-builder' } },
};

const t = (id, o = {}) => ({
  pageId: `p-${id}`, id, title: `Task ${id}`, status: 'Not started', area: 'BE', size: 'M',
  milestone: 'M1 Foundation', dependsOn: [], notes: '', hold: false, attempts: 0, pr: '', ...o,
});

test('task with no dependencies becomes Ready and is picked', () => {
  const r = plan([t('INF-01', { area: 'Infra' }), t('BE-01', { dependsOn: ['INF-01'] })], config);
  assert.deepEqual(r.updates.map((u) => [u.task.id, u.status]), [['INF-01', 'Ready']]);
  assert.deepEqual(r.picks.map((p) => p.id), ['INF-01']);
  assert.equal(r.picks[0].agent, 'infra-builder');
});

test('dependencies must all be Done', () => {
  const r = plan([
    t('A-1', { status: 'Done' }), t('A-2', { status: 'In review' }),
    t('B-1', { dependsOn: ['A-1', 'A-2'] }), t('B-2', { dependsOn: ['A-1'] }),
  ], config);
  assert.deepEqual(r.updates.map((u) => u.task.id), ['B-2']);
});

test('merged PR moves In review to Done and unlocks dependents in the same run', () => {
  const r = plan([
    t('A-1', { status: 'In review', pr: 'https://github.com/o/r/pull/1' }),
    t('B-1', { dependsOn: ['A-1'] }),
  ], config, { mergedPrs: new Set(['https://github.com/o/r/pull/1']) });
  assert.deepEqual(r.updates.map((u) => [u.task.id, u.status]), [['A-1', 'Done'], ['B-1', 'Ready']]);
  assert.deepEqual(r.picks.map((p) => p.id), ['B-1']);
});

test('WIP limit, hold and attempts are respected', () => {
  const r = plan([
    t('X-1', { status: 'In progress' }),
    t('X-2', { status: 'Ready', hold: true }),
    t('X-3', { status: 'Ready', attempts: 3 }),
    t('X-4', { status: 'Ready' }),
    t('X-5', { status: 'Ready' }),
  ], config);
  assert.equal(r.slots, 1);
  assert.deepEqual(r.picks.map((p) => p.id), ['X-4']);
});

test('earlier milestone first, then the task that unblocks the most', () => {
  const r = plan([
    t('BE-09', { status: 'Ready', milestone: 'M2 Core records' }),
    t('BE-01', { status: 'Ready' }),
    t('UI-01', { status: 'Ready', area: 'UI' }),
    t('BE-02', { dependsOn: ['BE-01'] }), t('BE-03', { dependsOn: ['BE-02'] }),
  ], { ...config, wipLimit: 3 });
  assert.deepEqual(r.picks.map((p) => p.id), ['BE-01', 'UI-01', 'BE-09']);
});

test('unknown dependency is reported, not started', () => {
  const r = plan([t('B-1', { dependsOn: ['NOPE-1'] })], config);
  assert.equal(r.picks.length, 0);
  assert.match(r.updates[0].notes, /Unknown dependency NOPE-1/);
});

test('branch names round-trip to task IDs', () => {
  const b = branchFor({ id: 'BE-03', title: 'Register, login, refresh, logout' });
  assert.equal(b, 'agent/be-03-register-login-refresh-logout');
  assert.equal(idFromBranch(b), 'BE-03');
  assert.equal(idFromBranch('feature/x'), null);
});

test('toTask reads the Notion page shape', () => {
  const page = {
    id: 'abc', url: 'https://notion.so/abc',
    properties: {
      Task: { title: [{ plain_text: 'Go API skeleton' }] },
      ID: { rich_text: [{ plain_text: 'BE-01' }] },
      Status: { status: { name: 'Ready' } },
      Area: { select: { name: 'BE' } },
      'Depends on': { rich_text: [{ plain_text: 'BE-02,INF-03' }] },
      Hold: { checkbox: false }, Attempts: { number: null }, PR: { url: null },
    },
  };
  const task = toTask(page);
  assert.equal(task.id, 'BE-01');
  assert.deepEqual(task.dependsOn, ['BE-02', 'INF-03']);
  assert.equal(task.attempts, 0);
});

test('client pages through query results and retries on 429', async () => {
  const calls = [];
  const responses = [
    { status: 429, body: {} },
    { status: 200, body: { results: [{ id: 1 }], has_more: true, next_cursor: 'c' } },
    { status: 200, body: { results: [{ id: 2 }], has_more: false } },
  ];
  const fetchImpl = async (url, init) => {
    calls.push([url, JSON.parse(init.body)]);
    const r = responses.shift();
    return { status: r.status, ok: r.status < 300, headers: { get: () => '0' }, json: async () => r.body };
  };
  const c = createClient({ token: 'x', fetchImpl, sleep: async () => {} });
  const pages = await c.queryAll('ds1');
  assert.deepEqual(pages.map((p) => p.id), [1, 2]);
  assert.equal(calls[2][1].start_cursor, 'c');
  assert.match(calls[0][0], /\/data_sources\/ds1\/query$/);
});

test('CI gate ignores the factory-review jobs and spots failures', async () => {
  const { summarize } = await import('../ci-gate.mjs');
  const s = summarize([
    { name: 'review', status: 'in_progress' },
    { name: 'fix', status: 'completed', conclusion: 'skipped' },
    { name: 'Contract and generated code', status: 'completed', conclusion: 'failure' },
    { name: 'web (lint, test, build)', status: 'completed', conclusion: 'success' },
    { name: 'api', status: 'queued' },
  ]);
  assert.deepEqual(s.failed.map((r) => r.name), ['Contract and generated code']);
  assert.deepEqual(s.pending.map((r) => r.name), ['api']);
});
