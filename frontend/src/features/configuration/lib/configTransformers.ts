import {
  editorColorsFromFormData,
  editorColorsToFormData,
  httpNodeCorsFromFormData,
  httpNodeCorsToFormData,
  type HTTPNodeCorsConfig,
  type NodeRedConfigFormData,
  type LoggingLevel,
  type EditorColors,
  type EditorTheme,
  type RuntimeStateSettings,
} from '@/shared/types';

/**
 * Shape of the raw Node-RED config response consumed by configToFormData.
 *
 * This models the READ response, which is external data: enum-like fields
 * (log level, code editor lib, deploy type) arrive as plain strings and are
 * narrowed to the domain unions at the point of use. The index signature
 * keeps the door open for the many other Node-RED settings without resorting
 * to `as any` on the fields we actually read.
 */

/**
 * One Node-RED editor account. `permissions` is the only vocabulary
 * Node-RED accepts: "*" (full access) or "read" (read-only editor).
 */
interface AdminAuthUserResponse {
  username?: string;
  permissions?: '*' | 'read';
}

/**
 * The `adminAuth` block as the backend reports it. The block
 * carries every account plus the session expiry, so it must never be
 * reconstructed from a single account.
 */
interface AdminAuthResponse {
  type?: string;
  users?: AdminAuthUserResponse[];
  sessionExpiryTime?: number;
}

/**
 * Node-RED basic-auth surface (`httpNodeAuth` / `httpStaticAuth`).
 * Node-RED expects `{ user, pass }`; `pass` is a bcrypt hash.
 */
interface BasicAuthResponse {
  user?: string;
  pass?: string;
}

interface LoggingHandlerResponse {
  level?: string;
  metrics?: boolean;
  audit?: boolean;
}

interface EditorThemeResponse {
  page?: { title?: string; favicon?: string };
  header?: { title?: string; image?: string; url?: string };
  deployButton?: { type?: string; label?: string; icon?: string };
  palette?: { editable?: boolean; catalogues?: string[] };
  projects?: { enabled?: boolean };
  codeEditor?: { lib?: string; options?: { theme?: string; fontSize?: number } };
  theme?: string;
  userMenu?: boolean;
  tours?: boolean;
  login?: { image?: string };
  logout?: { redirect?: string };
}

interface HttpsResponse {
  key?: string;
  cert?: string;
  ca?: string;
  port?: number;
  passphrase?: string;
}

export interface NodeRedConfigResponse {
  uiPort?: number;
  uiHost?: string;
  httpAdminRoot?: string | false;
  httpNodeRoot?: string | false;
  disableEditor?: boolean;
  projectsEnabled?: boolean;
  adminAuth?: AdminAuthResponse;
  httpNodeAuth?: BasicAuthResponse;
  httpStaticAuth?: BasicAuthResponse;
  logging?: { console?: LoggingHandlerResponse; internal?: LoggingHandlerResponse };
  runtimeConsoleLogging?: {
    configuredLevel?: string | null;
    runningLevel?: string | null;
    status?: 'applied' | 'pending' | 'unknown';
  };
  credentialStore?: { path: string; state: 'configured' | 'generated' | 'plaintext' | 'none' | 'unknown' };
  flowFile?: string;
  userDir?: string;
  nodesDir?: string;
  editorTheme?: EditorThemeResponse;
  // Custom editor colors.
  editorColors?: EditorColors;
  runtimeState?: RuntimeStateSettings;
  lang?: string;
  // Security slice — credentialSecret write-only;
  // requireHttps and https mirror the catalog.
  credentialSecret?: string;
  requireHttps?: boolean;
  https?: HttpsResponse;
  // CORS for http-in endpoints.
  httpNodeCors?: HTTPNodeCorsConfig;
  [key: string]: unknown;
}

/**
 * API payload shape for the surfaces the configuration form owns.
 *
 * The authentication surfaces (`adminAuth`, `httpNodeAuth`,
 * `httpStaticAuth`) are deliberately absent. They are owned by the
 * `/security` boundary cards, which edit every account, the per-account
 * permission and the session expiry. The configuration form used to
 * rebuild `adminAuth` from two single-account legacy fields and hardcode
 * `permissions: '*'`, so an unrelated visual edit replaced the complete
 * Node-RED authentication model with one wildcard account.
 *
 * The backend preserves every surface a payload omits, so submitting only
 * the edited capabilities is enough.
 */
export interface ConfigPayload {
  uiPort: number;
  uiHost: string;
  httpAdminRoot: string;
  httpNodeRoot: string;
  disableEditor?: boolean;
  projectsEnabled: boolean;
  logging?: {
    console?: { level?: LoggingLevel; metrics: boolean; audit?: boolean };
    internal?: { level?: LoggingLevel; metrics: boolean; audit?: boolean };
  };
  flowFile: string;
  userDir?: string;
  nodesDir?: string;
  editorTheme?: EditorTheme;
  editorColors?: EditorColors;
  runtimeState?: RuntimeStateSettings;
  lang: string;
  // Security slice — credentialSecret only on rotation;
  // requireHttps always round-trips; https only when at least one
  // field is set.
  credentialSecret?: string;
  requireHttps?: boolean;
  https?: {
    key?: string;
    cert?: string;
    ca?: string;
    port?: number;
    passphrase?: string;
  };
  // CORS for http-in endpoints. Absent key = disabled.
  httpNodeCors?: HTTPNodeCorsConfig;
}

/**
 * Convert form data to API payload
 * Pure function with no React dependencies
 *
 * `changedFields` lists the form fields the operator changed; the logging
 * properties and page.css are left out of the payload when it does not list
 * them. Omitted, all of them are sent.
 */
export function formDataToConfigPayload(
  formData: NodeRedConfigFormData,
  changedFields?: ReadonlySet<keyof NodeRedConfigFormData>,
): ConfigPayload {
  const config: Record<string, unknown> = {};

  // Basic
  config.uiPort = formData.uiPort;
  config.uiHost = formData.uiHost || '0.0.0.0';
  config.httpAdminRoot = formData.httpAdminRoot || '/';
  config.httpNodeRoot = formData.httpNodeRoot || '/';
  if (formData.disableEditor) config.disableEditor = true;

  // Authentication — intentionally not part of this payload.
  //
  // The admin / node-http / static auth surfaces are owned by
  // the `/security` boundary cards (AdminAuthBoundaryCard and
  // HttpBasicAuthBoundaryCard), which edit every account, the per-account
  // `read` / `*` permission and the session expiry, and apply them through
  // `POST /api/config/apply`. Reconstructing them here from the legacy
  // single-account form fields produced a destructive payload: every other
  // account was dropped and the surviving one was rewritten with
  // `permissions: '*'`, so a harmless visual edit silently escalated and
  // truncated Node-RED's authentication model.
  //
  // The backend preserves every security surface a payload omits, so the
  // configuration form only submits the capabilities it owns.

  // Projects
  config.projectsEnabled = formData.projectsEnabled;

  // Logging — only the console properties the operator changed. A property
  // the form did not change is never sent, so a hand-written expression such
  // as `metrics: process.env.X === "1"` (unreadable, shown as false) is not
  // overwritten by the form's reading of it. NRCC writes no other handler:
  // Node-RED ignores one without a handler function.
  const sends = (field: keyof NodeRedConfigFormData) => !changedFields || changedFields.has(field);
  const consoleLogging: Record<string, unknown> = {};
  if (formData.loggingConsoleLevel && sends('loggingConsoleLevel')) consoleLogging.level = formData.loggingConsoleLevel;
  if (sends('loggingConsoleMetrics')) consoleLogging.metrics = formData.loggingConsoleMetrics;
  if (formData.loggingConsoleAudit !== undefined && sends('loggingConsoleAudit')) consoleLogging.audit = formData.loggingConsoleAudit;
  if (Object.keys(consoleLogging).length > 0) config.logging = { console: consoleLogging };

  // Files
  config.flowFile = formData.flowFile || 'flows.json';
  if (formData.userDir) config.userDir = formData.userDir;
  if (formData.nodesDir) config.nodesDir = formData.nodesDir;

  // Editor Theme
  const editorTheme: Record<string, unknown> = {};

  // Page settings (title, favicon, css). Use `!== undefined` rather than
  // truthy so clearing an input to "" actually clears the persisted value
  // instead of silently keeping the previous one.
  const page: Record<string, unknown> = {};
  if (formData.editorPageTitle !== undefined) page.title = formData.editorPageTitle;
  if (formData.editorPageFavicon !== undefined) page.favicon = formData.editorPageFavicon;
  // The form does not show page.css: an unchanged value is left out and the
  // backend keeps the operator's stylesheet.
  if (formData.editorPageCss !== undefined && sends('editorPageCss')) page.css = formData.editorPageCss;
  if (Object.keys(page).length > 0) editorTheme.page = page;

  // Header settings (title, image, url). Same explicit-undefined rule so
  // emptying the Header Title field actually clears it server-side.
  const header: Record<string, unknown> = {};
  if (formData.editorHeaderTitle !== undefined) header.title = formData.editorHeaderTitle;
  if (formData.editorHeaderImage !== undefined) header.image = formData.editorHeaderImage;
  if (formData.editorHeaderUrl !== undefined) header.url = formData.editorHeaderUrl;
  if (Object.keys(header).length > 0) editorTheme.header = header;

  // Deploy Button (previously dropped on the floor by the transformer).
  if (
    formData.editorDeployType !== undefined ||
    formData.editorDeployLabel !== undefined ||
    formData.editorDeployIcon !== undefined
  ) {
    const deployButton: Record<string, unknown> = {};
    if (formData.editorDeployType !== undefined) deployButton.type = formData.editorDeployType;
    if (formData.editorDeployLabel !== undefined) deployButton.label = formData.editorDeployLabel;
    if (formData.editorDeployIcon !== undefined) deployButton.icon = formData.editorDeployIcon;
    editorTheme.deployButton = deployButton;
  }

  // Login/Logout settings
  if (formData.editorLoginImage) {
    // Upload URLs ("/uploads/<name>") are mapped to filesystem paths by the backend.
    editorTheme.login = { image: formData.editorLoginImage };
  }
  if (formData.editorLogoutRedirect) {
    editorTheme.logout = { redirect: formData.editorLogoutRedirect };
  }

  // Node installation is allowed by default, so `editable` is needed without
  // catalogues only to turn it off.
  const catalogues = (formData.editorPaletteCatalogues || '').split('\n').filter(Boolean);
  if (catalogues.length > 0 || formData.editorPaletteEditable === false) {
    editorTheme.palette = {
      editable: formData.editorPaletteEditable,
      ...(catalogues.length > 0 && { catalogues }),
    };
  }
  if (formData.editorProjectsEnabled) {
    editorTheme.projects = { enabled: true };
  }
  // Code Editor: include fontSize when monaco and the user actually set it
  // (previously missing). Also include userMenu/tours in BOTH
  // directions so toggling back to true actually persists (the old
  // `if (!formData.editorUserMenu)` elided the on value).
  if (formData.editorCodeLib !== 'ace') {
    const codeEditor: Record<string, unknown> = {
      lib: formData.editorCodeLib,
    };
    const codeOptions: Record<string, unknown> = {};
    if (formData.editorCodeTheme) codeOptions.theme = formData.editorCodeTheme;
    if (typeof formData.editorCodeFontSize === 'number' && formData.editorCodeFontSize > 0) {
      codeOptions.fontSize = formData.editorCodeFontSize;
    }
    codeEditor.options = codeOptions;
    editorTheme.codeEditor = codeEditor;
  } else {
    // Even with ace, still forward fontSize so users who switch libraries
    // later see their preferred size.
    if (typeof formData.editorCodeFontSize === 'number' && formData.editorCodeFontSize > 0) {
      editorTheme.codeEditor = { options: { fontSize: formData.editorCodeFontSize } };
    }
  }
  // Always forward the boolean state of userMenu / tours so toggling back
  // to true after a previous false persists (previously only sent
  // when false).
  if (formData.editorUserMenu !== undefined) editorTheme.userMenu = formData.editorUserMenu;
  if (formData.editorTours !== undefined) editorTheme.tours = formData.editorTours;
  // Theme preset: Default ('' / unset) sends no `theme` key.
  if (formData.editorThemePreset) editorTheme.theme = formData.editorThemePreset;

  if (Object.keys(editorTheme).length > 0) {
    config.editorTheme = editorTheme;
  }

  // Runtime State
  if (formData.runtimeStateEnabled) {
    config.runtimeState = {
      enabled: true,
      file: formData.runtimeStateFile || undefined,
    };
  }

  // Security. credentialSecret only on rotation;
  // requireHttps always round-trips; https only when at least one
  // field is set so an empty form doesn't drop the existing block.
  if (formData.credentialSecret) {
    config.credentialSecret = formData.credentialSecret;
  }
  config.requireHttps = !!formData.requireHttps;
  if (
    formData.httpsKey ||
    formData.httpsCert ||
    formData.httpsCA ||
    formData.httpsPassphrase
  ) {
    config.https = {
      key: formData.httpsKey || undefined,
      cert: formData.httpsCert || undefined,
      ca: formData.httpsCA || undefined,
      passphrase: formData.httpsPassphrase || undefined,
    };
  }

  // CORS for http-in endpoints — the mapping lives in
  // `shared/types`; disabled omits the key so the backend drops it.
  const httpNodeCors = httpNodeCorsFromFormData(formData);
  if (httpNodeCors) config.httpNodeCors = httpNodeCors;

  // Custom colors: only non-empty fields; none = key omitted.
  const editorColors = editorColorsFromFormData(formData);
  if (editorColors) config.editorColors = editorColors;

  // Language
  config.lang = formData.lang || 'en-US';

  return config as unknown as ConfigPayload;
}

/**
 * Convert API config response to form data
 * Pure function with no React dependencies
 */
export function configToFormData(config: NodeRedConfigResponse): NodeRedConfigFormData {
  const editor = config.editorTheme;
  return {
    uiPort: config.uiPort ?? 1880,
    uiHost: config.uiHost || '0.0.0.0',
    httpAdminRoot: typeof config.httpAdminRoot === 'string' ? config.httpAdminRoot : '/',
    httpNodeRoot: typeof config.httpNodeRoot === 'string' ? config.httpNodeRoot : '/',
    disableEditor: config.disableEditor || false,

    // Authentication surfaces are not part of the form model:
    // they are owned by the /security boundary cards. The configuration form
    // neither reads nor writes them.

    projectsEnabled: config.projectsEnabled || false,

    loggingConsoleLevel: (config.logging?.console?.level ?? '') as LoggingLevel,
    loggingConsoleMetrics: config.logging?.console?.metrics || false,
    loggingConsoleAudit: config.logging?.console?.audit,

    flowFile: config.flowFile || 'flows.json',
    userDir: config.userDir || '',
    nodesDir: config.nodesDir || '',

    editorPageTitle: editor?.page?.title || 'Node-RED',
    editorPageFavicon: editor?.page?.favicon || '',
    editorPageCss: '',
    editorHeaderTitle: editor?.header?.title || 'Node-RED',
    editorHeaderImage: editor?.header?.image || '',
    editorHeaderUrl: editor?.header?.url || '',
    editorDeployType: (editor?.deployButton?.type as NodeRedConfigFormData['editorDeployType']) || 'default',
    editorDeployLabel: editor?.deployButton?.label || 'Deploy',
    editorDeployIcon: editor?.deployButton?.icon || '',
    editorPaletteEditable: editor?.palette?.editable !== false,
    editorPaletteCatalogues: (editor?.palette?.catalogues || []).join('\n'),
    editorProjectsEnabled: editor?.projects?.enabled || false,
    editorCodeLib: (editor?.codeEditor?.lib as NodeRedConfigFormData['editorCodeLib']) || 'ace',
    editorCodeTheme: editor?.codeEditor?.options?.theme || 'vs',
    editorCodeFontSize: editor?.codeEditor?.options?.fontSize || 12,
    editorUserMenu: editor?.userMenu !== false,
    editorTours: editor?.tours !== false,
    editorLoginImage: editor?.login?.image || '',
    editorLogoutRedirect: editor?.logout?.redirect || '',
    editorThemePreset: editor?.theme || '',
    ...editorColorsToFormData(config.editorColors),

    runtimeStateEnabled: config.runtimeState?.enabled || false,
    runtimeStateFile: config.runtimeState?.file || '',
    lang: config.lang || 'en-US',

    // Security — credentialSecret is always read
    // back as empty so the operator's passphrase never reaches the
    // browser. requireHttps round-trips as a boolean. https fields fall
    // back to '' / 0 when the block is absent.
    credentialSecret: '',
    requireHttps: config.requireHttps ?? false,
    httpsKey: config.https?.key || '',
    httpsCert: config.https?.cert || '',
    httpsCA: config.https?.ca || '',
    httpsPassphrase: config.https?.passphrase || '',

    // CORS for http-in endpoints — same shared mapping as
    // the write path.
    ...httpNodeCorsToFormData(config.httpNodeCors),
  };
}
