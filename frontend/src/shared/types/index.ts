// ============================================
// API Response Types
// ============================================

export interface ApiResponse<T> {
  success: boolean;
  data?: T;
  error?: {
    code: string;
    message: string;
  };
  timestamp: string;
}

// ============================================
// LOGGING
// ============================================

export type LoggingLevel = 'off' | 'trace' | 'debug' | 'info' | 'warn' | 'error' | 'fatal';

export interface LoggingHandler {
  level?: LoggingLevel;
  metrics?: boolean;
  audit?: boolean;
}

export interface LoggingSettings {
  loggingLevel?: LoggingLevel;
  console?: LoggingHandler;
  internal?: LoggingHandler;
}

export interface RuntimeConsoleLoggingStatus {
  configuredLevel?: string | null;
  runningLevel?: string | null;
  status: 'applied' | 'pending' | 'unknown';
}

// ============================================
// EDITOR THEME - Page
// ============================================

export interface EditorPage {
  title?: string;
  favicon?: string;
  css?: string | string[];
  scripts?: string | string[];
}

// ============================================
// EDITOR THEME - Header
// ============================================

export interface EditorHeader {
  title?: string;
  image?: string;
  url?: string;
}

// ============================================
// EDITOR THEME - Deploy Button
// ============================================

export interface EditorDeployButton {
  type?: 'default' | 'simple' | 'icon';
  label?: string;
  icon?: string;
}

// ============================================
// EDITOR THEME - Menu
// ============================================

export interface EditorMenuItem {
  label?: string;
  url?: string;
}

export interface EditorMenu {
  'menu-item-import-library'?: boolean | EditorMenuItem;
  'menu-item-export-library'?: boolean | EditorMenuItem;
  'menu-item-keyboard-shortcuts'?: boolean;
  'menu-item-help'?: boolean | EditorMenuItem;
  'menu-item-welcome'?: boolean;
  'menu-item-nodes'?: boolean;
  'menu-item-view'?: boolean;
  'menu-item-users'?: boolean;
  'menu-item-settings'?: boolean;
  'menu-item-install'?: boolean;
  'menu-item-project'?: boolean;
  'menu-item-subflow'?: boolean;
  'menu-item-examples'?: boolean;
}

// ============================================
// EDITOR THEME - Palette
// ============================================

export interface EditorPaletteCatalogue {
  id?: string;
  url: string;
  label?: string;
}

export interface EditorPaletteThemeItem {
  category?: string;
  type?: string;
  color?: string;
}

export interface EditorPalette {
  editable?: boolean;
  catalogues?: string[];
  theme?: EditorPaletteThemeItem[];
}

// ============================================
// EDITOR THEME - Projects
// ============================================

export interface EditorProjects {
  enabled?: boolean;
}

// ============================================
// EDITOR THEME - Code Editor
// ============================================

export interface EditorCodeEditorOptions {
  theme?: string;
  fontSize?: number;
  fontFamily?: string;
  tabSize?: number;
  minimap?: boolean;
  lineNumbers?: boolean;
  foldGutter?: boolean;
  wordWrap?: 'off' | 'on' | 'word' | 'char';
}

export interface EditorCodeEditor {
  lib?: 'ace' | 'monaco';
  options?: EditorCodeEditorOptions;
}

// ============================================
// EDITOR THEME - Login/Logout
// ============================================

export interface EditorLogin {
  image?: string;
}

export interface EditorLogout {
  redirect?: string;
}

// ============================================
// EDITOR THEME - Mermaid
// ============================================

export interface EditorMermaid {
  theme?: 'default' | 'base' | 'forest' | 'dark' | 'neutral';
}

// ============================================
// EDITOR THEME - Complete
// ============================================

export interface EditorTheme {
  page?: EditorPage;
  header?: EditorHeader;
  deployButton?: EditorDeployButton;
  menu?: EditorMenu;
  palette?: EditorPalette;
  projects?: EditorProjects;
  codeEditor?: EditorCodeEditor;
  theme?: string;
  userMenu?: boolean;
  tours?: boolean;
  login?: EditorLogin;
  logout?: EditorLogout;
  mermaid?: EditorMermaid;
}

// ============================================
// EDITOR COLORS (issue #1078)
// ============================================

/**
 * Custom editor colors (top-level `editorColors`, not a Node-RED key). The
 * backend validates the hex values and owns the generated page.css file.
 */
export interface EditorColors {
  headerBackground?: string;
  headerText?: string;
  accent?: string;
  workspaceBackground?: string;
  sidebarBackground?: string;
  environmentBanner?: string;
}

/** EditorColors field -> flat form-data field. */
export const EDITOR_COLOR_FORM_FIELDS = {
  headerBackground: 'editorColorHeaderBackground',
  headerText: 'editorColorHeaderText',
  accent: 'editorColorAccent',
  workspaceBackground: 'editorColorWorkspaceBackground',
  sidebarBackground: 'editorColorSidebarBackground',
  environmentBanner: 'editorColorEnvironmentBanner',
} as const satisfies Record<keyof EditorColors, string>;

export type EditorColorFormField = (typeof EDITOR_COLOR_FORM_FIELDS)[keyof typeof EDITOR_COLOR_FORM_FIELDS];

export function editorColorsToFormData(colors?: EditorColors | null): Record<EditorColorFormField, string> {
  return {
    editorColorHeaderBackground: colors?.headerBackground ?? '',
    editorColorHeaderText: colors?.headerText ?? '',
    editorColorAccent: colors?.accent ?? '',
    editorColorWorkspaceBackground: colors?.workspaceBackground ?? '',
    editorColorSidebarBackground: colors?.sidebarBackground ?? '',
    editorColorEnvironmentBanner: colors?.environmentBanner ?? '',
  };
}

/** Only non-empty fields; undefined when every field is empty (Default). */
export function editorColorsFromFormData(
  formData: Partial<Record<EditorColorFormField, string>>
): EditorColors | undefined {
  const colors: EditorColors = {};
  for (const [key, field] of Object.entries(EDITOR_COLOR_FORM_FIELDS) as [keyof EditorColors, EditorColorFormField][]) {
    const value = formData[field];
    if (value) colors[key] = value;
  }
  return Object.keys(colors).length > 0 ? colors : undefined;
}

// ============================================
// RUNTIME STATE
// ============================================

export interface RuntimeStateSettings {
  enabled?: boolean;
  file?: string;
}

// ============================================
// SECURITY (issue #762)
// ============================================
// On-disk paths only — Node-RED resolves each entry through
// fs.readFileSync at startup, so the UI never embeds certificate bytes
// in nrcc's JSON store. credentialSecret is write-only: the form
// always reads it back empty so the operator's passphrase never reaches
// the browser.

export interface HttpsConfig {
  key?: string;
  cert?: string;
  ca?: string;
  port?: number;
  passphrase?: string;
}

// Issue #1076. Node-RED `httpNodeCors`, rendered as an object literal in
// settings.js. An absent key means CORS is disabled for http-in nodes;
// `unsupported` marks a hand-written block NRCC cannot model, whose
// verbatim `raw` source is shown read-only and never rewritten.
export interface HTTPNodeCorsConfig {
  origin: string[];
  methods?: string[];
  credentials?: boolean;
  allowedHeaders?: string[];
  unsupported?: boolean;
  raw?: string;
}

/** Methods Node-RED accepts in `httpNodeCors.methods` (backend S4 order). */
export const HTTP_NODE_CORS_METHODS = ['GET', 'HEAD', 'PUT', 'PATCH', 'POST', 'DELETE'] as const;

/** Node-RED's own default when `methods` is absent. */
export const DEFAULT_HTTP_NODE_CORS_METHODS: readonly string[] = ['GET', 'PUT', 'POST', 'DELETE'];

// ============================================
// AUTHENTICATION
// ============================================

/**
 * One Node-RED editor account. `permissions` is the only vocabulary
 * Node-RED accepts: "*" (full access) or "read" (read-only editor).
 */
export interface AdminAuthUserSettings {
  username: string;
  password?: string;
  permissions: '*' | 'read';
}

/**
 * The `adminAuth` block. It carries every account plus the session
 * expiry, so it must never be rebuilt from a single account (issue #881).
 */
export interface AdminAuthSettings {
  type: string;
  users?: AdminAuthUserSettings[];
  sessionExpiryTime?: number;
}

/**
 * Node-RED basic-auth surface (`httpNodeAuth` / `httpStaticAuth`).
 * Node-RED expects `{ user, pass }`; `pass` is a bcrypt hash.
 */
export interface BasicAuthSettings {
  user: string;
  pass?: string;
}

// ============================================
// NODE-RED CONFIG - Complete
// ============================================

export interface NodeRedConfig {
  uiPort: number;
  uiHost?: string;
  httpAdminRoot?: string | false;
  httpNodeRoot?: string | false;
  httpRoot?: string;
  disableEditor?: boolean;
  projectsEnabled: boolean;
  logging?: LoggingSettings;
  runtimeConsoleLogging?: RuntimeConsoleLoggingStatus;
  loggingLevel?: LoggingLevel;
  flowFile?: string;
  userDir?: string;
  nodesDir?: string;
  editorTheme?: EditorTheme;
  // Custom editor colors (issue #1078). Absent = Default.
  editorColors?: EditorColors;
  runtimeState?: RuntimeStateSettings;
  lang?: string;
  adminAuth?: AdminAuthSettings;
  httpNodeAuth?: BasicAuthSettings;
  httpStaticAuth?: BasicAuthSettings;
  // Security slice (issue #762) — credentialSecret is write-only;
  // requireHttps always round-trips; https mirrors PR #776.
  credentialSecret?: string;
  requireHttps?: boolean;
  https?: HttpsConfig;
  // CORS for http-in endpoints (issue #1076). Absent key = disabled.
  httpNodeCors?: HTTPNodeCorsConfig;
  settingsPath?: string;
  settingsSource?: string;
}

// ============================================
// DEFAULT CONFIG
// ============================================

export const DEFAULT_CONFIG: NodeRedConfig = {
  uiPort: 1880,
  uiHost: '0.0.0.0',
  httpAdminRoot: '/',
  httpNodeRoot: '/',
  disableEditor: false,
  projectsEnabled: false,
  logging: {
    console: { level: 'info', metrics: false },
    internal: { level: 'info', metrics: false },
  },
  flowFile: 'flows.json',
};

// ============================================
// FORM DATA (for editing)
// ============================================

export interface NodeRedConfigFormData {
  uiPort: number;
  uiHost: string;
  httpAdminRoot: string;
  httpNodeRoot: string;
  disableEditor: boolean;
  projectsEnabled: boolean;
  loggingConsoleLevel: LoggingLevel;
  loggingConsoleMetrics: boolean;
  loggingConsoleAudit?: boolean;
  loggingInternalLevel: LoggingLevel;
  loggingInternalMetrics: boolean;
  loggingInternalAudit?: boolean;
  flowFile: string;
  userDir: string;
  nodesDir: string;
  editorPageTitle: string;
  editorPageFavicon: string;
  editorPageCss: string;
  editorHeaderTitle: string;
  editorHeaderImage: string;
  editorHeaderUrl: string;
  editorDeployType: 'default' | 'simple' | 'icon';
  editorDeployLabel: string;
  editorDeployIcon: string;
  editorPaletteEditable: boolean;
  editorPaletteCatalogues: string;
  editorProjectsEnabled: boolean;
  editorCodeLib: 'ace' | 'monaco';
  editorCodeTheme: string;
  editorCodeFontSize: number;
  editorUserMenu: boolean;
  editorTours: boolean;
  editorLoginImage: string;
  editorLogoutRedirect: string;
  // Node-RED appearance (issue #1078) — '' = Default / unset.
  editorThemePreset?: string;
  editorColorHeaderBackground?: string;
  editorColorHeaderText?: string;
  editorColorAccent?: string;
  editorColorWorkspaceBackground?: string;
  editorColorSidebarBackground?: string;
  editorColorEnvironmentBanner?: string;
  runtimeStateEnabled: boolean;
  runtimeStateFile: string;
  lang: string;
  // Authentication surfaces are deliberately absent from the form model
  // (issue #881): they are owned by the /security boundary cards, which
  // edit every account, the per-account permission and the session
  // expiry. The configuration form neither reads nor writes them.
  // Security slice (issue #762) — optional; SecuritySettings uses
  // `?? ''` / `?? false` / `?? 0` fallbacks.
  credentialSecret?: string;
  requireHttps?: boolean;
  httpsKey?: string;
  httpsCert?: string;
  httpsCA?: string;
  httpsPort?: number;
  httpsPassphrase?: string;
  // CORS slice (issue #1076) — origins newline separated, methods and
  // allowed headers comma separated, so one flat model keeps working.
  httpNodeCorsEnabled?: boolean;
  httpNodeCorsOrigins?: string;
  httpNodeCorsMethods?: string;
  httpNodeCorsCredentials?: boolean;
  httpNodeCorsAllowedHeaders?: string;
  httpNodeCorsUnsupported?: boolean;
  httpNodeCorsRaw?: string;
}

export type HTTPNodeCorsFormFields = Required<Pick<
  NodeRedConfigFormData,
  | 'httpNodeCorsEnabled'
  | 'httpNodeCorsOrigins'
  | 'httpNodeCorsMethods'
  | 'httpNodeCorsCredentials'
  | 'httpNodeCorsAllowedHeaders'
  | 'httpNodeCorsUnsupported'
  | 'httpNodeCorsRaw'
>>;

function splitList(value: string | undefined, separator: string): string[] {
  return (value ?? '')
    .split(separator)
    .map((entry) => entry.trim())
    .filter(Boolean);
}

/**
 * The single mapping between the API's `httpNodeCors` block and the flat
 * form fields (issue #1076). `configTransformers` delegates here so the
 * read and write paths cannot drift from the form model.
 */
export function httpNodeCorsToFormData(cors: HTTPNodeCorsConfig | undefined): HTTPNodeCorsFormFields {
  return {
    httpNodeCorsEnabled: !!cors && !cors.unsupported,
    // The backend omits `origin` on an unsupported block, so tolerate null.
    httpNodeCorsOrigins: (cors?.origin ?? []).join('\n'),
    httpNodeCorsMethods: cors?.methods?.join(',') || DEFAULT_HTTP_NODE_CORS_METHODS.join(','),
    httpNodeCorsCredentials: cors?.credentials ?? false,
    httpNodeCorsAllowedHeaders: cors?.allowedHeaders?.join(',') || '',
    httpNodeCorsUnsupported: cors?.unsupported ?? false,
    httpNodeCorsRaw: cors?.raw || '',
  };
}

export function httpNodeCorsFromFormData(formData: NodeRedConfigFormData): HTTPNodeCorsConfig | undefined {
  // An unsupported block is emitted back verbatim; settings.js leaves it
  // byte-for-byte untouched on the backend either way.
  if (formData.httpNodeCorsUnsupported) {
    return { origin: [], unsupported: true, raw: formData.httpNodeCorsRaw ?? '' };
  }
  if (!formData.httpNodeCorsEnabled) return undefined;
  const methods = splitList(formData.httpNodeCorsMethods ?? DEFAULT_HTTP_NODE_CORS_METHODS.join(','), ',');
  const isDefaultMethods =
    methods.length === DEFAULT_HTTP_NODE_CORS_METHODS.length &&
    DEFAULT_HTTP_NODE_CORS_METHODS.every((method) => methods.includes(method));
  const allowedHeaders = splitList(formData.httpNodeCorsAllowedHeaders, ',');
  return {
    origin: splitList(formData.httpNodeCorsOrigins, '\n'),
    methods: isDefaultMethods ? undefined : methods,
    credentials: formData.httpNodeCorsCredentials || undefined,
    allowedHeaders: allowedHeaders.length ? allowedHeaders : undefined,
  };
}

export function configToFormData(config: NodeRedConfig): NodeRedConfigFormData {
  return {
    uiPort: config.uiPort,
    uiHost: config.uiHost || '0.0.0.0',
    httpAdminRoot: typeof config.httpAdminRoot === 'string' ? config.httpAdminRoot : '/',
    httpNodeRoot: typeof config.httpNodeRoot === 'string' ? config.httpNodeRoot : '/',
    disableEditor: config.disableEditor || false,
    projectsEnabled: config.projectsEnabled,
    loggingConsoleLevel: config.logging?.console?.level || config.loggingLevel || 'info',
    loggingConsoleMetrics: config.logging?.console?.metrics || false,
    loggingInternalLevel: config.logging?.internal?.level || 'info',
    loggingInternalMetrics: config.logging?.internal?.metrics || false,
    flowFile: config.flowFile || 'flows.json',
    userDir: config.userDir || '',
    nodesDir: config.nodesDir || '',
    editorPageTitle: config.editorTheme?.page?.title || 'Node-RED',
    editorPageFavicon: config.editorTheme?.page?.favicon || '',
    editorPageCss: Array.isArray(config.editorTheme?.page?.css)
      ? config.editorTheme.page.css.join('\n')
      : config.editorTheme?.page?.css || '',
    editorHeaderTitle: config.editorTheme?.header?.title || 'Node-RED',
    editorHeaderImage: config.editorTheme?.header?.image || '',
    editorHeaderUrl: config.editorTheme?.header?.url || '',
    editorDeployType: config.editorTheme?.deployButton?.type || 'default',
    editorDeployLabel: config.editorTheme?.deployButton?.label || 'Deploy',
    editorDeployIcon: config.editorTheme?.deployButton?.icon || '',
    editorPaletteEditable: config.editorTheme?.palette?.editable !== false,
    editorPaletteCatalogues: config.editorTheme?.palette?.catalogues?.join('\n') || '',
    editorProjectsEnabled: config.editorTheme?.projects?.enabled || false,
    editorCodeLib: config.editorTheme?.codeEditor?.lib || 'ace',
    editorCodeTheme: config.editorTheme?.codeEditor?.options?.theme || 'vs',
    editorCodeFontSize: config.editorTheme?.codeEditor?.options?.fontSize || 12,
    editorUserMenu: config.editorTheme?.userMenu !== false,
    editorTours: config.editorTheme?.tours !== false,
    editorLoginImage: config.editorTheme?.login?.image || '',
    editorLogoutRedirect: config.editorTheme?.logout?.redirect || '',
    editorThemePreset: config.editorTheme?.theme || '',
    ...editorColorsToFormData(config.editorColors),
    runtimeStateEnabled: config.runtimeState?.enabled || false,
    runtimeStateFile: config.runtimeState?.file || '',
    lang: config.lang || 'en-US',
    // Security slice — credentialSecret is read back empty (write-only);
    // requireHttps round-trips; https falls back to '' / 0.
    credentialSecret: '',
    requireHttps: config.requireHttps ?? false,
    httpsKey: config.https?.key || '',
    httpsCert: config.https?.cert || '',
    httpsCA: config.https?.ca || '',
    httpsPort: config.https?.port ?? 0,
    httpsPassphrase: config.https?.passphrase || '',
    // CORS for http-in endpoints — the shared helper is the only mapping.
    ...httpNodeCorsToFormData(config.httpNodeCors),
  };
}

export function formDataToConfig(formData: NodeRedConfigFormData): Partial<NodeRedConfig> {
  const config: Partial<NodeRedConfig> = {
    uiPort: formData.uiPort,
    uiHost: formData.uiHost || undefined,
    httpAdminRoot: formData.httpAdminRoot || '/',
    httpNodeRoot: formData.httpNodeRoot || '/',
    disableEditor: formData.disableEditor || undefined,
    projectsEnabled: formData.projectsEnabled,
    logging: {
      console: {
        level: formData.loggingConsoleLevel,
        metrics: formData.loggingConsoleMetrics || undefined,
      },
      internal: {
        level: formData.loggingInternalLevel,
        metrics: formData.loggingInternalMetrics || undefined,
      },
    },
    flowFile: formData.flowFile || undefined,
    userDir: formData.userDir || undefined,
    nodesDir: formData.nodesDir || undefined,
    editorTheme: {
      page: formData.editorPageTitle || formData.editorPageFavicon || formData.editorPageCss ? {
        title: formData.editorPageTitle || undefined,
        favicon: formData.editorPageFavicon || undefined,
        css: formData.editorPageCss || undefined,
      } : undefined,
      header: formData.editorHeaderTitle || formData.editorHeaderImage || formData.editorHeaderUrl ? {
        title: formData.editorHeaderTitle || undefined,
        image: formData.editorHeaderImage || undefined,
        url: formData.editorHeaderUrl || undefined,
      } : undefined,
      deployButton: formData.editorDeployType !== 'default' || formData.editorDeployLabel !== 'Deploy' ? {
        type: formData.editorDeployType,
        label: formData.editorDeployLabel || undefined,
        icon: formData.editorDeployIcon || undefined,
      } : undefined,
      palette: formData.editorPaletteCatalogues ? {
        editable: formData.editorPaletteEditable,
        catalogues: formData.editorPaletteCatalogues.split('\n').filter(Boolean),
      } : undefined,
      projects: formData.editorProjectsEnabled ? {
        enabled: true,
      } : undefined,
      codeEditor: formData.editorCodeLib !== 'ace' || formData.editorCodeTheme !== 'vs' ? {
        lib: formData.editorCodeLib,
        options: {
          theme: formData.editorCodeTheme,
          fontSize: formData.editorCodeFontSize,
        },
      } : undefined,
      theme: formData.editorThemePreset || undefined,
      userMenu: formData.editorUserMenu ? true : false,
      tours: formData.editorTours ? true : false,
      login: formData.editorLoginImage ? {
        image: formData.editorLoginImage,
      } : undefined,
      logout: formData.editorLogoutRedirect ? {
        redirect: formData.editorLogoutRedirect,
      } : undefined,
    },
    runtimeState: formData.runtimeStateEnabled ? {
      enabled: true,
      file: formData.runtimeStateFile || undefined,
    } : undefined,
    lang: formData.lang || undefined,
    // Security slice — credentialSecret preserved unless rotation.
    // requireHttps always round-trips. https emitted only when at
    // least one field is set (mirrors the backend parser that returns
    // nil for an empty block).
    credentialSecret: formData.credentialSecret || undefined,
    requireHttps: !!formData.requireHttps,
    https: (formData.httpsKey || formData.httpsCert || formData.httpsCA || (formData.httpsPort ?? 0) > 0 || formData.httpsPassphrase) ? {
      key: formData.httpsKey || undefined,
      cert: formData.httpsCert || undefined,
      ca: formData.httpsCA || undefined,
      port: formData.httpsPort || undefined,
      passphrase: formData.httpsPassphrase || undefined,
    } : undefined,
  };

  // CORS for http-in endpoints — disabled omits the key entirely.
  const httpNodeCors = httpNodeCorsFromFormData(formData);
  if (httpNodeCors) config.httpNodeCors = httpNodeCors;

  const editorColors = editorColorsFromFormData(formData);
  if (editorColors) config.editorColors = editorColors;

  if (config.editorTheme) {
    Object.keys(config.editorTheme).forEach(key => {
      if (config.editorTheme && config.editorTheme[key as keyof typeof config.editorTheme] === undefined) {
        delete config.editorTheme[key as keyof typeof config.editorTheme];
      }
    });
    if (Object.keys(config.editorTheme).length === 0) {
      delete config.editorTheme;
    }
  }
  
  return config;
}

// ============================================
// RUNTIME TYPES
// ============================================

export type RuntimeStatus = 'running' | 'stopped' | 'error' | 'unknown' | 'detected';

export interface RuntimeInfo {
  status: RuntimeStatus;
  pid?: number;
  uptime: number;
  restartCount?: number;
  consecutiveFailures?: number;
  memory?: ProcessMemory;
  version?: string;
  installationMode?: InstallationMode;
  managedByNrcc?: boolean;
  detected?: boolean;
}

export interface ProcessMemory {
  rss: number;
  heapTotal: number;
  heapUsed: number;
  external: number;
}

// ============================================
// DOCKER TYPES
// ============================================

export type ContainerStatus = 'running' | 'exited' | 'paused' | 'created' | 'restarting' | 'removing' | 'dead';

export interface PortMapping {
  privatePort: number;
  publicPort?: number;
  type: 'tcp' | 'udp';
}

export interface ContainerInfo {
  id: string;
  name: string;
  image: string;
  status: ContainerStatus;
  created: string;
  ports: PortMapping[];
  state: ContainerState;
}

export interface ContainerState {
  running: boolean;
  paused: boolean;
  restartCount: number;
  memory: number;
  cpu: number;
}

// ============================================
// BOOTSTRAP / HOST DETECTION
// ============================================

export type InstallationMode = 'none' | 'native' | 'docker' | 'unknown';

export interface DependencyStatus {
  name: string;
  installed: boolean;
  version?: string;
  command?: string;
  details?: string;
}

export interface NodeRedEnvironment {
  detected: boolean;
  mode: InstallationMode;
  managedByNrcc: boolean;
  running: boolean;
  version?: string;
  executable?: string;
  containerName?: string;
  containerId?: string;
  userDir?: string;
  settingsPath?: string;
}

export interface SettingsDocument {
  path: string;
  source: string;
  writable: boolean;
  backupPath?: string;
  content?: string;
  revision?: {
    fingerprint: string;
    algorithm: string;
  };
}

export interface ConfigurationCapabilities {
  runtimeVersion: string;
  adapter: string;
  catalogVersion: string;
  source: string;
  mode: 'editable' | 'read-only';
  editable: boolean;
  reason?: string;
}

export interface HostStatus {
  platform: string;
  ready: boolean;
  interactive: boolean;
  nodejs: DependencyStatus;
  npm: DependencyStatus;
  nodeRedBinary: DependencyStatus;
  docker: DependencyStatus;
  dockerCompose: DependencyStatus;
  nodeRed: NodeRedEnvironment;
  settings: SettingsDocument;
  configuration: ConfigurationCapabilities;
  recommendations?: string[];
}

// ============================================
// SYSTEM TYPES
// ============================================

export interface SystemInfo {
	/** Scope shared by all resource values in this response. */
	resourceScope: 'host' | 'container' | 'unavailable';
	cpu: {
	  usage: number;
	  cores: number;
	  available: boolean;
	};
  memory: {
    total: number;
    used: number;
	  free: number;
	  usagePercent: number;
	  available: boolean;
  };
  disk: {
    total: number;
    used: number;
	  free: number;
	  usagePercent: number;
	  available: boolean;
  };
  uptime: number;
  platform: string;
  hostname: string;
  /** Detected Node-RED version (for example, "5.0.7"). Optional: older backends omit it. */
  nodeRedVersion?: string;
  /** Whether NRCC runs in edge mode (EDGE_MODE). Optional: older backends omit it. */
  edgeMode?: boolean;
}

// ============================================
// LOG TYPES
// ============================================
