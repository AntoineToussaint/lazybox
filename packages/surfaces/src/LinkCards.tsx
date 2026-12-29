import { useEffect, useRef, useState } from 'react';
import { Code, ConnectError } from '@lazybox/client-core';
import { loadImage, releaseImage, type LoadedImage } from './attachment-images';
import { Icon } from './Icons';
import { linkLabel } from './link-cards';
import { useRunner } from './RunnerContext';
import './attachments.css';

/** The links pasted into the message being written, each as a card. Removing one leaves the link in the message. */
export function LinkCards({ links, onRemove }: { links: string[]; onRemove(link: string): void }) {
  if (!links.length) return null;
  return <ul className="attached-files link-cards" aria-label="Link previews">
    {links.map(link => <LinkCard key={link} link={link} onRemove={() => onRemove(link)}/>)}
  </ul>;
}

type Preview = { state: 'idle' | 'loading' } | { state: 'failed'; reason: string } | { state: 'ready'; title: string; icon: boolean; image?: LoadedImage };

function failure(error: unknown): string {
  const { code, rawMessage } = ConnectError.from(error);
  if (code === Code.Unimplemented) return 'Update this Runner to preview links';
  return code === Code.InvalidArgument ? rawMessage : 'No preview available';
}

/**
 * One link. The site is contacted only by Show preview, never by a paste or
 * a render: opening an address can use it up (a one-time sign-in link).
 */
function LinkCard({ link, onRemove }: { link: string; onRemove(): void }) {
  const { api } = useRunner();
  const [preview, setPreview] = useState<Preview>({ state: 'idle' });
  const [broken, setBroken] = useState(false);
  const request = useRef<AbortController>(undefined);
  const card = useRef<HTMLLIElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  useEffect(() => () => request.current?.abort(), []);
  const image = preview.state === 'ready' ? preview.image : undefined;
  useEffect(() => image && (() => releaseImage(image)), [image]);
  const show = async () => {
    const controller = new AbortController();
    request.current = controller;
    setPreview({ state: 'loading' });
    try {
      const found = await api.previewLink({ url: link }, { signal: controller.signal, timeoutMs: 15_000 });
      const loaded = found.image.length ? await loadImage(new Blob([found.image as Uint8Array<ArrayBuffer>], { type: found.imageMediaType })) : undefined;
      if (controller.signal.aborted) { if (loaded) releaseImage(loaded); return; }
      // Show preview goes away: the keyboard stays on this card, where one more Enter does nothing.
      if (document.activeElement === button.current) card.current?.focus();
      setBroken(false);
      setPreview({ state: 'ready', title: found.title, icon: found.icon, image: loaded });
    } catch (error) {
      if (!controller.signal.aborted) setPreview({ state: 'failed', reason: failure(error) });
    }
  };
  const { host, path, github } = linkLabel(link);
  const title = preview.state === 'ready' && preview.title ? preview.title : github?.repository ?? host;
  const picture = image && !broken ? image : undefined;
  const detail = preview.state === 'loading' ? 'Loading preview…' : preview.state === 'failed' ? preview.reason
    : preview.state === 'ready' ? (!picture ? `${title === host ? '' : `${host} · `}No picture` : title === host ? path : host) : github?.detail ?? path;
  return <li ref={card} tabIndex={-1} className="attachment-chip box link-card" data-kind="link" data-state={preview.state} title={link}>
    <span className={`link-card-picture${picture && preview.state === 'ready' && !preview.icon ? ' is-image' : ''}`} aria-hidden="true">
      {picture ? <img src={picture.thumb} alt="" decoding="async" draggable={false} onError={() => setBroken(true)}/> : <Icon name={github?.icon ?? 'globe'} size={20}/>}
    </span>
    <span className="attachment-box-text" role="status"><span className="attachment-box-title">{title}</span>{detail && <small>{detail}</small>}</span>
    {preview.state !== 'ready' && <button ref={button} type="button" className="text-button link-card-show" aria-label={`${preview.state === 'failed' ? 'Try again' : 'Show preview'}: ${link}`} title={`Contacts ${host}`}
      aria-disabled={preview.state === 'loading' || undefined} onClick={() => { if (preview.state !== 'loading') void show(); }}>{preview.state === 'failed' ? 'Try again' : 'Show preview'}</button>}
    <button type="button" className="attachment-remove" aria-label={`Remove the card for ${link}`} title="Remove the card (the link stays in your message)"
      onClick={event => { const message = event.currentTarget.closest('form')?.querySelector<HTMLTextAreaElement>('textarea'); onRemove(); message?.focus(); }}><Icon name="close" size={12}/></button>
  </li>;
}
