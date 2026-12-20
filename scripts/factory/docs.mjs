// Loads the petInVet docs from Notion (the source of truth for architecture and business logic)
// and renders them for agent prompts.
import { toDoc } from './notion.mjs';

const rich = (arr = []) => arr.map((r) => r.plain_text ?? '').join('');

// Converts Notion blocks to Markdown. `children(id)` returns the child blocks of a block.
export async function blocksToMarkdown(blocks, children, depth = 0) {
  const lines = [];
  const pad = '  '.repeat(depth);
  let n = 0;
  for (const b of blocks) {
    const d = b[b.type] ?? {};
    n = b.type === 'numbered_list_item' ? n + 1 : 0;
    const t = rich(d.rich_text);
    switch (b.type) {
      case 'heading_1': lines.push(`\n# ${t}`); break;
      case 'heading_2': lines.push(`\n## ${t}`); break;
      case 'heading_3': lines.push(`\n### ${t}`); break;
      case 'paragraph': lines.push(t ? `${pad}${t}` : ''); break;
      case 'bulleted_list_item': lines.push(`${pad}- ${t}`); break;
      case 'numbered_list_item': lines.push(`${pad}${n}. ${t}`); break;
      case 'to_do': lines.push(`${pad}- [${d.checked ? 'x' : ' '}] ${t}`); break;
      case 'quote': lines.push(`> ${t}`); break;
      case 'callout': lines.push(`> ${t}`); break;
      case 'code': lines.push(`\`\`\`${d.language ?? ''}\n${t}\n\`\`\``); break;
      case 'divider': lines.push('---'); break;
      case 'table': {
        const rows = b.has_children ? await children(b.id) : [];
        rows.forEach((row, i) => {
          const cells = (row.table_row?.cells ?? []).map((c) => rich(c).replace(/\|/g, '\\|'));
          lines.push(`| ${cells.join(' | ')} |`);
          if (i === 0 && d.has_column_header) lines.push(`| ${cells.map(() => '---').join(' | ')} |`);
        });
        continue;
      }
      default: if (t) lines.push(`${pad}${t}`);
    }
    if (b.has_children && b.type !== 'table') {
      lines.push(await blocksToMarkdown(await children(b.id), children, depth + 1));
    }
  }
  return lines.join('\n');
}

export async function loadDocs(client, config) {
  const docs = config.docs;
  if (!docs) throw new Error('config.docs is missing');
  const pages = {};
  for (const [key, id] of Object.entries(docs.pages)) {
    const page = await client.getPage(id);
    const title = Object.values(page.properties ?? {}).find((p) => p.type === 'title');
    pages[key] = {
      title: rich(title?.title) || key,
      url: page.url,
      markdown: await blocksToMarkdown(await client.blockChildren(id), (bid) => client.blockChildren(bid)),
    };
  }
  const rules = (await client.queryAll(docs.rulesDataSourceId)).map(toDoc).filter((r) => r.id);
  const decisions = (await client.queryAll(docs.decisionsDataSourceId)).map(toDoc).filter((r) => r.id);
  const byId = (a, b) => a.id.localeCompare(b.id, 'en', { numeric: true });
  return { pages, rules: rules.sort(byId), decisions: decisions.sort(byId) };
}

const ruleLine = (r) => `- **${r.id}** [${r.area || 'general'}] ${r.name}: ${r.rule}${r.why ? ` (why: ${r.why})` : ''}`;
const adrLine = (d) => `- **${d.id}** ${d.name}: ${d.decision}${d.consequences ? ` Consequences: ${d.consequences}` : ''}`;

// `task` (optional) puts the rules and decisions linked to that task first.
export function renderDocs(docs, task) {
  const accepted = docs.rules.filter((r) => r.status === 'Accepted');
  const proposed = docs.rules.filter((r) => r.status === 'Proposed');
  const decisions = docs.decisions.filter((d) => d.status !== 'Superseded');
  const linkedRules = new Set(task?.rules ?? []);
  const linkedAdrs = new Set(task?.decisions ?? []);
  const out = [];

  out.push('# petInVet docs (from Notion, the source of truth)\n');
  for (const p of Object.values(docs.pages)) out.push(`## ${p.title}\n\n${p.markdown}\n`);

  if (task) {
    const mine = accepted.filter((r) => linkedRules.has(r.pageId));
    const myAdrs = decisions.filter((d) => linkedAdrs.has(d.pageId));
    if (mine.length || myAdrs.length) {
      out.push('## Rules and decisions linked to this task (read these first)\n');
      out.push(...mine.map(ruleLine), ...myAdrs.map(adrLine), '');
    }
  }
  out.push('## Business rules (Accepted: binding)\n', ...accepted.map(ruleLine), '');
  if (proposed.length)
    out.push('## Business rules (Proposed: NOT binding, do not implement as if decided)\n', ...proposed.map(ruleLine), '');
  out.push('## Architecture decisions\n', ...decisions.map(adrLine), '');
  return out.join('\n');
}
