import { ArrowUpCircle, X, Loader2, CheckCircle2 } from 'lucide-react';
import { Link } from 'react-router-dom';
import { useUpdateFlowState } from '@/features/updates/hooks';
import { usePendingUpdates } from '@/features/updates/hooks/usePendingUpdates';
import { useState, useEffect, useRef } from 'react';
import { useT } from '@/i18n';
import { ROUTES } from '@/shared/constants/routes';

const DISMISS_KEY = 'cc-update-dismissed-version';

/** Pending-updates menu: one link per source that has updates. Escape closes and returns focus to the trigger. */
function UpdatesMenu({ pending, onClose, triggerRef }: {
  pending: ReturnType<typeof usePendingUpdates>;
  onClose: () => void;
  triggerRef: React.RefObject<HTMLButtonElement | null>;
}) {
  const { t } = useT();
  const menuRef = useRef<HTMLUListElement>(null);
  const items = () => Array.from(menuRef.current?.querySelectorAll('[role="menuitem"]') ?? [], (el) => el as HTMLElement);

  useEffect(() => {
    items()[0]?.focus();
    const onDocPointer = (e: MouseEvent) => {
      const target = e.target as Node;
      if (!menuRef.current?.contains(target) && !triggerRef.current?.contains(target)) onClose();
    };
    document.addEventListener('mousedown', onDocPointer);
    return () => document.removeEventListener('mousedown', onDocPointer);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- runs once on open
  }, []);

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.stopPropagation();
      onClose();
      triggerRef.current?.focus();
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const list = items();
      const next = list.indexOf(document.activeElement as HTMLElement) + (e.key === 'ArrowDown' ? 1 : -1);
      list[(next + list.length) % list.length]?.focus();
    } else if (e.key === 'Tab') {
      onClose();
    }
  };

  const itemClass = 'block rounded-field px-3 py-2 text-sm text-ds-text-primary hover:bg-ds-accent-dim focus-visible:bg-ds-accent-dim focus-visible:outline-none';
  return (
    <ul
      ref={menuRef}
      role="menu"
      onKeyDown={onKeyDown}
      className="absolute right-0 top-full z-50 mt-1 min-w-48 rounded-field border border-ds-border-default bg-ds-bg-surface p-1 shadow-lg"
    >
      {pending.nodeRed && (
        <li role="none">
          <Link role="menuitem" to={ROUTES.updates} onClick={onClose} className={itemClass}>
            {t('updates:chip.nodeRed', { version: pending.latestVersion })}
          </Link>
        </li>
      )}
      {pending.libraries > 0 && (
        <li role="none">
          <Link role="menuitem" to={ROUTES.libraries} onClick={onClose} className={itemClass}>
            {t('updates:chip.libraries', { count: pending.libraries })}
          </Link>
        </li>
      )}
    </ul>
  );
}

export function UpdateNotificationChip() {
  const { data: flowState } = useUpdateFlowState();
  const pending = usePendingUpdates();
  const [dismissed, setDismissed] = useState<string | null>(() => localStorage.getItem(DISMISS_KEY));
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const { t } = useT();

  // Determine which badge to show
  const isUpdateActive = flowState?.state && ['BackingUp', 'Applying'].includes(flowState.state);
  const isUpdateCompleted = flowState?.state === 'Completed';

  // Show the chip while something is pending and this exact set was not dismissed.
  // While library results are loading, a stored dismissal may still match the full set: wait.
  const maybeDismissed = pending.loading && dismissed !== null;
  if (pending.total > 0 && dismissed !== pending.signature && !maybeDismissed && !isUpdateActive) {
    const handleDismiss = () => {
      localStorage.setItem(DISMISS_KEY, pending.signature);
      setDismissed(pending.signature);
      setOpen(false);
    };

    return (
      <div className="relative">
        <div className="flex h-11 items-stretch text-ds-on-tint-primary">
          <button
            ref={triggerRef}
            type="button"
            onClick={() => setOpen((v) => !v)}
            className="flex min-w-11 flex-1 items-center justify-center gap-2 rounded-l-field border border-primary bg-ds-bg-surface px-3 transition-colors hover:bg-ds-accent-dim"
            aria-haspopup="menu"
            aria-expanded={open}
            aria-label={t('updates:chip.aria', { count: pending.total })}
          >
            <ArrowUpCircle className="h-4 w-4 shrink-0" aria-hidden="true" />
            {/* Icon-only below xl so the header controls never push past the viewport. */}
            <span className="sr-only text-sm font-medium xl:not-sr-only">{t('updates:chip.count', { count: pending.total })}</span>
          </button>
          <button
            type="button"
            onClick={handleDismiss}
            className="grid w-11 shrink-0 place-items-center rounded-r-field border border-l-0 border-primary bg-ds-bg-surface text-ds-text-secondary transition-colors hover:bg-base-200 hover:text-ds-text-primary"
            aria-label={t('updates:dismiss')}
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>
        {open && <UpdatesMenu pending={pending} onClose={() => setOpen(false)} triggerRef={triggerRef} />}
      </div>
    );
  }

  // Show update in progress badge
  if (isUpdateActive) {
    return (
      <div
        className="flex h-11 items-center gap-2 rounded-field border border-ds-border-strong bg-ds-bg-surface px-3 text-ds-on-tint-info"
        role="status"
        aria-live="polite"
        aria-label={t('updates:inProgress')}
      >
        <Loader2 className="h-4 w-4 shrink-0 animate-spin" aria-hidden="true" />
        <span className="sr-only text-sm font-medium xl:not-sr-only">
          {flowState?.state === 'BackingUp' ? t('updates:backingUp') : t('updates:updating')}
        </span>
      </div>
    );
  }

  // Show update completed badge (persistent for user awareness)
  if (isUpdateCompleted) {
    return (
      <div
        className="flex h-11 items-center gap-2 rounded-field border border-ds-border-strong bg-ds-bg-surface px-3 text-ds-on-tint-success"
        role="status"
        aria-label={t('updates:completed')}
      >
        <CheckCircle2 className="h-4 w-4 shrink-0" aria-hidden="true" />
        <span className="sr-only text-sm font-medium xl:not-sr-only">{t('updates:upToDate')}</span>
      </div>
    );
  }

  // No badge when up to date and no active operation
  return null;
}
