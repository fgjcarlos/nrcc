import { cn } from '@/shared/lib/utils';

export interface CountBadgeProps {
  count: number;
  /** Spoken text for the count (e.g. "3 updates available"); the digit alone is hidden from screen readers. */
  label: string;
  /** Id of the badge, so another element can reference its spoken label (aria-describedby). */
  id?: string;
  className?: string;
}

/** Small amber count pill; renders nothing for 0. warning-content on warning keeps >=4.5:1 in both themes. */
export function CountBadge({ count, label, id, className }: CountBadgeProps) {
  if (count <= 0) return null;
  return (
    <span
      id={id}
      className={cn(
        'inline-flex h-5 min-w-5 items-center justify-center rounded-selector bg-warning px-1.5 text-xs font-semibold tabular-nums text-warning-content',
        className,
      )}
    >
      <span aria-hidden="true">{count}</span>
      <span className="sr-only">{label}</span>
    </span>
  );
}
