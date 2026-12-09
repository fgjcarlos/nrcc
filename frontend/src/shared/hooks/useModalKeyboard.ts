import { useEffect, useRef, type RefObject } from 'react';

/**
 * useModalKeyboard — issue #889
 *
 * Keyboard contract for modal dialogs, following the pattern already used
 * by ConfirmationDialog:
 *  - on open, remember the focused element and move focus into the dialog
 *    (the `initialFocusRef` target, else the first focusable control inside
 *    `initialFocusScopeRef` or the container, else the container itself);
 *  - Escape calls `onEscape` unless `escapeDisabled` is set, and only for the
 *    top-most open layer, so stacked modals close one at a time;
 *  - Tab and Shift+Tab wrap inside the dialog;
 *  - on close or unmount, focus returns to the remembered element.
 */

const FOCUSABLE_SELECTOR = [
  'a[href]',
  'button:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[tabindex]:not([tabindex="-1"])',
].join(', ');

/**
 * Open modal layers, in the order they were opened (top-most last). Every
 * modal registers its own document keydown listener, so without this stack a
 * single Escape reaches all of them and dismisses the whole stack at once.
 * The token is minted per open — not per effect run — so a re-run caused by
 * `escapeDisabled` flipping never re-orders the layers.
 */
const openLayers: number[] = [];
let nextLayerToken = 0;

export interface UseModalKeyboardOptions {
  isOpen: boolean;
  containerRef: RefObject<HTMLElement | null>;
  onEscape: () => void;
  initialFocusRef?: RefObject<HTMLElement | null>;
  /** Where the first focusable control is looked up; lets a dialog skip its header close button. */
  initialFocusScopeRef?: RefObject<HTMLElement | null>;
  escapeDisabled?: boolean;
}

function focusableWithin(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR));
}

export function useModalKeyboard({
  isOpen,
  containerRef,
  onEscape,
  initialFocusRef,
  initialFocusScopeRef,
  escapeDisabled = false,
}: UseModalKeyboardOptions): void {
  // Keep the latest callback without re-running the focus effect.
  const onEscapeRef = useRef(onEscape);
  useEffect(() => {
    onEscapeRef.current = onEscape;
  }, [onEscape]);

  // Layer registration: one token per open, released on close or unmount.
  const layerTokenRef = useRef<number | null>(null);
  useEffect(() => {
    if (!isOpen) return;
    const token = ++nextLayerToken;
    layerTokenRef.current = token;
    openLayers.push(token);
    return () => {
      const index = openLayers.lastIndexOf(token);
      if (index !== -1) openLayers.splice(index, 1);
      if (layerTokenRef.current === token) layerTokenRef.current = null;
    };
  }, [isOpen]);

  // Initial focus and focus restore.
  useEffect(() => {
    if (!isOpen) return;

    const previouslyFocused = document.activeElement as HTMLElement | null;
    const container = containerRef.current;
    if (container) {
      const scope = initialFocusScopeRef?.current;
      const target =
        initialFocusRef?.current ??
        (scope && focusableWithin(scope)[0]) ??
        focusableWithin(container)[0] ??
        container;
      // preventScroll: opening a modal must not move the page behind it, and the
      // document scroll it would otherwise cause is what the scroll lock cannot undo.
      target.focus({ preventScroll: true });
    }

    return () => {
      if (previouslyFocused?.isConnected) previouslyFocused.focus();
    };
    // Refs are stable, so focus moves only when the dialog opens or closes.
  }, [isOpen, containerRef, initialFocusRef, initialFocusScopeRef]);

  // Escape and focus trap.
  useEffect(() => {
    if (!isOpen) return;

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        if (escapeDisabled) return;
        // Top-most wins: a modal that is not the last one opened leaves the
        // key to the layer above it, so one Escape hides one layer.
        if (openLayers[openLayers.length - 1] !== layerTokenRef.current) return;
        e.preventDefault();
        onEscapeRef.current();
        return;
      }

      if (e.key !== 'Tab') return;
      const container = containerRef.current;
      if (!container) return;

      const focusable = focusableWithin(container);
      if (focusable.length === 0) {
        e.preventDefault();
        container.focus();
        return;
      }

      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      const active = document.activeElement;
      if (e.shiftKey && (active === first || !container.contains(active))) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && (active === last || !container.contains(active))) {
        e.preventDefault();
        first.focus();
      }
    };

    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [isOpen, escapeDisabled, containerRef]);
}
