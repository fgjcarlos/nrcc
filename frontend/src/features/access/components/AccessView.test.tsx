import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { AxiosError, type AxiosResponse } from 'axios';
import { i18n } from '@/i18n';
import { accessService, type TailscaleStatus } from '../services/accessService';
import { AccessView } from './AccessView';

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock('../services/accessService', () => ({
  accessService: { getStatus: vi.fn(), connect: vi.fn(), disconnect: vi.fn(), logout: vi.fn() },
}));

const KEY = 'tskey-auth-SECRET123';
const base: TailscaleStatus = { available: true, connected: false, exposure: 'local', tailnetIPs: [], tags: [], authKeyConfigured: false };
const tailnet: TailscaleStatus = {
  ...base,
  connected: true,
  exposure: 'tailnet',
  backendState: 'Running',
  dnsName: 'nrcc.tail1234.ts.net',
  tailnetIPs: ['100.64.0.1', 'fd7a::1'],
  urls: { nrcc: 'https://nrcc.tail1234.ts.net:3010', nodeRed: 'https://nrcc.tail1234.ts.net:1880' },
  health: ['Tailscale is out of date'],
  configuredHostname: 'nrcc',
  tags: ['tag:nrcc'],
  authKeyConfigured: true,
};

beforeEach(async () => {
  vi.clearAllMocks();
  await i18n.changeLanguage('en');
  vi.mocked(accessService.getStatus).mockResolvedValue(base);
});
afterEach(() => i18n.changeLanguage('en'));

describe('AccessView', () => {
  it('explains the missing sidecar and disables every action', async () => {
    vi.mocked(accessService.getStatus).mockResolvedValue({ ...base, available: false });
    render(<AccessView />);
    expect(await screen.findByText('The Tailscale sidecar is not running')).toBeInTheDocument();
    expect(screen.getByText(/COMPOSE_PROFILES=tailscale/)).toBeInTheDocument();
    for (const name of ['Connect', 'Disconnect', 'Logout']) expect(screen.getByRole('button', { name })).toBeDisabled();
    expect(screen.getByLabelText('Auth key')).toBeDisabled();
  });

  it('shows the Local only badge with the exposure warning', async () => {
    render(<AccessView />);
    expect(await screen.findByText('Local only')).toBeInTheDocument();
    expect(screen.queryByText('Tailnet')).not.toBeInTheDocument();
    expect(screen.getByText(/flows, credentials, environment variables, logs and backup operations/)).toBeInTheDocument();
  });

  it('shows the Tailnet badge, status details, links and health, and prefills hostname and tags', async () => {
    vi.mocked(accessService.getStatus).mockResolvedValue(tailnet);
    render(<AccessView />);
    expect(await screen.findByText('Tailnet')).toBeInTheDocument();
    expect(screen.getByText('Running')).toBeInTheDocument();
    expect(screen.getByText('100.64.0.1, fd7a::1')).toBeInTheDocument();
    expect(screen.getByText('nrcc.tail1234.ts.net')).toBeInTheDocument();
    expect(screen.getByText('Tailscale is out of date')).toBeInTheDocument();
    for (const [name, href] of [['Open NRCC on the tailnet', tailnet.urls!.nrcc], ['Open Node-RED on the tailnet', tailnet.urls!.nodeRed]]) {
      const link = screen.getByRole('link', { name });
      expect(link).toHaveAttribute('href', href);
      expect(link).toHaveAttribute('target', '_blank');
      expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    }
    expect(screen.getByLabelText('Hostname')).toHaveValue('nrcc');
    expect(screen.getByLabelText('ACL tags')).toHaveValue('tag:nrcc');
    const key = screen.getByLabelText('Auth key');
    expect(key).toHaveValue('');
    expect(key).toHaveAttribute('type', 'password');
    expect(key).toHaveAttribute('autocomplete', 'off');
    expect(screen.getByText(/A key is stored/)).toBeInTheDocument();
  });

  it('connects with key, hostname and parsed tags, then clears the key and never renders it', async () => {
    vi.mocked(accessService.connect).mockResolvedValue({ ...tailnet, tags: ['tag:a', 'tag:b'] });
    const { container } = render(<AccessView />);
    const connect = await screen.findByRole('button', { name: 'Connect' });
    expect(connect).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Auth key'), { target: { value: KEY } });
    fireEvent.change(screen.getByLabelText('Hostname'), { target: { value: ' nrcc ' } });
    fireEvent.change(screen.getByLabelText('ACL tags'), { target: { value: 'tag:a, ,tag:b ,' } });
    fireEvent.click(connect);
    await waitFor(() => expect(accessService.connect).toHaveBeenCalledWith({ authKey: KEY, hostname: 'nrcc', tags: ['tag:a', 'tag:b'] }));
    await waitFor(() => expect(screen.getByLabelText('Auth key')).toHaveValue(''));
    expect(screen.getByLabelText('ACL tags')).toHaveValue('tag:a, tag:b');
    expect(container.innerHTML).not.toContain(KEY);
    expect(document.body.textContent).not.toContain(KEY);
  });

  it('reconnects with a stored key without sending authKey', async () => {
    vi.mocked(accessService.getStatus).mockResolvedValue({ ...tailnet, connected: false, exposure: 'local' });
    vi.mocked(accessService.connect).mockResolvedValue(tailnet);
    render(<AccessView />);
    fireEvent.click(await screen.findByRole('button', { name: 'Connect' }));
    await waitFor(() => expect(accessService.connect).toHaveBeenCalledWith({ authKey: undefined, hostname: 'nrcc', tags: ['tag:nrcc'] }));
  });

  it('disconnects without confirmation', async () => {
    vi.mocked(accessService.getStatus).mockResolvedValue(tailnet);
    vi.mocked(accessService.disconnect).mockResolvedValue({ ...tailnet, connected: false, exposure: 'local' });
    render(<AccessView />);
    fireEvent.click(await screen.findByRole('button', { name: 'Disconnect' }));
    await waitFor(() => expect(accessService.disconnect).toHaveBeenCalledTimes(1));
    expect(await screen.findByText('Local only')).toBeInTheDocument();
  });

  it('logs out only after confirmation', async () => {
    vi.mocked(accessService.getStatus).mockResolvedValue(tailnet);
    vi.mocked(accessService.logout).mockResolvedValue({ ...base });
    render(<AccessView />);
    fireEvent.click(await screen.findByRole('button', { name: 'Logout' }));
    const dialog = await screen.findByRole('dialog');
    expect(accessService.logout).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(accessService.logout).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Logout' }));
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Confirm' }));
    await waitFor(() => expect(accessService.logout).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.queryByText('A key is stored', { exact: false })).not.toBeInTheDocument());
  });

  it('surfaces the API error message from the error envelope and keeps the typed key', async () => {
    const response = { status: 400, data: { success: false, error: { code: 'TAILSCALE_INVALID_AUTH_KEY', message: 'auth key is invalid' } } } as AxiosResponse;
    vi.mocked(accessService.connect).mockRejectedValue(new AxiosError('Request failed', 'ERR_BAD_REQUEST', undefined, undefined, response));
    render(<AccessView />);
    fireEvent.change(await screen.findByLabelText('Auth key'), { target: { value: 'bad' } });
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('auth key is invalid (code: TAILSCALE_INVALID_AUTH_KEY)');
  });

  it('shows the load error when the status cannot be read', async () => {
    vi.mocked(accessService.getStatus).mockRejectedValue(new Error('boom'));
    render(<AccessView />);
    expect(await screen.findByRole('alert')).toHaveTextContent('boom');
  });
});
