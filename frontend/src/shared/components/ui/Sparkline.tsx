import { useId } from 'react';
import { cn } from '@/shared/lib/utils';
import { LEVEL_COLOR, sparklinePaths, type StatLevel } from './sparklineMath';

export interface SparklineProps {
  values: number[];
  level?: StatLevel;
  className?: string;
}

/** Decorative trend line with a soft fill (the Tessera stat sparkline). */
export function Sparkline({ values, level = 'ok', className }: SparklineProps) {
  const gradientId = useId();
  const paths = sparklinePaths(values);
  if (!paths) return null;
  const color = LEVEL_COLOR[level];
  return (
    <svg
      viewBox="0 0 100 30"
      preserveAspectRatio="none"
      className={cn('overflow-visible', className)}
      aria-hidden="true"
      data-testid="sparkline"
    >
      <defs>
        <linearGradient id={gradientId} x1="0" x2="0" y1="0" y2="1">
          <stop offset="0%" stopColor={color} stopOpacity="0.28" />
          <stop offset="100%" stopColor={color} stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d={paths.area} fill={`url(#${gradientId})`} />
      <path
        d={paths.line}
        fill="none"
        stroke={color}
        strokeWidth="1.75"
        vectorEffect="non-scaling-stroke"
        strokeLinejoin="round"
      />
    </svg>
  );
}
