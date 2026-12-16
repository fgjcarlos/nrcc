import type { BackupEvent, BackupObservability, BackupSummary } from '@/features/backups/services/backupService';
import type { HostStatus, RuntimeInfo } from '@/shared/types';
import { ROUTES } from '@/shared/constants/routes';
import type { RestartEvent } from '../types/history';
import type { SecurityPosture } from './overviewSummary';

/**
 * Overview board (direction A): pure derivations from the data the page
 * fetches. Nothing here guesses; a missing input yields an empty result.
 */

export interface MetricsSnapshot {
  timestamp: string;
  available: boolean;
  cpuPercent: number;
  memoryPercent: number;
  diskPercent: number;
}

export type MetricKey = 'cpuPercent' | 'memoryPercent' | 'diskPercent';

/** One metric over time, oldest first, skipping samples taken while unavailable. */
export function metricSeries(snapshots: MetricsSnapshot[] | undefined, key: MetricKey): number[] {
  return (snapshots ?? []).filter((sample) => sample.available).map((sample) => sample[key]);
}

const HOUR = 3_600_000;
const DAY = 24 * HOUR;

/** Restarts per hour for the last `hours` hours, oldest first. */
export function restartSeries(events: RestartEvent[] | undefined, now: number, hours = 12): number[] {
  const buckets = new Array<number>(hours).fill(0);
  for (const event of events ?? []) {
    const age = now - new Date(event.timestamp).getTime();
    if (Number.isNaN(age) || age < 0 || age >= hours * HOUR) continue;
    buckets[hours - 1 - Math.floor(age / HOUR)] += 1;
  }
  return buckets;
}

/** Restarts within the last 24 hours. */
export function restartsLastDay(events: RestartEvent[] | undefined, now: number): number {
  return (events ?? []).filter((event) => {
    const age = now - new Date(event.timestamp).getTime();
    return age >= 0 && age < DAY;
  }).length;
}

export type BackupDayState = 'ok' | 'failed' | 'none';

export interface BackupDay {
  /** Local calendar day, YYYY-MM-DD. */
  day: string;
  state: BackupDayState;
  count: number;
}

function localDay(time: number): string {
  const date = new Date(time);
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${date.getFullYear()}-${month}-${day}`;
}

/**
 * The last `days` calendar days, oldest first. A day with a backup is ok; a
 * day whose only trace is a failed run is failed; otherwise none.
 */
export function backupDays(
  backups: BackupSummary[] | undefined,
  events: BackupEvent[] | undefined,
  now: number,
  days = 14,
): BackupDay[] {
  const result: BackupDay[] = [];
  const index = new Map<string, BackupDay>();
  for (let offset = days - 1; offset >= 0; offset -= 1) {
    const entry: BackupDay = { day: localDay(now - offset * DAY), state: 'none', count: 0 };
    result.push(entry);
    index.set(entry.day, entry);
  }
  for (const backup of backups ?? []) {
    const entry = index.get(localDay(new Date(backup.createdAt).getTime()));
    if (entry) {
      entry.count += 1;
      entry.state = 'ok';
    }
  }
  for (const event of events ?? []) {
    if (event.status !== 'error') continue;
    const entry = index.get(localDay(new Date(event.occurredAt).getTime()));
    if (entry && entry.state === 'none') entry.state = 'failed';
  }
  return result;
}

export type AttentionSeverity = 'alarm' | 'warn' | 'info';

export interface AttentionItem {
  id:
    | 'hostNotReady'
    | 'runtimeDown'
    | 'adminAuth'
    | 'noBackup'
    | 'staleBackup'
    | 'schedulerOff'
    | 'lastRunFailed'
    | 'https'
    | 'libraryUpdates';
  severity: AttentionSeverity;
  to: string;
}

export interface AttentionInput {
  host?: HostStatus;
  runtime?: RuntimeInfo;
  posture?: SecurityPosture;
  backups?: BackupObservability;
  /** Installed npm packages with a newer release; undefined when unknown. */
  libraryUpdates?: number;
  now: number;
}

/** Backups older than this are flagged even when the scheduler is on. */
export const STALE_BACKUP_MS = 2 * DAY;

/**
 * What needs the operator, most severe first. Each item names one risk and
 * the page that fixes it; unknown inputs add nothing.
 */
export function attentionItems({ host, runtime, posture, backups, libraryUpdates, now }: AttentionInput): AttentionItem[] {
  const items: AttentionItem[] = [];
  if (host && !host.ready) items.push({ id: 'hostNotReady', severity: 'alarm', to: ROUTES.host });
  if (runtime && (runtime.status === 'stopped' || runtime.status === 'error')) {
    items.push({ id: 'runtimeDown', severity: 'alarm', to: ROUTES.host });
  }
  if (posture && !posture.adminAuth) items.push({ id: 'adminAuth', severity: 'alarm', to: ROUTES.security });
  if (backups) {
    const latest = backups.latestBackup?.createdAt ? new Date(backups.latestBackup.createdAt).getTime() : NaN;
    if (!backups.latestBackup) items.push({ id: 'noBackup', severity: 'alarm', to: ROUTES.backups });
    else if (!Number.isNaN(latest) && now - latest > STALE_BACKUP_MS) {
      items.push({ id: 'staleBackup', severity: 'warn', to: ROUTES.backups });
    }
    if (backups.scheduler && !backups.scheduler.enabled) items.push({ id: 'schedulerOff', severity: 'warn', to: ROUTES.backups });
    if (backups.scheduler?.lastError) items.push({ id: 'lastRunFailed', severity: 'warn', to: ROUTES.backups });
  }
  if (posture && posture.adminAuth && !posture.requireHttps) items.push({ id: 'https', severity: 'warn', to: ROUTES.security });
  if (libraryUpdates && libraryUpdates > 0) items.push({ id: 'libraryUpdates', severity: 'info', to: ROUTES.libraries });
  const rank: Record<AttentionSeverity, number> = { alarm: 0, warn: 1, info: 2 };
  return items.sort((a, b) => rank[a.severity] - rank[b.severity]);
}

export interface ActivityItem {
  id: string;
  at: string;
  kind: 'backup' | 'restart';
  status: 'success' | 'error' | 'info';
  /** Backup event type, or 'restart'. */
  type: string;
  detail?: string;
}

/** Backup events and Node-RED restarts merged, newest first. */
export function recentActivity(
  backupEvents: BackupEvent[] | undefined,
  restarts: RestartEvent[] | undefined,
  limit = 6,
): ActivityItem[] {
  const items: ActivityItem[] = [
    ...(backupEvents ?? []).map((event): ActivityItem => ({
      id: `backup-${event.id}`,
      at: event.occurredAt,
      kind: 'backup',
      status: event.status,
      type: event.type,
      detail: event.backupName ?? event.message,
    })),
    ...(restarts ?? []).map((event, index): ActivityItem => ({
      id: `restart-${event.timestamp}-${index}`,
      at: event.timestamp,
      kind: 'restart',
      status: event.exitCode === 0 ? 'info' : 'error',
      type: 'restart',
      detail: event.exitCode === 0 ? undefined : `exit ${event.exitCode}`,
    })),
  ];
  return items
    .filter((item) => !Number.isNaN(new Date(item.at).getTime()))
    .sort((a, b) => new Date(b.at).getTime() - new Date(a.at).getTime())
    .slice(0, limit);
}

/** Compact uptime: 3d 4h, 5h 12m, 42m, or 30s. */
export function formatUptime(seconds: number | undefined): string | undefined {
  if (seconds === undefined || !Number.isFinite(seconds) || seconds < 0) return undefined;
  const days = Math.floor(seconds / 86_400);
  const hours = Math.floor((seconds % 86_400) / 3_600);
  const minutes = Math.floor((seconds % 3_600) / 60);
  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  if (minutes > 0) return `${minutes}m`;
  return `${Math.floor(seconds)}s`;
}

/** Signed relative time in the active locale: "in 3 hours" or "2 days ago". */
export function formatRelative(iso: string, locale: string, now: number): string {
  const seconds = Math.round((new Date(iso).getTime() - now) / 1000);
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' });
  const abs = Math.abs(seconds);
  if (abs < 3600) return rtf.format(Math.trunc(seconds / 60), 'minute');
  if (abs < 172_800) return rtf.format(Math.trunc(seconds / 3600), 'hour');
  return rtf.format(Math.trunc(seconds / 86_400), 'day');
}
