import { scenario, caption, say, press, click, hover, expect, highlight, step, composer, button, tab, dialog, role, css, transcript } from './lib/dsl.ts';

export default scenario({
  title: 'All your subscriptions, managed',
  story: { as: 'a developer with a personal and a work account', want: 'a conversation that hits its account’s limit to continue on my other account', soThat: 'the agent finishes the task instead of waiting hours for a reset' },
  tags: ['subscriptions', 'limits', 'accounts'],
  viewport: 'desktop',
  theme: 'dark',
  build(w) {
    // Two Codex accounts signed in to Lazybox: a personal one, nearly used up, and a work one.
    const seconds = (minutes: number) => String(Math.floor(w.clock.now / 1000) + minutes * 60);
    const reset = seconds(138); // 18:00 UTC: "back at 6:00 PM"
    const windows = (fiveHour: number, week: number, fiveHourReset = reset) => [
      { name: 'codex:primary', durationMinutes: '300', usedPercent: fiveHour, resetAt: fiveHourReset },
      { name: 'codex:secondary', durationMinutes: '10080', usedPercent: week, resetAt: seconds(4 * 1440 + 200) },
    ];
    const account = (id: string, label: string, plan: string, email: string, usage: ReturnType<typeof windows>) =>
      ({ id, provider: 'codex', label, managed: true, isolation: 'environment', availability: { state: 'available', plan, email, observedAtUnixMillis: w.clock.ms(), windows: usage } });
    const profiles = w.fixture.profiles;
    profiles.splice(0, profiles.length, ...profiles.filter(p => p.provider !== 'codex'),
      account('codex-personal', 'Personal Codex', 'plus', 'sam@example.com', windows(96, 71)),
      account('codex-work', 'Work Codex', 'team', 'sam@acme.example', windows(12, 34, seconds(251))));

    const exports = w.workspace('Streaming export', { repos: ['acme/api'], branch: 'stream-csv-export' });
    const fix = exports.conversation('Stream the CSV export', { agent: 'codex', model: 'gpt-6.1-sol', permission: 'auto', createdMinutesAgo: 2 });
    Object.assign(w.fixture.sessions.find(s => s.id === fix.ref.id)!, { profileId: 'codex-personal' });
    w.open(fix);

    /** The provider refuses the next request: the account's five-hour window is used up, and the turn stops there. */
    const hitsLimit = step('world', 'Personal Codex reaches its limit', async ctx => {
      const live = ctx.world.live(ctx, fix);
      const personal = ctx.fixture.profiles.find(p => p.id === 'codex-personal');
      // The fake provider adds 5 points to the first window each time it is asked (Settings asks once on opening):
      // 95 here is what reads 100% there. Nothing shows this number in between.
      Object.assign(personal.availability, { state: 'exhausted', resetAt: reset, observedAtUnixMillis: ctx.clock.ms(), windows: windows(95, 72) });
      live.emit({ type: 'failure', status: 'exhausted', text: 'rate_limit', account: { state: 'exhausted', resetAt: reset } });
      live.emit({ type: 'turn_ended', status: 'failed' });
      live.turn.open = false;
      Object.assign(live.session, { status: 'failed', fault: 'exhausted', busy: false, account: { state: 'exhausted', resetAt: reset }, agents: [{ id: 'root', name: 'Main agent', status: 'failed', lastTurnStatus: 'failed', updatedAtUnixMillis: ctx.clock.ms() }] });
      await ctx.nudge();
      await ctx.pause(0.6);
    });

    const chip = (name: string) => button(`Subscription ${name}: switch subscription`);
    const switcher = dialog('Switch subscription');
    const card = css('.limit-card', 'the limit card');
    const settings = role('tabpanel', 'Subscriptions');
    const account$ = (name: string) => role('article', `${name} subscription`).in(settings);
    return [
      caption('An agent at work, on your **personal** account', { hold: 1.6 }),
      say('Make the CSV export stream its rows.'),
      press('Enter'),
      fix.receives('message', 'CSV export'),
      fix.thinks(0.8),
      fix.reads('api/export/csv.go', 'api/export/csv_test.go'),
      fix.writes('`BuildCSV` holds every row in memory before the first byte goes out. I’ll write rows to the response as the query returns them.'),
      fix.edits('api/export/csv.go', { from: 'rows := loadAll(ctx, q)\nreturn encode(rows)', to: 'return streamRows(ctx, q, csv.NewWriter(w))' }),
      caption('Each conversation runs on the account you choose', { hold: 1.2 }),
      click(chip('Personal Codex')),
      expect.visible(switcher),
      expect.text(switcher, '96% used'),
      expect.text(switcher, 'Work Codex'),
      highlight(role('radiogroup', 'Subscriptions').in(switcher), { label: 'Usage, account by account', hold: 1.6 }),
      press('Escape'),
      expect.hidden(switcher),
      hover(composer(), 0.3),
      fix.edits('api/export/handler.go', { from: 'body, err := BuildCSV(ctx, q)', to: 'err := StreamCSV(ctx, q, w)' }),
      caption('Mid-task, the personal account **hits its limit**', { hold: 1.2 }),
      hitsLimit,
      expect.text(role('heading').in(card), /^Personal Codex reached its limit · back at 6:00 PM/),
      expect.text(card, 'Work Codex · Available · 34% used'),
      highlight(role('heading').in(card), { label: 'Says so, and when it resets', hold: 1.4 }),
      caption('Switch account, hand over to another agent, or wait for the reset', { hold: 1 }),
      highlight(button('Switch to Work Codex').in(card), { hold: 0.9 }),
      highlight(button('Continue in another agent…').in(card), { hold: 0.9 }),
      highlight(button('Wait for reset').in(card), { hold: 0.9 }),
      caption('Continue the **same conversation** on the work account', { hold: 1.2 }),
      click(button('Switch to Work Codex').in(card)),
      expect.call('SwitchSubscription', body => body.profileId === 'codex-work'),
      expect.hidden(card),
      expect.text(css('.subscription-switched', 'the switch line'), /^Switched to Work Codex · Personal Codex is back at 6:00 PM$/),
      expect.visible(chip('Work Codex')),
      fix.thinks(0.6),
      fix.runs('go test ./export/...', { output: 'ok  \tacme/api/export\t0.341s\n', seconds: 1.1, description: 'Run the export tests' }),
      fix.writes('The export now streams row by row: memory stays flat at 200,000 rows. **The export tests pass.**'),
      fix.done(),
      expect.text(transcript(), 'The export tests pass.'),
      highlight(chip('Work Codex'), { label: 'Finished on the work account', hold: 1.2 }),
      caption('Every account: its plan, its usage windows, when they reset', { hold: 1 }),
      click(button('Settings')),
      click(tab('Subscriptions')),
      expect.text(account$('Personal Codex'), 'Back at 6:00 PM'),
      expect.text(account$('Personal Codex'), '100% used'),
      expect.text(account$('Work Codex'), '17% used'),
      expect.text(account$('Work Codex'), /Weekly limit resets .+ \(in 4d 3h\)/),
      highlight(account$('Personal Codex'), { label: 'Personal · limit reached, back at 6:00 PM', hold: 1.7 }),
      highlight(account$('Work Codex'), { label: 'Work · room to spare', hold: 1.7 }),
      caption('**All your subscriptions**, managed', { hold: 2.6 }),
    ];
  },
});
