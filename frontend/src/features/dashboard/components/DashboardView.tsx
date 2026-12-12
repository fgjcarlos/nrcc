import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useT } from '@/i18n';
import { useAuth } from '@/features/auth/hooks/useAuth';
import { resticBackupService } from '@/features/backups/services/resticBackupService';
import { libraryService } from '@/features/libraries/services';
import { queryKeys } from '@/shared/lib/queryKeys';
import { useDashboardActions, useDashboardData } from '../hooks';
import {
  attentionItems,
  backupDays,
  formatRelative,
  postureFromConfig,
  recentActivity,
  runtimeKey,
} from '../lib';
import { RestartConfirmationModal } from './RestartConfirmationModal';
import { OverviewHeader } from './board/OverviewHeader';
import { OverviewStats } from './board/OverviewStats';
import { AttentionPanel } from './board/AttentionPanel';
import { BackupPanel } from './board/BackupPanel';
import { SecurityPanel } from './board/SecurityPanel';
import { ActivityPanel } from './board/ActivityPanel';

/** Wall-clock time that advances every minute, so relative times stay true. */
function useNow(intervalMs = 60_000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs]);
  return now;
}

/**
 * Overview (direction A, the Tessera board): runtime header, four stat
 * tiles with trends, then what needs attention, backups, security and
 * recent activity on a two-column grid.
 */
export function DashboardView() {
  const { i18n } = useT();
  const { user } = useAuth();
  const isAdmin = user?.role === 'admin';
  const now = useNow();
  const { system, config, host, runtime, backups, metrics, restarts, backupList } = useDashboardData();
  const { pendingConfirm, isRestarting, setPendingConfirm, handleRestartConfirm, handleOpenNodeRed } =
    useDashboardActions({ uiPort: config?.uiPort as number | undefined });

  const { data: restic } = useQuery({
    queryKey: ['restic-backup-status'],
    queryFn: resticBackupService.getStatus,
    enabled: isAdmin,
    refetchInterval: 60_000,
  });

  // Libraries is an admin page, so only admins get the nudge.
  const { data: libraryUpdates } = useQuery({
    queryKey: queryKeys.libraries.updates,
    queryFn: libraryService.getUpdates,
    enabled: isAdmin,
    staleTime: 10 * 60_000,
  });
  const updateCount = libraryUpdates?.filter((u) => u.updateAvailable).length;

  const posture = postureFromConfig(config);
  const status = runtimeKey(runtime?.status ?? (host?.nodeRed.running ? 'running' : undefined));
  const items = attentionItems({ host, runtime, posture, backups, libraryUpdates: updateCount, now });
  const latest = backups?.latestBackup?.createdAt;

  return (
    <div className="space-y-5">
      <OverviewHeader
        status={status}
        version={host?.nodeRed.version || system?.nodeRedVersion}
        uptimeSeconds={runtime?.uptime}
        canRestart={isAdmin && Boolean(host?.nodeRed.detected)}
        isRestarting={isRestarting}
        onRequestRestart={() => setPendingConfirm(true)}
        onOpenEditor={handleOpenNodeRed}
      />
      <OverviewStats system={system} metrics={metrics} runtime={runtime} restarts={restarts} now={now} />
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <AttentionPanel
          items={items}
          values={{
            age: latest ? formatRelative(latest, i18n.language, now) : undefined,
            error: backups?.scheduler?.lastError,
            count: updateCount,
          }}
        />
        <BackupPanel backups={backups} days={backupDays(backupList, backups?.recentEvents, now)} restic={restic} now={now} />
        <SecurityPanel posture={posture} />
        <ActivityPanel items={recentActivity(backups?.recentEvents, restarts)} now={now} />
      </div>
      <RestartConfirmationModal
        isOpen={pendingConfirm}
        onConfirm={handleRestartConfirm}
        onCancel={() => setPendingConfirm(false)}
      />
    </div>
  );
}
