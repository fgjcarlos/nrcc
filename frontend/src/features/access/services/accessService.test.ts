import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as apiLib from '@/shared/lib';
import { accessService } from './accessService';

vi.mock('@/shared/lib', () => ({ api: { get: vi.fn(), post: vi.fn() } }));

const mockApi = (apiLib as unknown as { api: { get: ReturnType<typeof vi.fn>; post: ReturnType<typeof vi.fn> } }).api;
const status = { available: true, connected: false, exposure: 'local' as const, tailnetIPs: [], tags: [], authKeyConfigured: false };
const ok = (data: unknown) => ({ data: { data } });

beforeEach(() => vi.clearAllMocks());

describe('accessService', () => {
  it('reads the Tailscale status and unwraps the envelope', async () => {
    mockApi.get.mockResolvedValueOnce(ok(status));
    await expect(accessService.getStatus()).resolves.toEqual(status);
    expect(mockApi.get).toHaveBeenCalledWith('/access/tailscale');
  });

  it('connects with the exact input body', async () => {
    const input = { authKey: 'tskey-secret', hostname: 'nrcc', tags: ['tag:nrcc'] };
    mockApi.post.mockResolvedValueOnce(ok({ ...status, connected: true }));
    await expect(accessService.connect(input)).resolves.toMatchObject({ connected: true });
    expect(mockApi.post).toHaveBeenCalledWith('/access/tailscale/connect', input);
  });

  it('disconnects and logs out without a body', async () => {
    mockApi.post.mockResolvedValueOnce(ok(status)).mockResolvedValueOnce(ok(status));
    await accessService.disconnect();
    await accessService.logout();
    expect(mockApi.post).toHaveBeenNthCalledWith(1, '/access/tailscale/disconnect');
    expect(mockApi.post).toHaveBeenNthCalledWith(2, '/access/tailscale/logout');
  });
});
