import { useEffect } from 'react';

/**
 * useScrollLock — the document scroll lock every modal surface shares.
 *
 * A modal (the portaled Dialog, the mobile NavDrawer) must not let the page
 * behind it scroll, otherwise closing it leaves the user somewhere else on
 * the page. Locks are reference-counted: the first lock remembers the inline
 * overflow values and freezes the document, and the page is restored only
 * when the last one releases — whichever order the stacked modals close in,
 * the surviving modal keeps the page frozen and the final release restores
 * the real values, not a stale "hidden" snapshot.
 */
let activeLocks = 0;
let previousBodyOverflow = '';
let previousDocumentOverflow = '';

export function useScrollLock(active: boolean): void {
  useEffect(() => {
    if (!active) return;
    const { body, documentElement } = document;
    if (activeLocks === 0) {
      previousBodyOverflow = body.style.overflow;
      previousDocumentOverflow = documentElement.style.overflow;
    }
    activeLocks += 1;
    body.style.overflow = 'hidden';
    documentElement.style.overflow = 'hidden';
    return () => {
      activeLocks -= 1;
      if (activeLocks > 0) return;
      body.style.overflow = previousBodyOverflow;
      documentElement.style.overflow = previousDocumentOverflow;
    };
  }, [active]);
}
