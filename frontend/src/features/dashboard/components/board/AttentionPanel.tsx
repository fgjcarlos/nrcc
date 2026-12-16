import { Link } from 'react-router-dom';
import { AlertTriangle, ArrowUpCircle, CheckCircle2, OctagonAlert } from 'lucide-react';
import { useT } from '@/i18n';
import type { AttentionItem } from '../../lib';
import { Panel } from './Panel';

interface AttentionPanelProps {
  items: AttentionItem[];
  /** Values interpolated into item copy, such as the backup age. */
  values: { age?: string; error?: string; count?: number };
}

/** Each risk in one line, with why it matters and the page that fixes it. */
export function AttentionPanel({ items, values }: AttentionPanelProps) {
  const { t } = useT();
  return (
    <Panel id="attention" title={t('dashboard:board.attention.title')}>
      {items.length === 0 ? (
        <p className="flex items-center gap-2 text-sm text-ds-text-secondary">
          <CheckCircle2 className="h-4 w-4 text-ds-success" aria-hidden="true" />
          {t('dashboard:board.attention.empty')}
        </p>
      ) : (
        <ul className="divide-y divide-ds-border-subtle">
          {items.map((item) => {
            const Icon = item.severity === 'alarm' ? OctagonAlert : item.severity === 'warn' ? AlertTriangle : ArrowUpCircle;
            const tone = item.severity === 'alarm' ? 'text-ds-danger' : item.severity === 'warn' ? 'text-ds-warning' : 'text-ds-accent-primary';
            return (
              <li key={item.id} className="flex flex-wrap items-start gap-x-3 gap-y-2 py-3 first:pt-0 last:pb-0" data-testid={`attention-${item.id}`}>
                <Icon
                  className={`mt-0.5 h-4 w-4 shrink-0 ${tone}`}
                  aria-label={t(`dashboard:board.attention.severity.${item.severity}`)}
                />
                <div className="min-w-0 flex-1 basis-[calc(100%-1.75rem)] sm:basis-40">
                  <p className="text-sm font-medium text-ds-text-primary">
                    {t(`dashboard:board.attention.items.${item.id}.title`, values)}
                  </p>
                  <p className="mt-0.5 text-xs text-ds-text-muted">{t(`dashboard:board.attention.items.${item.id}.body`, values)}</p>
                </div>
                <Link to={item.to} className="action-btn-secondary ml-7 min-h-11 shrink-0 text-xs sm:ml-0 md:min-h-8">
                  {t(`dashboard:board.attention.items.${item.id}.action`)}
                </Link>
              </li>
            );
          })}
        </ul>
      )}
    </Panel>
  );
}
