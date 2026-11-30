/// <reference types="vite/client" />
// pdf.js types only its main entry; its legacy build is the same API.
declare module 'pdfjs-dist/legacy/build/pdf.min.mjs' { export * from 'pdfjs-dist'; }
