import { describe, expect, it } from 'vitest';
import type { BackupEvent, BackupObservability, BackupSummary } from '@/features/backups/services/backupService';
import type { HostStatus } from '@/shared/types';
import {
  attentionItems,
  backupDays,
  formatRelative,
  formatUptime,
  metricSeries,
  recentActivity,
  restartSeries,
  restartsLastDay,
} from './overviewBoard';

const NOW = new Date(2026, 11, 12, 12, 0, 0).getTime();
const hoursAgo = (h: number) => new Date(NOW - h * 3_600_000).toISOString();

const backup = (createdAt: string): BackupSummary => ({
  id: createdAt, name: 'auto', type: 'auto', createdAt, triggeredBy: 'scheduler', fileCount: 3, totalSize: 10,
});

const observability = (overrides: Partial<BackupObservability> = {}): BackupObservability => ({
  scheduler: {
    enabled: true, scheduled: true, schedule: 'daily', customSchedule: '', activeSpec: '0 2 * * *',
    nextRunAt: '', lastRunAt: '', lastSuccessAt: '',
  },
  storage: { totalBackups: 1, totalSize: 10, manualCount: 0, autoCount: 1, preRestoreCount: 0 },
  latestBackup: backup(hoursAgo(3)),
  recentEvents: [],
  ...overrides,
});

describe('metricSeries', () => {
  it('keeps the order and drops unavailable samples', () => {
    const series = metricSeries([
      { timestamp: 'a', available: true, cpuPercent: 10, memoryPercent: 40, diskPercent: 70 },
      { timestamp: 'b', available: false, cpuPercent: 0, memoryPercent: 0, diskPercent: 0 },
      { timestamp: 'c', available: true, cpuPercent: 30, memoryPercent: 41, diskPercent: 70 },
    ], 'cpuPercent');
    expect(series).toEqual([10, 30]);
    expect(metricSeries(undefined, 'diskPercent')).toEqual([]);
  });
});

describe('restarts', () => {
  const events = [0.5, 1.5, 1.7, 30].map((h) => ({ timestamp: hoursAgo(h), exitCode: 1, attempt: 1, maxAttempts: 5 }));

  it('buckets restarts per hour, oldest first', () => {
    expect(restartSeries(events, NOW, 3)).toEqual([0, 2, 1]);
  });

  it('counts the last 24 hours only', () => {
    expect(restartsLastDay(events, NOW)).toBe(3);
  });
});

describe('backupDays', () => {
  it('marks days with a backup, failed runs and empty days', () => {
    const failed: BackupEvent = { id: 'e1', type: 'scheduler-error', status: 'error', occurredAt: hoursAgo(48) };
    const days = backupDays([backup(hoursAgo(1)), backup(hoursAgo(2))], [failed], NOW, 3);
    expect(days.map((d) => d.state)).toEqual(['failed', 'none', 'ok']);
    expect(days[2].count).toBe(2);
  });

  it('keeps a day ok when a backup and a failure share it', () => {
    const failed: BackupEvent = { id: 'e1', type: 'scheduler-error', status: 'error', occurredAt: hoursAgo(1) };
    expect(backupDays([backup(hoursAgo(2))], [failed], NOW, 1)[0].state).toBe('ok');
  });
});

describe('attentionItems', () => {
  const posture = { adminAuth: true, httpNodeAuth: true, httpStaticAuth: true, requireHttps: true };

  it('adds package updates as the lowest-priority item', () => {
    const items = attentionItems({ posture: { ...posture, requireHttps: false }, libraryUpdates: 3, now: NOW });
    expect(items.map((i) => [i.id, i.severity])).toEqual([['https', 'warn'], ['libraryUpdates', 'info']]);
    expect(attentionItems({ posture, libraryUpdates: 0, now: NOW })).toEqual([]);
  });

  it('is empty when every input is healthy', () => {
    expect(attentionItems({ posture, backups: observability(), runtime: { status: 'running', uptime: 1 }, now: NOW })).toEqual([]);
  });

  it('adds nothing for inputs that are not reported', () => {
    expect(attentionItems({ now: NOW })).toEqual([]);
  });

  it('lists alarms before warnings', () => {
    const items = attentionItems({
      posture: { ...posture, adminAuth: false },
      backups: observability({ latestBackup: backup(hoursAgo(72)) }),
      host: { ready: false } as HostStatus,
      now: NOW,
    });
    expect(items.map((i) => i.id)).toEqual(['hostNotReady', 'adminAuth', 'staleBackup']);
    expect(items[1].to).toBe('/configuration/security');
  });

  it('flags a missing backup, a disabled scheduler and a failed run', () => {
    const backups = observability({ latestBackup: undefined });
    backups.scheduler = { ...backups.scheduler, enabled: false, lastError: 'disk full' };
    expect(attentionItems({ backups, now: NOW }).map((i) => i.id)).toEqual(['noBackup', 'schedulerOff', 'lastRunFailed']);
  });

  it('asks for HTTPS only once the editor is protected', () => {
    expect(attentionItems({ posture: { ...posture, requireHttps: false }, now: NOW }).map((i) => i.id)).toEqual(['https']);
    expect(attentionItems({ posture: { ...posture, adminAuth: false, requireHttps: false }, now: NOW }).map((i) => i.id)).toEqual(['adminAuth']);
  });
});

describe('recentActivity', () => {
  it('merges backups and restarts newest first', () => {
    const items = recentActivity(
      [{ id: 'b1', type: 'auto-create', status: 'success', occurredAt: hoursAgo(2), backupName: 'nightly' }],
      [{ timestamp: hoursAgo(1), exitCode: 137, attempt: 1, maxAttempts: 5 }],
    );
    expect(items.map((i) => [i.kind, i.status])).toEqual([['restart', 'error'], ['backup', 'success']]);
    expect(items[0].detail).toBe('exit 137');
    expect(items[1].detail).toBe('nightly');
  });
});

describe('formatUptime', () => {
  it.each([
    [undefined, undefined],
    [30, '30s'],
    [42 * 60, '42m'],
    [5 * 3600 + 12 * 60, '5h 12m'],
    [3 * 86_400 + 4 * 3600, '3d 4h'],
  ])('formats %s', (seconds, expected) => {
    expect(formatUptime(seconds)).toBe(expected);
  });
});

describe('formatRelative', () => {
  it('reads past and future times', () => {
    expect(formatRelative(hoursAgo(3), 'en', NOW)).toBe('3 hours ago');
    expect(formatRelative(hoursAgo(-5), 'en', NOW)).toBe('in 5 hours');
    expect(formatRelative(hoursAgo(72), 'es', NOW)).toBe('hace 3 días');
  });
});
