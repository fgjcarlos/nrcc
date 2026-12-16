import type { ReactNode } from 'react';
import { Sparkline } from './Sparkline';
import { LEVEL_COLOR, type StatLevel } from './sparklineMath';

export interface StatTileProps {
  label: string;
  /** Formatted value; undefined renders an em dash. */
  value?: string;
  unit?: string;
  /** One short line under the value (context, totals). */
  detail?: ReactNode;
  /** Recent values, oldest first, for the sparkline. */
  series?: number[];
  level?: StatLevel;
  /** Text of the level badge, shown when the level is not ok. */
  levelLabel?: string;
  testId?: string;
  /** Denser tile for settings pages: small value, no sparkline, lower height. */
  compact?: boolean;
  /** Compact only: colour a positive value (e.g. "editable") in the success tone. */
  tone?: 'success';
}

/**
 * A single figure with its trend (the Tessera Stat widget): label, big
 * tabular value with its unit, a detail line and a sparkline that hides on
 * narrow tiles. Warn and alarm colour the value and add a worded badge, so
 * the state never relies on colour alone.
 */
export function StatTile({ label, value, unit, detail, series = [], level = 'ok', levelLabel, testId, compact, tone }: StatTileProps) {
  const hasValue = value !== undefined;
  if (compact) {
    return (
      <div data-testid={testId} className="tile min-w-0 overflow-hidden px-3 py-2.5">
        <div className="truncate text-xs font-semibold uppercase tracking-wide text-ds-text-muted">{label}</div>
        <div
          className="num mt-1 truncate text-lg font-bold leading-tight"
          style={level !== 'ok' && hasValue ? { color: LEVEL_COLOR[level] } : tone === 'success' && hasValue ? { color: 'var(--ds-on-tint-success)' } : undefined}
        >
          {hasValue ? value : '—'}
          {hasValue && unit && <span className="ml-1 text-xs font-normal text-ds-text-muted">{unit}</span>}
        </div>
        {detail && <div className="truncate text-xs text-ds-text-muted">{detail}</div>}
      </div>
    );
  }
  return (
    <div
      data-testid={testId}
      className="tile @container flex min-h-24 min-w-0 items-center gap-4 overflow-hidden px-4 py-4 sm:px-5"
    >
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <span className="truncate text-sm font-medium text-ds-text-muted">{label}</span>
          {level !== 'ok' && levelLabel && (
            <span
              className="rounded-selector px-1.5 py-px text-[10px] font-semibold uppercase tracking-wide"
              style={{ color: LEVEL_COLOR[level], background: `color-mix(in srgb, ${LEVEL_COLOR[level]} 15%, transparent)` }}
            >
              {levelLabel}
            </span>
          )}
        </div>
        <div
          className="num mt-1.5 truncate text-[28px] font-semibold leading-none tracking-tight @max-[200px]:text-[22px]"
          style={level === 'ok' || !hasValue ? undefined : { color: LEVEL_COLOR[level] }}
        >
          {hasValue ? value : '—'}
          {hasValue && unit && <span className="ml-1 text-sm font-normal tracking-normal text-ds-text-muted">{unit}</span>}
        </div>
        {detail && <div className="mt-1.5 truncate text-xs text-ds-text-muted">{detail}</div>}
      </div>
      <Sparkline
        values={series}
        level={level}
        className="hidden h-11 w-[40%] max-w-40 shrink-0 @[200px]:block"
      />
    </div>
  );
}
