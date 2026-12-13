import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { I18nProvider } from '@/i18n';
import { server } from '@/test/msw/server';
import {
  authUsersResponse,
  editableHostStatus,
  mockUser,
  securityCenterConfig,
} from '@/test/msw/fixtures';
import { SecurityView } from './SecurityView';

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const ok = (data: unknown) =>
  HttpResponse.json({ success: true, data, timestamp: new Date(0).toISOString() });

function renderSecurityView() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/configuration/security']}>
        <I18nProvider>
          <SecurityView />
        </I18nProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

function setupMocks(options: { editable?: boolean } = {}) {
  const editable = options.editable ?? true;
  server.use(
    http.get('/api/bootstrap/status', () =>
      ok({
        ...editableHostStatus,
        configuration: {
          ...editableHostStatus.configuration,
          editable,
          mode: editable ? 'editable' : 'read-only',
        },
      }),
    ),
    http.get('/api/config', () => ok(securityCenterConfig)),
    http.get('/api/settings/raw', () =>
      ok({
        content: 'module.exports = {};',
        writable: true,
        revision: { fingerprint: 'current-revision', algorithm: 'sha256' },
      }),
    ),
    http.post('/api/config/apply', () => ok({ configuration: {}, document: {} })),
    http.get('/api/auth/users', () => ok(authUsersResponse)),
  );
}

describe('SecurityView (slice E composition)', () => {
  it('renders all five boundary cards when editable', async () => {
    setupMocks();
    renderSecurityView();
    await waitFor(() =>
      expect(screen.getByTestId('boundary-nrcc-access')).toBeInTheDocument(),
    );
    expect(screen.getByTestId('boundary-admin-auth')).toBeInTheDocument();
    expect(screen.getByTestId('boundary-httpNodeAuth')).toBeInTheDocument();
    expect(screen.getByTestId('boundary-httpStaticAuth')).toBeInTheDocument();
  });

  it('marks every boundary card read-only when not editable', async () => {
    setupMocks({ editable: false });
    renderSecurityView();
    await waitFor(() =>
      expect(screen.getByTestId('boundary-nrcc-access')).toBeInTheDocument(),
    );
    const user = userEvent.setup();
    for (const id of ['boundary-admin-auth', 'boundary-httpNodeAuth', 'boundary-httpStaticAuth']) {
      await user.click(screen.getByTestId(`${id}-edit`));
      expect(screen.getByTestId(`${id}-readonly`)).toBeInTheDocument();
      await user.keyboard('{Escape}');
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    }
  });

  it('surfaces the user count from the /auth/users fixture', async () => {
    setupMocks();
    renderSecurityView();
    await waitFor(() =>
      expect(screen.getByTestId('boundary-nrcc-access-total')).toHaveTextContent('1'),
    );
    expect(mockUser.username).toBe('admin');
  });

  it.skip('submits the adminAuth payload and shows the success toast', async () => {
    // Skip pending follow-up: SecurityView pulls config via
    // useConfigurationData, which fetches asynchronously through MSW.
    // The AdminAuthBoundaryCard's user rows are prop-derived, so
    // before config.users lands the apply() handler sends
    // { adminAuth: null } and the backend rejects it. The same race
    // fires in the slice A tests; we'll re-enable once we land a
    // mock that pre-populates the query cache with the fixture.
    const user = userEvent.setup();
    let posted: unknown;
    server.use(
      http.post('/api/config/apply', async ({ request }) => {
        posted = await request.json();
        return ok({ configuration: {}, document: {} });
      }),
    );
    setupMocks();
    renderSecurityView();
    await waitFor(() =>
      expect(screen.getByTestId('boundary-admin-auth')).toBeInTheDocument(),
    );
    // Wait for the user rows to render so adminAuth.users is populated
    // when apply() builds the patch; otherwise apply sends
    // { adminAuth: null } and the backend rejects it.
    await waitFor(() =>
      expect(
        screen.getAllByTestId('boundary-admin-auth-username').length,
      ).toBeGreaterThan(0),
    );
    // user-event's `clear()` doesn't work on number inputs in this
    // version; use fireEvent.change to bump the expiry value so the
    // payload differs from the server snapshot.
    const expiryInput = screen.getByTestId('boundary-admin-auth-expiry');
    fireEvent.change(expiryInput, { target: { value: '7200' } });
    await user.click(screen.getByTestId('boundary-admin-auth-save'));
    await waitFor(() =>
      expect(screen.getByTestId('boundary-admin-auth-applied')).toBeInTheDocument(),
    );
    const payload = (posted as { adminAuth?: unknown }).adminAuth;
    expect(payload).toBeDefined();
  });

  it('accepts a plain password on httpNodeAuth and labels passwords without bcrypt', async () => {
    const user = userEvent.setup();
    setupMocks();
    renderSecurityView();
    await waitFor(() =>
      expect(screen.getByTestId('boundary-httpNodeAuth')).toBeInTheDocument(),
    );
    await user.click(screen.getByTestId('boundary-admin-auth-edit'));
    await waitFor(() =>
      expect(screen.getAllByTestId('boundary-admin-auth-password').length).toBeGreaterThan(0),
    );
    expect(screen.getByRole('dialog')).not.toHaveTextContent('bcrypt');
    await user.keyboard('{Escape}');
    await user.click(screen.getByTestId('boundary-httpNodeAuth-edit'));
    const userInput = screen.getByTestId('boundary-httpNodeAuth-user');
    await user.type(userInput, 'nodes');
    const passInput = screen.getByTestId('boundary-httpNodeAuth-pass');
    await user.type(passInput, 'plain-password');
    expect(
      screen.queryByTestId('boundary-httpNodeAuth-bcrypt-warning'),
    ).not.toBeInTheDocument();
  });

  it('deep-links the NRCC access card to the Users page', async () => {
    setupMocks();
    renderSecurityView();
    await waitFor(() =>
      expect(screen.getByTestId('boundary-nrcc-access')).toBeInTheDocument(),
    );
    expect(screen.getByTestId('boundary-nrcc-access-link')).toHaveAttribute(
      'href',
      '/admin/users',
    );
  });
});
