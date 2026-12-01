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
/** How long a worker may take to finish cleanly before it is stopped anyway. */
const GOODBYE_MS = 500;
/** The largest picture inside a PDF that is decoded; a larger one is left out. */
const MAX_IMAGE_PIXELS = 40_000_000;

// One at a time: several PDFs at once each hold their pages and fonts in memory.
type Job = { urgent: boolean; run(): Promise<void> };
const waiting: Job[] = [];
let drawing = false;
async function next() {
  if (drawing) return;
  drawing = true;
  try { for (let job = waiting.shift(); job; job = waiting.shift()) await job.run(); } finally { drawing = false; }
}

// Not signal.throwIfAborted() or signal.reason: the WebKit macOS 12 came with has neither.
const aborted = () => new DOMException('This PDF is no longer needed', 'AbortError');

/**
 * Draws the first page of `file`; rejects when it cannot (damaged, protected
 * by a password, too slow) or `signal` aborts, at once even while it waits its
 * turn. An `urgent` one (being attached now) goes before those that are not.
 */
export function pdfFirstPage(file: Blob, { signal, urgent = false }: { signal?: AbortSignal; urgent?: boolean } = {}): Promise<PdfPage> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) { reject(aborted()); return; }
    const job: Job = { urgent, run: () => { signal?.removeEventListener('abort', leave); return draw(file, signal).then(resolve, reject); } };
    const leave = () => { const at = waiting.indexOf(job); if (at >= 0) waiting.splice(at, 1); reject(aborted()); };
    signal?.addEventListener('abort', leave, { once: true });
    const after = urgent ? waiting.findIndex(other => !other.urgent) : -1;
    waiting.splice(after < 0 ? waiting.length : after, 0, job);
    void next();
  });
}

type Library = { pdf: typeof import('pdfjs-dist'); workerUrl: string };
let library: Promise<Library> | undefined;
// The legacy build: the desktop app runs in the WebKit of macOS 12 and later.
function load() {
  library ??= Promise.all([import('pdfjs-dist/legacy/build/pdf.min.mjs'), import('pdfjs-dist/legacy/build/pdf.worker.min.mjs?url')])
    .then(([pdf, worker]) => ({ pdf, workerUrl: worker.default }));
  library.catch(() => { library = undefined; });
  return library;
}

/** The decoders, character maps and fonts Lazybox ships for pdf.js (scripts/pdf-assets.mjs). */
const asset = (folder: string) => new URL(`./pdf-assets/${folder}/`, document.baseURI).href;

/** pdf.js names a PDF's fonts after it (g_d0_f1). */
function releaseFonts(prefix: string) {
  for (const face of [...document.fonts]) if (face.family.replace(/["']/g, '').startsWith(prefix)) document.fonts.delete(face);
}

async function draw(file: Blob, signal?: AbortSignal): Promise<PdfPage> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let ended = false, loaded = false, opened = false;
  let worker: Worker | undefined, destroy: (() => Promise<void>) | undefined, fonts = '';
  let stop!: (reason: unknown) => void;
  // Covers everything waited for, loading pdf.js too: a stall anywhere must not hold up the next PDF.
  const stopped = new Promise<never>((_, reject) => { stop = reject; });
  const abort = () => stop(aborted());
  timer = setTimeout(() => stop(new Error('This PDF took too long to draw')), DEADLINE_MS);
  signal?.addEventListener('abort', abort);
  // Between slices of drawing, a real task, so typing, painting and the
  // deadline get their turn. Not an animation frame: a hidden window has none.
  const turns = new MessageChannel();
  let resume: (() => void) | undefined;
  turns.port1.onmessage = () => { const go = resume; resume = undefined; if (!ended) go?.(); };
  const drawn = (async () => {
    const { pdf: { getDocument, PDFWorker, VerbosityLevel }, workerUrl } = await load();
    loaded = true;
    const data = new Uint8Array(await file.arrayBuffer());
    if (ended) throw aborted();
    // Our own worker, so it can be stopped: pdf.js asks its worker to finish
    // and waits, which a busy one never answers. It also never falls back to
    // parsing the file in the window.
    worker = new Worker(workerUrl, { type: 'module' });
    worker.addEventListener('error', () => { if (!opened) stop(new Error('The PDF worker could not start')); });
    const port = PDFWorker.create({ port: worker, verbosity: VerbosityLevel.ERRORS });
    const task = getDocument({
      data, worker: port, enableXfa: false, maxImageSize: MAX_IMAGE_PIXELS, verbosity: VerbosityLevel.ERRORS,
      useWasm: false, wasmUrl: asset('wasm'), cMapUrl: asset('cmaps'), cMapPacked: true, standardFontDataUrl: asset('standard_fonts'),
    });
    fonts = `g_${task.docId}_`;
    destroy = () => task.destroy().finally(() => port.destroy());
    const pdf = await task.promise;
    opened = true;
    const page = await pdf.getPage(1);
    const natural = page.getViewport({ scale: 1 });
    const viewport = page.getViewport({ scale: PAGE_EDGE / Math.max(natural.width, natural.height) });
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, Math.round(viewport.width)); canvas.height = Math.max(1, Math.round(viewport.height));
    const render = page.render({ canvas, viewport, background: '#ffffff', intent: 'print' });
    render.onContinue = (go: () => void) => { resume = go; turns.port2.postMessage(null); };
    await render.promise;
    const image = await new Promise<Blob | null>(resolve => canvas.toBlob(resolve, 'image/png'));
    if (!image) throw new Error('This PDF could not be drawn');
    return { image, pages: pdf.numPages };
  })();
  drawn.catch(() => {}); // Destroying the task after a stop rejects it too.
  stopped.catch(() => {});
  try {
    return await Promise.race([drawn, stopped]);
  } finally {
    ended = true;
    clearTimeout(timer);
    signal?.removeEventListener('abort', abort);
    turns.port1.close();
    if (!loaded) library = undefined; // Asked for again by the next PDF.
    // The worker ends whether or not it can answer. pdf.js lets the PDF's
    // fonts go only after an answer, so they are let go here too.
    const goodbye = new Promise(resolve => setTimeout(resolve, GOODBYE_MS));
    void Promise.race([destroy?.().catch(() => {}), goodbye]).then(() => { worker?.terminate(); if (fonts) releaseFonts(fonts); });
  }
}
