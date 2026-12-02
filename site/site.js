// The homepage's behaviour, all of it optional: without this script the page
// reads the same and every recording plays from its controls.
(() => {
  const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
  const videos = [...document.querySelectorAll('main video')];

  // A recording plays while it is on screen and stops when it leaves; once the
  // person pauses or plays one themselves, it is theirs.
  const mine = new WeakSet();
  const auto = new WeakSet();
  for (const video of videos) {
    video.addEventListener('pause', () => { if (!auto.has(video)) mine.add(video); auto.delete(video); });
    video.addEventListener('play', () => { if (!auto.has(video)) mine.add(video); auto.delete(video); });
  }
  if (!calm && 'IntersectionObserver' in window) {
    const watch = new IntersectionObserver(entries => {
      for (const { target: video, intersectionRatio } of entries) {
        if (mine.has(video)) continue;
        if (intersectionRatio >= 0.6 && video.paused) { auto.add(video); video.play().catch(() => auto.delete(video)); }
        else if (intersectionRatio < 0.25 && !video.paused) { auto.add(video); video.pause(); }
      }
    }, { threshold: [0, 0.25, 0.6, 1] });
    for (const video of videos) watch.observe(video);

    const rise = new IntersectionObserver(entries => {
      for (const entry of entries) if (entry.isIntersecting) { entry.target.classList.add('seen'); rise.unobserve(entry.target); }
    }, { rootMargin: '0px 0px -8% 0px' });
    for (const block of document.querySelectorAll('.pillars, .feature .copy, .feature .window, .away > *, .demos, .more, .install')) { block.classList.add('reveal'); rise.observe(block); }
  }

  // The demos: one player, a tab for each recording.
  const player = document.getElementById('demo-video');
  const caption = document.getElementById('demo-caption');
  const tabs = [...document.querySelectorAll('.tabs [role="tab"]')];
  function show(tab, play) {
    for (const other of tabs) { other.setAttribute('aria-selected', String(other === tab)); other.tabIndex = other === tab ? 0 : -1; }
    const base = player.getAttribute('src').replace(/[^/]+$/, '');
    player.poster = base + tab.dataset.demo + '.jpg';
    player.src = base + tab.dataset.demo + '.mp4';
    caption.textContent = tab.dataset.title;
    if (play) { auto.add(player); player.play().catch(() => auto.delete(player)); }
  }
  tabs.forEach((tab, index) => {
    tab.tabIndex = index ? -1 : 0;
    tab.addEventListener('click', () => show(tab, true));
    tab.addEventListener('keydown', event => {
      const step = { ArrowRight: 1, ArrowLeft: -1 }[event.key];
      if (!step) return;
      const next = tabs[(index + step + tabs.length) % tabs.length];
      next.focus(); show(next, true);
    });
  });
})();
