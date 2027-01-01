import { useEffect, useRef, useState } from 'react';
import type { UiRequest } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { experimentEnabled } from './experiments';
import { DraggableDialog } from './DraggableDialog';
import { actionDefinition } from './actions';
import { conversationName } from './conversation-model';

type Capture = { png: Uint8Array; detail: string };
type Prompt = { title: string; operation: string; image?: string; finish(approved: boolean): void };

export function useLiveUITest(sessionId: string | undefined, desktop: boolean) {
  const { api, info } = useRunner();
  const [prompt, setPrompt] = useState<Prompt>();
  const active = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => active.current?.abort(), [sessionId, desktop, api]);
  const request = async (r: UiRequest, shot: () => Promise<Capture>, run: () => Promise<string>) => {
    const session = info?.sessions.find(s => s.id === sessionId && !s.closed);
    const action = r.kind === 'agent-do' && ['settings.open', 'palette.open', 'inbox.open', 'shortcuts.open'].includes(r.actionId)
      ? actionDefinition(r.actionId) : undefined;
    if (!desktop || !session || session.id !== r.sessionId || (!action && r.kind !== 'agent-shot') || active.current) {
      throw new Error('Live UI test unavailable. Select the requesting conversation in the desktop app.');
    }
    const controller = new AbortController();
    active.current = controller;
    const deadline = Math.min(Date.now(), Number(r.createdAtUnixMillis)) + 25000;
    const timer = window.setTimeout(() => controller.abort(), Math.max(0, deadline - Date.now()));
    const check = async () => {
      const settings = await api.getRunnerSettings({}, { signal: controller.signal, timeoutMs: 4000 });
      if (controller.signal.aborted || Date.now() >= deadline || !experimentEnabled(settings, 'live-ui')) {
        throw new Error('Live UI test declined or expired.');
      }
    };
    let image: string | undefined;
    try {
      await check();
      const capture = action ? undefined : await shot();
      if (controller.signal.aborted) throw new Error('Live UI test expired.');
      if (capture) image = URL.createObjectURL(new Blob([capture.png as BlobPart], { type: 'image/png' }));
      const accepted = await new Promise<boolean>(finish => {
        controller.signal.addEventListener('abort', () => finish(false), { once: true });
        setPrompt({ title: conversationName(session, session.id), operation: action?.title || capture!.detail, image, finish });
      });
      setPrompt(undefined);
      if (!accepted) throw new Error('Live UI test declined or expired.');
      await check();
      return capture || { png: new Uint8Array(), detail: await run() };
    } catch {
      // Never return raw native capture or settings errors to an agent.
      throw new Error('Live UI test declined, expired or unavailable.');
    } finally {
      window.clearTimeout(timer);
      if (image) URL.revokeObjectURL(image);
      active.current = undefined;
    }
  };
  return { request, dialog: prompt && <LiveConsent prompt={prompt}/> };
}

function LiveConsent({ prompt }: { prompt: Prompt }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [loaded, setLoaded] = useState(false);
  useEffect(() => { ref.current?.showModal(); }, []);
  return <DraggableDialog ref={ref} className="live-ui-consent" aria-labelledby="live-ui-title" onCancel={() => prompt.finish(false)}>
    <h2 id="live-ui-title">{prompt.image ? 'Share this screenshot?' : 'Allow this action?'}</h2>
    <p>Requested by <strong>{prompt.title}</strong> in your live desktop window.</p>
    <strong>{prompt.operation}</strong>
    {prompt.image && <>
      <img src={prompt.image} alt="Exact screenshot for the agent" onLoad={() => setLoaded(true)}/>
      <p>Check for private information. Everything shown will be shared with the agent.</p>
    </>}
    <footer>
      <button onClick={() => prompt.finish(false)}>Deny</button>
      <button className="primary" disabled={!!prompt.image && !loaded} onClick={() => prompt.finish(true)}>{prompt.image ? 'Share once' : 'Allow once'}</button>
    </footer>
  </DraggableDialog>;
}
