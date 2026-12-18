import { query, type Options } from '@anthropic-ai/claude-agent-sdk';
import { connectorsOff } from './options.js';

type Request = { cwd: string; binary?: string; model?: string; instructions: string; prompt: string };

export function opinionOptions(p: Request): Options {
  return {
    cwd: p.cwd, pathToClaudeCodeExecutable: p.binary || undefined, model: p.model || undefined,
    systemPrompt: p.instructions, maxTurns: 1, persistSession: false, includePartialMessages: true,
    tools: [], mcpServers: {}, strictMcpConfig: true, settingSources: [], plugins: [],
    settings: { ...connectorsOff.setting, disableAllHooks: true },
    env: { ...process.env, ...connectorsOff.env, CLAUDE_CODE_DISABLE_AUTO_MEMORY: '1' },
    extraArgs: { 'disable-slash-commands': null },
    canUseTool: async () => ({ behavior: 'deny', message: 'No tools in a second opinion.' }),
  };
}

export async function secondOpinion(p: Request, emit: (text: string) => void, report: (usage: unknown) => void) {
  const q = query({ prompt: p.prompt, options: opinionOptions(p) });
  let streamed = false;
  try {
    for await (const message of q) {
      if (message.type === 'assistant') {
        const { id, model, usage } = message.message;
        report({requestId: id, model, usage});
      }
      if (message.type === 'stream_event') {
        const event = message.event;
        if (event.type === 'content_block_delta' && event.delta.type === 'text_delta' && event.delta.text) {
          emit(event.delta.text);
          streamed = true;
        }
      }
      if (message.type === 'result') {
        if (message.subtype !== 'success' || message.is_error) throw new Error('Incomplete opinion');
        if (!streamed) emit(message.result);
        return;
      }
    }
    throw new Error('Missing opinion');
  } finally { q.close(); }
}
