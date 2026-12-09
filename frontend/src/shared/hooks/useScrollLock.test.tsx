import { describe, expect, it } from 'vitest';
import { render } from '@testing-library/react';
import { useScrollLock } from './useScrollLock';

// S1: the lock the mobile drawer and the Dialog share. Both modal surfaces
// need the page behind them frozen, and both need the previous inline values
// back when they close.

function Harness({ active }: { active: boolean }) {
  useScrollLock(active);
  return null;
}

describe('useScrollLock', () => {
  it('locks body and document scroll while active and restores the previous values', () => {
    document.body.style.overflow = 'auto';
    document.documentElement.style.overflow = 'scroll';

    const { rerender, unmount } = render(<Harness active />);
    expect(document.body.style.overflow).toBe('hidden');
    expect(document.documentElement.style.overflow).toBe('hidden');

    rerender(<Harness active={false} />);
    expect(document.body.style.overflow).toBe('auto');
    expect(document.documentElement.style.overflow).toBe('scroll');

    rerender(<Harness active />);
    expect(document.body.style.overflow).toBe('hidden');

    unmount();
    expect(document.body.style.overflow).toBe('auto');
    expect(document.documentElement.style.overflow).toBe('scroll');
  });

  it('leaves the document untouched while inactive', () => {
    document.body.style.overflow = 'visible';
    document.documentElement.style.overflow = '';

    const { unmount } = render(<Harness active={false} />);
    expect(document.body.style.overflow).toBe('visible');
    expect(document.documentElement.style.overflow).toBe('');

    unmount();
    expect(document.body.style.overflow).toBe('visible');
    expect(document.documentElement.style.overflow).toBe('');
  });
});
