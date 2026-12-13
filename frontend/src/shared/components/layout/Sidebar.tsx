import { type ComponentType } from 'react';
import { Link, useLocation, useNavigate } from 'react-router-dom';
import {
  DatabaseBackup,
  LayoutGrid,
  SlidersHorizontal,
  UsersRound,
  Workflow,
  X,
} from 'lucide-react';
import { cn } from '@/shared/lib/utils';
import { useAuth } from '@/features/auth/hooks/useAuth';
import { useT } from '@/i18n';
import { NrccMark } from '@/shared/components/NrccMark';
import { UserMenu } from './UserMenu';
import { usePendingUpdates } from '@/features/updates/hooks/usePendingUpdates';
import { CountBadge } from '@/shared/components/ui';
import { SECTIONS, type SectionId } from '@/shared/constants/routes';

type NavItemDef = { to: string; prefix: string; labelKey: string; icon: ComponentType<{ className?: string }>; badgeCount?: number };

const SECTION_ICONS: Record<SectionId, ComponentType<{ className?: string }>> = {
  overview: LayoutGrid,
  configuration: SlidersHorizontal,
  backups: DatabaseBackup,
  nodeRed: Workflow,
  admin: UsersRound,
};


function NavItem({ item, iconOnly, onNavigate }: { item: NavItemDef; iconOnly: boolean; onNavigate?: () => void }) {
  const { t } = useT();
  const { pathname } = useLocation();
  const label = t(item.labelKey);
  const badgeCount = item.badgeCount ?? 0;
  const badgeLabel = t('updates:badge', { count: badgeCount });
  // A section stays active on every one of its pages.
  const isActive = pathname === item.prefix || pathname.startsWith(`${item.prefix}/`);
  return (
    <li>
      <Link
        to={item.to}
        onClick={onNavigate}
        title={iconOnly ? label : undefined}
        aria-label={iconOnly ? (badgeCount > 0 ? `${label}, ${badgeLabel}` : label) : undefined}
        aria-current={isActive ? 'page' : undefined}
        className={cn(
          'rail-control relative flex min-h-11 items-center gap-3 rounded-field px-3 text-sm font-medium transition-colors duration-150',
          iconOnly && 'justify-center px-0',
          isActive && 'sidebar-nav-link-active font-semibold',
        )}
      >
        <item.icon className="h-5 w-5 shrink-0 stroke-[1.8]" aria-hidden="true" />
        {!iconOnly && <span className="truncate">{label}</span>}
        <CountBadge count={badgeCount} label={badgeLabel} className={iconOnly ? 'absolute right-1 top-1 h-4 min-w-4 px-1 text-[10px]' : 'ml-auto'} />
      </Link>
    </li>
  );
}

export interface SidebarProps {
  /** `rail`: persistent, collapsible (lg and up). `drawer`: inside the mobile drawer. */
  mode?: 'rail' | 'drawer';
  /** Drawer mode: closes the drawer (close button, followed link). */
  onClose?: () => void;
  /** Rail mode: icons only. The toggle lives in the header. */
  collapsed?: boolean;
}

/**
 * Sidebar: the ink navigation rail (DESIGN.md). Labelled links (icon
 * plus text) that collapse to icons on desktop; admin links sit in one
 * labelled "Administration" group shown only to admins.
 */
export function Sidebar({ mode = 'rail', onClose, collapsed = false }: SidebarProps) {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const { t } = useT();
  const isAdmin = user?.role === 'admin';
  const pending = usePendingUpdates();
  const isDrawer = mode === 'drawer';

  const iconOnly = collapsed && !isDrawer;

  const handleLogout = () => {
    logout();
    navigate('/login');
  };

  return (
    <aside
      data-testid="app-sidebar"
      className={cn(
        'app-sidebar-shell flex h-full min-h-full flex-col border-r',
        iconOnly ? 'w-16' : 'w-64',
      )}
    >
      <div className={cn('rail-hairline flex min-h-16 items-center gap-2 border-b', iconOnly ? 'justify-center px-2' : 'px-3')}>
        <NrccMark tone="rail" size="sm" />
        {!iconOnly && <span className="flex-1 text-sm font-bold tracking-wide">NRCC</span>}
        {isDrawer && (
          <button
            type="button"
            onClick={onClose}
            className="rail-control grid h-11 w-11 place-items-center rounded-field"
            aria-label={t('common:layout.closeNavigation')}
          >
            <X className="h-5 w-5" aria-hidden="true" />
          </button>
        )}
      </div>

      <nav className="flex-1 overflow-y-auto px-2 py-3" aria-label={t('common:layout.mainNavigation')}>
        <ul className="space-y-1">
          {SECTIONS.filter((section) => isAdmin || !section.adminOnly).map((section) => (
            <NavItem
              key={section.id}
              item={{ to: section.to, prefix: section.prefix, labelKey: section.labelKey, icon: SECTION_ICONS[section.id], badgeCount: section.id === 'nodeRed' ? pending.total : 0 }}
              iconOnly={iconOnly}
              onNavigate={onClose}
            />
          ))}
        </ul>
      </nav>

      {user && (
        <div className="rail-hairline border-t p-2">
          <UserMenu user={user} onLogout={handleLogout} compact={iconOnly} />
        </div>
      )}
    </aside>
  );
}
