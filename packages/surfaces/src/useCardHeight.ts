import { useLayoutEffect, type RefObject } from 'react';

const HEIGHT = '--subscription-card-height';

/**
 * The height a card's content needs, whatever height it has now: all of it
 * but the free space its footer's auto margin takes. Nothing is resized to
 * find out, which would move the page under someone scrolled to its end.
 */
function contentHeight(card: Element): number {
  const footer = card.querySelector(':scope > footer'), above = footer?.previousElementSibling;
  const height = card.getBoundingClientRect().height;
  if (!footer || !above) return height;
  const free = footer.getBoundingClientRect().top - above.getBoundingClientRect().bottom - (parseFloat(getComputedStyle(above).marginBottom) || 0);
  return height - Math.max(0, free);
}

/**
 * Gives every subscription card under `root` the height of the tallest. Each
 * provider's cards are a grid of their own, whose rows CSS already evens out;
 * only a measure evens out the grids.
 */
export function useCardHeight(root: RefObject<HTMLElement | null>) {
  useLayoutEffect(() => {
    const node = root.current;
    if (!node) return;
    const measure = () => {
      const tallest = Math.ceil(Math.max(0, ...[...node.querySelectorAll('.subscription-card')].map(contentHeight)));
      const height = tallest ? `${tallest}px` : '';
      if (node.style.getPropertyValue(HEIGHT) !== height) node.style.setProperty(HEIGHT, height);
    };
    measure();
    // Width, text size and what the cards say all change the panel or a card.
    // On the next frame: changing the height a resize is being reported for is an error.
    let frame = 0;
    const resized = new ResizeObserver(() => { cancelAnimationFrame(frame); frame = requestAnimationFrame(measure); });
    resized.observe(node);
    const changed = new MutationObserver(measure);
    changed.observe(node, { childList: true, subtree: true, characterData: true });
    return () => { cancelAnimationFrame(frame); resized.disconnect(); changed.disconnect(); node.style.removeProperty(HEIGHT); };
  }, [root]);
}
