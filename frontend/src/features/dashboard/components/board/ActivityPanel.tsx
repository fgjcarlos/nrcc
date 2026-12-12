import { useT } from '@/i18n';
import { formatAge, type ActivityItem } from '../../lib';
import { Panel } from './Panel';

const DOT_CLASS: Record<ActivityItem['status'], string> = {
  success: 'bg-ds-accent-primary',
  error: 'bg-ds-danger',
  info: 'bg-ds-text-muted',
};

/** Backup events and runtime restarts, newest first. */
export function ActivityPanel({ items, now }: { items: ActivityItem[]; now: number }) {
  const { t, i18n } = useT();
  return (
    <Panel id="activity" title={t('dashboard:board.activity.title')}>
      {items.length === 0 ? (
        <p className="text-sm text-ds-text-secondary">{t('dashboard:board.activity.empty')}</p>
      ) : (
        <ol className="space-y-2.5 text-sm">
          {items.map((item) => (
            <li key={item.id} className="flex items-baseline gap-3" data-testid="activity-item">
              <span className={`h-2 w-2 shrink-0 translate-y-[-1px] rounded-full ${DOT_CLASS[item.status]}`} aria-hidden="true" />
              <span className="sr-only">{t(`dashboard:board.activity.status.${item.status}`)}: </span>
              <span className="min-w-0 flex-1 truncate text-ds-text-primary">
                {t(`dashboard:board.activity.types.${item.type}`, { defaultValue: item.type })}
                {item.detail && <span className="text-ds-text-muted">{` · ${item.detail}`}</span>}
              </span>
              <time dateTime={item.at} className="num shrink-0 text-xs text-ds-text-muted">
                {formatAge(item.at, i18n.language, now)}
              </time>
            </li>
          ))}
        </ol>
      )}
    </Panel>
  );
}
