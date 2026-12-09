import { useEffect } from 'react';

/**
 * useScrollLock — the document scroll lock every modal surface shares.
 *
 * A modal (the portaled Dialog, the mobile NavDrawer) must not let the page
 * behind it scroll, otherwise closing it leaves the user somewhere else on
 * the page. While `active`, the document and body stop scrolling; the values
 * they had before are restored on cleanup, so stacked locks unwind in order.
 */
export function useScrollLock(active: boolean): void {
  useEffect(() => {
    if (!active) return;
    const { body, documentElement } = document;
    const previous = [body.style.overflow, documentElement.style.overflow];
    body.style.overflow = 'hidden';
    documentElement.style.overflow = 'hidden';
    return () => {
      [body.style.overflow, documentElement.style.overflow] = previous;
    };
  }, [active]);
}
