// Plain Markdown survives copying, export and older clients. Only the final
// standalone line qualifies, so an example in a list or code block stays prose.
const tones = {
  Blocker: 'blocker',
  'Lesson learned': 'lesson',
  'API added': 'added', 'API changed': 'changed', 'Breaking change': 'breaking',
  'Migration required': 'warning', Risk: 'warning', 'Decision needed': 'warning',
} as const;

export function agentHighlight(text: string) {
  const end = text.trimEnd();
  const start = end.lastIndexOf('\n') + 1;
  if (end[start] !== '*' || (start && !/\n[ \t\r]*\n$/.test(end.slice(0, start)))) return;
  const match = /^\*\*([^*]{1,24})\*\* +(.+)$/.exec(end.slice(start));
  if (!match) return;
  const name = match[1] === 'BLOCKER' ? 'Blocker' : match[1];
  if (!Object.hasOwn(tones, name)) return;
  const label = name as keyof typeof tones;
  return { label, tone: tones[label], summary: match[2], start };
}
