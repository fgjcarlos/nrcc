import { NavLink, useLocation } from 'react-router-dom';
import { useAuth } from '@/features/auth/hooks/useAuth';
import { useT } from '@/i18n';
import { cn } from '@/shared/lib/utils';
import { usePendingUpdates } from '@/features/updates/hooks/usePendingUpdates';
import { CountBadge } from '@/shared/components/ui';
import { ROUTES, sectionForPath, visiblePages } from '@/shared/constants/routes';

/**
 * The pages of the current section as a row of links (route-based, so a
 * page keeps its own URL). Hidden when the section has a single page the
 * user may open.
 */
export function SectionNav() {
  const { pathname } = useLocation();
  const { user } = useAuth();
  const { t } = useT();
  const pending = usePendingUpdates();
  const badgeCount: Record<string, number> = {
    [ROUTES.libraries]: pending.libraries,
    [ROUTES.updates]: pending.nodeRed ? 1 : 0,
  };
  const section = sectionForPath(pathname);
  if (!section) return null;
  const pages = visiblePages(section, user?.role === 'admin');
  if (pages.length < 2) return null;

  return (
    <nav aria-label={t('common:layout.sectionNavigation')} className="mb-5 border-b border-ds-border-subtle">
      <ul className="-mb-px flex flex-wrap gap-x-1">
        {pages.map((page) => (
          <li key={page.to}>
            <NavLink
              to={page.to}
              end
              className={({ isActive }) =>
                cn(
                  'inline-flex min-h-11 items-center border-b-2 px-3 text-sm font-medium transition-colors md:min-h-10',
                  isActive
                    ? 'border-ds-accent-primary text-ds-text-primary'
                    : 'border-transparent text-ds-text-muted hover:text-ds-text-primary',
                )
              }
            >
              {t(page.labelKey)}
              <CountBadge
                count={badgeCount[page.to] ?? 0}
                label={t('updates:badge', { count: badgeCount[page.to] ?? 0 })}
                className="ml-2"
              />
            </NavLink>
          </li>
        ))}
      </ul>
    </nav>
  );
}
