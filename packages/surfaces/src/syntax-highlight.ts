import hljs from 'highlight.js/lib/core';
import json from 'highlight.js/lib/languages/json';
import bash from 'highlight.js/lib/languages/bash';
import typescript from 'highlight.js/lib/languages/typescript';
import python from 'highlight.js/lib/languages/python';
import go from 'highlight.js/lib/languages/go';
import rust from 'highlight.js/lib/languages/rust';
import yaml from 'highlight.js/lib/languages/yaml';
import diff from 'highlight.js/lib/languages/diff';
import xml from 'highlight.js/lib/languages/xml';
import markdown from 'highlight.js/lib/languages/markdown';
import javascript from 'highlight.js/lib/languages/javascript';
import ruby from 'highlight.js/lib/languages/ruby';
import java from 'highlight.js/lib/languages/java';
import kotlin from 'highlight.js/lib/languages/kotlin';
import swift from 'highlight.js/lib/languages/swift';
import c from 'highlight.js/lib/languages/c';
import cpp from 'highlight.js/lib/languages/cpp';
import csharp from 'highlight.js/lib/languages/csharp';
import php from 'highlight.js/lib/languages/php';
import ini from 'highlight.js/lib/languages/ini';
import css from 'highlight.js/lib/languages/css';
import sql from 'highlight.js/lib/languages/sql';
import protobuf from 'highlight.js/lib/languages/protobuf';
import { detectLanguage } from './attachment-boxes';
import { heredocLanguage, interpreterHeredoc, pythonCommand } from './shell-heredoc';

for (const [name, grammar] of Object.entries({
  json, bash, typescript, python, go, rust, yaml, diff, xml, markdown,
  javascript, ruby, java, kotlin, swift, c, cpp, csharp, php, ini, css, sql, protobuf,
})) hljs.registerLanguage(name, grammar);
hljs.registerAliases(['tsx'], { languageName: 'typescript' });
hljs.registerAliases(['jsx'], { languageName: 'javascript' });
hljs.registerAliases(['sh', 'zsh', 'shell'], { languageName: 'bash' });

const render = (text: string, language: string) => hljs.highlight(text, { language, ignoreIllegals: true }).value;

function highlightCommands(shell: string): string {
  let html = '';
  let cursor = 0;
  for (const match of shell.matchAll(new RegExp(pythonCommand.source, 'gm'))) {
    const body = match[1] ?? match[2];
    const end = match.index + match[0].trimEnd().length - 1;
    const openingQuote = end - body.length - 1;
    const quote = match[1] !== undefined ? '&#x27;' : '&quot;';
    const delimiter = `<span class="hljs-string">${quote}</span>`;
    html += render(shell.slice(cursor, openingQuote), 'bash');
    html += `${delimiter}<span class="language-python">${render(body, 'python')}</span>${delimiter}`;
    cursor = end + 1;
  }
  return html + render(shell.slice(cursor), 'bash');
}

/** Highlight interpreter heredocs independently so quoted delimiters and embedded strings retain their language. */
function highlightShell(text: string): string {
  const openers = new RegExp(interpreterHeredoc.source, 'gm');
  let cursor = 0;
  let html = '';
  for (let opener = openers.exec(text); opener; opener = openers.exec(text)) {
    const start = openers.lastIndex + 1;
    if (start > text.length) break;
    const [, interpreter, stripTabs, , delimiter] = opener;
    const endMarker = new RegExp(`^${stripTabs ? '\\t*' : ''}${delimiter}\\r?$`, 'gm');
    endMarker.lastIndex = start;
    const closer = endMarker.exec(text);
    const end = closer?.index ?? text.length;
    html += highlightCommands(text.slice(cursor, start));
    html += `<span class="language-${heredocLanguage(interpreter)}">${render(text.slice(start, end), heredocLanguage(interpreter))}</span>`;
    cursor = end;
    openers.lastIndex = end;
  }
  return html + highlightCommands(text.slice(cursor));
}

/** Returns escaped highlighter HTML, or undefined when plain text should be rendered. */
export function highlightCode(text: string, hint = ''): string | undefined {
  if (text.length > 100_000) return undefined;
  const language = hint.toLowerCase() || detectLanguage(text)?.language || '';
  const grammar = hljs.getLanguage(language);
  if (!grammar) return undefined;
  return grammar === hljs.getLanguage('bash') ? highlightShell(text) : render(text, language);
}
