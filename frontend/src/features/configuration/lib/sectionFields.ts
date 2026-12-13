import { EDITOR_COLOR_FORM_FIELDS, type NodeRedConfigFormData } from '@/shared/types';

type FormField = keyof NodeRedConfigFormData;

/**
 * The form fields each form tab renders (keep in step with the section
 * components). Fields no tab renders (flowFile, userDir, ...) are in no list,
 * so they never badge a tab.
 */
export const TAB_FIELDS: Record<'basic' | 'tls' | 'logging' | 'editor', FormField[]> = {
  basic: ['uiPort', 'uiHost', 'httpAdminRoot', 'httpNodeRoot', 'disableEditor'],
  tls: [
    'credentialSecret', 'requireHttps', 'httpsPort', 'httpsCert', 'httpsKey', 'httpsCA', 'httpsPassphrase',
    'httpNodeCorsEnabled', 'httpNodeCorsOrigins', 'httpNodeCorsMethods', 'httpNodeCorsCredentials',
    'httpNodeCorsAllowedHeaders',
  ],
  logging: [
    'loggingConsoleLevel', 'loggingConsoleMetrics', 'loggingConsoleAudit',
    'loggingInternalLevel', 'loggingInternalMetrics', 'loggingInternalAudit',
  ],
  editor: [
    'editorPageTitle', 'editorPageFavicon', 'editorHeaderTitle', 'editorHeaderImage', 'editorHeaderUrl',
    'editorPaletteEditable', 'editorPaletteCatalogues', 'editorProjectsEnabled',
    'editorCodeLib', 'editorCodeTheme', 'editorCodeFontSize', 'editorUserMenu', 'editorTours',
    'editorLoginImage', 'editorLogoutRedirect', 'editorThemePreset',
    ...Object.values(EDITOR_COLOR_FORM_FIELDS),
  ],
};

/** Pending-field count per form tab id; tabs with none are absent. */
export function pendingCountsByTab(fields: Record<string, { pending: boolean }>): Record<string, number> {
  const counts: Record<string, number> = {};
  for (const [tab, tabFields] of Object.entries(TAB_FIELDS)) {
    const n = tabFields.filter((f) => fields[f]?.pending).length;
    if (n > 0) counts[tab] = n;
  }
  return counts;
}
