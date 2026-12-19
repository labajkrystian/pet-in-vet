// Minimal Notion REST client for the factory. No dependencies: Node 20+ fetch.
// Reads and writes the "Pet Vet History: Tasks" data source.

const API = 'https://api.notion.com/v1';

export function createClient({ token, apiVersion = '2025-09-03', fetchImpl = globalThis.fetch, sleep = defaultSleep }) {
  if (!token) throw new Error('NOTION_TOKEN is not set');

  async function request(method, path, body, attempt = 0) {
    const res = await fetchImpl(`${API}${path}`, {
      method,
      headers: {
        Authorization: `Bearer ${token}`,
        'Notion-Version': apiVersion,
        'Content-Type': 'application/json',
      },
      body: body ? JSON.stringify(body) : undefined,
    });
    if ((res.status === 429 || res.status >= 500) && attempt < 4) {
      const wait = Number(res.headers?.get?.('retry-after')) || 2 ** attempt;
      await sleep(wait * 1000);
      return request(method, path, body, attempt + 1);
    }
    const json = await res.json();
    if (!res.ok) throw new Error(`Notion ${method} ${path} -> ${res.status}: ${json.message ?? JSON.stringify(json)}`);
    return json;
  }

  return {
    async queryAll(dataSourceId, filter) {
      const pages = [];
      let cursor;
      do {
        const body = { page_size: 100, ...(filter ? { filter } : {}), ...(cursor ? { start_cursor: cursor } : {}) };
        const res = await request('POST', `/data_sources/${dataSourceId}/query`, body);
        pages.push(...res.results);
        cursor = res.has_more ? res.next_cursor : undefined;
      } while (cursor);
      return pages;
    },
    async updatePage(pageId, properties) {
      return request('PATCH', `/pages/${pageId}`, { properties });
    },
    async getPage(pageId) {
      return request('GET', `/pages/${pageId}`);
    },
    async createPage(dataSourceId, properties, children) {
      return request('POST', '/pages', {
        parent: { type: 'data_source_id', data_source_id: dataSourceId },
        properties,
        ...(children ? { children } : {}),
      });
    },
    async blockChildren(blockId) {
      const out = [];
      let cursor;
      do {
        const res = await request('GET', `/blocks/${blockId}/children?page_size=100${cursor ? `&start_cursor=${cursor}` : ''}`);
        out.push(...res.results);
        cursor = res.has_more ? res.next_cursor : undefined;
      } while (cursor);
      return out;
    },
  };
}

function defaultSleep(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

// ---------- reading properties ----------

function plain(prop) {
  if (!prop) return '';
  const parts = prop.title ?? prop.rich_text ?? [];
  return parts.map((p) => p.plain_text ?? p.text?.content ?? '').join('').trim();
}

export function toTask(page) {
  const p = page.properties ?? {};
  return {
    pageId: page.id,
    url: page.url,
    id: plain(p['ID']),
    title: plain(p['Task']),
    status: p['Status']?.status?.name ?? 'Not started',
    area: p['Area']?.select?.name ?? '',
    size: p['Size']?.select?.name ?? '',
    milestone: p['Milestone']?.select?.name ?? '',
    dependsOn: plain(p['Depends on'])
      .split(/[,\s]+/)
      .map((s) => s.trim().toUpperCase())
      .filter(Boolean),
    description: plain(p['Description']),
    acceptance: plain(p['Acceptance criteria']),
    agent: plain(p['Agent']),
    pr: p['PR']?.url ?? '',
    hold: p['Hold']?.checkbox ?? false,
    attempts: p['Attempts']?.number ?? 0,
    notes: plain(p['Agent notes']),
    rules: (p['Business rules']?.relation ?? []).map((r) => r.id),
    decisions: (p['Decisions']?.relation ?? []).map((r) => r.id),
  };
}

// A page of the "Business rules" or "Architecture decisions" databases.
export function toDoc(page) {
  const p = page.properties ?? {};
  return {
    pageId: page.id,
    url: page.url,
    id: plain(p['ID']),
    name: plain(p['Name']),
    status: p['Status']?.select?.name ?? '',
    area: p['Area']?.select?.name ?? '',
    rule: plain(p['Rule']),
    why: plain(p['Why']),
    context: plain(p['Context']),
    decision: plain(p['Decision']),
    consequences: plain(p['Consequences']),
    alternatives: plain(p['Alternatives']),
    source: plain(p['Source']),
    lastCheck: p['Last impact check']?.date?.start ?? '',
    created: page.created_time ?? '',
    edited: page.last_edited_time ?? '',
    tasks: (p['Tasks']?.relation ?? []).map((r) => r.id),
  };
}

// ---------- writing properties ----------

const text = (v) => ({ rich_text: v ? [{ type: 'text', text: { content: String(v).slice(0, 1900) } }] : [] });

export const set = {
  status: (name) => ({ Status: { status: { name } } }),
  agent: (v) => ({ Agent: text(v) }),
  notes: (v) => ({ 'Agent notes': text(v) }),
  pr: (url) => ({ PR: { url: url || null } }),
  attempts: (n) => ({ Attempts: { number: n } }),
  hold: (b) => ({ Hold: { checkbox: !!b } }),
  lastCheck: (iso) => ({ 'Last impact check': { date: { start: iso } } }),
  impactNotes: (v) => ({ 'Impact notes': text(v) }),
};

// Property builders for creating a rule page.
export const ruleProps = ({ id, name, area, rule, why, source, taskPageId }) => ({
  Name: { title: [{ type: 'text', text: { content: String(name).slice(0, 200) } }] },
  ID: text(id),
  ...(area ? { Area: { select: { name: area } } } : {}),
  Rule: text(rule),
  Why: text(why),
  Status: { select: { name: 'Proposed' } },
  Source: text(source),
  ...(taskPageId ? { Tasks: { relation: [{ id: taskPageId }] } } : {}),
});

export function merge(...parts) {
  return Object.assign({}, ...parts);
}

export function idFilter(id) {
  return { property: 'ID', rich_text: { equals: id } };
}
