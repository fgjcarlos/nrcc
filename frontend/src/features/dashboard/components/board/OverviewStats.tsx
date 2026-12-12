import { useT } from '@/i18n';
import { StatTile, levelFor } from '@/shared/components/ui';
import { formatBytes } from '@/shared/lib';
import type { RuntimeInfo, SystemInfo } from '@/shared/types';
import { metricSeries, restartSeries, restartsLastDay, type MetricsSnapshot } from '../../lib';
import type { RestartEvent } from '../../types';

interface OverviewStatsProps {
  system?: SystemInfo;
  metrics?: MetricsSnapshot[];
  runtime?: RuntimeInfo;
  restarts?: RestartEvent[];
  now: number;
}

const percent = (value: number) => String(Math.round(value));

/** CPU, memory, disk and restarts, each with its recent trend. */
export function OverviewStats({ system, metrics, runtime, restarts, now }: OverviewStatsProps) {
  const { t } = useT();
  const levelLabel = (level: 'ok' | 'warn' | 'alarm') => (level === 'ok' ? undefined : t(`dashboard:board.stats.${level}`));
  const scope = system?.resourceScope === 'container'
    ? t('dashboard:board.stats.scopeContainer')
    : t('dashboard:board.stats.scopeHost');

  const cpu = system?.cpu.available ? system.cpu.usage : undefined;
  const memory = system?.memory.available ? system.memory.usagePercent : undefined;
  const disk = system?.disk.available ? system.disk.usagePercent : undefined;
  const cpuLevel = levelFor(cpu, 80, 95);
  const memoryLevel = levelFor(memory, 85, 95);
  const diskLevel = levelFor(disk, 80, 90);
  const recentRestarts = restartsLastDay(restarts, now);
  const restartLevel = levelFor(recentRestarts, 1, 5);

  return (
    <div className="grid grid-cols-2 gap-3 xl:grid-cols-4" role="group" aria-label={t('dashboard:board.stats.label')}>
      <StatTile
        testId="stat-cpu"
        label={t('dashboard:board.stats.cpu')}
        value={cpu === undefined ? undefined : percent(cpu)}
        unit="%"
        detail={system?.cpu.available ? `${t('dashboard:board.stats.cores', { count: system.cpu.cores })} · ${scope}` : t('dashboard:board.stats.unavailable')}
        series={metricSeries(metrics, 'cpuPercent')}
        level={cpuLevel}
        levelLabel={levelLabel(cpuLevel)}
      />
      <StatTile
        testId="stat-memory"
        label={t('dashboard:board.stats.memory')}
        value={memory === undefined ? undefined : percent(memory)}
        unit="%"
        detail={system?.memory.available
          ? t('dashboard:board.stats.ofTotal', { used: formatBytes(system.memory.used), total: formatBytes(system.memory.total) })
          : t('dashboard:board.stats.unavailable')}
        series={metricSeries(metrics, 'memoryPercent')}
        level={memoryLevel}
        levelLabel={levelLabel(memoryLevel)}
      />
      <StatTile
        testId="stat-disk"
        label={t('dashboard:board.stats.disk')}
        value={disk === undefined ? undefined : percent(disk)}
        unit="%"
        detail={system?.disk.available
          ? t('dashboard:board.stats.ofTotal', { used: formatBytes(system.disk.used), total: formatBytes(system.disk.total) })
          : t('dashboard:board.stats.unavailable')}
        series={metricSeries(metrics, 'diskPercent')}
        level={diskLevel}
        levelLabel={levelLabel(diskLevel)}
      />
      <StatTile
        testId="stat-restarts"
        label={t('dashboard:board.stats.restarts')}
        value={runtime ? String(recentRestarts) : undefined}
        detail={runtime ? t('dashboard:board.stats.restartsDetail', { count: runtime.restartCount ?? 0 }) : t('dashboard:board.stats.unavailable')}
        series={restartSeries(restarts, now, 24)}
        level={restartLevel}
        levelLabel={levelLabel(restartLevel)}
      />
    </div>
  );
}
