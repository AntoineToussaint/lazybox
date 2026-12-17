/// <reference path="lazybox.d.ts" />
// Your extension's script. `lazybox` is the bridge (lazybox.d.ts lists every
// call and the grant it needs); a call outside your grants is refused with a
// LazyboxError whose code is "not-granted".
const items = document.getElementById('items');
const status = document.getElementById('status');

async function refresh() {
  const info = await lazybox.ready;
  try {
    const { items: rows, hasMore } = await lazybox.attention.list();
    const waiting = rows.filter(row => row.state === 'needs-input');
    status.textContent = waiting.length ? (waiting.length === 1 ? '1 needs you' : `${waiting.length} need you`) : hasMore ? 'No requests on this page' : 'Nothing needs you';
    items.replaceChildren(...waiting.map(row => {
      const li = document.createElement('li');
      const reason = document.createElement('strong');
      reason.textContent = row.reason;
      const title = document.createElement('span');
      title.textContent = [row.workspaceName, row.title].filter(Boolean).join(' · ');
      const detail = document.createElement('p');
      detail.textContent = row.line;
      li.append(reason, title, detail);
      // Opt in through the manifest. The host enforces the current grant on each call.
      if (info.grants.includes('show:conversations') && info.supportedMethods?.includes('conversations.show')) {
        const open = document.createElement('button');
        open.textContent = 'Open conversation';
        open.onclick = async () => {
          try { await lazybox.conversations.show(row.sessionId); }
          catch (error) { status.textContent = error.message; }
        };
        li.append(open);
      }
      return li;
    }));
  } catch (error) {
    items.replaceChildren();
    status.textContent = error.message;
  }
}

// Older hosts use the five-second schedule. New hosts wake this panel
// when the inbox changes, with a slow refresh to recover missed events.
lazybox.ready.then(info => {
  const events = info.supportedEvents?.includes('attention.changed');
  lazybox.every(events ? 60000 : 5000, refresh, 'attention.changed');
});
