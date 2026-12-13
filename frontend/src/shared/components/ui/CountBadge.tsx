import { cn } from '@/shared/lib/utils';

export interface CountBadgeProps {
  count: number;
  /** Spoken text for the count (e.g. "3 updates available"); the digit alone is hidden from screen readers. */
  label: string;
  className?: string;
}

/** Small amber count pill; renders nothing for 0. Black text keeps 4.5:1 on amber in both themes. */
export function CountBadge({ count, label, className }: CountBadgeProps) {
  if (count <= 0) return null;
  return (
    <span
      className={cn(
        'inline-flex h-5 min-w-5 items-center justify-center rounded-selector bg-ds-warning px-1.5 text-xs font-semibold tabular-nums text-black',
        className,
      )}
    >
      <span aria-hidden="true">{count}</span>
      <span className="sr-only">{label}</span>
    </span>
  );
}
