import { headMotion } from './head-motion';
import type { Face, GrayFrame } from './face-detector';

const distance = (a: Face, b: Face) => Math.hypot(a.x - b.x, a.y - b.y);
const matches = (a: Face, b: Face) =>
  distance(a,b) < .36 * a.size && b.size > .68 * a.size && b.size < 1.45 * a.size;

// Acquire a single centered subject, then follow position and scale. Never
// reacquire a different subject in the middle of an utterance.
export function faceTrack(width: number, height: number, hint?: (message: string) => void) {
  let last: Face | undefined;
  let confirmations = 0;
  const motion = headMotion();
  return (faces: Face[], image?: GrayFrame) => {
    const candidates = faces.filter(face => {
      if (face.size < Math.min(width, height) * .17 || face.size < 80) return false;
      if (last) return matches(last, face);
      return Math.abs(face.x - width/2) < width * .16 && Math.abs(face.y - height/2) < height * .24;
    });
    const detected = candidates.length === 1 ? candidates[0] : undefined;
    const face = detected ?? (image && last && confirmations >= 3 && !candidates.length
      ? motion.follow(image, last) : undefined);
    if (!face) {
      const largest = Math.max(0, ...faces.map(f => f.size));
      hint?.(!faces.length ? 'No face detected. Look straight at the camera or frame manually.'
        : candidates.length > 1 ? 'Several faces detected. Keep just one in the guide.'
        : largest < Math.max(80, Math.min(width, height) * .17) ? 'Face too small. Move closer.'
        : 'Move toward the center of the guide.');
      if (confirmations < 3) { last = undefined; confirmations = 0; }
      return;
    }
    const tracked: Face = last && detected ? {
      x: .55 * last.x + .45 * face.x,
      y: .55 * last.y + .45 * face.y,
      size: .85 * last.size + .15 * face.size,
    } : face;
    // Trim optional padding when the face fits but the padded square would
    // extend past the image. Keep the crop centered on the original track.
    const size = Math.min(Math.round(1.8 * tracked.size), Math.floor(Math.min(
      .95 * Math.min(width, height), 2 * tracked.x, 2 * (width - tracked.x),
      tracked.y / .45, (height - tracked.y) / .55,
    )));
    const x = Math.round(tracked.x - size / 2), y = Math.round(tracked.y - .45 * size);
    // Do not shift the crop onto a neighbor or fall back to the whole frame.
    const overlap = faces.some(other => other !== face && Math.abs(other.x - (x + size/2)) < (size + other.size)/2 &&
          Math.abs(other.y - (y + size/2)) < (size + other.size)/2);
    if (size < 1.2 * tracked.size || x < 0 || y < 0 || x + size > width || y + size > height || overlap) {
      hint?.(overlap ? 'Another face may be in the crop. Keep just one in view.'
        : 'Too close to the edge. Move back and center your face.');
      if (confirmations < 3) { last = undefined; confirmations = 0; }
      return;
    }
    if (image && detected) motion.confirm(image, tracked);
    last = tracked;
    confirmations++;
    if (confirmations < 3) hint?.('Face found. Hold still…');
    if (confirmations >= 3) return {x, y, size};
  };
}
