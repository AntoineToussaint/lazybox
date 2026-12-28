import { useContext, useLayoutEffect, useState } from 'react';
import { Code, ConnectError, type RunnerClient } from '@lazybox/client-core';
import type { Session } from '@lazybox/protocol';
import type { OpenModifiers } from './file-links';
import type { FileLink } from './file-reference';
import { panelAgent, type Subagents } from './subagent-model';
import { PanelShownContext } from './useAttention';

const showSubagentInstructions = 'lazybox-subagent-instructions';
type InstructionsTarget = { api: RunnerClient; sessionId: string; agentId: string };

// Navigation can mount the owning chat after the click. Only the latest selection
// on this Runner should be consumed, and only by the visible destination.
const pending = new WeakMap<RunnerClient, InstructionsTarget>();
const selected = 'lazybox-select-subagent';
export function selectSubagent(target: InstructionsTarget) {
  pending.set(target.api, target);
  window.dispatchEvent(new Event(selected));
}

/** The visible chat that owns the subagent opens its existing native viewer. */
export function openReportedSubagent(target: InstructionsTarget): boolean {
  return !window.dispatchEvent(new CustomEvent(showSubagentInstructions, { detail: target, cancelable: true }));
}
import { SubagentView } from './subagent-view';
import { composeInConversation } from './compose';
import { showMenuNotice } from './ContextMenu';

/**
 * One chat's sub-agent presentation, kept current with its transcript and
 * session. The store is stable for the chat's life, so providing it re-renders
 * nothing; cards and the tray subscribe to what they show.
 */
export function useSubagentHost({ api, sessionID, session, index, revealMessage, openFile, onError }: {
  api: RunnerClient; sessionID: string; session?: Session; index: Subagents;
  revealMessage(messageId: string): void;
  openFile?(reference: FileLink, how: OpenModifiers): void;
  onError(message: string): void;
}): SubagentView {
  const [view] = useState(() => new SubagentView());
  const shown = useContext(PanelShownContext);
  useLayoutEffect(() => {
    if (!shown || !sessionID) return;
    const open = (event: Event) => {
      const target = (event as CustomEvent<InstructionsTarget>).detail;
      if (event.defaultPrevented || target?.api !== api || target.sessionId !== sessionID) return;
      const agent = panelAgent(view.index, target.agentId);
      if (!agent || agent.kind !== 'agent') return;
      event.preventDefault();
      view.openInstructions(agent.id);
    };
    const consume = () => {
      const target = pending.get(api);
      if (target?.sessionId !== sessionID) return;
      pending.delete(api);
      view.open(target.agentId);
    };
    consume();
    window.addEventListener(selected, consume);
    window.addEventListener(showSubagentInstructions, open);
    return () => {
      window.removeEventListener(selected, consume);
      window.removeEventListener(showSubagentInstructions, open);
    };
  }, [api, sessionID, shown, view]);
  // Read during this render by the cards it mounts; announced once committed.
  // The saved panel and attention state belong to the conversation, which a resume or
  // a restart (a new execution, a new sessionID) continues.
  const conversation = session?.conversationId || sessionID;
  view.setConversation(conversation);
  view.setIndex(index);
  view.actions = {
    revealMessage, openFile,
    // As the review tray and "Quote in reply" do: into the message box, never sent for the person.
    compose: text => { if (!composeInConversation({ sessionId: sessionID, text, api })) showMenuNotice('It appears in the message box when this conversation can take a message'); },
    stop: async agentId => {
      try { await api.apply({ sessionId: sessionID, operationId: crypto.randomUUID(), operation: { case: 'stopAgent', value: { agentId } } }); return 'stopping'; }
      catch (error) {
        const failure = ConnectError.from(error);
        // "sub-agent is not running": the Runner has nothing to stop. Not an error to
        // the person: the card says it ended, quietly, where they are looking.
        if (failure.code === Code.FailedPrecondition) return 'gone';
        onError(`Could not stop the sub-agent: ${failure.rawMessage || 'the Runner refused.'}`);
        return 'failed';
      }
    },
  };
  useLayoutEffect(() => { view.notify(); }, [view, index, conversation]);
  useLayoutEffect(() => { if (view.setSession(session)) view.notify(); }, [view, session]);
  return view;
}
