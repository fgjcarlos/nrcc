import { useT } from '@/i18n';
import type { BackupObservability } from '@/features/backups/services/backupService';
import type { ResticStatus } from '@/features/backups/types';
import { formatBytes } from '@/shared/lib';
import { ROUTES } from '@/shared/constants/routes';
import { formatRelative, type BackupDay } from '../../lib';
import { Panel } from './Panel';

interface BackupPanelProps {
  backups?: BackupObservability;
  days: BackupDay[];
  /** Off-host copy status; undefined hides the fact (admins only). */
  restic?: ResticStatus;
  now: number;
}

const DAY_CLASS: Record<BackupDay['state'], string> = {
  ok: 'bg-ds-accent-primary',
  failed: 'bg-ds-danger',
  none: 'bg-ds-border-default',
};

/** What can be restored, the last two weeks at a glance and where copies live. */
export function BackupPanel({ backups, days, restic, now }: BackupPanelProps) {
  const { t, i18n } = useT();
  const latest = backups?.latestBackup;
  const scheduler = backups?.scheduler;
  const nextRun = scheduler?.enabled && scheduler.nextRunAt ? formatRelative(scheduler.nextRunAt, i18n.language, now) : undefined;
  const dayLabel = (day: string) => new Date(`${day}T12:00:00`).toLocaleDateString(i18n.language, { day: 'numeric', month: 'short' });

  return (
    <Panel id="backups" title={t('dashboard:board.backups.title')} to={ROUTES.backups}>
      <p className="text-sm text-ds-text-primary" data-testid="overview-restore-point">
        {!backups
          ? t('dashboard:board.backups.notReported')
          : latest
            ? t('dashboard:board.backups.restoreTo', { age: formatRelative(latest.createdAt, i18n.language, now) })
            : t('dashboard:board.backups.restoreNone')}
      </p>

      <div className="mt-4">
        <p className="mb-1.5 text-xs text-ds-text-muted">{t('dashboard:board.backups.strip')}</p>
        <ol className="flex gap-1" data-testid="overview-backup-strip">
          {days.map((day) => (
            <li
              key={day.day}
              className={`h-6 flex-1 rounded-[3px] ${DAY_CLASS[day.state]}`}
              title={t('dashboard:board.backups.dayAria', { day: dayLabel(day.day), state: t(`dashboard:board.backups.days.${day.state}`) })}
              aria-label={t('dashboard:board.backups.dayAria', { day: dayLabel(day.day), state: t(`dashboard:board.backups.days.${day.state}`) })}
              data-state={day.state}
            />
          ))}
        </ol>
      </div>

      <dl className="mt-4 grid grid-cols-2 gap-x-6 gap-y-3 text-sm">
        <div>
          <dt className="text-xs text-ds-text-muted">{t('dashboard:board.backups.latest')}</dt>
          <dd className="num mt-0.5 text-ds-text-primary">
            {latest ? new Date(latest.createdAt).toLocaleString(i18n.language, { dateStyle: 'medium', timeStyle: 'short' }) : '—'}
          </dd>
        </div>
        <div>
          <dt className="text-xs text-ds-text-muted">{t('dashboard:board.backups.next')}</dt>
          <dd className="mt-0.5 text-ds-text-primary">{nextRun ?? t('dashboard:board.backups.notScheduled')}</dd>
        </div>
        {restic && (
          <div>
            <dt className="text-xs text-ds-text-muted">{t('dashboard:board.backups.offHost')}</dt>
            <dd className="num mt-0.5 text-ds-text-primary">
              {restic.enabled
                ? t('dashboard:board.backups.snapshots', { count: restic.snapshotCount })
                : t('dashboard:board.backups.offHostOff')}
            </dd>
          </div>
        )}
        <div>
          <dt className="text-xs text-ds-text-muted">{t('dashboard:board.backups.space')}</dt>
          <dd className="num mt-0.5 text-ds-text-primary">
            {backups
              ? `${formatBytes(backups.storage.totalSize)} · ${t('dashboard:board.backups.count', { count: backups.storage.totalBackups })}`
              : '—'}
          </dd>
        </div>
      </dl>
    </Panel>
  );
}
