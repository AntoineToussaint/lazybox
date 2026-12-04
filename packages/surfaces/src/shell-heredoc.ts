/** A shell command that passes a heredoc to an interpreter on standard input. */
const launcher = [
  // Restrict prefixes to launchers and a directory change; quoted prose is not a command.
  /^[ \t]*(?:cd[ \t]+(?:[^\s;&|'"\x60]+|'[^'\n]*'|"[^"\n]*")[ \t]*&&[ \t]*)?/.source,
  /(?:(?:uv|poetry)[ \t]+run[ \t]+|sudo[ \t]+|env[ \t]+(?:\w+=[^\s;&|]+[ \t]+)*|ssh[ \t]+[\w.@-]+[ \t]+|docker[ \t]+exec[ \t]+(?:-[it]+[ \t]+)*[\w.-]+[ \t]+)*/.source,
].join('');
export const pythonCommand = new RegExp(launcher + /(?:[\w./-]+\/)?python(?:\d+(?:\.\d+)?)?[ \t]+-c[ \t]+(?:'([^'\n]*)'|"([^"\\$`\n]*)")[ \t]*\r?$/.source, 'm');
export const interpreterHeredoc = new RegExp(launcher +
  /(?:[\w./-]+\/)?(python(?:\d+(?:\.\d+)?)?|node|ruby|bash|sh|zsh)(?:[ \t]+-[\w-]*)*[ \t]*<<(-?)[ \t]*(["']?)([A-Za-z_][\w-]*)\3[ \t]*(?:#.*)?\r?$/.source, 'm');

export function heredocLanguage(interpreter: string): string {
  if (interpreter.startsWith('python')) return 'python';
  if (interpreter === 'node') return 'javascript';
  if (interpreter === 'ruby') return 'ruby';
  return 'bash';
}
