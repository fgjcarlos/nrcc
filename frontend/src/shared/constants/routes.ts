/**
 * Every in-app path lives here so links, redirects and the navigation
 * cannot drift apart. The UI has five sections; a section with more than
 * one page shows its pages as a sub-navigation (see `sections`).
 */
export const ROUTES = {
  overview: '/overview',
  configuration: '/configuration',
  security: '/configuration/security',
  environment: '/configuration/environment',
  backups: '/backups',
  nodeRed: '/node-red',
  host: '/node-red/host',
  libraries: '/node-red/libraries',
  updates: '/node-red/updates',
  logs: '/node-red/logs',
  admin: '/admin',
  users: '/admin/users',
  profile: '/profile',
  login: '/login',
  setup: '/setup',
} as const;

export type SectionId = 'overview' | 'configuration' | 'backups' | 'nodeRed' | 'admin';

export interface SectionPage {
  to: string;
  labelKey: string;
  adminOnly?: boolean;
}

export interface Section {
  id: SectionId;
  /** Where the sidebar link points: the section's first page. */
  to: string;
  /** Path prefix that marks the section active. */
  prefix: string;
  labelKey: string;
  adminOnly?: boolean;
  pages: SectionPage[];
}

export const SECTIONS: Section[] = [
  {
    id: 'overview',
    to: ROUTES.overview,
    prefix: ROUTES.overview,
    labelKey: 'dashboard:overview',
    pages: [],
  },
  {
    id: 'configuration',
    to: ROUTES.configuration,
    prefix: ROUTES.configuration,
    labelKey: 'configuration:pageTitle',
    pages: [
      { to: ROUTES.configuration, labelKey: 'common:nav.settings' },
      { to: ROUTES.security, labelKey: 'security:title' },
      { to: ROUTES.environment, labelKey: 'env-vars:pageTitle' },
    ],
  },
  {
    id: 'backups',
    to: ROUTES.backups,
    prefix: ROUTES.backups,
    labelKey: 'backups:backupsTitle',
    pages: [],
  },
  {
    id: 'nodeRed',
    to: ROUTES.host,
    prefix: ROUTES.nodeRed,
    labelKey: 'common:nav.nodeRed',
    pages: [
      { to: ROUTES.host, labelKey: 'bootstrap:bootstrapTitle' },
      { to: ROUTES.libraries, labelKey: 'libraries:title', adminOnly: true },
      { to: ROUTES.updates, labelKey: 'updates:title', adminOnly: true },
      { to: ROUTES.logs, labelKey: 'logs:title', adminOnly: true },
    ],
  },
  {
    id: 'admin',
    to: ROUTES.users,
    prefix: ROUTES.admin,
    labelKey: 'common:nav.admin',
    adminOnly: true,
    pages: [{ to: ROUTES.users, labelKey: 'auth:userManagement', adminOnly: true }],
  },
];

/** The section a path belongs to, if any. */
export function sectionForPath(pathname: string): Section | undefined {
  return SECTIONS.find((section) => pathname === section.prefix || pathname.startsWith(`${section.prefix}/`));
}

/** The pages of a section the given role may open. */
export function visiblePages(section: Section, isAdmin: boolean): SectionPage[] {
  return section.pages.filter((page) => isAdmin || !page.adminOnly);
}
