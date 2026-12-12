/** Pure helpers for the Tessera stat sparkline (kept apart for fast refresh). */

export type StatLevel = 'ok' | 'warn' | 'alarm';

/** Stroke colour per level: the accent while normal, state colours otherwise. */
export const LEVEL_COLOR: Record<StatLevel, string> = {
  ok: 'var(--ds-accent-primary)',
  warn: 'var(--ds-warning)',
  alarm: 'var(--ds-danger)',
};

/** The level of a value against optional warn and alarm thresholds. */
export function levelFor(value: number | undefined, warn?: number, alarm?: number): StatLevel {
  if (value === undefined || Number.isNaN(value)) return 'ok';
  if (alarm !== undefined && value >= alarm) return 'alarm';
  if (warn !== undefined && value >= warn) return 'warn';
  return 'ok';
}

/**
 * Line and area paths for a 100x30 viewBox. The series is scaled to its own
 * range (a flat series sits on the baseline); fewer than two points draw
 * nothing.
 */
export function sparklinePaths(values: number[]): { line: string; area: string } | null {
  const points = values.filter((value) => Number.isFinite(value));
  if (points.length < 2) return null;
  const min = Math.min(...points);
  const max = Math.max(...points);
  const span = max - min || 1;
  const line = points
    .map((value, index) => {
      const x = (index / (points.length - 1)) * 100;
      const y = 28 - ((value - min) / span) * 26;
      return `${index ? 'L' : 'M'}${x.toFixed(2)},${y.toFixed(2)}`;
    })
    .join('');
  return { line, area: `${line}L100,30L0,30Z` };
}
