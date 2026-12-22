import { describe, expect, it, vi, beforeEach } from 'vitest';
import { ENV_APPLY_TIMEOUT_MS, envService, type EffectiveEnvList } from './envService';
import { api } from '@/shared/lib';

vi.mock('@/shared/lib', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn(),
  },
}));

const mockGet = vi.mocked(api.get);
const mockPut = vi.mocked(api.put);
const mockPost = vi.mocked(api.post);

// Helper: the real backend wraps every payload in { success, data, timestamp }
// (see internal/model/response.go RespondJSON). axios exposes that body as
// `response.data`, so the inner payload lives at `response.data.data`.
function envelope<T>(data: T) {
  return { data: { success: true, data, timestamp: '2026-06-11T00:00:00Z' } };
}

describe('envService', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('getEffective reads the effective list, unwrapping the envelope', async () => {
    const list: EffectiveEnvList = {
      variables: [
        { key: 'API_URL', value: 'https://x', type: 'string', description: '', encrypted: false, source: 'dotenv', managed: true, shadows: [{ source: 'nrcc', value: 'https://y', encrypted: false }] },
      ],
      unmanaged: ['FOO'],
      pendingRestart: true,
      runtime: 'running',
    };
    mockGet.mockResolvedValueOnce(envelope(list));

    const result = await envService.getEffective();

    expect(mockGet).toHaveBeenCalledWith('/env/effective');
    expect(result).toEqual(list);
  });

  it('apply posts to /env/apply and returns restarted + pendingRestart', async () => {
    mockPost.mockResolvedValueOnce(envelope({ message: 'applied', restarted: true, pendingRestart: false }));

    const result = await envService.apply();

    expect(mockPost).toHaveBeenCalledWith('/env/apply', undefined, { timeout: ENV_APPLY_TIMEOUT_MS });
    expect(result).toEqual({ message: 'applied', restarted: true, pendingRestart: false });
  });

  it('bulkImport posts content and commit to /env/bulk', async () => {
    mockPost.mockResolvedValueOnce(envelope({ lines: [], issues: [], valid: true, summary: 'ok', pendingRestart: true }));

    const result = await envService.bulkImport('A=1', true);

    expect(mockPost).toHaveBeenCalledWith('/env/bulk', { content: 'A=1', commit: true });
    expect(result.valid).toBe(true);
  });

  it('importFromNodeRed commits an adoption through /env/import-from-node-red', async () => {
    mockPost.mockResolvedValueOnce(envelope({ lines: [{ line: 1, key: 'FOO', value: '1', type: 'string' }], issues: [], valid: true, summary: '1 imported' }));

    const result = await envService.importFromNodeRed(true);

    expect(mockPost).toHaveBeenCalledWith('/env/import-from-node-red', { commit: true });
    expect(result.status).toBe('synced');
    expect(result.lines).toHaveLength(1);
  });

  it('getDotenv unwraps the envelope and returns the .env content', async () => {
    mockGet.mockResolvedValueOnce(envelope({ content: 'FOO=1\nBAR=2' }));

    const result = await envService.getDotenv();

    expect(mockGet).toHaveBeenCalledWith('/env/dotenv');
    // The consumer reads result.content directly — it must be the inner payload,
    // not the full { success, data, timestamp } envelope.
    expect(result.content).toBe('FOO=1\nBAR=2');
  });

  it('saveDotenv unwraps the envelope and returns the staged (pendingRestart) result', async () => {
    mockPut.mockResolvedValueOnce(envelope({ message: 'File saved', restarted: false, pendingRestart: true }));

    const result = await envService.saveDotenv('FOO=1');

    expect(mockPut).toHaveBeenCalledWith('/env/dotenv', { content: 'FOO=1' });
    expect(result.message).toBe('File saved');
    expect(result.restarted).toBe(false);
    expect(result.pendingRestart).toBe(true);
  });
});
