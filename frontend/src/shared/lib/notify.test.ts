import { AxiosError, AxiosHeaders } from 'axios';
import { toast } from 'sonner';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { notify } from './notify';

vi.mock('sonner', () => ({ toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn() } }));

function apiError(status: number, data?: unknown) {
  const config = { headers: new AxiosHeaders() };
  return new AxiosError(`Request failed with status code ${status}`, 'ERR', config, null, { status, statusText: '', headers: {}, config, data });
}

describe('notify.error', () => {
  beforeEach(() => vi.clearAllMocks());

  it('adds the server message to the fallback', () => {
    notify.error(apiError(502, { success: false, error: { code: 'RESTIC_TEST_FAILED', message: 'Restic repository connection failed' } }), 'Could not test');
    expect(toast.error).toHaveBeenCalledWith('Could not test: Restic repository connection failed (code: RESTIC_TEST_FAILED)');
  });

  it('uses only the fallback when the server says nothing useful', () => {
    notify.error(apiError(500), 'Could not save');
    expect(toast.error).toHaveBeenCalledWith('Could not save');
  });

  it('drops the fallback full stop before the server message', () => {
    notify.error(new Error('locked'), 'Could not remove the library.');
    expect(toast.error).toHaveBeenCalledWith('Could not remove the library: locked');
  });
});
