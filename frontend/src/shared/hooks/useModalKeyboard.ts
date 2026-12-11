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
 * `escapeDisabled` or `layerZIndex` changing never re-orders the layers.
 */
interface OpenLayer {
  token: number;
  /** Stacking of the layer while open; a constant per surface, never re-ordered. */
  zIndex: number;
}

const openLayers: OpenLayer[] = [];
let nextLayerToken = 0;

/**
 * Stacking of the modal surfaces that use this hook, and the single source of
 * truth for it: each overlay renders `style={{ zIndex }}` from this map — the
 * mobile drawer (Layout.tsx), the command palette (CommandPalette.tsx), the
 * shared Dialog (Dialog.tsx) and the ReviewChangesPanel drawer. Higher renders closer to the viewer.
 */
export const MODAL_LAYER_Z_INDEX = {
  drawer: 50,
  palette: 70,
  dialog: 100,
} as const;

/**
 * Whether an open modal layer renders above `zIndex`. A global shortcut that
 * can open a modal (the command palette's Ctrl+K) checks this first: a layer
 * opened over a Dialog would render below it (palette vs dialog in
 * `MODAL_LAYER_Z_INDEX`) yet register as the open-order top-most one, so the first Escape
 * would dismiss a modal the user cannot see.
 */
export function hasOpenModalLayerAbove(zIndex: number): boolean {
  return openLayers.some((layer) => layer.zIndex > zIndex);
}

export interface UseModalKeyboardOptions {
  isOpen: boolean;
  containerRef: RefObject<HTMLElement | null>;
  onEscape: () => void;
  initialFocusRef?: RefObject<HTMLElement | null>;
  /** Where the first focusable control is looked up; lets a dialog skip its header close button. */
  initialFocusScopeRef?: RefObject<HTMLElement | null>;
  escapeDisabled?: boolean;
  /**
   * Stacking of this layer, matching the z-index its overlay renders at
   * (`MODAL_LAYER_Z_INDEX`). Only used by `hasOpenModalLayerAbove`, so a
   * global shortcut never opens a modal behind a layer already on screen.
   */
  layerZIndex: number;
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
  layerZIndex,
}: UseModalKeyboardOptions): void {
  // Keep the latest callback without re-running the focus effect.
  const onEscapeRef = useRef(onEscape);
  useEffect(() => {
    onEscapeRef.current = onEscape;
  }, [onEscape]);

  // Layer registration: one token per open, released on close or unmount.
  const layerTokenRef = useRef<number | null>(null);
  const layerZIndexRef = useRef(layerZIndex);
  useEffect(() => {
    if (!isOpen) return;
    const token = ++nextLayerToken;
    layerTokenRef.current = token;
    openLayers.push({ token, zIndex: layerZIndexRef.current });
    return () => {
      const index = openLayers.findIndex((layer) => layer.token === token);
      if (index !== -1) openLayers.splice(index, 1);
      if (layerTokenRef.current === token) layerTokenRef.current = null;
    };
  }, [isOpen]);

  // A new layerZIndex updates the open layer in place, keeping its stack position.
  useEffect(() => {
    layerZIndexRef.current = layerZIndex;
    const layer = openLayers.find((entry) => entry.token === layerTokenRef.current);
    if (layer) layer.zIndex = layerZIndex;
  }, [layerZIndex]);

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
        // A layer above already handled this key; React may commit its close
        // between listeners, so the token check alone is not enough.
        if (e.defaultPrevented) return;
        // Top-most wins: a modal that is not the last one opened leaves the
        // key to the layer above it, so one Escape hides one layer.
        if (openLayers[openLayers.length - 1]?.token !== layerTokenRef.current) return;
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
