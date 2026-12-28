// Filters operate on the saved scan. Only the host can start a cleanup.
const filters = document.getElementById('target-filters');
if (filters) {
  const query = document.getElementById('target-query');
  const large = document.getElementById('large-only');
  const unknown = document.getElementById('unknown-only');
  const count = document.getElementById('match-count');
  const estimate = document.getElementById('estimate');
  const reset = document.getElementById('reset');
  const rows = Array.from(document.querySelectorAll('#targets > li'), row => ({
    row,
    bytes: row.dataset.bytes === '' ? null : Number(row.dataset.bytes),
    text: row.textContent.toLowerCase(),
  }));
  const largest = rows.reduce((max, item) => Math.max(max, item.bytes ?? 0), 1);
  for (const { row, bytes } of rows) {
    const bar = row.querySelector('progress');
    if (bar) {
      bar.max = largest;
      bar.value = bytes;
      bar.hidden = false;
    }
  }
  function size(n) {
    const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB', 'EiB'];
    let i = 0;
    while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
    return n.toFixed(i ? 1 : 0) + ' ' + units[i];
  }
  function update() {
    const term = query.value.trim().toLowerCase();
    let matches = 0, measured = 0, missing = 0;
    for (const { row, bytes, text } of rows) {
      row.hidden = !text.includes(term) || (large.checked && bytes < 1024 ** 3)
        || (unknown.checked && bytes !== null);
      if (row.hidden) continue;
      matches++;
      if (bytes === null) missing++;
      else measured += bytes;
    }
    reset.hidden = !term && !large.checked && !unknown.checked;
    count.textContent = matches + ' of ' + rows.length + ' targets shown';
    const parts = [];
    if (matches > missing) parts.push(size(measured) + ' measured');
    if (missing) parts.push(missing + ' unknown');
    estimate.textContent = parts.join(' · ');
  }
  query.addEventListener('input', update);
  large.addEventListener('change', () => { unknown.checked = false; update(); });
  unknown.addEventListener('change', () => { large.checked = false; update(); });
  reset.addEventListener('click', () => {
    query.value = '';
    large.checked = unknown.checked = false;
    update();
    query.focus();
  });
  filters.hidden = false;
  update();
}
