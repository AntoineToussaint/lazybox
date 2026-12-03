import { providerData } from '@lazybox/client-core';
import type { AgentEvent } from '@lazybox/protocol';

/**
 * An agent's proposed entry for the person's profile (ABOUT_YOU.md), as the
 * Runner lists it among a conversation's pending requests: type
 * "profile_proposal", the proposal itself as provider data.
 */
export type ProfileProposalView = { id: string; field: string; text: string; level: string; evidence: string; reason: string };

const text = (value: unknown) => typeof value === 'string' ? value : '';
const fieldNames: Record<string, string> = { background: 'Background', expertise: 'Expertise', strengths: 'Strength', growing: 'Growing in', communication: 'How to talk to you' };
const levelNames: Record<string, string> = { new: 'New to it', working: 'Working knowledge', expert: 'Expert' };

export function profileProposalOf(request: AgentEvent): ProfileProposalView {
  const data = providerData(request.providerDataJson);
  return { id: text(data.id) || request.requestId, field: text(data.field), text: text(data.text), level: text(data.level), evidence: text(data.evidence), reason: text(data.reason) };
}

/** The entry as the person reads it: "Expertise: Terraform · New to it". */
export function profileProposalLabel(view: ProfileProposalView) {
  const level = levelNames[view.level];
  return `${fieldNames[view.field] || 'Profile'}: ${view.text}${level ? ` · ${level}` : ''}`;
}

/** One line for the inbox and the phone. */
export function profileProposalSummary(request: AgentEvent) {
  return `Add to your profile? ${profileProposalLabel(profileProposalOf(request))}`;
}
