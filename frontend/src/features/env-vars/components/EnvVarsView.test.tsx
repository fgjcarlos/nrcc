import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { EffectiveEnvVar } from '@/features/env-vars/services';
import { EnvVarsView } from './EnvVarsView';

const { importFromNodeRed, adopt, apply, dataState, authState } = vi.hoisted(() => ({
  importFromNodeRed: vi.fn(),
  adopt: vi.fn(),
  apply: vi.fn(),
  dataState: {
    isLoading: false,
    isError: false,
    envVars: [] as EffectiveEnvVar[],
    unmanaged: [] as string[],
    pendingRestart: false,
  },
  authState: { role: 'admin' },
}));

vi.mock('@/features/env-vars/services', () => ({
  envService: { importFromNodeRed },
}));

vi.mock('@/features/env-vars/hooks', () => ({
  useEnvVarsData: () => ({ ...dataState, refetchEnvVars: vi.fn() }),
  useEnvVarsActions: () => ({
    createMutation: { mutate: vi.fn(), isPending: false },
    deleteMutation: { mutate: vi.fn(), isPending: false },
    adoptMutation: { mutate: adopt, isPending: false },
    applyMutation: { mutate: apply, isPending: false },
  }),
}));

vi.mock('@/features/auth/hooks', () => ({
  useAuth: () => ({ user: { role: authState.role } }),
}));

// The .env editor fetches through React Query; the tab switch only needs its panel.
vi.mock('./DotenvEditor', () => ({ DotenvEditor: () => <p>dotenv editor</p> }));

vi.mock('sonner', () => ({ toast: { error: vi.fn() } }));

const row = (over: Partial<EffectiveEnvVar>): EffectiveEnvVar => ({
  key: 'API_URL',
  value: 'https://x',
  type: 'string',
  description: '',
  encrypted: false,
  source: 'nrcc',
  managed: true,
  shadows: [],
  ...over,
});

describe('EnvVarsView', () => {
  beforeEach(() => {
    importFromNodeRed.mockReset();
    adopt.mockReset();
    apply.mockReset();
    Object.assign(dataState, { isLoading: false, isError: false, envVars: [], unmanaged: [], pendingRestart: false });
    authState.role = 'admin';
  });

  it('switches between the configured table and the .env file through a labelled tablist', async () => {
    const user = userEvent.setup();
    render(<EnvVarsView />);

    const tablist = screen.getByRole('tablist', { name: 'Environment variable views' });
    const [configured, dotenv] = within(tablist).getAllByRole('tab');
    expect(configured).toHaveAccessibleName('Configured');
    expect(configured).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('tabpanel', { name: 'Configured' })).toHaveTextContent('No environment variables configured');

    configured.focus();
    await user.keyboard('{ArrowRight}');
    expect(dotenv).toHaveFocus();
    expect(dotenv).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('tabpanel', { name: '.env file (advanced)' })).toHaveTextContent('dotenv editor');
  });

  it('opens on the heading and a one-line intro, without a kicker', async () => {
    render(<EnvVarsView />);

    const heading = screen.getByRole('heading', { level: 1, name: 'Environment variables' });
    expect(heading.previousElementSibling).toBeNull();
    expect(screen.queryByText('Secrets')).toBeNull();
    expect(screen.getByText('Every variable Node-RED receives, with its source and what it overrides. Changes are staged until you apply them.')).toBeInTheDocument();
  });

  it('ranks the empty state directly under the page heading (no skipped level)', async () => {
    render(<EnvVarsView />);

    expect(screen.getByRole('heading', { level: 2, name: 'No environment variables configured' })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { level: 3 })).toBeNull();
  });

  it('announces loading through the shared status instead of a table row', async () => {
    dataState.isLoading = true;
    render(<EnvVarsView />);

    const panel = screen.getByRole('tabpanel', { name: 'Configured' });
    expect(within(panel).getByRole('status')).toHaveTextContent('Loading...');
    expect(within(panel).queryByRole('table')).toBeNull();
  });

  it('does not import or mutate on mount', async () => {
    render(<EnvVarsView />);

    await Promise.resolve();
    expect(importFromNodeRed).not.toHaveBeenCalled();
    expect(adopt).not.toHaveBeenCalled();
    expect(apply).not.toHaveBeenCalled();
  });

  it('renders an empty list as an empty state, never as an error', () => {
    render(<EnvVarsView />);

    const panel = screen.getByRole('tabpanel', { name: 'Configured' });
    expect(within(panel).getByRole('heading', { level: 2, name: 'No environment variables configured' })).toBeInTheDocument();
    expect(within(panel).queryByRole('alert')).toBeNull();
    expect(screen.queryByText('Could not load environment variables')).toBeNull();
  });

  it('shows source chips and what each variable overrides', () => {
    dataState.envVars = [
      row({
        key: 'API_URL',
        value: 'https://x',
        source: 'dotenv',
        shadows: [{ source: 'nrcc', value: 'https://y', encrypted: false }, { source: 'container', value: '********', encrypted: false }],
      }),
      row({ key: 'FROM_NODE_RED', value: 'yes', source: 'node-red', managed: false }),
    ];
    render(<EnvVarsView />);

    const apiRow = screen.getByRole('row', { name: /API_URL/ });
    expect(within(apiRow).getByRole('status', { name: 'dotenv' })).toBeInTheDocument();
    expect(apiRow).toHaveTextContent('NRCC: https://y');
    expect(apiRow).toHaveTextContent('Container: ********');
    const nodeRedRow = screen.getByRole('row', { name: /FROM_NODE_RED/ });
    expect(within(nodeRedRow).getByRole('status', { name: 'Node-RED' })).toBeInTheDocument();
  });

  it('offers edit and delete only for managed variables', () => {
    dataState.envVars = [row({ key: 'MANAGED' }), row({ key: 'DRIFT', source: 'node-red', managed: false })];
    render(<EnvVarsView />);

    expect(screen.getByRole('button', { name: 'Edit MANAGED' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Delete MANAGED' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Edit DRIFT' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Delete DRIFT' })).toBeNull();
  });

  it('shows the drift banner and adopts with one click', async () => {
    dataState.unmanaged = ['FOO', 'BAR'];
    render(<EnvVarsView />);

    const banner = screen.getByTestId('env-drift-banner');
    expect(banner).toHaveTextContent('2 variables in Node-RED are not managed by NRCC');
    await userEvent.click(within(banner).getByRole('button', { name: 'Adopt' }));
    expect(adopt).toHaveBeenCalledTimes(1);
    expect(importFromNodeRed).not.toHaveBeenCalled();
  });

  it('shows no drift banner when nothing is unmanaged', () => {
    render(<EnvVarsView />);

    expect(screen.queryByTestId('env-drift-banner')).toBeNull();
    expect(screen.queryByTestId('env-pending-banner')).toBeNull();
  });

  it('shows the pending-restart banner and applies with one click', async () => {
    dataState.pendingRestart = true;
    render(<EnvVarsView />);

    const banner = screen.getByTestId('env-pending-banner');
    expect(banner).toHaveTextContent('Pending restart');
    await userEvent.click(within(banner).getByRole('button', { name: 'Apply' }));
    expect(apply).toHaveBeenCalledTimes(1);
  });

  it('gives viewers the pending indicator without any mutating control', () => {
    authState.role = 'viewer';
    dataState.pendingRestart = true;
    dataState.unmanaged = ['FOO'];
    dataState.envVars = [row({ key: 'MANAGED' })];
    render(<EnvVarsView />);

    expect(screen.getByTestId('env-pending-banner')).toHaveTextContent('Pending restart');
    expect(screen.queryByTestId('env-drift-banner')).toBeNull();
    for (const name of ['Apply', 'Adopt', 'Edit MANAGED', 'Delete MANAGED', 'Add', 'Bulk import']) {
      expect(screen.queryByRole('button', { name })).toBeNull();
    }
  });
});
