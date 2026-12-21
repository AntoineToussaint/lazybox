import { headMotion } from './head-motion';
import type { Face, GrayFrame } from './face-detector';

const distance = (a: Face, b: Face) => Math.hypot(a.x - b.x, a.y - b.y);
const matches = (a: Face, b: Face) =>
  distance(a,b) < .36 * a.size && b.size > .68 * a.size && b.size < 1.45 * a.size;

// Acquire a single centered subject, then follow position and scale. Never
// reacquire a different subject in the middle of an utterance.
export function faceTrack(width: number, height: number, hint?: (message: string) => void) {
  let last: Face | undefined;
  let confirmations = 0, movingFrames = 0;
  const motion = headMotion();
  return (faces: Face[], image?: GrayFrame) => {
    if (!last) movingFrames = 0;
    const candidates = faces.filter(face => {
      if (face.size < Math.min(width, height) * .17 || face.size < 80) return false;
      if (last) return matches(last, face);
      return Math.abs(face.x - width/2) < width * .16 && Math.abs(face.y - height/2) < height * .24;
    });
    const detected = candidates.length === 1 ? candidates[0] : undefined;
    const face = detected ?? (image && last && !candidates.length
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
    // Filter detector jitter, but follow deliberate movement immediately.
    // Otherwise the next valid detection can fall outside the association gate.
    const smooth = (from: number, to: number) => {
      const delta = to - from;
      const gain = Math.min(1, Math.max(.45, Math.abs(delta) / (.14 * face.size)));
      return from + gain * delta;
    };
    const moving = detected && last && distance(last, detected) > .1 * last.size;
    const motionWindow = moving ? 5 : Math.max(0, movingFrames - 1);
    const tracked: Face = last && detected ? {
      x: smooth(last.x, face.x),
      y: smooth(last.y, face.y),
      // Sideways movement changes which detector scales vote on each frame.
      // Keep the zoom steady unless the subject actually approaches or recedes.
      size: motionWindow && Math.abs(face.size - last.size) < .12 * last.size
        ? last.size : .85 * last.size + .15 * face.size,
    } : face;
    // Trim optional padding when the face fits but the padded square would
    // extend past the image. Keep the crop centered on the original track.
    const size = Math.min(Math.round(1.3 * tracked.size), Math.floor(Math.min(
      .95 * Math.min(width, height), 2 * tracked.x, 2 * (width - tracked.x),
      tracked.y / .45, (height - tracked.y) / .55,
    )));
    const x = Math.round(tracked.x - size / 2), y = Math.round(tracked.y - .45 * size);
    // Do not shift the crop onto a neighbor or fall back to the whole frame.
    const overlap = faces.some(other => {
      if (other === face) return false;
      if (motionWindow && confirmations >= 3 && detected && weakDuplicate(detected, other)) return false;
      return Math.abs(other.x - (x + size/2)) < (size + other.size)/2 &&
        Math.abs(other.y - (y + size/2)) < (size + other.size)/2;
    });
    if (size < 1.2 * tracked.size || x < 0 || y < 0 || x + size > width || y + size > height || overlap) {
      hint?.(overlap ? 'Another face may be in the crop. Keep just one in view.'
        : 'Too close to the edge. Move back and center your face.');
      if (confirmations < 3) { last = undefined; confirmations = 0; }
      return;
    }
    if (image && detected) motion.confirm(image, tracked);
    movingFrames = motionWindow;
    last = tracked;
    if (detected) confirmations++;
    if (confirmations < 3) hint?.('Face found. Hold still…');
    if (confirmations >= 3) return {x, y, size};
  };
}

// A few hits can be a passing face or a camera settling exposure. Keep
// acquisition local until the crop is continuously usable. Once uploading,
// keep the original track and require a shorter stable run after a pause.
export function steadyFaceTrack(width: number, height: number, hint: (message: string) => void) {
  let reason = '', pending = '', since = 0, changes = 0;
  const acquire = () => faceTrack(width, height, message => { reason = message; });
  let track = acquire();
  let first = 0, consecutive = 0, last = 0, live = false;
  return (faces: Face[], image: GrayFrame | undefined, now: number, recovering: boolean) => {
    if (now - last > 160) {
      consecutive = 0;
      if (!live) track = acquire();
    }
    last = now;
    const box = track(faces, image);
    if (!live) {
      const message = box ? 'Checking framing…' : reason;
      if (pending !== message) {
        pending = message;
        since = now;
        if (++changes === 5) hint('Tracking is intermittent. Hold steady or choose Frame manually.');
      }
      if (now - since >= 240 && changes) {
        changes = 0;
        hint(message);
      }
    }
    if (!box) {
      if (!live && consecutive) track = acquire();
      consecutive = 0;
      return;
    }
    if (consecutive === 0) first = now;
    consecutive++;
    if (!live && (consecutive < 10 || now - first < 500)) return;
    if (recovering && (consecutive < 5 || now - first < 160)) return;
    live = true;
    return box;
  };
}

// During motion a second, much weaker cluster can straddle the cheek.
// Only discount it against the unique detection matching the existing track.
export function weakDuplicate(face: Face, other: Face) {
  return face.strength !== undefined && other.strength !== undefined &&
    face.strength > 5 * other.strength &&
    Math.min(face.size, other.size) >= .75 * Math.max(face.size, other.size) &&
    distance(face, other) < .75 * Math.max(face.size, other.size);
}
