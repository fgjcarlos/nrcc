import { describe, it, expect } from 'vitest';
import { formDataToConfigPayload, configToFormData } from './configTransformers';
import type { NodeRedConfigFormData } from '@/shared/types';

/**
 * Test suite for configuration transformers
 * These are pure functions that convert between API payloads and form data
 */

describe('configTransformers', () => {
  // ============================================
  // configToFormData Tests
  // ============================================

  describe('configToFormData', () => {
    it('should convert a complete config to form data with all fields populated', () => {
      const completeConfig = {
        uiPort: 1880,
        uiHost: '192.168.1.100',
        httpAdminRoot: '/admin',
        httpNodeRoot: '/api',
        disableEditor: false,
        projectsEnabled: true,
        logging: {
          console: {
            level: 'debug',
            metrics: true,
            audit: true,
          },
          internal: {
            level: 'info',
            metrics: true, // true so it's not turned into undefined
            audit: true,
          },
        },
        flowFile: '/data/flows.json',
        userDir: '/data/node-red-home',
        nodesDir: '/data/nodes',
        editorTheme: {
          page: {
            title: 'My Node-RED',
            favicon: '/img/favicon.png',
          },
          header: {
            title: 'Production',
            image: '/img/logo.png',
            url: 'https://example.com',
          },
          deployButton: {
            type: 'simple',
            label: 'Push',
            icon: 'rocket',
          },
          palette: {
            editable: true,
            catalogues: [
              'https://catalogue1.example.com',
              'https://catalogue2.example.com',
            ],
          },
          projects: {
            enabled: true,
          },
          codeEditor: {
            lib: 'monaco',
            options: {
              theme: 'vs-dark',
              fontSize: 14,
            },
          },
          userMenu: true,
          tours: true,
          login: {
            image: '/img/login.png',
          },
          logout: {
            redirect: 'https://logout.example.com',
          },
        },
        runtimeState: {
          enabled: true,
          file: '/data/runtime-state.json',
        },
        lang: 'es-ES',
        adminAuth: {
          users: [
            {
              username: 'admin',
            },
          ],
        },
      };

      const result = configToFormData(completeConfig);

      expect(result.uiPort).toBe(1880);
      expect(result.uiHost).toBe('192.168.1.100');
      expect(result.httpAdminRoot).toBe('/admin');
      expect(result.httpNodeRoot).toBe('/api');
      expect(result.disableEditor).toBe(false);
      expect(result.projectsEnabled).toBe(true);
      expect(result.loggingConsoleLevel).toBe('debug');
      expect(result.loggingConsoleMetrics).toBe(true);
      expect(result.loggingConsoleAudit).toBe(true);
      expect(result.flowFile).toBe('/data/flows.json');
      expect(result.userDir).toBe('/data/node-red-home');
      expect(result.nodesDir).toBe('/data/nodes');
      expect(result.editorPageTitle).toBe('My Node-RED');
      expect(result.editorPageFavicon).toBe('/img/favicon.png');
      expect(result.editorHeaderTitle).toBe('Production');
      expect(result.editorHeaderImage).toBe('/img/logo.png');
      expect(result.editorHeaderUrl).toBe('https://example.com');
      expect(result.editorDeployType).toBe('simple');
      expect(result.editorDeployLabel).toBe('Push');
      expect(result.editorDeployIcon).toBe('rocket');
      expect(result.editorPaletteEditable).toBe(true);
      expect(result.editorPaletteCatalogues).toBe(
        'https://catalogue1.example.com\nhttps://catalogue2.example.com'
      );
      expect(result.editorProjectsEnabled).toBe(true);
      expect(result.editorCodeLib).toBe('monaco');
      expect(result.editorCodeTheme).toBe('vs-dark');
      expect(result.editorCodeFontSize).toBe(14);
      expect(result.editorUserMenu).toBe(true);
      expect(result.editorTours).toBe(true);
      expect(result.editorLoginImage).toBe('/img/login.png');
      expect(result.editorLogoutRedirect).toBe('https://logout.example.com');
      expect(result.runtimeStateEnabled).toBe(true);
      expect(result.runtimeStateFile).toBe('/data/runtime-state.json');
      expect(result.lang).toBe('es-ES');
    });

    it('should provide sensible defaults for minimal config', () => {
      const minimalConfig = {
        uiPort: 1880,
        projectsEnabled: false,
      };

      const result = configToFormData(minimalConfig);

      expect(result.uiPort).toBe(1880);
      expect(result.uiHost).toBe('0.0.0.0');
      expect(result.httpAdminRoot).toBe('/');
      expect(result.httpNodeRoot).toBe('/');
      expect(result.disableEditor).toBe(false);
      expect(result.projectsEnabled).toBe(false);
      expect(result.loggingConsoleLevel).toBe('');
      expect(result.loggingConsoleMetrics).toBe(false);
      expect(result.flowFile).toBe('flows.json');
      expect(result.userDir).toBe('');
      expect(result.nodesDir).toBe('');
      expect(result.editorPageTitle).toBe('Node-RED');
      expect(result.editorHeaderTitle).toBe('Node-RED');
      expect(result.lang).toBe('en-US');
    });

    it('should not carry the authentication surfaces into the form', () => {
      const configWithAuth = {
        uiPort: 1880,
        projectsEnabled: false,
        adminAuth: {
          type: 'credentials',
          users: [
            {
              username: 'testuser',
              permissions: 'read' as const,
            },
          ],
          sessionExpiryTime: 3600,
        },
        httpNodeAuth: {
          user: 'http-user',
        },
        httpStaticAuth: {
          user: 'static-user',
        },
      };

      const result = configToFormData(configWithAuth);

      // The authentication surfaces are owned by the /security boundary
      // cards. The configuration form model does not describe them, so it
      // can neither truncate them nor rebuild them from one account.
      const formKeys = Object.keys(result);
      expect(formKeys).not.toContain('authEnabled');
      expect(formKeys).not.toContain('authAdminUser');
      expect(formKeys).not.toContain('authAdminPassword');
      expect(formKeys).not.toContain('authNodeHttpUser');
      expect(formKeys).not.toContain('authStaticUser');
    });

    it('should handle editor theme with only page title', () => {
      const config = {
        uiPort: 1880,
        projectsEnabled: false,
        editorTheme: {
          page: {
            title: 'Custom Title',
          },
        },
      };

      const result = configToFormData(config);

      expect(result.editorPageTitle).toBe('Custom Title');
      expect(result.editorPageFavicon).toBe('');
      expect(result.editorPageCss).toBe('');
    });

    it('should handle palette catalogues as array joining with newlines', () => {
      const config = {
        uiPort: 1880,
        projectsEnabled: false,
        editorTheme: {
          palette: {
            catalogues: ['url1', 'url2', 'url3'],
          },
        },
      };

      const result = configToFormData(config);

      expect(result.editorPaletteCatalogues).toBe('url1\nurl2\nurl3');
    });

    it('should handle ace code editor defaults', () => {
      const config = {
        uiPort: 1880,
        projectsEnabled: false,
        editorTheme: {
          codeEditor: {
            lib: 'ace',
            options: {
              theme: 'vs',
            },
          },
        },
      };

      const result = configToFormData(config);

      expect(result.editorCodeLib).toBe('ace');
      expect(result.editorCodeTheme).toBe('vs');
      expect(result.editorCodeFontSize).toBe(12);
    });

    it('should handle disabled editor features', () => {
      const config = {
        uiPort: 1880,
        projectsEnabled: false,
        editorTheme: {
          userMenu: false,
          tours: false,
        },
      };

      const result = configToFormData(config);

      expect(result.editorUserMenu).toBe(false);
      expect(result.editorTours).toBe(false);
    });

    it('should handle runtime state settings', () => {
      const config = {
        uiPort: 1880,
        projectsEnabled: false,
        runtimeState: {
          enabled: true,
          file: '/custom/runtime-state.json',
        },
      };

      const result = configToFormData(config);

      expect(result.runtimeStateEnabled).toBe(true);
      expect(result.runtimeStateFile).toBe('/custom/runtime-state.json');
    });

    it('should handle editor palette editable default (true when not specified)', () => {
      const config = {
        uiPort: 1880,
        projectsEnabled: false,
        editorTheme: {
          palette: {
            catalogues: ['url1'],
          },
        },
      };

      const result = configToFormData(config);

      expect(result.editorPaletteEditable).toBe(true); // defaults to true
    });

    it('should handle editor palette editable false', () => {
      const config = {
        uiPort: 1880,
        projectsEnabled: false,
        editorTheme: {
          palette: {
            editable: false,
            catalogues: ['url1'],
          },
        },
      };

      const result = configToFormData(config);

      expect(result.editorPaletteEditable).toBe(false);
    });
  });

  // ============================================
  // formDataToConfigPayload Tests
  // ============================================

  describe('formDataToConfigPayload', () => {
    it('should convert form data to API payload with all fields', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '192.168.1.100',
        httpAdminRoot: '/admin',
        httpNodeRoot: '/api',
        disableEditor: true,
        projectsEnabled: true,
        loggingConsoleLevel: 'debug',
        loggingConsoleMetrics: true,
        flowFile: '/data/flows.json',
        userDir: '/data/node-red-home',
        nodesDir: '/data/nodes',
        editorPageTitle: 'My Node-RED',
        editorPageFavicon: '/img/favicon.png',
        editorPageCss: 'body { color: red; }',
        editorHeaderTitle: 'Production',
        editorHeaderImage: '/img/logo.png',
        editorHeaderUrl: 'https://example.com',
        editorDeployType: 'simple',
        editorDeployLabel: 'Push',
        editorDeployIcon: 'rocket',
        editorPaletteEditable: true,
        editorPaletteCatalogues: 'https://catalogue1.example.com\nhttps://catalogue2.example.com',
        editorProjectsEnabled: true,
        editorCodeLib: 'monaco',
        editorCodeTheme: 'vs-dark',
        editorCodeFontSize: 14,
        editorUserMenu: true,
        editorTours: true,
        editorLoginImage: '/img/login.png',
        editorLogoutRedirect: 'https://logout.example.com',
        runtimeStateEnabled: true,
        runtimeStateFile: '/data/runtime-state.json',
        lang: 'es-ES',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.uiPort).toBe(1880);
      expect(result.uiHost).toBe('192.168.1.100');
      expect(result.httpAdminRoot).toBe('/admin');
      expect(result.httpNodeRoot).toBe('/api');
      expect(result.disableEditor).toBe(true);
      expect(result.projectsEnabled).toBe(true);
      expect(result.logging?.console?.level).toBe('debug');
      expect(result.logging?.console?.metrics).toBe(true);
      expect(result.logging?.console).not.toHaveProperty('audit');
      expect(result.logging).not.toHaveProperty('internal');
      expect(result.flowFile).toBe('/data/flows.json');
      expect(result.userDir).toBe('/data/node-red-home');
      expect(result.nodesDir).toBe('/data/nodes');
      expect(result.lang).toBe('es-ES');
    });

    // The configuration form owns the capabilities it edits.
    // The authentication surfaces belong to the /security boundary cards,
    // which edit every account, the per-account permission and the session
    // expiry. A payload that omits a surface leaves it untouched.
    it('preserves an absent audit flag instead of inventing false', () => {
      const payload = formDataToConfigPayload(configToFormData({
        uiPort: 1880,
        projectsEnabled: false,
        logging: { console: { level: 'warn' } },
      }));

      expect(payload.logging?.console).not.toHaveProperty('audit');
    });

    it('round-trips explicit false metrics and audit flags without inventing a level', () => {
      const formData = configToFormData({ uiPort: 1880, projectsEnabled: false });
      formData.loggingConsoleAudit = false;
      const payload = formDataToConfigPayload(formData);

      expect(payload.logging?.console).toEqual({ metrics: false, audit: false });
    });

    // S5: only the logging properties the operator changed are sent, so an
    // unreadable hand-written value (shown as false) is never overwritten.
    it('sends only the logging properties listed as changed', () => {
      const formData = configToFormData({
        uiPort: 1880,
        projectsEnabled: false,
        logging: { console: { level: 'info', audit: false } }, // metrics is a non-literal expression
      });

      const levelOnly = formDataToConfigPayload({ ...formData, loggingConsoleLevel: 'debug' }, new Set(['loggingConsoleLevel']));
      expect(levelOnly.logging).toEqual({ console: { level: 'debug' } });

      const unrelated = formDataToConfigPayload({ ...formData, uiPort: 1881 }, new Set(['uiPort']));
      expect(unrelated).not.toHaveProperty('logging');
      expect(unrelated.uiPort).toBe(1881);
    });

    it('sends every changed console property: level, metrics and audit', () => {
      const formData = {
        ...configToFormData({ uiPort: 1880, projectsEnabled: false, logging: { console: { level: 'info', metrics: false, audit: false } } }),
        loggingConsoleLevel: 'trace' as const,
        loggingConsoleMetrics: true,
        loggingConsoleAudit: true,
      };

      const payload = formDataToConfigPayload(
        formData,
        new Set(['loggingConsoleLevel', 'loggingConsoleMetrics', 'loggingConsoleAudit']),
      );

      expect(payload.logging).toEqual({ console: { level: 'trace', metrics: true, audit: true } });
    });

    it('never emits an adminAuth surface, even when the loaded config has accounts', () => {
      const formData = configToFormData({
        uiPort: 1880,
        projectsEnabled: false,
        adminAuth: {
          type: 'credentials',
          users: [{ username: 'admin-user', permissions: '*' }],
        },
      });

      const result = formDataToConfigPayload(formData);

      expect(Object.keys(result)).not.toContain('adminAuth');
    });

    it('never emits the http basic auth surfaces', () => {
      const formData = configToFormData({
        uiPort: 1880,
        projectsEnabled: false,
        httpNodeAuth: { user: 'nodehttp-user', pass: '$2b$10$hash' },
        httpStaticAuth: { user: 'static-user', pass: '$2b$10$hash' },
      });

      const result = formDataToConfigPayload(formData);

      expect(Object.keys(result)).not.toContain('nodeHttpAuth');
      expect(Object.keys(result)).not.toContain('httpNodeAuth');
      expect(Object.keys(result)).not.toContain('staticAuth');
      expect(Object.keys(result)).not.toContain('httpStaticAuth');
    });

    it('keeps every admin account, permission and the session expiry out of an unrelated visual edit', () => {
      const loaded = {
        uiPort: 1880,
        projectsEnabled: false,
        adminAuth: {
          type: 'credentials',
          users: [
            { username: 'observer', permissions: 'read' as const },
            { username: 'administrator', permissions: '*' as const },
          ],
          sessionExpiryTime: 3600,
        },
      };

      const form = configToFormData(loaded);
      form.editorPageTitle = 'New title';
      const payload = formDataToConfigPayload(form);

      // The visual edit is submitted...
      expect(payload.editorTheme?.page?.title).toBe('New title');
      // ...and no security surface is rebuilt from the single-account
      // legacy fields, so every account, permission and the session
      // expiry survive the save untouched.
      expect(Object.keys(payload)).not.toContain('adminAuth');
    });


    it('should create editor theme with all page settings', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '0.0.0.0',
        httpAdminRoot: '/',
        httpNodeRoot: '/',
        disableEditor: false,
        projectsEnabled: false,
        loggingConsoleLevel: 'info',
        loggingConsoleMetrics: false,
        flowFile: 'flows.json',
        userDir: '',
        nodesDir: '',
        editorPageTitle: 'Custom Title',
        editorPageFavicon: '/custom-favicon.ico',
        editorPageCss: 'body { margin: 0; }',
        editorHeaderTitle: '',
        editorHeaderImage: '',
        editorHeaderUrl: '',
        editorDeployType: 'default',
        editorDeployLabel: '',
        editorDeployIcon: '',
        editorPaletteEditable: true,
        editorPaletteCatalogues: '',
        editorProjectsEnabled: false,
        editorCodeLib: 'ace',
        editorCodeTheme: 'vs',
        editorCodeFontSize: 12,
        editorUserMenu: true,
        editorTours: true,
        editorLoginImage: '',
        editorLogoutRedirect: '',
        runtimeStateEnabled: false,
        runtimeStateFile: '',
        lang: 'en-US',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.editorTheme?.page).toEqual({
        title: 'Custom Title',
        favicon: '/custom-favicon.ico',
        css: 'body { margin: 0; }',
      });
    });

    it('should keep the upload URL of editor images sent to the API', () => {
      // The backend maps "/uploads/<name>" to the filesystem path Node-RED stats.
      const formData = configToFormData({});
      formData.editorPageFavicon = '/uploads/favicon.png';
      formData.editorHeaderImage = '/uploads/header.png';
      formData.editorLoginImage = '/uploads/login.png';

      const result = formDataToConfigPayload(formData);

      expect(result.editorTheme?.page?.favicon).toBe('/uploads/favicon.png');
      expect(result.editorTheme?.header?.image).toBe('/uploads/header.png');
      expect(result.editorTheme?.login?.image).toBe('/uploads/login.png');
    });

    it('sends "Allow Node Installation" off without catalogues', () => {
      const formData = configToFormData({});
      formData.editorPaletteEditable = false;

      expect(formDataToConfigPayload(formData).editorTheme?.palette).toEqual({ editable: false });
    });

    it('omits the palette when it has only default values', () => {
      expect(formDataToConfigPayload(configToFormData({})).editorTheme?.palette).toBeUndefined();
    });

    it('sends page.css only when it changed', () => {
      const formData = configToFormData({});

      expect(formDataToConfigPayload(formData, new Set(['editorPageTitle'])).editorTheme?.page).not.toHaveProperty('css');
      expect(formDataToConfigPayload(formData, new Set(['editorPageCss'])).editorTheme?.page).toHaveProperty('css', '');
    });

    it('should handle palette catalogues split by newlines', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '0.0.0.0',
        httpAdminRoot: '/',
        httpNodeRoot: '/',
        disableEditor: false,
        projectsEnabled: false,
        loggingConsoleLevel: 'info',
        loggingConsoleMetrics: false,
        flowFile: 'flows.json',
        userDir: '',
        nodesDir: '',
        editorPageTitle: '',
        editorPageFavicon: '',
        editorPageCss: '',
        editorHeaderTitle: '',
        editorHeaderImage: '',
        editorHeaderUrl: '',
        editorDeployType: 'default',
        editorDeployLabel: '',
        editorDeployIcon: '',
        editorPaletteEditable: true,
        editorPaletteCatalogues: 'url1\nurl2\nurl3\n\nurl4', // with empty lines
        editorProjectsEnabled: false,
        editorCodeLib: 'ace',
        editorCodeTheme: 'vs',
        editorCodeFontSize: 12,
        editorUserMenu: true,
        editorTours: true,
        editorLoginImage: '',
        editorLogoutRedirect: '',
        runtimeStateEnabled: false,
        runtimeStateFile: '',
        lang: 'en-US',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.editorTheme?.palette?.catalogues).toEqual([
        'url1',
        'url2',
        'url3',
        'url4',
      ]); // empty lines filtered out
    });

    it('should handle monaco code editor with custom theme', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '0.0.0.0',
        httpAdminRoot: '/',
        httpNodeRoot: '/',
        disableEditor: false,
        projectsEnabled: false,
        loggingConsoleLevel: 'info',
        loggingConsoleMetrics: false,
        flowFile: 'flows.json',
        userDir: '',
        nodesDir: '',
        editorPageTitle: '',
        editorPageFavicon: '',
        editorPageCss: '',
        editorHeaderTitle: '',
        editorHeaderImage: '',
        editorHeaderUrl: '',
        editorDeployType: 'default',
        editorDeployLabel: '',
        editorDeployIcon: '',
        editorPaletteEditable: true,
        editorPaletteCatalogues: '',
        editorProjectsEnabled: false,
        editorCodeLib: 'monaco',
        editorCodeTheme: 'vs-dark',
        editorCodeFontSize: 14,
        editorUserMenu: true,
        editorTours: true,
        editorLoginImage: '',
        editorLogoutRedirect: '',
        runtimeStateEnabled: false,
        runtimeStateFile: '',
        lang: 'en-US',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.editorTheme?.codeEditor).toEqual({
        lib: 'monaco',
        options: { theme: 'vs-dark', fontSize: 14 },
      });
    });

    it('should send every code editor option, ace included, without a change list', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '0.0.0.0',
        httpAdminRoot: '/',
        httpNodeRoot: '/',
        disableEditor: false,
        projectsEnabled: false,
        loggingConsoleLevel: 'info',
        loggingConsoleMetrics: false,
        flowFile: 'flows.json',
        userDir: '',
        nodesDir: '',
        editorPageTitle: '',
        editorPageFavicon: '',
        editorPageCss: '',
        editorHeaderTitle: '',
        editorHeaderImage: '',
        editorHeaderUrl: '',
        editorDeployType: 'default',
        editorDeployLabel: '',
        editorDeployIcon: '',
        editorPaletteEditable: true,
        editorPaletteCatalogues: '',
        editorProjectsEnabled: false,
        editorCodeLib: 'ace',
        editorCodeTheme: 'vs',
        editorCodeFontSize: 12,
        editorUserMenu: true,
        editorTours: true,
        editorLoginImage: '',
        editorLogoutRedirect: '',
        runtimeStateEnabled: false,
        runtimeStateFile: '',
        lang: 'en-US',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.editorTheme?.codeEditor).toEqual({ lib: 'ace', options: { theme: 'vs', fontSize: 12 } });
    });

    it('sends only the code editor options the operator changed', () => {
      const formData = configToFormData({ editorTheme: { codeEditor: { lib: 'monaco' } } });
      const send = (...fields: Array<keyof NodeRedConfigFormData>) =>
        formDataToConfigPayload({ ...formData, editorCodeLib: 'ace' }, new Set(fields)).editorTheme?.codeEditor;

      expect(send('editorPageTitle')).toBeUndefined();
      expect(send('editorCodeLib')).toEqual({ lib: 'ace' });
      expect(send('editorCodeFontSize')).toEqual({ options: { fontSize: 12 } });
    });

    it('shows Monaco when no code editor is set, as Node-RED does', () => {
      expect(configToFormData({}).editorCodeLib).toBe('monaco');
      expect(configToFormData({ editorTheme: { codeEditor: { lib: 'ace' } } }).editorCodeLib).toBe('ace');
    });

    it('should handle disabled user menu and tours', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '0.0.0.0',
        httpAdminRoot: '/',
        httpNodeRoot: '/',
        disableEditor: false,
        projectsEnabled: false,
        loggingConsoleLevel: 'info',
        loggingConsoleMetrics: false,
        flowFile: 'flows.json',
        userDir: '',
        nodesDir: '',
        editorPageTitle: '',
        editorPageFavicon: '',
        editorPageCss: '',
        editorHeaderTitle: '',
        editorHeaderImage: '',
        editorHeaderUrl: '',
        editorDeployType: 'default',
        editorDeployLabel: '',
        editorDeployIcon: '',
        editorPaletteEditable: true,
        editorPaletteCatalogues: '',
        editorProjectsEnabled: false,
        editorCodeLib: 'ace',
        editorCodeTheme: 'vs',
        editorCodeFontSize: 12,
        editorUserMenu: false,
        editorTours: false,
        editorLoginImage: '',
        editorLogoutRedirect: '',
        runtimeStateEnabled: false,
        runtimeStateFile: '',
        lang: 'en-US',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.editorTheme?.userMenu).toBe(false);
      expect(result.editorTheme?.tours).toBe(false);
    });

    it('should handle runtime state settings', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '0.0.0.0',
        httpAdminRoot: '/',
        httpNodeRoot: '/',
        disableEditor: false,
        projectsEnabled: false,
        loggingConsoleLevel: 'info',
        loggingConsoleMetrics: false,
        flowFile: 'flows.json',
        userDir: '',
        nodesDir: '',
        editorPageTitle: '',
        editorPageFavicon: '',
        editorPageCss: '',
        editorHeaderTitle: '',
        editorHeaderImage: '',
        editorHeaderUrl: '',
        editorDeployType: 'default',
        editorDeployLabel: '',
        editorDeployIcon: '',
        editorPaletteEditable: true,
        editorPaletteCatalogues: '',
        editorProjectsEnabled: false,
        editorCodeLib: 'ace',
        editorCodeTheme: 'vs',
        editorCodeFontSize: 12,
        editorUserMenu: true,
        editorTours: true,
        editorLoginImage: '',
        editorLogoutRedirect: '',
        runtimeStateEnabled: true,
        runtimeStateFile: '/custom/runtime.json',
        lang: 'en-US',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.runtimeState).toEqual({
        enabled: true,
        file: '/custom/runtime.json',
      });
    });

    it('should not include runtimeState when disabled', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '0.0.0.0',
        httpAdminRoot: '/',
        httpNodeRoot: '/',
        disableEditor: false,
        projectsEnabled: false,
        loggingConsoleLevel: 'info',
        loggingConsoleMetrics: false,
        flowFile: 'flows.json',
        userDir: '',
        nodesDir: '',
        editorPageTitle: '',
        editorPageFavicon: '',
        editorPageCss: '',
        editorHeaderTitle: '',
        editorHeaderImage: '',
        editorHeaderUrl: '',
        editorDeployType: 'default',
        editorDeployLabel: '',
        editorDeployIcon: '',
        editorPaletteEditable: true,
        editorPaletteCatalogues: '',
        editorProjectsEnabled: false,
        editorCodeLib: 'ace',
        editorCodeTheme: 'vs',
        editorCodeFontSize: 12,
        editorUserMenu: true,
        editorTours: true,
        editorLoginImage: '',
        editorLogoutRedirect: '',
        runtimeStateEnabled: false,
        runtimeStateFile: '',
        lang: 'en-US',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.runtimeState).toBeUndefined();
    });

    it('should default uiHost to 0.0.0.0 when empty', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '',
        httpAdminRoot: '/',
        httpNodeRoot: '/',
        disableEditor: false,
        projectsEnabled: false,
        loggingConsoleLevel: 'info',
        loggingConsoleMetrics: false,
        flowFile: 'flows.json',
        userDir: '',
        nodesDir: '',
        editorPageTitle: '',
        editorPageFavicon: '',
        editorPageCss: '',
        editorHeaderTitle: '',
        editorHeaderImage: '',
        editorHeaderUrl: '',
        editorDeployType: 'default',
        editorDeployLabel: '',
        editorDeployIcon: '',
        editorPaletteEditable: true,
        editorPaletteCatalogues: '',
        editorProjectsEnabled: false,
        editorCodeLib: 'ace',
        editorCodeTheme: 'vs',
        editorCodeFontSize: 12,
        editorUserMenu: true,
        editorTours: true,
        editorLoginImage: '',
        editorLogoutRedirect: '',
        runtimeStateEnabled: false,
        runtimeStateFile: '',
        lang: 'en-US',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.uiHost).toBe('0.0.0.0');
    });

    it('should default httpAdminRoot and httpNodeRoot to / when empty', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '0.0.0.0',
        httpAdminRoot: '',
        httpNodeRoot: '',
        disableEditor: false,
        projectsEnabled: false,
        loggingConsoleLevel: 'info',
        loggingConsoleMetrics: false,
        flowFile: 'flows.json',
        userDir: '',
        nodesDir: '',
        editorPageTitle: '',
        editorPageFavicon: '',
        editorPageCss: '',
        editorHeaderTitle: '',
        editorHeaderImage: '',
        editorHeaderUrl: '',
        editorDeployType: 'default',
        editorDeployLabel: '',
        editorDeployIcon: '',
        editorPaletteEditable: true,
        editorPaletteCatalogues: '',
        editorProjectsEnabled: false,
        editorCodeLib: 'ace',
        editorCodeTheme: 'vs',
        editorCodeFontSize: 12,
        editorUserMenu: true,
        editorTours: true,
        editorLoginImage: '',
        editorLogoutRedirect: '',
        runtimeStateEnabled: false,
        runtimeStateFile: '',
        lang: 'en-US',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.httpAdminRoot).toBe('/');
      expect(result.httpNodeRoot).toBe('/');
    });

    it('should default flowFile to flows.json when empty', () => {
      const formData: NodeRedConfigFormData = {
        uiPort: 1880,
        uiHost: '0.0.0.0',
        httpAdminRoot: '/',
        httpNodeRoot: '/',
        disableEditor: false,
        projectsEnabled: false,
        loggingConsoleLevel: 'info',
        loggingConsoleMetrics: false,
        flowFile: '',
        userDir: '',
        nodesDir: '',
        editorPageTitle: '',
        editorPageFavicon: '',
        editorPageCss: '',
        editorHeaderTitle: '',
        editorHeaderImage: '',
        editorHeaderUrl: '',
        editorDeployType: 'default',
        editorDeployLabel: '',
        editorDeployIcon: '',
        editorPaletteEditable: true,
        editorPaletteCatalogues: '',
        editorProjectsEnabled: false,
        editorCodeLib: 'ace',
        editorCodeTheme: 'vs',
        editorCodeFontSize: 12,
        editorUserMenu: true,
        editorTours: true,
        editorLoginImage: '',
        editorLogoutRedirect: '',
        runtimeStateEnabled: false,
        runtimeStateFile: '',
        lang: 'en-US',
      };

      const result = formDataToConfigPayload(formData);

      expect(result.flowFile).toBe('flows.json');
    });
  });

  // ============================================
  // Round-Trip Tests
  // ============================================

  describe('round-trip conversions', () => {
    it('should maintain data integrity through configToFormData -> formDataToConfigPayload cycle', () => {
      const originalConfig = {
        uiPort: 1880,
        uiHost: '192.168.1.1',
        httpAdminRoot: '/admin',
        httpNodeRoot: '/api',
        disableEditor: false,
        projectsEnabled: true,
        logging: {
          console: { level: 'debug', metrics: true },
          internal: { level: 'info', metrics: true },
        },
        flowFile: 'flows.json',
        userDir: '/data',
        nodesDir: '/nodes',
        editorTheme: {
          page: { title: 'My App' },
          header: { title: 'Header' },
          palette: { editable: true, catalogues: ['url1', 'url2'] },
        },
        lang: 'en-US',
      };

      const formData = configToFormData(originalConfig);
      const reconstructedPayload = formDataToConfigPayload(formData);

      // Check basic fields survive the round-trip
      expect(reconstructedPayload.uiPort).toBe(originalConfig.uiPort);
      expect(reconstructedPayload.uiHost).toBe(originalConfig.uiHost);
      expect(reconstructedPayload.httpAdminRoot).toBe(originalConfig.httpAdminRoot);
      expect(reconstructedPayload.httpNodeRoot).toBe(originalConfig.httpNodeRoot);
      expect(reconstructedPayload.projectsEnabled).toBe(originalConfig.projectsEnabled);
      expect(reconstructedPayload.lang).toBe(originalConfig.lang);

      // Check logging survives
      expect(reconstructedPayload.logging?.console?.level).toBe('debug');
      expect(reconstructedPayload.logging?.console?.metrics).toBe(true);
      expect(reconstructedPayload.logging).not.toHaveProperty('internal');

      // Check catalogues survive (split and rejoin)
      expect(reconstructedPayload.editorTheme?.palette?.catalogues).toEqual([
        'url1',
        'url2',
      ]);
    });

    it('should not round-trip authentication through the configuration payload (security)', () => {
      const configWithAuth = {
        uiPort: 1880,
        projectsEnabled: false,
        adminAuth: {
          users: [
            {
              username: 'admin',
            },
          ],
        },
      };

      const formData = configToFormData(configWithAuth);

      // The configuration payload carries no authentication surface at all:
      // the admin accounts are owned by the /security boundary cards, so the
      // configuration form can neither leak nor rewrite them.
      const payload = formDataToConfigPayload(formData);
      expect(Object.keys(payload)).not.toContain('adminAuth');
    });
  });

  // ============================================
  // httpNodeCors
  // ============================================

  describe('https block', () => {
    it('ignores an https.port from the server and never sends one back', () => {
      const form = configToFormData({
        https: { key: '/data/tls/key.pem', cert: '/data/tls/cert.pem', port: 8443 },
      } as Parameters<typeof configToFormData>[0]);
      expect(form).not.toHaveProperty('httpsPort');
      const payload = formDataToConfigPayload(form);
      expect(payload.https).toEqual({
        key: '/data/tls/key.pem',
        cert: '/data/tls/cert.pem',
        ca: undefined,
        passphrase: undefined,
      });
      expect(payload.https).not.toHaveProperty('port');
    });
  });

  describe('httpNodeCors', () => {
    it('carries the block from the API response into the save payload', () => {
      const cors = {
        origin: ['https://app.example.com'],
        methods: ['GET', 'POST'],
        credentials: true,
        allowedHeaders: ['Content-Type'],
      };
      const formData = configToFormData({ uiPort: 1880, projectsEnabled: false, httpNodeCors: cors });

      expect(formData.httpNodeCorsEnabled).toBe(true);
      expect(formDataToConfigPayload(formData).httpNodeCors).toEqual(cors);
    });

    it('omits the key when CORS is disabled and passes an unsupported block through', () => {
      const disabled = configToFormData({ uiPort: 1880, projectsEnabled: false });
      expect(disabled.httpNodeCorsEnabled).toBe(false);
      expect(formDataToConfigPayload(disabled)).not.toHaveProperty('httpNodeCors');

      const raw = '  httpNodeCors: {\n    origin: (req, cb) => cb(null, "*"),\n  },';
      const unsupported = formDataToConfigPayload(
        configToFormData({ uiPort: 1880, projectsEnabled: false, httpNodeCors: { origin: [], unsupported: true, raw } })
      );
      expect(unsupported.httpNodeCors).toEqual({ origin: [], unsupported: true, raw });
    });
  });

  // ============================================
  // Node-RED appearance
  // ============================================

  describe('Node-RED appearance', () => {
    const colors = {
      headerBackground: '#112233',
      headerText: '#ffffff',
      accent: '#ff8800',
      workspaceBackground: '#101010',
      sidebarBackground: '#202020',
      environmentBanner: '#cc0000',
    };

    it('round-trips editorTheme.theme and editorColors', () => {
      const form = configToFormData({ editorTheme: { theme: 'dracula' }, editorColors: colors });
      expect(form.editorThemePreset).toBe('dracula');
      expect(form.editorColorHeaderBackground).toBe('#112233');
      expect(form.editorColorEnvironmentBanner).toBe('#cc0000');
      const payload = formDataToConfigPayload(form) as unknown as Record<string, unknown>;
      expect((payload.editorTheme as Record<string, unknown>).theme).toBe('dracula');
      expect(payload.editorColors).toEqual(colors);
    });

    it('sends only the non-empty color fields', () => {
      const form = { ...configToFormData({}), editorColorAccent: '#ff8800' };
      const payload = formDataToConfigPayload(form) as unknown as Record<string, unknown>;
      expect(payload.editorColors).toEqual({ accent: '#ff8800' });
    });

    it('Default sends no theme key and no editorColors', () => {
      const form = configToFormData({ editorTheme: { theme: 'dracula' }, editorColors: colors });
      const cleared = {
        ...form,
        editorThemePreset: '',
        editorColorHeaderBackground: '',
        editorColorHeaderText: '',
        editorColorAccent: '',
        editorColorWorkspaceBackground: '',
        editorColorSidebarBackground: '',
        editorColorEnvironmentBanner: '',
      };
      const payload = formDataToConfigPayload(cleared) as unknown as Record<string, unknown>;
      expect(payload.editorTheme).not.toHaveProperty('theme');
      expect(payload).not.toHaveProperty('editorColors');
      const untouched = formDataToConfigPayload(configToFormData({})) as unknown as Record<string, unknown>;
      expect(untouched.editorTheme).not.toHaveProperty('theme');
      expect(untouched).not.toHaveProperty('editorColors');
    });

    it('passes editorPageCss through unchanged next to a preset', () => {
      const form = { ...configToFormData({}), editorThemePreset: 'nord-ish', editorPageCss: '/data/custom.css' };
      const editorTheme = (formDataToConfigPayload(form) as unknown as { editorTheme: { page: { css: string } } }).editorTheme;
      expect(editorTheme.page.css).toBe('/data/custom.css');
    });

    it('keeps the other editorTheme keys unchanged when a preset is set', () => {
      const base = {
        ...configToFormData({}),
        editorPageTitle: 'My Node-RED',
        editorHeaderTitle: 'Prod',
        editorPaletteCatalogues: 'https://c.example.com',
        editorCodeLib: 'monaco' as const,
        editorCodeTheme: 'vs-dark',
      };
      const before = (formDataToConfigPayload(base) as unknown as { editorTheme: Record<string, unknown> }).editorTheme;
      const after = (formDataToConfigPayload({ ...base, editorThemePreset: 'dracula' }) as unknown as {
        editorTheme: Record<string, unknown>;
      }).editorTheme;
      const { theme, ...rest } = after;
      expect(theme).toBe('dracula');
      expect(rest).toEqual(before);
    });
  });
});
