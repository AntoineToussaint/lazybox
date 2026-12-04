const categories: Record<string,string> = {
  feat: 'Features', fix: 'Bug fixes', perf: 'Performance', refactor: 'Refactoring',
  docs: 'Documentation', test: 'Tests', build: 'Build', ci: 'CI', chore: 'Maintenance',
  style: 'Style', revert: 'Reverts',
};

export const impactTags = ['New interface', 'Behavior change', 'Breaking change', 'Migration', 'Internal change'] as const;

export function classifyCommit(message: string) {
  const [subject] = message.split('\n');
  const match = /^([a-z][\w-]*)(?:\(([^)]+)\))?(!)?:\s+(.+)$/i.exec(subject);
  return {
    category: match ? (Object.hasOwn(categories, match[1].toLowerCase()) ? categories[match[1].toLowerCase()] : match[1]) : 'Other changes',
    scope: match?.[2] || '', breaking: !!match?.[3] || /^BREAKING[ -]CHANGE: /m.test(message),
    conventional: !!match,
  };
}
