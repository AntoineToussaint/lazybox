import type { RememberChip } from '@lazybox/protocol';

/**
 * "Remember?" chips (EXTENSIONS.md, "Learning"): a lasting rule the person
 * stated in one of their messages, which the Runner offers to remember for
 * the repository (a lesson in the Learning inbox) or for them (Know Me). They
 * come with the conversation's session (Session.rememberChips), keyed by the
 * message's operation.
 */
export type RememberChoice = 'repository' | 'personal' | 'dismiss';

const sections: Record<string, string> = { style: 'Style', verification: 'Verification', ask: 'Ask me about' };

/** The chips to show, by the message they are under: dismissed ones are gone, and an offered one needs a choice to offer. */
export function chipsByMessage(chips: readonly RememberChip[] | undefined): Map<string, RememberChip> {
  const out = new Map<string, RememberChip>();
  for (const chip of chips ?? []) {
    if (!chip.operationId || chip.status === 'dismissed') continue;
    if (chip.status === 'offered' && !chip.repositoryAvailable && !chip.personalAvailable) continue;
    out.set(chip.operationId, chip);
  }
  return out;
}

/** Know Me's section a rule joins, as its page names it. */
export const chipSection = (chip: Pick<RememberChip, 'section'>) => sections[chip.section] || 'Style';

/** What a decided chip says it did. */
export function chipConfirmation(chip: Pick<RememberChip, 'status' | 'targetPath' | 'section'>): string {
  if (chip.status === 'repository') return `Proposed for ${chip.targetPath || 'the repository'} in the Lessons inbox`;
  if (chip.status === 'personal') return `Added to Know Me · ${chipSection(chip)}`;
  return '';
}
