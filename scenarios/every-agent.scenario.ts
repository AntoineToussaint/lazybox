import { scenario, caption, say, press, click, expect, highlight, button, tab, role, region, css } from './lib/dsl.ts';

// Two conversations are open as tabs: checks look at the one on screen.
const shown = css('.messages:visible', 'the conversation on screen');

export default scenario({
  title: 'Every agent, the same way',
  story: { as: 'a developer who uses Claude Code and Codex', want: 'each agent as the same conversation: questions as choices, approvals that show the command', soThat: 'I work with either the same way, and give both my MCP servers from one list' },
  tags: ['conversation', 'approvals', 'questions', 'codex', 'mcp'],
  viewport: 'desktop',
  theme: 'dark',
  build(w) {
    const refunds = w.workspace('Refund rounding', { repos: ['acme/api', 'acme/web'], branch: '812-fix-refund-rounding' });
    const api = refunds.conversation('Fix refund rounding', { createdMinutesAgo: 6 });
    const web = refunds.conversation('Show refunds in the web app', { agent: 'codex', createdMinutesAgo: 20 });
    web.history(h => h
      .prompt('Show the refunded amount on the order page, with the same rounding as the API.')
      .read('web/src/orders/OrderPage.tsx', 'web/src/lib/money.ts')
      .edit('web/src/lib/money.ts', 'Math.floor(v * 100) / 100', 'roundHalfEven(v, 2)')
      .edit('web/src/orders/OrderPage.tsx', '<Total order={order}/>', '<Total order={order}/>\n<Refunded amount={order.refunded}/>')
      .reply('The order page shows the refunded amount, rounded half to even like the API. I have not run the tests yet.')
      .end(), { endedMinutesAgo: 5 });
    // The person's MCP servers: one list, each given to every agent or to the ones named.
    const servers = w.fixture.mcp.servers;
    servers.set('github', { transport: 'http', command: '', args: [], env: {}, url: 'https://api.githubcopilot.com/mcp', headers: { Authorization: 'set' }, disabled: false, agents: [] });
    servers.set('linear', { transport: 'http', command: '', args: [], env: {}, url: 'https://mcp.linear.app/mcp', headers: { Authorization: 'set' }, disabled: false, agents: [] });
    servers.set('postgres', { transport: 'stdio', command: 'npx', args: ['-y', '@acme/postgres-mcp', '--read-only'], env: { DATABASE_URL: 'set' }, url: '', headers: {}, disabled: false, agents: ['claude'] });
    w.open(api);

    const question = role('article', 'Agent question');
    const approval = role('article', /^Approval required/);
    const model = (agent: string) => button(new RegExp(`^Model ${agent} · `));
    const settings = region('MCP servers');
    const managed = role('list', 'MCP servers in Lazybox').in(settings);
    const postgres = role('listitem').in(managed).withText('postgres');
    const form = role('form', 'Edit postgres').in(settings);
    return [
      caption('Not a terminal: **a conversation** with Claude', { hold: 1.8 }),
      say('Fix the refund rounding in the API.', { pace: 1.5 }),
      press('Enter'),
      api.receives('message', 'Fix the refund rounding'),
      api.thinks(0.6),
      api.reads('api/ledger/round.go', 'api/ledger/round_test.go', 'api/http/refund.go'),
      highlight(css('.messages:visible .tool-group, .messages:visible .tool-line', 'the files it read').last(), { label: 'Tool calls, one readable line', hold: 1.2 }),
      api.asks({ header: 'Rounding', question: 'Which rounding should refunds use?', options: [
        { label: 'Half to even', description: 'Banker’s rounding: 10.005 → 10.00, 10.015 → 10.02' },
        { label: 'Half up', description: 'What the invoices use: 10.005 → 10.01' },
      ] }),
      expect.visible(question),
      expect.count(role('radio').in(question), 3),
      caption('A question arrives as **choices**', { hold: 1.8 }),
      click(role('radio', /Half to even/).in(question)),
      click(button('Send answer').in(question)),
      api.receives('answer', 'Half to even'),
      expect.hidden(question),
      api.requests('go test ./ledger/... ./http/...', { description: 'Run the ledger and refund tests' }),
      expect.text(approval, 'go test ./ledger/... ./http/...'),
      caption('An approval shows **exactly what will run**', { hold: 1.6 }),
      highlight(css('.approval-what').in(approval), { label: 'The command, as it will run', hold: 1.2 }),
      click(css('.decision-row[data-row="once"]', 'Allow once').in(approval)),
      api.receives('approval', 'DECISION_ACCEPT'),
      expect.hidden(approval),
      api.runs('go test ./ledger/... ./http/...', { output: 'ok  \tacme/api/ledger\t0.214s\nok  \tacme/api/http\t0.498s\n', seconds: 0.8, description: 'Run the ledger and refund tests' }),
      api.writes('Refunds round **half to even** now, and the ledger and refund tests pass.'),
      api.done(),
      expect.text(shown, 'the ledger and refund tests pass'),
      highlight(model('Claude'), { label: 'Claude', hold: 1 }),

      caption('Next tab: **Codex**, on the web app', { hold: 1.4 }),
      click(tab('Show refunds in the web app')),
      expect.text(shown, 'I have not run the tests yet'),
      highlight(model('Codex'), { label: 'Codex', hold: 1.2 }),
      say('Run the web tests.', { pace: 1.5 }),
      press('Enter'),
      web.receives('message', 'Run the web tests'),
      web.thinks(0.5),
      web.requests('npm test -- money orders', { description: 'Run the money and order page tests' }),
      expect.text(approval, 'npm test -- money orders'),
      caption('Another agent, **the same conversation**', { hold: 1.6 }),
      highlight(css('.approval-what').in(approval), { label: 'The same approval, from Codex', hold: 1.2 }),
      click(css('.decision-row[data-row="once"]', 'Allow once').in(approval)),
      web.receives('approval', 'DECISION_ACCEPT'),
      expect.hidden(approval),
      web.runs('npm test -- money orders', { output: 'Tests  18 passed (18)\n', seconds: 0.8, description: 'Run the money and order page tests' }),
      web.writes('The web tests pass: **18 of 18**.'),
      web.done(),
      expect.text(shown, '18 of 18'),

      click(button('Settings')),
      click(tab('MCP servers')),
      expect.count(role('listitem').in(managed), 3),
      caption('MCP servers are **one list**, for every agent', { hold: 2 }),
      expect.text(postgres, 'Claude only'),
      click(button('Edit postgres').in(postgres)),
      expect.visible(form),
      caption('Add a server once, then **choose which agents get it**', { hold: 1.6 }),
      click(role('checkbox', 'Codex').in(form)),
      highlight(role('group', 'Agents given this server').in(form), { hold: 1.2 }),
      click(button('Save').in(form)),
      expect.call('SaveMcpServer', body => body.name === 'postgres' && body.agents?.includes('codex') && body.agents?.includes('claude')),
      expect.text(postgres, 'Claude and Codex'),
      highlight(postgres, { label: 'Claude and Codex', hold: 1.2 }),
      caption('**Every agent, the same way**', { hold: 2.4 }),
    ];
  },
});
