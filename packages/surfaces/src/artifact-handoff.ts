import type { Artifact } from '@lazybox/protocol';

const digestPattern = /^[a-f0-9]{64}$/;
const mediaTypes = new Map([['markdown','text/markdown'],['html','text/html'],['json','application/json']]);

// Only immutable identity and version fields travel with the body. The
// current title and kind can change independently of this version.
export async function artifactHandoff(runnerId: string, artifact: Artifact, number: number, content: string) {
  const version = artifact.versions.find(v => v.number === number);
  const parent = artifact.versions.find(v => v.number === number - 1);
  const mediaType = mediaTypes.get(artifact.format);
  if (!runnerId || !artifact.collectionId || !artifact.id || !version || !mediaType || number < 1 ||
      (number > 1 && (!parent || !digestPattern.test(parent.digest)))) {
    throw new Error('The revision or its origin is unavailable. Reopen the artifact and try again.');
  }
  const bytes = new TextEncoder().encode(content);
  const hash = await crypto.subtle.digest('SHA-256', bytes);
  const sha256 = Array.from(new Uint8Array(hash), byte => byte.toString(16).padStart(2,'0')).join('');
  if (sha256 !== version.digest || BigInt(bytes.length) !== version.size) {
    throw new Error('The content does not match the selected revision. Reload before exporting.');
  }
  return {
    schema: 'artifact-handoff.v1',
    origin: {runnerId, collectionId: artifact.collectionId, artifactId: artifact.id, version: number},
    parent: parent && number > 1 ? {version: parent.number, sha256: parent.digest} : null,
    currentMetadata: {title: artifact.title, kind: artifact.kind},
    revision: {authorKind: version.author?.kind || 'unknown', createdAtUnixMillis: String(version.createdAtUnixMillis),
      format: artifact.format, mediaType, schema: version.schema || null, sha256, size: bytes.length},
    content,
  };
}
