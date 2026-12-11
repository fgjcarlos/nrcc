import { useRef } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { hasOpenModalLayerAbove, useModalKeyboard } from './useModalKeyboard';

// S2: every modal registers its own document keydown, so the all-modals-close
// behaviour needs a top-most-wins rule in the shared hook. These drive the
// rule through two stacked layers plus the single-layer and escapeDisabled
// behaviour it must not change.

interface LayerProps {
  label: string;
  open: boolean;
  onEscape: () => void;
  escapeDisabled?: boolean;
  layerZIndex?: number;
}

function Layer({ label, open, onEscape, escapeDisabled = false, layerZIndex = 0 }: LayerProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  useModalKeyboard({ isOpen: open, containerRef, onEscape, escapeDisabled, layerZIndex });
  if (!open) return null;
  return (
    <div ref={containerRef} role="dialog" aria-label={label} tabIndex={-1}>
      <button type="button">{label} action</button>
    </div>
  );
}

interface StackProps {
  bottom?: boolean;
  top?: boolean;
  topEscapeDisabled?: boolean;
  bottomEscapeDisabled?: boolean;
  bottomZIndex?: number;
  onBottomEscape: () => void;
  onTopEscape: () => void;
}

function Stack({
  bottom = true,
  top = true,
  topEscapeDisabled = false,
  bottomEscapeDisabled = false,
  bottomZIndex = 0,
  onBottomEscape,
  onTopEscape,
}: StackProps) {
  return (
    <>
      <Layer
        label="drawer"
        open={bottom}
        onEscape={onBottomEscape}
        escapeDisabled={bottomEscapeDisabled}
        layerZIndex={bottomZIndex}
      />
      <Layer label="palette" open={top} onEscape={onTopEscape} escapeDisabled={topEscapeDisabled} />
    </>
  );
}

describe('useModalKeyboard', () => {
  it('leaves an Escape another handler already consumed alone', () => {
    const onEscape = vi.fn();
    render(<Layer label="drawer" open onEscape={onEscape} />);
    const event = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
    event.preventDefault();
    document.dispatchEvent(event);
    expect(onEscape).not.toHaveBeenCalled();
  });

  it('still closes a single open modal on Escape', async () => {
    const user = userEvent.setup();
    const onBottomEscape = vi.fn();
    render(
      <Stack top={false} onBottomEscape={onBottomEscape} onTopEscape={vi.fn()} />,
    );

    await user.keyboard('{Escape}');
    expect(onBottomEscape).toHaveBeenCalledTimes(1);
  });

  it('dismisses only the top-most modal when two are stacked', async () => {
    const user = userEvent.setup();
    const onBottomEscape = vi.fn();
    const onTopEscape = vi.fn();
    render(<Stack onBottomEscape={onBottomEscape} onTopEscape={onTopEscape} />);

    await user.keyboard('{Escape}');

    expect(onTopEscape).toHaveBeenCalledTimes(1);
    expect(onBottomEscape).not.toHaveBeenCalled();
  });

  it('keeps the layer order when a lower layer re-runs its keydown effect', async () => {
    const user = userEvent.setup();
    const onBottomEscape = vi.fn();
    const onTopEscape = vi.fn();
    const { rerender } = render(
      <Stack onBottomEscape={onBottomEscape} onTopEscape={onTopEscape} />,
    );

    // Toggling escapeDisabled re-registers the drawer's keydown listener; that
    // must not push the drawer above the palette.
    rerender(
      <Stack bottomEscapeDisabled onBottomEscape={onBottomEscape} onTopEscape={onTopEscape} />,
    );
    rerender(<Stack onBottomEscape={onBottomEscape} onTopEscape={onTopEscape} />);

    await user.keyboard('{Escape}');

    expect(onTopEscape).toHaveBeenCalledTimes(1);
    expect(onBottomEscape).not.toHaveBeenCalled();
  });

  it('keeps the layer order when an open layer changes its layerZIndex', async () => {
    const user = userEvent.setup();
    const onBottomEscape = vi.fn();
    const onTopEscape = vi.fn();
    const { rerender } = render(
      <Stack onBottomEscape={onBottomEscape} onTopEscape={onTopEscape} />,
    );

    // Issue #1178: a new layerZIndex updates the stored stacking in place; it
    // must not re-mint the drawer's token and push it above the palette.
    rerender(<Stack bottomZIndex={50} onBottomEscape={onBottomEscape} onTopEscape={onTopEscape} />);
    expect(hasOpenModalLayerAbove(40)).toBe(true);

    await user.keyboard('{Escape}');

    expect(onTopEscape).toHaveBeenCalledTimes(1);
    expect(onBottomEscape).not.toHaveBeenCalled();
  });

  it('keeps escapeDisabled winning on the top-most layer without closing the one below', async () => {
    const user = userEvent.setup();
    const onBottomEscape = vi.fn();
    const onTopEscape = vi.fn();
    render(
      <Stack topEscapeDisabled onBottomEscape={onBottomEscape} onTopEscape={onTopEscape} />,
    );

    await user.keyboard('{Escape}');

    expect(onTopEscape).not.toHaveBeenCalled();
    expect(onBottomEscape).not.toHaveBeenCalled();
    expect(screen.getByRole('dialog', { name: 'drawer' })).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: 'palette' })).toBeInTheDocument();
  });
});
