/**
 * A PDF's first page as a picture, drawn in this window: the file goes
 * nowhere. pdf.js parses it in a worker, loaded only when there is a PDF to
 * show; nothing in the file runs (no scripts, no XFA), and one that is slow
 * or broken has no picture rather than holding up the rest.
 */
export type PdfPage = { image: Blob; pages: number };

/** The longest edge of the picture: sharp in the hover preview, small to keep. */
const PAGE_EDGE = 1200;
/** How long one PDF may take to open and draw. */
const DEADLINE_MS = 15_000;
/** The largest picture inside a PDF that is decoded; a larger one is left out. */
const MAX_IMAGE_PIXELS = 40_000_000;

// One at a time: several PDFs at once each hold their pages and fonts in memory.
let last: Promise<unknown> = Promise.resolve();

/** Draws the first page of `file`; rejects when it cannot (damaged, protected by a password, too slow). */
export function pdfFirstPage(file: Blob, signal?: AbortSignal): Promise<PdfPage> {
  const page = last.then(() => { signal?.throwIfAborted(); return draw(file, signal); });
  last = page.catch(() => {});
  return page;
}

let library: Promise<typeof import('pdfjs-dist')> | undefined;
// The legacy build: the desktop app runs in the WebKit of macOS 12 and later.
function load() {
  library ??= Promise.all([import('pdfjs-dist/legacy/build/pdf.min.mjs'), import('pdfjs-dist/legacy/build/pdf.worker.min.mjs?url')]).then(([pdf, worker]) => {
    pdf.GlobalWorkerOptions.workerSrc = worker.default;
    return pdf;
  });
  library.catch(() => { library = undefined; });
  return library;
}

async function draw(file: Blob, signal?: AbortSignal): Promise<PdfPage> {
  const { getDocument, VerbosityLevel } = await load();
  const data = new Uint8Array(await file.arrayBuffer());
  signal?.throwIfAborted();
  const task = getDocument({ data, enableXfa: false, useWasm: false, maxImageSize: MAX_IMAGE_PIXELS, verbosity: VerbosityLevel.ERRORS });
  let timer: ReturnType<typeof setTimeout> | undefined, abort: (() => void) | undefined;
  const stopped = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new Error('This PDF took too long to draw')), DEADLINE_MS);
    abort = () => reject(signal!.reason);
    signal?.addEventListener('abort', abort);
  });
  const drawn = (async () => {
    const pdf = await task.promise;
    const page = await pdf.getPage(1);
    const natural = page.getViewport({ scale: 1 });
    const viewport = page.getViewport({ scale: PAGE_EDGE / Math.max(natural.width, natural.height) });
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, Math.round(viewport.width)); canvas.height = Math.max(1, Math.round(viewport.height));
    await page.render({ canvas, viewport, background: '#ffffff' }).promise;
    const image = await new Promise<Blob | null>(resolve => canvas.toBlob(resolve, 'image/png'));
    if (!image) throw new Error('This PDF could not be drawn');
    return { image, pages: pdf.numPages };
  })();
  drawn.catch(() => {}); // Destroying the task after a stop rejects it too.
  try {
    return await Promise.race([drawn, stopped]);
  } finally {
    clearTimeout(timer);
    if (abort) signal?.removeEventListener('abort', abort);
    // Ends the PDF's worker, whatever it is doing.
    void task.destroy().catch(() => {});
  }
}
