import { AlertCircle } from 'lucide-react';
import { type ReactNode } from 'react';
import { useT } from '@/i18n';
import { NrccMark } from '@/shared/components/NrccMark';

/**
 * Public auth page: the mark with its wordmark and purpose over one
 * drawing sheet. Shared by Login and Setup; a calm single column.
 */
// children is optional so App's lazyNamed() accepts every export as a component.
export function AuthPage({ children }: { children?: ReactNode }) {
  const { t } = useT();
  return (
    <main className="auth-shell flex min-h-screen justify-center px-4 py-8 sm:items-center">
      <div className="w-full max-w-sm space-y-6">
        <div className="flex items-center gap-3">
          {/* The wordmark beside it already names the product. */}
          <span aria-hidden="true" className="flex">
            <NrccMark tone="primary" size="sm" className="text-ds-text-primary" />
          </span>
          <div className="min-w-0">
            <p className="text-sm font-bold tracking-wide text-ds-text-primary">NRCC</p>
            <p className="text-pretty text-xs text-ds-text-secondary">{t('auth:brand.purpose')}</p>
          </div>
        </div>
        <section className="space-y-4 rounded-box border border-ds-border-default bg-ds-bg-surface p-4 sm:p-6">
          {children}
        </section>
      </div>
    </main>
  );
}

/** Inline form-level failure; the form keeps the user's input. */
export function AuthAlert({ children }: { children?: ReactNode }) {
  return (
    <div role="alert" className="flex gap-2 rounded-box border border-error px-3 py-2 text-sm text-error">
      <AlertCircle aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0" />
      <div className="min-w-0 space-y-1">{children}</div>
    </div>
  );
}
