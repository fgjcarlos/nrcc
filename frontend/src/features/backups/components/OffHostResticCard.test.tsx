import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { http, HttpResponse } from 'msw';
import { server } from '@/test/msw/server';
import { i18n } from '@/i18n';
const auth = vi.hoisted(() => ({ role: 'admin' }));
vi.mock('@/features/auth/hooks/useAuth', () => ({ useAuth: () => ({ user: { role: auth.role } }) }));
import { OffHostResticCard } from './OffHostResticCard';

const ok = <T,>(data: T) => HttpResponse.json({ success: true, data });
const config = { enabled: true, repositoryType: 's3', repository: 's3:https://s3.example/bucket', endpoint: 'https://s3.example', bucket: 'bucket', accessKeyConfigured: true, secretKeyConfigured: true, accountIdConfigured: false, applicationKeyConfigured: false, passwordConfigured: true };

function renderCard() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(<QueryClientProvider client={client}><OffHostResticCard /></QueryClientProvider>);
}

describe('OffHostResticCard', () => {
  beforeEach(() => server.resetHandlers());

  it('loads safe config/status/snapshots, never prefills secrets, and saves only entered credentials', async () => {
    let saved: Record<string, unknown> | undefined;
    server.use(
      http.get('/api/backups/restic/config', () => ok(config)),
      http.get('/api/backups/restic/status', () => ok({ enabled: true, snapshotCount: 2, repositorySizeBytes: 4096, keepDaily: 7, keepWeekly: 4, keepMonthly: 2, lastResult: 'success' })),
      http.get('/api/backups/provider/snapshots', () => ok({ provider: 'restic', snapshots: [{ id: 'abc123', time: '2026-02-03T00:00:00Z', size: 4096 }] })),
      http.put('/api/backups/restic/config', async ({ request }) => { saved = await request.json() as Record<string, unknown>; return ok(config); }),
      http.put('/api/backups/restic/retention', () => ok({ keepDaily: 0, keepWeekly: 0, keepMonthly: 0 })),
      http.post('/api/backups/restic/initialize', () => ok({ success: true, provider: 'restic' })),
      http.post('/api/backups/restic/test', () => ok({ success: true, provider: 'restic' })),
      http.post('/api/backups/provider/restore', async ({ request }) => {
        expect(await request.json()).toEqual({ id: 'abc123' });
        return ok({ provider: 'restic', id: 'abc123', destination: '', preRestoreId: 'pre1' });
      }),
    );
    renderCard();
    await screen.findByText(/abc123/);
    expect(screen.getByLabelText(i18n.t('backups:restic.password'))).toHaveValue('');
    const accessKey = screen.getByLabelText(i18n.t('backups:restic.accessKey'));
    await userEvent.setup().type(accessKey, 'new-access');
    await userEvent.setup().click(screen.getByRole('button', { name: i18n.t('backups:restic.save') }));
    await waitFor(() => expect(saved).toMatchObject({ accessKey: 'new-access' }));
    expect(saved).not.toHaveProperty('secretKey');
    expect(saved).not.toHaveProperty('password');
  });

  it('shows SFTP credential fields only for SFTP and submits only newly entered credentials', async () => {
    let saved: Record<string, unknown> | undefined;
    server.use(
      http.get('/api/backups/restic/config', () => ok({ ...config, repositoryType: 'sftp', usernameConfigured: true, backendPasswordConfigured: true, sshPrivateKeyConfigured: true, sshKnownHostsConfigured: true })),
      http.get('/api/backups/restic/status', () => ok({ enabled: true, snapshotCount: 0, repositorySizeBytes: 0, keepDaily: 0, keepWeekly: 0, keepMonthly: 0 })),
      http.get('/api/backups/provider/snapshots', () => ok({ provider: 'restic', snapshots: [] })),
      http.put('/api/backups/restic/config', async ({ request }) => { saved = await request.json() as Record<string, unknown>; return ok(config); }),
    );
    renderCard();
    const user = userEvent.setup();
    const username = await screen.findByLabelText(i18n.t('backups:restic.username'));
    expect(username).toHaveValue('');
    expect(screen.getByLabelText(i18n.t('backups:restic.backendPassword'))).toHaveValue('');
    expect(screen.getByLabelText(i18n.t('backups:restic.sshPrivateKey'))).toHaveValue('');
    expect(screen.getByLabelText(i18n.t('backups:restic.sshKnownHosts'))).toHaveValue('');
    expect(screen.getAllByText(i18n.t('backups:restic.credentialConfigured'))).toHaveLength(5);
    await user.type(username, 'backup-user');
    await user.type(screen.getByLabelText(i18n.t('backups:restic.sshPrivateKey')), 'new-private-key');
    await user.click(screen.getByRole('button', { name: i18n.t('backups:restic.save') }));
    await waitFor(() => expect(saved).toMatchObject({ username: 'backup-user', sshPrivateKey: 'new-private-key' }));
    expect(saved).not.toHaveProperty('backendPassword');
    expect(saved).not.toHaveProperty('sshKnownHosts');
    expect(screen.queryByLabelText(i18n.t('backups:restic.accessKey'))).not.toBeInTheDocument();
  });

  it('supports initializing, testing, zero retention, and confirmed snapshot restore', async () => {
    const calls: string[] = [];
    server.use(
      http.get('/api/backups/restic/config', () => ok(config)),
      http.get('/api/backups/restic/status', () => ok({ enabled: true, snapshotCount: 1, repositorySizeBytes: 1, keepDaily: 1, keepWeekly: 1, keepMonthly: 1 })),
      http.get('/api/backups/provider/snapshots', () => ok({ provider: 'restic', snapshots: [{ id: 'abc123', time: '2026-02-03T00:00:00Z', size: 1 }] })),
      http.put('/api/backups/restic/retention', async ({ request }) => { calls.push(JSON.stringify(await request.json())); return ok({ keepDaily: 0, keepWeekly: 0, keepMonthly: 0 }); }),
      http.put('/api/backups/restic/config', () => ok(config)),
      http.post('/api/backups/restic/initialize', () => { calls.push('initialize'); return ok({ success: true, provider: 'restic' }); }),
      http.post('/api/backups/restic/test', () => { calls.push('test'); return ok({ success: true, provider: 'restic' }); }),
      http.post('/api/backups/provider/restore', async ({ request }) => { calls.push(JSON.stringify(await request.json())); return ok({ provider: 'restic', id: 'abc123', destination: '', preRestoreId: 'pre1' }); }),
    );
    renderCard();
    await screen.findByText(/abc123/);
    const user = userEvent.setup();
    for (const key of ['keepDaily', 'keepWeekly', 'keepMonthly']) await user.clear(screen.getByLabelText(i18n.t(`backups:restic.${key}`)));
    await user.click(screen.getByRole('button', { name: i18n.t('backups:restic.initialize') }));
    await user.click(screen.getByRole('button', { name: i18n.t('backups:restic.test') }));
    await user.click(screen.getByRole('button', { name: i18n.t('backups:restic.saveRetention') }));
    await user.click(screen.getByRole('button', { name: i18n.t('backups:restic.restore') }));
    const confirm = await screen.findByRole('dialog');
    await user.click(within(confirm).getByRole('button', { name: i18n.t('backups:restic.confirmRestore') }));
    await waitFor(() => expect(calls).toEqual(expect.arrayContaining(['initialize', 'test', JSON.stringify({ keepDaily: 0, keepWeekly: 0, keepMonthly: 0 }), JSON.stringify({ id: 'abc123' })])));
  });

  it('does not show the card or request admin-only Restic data for a viewer', () => {
    auth.role = 'viewer';
    const requested: string[] = [];
    server.use(http.get('/api/backups/restic/config', () => { requested.push('config'); return ok(config); }));
    renderCard();
    expect(screen.queryByRole('heading', { name: i18n.t('backups:restic.title') })).not.toBeInTheDocument();
    expect(requested).toEqual([]);
    auth.role = 'admin';
  });
});
