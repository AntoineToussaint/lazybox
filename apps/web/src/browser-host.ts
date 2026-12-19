import type { AddComputerStep, AttentionDestination, AttentionHost, ChatReturn, ChatTarget, NotificationPermission, RunnerDirectoryHost, RunnerListing, SshHost, WorkspaceHost } from '@lazybox/platform';

function detachedKey(kind: 'mission' | 'artifact' | 'web' | 'workspace', collectionId: string, id = '') {
  return JSON.stringify([kind, collectionId, id]);
}

function currentDetachedKey(search: URLSearchParams) {
  const collection = search.get('collection') || '';
  const view = search.get('view');
  if (view === 'workspace' && search.get('workspaceWindow')) return detachedKey(view, collection);
  if (view === 'mission') return detachedKey(view, '', search.get('mission') || '');
  if (view === 'artifact') return detachedKey(view, collection, search.get('artifact') || '');
  if (view === 'web') return detachedKey(view, collection, search.get('web') || '');
}

/**
 * Browser test host. Reconnect to existing views across an opener reload/close.
 * A chat's window (`chat`) answers its owner on a broadcast channel: focus,
 * dock and ping; it asks to go back with `putBack`, and says when it goes away.
 * The owner hears both through `onChatReturn`.
 */
export function browserWorkspaceHost(scope: string, token: string, chat?: ChatTarget, notifies = false): WorkspaceHost & { putBack?(): Promise<void> } {
  const attention = notifies ? browserAttention() : {};
  const channel = new BroadcastChannel(`lazybox-views:${scope}`);
  const waiting = new Map<string, (value: { ok: boolean; error?: string }) => void>();
  const windows = new Map<string, Window>();
  const detached = new Map<string, Window>();
  const opening = new Map<string, Promise<void>>();
  const current = currentDetachedKey(new URLSearchParams(location.search));
  channel.onmessage = event => {
    const value = event.data;
    if (!value || typeof value.requestId !== 'string') return;
    if (value.reply) { waiting.get(value.requestId)?.(value); return; }
    if (value.action === 'focus-detached' && current && value.detachedKey === current) {
      window.focus();
      channel.postMessage({ requestId: value.requestId, reply: true, ok: true });
      return;
    }
    if (value.action === 'return' || value.action === 'leaving') { if (!chat) returned(value); return; }
    if (!chat || value.panelId !== chat.panelId) return;
    if (value.action === 'ping') { channel.postMessage({ requestId: value.requestId, reply: true, ok: true }); return; }
    if (value.action === 'focus' && (value.sessionId !== chat.sessionId || value.collectionId !== chat.collectionId)) {
      channel.postMessage({ requestId: value.requestId, reply: true, ok: false, error: 'An existing chat window has another target. Bring it back before retargeting.' }); return;
    }
    if (value.action !== 'focus' && value.action !== 'dock') return;
    channel.postMessage({ requestId: value.requestId, reply: true, ok: true });
    if (value.action === 'dock') window.close(); else window.focus();
  };
  // A chat window going away (closed, or reloading): its owner checks a moment later whether it is still there.
  let putting = false;
  if (chat) window.addEventListener('pagehide', () => { if (!putting) channel.postMessage({ requestId: crypto.randomUUID(), action: 'leaving', panelId: chat.panelId, collectionId: chat.collectionId }); }, { once: true });
  window.addEventListener('pagehide', () => channel.close(), { once: true });
  const reopened = new Map<string, number>();
  const returnListeners = new Set<(request: ChatReturn) => void>();
  const emit = (request: ChatReturn) => { for (const listener of returnListeners) listener(request); };
  function returned(value: { action: string; panelId?: unknown; collectionId?: unknown }) {
    if (typeof value.panelId !== 'string') return;
    const panelId = value.panelId, collectionId = typeof value.collectionId === 'string' ? value.collectionId : '';
    if (value.action === 'return') { windows.delete(panelId); window.focus(); emit({ panelId, collectionId, reason: 'put-back' }); return; }
    // Gone, or only reloading: a reloaded window answers again once it is up. One
    // opened again for this panel meanwhile is a new window, not the one that left.
    const left = Date.now();
    setTimeout(() => void request('ping', { panelId }, 1500).then(open => { if (!open && !((reopened.get(panelId) ?? 0) >= left)) emit({ panelId, collectionId, reason: 'closed' }); }), 300);
  }
  // A chat window this page opened, closed by the person.
  const watch = setInterval(() => {
    for (const [panelId, child] of windows) if (child.closed) { windows.delete(panelId); emit({ panelId, collectionId: '', reason: 'closed' }); }
    for (const [key, child] of detached) if (child.closed) detached.delete(key);
  }, 500);
  window.addEventListener('pagehide', () => clearInterval(watch), { once: true });
  const request = (action: string, target: (Partial<ChatTarget> & { panelId: string }) | { detachedKey: string }, wait = 250): Promise<boolean> => new Promise((resolve, reject) => {
    const requestId = crypto.randomUUID();
    const timer = setTimeout(() => { waiting.delete(requestId); resolve(false); }, wait);
    waiting.set(requestId, value => { clearTimeout(timer); waiting.delete(requestId); if (value.ok) resolve(true); else reject(new Error(value.error)); });
    channel.postMessage({ requestId, action, ...target });
  });
  const openDetached = (key: string, search: Record<string, string>, blocked: string): Promise<void> => {
    if (key === current) {
      window.focus();
      return Promise.resolve();
    }
    const existing = detached.get(key);
    if (existing && !existing.closed) {
      existing.focus();
      return Promise.resolve();
    }
    const pending = opening.get(key);
    if (pending) return pending;
    const open = async () => {
      // A window can belong to another tab or predate this opener's reload.
      if (await request('focus-detached', { detachedKey: key })) return;
      const url = new URL(location.href);
      url.search = new URLSearchParams(search).toString();
      url.hash = new URLSearchParams({ token }).toString();
      const child = window.open(url, `lazybox-${scope}-${encodeURIComponent(key)}`);
      if (!child) throw new Error(blocked);
      detached.set(key, child);
      child.focus();
    };
    const result = open().finally(() => opening.delete(key));
    opening.set(key, result);
    return result;
  };
  return {
    ...attention,
    ...(notifies ? { runners: browserRunners() } : {}),
    openWorkspace(collectionId) {
      return openDetached(detachedKey('workspace', collectionId),
        { view: 'workspace', collection: collectionId, workspaceWindow: '1' },
        'The workspace window was blocked by the browser');
    },
    async openSignIn(value) {
      const url=new URL(value);
      if (url.protocol!=='https:' || url.username || url.password) throw new Error('Invalid sign-in URL');
      const opened=window.open(url.href,'_blank','noopener,noreferrer');
      // Browsers may return null for a successful noopener navigation.
      void opened;
    },
    async openChat(target) {
      // A window this panel had before is not this one: its closing says nothing about the new one.
      reopened.set(target.panelId, Date.now()); windows.delete(target.panelId);
      if (await request('focus', target)) return;
      const url = new URL(location.href);
      url.search = new URLSearchParams({ view: 'chat', panel: target.panelId, collection: target.collectionId, session: target.sessionId }).toString();
      url.hash = new URLSearchParams({ token }).toString();
      const child = window.open(url, `chat-${target.panelId}`);
      if (!child) throw new Error('The chat window was blocked by the browser');
      windows.set(target.panelId, child); child.focus();
    },
    openMission(missionId) {
      return openDetached(detachedKey('mission', '', missionId), {view: 'mission', mission: missionId}, 'The Mission window was blocked by the browser');
    },
    openArtifact(target) {
      return openDetached(detachedKey('artifact', target.collectionId, target.artifactId),
        { view: 'artifact', collection: target.collectionId, artifact: target.artifactId },
        'The artifact window was blocked by the browser');
    },
    openWebWindow(target) {
      return openDetached(detachedKey('web', target.collectionId, target.webId),
        { view: 'web', web: target.webId, url: target.url, collection: target.collectionId },
        'The web window was blocked by the browser');
    },
    async dockChat(panelId) {
      windows.delete(panelId);
      // A window that does not answer is gone already (closed, or not reopened after a reload): the chat comes back all the same.
      await request('dock', { panelId });
      window.focus();
    },
    onChatReturn(listener) { returnListeners.add(listener); return () => { returnListeners.delete(listener); }; },
    chatWindowOpen: panelId => request('ping', { panelId }, 600),
    ...(chat ? {
      async putBack() {
        putting = true;
        channel.postMessage({ requestId: crypto.randomUUID(), action: 'return', panelId: chat.panelId, collectionId: chat.collectionId });
        window.close();
      },
    } : {}),
  };
}

/**
 * Web notifications for the browser client. A click focuses this tab and
 * opens the conversation; the badge is the installed-app badge where the
 * browser has one, and the tab title everywhere.
 */
function browserAttention(): AttentionHost {
  const listeners = new Set<(destination: AttentionDestination) => void>();
  const title = document.title;
  const permission = (): NotificationPermission => typeof Notification === 'undefined' ? 'unsupported' : Notification.permission;
  return {
    async notifyAttention(notice) {
      if (permission() !== 'granted') throw new Error('Check notification permission in site settings.');
      const shown = new Notification(notice.title, { body: notice.body, tag: `lazybox:${notice.key}` });
      shown.onclick = () => {
        window.focus(); shown.close();
        if (notice.sessionId) for (const listener of listeners) listener({ collectionId: notice.collectionId, sessionId: notice.sessionId, ...(notice.runner ? { runner: notice.runner } : {}) });
      };
    },
    async setAttentionBadge(count) {
      document.title = count ? `(${count}) ${title}` : title;
      const badge = navigator as Navigator & { setAppBadge?(count: number): Promise<void>; clearAppBadge?(): Promise<void> };
      try { if (count) await badge.setAppBadge?.(count); else await badge.clearAppBadge?.(); } catch { /* Not an installed app. */ }
    },
    onAttentionOpen(listener) { listeners.add(listener); return () => { listeners.delete(listener); }; },
    async notificationPermission() { return permission(); },
    async requestNotificationPermission() { return permission() === 'unsupported' ? 'unsupported' : await Notification.requestPermission(); },
  };
}

/**
 * Other Runners for the browser client (MULTI_RUNNER.md): whatever serves this
 * page may list them at `/__lazybox/runners`, each behind a path of this same
 * origin, so the page never calls another origin and nothing crosses it. A
 * server that does not (Vite on its own) answers 404 once and the page shows
 * its one Runner.
 */
function browserRunners(): RunnerDirectoryHost {
  let unsupported = false;
  return {
    async list() {
      if (unsupported) return [];
      const response = await fetch('/__lazybox/runners', { cache: 'no-store', headers: { Accept: 'application/json' } });
      if (response.status === 404 || !(response.headers.get('Content-Type') || '').includes('application/json')) { unsupported = true; return []; }
      if (!response.ok) throw new Error(`The Runner list answered ${response.status}`);
      const value = await response.json() as { runners?: RunnerListing[] };
      // Same origin only: a listed Runner is a path of this page's origin.
      return (Array.isArray(value.runners) ? value.runners : []).flatMap(runner => {
        if (!runner.url) return [runner];
        const url = new URL(runner.url, location.origin);
        return url.origin === location.origin ? [{ ...runner, url: url.href.replace(/\/+$/, '') }] : [];
      });
    },
    // Runners on other computers, when this page's server runs `lazybox
    // remote` for it (the fixture server does; the desktop app uses its host).
    async sshHosts() {
      const response = await fetch('/__lazybox/remote/hosts', { cache: 'no-store', headers: { Accept: 'application/json' } });
      if (!response.ok) throw new Error('This page cannot add computers: use the desktop app, or `lazybox remote add <host>` in a terminal.');
      const value = await response.json() as { hosts?: SshHost[] };
      return Array.isArray(value.hosts) ? value.hosts : [];
    },
    async addComputer(host, onStep, options) {
      const response = await fetch('/__lazybox/remote/add', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ host, name: options?.name || '' }) });
      if (!response.ok || !response.body) throw new Error('This page cannot add computers: use the desktop app, or `lazybox remote add <host>` in a terminal.');
      const reader = response.body.getReader(), decoder = new TextDecoder();
      let buffer = '', failure = '', done = false;
      const take = (line: string) => {
        if (!line.trim()) return;
        const value = JSON.parse(line) as AddComputerStep & { error?: string; done?: boolean };
        if (value.step) onStep(value);
        else if (value.error) failure = value.error;
        else if (value.done) done = true;
      };
      for (;;) {
        const { value, done: end } = await reader.read();
        if (end) break;
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n'); buffer = lines.pop() || '';
        lines.forEach(take);
      }
      take(buffer);
      if (failure) throw new Error(failure);
      if (!done) throw new Error('Adding the computer stopped before it finished.');
    },
    async removeComputer(name) {
      const response = await fetch('/__lazybox/remote/remove', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name }) });
      if (!response.ok) throw new Error(await response.text() || 'Could not remove it');
    },
  };
}

/** A web window's page going back to the main window (Move back to the workspace). */
export function dockWebPage(scope: string, url: string) {
  const channel = new BroadcastChannel(`lazybox-web:${scope}`);
  channel.postMessage({ url }); channel.close();
}
export function onDockedWebPage(scope: string, open: (url: string) => boolean) {
  const channel = new BroadcastChannel(`lazybox-web:${scope}`);
  channel.onmessage = event => { if (typeof event.data?.url === 'string' && open(event.data.url)) window.focus(); };
  window.addEventListener('pagehide', () => channel.close(), { once: true });
}
