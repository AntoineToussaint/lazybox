/// <reference path="lazybox.d.ts" />
// Your extension's script. `lazybox` is the bridge (lazybox.d.ts lists every
// call and the grant it needs); a call outside your grants is refused with a
// LazyboxError whose code is "not-granted".
const items = document.getElementById('items');
const status = document.getElementById('status');

async function refresh() {
  try {
    const { items: rows, hasMore } = await lazybox.attention.list();
    const waiting = rows.filter(row => row.state === 'needs-input');
    status.textContent = waiting.length ? `${waiting.length} need you` : hasMore ? 'No requests on this page' : 'Nothing needs you';
    items.replaceChildren(...waiting.map(row => {
      const li = document.createElement('li');
      li.textContent = `${row.title} — ${row.reason}`;
      return li;
    }));
  } catch (error) {
    status.textContent = error.message;
  }
}

// Older hosts use the five-second schedule. New hosts wake this panel
// when the inbox changes, with a slow refresh to recover missed events.
lazybox.ready.then(info => {
  const events = info.supportedEvents?.includes('attention.changed');
  lazybox.every(events ? 60000 : 5000, refresh, 'attention.changed');
});
