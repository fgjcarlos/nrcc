import { render, screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { libraryService } from '@/features/libraries/services';
import type { LibraryUpdate } from '@/features/libraries/types';
import { LibraryUpdatesSection } from './LibraryUpdatesSection';

const auth = vi.hoisted(() => ({ role: 'admin' }));
vi.mock('@/features/auth/hooks/useAuth', () => ({ useAuth: () => ({ user: { role: auth.role } }) }));
vi.mock('@/features/libraries/services', () => ({
  libraryService: { getUpdates: vi.fn(), getChangelog: vi.fn(), updateLibrary: vi.fn() },
}));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), warning: vi.fn() } }));

const modbus: LibraryUpdate = { name: 'node-red-contrib-modbus', installed: '5.40.0', latest: '5.43.0', updateAvailable: true };
const current: LibraryUpdate = { name: 'node-red-node-email', installed: '3.0.0', latest: '3.0.0', updateAvailable: false };

function renderSection() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <LibraryUpdatesSection />
    </QueryClientProvider>,
  );
}

describe('LibraryUpdatesSection', () => {
  beforeEach(() => {
    auth.role = 'admin';
    vi.mocked(libraryService.getUpdates).mockResolvedValue([modbus, current]);
    vi.mocked(libraryService.getChangelog).mockResolvedValue({
      name: modbus.name,
      installed: '5.40.0',
      latest: '5.43.0',
      changelogUrl: 'https://github.com/acme/modbus/releases',
      notes: [
        { version: '5.43.0', url: 'https://github.com/acme/modbus/releases/tag/v5.43.0', body: '## Fixes\n* Reconnect after timeout', truncated: true },
        { version: '5.41.0', url: 'u/541' },
      ],
    });
    vi.mocked(libraryService.updateLibrary).mockResolvedValue({ name: modbus.name, version: '5.43.0' });
  });

  it('lists only packages with a newer release', async () => {
    renderSection();
    expect(await screen.findByRole('heading', { name: '1 update available' })).toBeInTheDocument();
    expect(screen.getAllByTestId('library-update')).toHaveLength(1);
    expect(screen.getByText('5.40.0 → 5.43.0')).toBeInTheDocument();
    expect(screen.queryByText('node-red-node-email')).not.toBeInTheDocument();
  });

  it('renders nothing when every package is current', async () => {
    vi.mocked(libraryService.getUpdates).mockResolvedValue([current]);
    const { container } = renderSection();
    await waitFor(() => expect(libraryService.getUpdates).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });

  it('shows the release notes on demand as text', async () => {
    renderSection();
    const toggle = await screen.findByRole('button', { name: "What's new" });
    expect(libraryService.getChangelog).not.toHaveBeenCalled();
    await userEvent.click(toggle);
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    expect(await screen.findByText('Reconnect after timeout')).toBeInTheDocument();
    expect(screen.getByText('Fixes')).toBeInTheDocument();
    expect(screen.getByText('No description for this release.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Read the full notes' })).toHaveAttribute('href', 'https://github.com/acme/modbus/releases/tag/v5.43.0');
    expect(screen.getByRole('link', { name: 'Full changelog' })).toHaveAttribute('href', 'https://github.com/acme/modbus/releases');
  });

  it('lets an admin update a package', async () => {
    renderSection();
    await userEvent.click(await screen.findByRole('button', { name: 'Update node-red-contrib-modbus to 5.43.0' }));
    await waitFor(() => expect(libraryService.updateLibrary).toHaveBeenCalledWith('node-red-contrib-modbus', expect.anything()));
  });

  it('hides the update button from viewers', async () => {
    auth.role = 'viewer';
    renderSection();
    await screen.findByRole('heading', { name: '1 update available' });
    expect(screen.queryByRole('button', { name: /Update node-red-contrib-modbus/ })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: "What's new" })).toBeInTheDocument();
  });
});
