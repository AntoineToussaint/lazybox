// Local, upright Pico v6 face detection. See pico/README.md for provenance.
export type Face = { x: number; y: number; size: number; strength?: number };
export type GrayFrame = { gray: Uint8Array; width: number; height: number; scale: number };
export type Detect = (frame: HTMLCanvasElement) => { faces: Face[]; image: GrayFrame };

export function faceScanner(model: ArrayBuffer) {
  const bytes = new Int8Array(model), leaves = new Int16Array(model), words = new Int32Array(model);
  const stride = 448, header = 24;
  if (words[0] !== 6 || words[2] !== 6 || words[3] !== 468 || words[4] !== 4096 ||
      words[5] !== 16 || model.byteLength !== header + stride * words[3]) {
    throw new Error('Could not read the local face detector.');
  }

  // Each weak classifier compares six pairs of pixels. Reject a window as
  // soon as its accumulated score falls below the current tree's threshold.
  function score(gray: Uint8Array, width: number, center: number, size: number, horizontal: number) {
    let sum = 0;
    for (let tree = header; tree < bytes.length; tree += stride) {
      let node = 1;
      for (let depth = 0; depth < 6; depth++) {
        const at = tree + 4 * (node - 1);
        const a = center + ((bytes[at] * size) >> 8) * width + ((bytes[at+1] * horizontal) >> 8);
        const b = center + ((bytes[at+2] * size) >> 8) * width + ((bytes[at+3] * horizontal) >> 8);
        node = 2 * node + Number(gray[a] - gray[b] <= bytes[tree + 252 + node]);
      }
      sum += leaves[(tree + 316) / 2 + node - 64];
      if (sum <= words[(tree + 444) / 4]) return 0;
    }
    return (sum - words[words.length - 1]) / words[4];
  }

  return (gray: Uint8Array, width: number, height: number) => {
    const hits: (Face & { score: number })[] = [];
    for (let size = 24; size <= Math.min(width, height); size = Math.round(size * 1.10)) {
      const half = Math.ceil(size / 2), step = Math.max(2, Math.round(size * .045));
      for (let y = half; y <= height - half; y += step) {
        for (let x = half; x <= width - half; x += step) {
          const confidence = score(gray, width, y * width + x, size, size) || score(gray, width, y * width + x, size, -size);
          if (confidence > 0) hits.push({ x, y, size, score: confidence });
        }
      }
    }
    // Adjacent windows at nearby scales vote for the same face.
    hits.sort((a,b) => b.score - a.score);
    const groups: (Face & { votes: number; strength: number })[] = [];
    for (const hit of hits) {
      const match = groups.find(g => Math.hypot(g.x-hit.x, g.y-hit.y) < .4 * g.size);
      if (!match) {
        groups.push({ ...hit, votes: 1, strength: hit.score });
        continue;
      }
      match.votes++;
      match.strength += hit.score;
      const weight = hit.score / match.strength;
      match.x += weight * (hit.x - match.x);
      match.y += weight * (hit.y - match.y);
      match.size += weight * (hit.size - match.size);
    }
    return groups.filter(g => g.votes >= 3);
  };
}

export async function loadFaceDetector(): Promise<Detect> {
  const response = await fetch(new URL('./pico/facefinder.bin', import.meta.url));
  if (!response.ok) throw new Error('Could not load the local face detector.');
  const scan = faceScanner(await response.arrayBuffer());
  const small = document.createElement('canvas');
  const ctx = small.getContext('2d', { willReadFrequently: true });
  if (!ctx) throw new Error('Local face detection unavailable.');
  let gray = new Uint8Array();
  return frame => {
    const scale = Math.min(256 / Math.max(frame.width, frame.height), 1);
    const width = Math.round(frame.width * scale), height = Math.round(frame.height * scale);
    if (small.width !== width || small.height !== height || !gray.length) {
      small.width = width;
      small.height = height;
      gray = new Uint8Array(width * height);
    }
    ctx.drawImage(frame, 0, 0, width, height);
    const rgba = ctx.getImageData(0, 0, width, height).data;
    for (let i = 0; i < gray.length; i++) {
      gray[i] = (77 * rgba[i*4] + 150 * rgba[i*4+1] + 29 * rgba[i*4+2]) >> 8;
    }
    const faces = scan(gray, width, height).map(({x, y, size, strength}) => ({strength,x:x/scale, y:y/scale, size:size/scale}));
    return { faces, image: { gray, width, height, scale } };
  };
}
