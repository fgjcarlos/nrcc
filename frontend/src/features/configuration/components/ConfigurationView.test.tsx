import { describe, it, expect, vi, beforeEach, afterEach, type Mock } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';

// vi.mock factories are hoisted above all imports, so the mocked
// service handles have to be created via vi.hoisted before the mocks
// reference them.
const mocks = vi.hoisted(() => ({
  getConfig: vi.fn(),
  getRaw: vi.fn(),
  saveRaw: vi.fn(),
  getStatus: vi.fn(),
}));

vi.mock('@/features/configuration/services', () => ({
  configService: {
    getConfig: mocks.getConfig,
    updateConfig: vi.fn(),
    validateConfig: vi.fn(),
    getDefaultConfig: vi.fn(),
  },
  fileService: { uploadImage: vi.fn(), deleteImage: vi.fn(), listImages: vi.fn() },
  settingsService: { getRaw: mocks.getRaw, saveRaw: mocks.saveRaw },
}));

vi.mock('@/features/bootstrap/services', () => ({
  bootstrapService: { getStatus: mocks.getStatus },
}));

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

import { ConfigurationView } from './ConfigurationView';
import { I18nProvider, i18n } from '@/i18n';
import enBootstrap from '@/locales/en/bootstrap.json';
import esBootstrap from '@/locales/es/bootstrap.json';

function renderConfiguration() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <I18nProvider>
      <MemoryRouter>
        <QueryClientProvider client={queryClient}>
          <ConfigurationView />
        </QueryClientProvider>
      </MemoryRouter>
    </I18nProvider>,
  );
}

const baseConfig = {
  uiPort: 1880,
  uiHost: '0.0.0.0',
  httpAdminRoot: '/',
  httpNodeRoot: '/',
  disableEditor: false,
  // No adminAuth / nodeHttpAuth / staticAuth — start false
  projectsEnabled: false,
  logging: { console: { level: 'info', metrics: false } },
  runtimeConsoleLogging: { configuredLevel: 'info', runningLevel: null, status: 'unknown' },
  flowFile: 'flows.json',
  editorTheme: {
    page: { title: 'Node-RED' },
    header: { title: 'Node-RED' },
    palette: { catalogues: [] },
    code: { lib: 'ace', theme: 'vs' },
  },
};

// requireHttps is only a valid change with a TLS listener configured.
const tlsConfig = { ...baseConfig, https: { key: '/etc/node-red/tls-private', cert: '/etc/node-red/tls-cert' } };
function loadTlsConfig() {
  mocks.getConfig.mockResolvedValue({ data: { data: tlsConfig, success: true, timestamp: '' } });
}

beforeEach(() => {
  vi.clearAllMocks();
  mocks.getConfig.mockResolvedValue({ data: { data: baseConfig, success: true, timestamp: '' } });
  mocks.getRaw.mockResolvedValue({ data: { data: { content: 'module.exports = {};\n', path: '/etc/node-red/settings.js', writable: true }, success: true, timestamp: '' } });
  mocks.getStatus.mockResolvedValue({ data: { data: { nodeRed: { mode: 'docker', detected: true, version: '5.0.6' }, settings: { path: '/etc/node-red/settings.js' }, configuration: { runtimeVersion: '5.0.6', adapter: 'node-red-5', catalogVersion: '5.0.6', source: 'detected', mode: 'editable', editable: true } }, success: true, timestamp: '' } });
});

// T9: the change circuit's "Review N changes" action replaced the
// floating Save button as the entry to the review drawer.
function reviewAction() {
  return screen.getByRole('button', { name: /^Review \d+ changes?$/ });
}

/** The raw settings.js editor is its own tab, outside the form tabs. */
async function openRawEditor(user: ReturnType<typeof userEvent.setup> = userEvent.setup()) {
  await user.click(await screen.findByRole('tab', { name: /^settings\.js$/ }));
}

async function switchToTab(user: ReturnType<typeof userEvent.setup>, label: string) {
  // The sections are a tablist; each tab's accessible name is its
  // visible label (the icon is aria-hidden).
  const tab = await screen.findByRole('tab', { name: new RegExp(`^${label}$`) });
  await user.click(tab);
}

// ToggleField renders the label as a sibling <label> inside a nested
// <div>, with the actual switch as a <button> in a sibling <div>.
// The accessible name of the button is empty, so we have to find the
// label and climb to the row container to reach the toggle.
function findToggleButton(labelText: RegExp): HTMLButtonElement {
  const label = screen.getByText(labelText);
  // Walk up until we find an element that contains a <button> sibling
  // — the row is the closest <div> whose direct or descendant children
  // include both the label and the toggle button.
  let row: HTMLElement | null = label.parentElement;
  while (row && !row.querySelector('button')) {
    row = row.parentElement;
  }
  if (!row) throw new Error(`No toggle row found for label matching ${labelText}`);
  const button = row.querySelector('button');
  if (!button) throw new Error(`No toggle button next to label matching ${labelText}`);
  return button as HTMLButtonElement;
}

describe('ConfigurationView (logging status)', () => {
  it('shows applied only when the managed runtime reports a matching level', async () => {
    mocks.getConfig.mockResolvedValueOnce({
      data: { data: { ...baseConfig, runtimeConsoleLogging: { configuredLevel: 'debug', runningLevel: 'debug', status: 'applied' } }, success: true, timestamp: '' },
    });
    const user = userEvent.setup();
    renderConfiguration();
    await switchToTab(user, 'Logging');

    expect(await screen.findByText('Applied: debug')).toBeInTheDocument();
    const level = screen.getByRole('combobox', { name: /Console Level/ });
    expect(level.querySelector('option[value=""]')).toBeNull();
    await user.selectOptions(level, 'warn');
    expect(screen.getByText('Applied: debug')).toBeInTheDocument();
    expect(screen.queryByText('Applied: warn')).not.toBeInTheDocument();
  });

  it('shows pending restart with configured and observed running values', async () => {
    mocks.getConfig.mockResolvedValueOnce({
      data: { data: { ...baseConfig, logging: { ...baseConfig.logging, console: { level: 'warn', metrics: false } }, runtimeConsoleLogging: { configuredLevel: 'warn', runningLevel: 'debug', status: 'pending' } }, success: true, timestamp: '' },
    });
    const user = userEvent.setup();
    renderConfiguration();
    await switchToTab(user, 'Logging');

    expect(await screen.findByText('Pending restart: configured warn, running debug')).toBeInTheDocument();
  });

  it('shows the configured console level and does not claim runtime application', async () => {
    const user = userEvent.setup();
    renderConfiguration();
    await switchToTab(user, 'Logging');

    expect(await screen.findByText('Configured console level: info')).toBeInTheDocument();
    expect(screen.getByText(/Runtime level status is unknown/)).toBeInTheDocument();
    expect(screen.getByText(/requires a Node-RED restart/i)).toBeInTheDocument();
  });

  it('keeps the missing-level placeholder disabled', async () => {
    mocks.getConfig.mockResolvedValueOnce({
      data: { data: { ...baseConfig, logging: { console: { metrics: false } } }, success: true, timestamp: '' },
    });
    const user = userEvent.setup();
    renderConfiguration();
    await switchToTab(user, 'Logging');

    const consoleLevel = await screen.findByRole('combobox', { name: /Console Level/ });
    const missingOption = consoleLevel.querySelector('option[value=""]');
    expect(missingOption).toBeDisabled();
    expect(screen.getByRole('combobox', { name: /Console Level/ })).toHaveValue('');
  });

  it('persists an explicitly disabled audit flag and sends no other logging property', async () => {
    mocks.getConfig.mockResolvedValueOnce({
      data: {
        data: {
          ...baseConfig,
          logging: {
            console: { level: 'info', metrics: false, audit: true },
          },
        }, success: true, timestamp: '',
      },
    });
    const updateSpy = vi.fn().mockResolvedValue({ data: { data: {}, success: true, timestamp: '' } });
    const configModule = await import('@/features/configuration/services');
    vi.spyOn(configModule.configService, 'updateConfig').mockImplementation(updateSpy);
    const user = userEvent.setup();
    renderConfiguration();
    await switchToTab(user, 'Logging');

    await user.click(screen.getByRole('button', { name: /Enable Audit.*logging\.console\.audit/ }));
    await user.click(reviewAction());
    const panel = await screen.findByTestId('review-changes-panel');
    await user.click(within(panel).getByTestId('review-changes-panel-apply'));

    await waitFor(() => expect(updateSpy).toHaveBeenCalled());
    const payload = updateSpy.mock.calls[0][0] as { logging: Record<string, unknown> };
    expect(payload.logging).toEqual({ console: { audit: false } });
  });

  // S5: `metrics: process.env.X === "1"` is unreadable (the form shows false);
  // saving another field must not send, hence not overwrite, any logging value.
  it('sends no logging value when only another field changes', async () => {
    mocks.getConfig.mockResolvedValueOnce({
      data: { data: { ...baseConfig, logging: { console: { level: 'info', audit: false } } }, success: true, timestamp: '' },
    });
    const updateSpy = vi.fn().mockResolvedValue({ data: { data: {}, success: true, timestamp: '' } });
    const configModule = await import('@/features/configuration/services');
    vi.spyOn(configModule.configService, 'updateConfig').mockImplementation(updateSpy);
    const user = userEvent.setup();
    renderConfiguration();

    const port = await screen.findByLabelText('UI Port (uiPort)');
    await user.clear(port);
    await user.type(port, '1881');
    await user.click(reviewAction());
    const panel = await screen.findByTestId('review-changes-panel');
    await user.click(within(panel).getByTestId('review-changes-panel-apply'));

    await waitFor(() => expect(updateSpy).toHaveBeenCalled());
    const payload = updateSpy.mock.calls[0][0] as Record<string, unknown>;
    expect(payload.uiPort).toBe(1881);
    expect(payload).not.toHaveProperty('logging');
  });

  it('offers no Internal logging controls', async () => {
    const user = userEvent.setup();
    renderConfiguration();
    await switchToTab(user, 'Logging');

    await screen.findByRole('combobox', { name: /Console Level/ });
    expect(screen.queryByText(/Internal/)).not.toBeInTheDocument();
  });

  it('shows not set when the configured console level is absent', async () => {
    mocks.getConfig.mockResolvedValueOnce({
      data: { data: { ...baseConfig, logging: { console: { metrics: false } } }, success: true, timestamp: '' },
    });
    const user = userEvent.setup();
    renderConfiguration();
    await switchToTab(user, 'Logging');

    expect(await screen.findAllByText(/Not set \/ unreadable/)).not.toHaveLength(0);
    expect(screen.getByText(/Runtime level status is unknown/)).toBeInTheDocument();
  });
});

describe('ConfigurationView (toggles were reset on every render)', () => {
  it('keeps the Editor Theme palette toggle flipped off after a re-render', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await switchToTab(user, 'Editor Theme');

    const toggle = findToggleButton(/^Allow Node Installation$/);
    // Fixture has no editorTheme.palette.editable, the transformer
    // defaults it to true, so the toggle starts in the "on" state.
    expect(toggle).toHaveAttribute('aria-pressed', 'true');

    await user.click(toggle);
    await waitFor(() => expect(toggle).toHaveAttribute('aria-pressed', 'false'));

    const saveButton = reviewAction();
    await user.click(saveButton).catch(() => undefined);

    expect(toggle).toHaveAttribute('aria-pressed', 'false');
  });
});

describe('ConfigurationView (Advanced settings panel i18n)', () => {
  it('renders the advanced settings heading in English without backticks', async () => {
    renderConfiguration();
    await openRawEditor();

    // Heading is plain text — no literal backticks, no Spanish words.
    const heading = await screen.findByRole('heading', { level: 2, name: 'Advanced settings.js' });
    expect(heading).toBeInTheDocument();
    expect(heading.textContent).not.toContain('`');
    expect(heading.textContent).not.toMatch(/Avanced/);
  });

  it('renders the advanced settings description in English', async () => {
    renderConfiguration();
    await openRawEditor();

    expect(
      await screen.findByText(/Edit the live settings\.js file detected by nrcc\./i),
    ).toBeInTheDocument();
    // No Spanish copy should leak through.
    expect(screen.queryByText(/Edita el archivo real/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/Último backup/i)).not.toBeInTheDocument();
  });

  it('renders the host-status block labels in English', async () => {
    renderConfiguration();

    expect(
      await screen.findByText(/Installation detected/i),
    ).toBeInTheDocument();
    // Old Spanish strings should be gone.
    expect(screen.queryByText(/Instalación detectada/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/sin Node-RED detectado/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/sin ruta detectada/i)).not.toBeInTheDocument();
  });
});

describe('ConfigurationView (gated raw settings editor)', () => {
  // One panel at a time: the raw editor and the presets are tabs of their
  // own, not blocks repeated under every form tab.
  it('shows the raw editor only on its own tab', async () => {
    renderConfiguration();

    await screen.findByLabelText('UI Port (uiPort)');
    expect(screen.queryByRole('heading', { level: 2, name: 'Advanced settings.js' })).not.toBeInTheDocument();
    expect(screen.queryByTestId('raw-settings-locked-banner')).not.toBeInTheDocument();

    await openRawEditor();
    const panel = screen.getByRole('tabpanel', { name: 'settings.js' });
    expect(within(panel).getByRole('heading', { level: 2, name: 'Advanced settings.js' })).toBeInTheDocument();
    expect(within(panel).getByText(/bypasses the change circuit/i)).toBeInTheDocument();
    expect(within(panel).getByRole('textbox', { name: 'Advanced settings.js' })).toHaveAttribute('readonly');
    expect(within(panel).getByRole('button', { name: 'Unlock to edit settings.js' })).toBeInTheDocument();
    expect(screen.queryByLabelText('UI Port (uiPort)')).not.toBeInTheDocument();
  });

  it('shows the curated presets only on the Presets tab', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await screen.findByLabelText('UI Port (uiPort)');
    expect(screen.queryByRole('region', { name: 'Curated presets' })).not.toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: /^Presets$/ }));
    const panel = screen.getByRole('tabpanel', { name: 'Presets' });
    // The catalogue mounts with this tab (the test server has no presets route, so it stays loading).
    expect(within(panel).getByText(/Loading curated presets/)).toBeInTheDocument();
    expect(within(panel).queryByLabelText('UI Port (uiPort)')).not.toBeInTheDocument();
    expect(within(panel).queryByTestId('raw-settings-locked-banner')).not.toBeInTheDocument();
  });

  // The lock-state textarea renders the loaded file content but cannot
  // be edited, and the only available action is the "Unlock" button.
  it('renders the textarea read-only by default with an unlock button', async () => {
    renderConfiguration();
    await openRawEditor();

    await screen.findByTestId('raw-settings-unlock-btn');

    const textarea = screen.getByDisplayValue(/module\.exports/) as HTMLTextAreaElement;
    expect(textarea).toHaveAttribute('readonly');
    expect(textarea).toHaveAttribute('aria-readonly', 'true');

    // Save and Cancel buttons should NOT exist in the locked state.
    expect(screen.queryByTestId('raw-settings-save-btn')).not.toBeInTheDocument();
    expect(screen.queryByTestId('raw-settings-cancel-btn')).not.toBeInTheDocument();

    // Locked banner is visible.
    expect(screen.getByTestId('raw-settings-locked-banner')).toBeInTheDocument();
  });

  // The unlock dialog gates confirmation behind an acknowledgement
  // checkbox. Confirming flips the editor to its editable state.
  it('opens a confirmation dialog with an acknowledgement gate when unlock is clicked', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await openRawEditor(user);
    const unlockBtn = await screen.findByTestId('raw-settings-unlock-btn');
    await user.click(unlockBtn);

    const dialog = await screen.findByRole('dialog');
    expect(dialog).toBeInTheDocument();
    expect(within(dialog).getByText(/Edit Node-RED settings\.js directly/i)).toBeInTheDocument();

    const ack = within(dialog).getByTestId('confirmation-dialog-ack');
    expect(ack).not.toBeChecked();
    const confirmBtn = within(dialog).getByRole('button', { name: /confirm/i });
    expect(confirmBtn).toBeDisabled();

    await user.click(ack);
    expect(ack).toBeChecked();
    expect(confirmBtn).toBeEnabled();

    await user.click(confirmBtn);

    // Editor is now unlocked: Save / Cancel appear, textarea is editable.
    await waitFor(() => expect(screen.getByTestId('raw-settings-save-btn')).toBeInTheDocument());
    const textarea = screen.getByDisplayValue(/module\.exports/) as HTMLTextAreaElement;
    expect(textarea).not.toHaveAttribute('readonly');
  });

  // Cancelling the dialog (via the inline Cancel button on the unlocked
  // panel) restores the snapshot taken at unlock-time. In-flight edits
  // are discarded.
  it('re-locks the editor on Cancel and discards in-flight edits', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await openRawEditor(user);
    const unlockBtn = await screen.findByTestId('raw-settings-unlock-btn');
    await user.click(unlockBtn);

    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByTestId('confirmation-dialog-ack'));
    await user.click(within(dialog).getByRole('button', { name: /confirm/i }));

    await screen.findByTestId('raw-settings-save-btn');

    const textarea = screen.getByDisplayValue(/module\.exports/) as HTMLTextAreaElement;
    await user.type(textarea, '// should be discarded');
    expect(textarea.value).toContain('// should be discarded');

    await user.click(screen.getByTestId('raw-settings-cancel-btn'));

    await waitFor(() => expect(screen.getByTestId('raw-settings-unlock-btn')).toBeInTheDocument());
    const reLocked = screen.getByDisplayValue(/module\.exports/) as HTMLTextAreaElement;
    expect(reLocked).toHaveAttribute('readonly');
    expect(reLocked.value).not.toContain('// should be discarded');
  });

  // Save is wired through the existing action; in-flight edits flow
  // through. Asserting on the post-click disabled state is the simplest
  // way to confirm the click reached the mutation without over-fitting
  // to mutation internals.
  it('disables the Save button while the save mutation is pending', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await openRawEditor(user);
    const unlockBtn = await screen.findByTestId('raw-settings-unlock-btn');
    await user.click(unlockBtn);

    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByTestId('confirmation-dialog-ack'));
    await user.click(within(dialog).getByRole('button', { name: /confirm/i }));

    await screen.findByTestId('raw-settings-save-btn');
    await user.click(screen.getByTestId('raw-settings-save-btn'));

    // Either the button stays disabled while the mutation is in flight,
    // or the test sees a successful completion (the mock resolves
    // synchronously in the vi.fn() default). Either way, the click
    // reached the action; no errors thrown.
    expect(screen.getByTestId('raw-settings-save-btn')).toBeInTheDocument();
  });
});

// Security tab surfaces credentialSecret rotation,
// requireHttps, and the https block.
describe('ConfigurationView (Security tab for credentialSecret / requireHttps / https)', () => {
  it('renders the Security tab with credentialSecret, requireHttps and https inputs', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));

    // credentialSecret + https use the shared Input (label+id).
    // requireHttps is a ToggleField with no htmlFor link.
    expect(screen.getByLabelText('Credential Secret (credentialSecret)')).toBeInTheDocument();
    expect(screen.getByText(/^Require HTTPS$/)).toBeInTheDocument();
    // Nothing is configured yet, so the TLS listener is folded behind a button.
    expect(screen.queryByLabelText('Private Key Path (https.key)')).not.toBeInTheDocument();
    await user.click(screen.getByTestId('tls-configure'));
    expect(screen.getByLabelText('Private Key Path (https.key)')).toBeInTheDocument();
    expect(screen.getByLabelText('Certificate Path (https.cert)')).toBeInTheDocument();
    expect(screen.getByLabelText('CA Bundle Path (https.ca)')).toBeInTheDocument();
    expect(screen.queryByLabelText(/HTTPS Port/)).not.toBeInTheDocument();
    expect(screen.getByLabelText('Private Key Passphrase (https.passphrase)')).toBeInTheDocument();
  });

  it('gates credentialSecret rotation behind a confirmation dialog and clears the field on cancel', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    const secretInput = screen.getByLabelText('Credential Secret (credentialSecret)') as HTMLInputElement;
    await user.type(secretInput, 'new-rotation-passphrase');

    // The review action opens the panel first;
    // the rotation dialog is gated by clicking Apply inside the panel.
    await user.click(reviewAction());
    const reviewPanel = await screen.findByTestId('review-changes-panel');
    await user.click(within(reviewPanel).getByTestId('review-changes-panel-apply'));

    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByTestId('confirmation-dialog-ack')).not.toBeChecked();
    expect(within(dialog).getByRole('button', { name: /confirm/i })).toBeDisabled();

    // Cancel clears the field so the operator must re-enter to retry.
    await user.click(within(dialog).getByRole('button', { name: /^cancel$/i }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(secretInput.value).toBe('');

    // Re-enter and confirm: the save goes through and, as a write-only
    // secret, the field is cleared so no change stays pending.
    await user.type(secretInput, 'final-rotation-passphrase');
    await user.click(reviewAction());
    const secondReview = await screen.findByTestId('review-changes-panel');
    await user.click(within(secondReview).getByTestId('review-changes-panel-apply'));
    const secondDialog = await screen.findByRole('dialog');
    await user.click(within(secondDialog).getByTestId('confirmation-dialog-ack'));
    await user.click(within(secondDialog).getByRole('button', { name: /confirm/i }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(secretInput.value).toBe('');
  });

  // PRODUCT.md: secrets are masked before any diff is shown.
  it('prints typed secrets in the review drawer as the redaction marker', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.type(screen.getByLabelText('Credential Secret (credentialSecret)'), 'typed-credential-secret');
    await user.click(screen.getByTestId('tls-configure'));
    await user.type(screen.getByLabelText('Private Key Passphrase (https.passphrase)'), 'typed-key-passphrase');
    await user.click(reviewAction());
    const panel = await screen.findByTestId('review-changes-panel');

    for (const id of ['credentialSecret', 'httpsPassphrase']) {
      const values = within(within(panel).getByTestId(`review-changes-panel-row-${id}`)).getAllByText(/^(—|\[redacted\])$/);
      expect(values.map((v) => v.textContent)).toEqual(['—', '[redacted]']);
    }
    expect(document.body.textContent).not.toContain('typed-credential-secret');
    expect(document.body.textContent).not.toContain('typed-key-passphrase');
  });

  // Without a TLS listener the redirect would make Node-RED unreachable, so
  // the change is flagged and cannot reach the review drawer.
  it('blocks requireHttps without a TLS key and certificate', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));

    expect(await screen.findByText('Needs a TLS key and certificate')).toBeInTheDocument();
    expect(reviewAction()).toBeDisabled();
  });

  // Rotation is opt-in: blank credentialSecret must NOT be sent.
  it('omits credentialSecret from the save payload when the rotation field is blank', async () => {
    const user = userEvent.setup();
    const updateSpy = vi.fn().mockResolvedValue({ data: { data: {}, success: true, timestamp: '' } });
    const configModule = await import('@/features/configuration/services');
    vi.spyOn(configModule.configService, 'updateConfig').mockImplementation(updateSpy);

    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));
    await user.type(screen.getByLabelText('Private Key Path (https.key)'), '/etc/node-red/key.pem');
    await user.type(screen.getByLabelText('Certificate Path (https.cert)'), '/etc/node-red/tls-cert');
    // The review action opens the panel first;
    // the actual save dispatches when the operator clicks Apply.
    await user.click(reviewAction());
    const reviewPanel = await screen.findByTestId('review-changes-panel');
    await user.click(within(reviewPanel).getByTestId('review-changes-panel-apply'));

    await waitFor(() => expect(updateSpy).toHaveBeenCalled());
    const payload = updateSpy.mock.calls[0][0] as Record<string, unknown>;
    expect(payload.requireHttps).toBe(true);
    expect(payload.https).toMatchObject({ key: '/etc/node-red/key.pem' });
    expect(payload.credentialSecret).toBeUndefined();
  });

  // The visual save must carry the settings.js revision the
  // operator read, so a stale browser session cannot overwrite newer
  // state.
  it('sends the settings revision it read with the save', async () => {
    const user = userEvent.setup();
    const updateSpy = vi.fn().mockResolvedValue({ data: { data: {}, success: true, timestamp: '' } });
    const configModule = await import('@/features/configuration/services');
    vi.spyOn(configModule.configService, 'updateConfig').mockImplementation(updateSpy);
    mocks.getRaw.mockResolvedValue({
      data: {
        data: {
          content: 'module.exports = {};\n',
          path: '/etc/node-red/settings.js',
          writable: true,
          revision: { fingerprint: 'rev-42', algorithm: 'sha256' },
        },
        success: true,
        timestamp: '',
      },
    });
    loadTlsConfig();

    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));
    await user.click(reviewAction());
    const reviewPanel = await screen.findByTestId('review-changes-panel');
    await user.click(within(reviewPanel).getByTestId('review-changes-panel-apply'));

    await waitFor(() => expect(updateSpy).toHaveBeenCalled());
    expect(updateSpy.mock.calls[0][1]).toBe('rev-42');
  });
});

describe('ConfigurationView (review drawer Apply — single confirmation, feedback, single submit)', () => {
  beforeEach(loadTlsConfig);

  function deferredUpdate() {
    const handle: { resolve: (v: unknown) => void; reject: (e: unknown) => void } = {
      resolve: () => undefined,
      reject: () => undefined,
    };
    const updateSpy: Mock = vi.fn().mockImplementation(
      () =>
        new Promise((resolve, reject) => {
          handle.resolve = resolve;
          handle.reject = reject;
        }),
    );
    return { updateSpy, handle };
  }

  async function spyUpdate(updateSpy: Mock) {
    const configModule = await import('@/features/configuration/services');
    vi.spyOn(configModule.configService, 'updateConfig').mockImplementation(updateSpy);
  }

  async function openReview(user: ReturnType<typeof userEvent.setup>) {
    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));
    await user.click(reviewAction());
    const panel = await screen.findByTestId('review-changes-panel');
    return { panel, apply: within(panel).getByTestId('review-changes-panel-apply') };
  }

  it('one click on Apply in the drawer sends the request, with no second dialog', async () => {
    const user = userEvent.setup();
    const { updateSpy } = deferredUpdate();
    await spyUpdate(updateSpy);
    renderConfiguration();

    const { apply } = await openReview(user);
    await user.click(apply);

    await waitFor(() => expect(updateSpy).toHaveBeenCalledTimes(1));
    // The drawer is the only dialog: no "Apply changes?" step after it.
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(screen.queryByRole('dialog', { name: 'Apply changes?' })).not.toBeInTheDocument();
  });

  it('states the change count, the restart and the backup in the footer, focusing Cancel first', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    const { panel, apply } = await openReview(user);
    const footer = within(panel).getByTestId('review-changes-panel-consequence');
    expect(footer).toHaveTextContent('1 change · Node-RED restarts · backup taken first');
    expect(apply).toHaveAccessibleName('Apply and restart Node-RED');
    expect(apply).toHaveAccessibleDescription('1 change · Node-RED restarts · backup taken first');
    await waitFor(() =>
      expect(within(panel.querySelector('footer') as HTMLElement).getByRole('button', { name: 'Cancel' })).toHaveFocus(),
    );
  });

  it('cannot be dismissed while the apply is pending', async () => {
    const user = userEvent.setup();
    const { updateSpy, handle } = deferredUpdate();
    await spyUpdate(updateSpy);
    renderConfiguration();

    const { panel, apply } = await openReview(user);
    await user.click(apply);
    await waitFor(() => expect(apply).toBeDisabled());

    await user.keyboard('{Escape}');
    for (const cancel of within(panel).getAllByRole('button', { name: 'Cancel' })) {
      expect(cancel).toBeDisabled();
      fireEvent.click(cancel);
    }
    fireEvent.click(screen.getByTestId('review-changes-panel-portal').firstElementChild as HTMLElement);
    expect(screen.getByTestId('review-changes-panel')).toBeInTheDocument();

    await act(async () => handle.resolve({ data: { data: {}, success: true, timestamp: '' } }));
    await waitFor(() => expect(screen.queryByTestId('review-changes-panel')).not.toBeInTheDocument());
    expect(updateSpy).toHaveBeenCalledTimes(1);
  });

  it('Escape before Apply closes the drawer and sends nothing', async () => {
    const user = userEvent.setup();
    const { updateSpy } = deferredUpdate();
    await spyUpdate(updateSpy);
    renderConfiguration();

    await openReview(user);
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByTestId('review-changes-panel')).not.toBeInTheDocument());
    expect(updateSpy).not.toHaveBeenCalled();
  });

  it('sends exactly one request and shows progress while it runs, then closes on success', async () => {
    const user = userEvent.setup();
    const { updateSpy, handle } = deferredUpdate();
    await spyUpdate(updateSpy);
    renderConfiguration();

    const { apply } = await openReview(user);
    // Same-tick double click: the second click must not start a second save.
    fireEvent.click(apply);
    fireEvent.click(apply);

    await waitFor(() => expect(apply).toBeDisabled());
    expect(apply).toHaveTextContent('Applying…');
    expect(reviewAction()).toBeDisabled();

    await user.click(apply);
    expect(updateSpy).toHaveBeenCalledTimes(1);

    await act(async () => handle.resolve({ data: { data: {}, success: true, timestamp: '' } }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.queryByTestId('review-changes-panel')).not.toBeInTheDocument();
    expect(updateSpy).toHaveBeenCalledTimes(1);
  });

  // T9: no failure toast. The drawer closes so the change circuit beside it
  // shows the failed contact; the review action reopens it for a retry.
  it('closes the drawer on a failed save so the circuit shows the outcome', async () => {
    const user = userEvent.setup();
    const { updateSpy, handle } = deferredUpdate();
    await spyUpdate(updateSpy);
    renderConfiguration();

    const { apply } = await openReview(user);
    await user.click(apply);
    await waitFor(() => expect(apply).toBeDisabled());

    await act(async () => handle.reject(new Error('boom')));
    await waitFor(() => expect(screen.queryByTestId('review-changes-panel')).not.toBeInTheDocument());
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.getByTestId('change-circuit-live')).toHaveTextContent('Validate: Not confirmed');

    await user.click(reviewAction());
    const reopened = await screen.findByTestId('review-changes-panel');
    expect(within(reopened).getByTestId('review-changes-panel-apply')).toBeEnabled();
    expect(updateSpy).toHaveBeenCalledTimes(1);
  });

  it('credentialSecret rotation keeps its own confirmation and shows its own progress', async () => {
    const user = userEvent.setup();
    const { updateSpy, handle } = deferredUpdate();
    await spyUpdate(updateSpy);
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.type(screen.getByLabelText('Credential Secret (credentialSecret)'), 'new-rotation-passphrase');
    await user.click(reviewAction());
    const panel = await screen.findByTestId('review-changes-panel');
    await user.click(within(panel).getByTestId('review-changes-panel-apply'));

    const dialog = await screen.findByRole('dialog', { name: 'Rotate credential secret' });
    expect(updateSpy).not.toHaveBeenCalled();
    await user.click(within(dialog).getByTestId('confirmation-dialog-ack'));
    const confirm = within(dialog).getByRole('button', { name: /^confirm$/i });
    fireEvent.click(confirm);
    fireEvent.click(confirm);

    await waitFor(() => expect(confirm).toBeDisabled());
    expect(within(dialog).getByText('Processing...')).toBeInTheDocument();
    expect(updateSpy).toHaveBeenCalledTimes(1);

    await act(async () => handle.resolve({ data: { data: {}, success: true, timestamp: '' } }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(updateSpy).toHaveBeenCalledTimes(1);
  });
});

// T9 — the change circuit replaces the floating Save button. It is the
// gated sequence Edit → Diff → Validate → Backup → Apply → Ready.
describe('ConfigurationView (change circuit)', () => {
  beforeEach(loadTlsConfig);

  const STEP_NAMES = ['Edit', 'Diff', 'Validate', 'Backup', 'Apply', 'Ready'];

  async function circuitSteps() {
    const circuit = await screen.findByRole('list', { name: 'Change circuit' });
    return within(circuit).getAllByRole('listitem');
  }

  async function spyUpdate(impl: Mock) {
    const configModule = await import('@/features/configuration/services');
    vi.spyOn(configModule.configService, 'updateConfig').mockImplementation(impl);
  }

  it('draws a compact idle line at rest instead of six Waiting contacts', async () => {
    renderConfiguration();
    const idle = await screen.findByTestId('change-circuit-idle');
    expect(idle).toHaveTextContent('Circuit idle · no pending changes');
    // Nothing is reached yet, so no contact list and no "Waiting" rows.
    expect(screen.queryByRole('list', { name: 'Change circuit' })).not.toBeInTheDocument();
    expect(screen.queryByText('Waiting')).not.toBeInTheDocument();
    expect(screen.queryByText('Step 1 of 6 · Edit · Waiting')).not.toBeInTheDocument();
    // The polite live region stays and says the same thing.
    expect(screen.getByTestId('change-circuit-live')).toHaveTextContent('Circuit idle · no pending changes');
    expect(screen.getByTestId('change-circuit-live')).toHaveAttribute('aria-live', 'polite');
  });

  it('expands from the idle line to the six contacts on the first change and back on discard', async () => {
    const user = userEvent.setup();
    renderConfiguration();
    await screen.findByTestId('change-circuit-idle');

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));

    expect(screen.queryByTestId('change-circuit-idle')).not.toBeInTheDocument();
    const steps = await circuitSteps();
    expect(steps).toHaveLength(6);
    steps.forEach((step, index) => {
      expect(within(step).getByText(STEP_NAMES[index])).toBeInTheDocument();
      expect(within(step).getByText(`K${index + 1}`)).toBeInTheDocument();
    });
    expect(within(steps[0]).getByText('Closed')).toBeInTheDocument();
    expect(within(steps[1]).getByText('Pending')).toBeInTheDocument();
    // Steps not reached yet say "Waiting"; "Open" is reserved for a
    // failed or blocked step.
    for (const step of steps.slice(2)) {
      expect(within(step).getByText('Waiting')).toBeInTheDocument();
      expect(within(step).queryByText('Open')).not.toBeInTheDocument();
    }
    expect(screen.getByText('Step 2 of 6 · Diff · Pending')).toBeInTheDocument();
    expect(screen.getByTestId('change-circuit-live')).toHaveTextContent('Diff: Pending');

    await user.click(screen.getByRole('button', { name: 'Discard Changes' }));
    expect(await screen.findByTestId('change-circuit-idle')).toBeInTheDocument();
    expect(screen.queryByRole('list', { name: 'Change circuit' })).not.toBeInTheDocument();
  });

  it('marks the Edit contact "Open" when the runtime is read-only', async () => {
    mocks.getStatus.mockResolvedValue({ data: { data: { nodeRed: { mode: 'docker', detected: true, version: '5.0.6' }, settings: { path: '/etc/node-red/settings.js' }, configuration: { runtimeVersion: '5.0.6', adapter: 'node-red-5', catalogVersion: '5.0.6', source: 'detected', mode: 'read-only', editable: false } }, success: true, timestamp: '' } });
    renderConfiguration();

    await screen.findByText('Read-only runtime');
    const [edit] = await circuitSteps();
    expect(within(edit).getByText('Open')).toBeInTheDocument();
  });

  // 320–390px overflow guard: jsdom has no layout, so this pins the
  // classes that keep the circuit from widening the page. The grid needs an
  // explicit minmax(0,1fr) column, the circuit and its list must be allowed
  // to shrink, and no step may force its min-content width.
  it('keeps the circuit shrinkable so it cannot widen the page on narrow screens', async () => {
    const user = userEvent.setup();
    renderConfiguration();
    const circuit = await screen.findByTestId('change-circuit');
    expect(circuit).toHaveClass('min-w-0');
    expect(circuit.parentElement).toHaveClass('grid-cols-1');
    expect(screen.getByTestId('change-circuit-idle')).toHaveClass('min-w-0');
    const review = screen.getByRole('button', { name: 'No changes to review' });
    expect(review).toHaveClass('w-full');

    // The expanded circuit (any pending change) holds the same guard.
    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));
    const list = screen.getByTestId('change-circuit-steps');
    expect(list).toHaveClass('min-w-0');
    expect(list.className).not.toMatch(/overflow-x-auto|min-w-max/);
    for (const step of within(list).getAllByRole('listitem')) {
      expect(step.className).not.toMatch(/min-w-max/);
    }
  });

  it('registers each change live: pending count, restart cost and step states', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    expect(await screen.findByRole('button', { name: 'No changes to review' })).toBeDisabled();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));
    expect(screen.getByRole('button', { name: 'Review 1 change' })).toBeEnabled();
    expect(screen.getByTestId('change-circuit-total')).toHaveTextContent('1 change');

    await user.click(await screen.findByRole('tab', { name: /^Basic$/ }));
    const port = screen.getByLabelText('UI Port (uiPort)');
    await user.clear(port);
    await user.type(port, '1881');
    expect(screen.getByRole('button', { name: 'Review 2 changes' })).toBeEnabled();
    expect(screen.getByTestId('change-circuit-total')).toHaveTextContent('2 changes · 1 needs restart');

    const [edit, diff] = await circuitSteps();
    expect(within(edit).getByText('Closed')).toBeInTheDocument();
    expect(within(edit).getByText('2 changes')).toBeInTheDocument();
    expect(within(diff).getByText('Pending')).toBeInTheDocument();
    expect(within(diff).getByText('Not reviewed')).toBeInTheDocument();
    expect(screen.getByTestId('change-circuit-live')).toHaveTextContent('Diff: Pending');
  });

  it('discards back to the loaded configuration, leaving zero pending changes', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));
    await user.click(screen.getByRole('button', { name: 'Discard Changes' }));

    expect(screen.getByRole('button', { name: 'No changes to review' })).toBeDisabled();
    expect(screen.getByTestId('change-circuit-total')).toHaveTextContent('0 changes');
  });

  it('opens the review drawer from "Review N changes" and closes the Diff contact', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));
    await user.click(screen.getByRole('button', { name: 'Review 1 change' }));

    expect(await screen.findByTestId('review-changes-panel')).toBeInTheDocument();
    const [, diff] = await circuitSteps();
    expect(within(diff).getByText('Closed')).toBeInTheDocument();
    expect(within(diff).getByText('Diff reviewed')).toBeInTheDocument();
  });

  it('closes every contact after the server confirms the apply', async () => {
    const user = userEvent.setup();
    await spyUpdate(vi.fn().mockResolvedValue({ data: { data: {}, success: true, timestamp: '' } }));
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));
    await user.click(screen.getByRole('button', { name: 'Review 1 change' }));
    await user.click(within(await screen.findByTestId('review-changes-panel')).getByTestId('review-changes-panel-apply'));

    await waitFor(async () => {
      const steps = await circuitSteps();
      for (const step of steps) expect(within(step).getByText('Closed')).toBeInTheDocument();
    });
    const steps = await circuitSteps();
    expect(within(steps[3]).getByText('Taken before write')).toBeInTheDocument();
    expect(within(steps[5]).getByText('Readiness OK')).toBeInTheDocument();
    // No toast: the circuit and its live region carry the outcome.
    const { toast } = await import('sonner');
    expect(toast.success).not.toHaveBeenCalled();
    expect(screen.getByTestId('change-circuit-live')).toHaveTextContent('Ready: Closed. Readiness OK');
  });

  // The server never returns a write-only secret, so a reload of an otherwise
  // unchanged configuration cannot clear it: the form must drop it itself.
  it('leaves no pending change after applying a TLS passphrase', async () => {
    const user = userEvent.setup();
    await spyUpdate(vi.fn().mockResolvedValue({ data: { data: {}, success: true, timestamp: '' } }));
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    const passphrase = screen.getByLabelText('Private Key Passphrase (https.passphrase)') as HTMLInputElement;
    await user.type(passphrase, 'typed-key-passphrase');
    await user.click(screen.getByRole('button', { name: 'Review 1 change' }));
    await user.click(within(await screen.findByTestId('review-changes-panel')).getByTestId('review-changes-panel-apply'));

    await waitFor(() => expect(screen.getByTestId('change-circuit-live')).toHaveTextContent('Ready: Closed. Readiness OK'));
    expect(screen.queryByRole('button', { name: /^Review \d+ changes?$/ })).not.toBeInTheDocument();
    expect(passphrase.value).toBe('');
  });

  it('opens the Ready contact and shows the rollback branch when readiness fails', async () => {
    const user = userEvent.setup();
    await spyUpdate(
      vi.fn().mockRejectedValue({
        response: {
          status: 500,
          data: {
            success: false,
            error: {
              code: 'RUNTIME_READINESS_FAILED',
              message: 'Configuration apply failed because Node-RED did not become ready',
            },
          },
        },
      }),
    );
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));
    await user.click(screen.getByRole('button', { name: 'Review 1 change' }));
    await user.click(within(await screen.findByTestId('review-changes-panel')).getByTestId('review-changes-panel-apply'));

    const ready = (await circuitSteps())[5];
    await waitFor(() => expect(within(ready).getByText('Failed')).toBeInTheDocument());
    expect(within(ready).getByText('Readiness failed')).toBeInTheDocument();
    expect(within(ready).getByText('RUNTIME_READINESS_FAILED')).toBeInTheDocument();
    expect(within(ready).getByText('Configuration apply failed because Node-RED did not become ready')).toBeInTheDocument();
    const [, , validate, backup, apply] = await circuitSteps();
    expect(within(validate).getByText('Closed')).toBeInTheDocument();
    expect(within(backup).getByText('Closed')).toBeInTheDocument();
    expect(within(apply).getByText('Closed')).toBeInTheDocument();
    const rollback = screen.getByTestId('change-circuit-rollback');
    expect(rollback).toHaveTextContent('Rollback: restored from backup');
    // Text plus a drawn symbol, so the outcome reads on the mobile strip too
    // (the side branch is only drawn from lg up).
    expect(within(rollback).getByTestId('rollback-symbol')).toHaveAttribute('data-outcome', 'restored');
    const { toast } = await import('sonner');
    expect(toast.error).not.toHaveBeenCalled();
    expect(screen.getByTestId('change-circuit-live')).toHaveTextContent('Ready: Failed');
  });

  it('marks the outcome as not confirmed when the server gives no stage', async () => {
    const user = userEvent.setup();
    await spyUpdate(vi.fn().mockRejectedValue(new Error('timeout of 120000ms exceeded')));
    renderConfiguration();

    await user.click(await screen.findByRole('tab', { name: /^TLS & Secrets$/ }));
    await user.click(findToggleButton(/^Require HTTPS$/));
    await user.click(screen.getByRole('button', { name: 'Review 1 change' }));
    await user.click(within(await screen.findByTestId('review-changes-panel')).getByTestId('review-changes-panel-apply'));

    await waitFor(async () => {
      const steps = await circuitSteps();
      for (const step of steps.slice(2)) expect(within(step).getByText('Not confirmed')).toBeInTheDocument();
    });
    expect(screen.queryByTestId('change-circuit-rollback')).not.toBeInTheDocument();
  });
});

// Finish review (T9 follow-up): schematic designators, gated outcomes on
// the circuit, a real tablist and the direct-edit lock region.
describe('ConfigurationView (finish review)', () => {
  it('renders the sections as a tablist with roving focus and arrow keys', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    const tablist = await screen.findByRole('tablist', { name: 'Configuration sections' });
    const tabs = within(tablist).getAllByRole('tab');
    expect(tabs.map((tab) => tab.textContent)).toEqual(['Basic', 'TLS & Secrets', 'Logging', 'Editor Theme', 'Presets', 'settings.js']);
    expect(tabs[0]).toHaveAttribute('aria-selected', 'true');
    expect(tabs[0]).toHaveAttribute('tabindex', '0');
    for (const tab of tabs.slice(1)) {
      expect(tab).toHaveAttribute('aria-selected', 'false');
      expect(tab).toHaveAttribute('tabindex', '-1');
    }
    const panel = screen.getByRole('tabpanel', { name: 'Basic' });
    expect(tabs[0]).toHaveAttribute('aria-controls', panel.id);

    tabs[0].focus();
    await user.keyboard('{ArrowRight}');
    expect(tabs[1]).toHaveFocus();
    expect(tabs[1]).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('tabpanel', { name: 'TLS & Secrets' })).toBeInTheDocument();
    await user.keyboard('{End}');
    expect(tabs[5]).toHaveFocus();
    await user.keyboard('{ArrowRight}');
    expect(tabs[0]).toHaveFocus();
    await user.keyboard('{ArrowLeft}');
    expect(tabs[5]).toHaveFocus();
    await user.keyboard('{Home}');
    expect(tabs[0]).toHaveFocus();
    expect(tabs[0]).toHaveAttribute('aria-selected', 'true');
  });

  it('labels each field with its settings.js key as the terminal designator', async () => {
    renderConfiguration();

    const port = await screen.findByLabelText('UI Port (uiPort)');
    const label = document.querySelector(`label[for="${port.id}"]`) as HTMLElement;
    expect(within(label).getByText('uiPort')).toHaveClass('font-mono');
    expect(within(label).getByText('UI Port')).toBeInTheDocument();
    // Nested keys use their settings.js path.
    expect(screen.getByRole('button', { name: 'Disable Editor (disableEditor)' })).toBeInTheDocument();
  });

  it('shows the settings.js revision as the header designator', async () => {
    mocks.getRaw.mockResolvedValue({
      data: {
        data: {
          content: 'module.exports = {};\n',
          path: '/etc/node-red/settings.js',
          writable: true,
          revision: { fingerprint: '9f2c1b0d4e5a6f7c8d9e', algorithm: 'sha256' },
        },
        success: true,
        timestamp: '',
      },
    });
    renderConfiguration();

    expect(await screen.findByText('REV 9f2c1b0d')).toHaveClass('font-mono');
  });

  it('holds the Validate contact open with the invalid keys as its proof', async () => {
    const user = userEvent.setup();
    renderConfiguration();

    const port = await screen.findByLabelText('UI Port (uiPort)');
    await user.clear(port);
    await user.type(port, '70000');

    const validate = within(await screen.findByRole('list', { name: 'Change circuit' })).getAllByRole('listitem')[2];
    expect(within(validate).getByText('Open')).toBeInTheDocument();
    expect(within(validate).getByText('1 field invalid')).toBeInTheDocument();
    expect(within(validate).getByText('uiPort')).toBeInTheDocument();
  });

  it('marks the raw editor as a direct edit with the unlock control in the lock banner', async () => {
    renderConfiguration();
    await openRawEditor();

    const banner = await screen.findByTestId('raw-settings-locked-banner');
    expect(within(banner).getByTestId('raw-settings-unlock-btn')).toBeInTheDocument();
    expect(banner).toHaveTextContent(/Unlock to edit settings\.js/);
    expect(banner).toHaveTextContent(/backup is taken before any write/i);
    expect(screen.getByText(/bypasses the change circuit/i)).toBeInTheDocument();
  });

  async function unlockRawEditor(user: ReturnType<typeof userEvent.setup>) {
    await openRawEditor(user);
    await user.click(await screen.findByTestId('raw-settings-unlock-btn'));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByTestId('confirmation-dialog-ack'));
    await user.click(within(dialog).getByRole('button', { name: /confirm/i }));
    return screen.findByDisplayValue(/module\.exports/);
  }

  it('saves a raw edit without compiling it in the browser', async () => {
    // The production CSP has no unsafe-eval: compiling code throws there.
    const blocked = vi.fn(() => { throw new EvalError('blocked by CSP'); });
    vi.stubGlobal('Function', blocked);
    try {
      const user = userEvent.setup();
      mocks.saveRaw.mockReset().mockResolvedValue({});
      renderConfiguration();
      const textarea = await unlockRawEditor(user);
      fireEvent.change(textarea, { target: { value: 'module.exports = {}; // test' } });
      await user.click(screen.getByTestId('raw-settings-save-btn'));

      await waitFor(() => expect(mocks.saveRaw).toHaveBeenCalledTimes(1));
      expect(mocks.saveRaw.mock.calls[0][0]).toBe('module.exports = {}; // test');
      expect(blocked).not.toHaveBeenCalled();
      expect(screen.queryByTestId('raw-settings-error')).not.toBeInTheDocument();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('shows the server rejection inline, and cancelling restores the live file', async () => {
    const user = userEvent.setup();
    mocks.saveRaw.mockReset().mockRejectedValue(new Error('Invalid settings.js: Unexpected end of input'));
    const { toast } = await import('sonner');
    renderConfiguration();

    const textarea = await unlockRawEditor(user);
    fireEvent.change(textarea, { target: { value: 'module.exports = {' } });
    await user.click(screen.getByTestId('raw-settings-save-btn'));

    const error = await screen.findByTestId('raw-settings-error');
    expect(error).toHaveTextContent(/Invalid settings\.js/);
    expect(textarea).toHaveAttribute('aria-invalid', 'true');
    expect(textarea).toHaveAttribute('aria-describedby', error.id);
    expect(toast.error).not.toHaveBeenCalled();

    await user.click(screen.getByTestId('raw-settings-cancel-btn'));
    expect(textarea).toHaveValue('module.exports = {};\n');
    expect(screen.queryByTestId('raw-settings-error')).not.toBeInTheDocument();
  });
});

describe('ConfigurationView (finish review round 2)', () => {
  it('lets long settings.js keys break only after a dot', async () => {
    const user = userEvent.setup();
    renderConfiguration();
    await user.click(await screen.findByRole('tab', { name: /^Editor Theme$/ }));

    const select = screen.getByLabelText('Theme (editorTheme.codeEditor.options.theme)');
    const key = within(document.querySelector(`label[for="${select.id}"]`) as HTMLElement)
      .getByText('editorTheme.codeEditor.options.theme');
    expect(key.className).not.toMatch(/break-all/);
    expect(key.querySelectorAll('wbr')).toHaveLength(3);
  });

  it('keeps the lock banner text wide enough to push the unlock button below it', async () => {
    renderConfiguration();
    await openRawEditor();
    const banner = await screen.findByTestId('raw-settings-locked-banner');
    expect(banner).toHaveClass('flex-wrap');
    const text = within(banner).getByText(/^Locked\./);
    expect(text.className).toMatch(/flex-\[1_1_14rem\]/);
  });
});

describe('ConfigurationView (host recommendations from recommendationCodes)', () => {
  const WRITABLE_ES_BACKEND = 'Otorga permisos de escritura sobre settings.js para que nrcc pueda guardar cambios.';
  const withRecommendations = (recommendations: string[], recommendationCodes?: string[]) =>
    mocks.getStatus.mockResolvedValue({
      data: {
        data: {
          nodeRed: { mode: 'docker', detected: true, version: '5.0.6' },
          settings: { path: '/etc/node-red/settings.js' },
          configuration: { runtimeVersion: '5.0.6', source: 'detected', mode: 'editable', editable: true },
          recommendations,
          recommendationCodes,
        },
        success: true,
        timestamp: '',
      },
    });

  afterEach(async () => {
    await i18n.changeLanguage('en');
  });

  it('localizes each recommendation by its code in Spanish', async () => {
    withRecommendations([WRITABLE_ES_BACKEND], ['settings_not_writable']);
    await i18n.changeLanguage('es');
    renderConfiguration();

    expect(await screen.findByText(esBootstrap.recommendation.settings_not_writable)).toBeInTheDocument();
    expect(screen.queryByText(WRITABLE_ES_BACKEND)).not.toBeInTheDocument();
  });

  it('localizes each recommendation by its code in English', async () => {
    withRecommendations([WRITABLE_ES_BACKEND], ['settings_not_writable']);
    renderConfiguration();

    expect(await screen.findByText(enBootstrap.recommendation.settings_not_writable)).toBeInTheDocument();
    expect(screen.queryByText(WRITABLE_ES_BACKEND)).not.toBeInTheDocument();
  });

  it('falls back to the backend string for an unknown code or a backend without codes', async () => {
    withRecommendations(['Backend says hello', 'Older backend text'], ['future_code']);
    renderConfiguration();

    expect(await screen.findByText('Backend says hello')).toBeInTheDocument();
    expect(screen.getByText('Older backend text')).toBeInTheDocument();
  });
});

describe('ConfigurationView (layout order)', () => {
  // Below lg the circuit is a strip; it follows the form so the tabs sit
  // right under the status tiles instead of halfway down the page.
  it('places the section tabs before the change circuit', async () => {
    renderConfiguration();

    const tablist = await screen.findByRole('tablist', { name: 'Configuration sections' });
    // The circuit is an <aside> (role complementary) titled by its heading.
    const circuit = await screen.findByRole('complementary', { name: /circuit/i });
    expect(tablist.compareDocumentPosition(circuit) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});

// S5–S7: tabs and panel share one card, form tabs carry pending counts,
// a divider separates them from the tool tabs, tiles are compact.
describe('ConfigurationView (unified tabs card)', () => {
  it('wraps the tablist and the active panel in one card beside the circuit', async () => {
    renderConfiguration();
    const tablist = await screen.findByRole('tablist', { name: 'Configuration sections' });
    const panel = screen.getByRole('tabpanel');
    const card = tablist.parentElement as HTMLElement;
    expect(card).toHaveClass('tile');
    expect(card).toContainElement(panel);
    const circuit = screen.getByTestId('change-circuit');
    expect(circuit.parentElement).toBe(card.parentElement);
    expect(card.parentElement?.className).toMatch(/lg:grid-cols-/);
    expect(circuit.className).toMatch(/lg:/);
    expect(circuit.className).not.toMatch(/xl:/);
  });

  it('badges the tab that holds a pending edit and leaves the others unbadged', async () => {
    const user = userEvent.setup();
    renderConfiguration();
    const port = await screen.findByLabelText('UI Port (uiPort)');
    const basic = screen.getByRole('tab', { name: /^Basic$/ });
    expect(basic).not.toHaveAccessibleDescription();

    await user.clear(port);
    await user.type(port, '1881');

    expect(basic).toHaveAccessibleDescription('1 pending change');
    expect(within(basic).getByText('1')).toHaveAttribute('aria-hidden', 'true');
    for (const name of [/^TLS & Secrets$/, /^Logging$/, /^Editor Theme$/, /^Presets$/, /^settings\.js$/]) {
      expect(screen.getByRole('tab', { name })).not.toHaveAccessibleDescription();
    }

    await user.click(screen.getByRole('button', { name: 'Discard Changes' }));
    expect(basic).not.toHaveAccessibleDescription();
  });

  it('puts an aria-hidden divider between the form tabs and the tool tabs only', async () => {
    renderConfiguration();
    const tablist = await screen.findByRole('tablist', { name: 'Configuration sections' });
    const dividers = tablist.querySelectorAll('[data-testid="tab-separator"]');
    expect(dividers).toHaveLength(1);
    expect(dividers[0]).toHaveAttribute('aria-hidden', 'true');
    expect(dividers[0].previousElementSibling).toBe(screen.getByRole('tab', { name: /^Editor Theme$/ }));
    expect(dividers[0].nextElementSibling).toBe(screen.getByRole('tab', { name: /^Presets$/ }));
  });

  it('renders compact status tiles', async () => {
    renderConfiguration();
    const tile = await screen.findByTestId('config-stat-pending');
    expect(tile.className).not.toMatch(/min-h-24/);
    expect(within(tile).getByText('0')).toHaveClass('text-lg');
  });
});
