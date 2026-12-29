import assert from 'node:assert/strict';
import { test } from 'node:test';
import { MAX_LINK_CARDS, keepPastedLinks, pastedLinks, linkLabel, linksIn, rememberLinks, shownLinks } from '../packages/surfaces/src/link-cards.ts';

test('public web links are found once each, without the sentence around them', () => {
  assert.deepEqual(linksIn('See https://example.com/a(b), (https://docs.example.com/x?y=1#z). Again: https://example.com/a(b)'),
    ['https://example.com/a(b)', 'https://docs.example.com/x?y=1#z']);
  assert.deepEqual(linksIn('example.com, ftp://example.com, javascript:alert(1), https://user:pw@example.com'), []);
});

test('an apostrophe belongs to its link, unless the link is quoted with it', () => {
  assert.deepEqual(linksIn("https://example.com/Moore's_law"), ["https://example.com/Moore's_law"]);
  assert.deepEqual(linksIn("'https://example.com/a','https://example.com/b' https://example.com/c'"), ['a', 'b', 'c'].map(path => `https://example.com/${path}`));
});

test('addresses written against each other, or against other punctuation, are separate', () => {
  const cases: [string, string[]][] = [
    ['[https://a.com/x](https://a.com/x)', ['https://a.com/x']],
    ['[https://a.com](https://a.com)', ['https://a.com/']],
    ['[a page](https://a.com/x_(y)), then', ['https://a.com/x_(y)']],
    ['https://a.com/x,https://b.com/y|https://c.com/z', ['https://a.com/x', 'https://b.com/y', 'https://c.com/z']],
    ['见 https://a.com/x。然后（https://b.com/y）！', ['https://a.com/x', 'https://b.com/y']],
    ['“https://a.com/x”', ['https://a.com/x']],
    ['https://web.archive.org/web/2020/https://a.com/x', ['https://web.archive.org/web/2020/https://a.com/x']],
    ['https://a.com/compare?urls=https://b.com/x,https://c.com/y', ['https://a.com/compare?urls=https://b.com/x,https://c.com/y']],
    ['https://a.com/?u=https%3A%2F%2Fb.com,https://c.com/y', ['https://a.com/?u=https%3A%2F%2Fb.com,https://c.com/y']],
    ['https://zh.wikipedia.org/wiki/你好，李焕英', [new URL('https://zh.wikipedia.org/wiki/你好，李焕英').href]],
    ['https://zh.wikipedia.org/wiki/「A」之歌 ok', [new URL('https://zh.wikipedia.org/wiki/「A」之歌').href]],
    ['（见 https://zh.wikipedia.org/wiki/苹果（公司））。', [new URL('https://zh.wikipedia.org/wiki/苹果（公司）').href]],
    ['https://a.com/?next=https://b.com/y&z=1,2', ['https://a.com/?next=https://b.com/y&z=1,2']],
  ];
  for (const [text, links] of cases) assert.deepEqual(linksIn(text), links, text);
});

test('an address on this machine or a private network has no card', () => {
  for (const host of ['localhost:3000', 'app.localhost', '127.0.0.1:8080', '2130706433', '10.1.2.3', '172.20.0.1', '192.168.1.1', '169.254.169.254', '100.100.1.1', 'nas.local', 'nas.local.', 'intranet', '[::1]', '[fd00::1]', '[fe80::1]', '[::ffff:10.0.0.1]'])
    assert.deepEqual(linksIn(`http://${host}/`), [], host);
  assert.equal(linksIn('http://172.32.0.1/ http://100.128.0.1/ http://[2606:4700::1]/').length, 3);
});

test('a card is shown only while its pasted link is whole in the message', () => {
  const links = rememberLinks([], ['https://example.com/page']);
  assert.deepEqual(shownLinks(links, 'read https://example.com/page please'), links);
  assert.deepEqual(shownLinks(links, 'read https://example.com/pages'), []);
  assert.deepEqual(shownLinks(links, ''), []);
  assert.deepEqual(shownLinks([], 'typed https://example.com/page'), []);
});

test('the latest pasted links are the ones shown', () => {
  const all = ['a', 'b', 'c', 'd'].map(path => `https://example.com/${path}`);
  const links = rememberLinks(rememberLinks([], all), [all[0]]);
  assert.deepEqual(shownLinks(links, all.join(' ')), [all[2], all[3], all[0]]);
  assert.equal(MAX_LINK_CARDS, 3);
  const many = Array.from({ length: 30 }, (_, i) => `https://example.com/${i}`);
  assert.equal(rememberLinks([], many).length, 20);
});

test('each conversation keeps its own pasted links, for the latest conversations', () => {
  keepPastedLinks('a', ['https://a.com/']); keepPastedLinks('b', ['https://b.com/']);
  assert.deepEqual([pastedLinks('a'), pastedLinks('b'), pastedLinks('c')], [['https://a.com/'], ['https://b.com/'], []]);
  for (let i = 0; i < 49; i++) keepPastedLinks(`later-${i}`, ['https://c.com/']);
  assert.deepEqual([pastedLinks('a'), pastedLinks('b')], [[], ['https://b.com/']]);
});

test('a card names the site, then the page', () => {
  assert.deepEqual(linkLabel('https://example.com/'), { host: 'example.com', path: '' });
  assert.deepEqual(linkLabel('https://example.com:8443/docs?token=secret'), { host: 'example.com:8443', path: '/docs' });
});

test('GitHub cards identify repositories and work items without mistaking account pages or lookalike hosts for repositories', () => {
  const label = (url: string) => linkLabel(url).github;
  assert.deepEqual(label('https://github.com/example-org/sample-desktop.git/?token=secret'), {
    repository: 'example-org/sample-desktop', icon: 'repository', detail: 'GitHub · Repository',
  });
  assert.deepEqual(label('https://www.github.com/Team/Example/pull/42/files#diff'), {
    repository: 'Team/Example', icon: 'pullRequest', detail: 'GitHub · PR #42',
  });
  assert.deepEqual(label('https://github.com/Team/Example/issues/17?foo=bar'), {
    repository: 'Team/Example', icon: 'issue', detail: 'GitHub · Issue #17',
  });
  for (const path of ['github.com/settings/tokens', 'github.com/Team', 'github.com/Team/repo/issues',
    'github.com/Team/repo/pull/0', 'github.com.evil.example/Team/repo', 'github.com:8443/Team/repo']) {
    assert.equal(label('https://' + path), undefined, path);
  }
});
