/** A shell command that passes a heredoc to an interpreter on standard input. */
export const interpreterHeredoc = /^([ \t]*)(?:[\w./-]+\/)?(python(?:\d+(?:\.\d+)?)?|node|ruby|bash|sh|zsh)(?:[ \t]+-[\w-]*)*[ \t]*<<(-?)[ \t]*(["']?)([A-Za-z_][\w-]*)\4[ \t]*(?:#.*)?\r?$/m;

export function heredocLanguage(interpreter: string): string {
  if (interpreter.startsWith('python')) return 'python';
  if (interpreter === 'node') return 'javascript';
  if (interpreter === 'ruby') return 'ruby';
  return 'bash';
}
