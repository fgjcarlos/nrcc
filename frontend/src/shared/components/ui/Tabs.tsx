import { Fragment, useId, useRef, type ElementType, type HTMLAttributes, type ReactNode } from 'react';
import { cn } from '@/shared/lib/utils';
import { CountBadge } from './CountBadge';

export interface TabItem<T extends string = string> {
  id: T;
  label: ReactNode;
  icon?: ElementType;
  /** Draws an aria-hidden divider before this tab (e.g. between tab groups). */
  separatorBefore?: boolean;
  /** Count pill after the label (hidden when 0). It stays out of the tab's name; `countLabel` is its spoken description. */
  count?: number;
  countLabel?: string;
}

export interface TabsProps<T extends string = string> {
  /** Accessible name of the tablist. */
  label: string;
  /** Prefix of the tab and panel ids: `${idBase}-tab-${id}`, `${idBase}-panel-${id}`. */
  idBase: string;
  items: TabItem<T>[];
  selected: T;
  onSelect: (id: T) => void;
  className?: string;
}

/** Roving tabindex: the next tab index for Left/Right/Home/End (wrapping), else null. */
function nextTabIndex(key: string, index: number, count: number): number | null {
  if (key === 'ArrowRight') return (index + 1) % count;
  if (key === 'ArrowLeft') return (index - 1 + count) % count;
  if (key === 'Home') return 0;
  if (key === 'End') return count - 1;
  return null;
}

/**
 * WAI-ARIA tablist (DESIGN.md Navigation › Tabs): roving tabindex, automatic
 * activation on Left/Right/Home/End, 36px tabs (44px below md) on a hairline
 * baseline that wrap instead of scrolling, the selected tab in conductor blue
 * over a 2px underline. Pair with TabPanel.
 */
export function Tabs<T extends string>({ label, idBase, items, selected, onSelect, className }: TabsProps<T>) {
  const tabRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const countIdBase = useId();

  return (
    <div
      role="tablist"
      aria-label={label}
      className={cn('flex flex-wrap gap-x-1 border-b border-ds-border-subtle', className)}
    >
      {items.map((item, index) => {
        const Icon = item.icon;
        const isSelected = item.id === selected;
        const countId = item.count ? `${countIdBase}-${item.id}` : undefined;
        return (
          <Fragment key={item.id}>
            {item.separatorBefore && (
              <span aria-hidden="true" data-testid="tab-separator" className="mx-1.5 my-2 w-px self-stretch bg-ds-border-subtle" />
            )}
            <button
              ref={(el) => { tabRefs.current[index] = el; }}
              type="button"
              role="tab"
              id={`${idBase}-tab-${item.id}`}
              aria-selected={isSelected}
              aria-controls={`${idBase}-panel-${item.id}`}
              aria-describedby={countId}
              tabIndex={isSelected ? 0 : -1}
              onClick={() => onSelect(item.id)}
              onKeyDown={(event) => {
                const next = nextTabIndex(event.key, index, items.length);
                if (next === null) return;
                event.preventDefault();
                onSelect(items[next].id);
                tabRefs.current[next]?.focus();
              }}
              className={cn(
                '-mb-px flex min-h-11 items-center gap-2 border-b-2 px-3 py-2 text-sm font-medium whitespace-nowrap transition-colors md:min-h-9',
                isSelected
                  ? 'border-primary text-primary'
                  : 'border-transparent text-ds-text-muted hover:border-[var(--ds-border-strong)] hover:text-ds-text-primary'
              )}
            >
              {Icon && <Icon className="h-4 w-4" aria-hidden="true" />}
              {item.label}
              {countId && item.count && (
                <span aria-hidden="true">
                  <CountBadge id={countId} count={item.count} label={item.countLabel ?? ''} />
                </span>
              )}
            </button>
          </Fragment>
        );
      })}
    </div>
  );
}

export interface TabPanelProps extends HTMLAttributes<HTMLDivElement> {
  idBase: string;
  selected: string;
}

/** The panel of the selected tab, labelled by it. */
export function TabPanel({ idBase, selected, className, ...props }: TabPanelProps) {
  return (
    <div
      role="tabpanel"
      id={`${idBase}-panel-${selected}`}
      aria-labelledby={`${idBase}-tab-${selected}`}
      tabIndex={0}
      className={cn('focus-visible:outline-offset-4', className)}
      {...props}
    />
  );
}
