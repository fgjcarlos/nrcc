import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { localLibraryService } from '@/features/libraries/services';
import { LocalLibrariesSection } from './LocalLibrariesSection';

const auth = vi.hoisted(() => ({ role: 'admin' }));
vi.mock('@/features/auth/hooks/useAuth', () => ({ useAuth: () => ({ user: { role: auth.role } }) }));
vi.mock('@/features/libraries/services', () => ({
  localLibraryService: { list: vi.fn(), register: vi.fn(), remove: vi.fn() },
  libraryService: {},
}));

const library = { alias: 'sensorKit', entryPoint: 'src/index.js', size: 1536, updatedAt: '2025-03-08T12:00:00Z', packageName: 'sensor-kit' };

function renderSection() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(<QueryClientProvider client={client}><LocalLibrariesSection /></QueryClientProvider>);
}

describe('LocalLibrariesSection', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    auth.role = 'admin';
    vi.mocked(localLibraryService.list).mockResolvedValue([library]);
    vi.mocked(localLibraryService.register).mockResolvedValue(library);
    vi.mocked(localLibraryService.remove).mockResolvedValue();
  });

  it('lists local libraries and submits selected directory files with paths relative to the picked folder', async () => {
    const user = userEvent.setup();
    renderSection();

    expect(await screen.findByText('sensorKit')).toBeInTheDocument();
    expect(screen.getByText('src/index.js')).toBeInTheDocument();
    expect(screen.getByText('1.5 KB')).toBeInTheDocument();
    expect(screen.getByText(/Mar 8, 2025/)).toBeInTheDocument();
    expect(screen.getByText('sensor-kit')).toBeInTheDocument();

    await user.type(screen.getByLabelText('Alias'), 'sensorKit');
    await user.type(screen.getByLabelText('Entry point (optional)'), 'src/main.js');
    const main = new File(['export default 1'], 'main.js', { type: 'text/javascript' });
    Object.defineProperty(main, 'webkitRelativePath', { value: 'sensor-kit/src/main.js' });
    const manifest = new File(['{}'], 'package.json', { type: 'application/json' });
    Object.defineProperty(manifest, 'webkitRelativePath', { value: 'sensor-kit/package.json' });
    await user.upload(screen.getByLabelText('Upload directory'), [main, manifest]);
    expect(screen.getByRole('checkbox', { name: /expose package in the modules/i })).toBeChecked();
    await user.click(screen.getByRole('button', { name: 'Replace local library' }));

    await waitFor(() => expect(localLibraryService.register).toHaveBeenCalled());
    const [submittedAlias, submittedKind, submittedFiles, submittedEntry] = vi.mocked(localLibraryService.register).mock.calls[0];
    expect([submittedAlias, submittedKind, submittedEntry]).toEqual(['sensorKit', 'directory', 'src/main.js']);
    expect(submittedFiles.map((file) => file.name)).toEqual(['main.js', 'package.json']);
    expect(submittedFiles.map((file) => (file as File & { webkitRelativePath?: string }).webkitRelativePath)).toEqual([
      'sensor-kit/src/main.js', 'sensor-kit/package.json',
    ]);
    expect(vi.mocked(localLibraryService.register).mock.calls[0][4]).toBe(true);
  });

  it('allows opting a ZIP into Modules and shows the returned package name', async () => {
    vi.mocked(localLibraryService.register).mockResolvedValue({ ...library, packageName: 'zip-package' });
    const user = userEvent.setup();
    renderSection();
    await user.type(screen.getByLabelText('Alias'), 'newLibrary');
    await user.upload(screen.getByLabelText('Upload ZIP archive'), new File(['zip'], 'library.zip'));
    await user.click(screen.getByRole('checkbox', { name: /expose package in the modules/i }));
    await user.click(screen.getByRole('button', { name: 'Register local library' }));

    await waitFor(() => expect(localLibraryService.register).toHaveBeenCalled());
    expect(vi.mocked(localLibraryService.register).mock.calls[0][4]).toBe(true);
    expect(await screen.findByRole('status')).toHaveTextContent('zip-package');
  });

  it('does not request the admin-only local library endpoint for a viewer', () => {
    auth.role = 'viewer';
    renderSection();
    expect(screen.queryByRole('heading', { name: 'Local libraries' })).not.toBeInTheDocument();
    expect(localLibraryService.list).not.toHaveBeenCalled();
  });

  it('shows upload progress and an inline failure', async () => {
    let rejectUpload: ((error: Error) => void) | undefined;
    vi.mocked(localLibraryService.register).mockImplementation(() => new Promise((_resolve, reject) => { rejectUpload = reject; }));
    const user = userEvent.setup();
    renderSection();
    await user.type(screen.getByLabelText('Alias'), 'sensorKit');
    await user.upload(screen.getByLabelText('Upload JavaScript file'), new File(['module'], 'module.js'));
    await user.click(screen.getByRole('button', { name: 'Replace local library' }));
    expect(await screen.findByRole('button', { name: 'Uploading…' })).toBeDisabled();
    expect(vi.mocked(localLibraryService.register).mock.calls[0][4]).toBeUndefined();
    rejectUpload?.(new Error('upload rejected'));
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not register local library.');
  });

  it('confirms removal before sending the delete request', async () => {
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole('button', { name: 'Remove sensorKit' }));
    expect(localLibraryService.remove).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: 'Confirm' }));
    await waitFor(() => expect(vi.mocked(localLibraryService.remove).mock.calls[0]?.[0]).toBe('sensorKit'));
  });
});
