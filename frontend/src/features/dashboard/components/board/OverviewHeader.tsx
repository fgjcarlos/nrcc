import { ExternalLink, RefreshCw } from 'lucide-react';
import { useT } from '@/i18n';
import { StatusChip } from '@/shared/components/ui';
import type { RuntimeStatus } from '@/shared/types';
import { formatUptime } from '../../lib';

interface OverviewHeaderProps {
  status: RuntimeStatus;
  version?: string;
  uptimeSeconds?: number;
  canRestart: boolean;
  isRestarting: boolean;
  onRequestRestart: () => void;
  onOpenEditor: () => void;
}

const STATUS_VARIANT: Record<RuntimeStatus, 'success' | 'warning' | 'danger' | 'neutral'> = {
  running: 'success',
  detected: 'warning',
  stopped: 'warning',
  error: 'danger',
  unknown: 'neutral',
};

/** Page title with the runtime state and the two everyday runtime actions. */
export function OverviewHeader({
  status,
  version,
  uptimeSeconds,
  canRestart,
  isRestarting,
  onRequestRestart,
  onOpenEditor,
}: OverviewHeaderProps) {
  const { t } = useT();
  const state = t(`dashboard:board.header.statuses.${status}`);
  const uptime = status === 'running' && uptimeSeconds ? formatUptime(uptimeSeconds) : undefined;
  return (
    <header className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5">
        <h1 className="text-2xl font-semibold tracking-tight text-ds-text-primary">{t('dashboard:overview')}</h1>
        <StatusChip variant={STATUS_VARIANT[status]} size="sm" ariaLabel={t('dashboard:board.header.statusAria', { state })}>
          {state}
        </StatusChip>
        {(version || uptime) && (
          <span className="num text-sm text-ds-text-muted" data-testid="overview-runtime-meta">
            {[version && t('dashboard:board.header.version', { version }), uptime && t('dashboard:board.header.uptime', { uptime })]
              .filter(Boolean)
              .join(' · ')}
          </span>
        )}
      </div>
      <div className="flex shrink-0 gap-2" role="group" aria-label={t('dashboard:board.header.actionsLabel')}>
        {canRestart && (
          <button
            type="button"
            onClick={onRequestRestart}
            disabled={isRestarting}
            className="action-btn-ghost min-h-11 disabled:cursor-not-allowed md:min-h-9"
            data-testid="overview-restart"
          >
            <RefreshCw className={isRestarting ? 'h-4 w-4 animate-spin' : 'h-4 w-4'} aria-hidden="true" />
            {t(isRestarting ? 'dashboard:board.header.restarting' : 'dashboard:board.header.restart')}
          </button>
        )}
        <button
          type="button"
          onClick={onOpenEditor}
          className="action-btn-solid min-h-11 md:min-h-9"
          data-testid="overview-open-editor"
        >
          {t('dashboard:board.header.openEditor')}
          <ExternalLink className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>
    </header>
  );
}
