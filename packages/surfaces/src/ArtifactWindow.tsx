import { useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type Ref } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import type { Artifact, Collection } from '@lazybox/protocol';
import { AppearanceSync } from './appearance/AppearanceSync';
import { bindings, displayBinding } from './actions';
import { useKeyboardAction, useKeyboardNavigation, useKeymap } from './keyboard';
import { ArtifactCompanion } from './ArtifactCompanion';
import { useChordKeys } from './CommandCenter';
import { ArtifactRowBody, artifactMatches } from './ArtifactsPanel';
import { Icon } from './Icons';
import { useArtifactWindowRequests } from './navigate-requests';
import { Resizer } from './Resizer';
import { SPLITS } from './resizable-model';
import { AttentionScope } from './useAttention';
import { useArtifacts } from './useArtifacts';
import { RunnerProvider, useRunner, type RunnerConnection } from './RunnerContext';
import { preferenceKey } from './view-state';
import './artifacts.css';

type ArtifactView = { collectionId: string; artifactId: string; viewState?: ViewStateStore };

/** Too narrow to share: the page keeps its reading width, and the list covers it while open. */
const NARROW = '(max-width: 1023px)';

/**
 * An artifact in its own window: the page (with its companion chat), and a
 * list of every artifact of its workspace beside it (hidden, its button leads
 * the page's toolbar; narrower than 1024 px, it covers the page). A row shows that
 * artifact in this window; the window stays the one of the artifact it was
 * opened for, and opening that artifact again from elsewhere shows it again.
 */
export function ArtifactWindow({ connection, ...view }: ArtifactView & { connection: RunnerConnection }) {
  return <RunnerProvider connection={connection}><AppearanceSync store={view.viewState}/><div className="artifact-window workspace-shell"><AttentionScope root={view.viewState?.root}><StandalonePage key={view.collectionId + '/' + view.artifactId} {...view}/></AttentionScope></div></RunnerProvider>;
}

/** Whether the list is shown on a wide window: this window's choice, else the last one made in any artifact window. */
function useListShown(viewState: ViewStateStore | undefined) {
  const keys = viewState ? { window: `${viewState.key}:artifact-list`, shared: preferenceKey(viewState, 'artifact-window.list') } : undefined;
  const [shown, setShownState] = useState(() => {
    try { return (keys ? viewState!.getItem(keys.window) ?? viewState!.getItem(keys.shared) : localStorage.getItem('lazybox:artifact-window.list')) !== 'hidden'; } catch { return true; }
  });
  const setShown = (next: boolean) => {
    setShownState(next);
    const text = next ? 'shown' : 'hidden';
    try { if (keys) { viewState!.setItem(keys.window, text); viewState!.setItem(keys.shared, text); } else localStorage.setItem('lazybox:artifact-window.list', text); } catch { /* a convenience */ }
  };
  return [shown, setShown] as const;
}

function useNarrow() {
  const [narrow, setNarrow] = useState(() => typeof matchMedia === 'function' && matchMedia(NARROW).matches);
  useEffect(() => {
    if (typeof matchMedia !== 'function') return;
    const query = matchMedia(NARROW), change = () => setNarrow(query.matches);
    query.addEventListener('change', change);
    return () => query.removeEventListener('change', change);
  }, []);
  return narrow;
}

function StandalonePage({ collectionId, artifactId: own, viewState }: ArtifactView) {
  useKeyboardNavigation(viewState);
  const { api, connection } = useRunner();
  const root = viewState?.root || connection.baseUrl;
  const [collection, setCollection] = useState<Collection>();
  useEffect(() => {
    const control = new AbortController();
    void api.getCollection({ collectionId }, { signal: control.signal, timeoutMs: 10000 }).then(result => { if (!control.signal.aborted) setCollection(result.collection); }, () => {});
    return () => control.abort();
  }, [api, collectionId]);
  /** The artifact shown: the window's own until a row of the list chooses another; '' once the shown one is deleted and none is left. */
  const [artifactId, setArtifactId] = useState(own);
  const { artifacts, retired, loaded } = useArtifacts(collectionId);
  const current = artifacts.find(a => a.id === artifactId) || retired.find(a => a.id === artifactId);
  useEffect(() => {
    const where = collection ? ` · ${collection.name}` : '';
    document.title = current ? `${current.title}${where}` : `Artifact${where}`;
  }, [collection, current?.title]);

  const narrow = useNarrow();
  const [wideShown, setWideShown] = useListShown(viewState);
  // Narrow, the list covers the page: it opens when asked and closes once a row is chosen.
  const [overlay, setOverlay] = useState(false);
  const open = narrow ? overlay : wideShown;
  const list = useRef<HTMLElement>(null);
  const returnTo = useRef<Element | null>(null);
  const showRef = useRef<HTMLButtonElement>(null);
  /** Where the focus goes once the list has been shown or hidden: into it, or back where it was (else the button that shows it). */
  const pendingFocus = useRef<'list' | 'back'>(undefined);
  const setOpen = (next: boolean, focus = true) => {
    if (next && !list.current?.contains(document.activeElement)) returnTo.current = document.activeElement;
    if (narrow) setOverlay(next); else setWideShown(next);
    pendingFocus.current = focus ? next ? 'list' : 'back' : undefined;
  };
  useEffect(() => {
    const want = pendingFocus.current;
    pendingFocus.current = undefined;
    if (want === 'list') list.current?.querySelector<HTMLElement>('[role=option][tabindex="0"]')?.focus({ preventScroll: true });
    else if (want === 'back') {
      const back = returnTo.current;
      if (back instanceof HTMLElement && back !== document.body && back.isConnected && !list.current?.contains(back)) back.focus({ preventScroll: true });
      else showRef.current?.focus({ preventScroll: true });
    }
  }, [open]);
  useKeyboardAction('artifacts.sidebar', () => setOpen(!open));
  const keymap = useKeymap(viewState);
  // Chords (⌘B) reach the actions this window handles; it has no command center of its own.
  useChordKeys(keymap);
  const first = bindings(keymap['artifacts.sidebar'])[0];
  const keys = first ? displayBinding(first).join('') : '';

  // A link followed inside the page (a related artifact, a roadmap item) shows that artifact in this window: the list,
  // and the title follow it, the companion stays open beside it, and Back returns to where the link was, at the version it was read at.
  const [trail, setTrail] = useState<{ id: string; version?: number }[]>([]);
  const [focus, setFocus] = useState<{ artifactId: string; version?: number; pinned: boolean; at: number }>();
  const related = (next: { id: string; version?: number }, fromVersion: number) => {
    setTrail(pages => [...pages, { id: artifactId, version: fromVersion }]);
    setFocus(next.version ? { artifactId: next.id, version: next.version, pinned: true, at: Date.now() } : undefined);
    setArtifactId(next.id);
  };
  const back = () => {
    const last = trail.at(-1);
    if (!last) return;
    setTrail(pages => pages.slice(0, -1));
    setFocus({ artifactId: last.id, version: last.version, pinned: true, at: Date.now() });
    setArtifactId(last.id);
  };
  const show = (id: string) => {
    setTrail([]); setFocus(undefined);
    setArtifactId(id);
    if (narrow) setOpen(false, false);
  };
  // This window's own artifact, opened again from another window, is shown again.
  useArtifactWindowRequests(root, request => { if (request.collectionId === collectionId && request.artifactId === own) setArtifactId(own); });

  /** After a delete: the artifact that took its place in the list (the next, else the previous), or none. */
  const neighbour = (id: string) => {
    const index = artifacts.findIndex(a => a.id === id);
    const rest = artifacts.filter(a => a.id !== id);
    return index < 0 ? rest[0] : rest[Math.min(index, rest.length - 1)];
  };
  const deleted = (id: string) => setArtifactId(neighbour(id)?.id || '');
  // The page's own state (its companion's draft and conversation, its reading choices) is per artifact:
  // the window's own keeps the window's keys, another shown here has keys of its own.
  // A link followed from an artifact keeps that artifact's companion (its open conversation and its draft) beside the
  // linked page, so the keys are those of the artifact the reading started from.
  const startId = trail[0]?.id ?? artifactId;
  const pageStore = useMemo(() => !viewState || startId === own ? viewState : { ...viewState, key: `${viewState.key}:shown:${startId}` }, [viewState, startId, own]);

  // Hidden, the list comes back from the first button of the page's toolbar.
  const showButton = !open && <button ref={showRef} type="button" className="artifact-tool artifact-list-toggle" aria-label="Show the artifact list" aria-expanded={false}
    title={keys ? `Show the artifact list (${keys})` : 'Show the artifact list'} onClick={() => setOpen(true)}><Icon name="sidebar" size={14}/></button>;

  if (!collectionId || !own) return <p className="module-empty">This window has no artifact to show.</p>;
  return <div className={`artifact-window-split${open ? ' has-list' : ''}${narrow ? ' is-narrow' : ''}`}>
    {open && <ArtifactWindowList ref={list} artifacts={artifacts} current={current} loaded={loaded} collection={collection}
      keys={keys} overlay={narrow} onShow={show} onHide={() => setOpen(false)}/>}
    {open && !narrow && <Resizer split={SPLITS.artifactWindowList} label="artifact list" store={viewState}/>}
    {open && narrow && <div className="artifact-window-scrim" aria-hidden="true" onClick={() => setOpen(false)}/>}
    <div className="artifact-window-page">
      {artifactId
        ? <ArtifactCompanion key={startId} collectionId={collectionId} artifactId={artifactId} summary={current} collection={collection}
          viewState={pageStore} standalone onDeleted={() => deleted(artifactId)} toolbarStart={showButton}
          onNavigateRelated={related} onBack={trail.length ? back : undefined} focus={focus?.artifactId === artifactId ? focus : undefined}/>
        : <div className="artifact-page is-placeholder">{showButton && <header className="artifact-toolbar">{showButton}</header>}<p className="module-empty">{artifacts.length ? 'Choose an artifact to read it.' : 'This workspace has no artifacts left.'}</p></div>}
    </div>
  </div>;
}

type ListProps = {
  artifacts: Artifact[]; current?: Artifact; loaded: boolean; collection?: Collection;
  onShow(id: string): void; onHide(): void;
  /** The tooltip's shortcut ("⌘B"), '' when none. */ keys: string;
  /** Escape hides it: it covers the page. */ overlay: boolean;
  ref: Ref<HTMLElement>;
};

/** Every artifact of the workspace, the shown one marked; a retired one is listed while it is shown. */
function ArtifactWindowList({ artifacts, current, loaded, collection, keys, overlay, onShow, onHide, ref }: ListProps) {
  const [query, setQuery] = useState('');
  const q = query.trim().toLowerCase();
  const rows = useMemo(() => {
    const listed = current?.retired ? [...artifacts, current] : artifacts;
    return listed.filter(a => artifactMatches(a, q) || a.id === current?.id);
  }, [artifacts, current, q]);
  const rowsRef = useRef<HTMLUListElement>(null);
  const activeListed = rows.some(a => a.id === current?.id);
  // ↑/↓ (or j/k) move through the rows; Escape hides the list where it covers the page.
  const keyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.defaultPrevented || event.nativeEvent.isComposing) return;
    const target = event.target as HTMLElement;
    if (event.key === 'Escape') {
      if (!overlay || (target instanceof HTMLInputElement && target.value)) return;
      event.preventDefault(); event.stopPropagation(); onHide(); return;
    }
    if (target instanceof HTMLInputElement) return;
    const step = event.key === 'ArrowDown' || event.key === 'j' ? 1 : event.key === 'ArrowUp' || event.key === 'k' ? -1 : 0;
    const options = [...rowsRef.current?.querySelectorAll<HTMLElement>('[role=option]') || []];
    if (!step || !options.length) return;
    event.preventDefault();
    const index = options.indexOf(document.activeElement as HTMLElement);
    options[Math.max(0, Math.min(options.length - 1, index + step))].focus();
  };
  return <aside ref={ref} className="artifact-window-list artifacts-list" aria-label="Artifacts of this workspace" onKeyDown={keyDown}>
    <header className="artifacts-list-header">
      <strong title={collection?.name}>{loaded ? `${artifacts.length} artifact${artifacts.length === 1 ? '' : 's'}` : 'Loading…'}{collection && <small> · {collection.name}</small>}</strong>
      <button type="button" className="icon-button" aria-label="Hide the artifact list" aria-expanded title={keys ? `Hide the artifact list (${keys})` : 'Hide the artifact list'} onClick={onHide}><Icon name="sidebar" size={15}/></button>
      {artifacts.length > 4 && <label className="artifacts-search"><Icon name="search" size={13}/><input type="search" placeholder="Filter" aria-label="Filter artifacts" value={query} onChange={event => setQuery(event.target.value)}/></label>}
    </header>
    <ul ref={rowsRef} role="listbox" aria-label="Artifacts" className="artifacts-rows">
      {rows.map((artifact, i) => {
        const active = artifact.id === current?.id;
        return <li key={artifact.id} role="option" aria-selected={active} aria-current={active ? 'page' : undefined} data-artifact-id={artifact.id}
          tabIndex={active || (!activeListed && i === 0) ? 0 : -1} className={`artifact-row${artifact.retired ? ' is-retired' : ''}`}
          onClick={() => onShow(artifact.id)}
          onKeyDown={event => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); onShow(artifact.id); } }}>
          <ArtifactRowBody artifact={artifact}/>
        </li>;
      })}
      {q && !rows.length && <li role="presentation" className="artifacts-none">No artifact matches “{query}”.</li>}
    </ul>
  </aside>;
}
