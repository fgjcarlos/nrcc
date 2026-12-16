import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { http, HttpResponse } from 'msw';
import { toast } from 'sonner';
import { server } from '@/test/msw/server';
import { i18n } from '@/i18n';
const auth = vi.hoisted(() => ({ role: 'admin' }));
vi.mock('@/features/auth/hooks/useAuth', () => ({ useAuth: () => ({ user: { role: auth.role } }) }));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn() } }));
import { OffHostResticCard } from './OffHostResticCard';

const ok = <T,>(data: T) => HttpResponse.json({ success: true, data });
const config = { enabled: true, repositoryType: 's3', repository: 's3:https://s3.example/bucket', endpoint: 'https://s3.example', bucket: 'bucket', accessKeyConfigured: true, secretKeyConfigured: true, accountIdConfigured: false, applicationKeyConfigured: false, passwordConfigured: true };
const status = { enabled: true, snapshotCount: 2, repositorySizeBytes: 4096, keepDaily: 7, keepWeekly: 4, keepMonthly: 2, lastResult: 'success', lastRunAt: '2026-02-03T00:00:00Z' };
const tr = (key: string, options: Record<string, unknown> = {}) => i18n.t(`backups:restic.${key}`, options);

function renderCard() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(<QueryClientProvider client={client}><OffHostResticCard /></QueryClientProvider>);
}

function mockApi(overrides: { config?: object; status?: object; snapshots?: object[] } = {}) {
  server.use(
    http.get('/api/backups/restic/config', () => ok(overrides.config ?? config)),
    http.get('/api/backups/restic/status', () => ok(overrides.status ?? status)),
    http.get('/api/backups/provider/snapshots', () => ok({ provider: 'restic', snapshots: overrides.snapshots ?? [] })),
  );
}

async function openSheet(name: string) {
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name }));
  return { user, sheet: await screen.findByRole('dialog', { name: tr('title') }) };
}

describe('OffHostResticCard', () => {
  beforeEach(() => {
    server.resetHandlers();
    vi.clearAllMocks();
  });

  it('shows a summary, not the form, when Restic is configured', async () => {
    mockApi();
    renderCard();
    expect(await screen.findByTestId('restic-state')).toHaveTextContent(tr('states.on'));
    expect(screen.getByText('s3:https://s3.example/bucket')).toBeInTheDocument();
    expect(screen.getByText(tr('retentionSummary', { daily: 7, weekly: 4, monthly: 2 }))).toBeInTheDocument();
    expect(screen.queryByLabelText(tr('repository'))).not.toBeInTheDocument();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('offers set-up when no repository is configured', async () => {
    mockApi({ config: { enabled: false, accessKeyConfigured: false, secretKeyConfigured: false, accountIdConfigured: false, applicationKeyConfigured: false, passwordConfigured: false }, status: { enabled: false, snapshotCount: 0, repositorySizeBytes: 0, keepDaily: 0, keepWeekly: 0, keepMonthly: 0 } });
    renderCard();
    expect(await screen.findByTestId('restic-state')).toHaveTextContent(tr('states.notSet'));
    const { sheet } = await openSheet(tr('setUp'));
    expect(within(sheet).getByLabelText(tr('repository'))).toHaveValue('');
    expect(within(sheet).queryByRole('button', { name: tr('test') })).not.toBeInTheDocument();
  });

  it('saves only entered credentials and the changed retention, then closes with a toast', async () => {
    let saved: Record<string, unknown> | undefined;
    let retention: unknown;
    mockApi();
    server.use(
      http.put('/api/backups/restic/config', async ({ request }) => { saved = await request.json() as Record<string, unknown>; return ok(config); }),
      http.put('/api/backups/restic/retention', async ({ request }) => { retention = await request.json(); return ok(retention); }),
    );
    renderCard();
    const { user, sheet } = await openSheet(tr('configure'));
    expect(within(sheet).getByLabelText(tr('password'))).toHaveValue('');
    await user.type(within(sheet).getByLabelText(tr('accessKey')), 'new-access');
    await user.clear(within(sheet).getByLabelText(tr('keepDaily')));
    await user.click(within(sheet).getByRole('button', { name: tr('save') }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(saved).toMatchObject({ accessKey: 'new-access', enabled: true });
    expect(saved).not.toHaveProperty('secretKey');
    expect(saved).not.toHaveProperty('password');
    expect(retention).toEqual({ keepDaily: 0, keepWeekly: 4, keepMonthly: 2 });
    expect(toast.success).toHaveBeenCalledWith(tr('savedOn'));
  });

  it('keeps the sheet open and shows the server message when saving fails', async () => {
    mockApi();
    server.use(http.put('/api/backups/restic/config', () => HttpResponse.json({ success: false, error: { code: 'INVALID', message: 'invalid S3 Restic repository' } }, { status: 400 })));
    renderCard();
    const { user, sheet } = await openSheet(tr('configure'));
    await user.type(within(sheet).getByLabelText(tr('bucket')), '-2');
    await user.click(within(sheet).getByRole('button', { name: tr('save') }));
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('invalid S3 Restic repository')));
    expect(screen.getByRole('dialog', { name: tr('title') })).toBeInTheDocument();
  });

  it('asks before discarding unsaved edits', async () => {
    mockApi();
    renderCard();
    const { user, sheet } = await openSheet(tr('configure'));
    await user.type(within(sheet).getByLabelText(tr('bucket')), 'x');
    await user.click(within(sheet).getByRole('button', { name: i18n.t('common:cancel') }));
    expect(screen.getByRole('dialog', { name: tr('title') })).toBeInTheDocument();
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: i18n.t('common:unsavedChanges.keep') }));
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    await user.keyboard('{Escape}');
    const prompt = await screen.findByRole('alertdialog');
    await user.click(within(prompt).getByRole('button', { name: i18n.t('common:unsavedChanges.discard') }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('shows SFTP credential fields only for SFTP', async () => {
    mockApi({ config: { ...config, repositoryType: 'sftp', repository: 'sftp:u@h:/r', usernameConfigured: true, backendPasswordConfigured: true, sshPrivateKeyConfigured: true, sshKnownHostsConfigured: true } });
    renderCard();
    const { sheet } = await openSheet(tr('configure'));
    expect(within(sheet).getByLabelText(tr('sshPrivateKey'))).toHaveValue('');
    expect(within(sheet).getAllByText(tr('credentialConfigured'))).toHaveLength(5);
    expect(within(sheet).queryByLabelText(tr('accessKey'))).not.toBeInTheDocument();
  });

  it('tests the saved repository and reports the result', async () => {
    mockApi();
    server.use(
      http.post('/api/backups/restic/test', () => HttpResponse.json({ success: false, error: { code: 'RESTIC_TEST_FAILED', message: 'Restic repository connection failed' } }, { status: 502 })),
      http.post('/api/backups/restic/initialize', () => ok({ success: true, provider: 'restic' })),
    );
    renderCard();
    const { user, sheet } = await openSheet(tr('configure'));
    await user.click(within(sheet).getByRole('button', { name: tr('test') }));
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('Restic repository connection failed')));
    await user.click(within(sheet).getByRole('button', { name: tr('initialize') }));
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith(tr('initialized')));
  });

  it('restores a snapshot after confirmation', async () => {
    let restored: unknown;
    mockApi({ snapshots: [{ id: 'abc123', time: '2026-02-03T00:00:00Z', size: 1 }] });
    server.use(http.post('/api/backups/provider/restore', async ({ request }) => { restored = await request.json(); return ok({ provider: 'restic', id: 'abc123', destination: '', preRestoreId: 'pre1' }); }));
    renderCard();
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: tr('restoreSnapshot', { id: 'abc123' }) }));
    const confirm = await screen.findByRole('dialog', { name: tr('confirmRestoreTitle') });
    await user.click(within(confirm).getByRole('button', { name: tr('confirmRestore') }));
    await waitFor(() => expect(restored).toEqual({ id: 'abc123' }));
    expect(toast.success).toHaveBeenCalledWith(tr('restored'));
  });

  it('does not show the card or request admin-only Restic data for a viewer', () => {
    auth.role = 'viewer';
    const requested: string[] = [];
    server.use(http.get('/api/backups/restic/config', () => { requested.push('config'); return ok(config); }));
    renderCard();
    expect(screen.queryByRole('heading', { name: tr('title') })).not.toBeInTheDocument();
    expect(requested).toEqual([]);
    auth.role = 'admin';
  });
});
