import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useT } from '@/i18n';
import { Button, Sheet, SheetBody } from '@/shared/components/ui';
import { ChangeCircuit } from '@/features/configuration/components/ChangeCircuit';
import type { Circuit } from '@/features/configuration/lib/changeCircuit';

interface SecuritySurfaceProps {
  /** Stable anchor; `/security#<anchor>` expands and scrolls to the surface. */
  anchor: string;
  testId: string;
  title: string;
  status: ReactNode;
  /** One line saying what the surface protects. */
  summary: string;
  /** The surface form, shown in a side sheet behind Edit. */
  children?: ReactNode;
  /** True while the form holds unsaved edits: closing the sheet asks first. */
  dirty?: boolean;
  /** Drops unsaved edits when the operator discards them on close. */
  onDiscard?: () => void;
  /** Trailing action for surfaces without a form here. */
  action?: ReactNode;
  /** Extra summary content (counts) under the line. */
  details?: ReactNode;
  /** Change circuit for the surface's apply: a strip above the form, a column beside it from xl. */
  circuit?: { circuit: Circuit; pendingCount: number };
}

/**
 * One access boundary on /security drawn as a flat row: name, state chip,
 * what it protects, and Edit, which opens the form in a side sheet with
 * the surface's change circuit under it, where Apply shows its steps. `/security#<anchor>` opens the
 * sheet directly.
 */
export function SecuritySurface({ anchor, testId, title, status, summary, children, dirty, onDiscard, action, details, circuit }: SecuritySurfaceProps) {
  const { t } = useT();
  const ref = useRef<HTMLElement>(null);
  const [open, setOpen] = useState(false);
  const titleId = `${testId}-title`;

  useEffect(() => {
    // Read window.location so the hash works on mount and on in-page changes.
    const reveal = () => {
      if (window.location.hash !== `#${anchor}`) return;
      setOpen(true);
      ref.current?.scrollIntoView?.({ block: 'start' });
    };
    reveal();
    window.addEventListener('hashchange', reveal);
    return () => window.removeEventListener('hashchange', reveal);
  }, [anchor]);

  const close = () => {
    if (dirty) onDiscard?.();
    setOpen(false);
    // Leave the hash so a reload does not reopen the sheet.
    if (window.location.hash === `#${anchor}`) {
      window.history.replaceState(null, '', window.location.pathname + window.location.search);
    }
  };

  return (
    <section
      ref={ref}
      id={anchor}
      data-testid={testId}
      aria-labelledby={titleId}
      className="scroll-mt-32 border-b border-ds-border-subtle py-4 sm:scroll-mt-20"
    >
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between sm:gap-6">
        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h2 id={titleId} className="text-sm font-semibold text-ds-text-primary">
              {title}
            </h2>
            {status}
          </div>
          <p className="text-xs text-ds-text-secondary">{summary}</p>
          {details}
        </div>
        {action && <div className="shrink-0">{action}</div>}
        {children && (
          <Button type="button" variant="secondary" onClick={() => setOpen(true)} className="shrink-0" data-testid={`${testId}-edit`}>
            {t('security:surface.edit')}
            <span className="sr-only"> {title}</span>
          </Button>
        )}
      </div>
      {children && (
        <Sheet open={open} onClose={close} title={title} description={summary} dirty={dirty}>
          <SheetBody>
            <div className="min-w-0">{children}</div>
            {circuit && (
              <ChangeCircuit
                // shortcut: hides the circuit's own Review/Discard buttons (the surface Save opens the review).
                className="[&_button]:hidden"
                circuit={circuit.circuit}
                pendingCount={circuit.pendingCount}
                // Every security change restarts Node-RED (auth is read at start).
                restartCount={circuit.pendingCount}
                reviewDisabled
                onReview={() => undefined}
              />
            )}
          </SheetBody>
        </Sheet>
      )}
    </section>
  );
}
