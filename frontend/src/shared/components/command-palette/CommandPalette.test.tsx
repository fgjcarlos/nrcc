import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { CommandPalette } from './CommandPalette';
import { MODAL_LAYER_Z_INDEX } from '@/shared/hooks/useModalKeyboard';
import { Dialog, DialogBody } from '@/shared/components/ui/Dialog';
import { dashboardService } from '@/features/dashboard/services';
import { backupService } from '@/features/backups/services';

vi.mock('@/features/dashboard/services', () => ({
  dashboardService: {
    restartNodeRed: vi.fn(),
    startNodeRed: vi.fn(),
    stopNodeRed: vi.fn(),
    getHostStatus: vi.fn(),
  },
}));

vi.mock('@/features/backups/services', () => ({
  backupService: {
    create: vi.fn(),
  },
}));

const authState = vi.hoisted(() => ({
  user: { id: 'u1', username: 'admin', role: 'admin', createdAt: '2024-01-01T00:00:00Z' },
}));

vi.mock('@/features/auth/hooks/useAuth', () => ({
  useAuth: () => ({
    user: authState.user,
    isAuthenticated: true,
    isInitialized: true,
    isLoading: false,
  }),
}));

const toastSpy = vi.hoisted(() => vi.fn());
vi.mock('sonner', () => ({
  toast: Object.assign(toastSpy, {
    success: toastSpy,
    error: toastSpy,
  }),
}));

function LocationProbe() {
  const location = useLocation();
  return <div data-testid="location">{location.pathname}</div>;
}

function renderPalette(initialPath = '/overview') {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });

  return render(
    <MemoryRouter initialEntries={[initialPath]}>
      <QueryClientProvider client={queryClient}>
        <CommandPalette />
        <Routes>
          <Route path="*" element={<LocationProbe />} />
        </Routes>
      </QueryClientProvider>
    </MemoryRouter>,
  );
}

describe('CommandPalette', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    authState.user = { id: 'u1', username: 'admin', role: 'admin', createdAt: '2024-01-01T00:00:00Z' };
    vi.mocked(dashboardService.restartNodeRed).mockResolvedValue({} as Awaited<ReturnType<typeof dashboardService.restartNodeRed>>);
    vi.mocked(dashboardService.startNodeRed).mockResolvedValue({} as Awaited<ReturnType<typeof dashboardService.startNodeRed>>);
    vi.mocked(dashboardService.stopNodeRed).mockResolvedValue({} as Awaited<ReturnType<typeof dashboardService.stopNodeRed>>);
    vi.mocked(dashboardService.getHostStatus).mockResolvedValue({
      data: { data: { nodeRed: { editor: { port: 3480, listenPort: 1880, portManaged: true, https: true, path: '/admin' } } } },
    } as Awaited<ReturnType<typeof dashboardService.getHostStatus>>);
    vi.mocked(backupService.create).mockResolvedValue({
      id: 'backup-1',
      name: 'manual',
      type: 'manual',
      createdAt: '2024-01-01T00:00:00Z',
      triggeredBy: 'test',
      fileCount: 1,
      totalSize: 100,
    });
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    vi.spyOn(window, 'open').mockImplementation(() => null);
  });

  it('opens with Ctrl+K and filters searchable commands', async () => {
    renderPalette();
    const user = userEvent.setup();

    await user.keyboard('{Control>}k{/Control}');

    expect(screen.getByRole('dialog', { name: /command palette/i })).toBeInTheDocument();
    const search = screen.getByRole('combobox', { name: /search commands/i });
    await waitFor(() => expect(search).toHaveFocus());

    await user.type(search, 'configuration');

    expect(screen.getByRole('option', { name: /go to configuration/i })).toBeInTheDocument();
    expect(screen.queryByRole('option', { name: /go to overview/i })).not.toBeInTheDocument();
  });

  it('does not offer navigation to removed legacy pages', async () => {
    renderPalette();
    const user = userEvent.setup();

    await user.keyboard('{Control>}k{/Control}');

    expect(screen.queryByRole('option', { name: 'Open Logs' })).not.toBeInTheDocument();
    expect(screen.queryByRole('option', { name: 'Go to Docker' })).not.toBeInTheDocument();
    expect(screen.queryByRole('option', { name: 'Go to Flows' })).not.toBeInTheDocument();
    expect(screen.queryByRole('option', { name: 'Go to Files' })).not.toBeInTheDocument();
  });

  it('opens the editor at the address the server reports', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    const user = userEvent.setup();
    renderPalette();
    await waitFor(() => expect(dashboardService.getHostStatus).toHaveBeenCalled());

    await user.keyboard('{Control>}k{/Control}');
    await user.type(await screen.findByRole('combobox'), 'editor external');
    await user.keyboard('{Enter}');

    await waitFor(() => expect(open).toHaveBeenCalledWith(`https://${window.location.hostname}:3480/admin`, '_blank', 'noopener,noreferrer'));
    open.mockRestore();
  });

  it('executes route navigation from the keyboard', async () => {
    renderPalette('/overview');
    const user = userEvent.setup();

    await user.keyboard('{Control>}k{/Control}');
    await user.type(screen.getByRole('combobox', { name: /search commands/i }), 'recovery');
    await user.keyboard('{Enter}');

    await waitFor(() => expect(screen.getByTestId('location')).toHaveTextContent('/backups'));
    expect(screen.queryByRole('dialog', { name: /command palette/i })).not.toBeInTheDocument();
  });


  it('offers separate update and library maintenance routes to admins', async () => {
    renderPalette();
    const user = userEvent.setup();

    await user.keyboard('{Control>}k{/Control}');
    await user.type(screen.getByRole('combobox', { name: /search commands/i }), 'updates');
    await user.keyboard('{Enter}');

    await waitFor(() => expect(screen.getByTestId('location')).toHaveTextContent('/node-red/updates'));

    await user.keyboard('{Control>}k{/Control}');
    await user.type(screen.getByRole('combobox', { name: /search commands/i }), 'libraries');
    await user.keyboard('{Enter}');

    await waitFor(() => expect(screen.getByTestId('location')).toHaveTextContent('/node-red/libraries'));
  });

  it('confirms and runs protected service commands for admins', async () => {
    renderPalette();
    const user = userEvent.setup();

    await user.keyboard('{Control>}k{/Control}');
    await user.type(screen.getByRole('combobox', { name: /search commands/i }), 'backup now');
    await user.keyboard('{Enter}');

    await waitFor(() => expect(window.confirm).toHaveBeenCalledWith('Create a manual backup now?'));
    await waitFor(() => expect(backupService.create).toHaveBeenCalledWith('manual'));
    expect(toastSpy).toHaveBeenCalledWith('Command executed', expect.objectContaining({ description: 'Backup Now' }));
  });

  it('hides admin-only service and maintenance commands from viewers', async () => {
    authState.user = { id: 'u2', username: 'viewer', role: 'viewer', createdAt: '2024-01-01T00:00:00Z' };
    renderPalette();
    const user = userEvent.setup();

    await user.keyboard('{Control>}k{/Control}');
    await user.type(screen.getByRole('combobox', { name: /search commands/i }), 'restart');

    expect(screen.queryByRole('option', { name: /restart node-red/i })).not.toBeInTheDocument();
    expect(screen.getByText(/no matching commands/i)).toBeInTheDocument();

    await user.clear(screen.getByRole('combobox', { name: /search commands/i }));
    await user.type(screen.getByRole('combobox', { name: /search commands/i }), 'libraries');

    expect(screen.queryByRole('option', { name: /go to libraries/i })).not.toBeInTheDocument();
    expect(screen.getByText(/no matching commands/i)).toBeInTheDocument();
  });

  it('does not open on Ctrl+K while another modal is already open', async () => {
    const onClose = vi.fn();
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <MemoryRouter initialEntries={['/overview']}>
        <QueryClientProvider client={queryClient}>
          <CommandPalette />
          <Dialog open title="Restart Node-RED" onClose={onClose}>
            <DialogBody>Restarting interrupts every flow.</DialogBody>
          </Dialog>
        </QueryClientProvider>
      </MemoryRouter>,
    );
    const user = userEvent.setup();

    await user.keyboard('{Control>}k{/Control}');

    // The palette sits under the dialog (z-70 vs z-100) but would register as
    // the top-most layer, so one Escape would dismiss the invisible palette and
    // leave the dialog the user can see needing a second press.
    expect(screen.queryByRole('dialog', { name: /command palette/i })).not.toBeInTheDocument();

    // The visible dialog keeps its single-Escape dismissal.
    await user.keyboard('{Escape}');
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('ignores Ctrl+K while a dialog is open above the palette', async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const tree = (dialogOpen: boolean) => (
      <MemoryRouter initialEntries={['/overview']}>
        <QueryClientProvider client={queryClient}>
          <CommandPalette />
          <Dialog open={dialogOpen} title="Restart Node-RED" onClose={vi.fn()}>
            <DialogBody>
              <button type="button">Confirm</button>
            </DialogBody>
          </Dialog>
        </QueryClientProvider>
      </MemoryRouter>
    );
    const { rerender } = render(tree(false));
    const user = userEvent.setup();

    await user.keyboard('{Control>}k{/Control}');
    expect(screen.getByRole('dialog', { name: /command palette/i })).toBeInTheDocument();
    rerender(tree(true));
    const confirm = screen.getByRole('button', { name: 'Confirm' });
    await waitFor(() => expect(confirm).toHaveFocus());

    // Closing the hidden palette would restore focus out of the
    // visible dialog, so Ctrl+K is ignored while a higher layer is open.
    await user.keyboard('{Control>}k{/Control}');

    expect(screen.getByRole('dialog', { name: /command palette/i })).toBeInTheDocument();
    expect(confirm).toHaveFocus();
  });

  it('renders its overlay at MODAL_LAYER_Z_INDEX.palette', async () => {
    renderPalette();
    const user = userEvent.setup();

    await user.keyboard('{Control>}k{/Control}');

    const overlay = screen.getByRole('dialog', { name: /command palette/i }).parentElement;
    expect(overlay).toHaveStyle({ zIndex: String(MODAL_LAYER_Z_INDEX.palette) });
  });

  it('scrolls the selected command into view as the keyboard selection moves', async () => {
    const original = Element.prototype.scrollIntoView;
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    try {
      renderPalette();
      const user = userEvent.setup();

      await user.keyboard('{Control>}k{/Control}');
      const search = screen.getByRole('combobox', { name: /search commands/i });
      await waitFor(() => expect(search).toHaveFocus());

      await user.keyboard('{ArrowDown}');
      await user.keyboard('{ArrowDown}');

      const options = screen.getAllByRole('option');
      const selected = options.filter((option) => option.getAttribute('aria-selected') === 'true');
      expect(selected).toHaveLength(1);
      expect(scrollIntoView).toHaveBeenCalled();
      const contexts = scrollIntoView.mock.contexts;
      expect(contexts[contexts.length - 1]).toBe(selected[0]);
      expect(scrollIntoView).toHaveBeenLastCalledWith({ block: 'nearest' });

      // Hovering another row is the other path that moves the selection.
      await user.hover(options[0]);
      await waitFor(() => {
        const hovered = scrollIntoView.mock.contexts;
        expect(hovered[hovered.length - 1]).toBe(screen.getAllByRole('option')[0]);
      });
    } finally {
      Element.prototype.scrollIntoView = original;
    }
  });
});
