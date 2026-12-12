import type { ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { useT } from '@/i18n';

interface PanelProps {
  id: string;
  title: string;
  /** Page that holds the full view of this panel. */
  to?: string;
  /** Right-aligned element in the header, such as a status chip. */
  aside?: ReactNode;
  children: ReactNode;
}

/** A board tile with a titled header and an optional link to its page. */
export function Panel({ id, title, to, aside, children }: PanelProps) {
  const { t } = useT();
  const headingId = `overview-${id}-title`;
  return (
    <section className="tile flex min-w-0 flex-col p-5" aria-labelledby={headingId} data-testid={`overview-${id}`}>
      <header className="mb-4 flex items-center gap-3">
        <h2 id={headingId} className="text-sm font-semibold text-ds-text-primary">{title}</h2>
        {aside}
        {to && (
          <Link
            to={to}
            className="ml-auto text-xs font-medium text-ds-on-tint-primary underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ds-accent-primary"
          >
            {t('dashboard:board.panel.viewAll')}
            <span className="sr-only">{`: ${title}`}</span>
          </Link>
        )}
      </header>
      {children}
    </section>
  );
}
