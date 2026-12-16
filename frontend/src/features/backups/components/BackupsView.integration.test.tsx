import { describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { http, HttpResponse } from 'msw';
import { i18n } from '@/i18n';
import { server } from '@/test/msw/server';
import { backupConfig } from '@/test/msw/fixtures';
import type { BackupConfig } from '@/features/backups/services';
import { BackupsView } from './BackupsView';

// Real view, real hooks and services; only the network is mocked (MSW).
const ok = <T,>(data: T) => HttpResponse.json({ success: true, data, timestamp: new Date(0).toISOString() });

/** Serves GET/POST /api/backups/config from a mutable server-side record. */
function serveConfig(initial: BackupConfig) {
  const state = { config: initial, gets: 0 };
  server.use(
    http.get('/api/backups/config', () => {
      state.gets += 1;
      return ok(state.config);
    }),
    http.post('/api/backups/config', async ({ request }) => {
      const body = (await request.json()) as BackupConfig;
      // The backend clears customSchedule for preset schedules (internal/service/backup.go normalizeBackupConfig).
      state.config = { ...body, customSchedule: body.schedule === 'custom' ? body.customSchedule : '' };
      return ok(state.config);
    }),
  );
  return state;
}

function renderView() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={queryClient}>
      <BackupsView />
    </QueryClientProvider>,
  );
  return queryClient;
}

const saved: BackupConfig = { ...backupConfig, schedule: 'weekly', enabled: true, retentionManual: 7, retentionAuto: 14, retentionPreRestore: 3 };
const tb = (key: string, options: Record<string, unknown> = {}) => i18n.t(`backups:${key}`, options);

async function openSheet() {
  const user = userEvent.setup();
  const section = await screen.findByTestId('backup-schedule');
  await waitFor(() => expect(within(section).getByRole('button', { name: tb('automatic.edit') })).toBeEnabled());
  await user.click(within(section).getByRole('button', { name: tb('automatic.edit') }));
  const sheet = await screen.findByRole('dialog', { name: tb('automatic.title') });
  return { user, sheet };
}

describe('BackupsView schedule and retention', () => {
  it('summarises the saved frequency and retention without showing the form', async () => {
    serveConfig(saved);
    renderView();

    await waitFor(() => expect(screen.getByTestId('backup-frequency')).toHaveTextContent(tb('scheduler.presets.weekly')));
    expect(screen.getByTestId('backup-retention')).toHaveTextContent(tb('automatic.retentionSummary', { manual: 7, auto: 14, preRestore: 3 }));
    expect(screen.queryByLabelText(tb('scheduler.frequency'))).not.toBeInTheDocument();
  });

  it('edits in the sheet: a background refetch does not overwrite the draft', async () => {
    const state = serveConfig(saved);
    const queryClient = renderView();
    const { user, sheet } = await openSheet();
    expect(within(sheet).getByLabelText(tb('retention.manual'))).toHaveValue(7);

    await user.selectOptions(within(sheet).getByLabelText(tb('scheduler.frequency')), 'hourly');
    state.config = { ...saved, schedule: 'daily', retentionManual: 9 };
    await queryClient.refetchQueries({ queryKey: ['backups-config'] });

    expect(within(sheet).getByLabelText(tb('scheduler.frequency'))).toHaveValue('hourly');
    expect(within(sheet).getByLabelText(tb('retention.manual'))).toHaveValue(7);
  });

  it('saves schedule and retention together, closes the sheet and shows the new summary', async () => {
    const state = serveConfig(saved);
    renderView();
    const { user, sheet } = await openSheet();

    await user.selectOptions(within(sheet).getByLabelText(tb('scheduler.frequency')), 'hourly');
    const auto = within(sheet).getByLabelText(tb('retention.auto'));
    await user.clear(auto);
    await user.type(auto, '21');
    await user.click(within(sheet).getByRole('button', { name: tb('automatic.save') }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(state.config).toMatchObject({ schedule: 'hourly', retentionAuto: 21, retentionManual: 7 });
    await waitFor(() => expect(screen.getByTestId('backup-frequency')).toHaveTextContent(tb('scheduler.presets.hourly')));
  });

  it('lets a retention field be cleared and retyped, and blocks an invalid value', async () => {
    serveConfig(saved);
    renderView();
    const { user, sheet } = await openSheet();
    const manual = within(sheet).getByLabelText(tb('retention.manual'));
    await user.clear(manual);
    expect(within(sheet).getByText(tb('automatic.retentionInvalid'))).toBeInTheDocument();
    expect(within(sheet).getByRole('button', { name: tb('automatic.save') })).toBeDisabled();
    await user.type(manual, '45');
    expect(manual).toHaveValue(45);
    expect(within(sheet).getByRole('button', { name: tb('automatic.save') })).toBeEnabled();
  });

  it('keeps the sheet open when the save fails', async () => {
    serveConfig(saved);
    server.use(http.post('/api/backups/config', () => HttpResponse.json({ success: false, error: { code: 'INVALID', message: 'bad schedule' } }, { status: 400 })));
    renderView();
    const { user, sheet } = await openSheet();
    await user.selectOptions(within(sheet).getByLabelText(tb('scheduler.frequency')), 'daily');
    await user.click(within(sheet).getByRole('button', { name: tb('automatic.save') }));
    await waitFor(() => expect(within(sheet).getByRole('button', { name: tb('automatic.save') })).toBeEnabled());
    expect(screen.getByRole('dialog', { name: tb('automatic.title') })).toBeInTheDocument();
  });
});

describe('BackupsView backup rows', () => {
  it('shows the size the API reports for each backup', async () => {
    renderView();

    const name = await screen.findByRole('button', { name: 'Manual smoke backup' });
    const row = name.closest('tr');
    expect(row).not.toBeNull();
    expect(within(row as HTMLElement).getByText('4 KB')).toBeInTheDocument();
  });
});
