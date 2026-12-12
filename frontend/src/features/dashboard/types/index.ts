// Re-export dashboard-specific types from shared
// These were originally in shared/types but are only used by dashboard
export type { SystemInfo } from '@/shared/types';
export type { RestartEvent } from './history';
import type { SystemInfo, HostStatus, RuntimeInfo } from '@/shared/types';
import type { BackupObservability, BackupSummary } from '@/features/backups/services';
import type { MetricsSnapshot } from '../lib/overviewBoard';
import type { RestartEvent } from './history';

export interface DashboardContainerStatus {
  inDocker: boolean;
  status: string;
  image?: string;
}

export interface DashboardData {
  container?: DashboardContainerStatus | null;
  system?: SystemInfo;
  config?: Record<string, unknown>;
  host?: HostStatus;
  runtime?: RuntimeInfo;
  backups?: BackupObservability;
  /** Metric samples every 30s, oldest first. */
  metrics?: MetricsSnapshot[];
  /** Recent Node-RED restarts. */
  restarts?: RestartEvent[];
  /** Local backups, newest first. */
  backupList?: BackupSummary[];
  dockerSuccess: boolean;
  dockerLoading: boolean;
  dockerError: boolean;
}
