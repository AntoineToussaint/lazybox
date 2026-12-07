import type { Page } from 'playwright-core';

export type LoginField = { origin: string; field: 'username' | 'password'; value: string };

/** Check the live document and write in one browser task, without submitting. */
export async function fillLoginField(page: Page, request: LoginField): Promise<void> {
  if (!request.origin.startsWith('https://') || new URL(page.url()).origin !== request.origin) {
    throw new Error('The login site changed.');
  }
  const filled = await page.evaluate(({ origin, field, value }) => {
    if (window.location.origin !== origin) return false;
    let doc: Document = document;
    while (doc.activeElement instanceof doc.defaultView!.HTMLIFrameElement) {
      const nested = (doc.activeElement as HTMLIFrameElement).contentDocument;
      if (!nested || nested.location.origin !== origin) return false;
      doc = nested;
    }
    const element = doc.activeElement;
    const win = doc.defaultView;
    if (!win || !(element instanceof win.HTMLInputElement) || element.disabled || element.readOnly) return false;
    if (field === 'password' ? element.type !== 'password' :
        field !== 'username' || !['email', 'text'].includes(element.type)) return false;
    // Use the native setter so controlled inputs observe the subsequent input event.
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')?.set;
    if (!setter) return false;
    setter.call(element, value);
    element.dispatchEvent(new win.Event('input', { bubbles: true }));
    return true;
  }, request).catch(() => false);
  if (!filled) throw new Error('Select the matching login field on this site.');
}
