import type { Face, GrayFrame } from './face-detector';

// Match a small upper-face patch against nearby positions in the current
// detector image. Keep the last confirmed template fixed across misses so
// a moving background cannot gradually become the reference.
const columns = 14, rows = 10, samples = columns * rows;

function patch(frame: GrayFrame, face: Face, target: Float32Array) {
  const {gray, width, height, scale} = frame;
  const size = face.size * scale;
  const left = face.x * scale - size * .38, top = face.y * scale - size * .32;
  if (left < 0 || top < 0 || Math.round(left + size * .76) >= width || Math.round(top + size * .54) >= height) return false;
  let sum = 0, squares = 0, n = 0;
  for (let y = 0; y < rows; y++) {
    const offset = Math.round(top + y * size * .54 / (rows - 1)) * width;
    for (let x = 0; x < columns; x++) {
      const value = gray[offset + Math.round(left + x * size * .76 / (columns - 1))];
      target[n++] = value;
      sum += value;
      squares += value * value;
    }
  }
  const mean = sum / samples;
  const norm = Math.sqrt(squares - sum * mean);
  if (norm < 6 * Math.sqrt(samples)) return false;
  for (let i = 0; i < samples; i++) target[i] = (target[i] - mean) / norm;
  return true;
}

export function headMotion() {
  const reference = new Float32Array(samples), current = new Float32Array(samples);
  let ready = false;
  return {
    confirm(frame: GrayFrame, face: Face) {
      ready = patch(frame, face, reference);
    },
    follow(frame: GrayFrame, last: Face): Face | undefined {
      if (!ready) return;
      let best: Face | undefined;
      let score = .72;
      const search = (origin: Face, step: number, radius: number, sizes: number[]) => {
        for (const size of sizes) {
          for (let y = -radius; y <= radius; y++) for (let x = -radius; x <= radius; x++) {
            const candidate = { x: origin.x + step*x, y: origin.y + step*y, size };
            if (!patch(frame, candidate, current)) continue;
            let correlation = 0;
            for (let i = 0; i < samples; i++) correlation += current[i] * reference[i];
            const rank = correlation - .15 * Math.hypot(candidate.x-last.x, candidate.y-last.y) / last.size;
            if (rank > score) { best = candidate; score = rank; }
          }
        }
      };
      const step = Math.max(1 / frame.scale, last.size / 20);
      search(last, step, 5, [last.size, last.size * .94, last.size * 1.06]);
      if (best) search(best, step / 3, 2, [best.size]);
      return best;
    },
  };
}
