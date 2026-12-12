import { createContext, useContext, useId, useRef, useState, type HTMLAttributes, type ReactNode, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { cn } from '@/shared/lib/utils';
import { useT } from '@/i18n';
import { MODAL_LAYER_Z_INDEX, useModalKeyboard } from '@/shared/hooks/useModalKeyboard';
import { useScrollLock } from '@/shared/hooks/useScrollLock';
import { Button } from './Button';

const SheetCloseContext = createContext<() => void>(() => {});

/** Closes the enclosing Sheet through its unsaved-changes guard (use for Cancel). */
export function useSheetClose() {
  return useContext(SheetCloseContext);
}

export interface SheetProps {
  open: boolean;
  onClose: () => void;
  title: ReactNode;
  /** Rendered under the title and wired to aria-describedby. */
  description?: ReactNode;
  children?: ReactNode;
  /** True while the form holds unsaved edits: closing asks before discarding them. */
  dirty?: boolean;
  /** False while an action is in flight: Escape, the backdrop and the close button stop dismissing. */
  dismissible?: boolean;
  /** Initial focus target; defaults to the first control in the content. */
  initialFocusRef?: RefObject<HTMLElement | null>;
}

/**
 * A side panel for a feature's form: the page keeps a one-line summary and
 * the form opens here. Slides in from the right on wide screens and fills
 * the screen on phones. Same keyboard contract as Dialog (focus trap,
 * Escape, focus restored to the opener, scroll lock); closing with unsaved
 * edits asks first. Compose with SheetBody and SheetFooter.
 */
export function Sheet({ open, onClose, title, description, children, dirty = false, dismissible = true, initialFocusRef }: SheetProps) {
  const { t } = useT();
  const titleId = useId();
  const descriptionId = useId();
  const panelRef = useRef<HTMLDivElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  const [confirmDiscard, setConfirmDiscard] = useState(false);

  const requestClose = () => {
    if (!dismissible) return;
    if (dirty) setConfirmDiscard(true);
    else onClose();
  };
  const discard = () => {
    setConfirmDiscard(false);
    onClose();
  };

  useModalKeyboard({
    isOpen: open,
    containerRef: panelRef,
    onEscape: () => (confirmDiscard ? setConfirmDiscard(false) : requestClose()),
    initialFocusRef,
    initialFocusScopeRef: contentRef,
    escapeDisabled: !dismissible,
    layerZIndex: MODAL_LAYER_Z_INDEX.dialog,
  });
  useScrollLock(open);

  if (!open) return null;

  return createPortal(
    <div
      className="motion-scrim fixed inset-0 flex justify-end bg-[var(--ds-scrim)]"
      style={{ zIndex: MODAL_LAYER_Z_INDEX.dialog }}
      data-sheet-portal
      onClick={(event) => {
        if (event.target === event.currentTarget) requestClose();
      }}
    >
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={description ? descriptionId : undefined}
        tabIndex={-1}
        className="motion-overlay [--overlay-from:16px_0] flex h-dvh w-full flex-col border-ds-border-default bg-ds-bg-elevated text-ds-text-primary shadow-glow sm:max-w-xl sm:border-l"
      >
        <div className="flex items-start justify-between gap-4 border-b border-ds-border-subtle px-6 pt-5 pb-4">
          <div className="min-w-0">
            <h2 id={titleId} className="text-lg font-semibold leading-7">
              {title}
            </h2>
            {description && (
              <p id={descriptionId} className="mt-1 text-sm text-ds-text-secondary">
                {description}
              </p>
            )}
          </div>
          <Button
            type="button"
            variant="ghost"
            onClick={requestClose}
            disabled={!dismissible}
            aria-label={t('common:closePanel')}
            className="-mr-2 min-w-11 shrink-0 px-2 md:min-w-0"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </Button>
        </div>
        {confirmDiscard && (
          <div
            role="alertdialog"
            aria-label={t('common:unsavedChanges.title')}
            className="flex flex-wrap items-center justify-between gap-3 border-b border-ds-warning/35 bg-ds-warning/10 px-6 py-3"
          >
            <p className="text-sm text-ds-on-tint-warning">{t('common:unsavedChanges.body')}</p>
            <div className="flex gap-2">
              <Button type="button" size="sm" variant="secondary" onClick={() => setConfirmDiscard(false)}>
                {t('common:unsavedChanges.keep')}
              </Button>
              <Button type="button" size="sm" variant="danger" onClick={discard}>
                {t('common:unsavedChanges.discard')}
              </Button>
            </div>
          </div>
        )}
        <div ref={contentRef} className="flex min-h-0 flex-1 flex-col">
          <SheetCloseContext.Provider value={requestClose}>{children}</SheetCloseContext.Provider>
        </div>
      </div>
    </div>,
    document.body,
  );
}

/** A Cancel button that closes the sheet through its unsaved-changes guard. */
export function SheetCancel({ children, disabled }: { children: ReactNode; disabled?: boolean }) {
  const close = useSheetClose();
  return (
    <Button type="button" variant="secondary" onClick={close} disabled={disabled}>
      {children}
    </Button>
  );
}

/** Scrollable sheet content. */
export function SheetBody({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return <div className={cn('min-h-0 flex-1 space-y-6 overflow-y-auto px-6 py-5 text-sm', className)} {...props} />;
}

/** Sheet actions pinned to the bottom; the affirmative action goes last. */
export function SheetFooter({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return <div className={cn('flex flex-wrap justify-end gap-2 border-t border-ds-border-default px-6 py-4', className)} {...props} />;
}
