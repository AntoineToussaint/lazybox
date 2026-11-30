// What pdf.js reads at runtime, relative to `pdf-assets/` (pdf-page.ts): its
// decoders for scanned pages (JPEG 2000, JBIG2, fax) as plain JavaScript, so
// the content policy needs no WebAssembly; CJK character maps; and the
// standard fonts a PDF may leave out. With their licences.
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { viteStaticCopy } from 'vite-plugin-static-copy';

export function pdfAssets() {
  const root = dirname(fileURLToPath(import.meta.resolve('pdfjs-dist/package.json')));
  const copy = (files, folder) => ({ src: join(root, folder, files), dest: `pdf-assets/${folder}`, rename: { stripBase: true } });
  return viteStaticCopy({ targets: [copy('*_nowasm_fallback.js', 'wasm'), copy('LICENSE_*', 'wasm'), copy('*', 'cmaps'), copy('*', 'standard_fonts')] });
}
