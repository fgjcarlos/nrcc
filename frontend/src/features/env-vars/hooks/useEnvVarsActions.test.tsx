import type { ReactNode } from 'react';
import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useEnvVarsActions } from './useEnvVarsActions';

const { importFromNodeRed, apply, toastSuccess, toastError } = vi.hoisted(() => ({
  importFromNodeRed: vi.fn(),
  apply: vi.fn(),
  toastSuccess: vi.fn(),
  toastError: vi.fn(),
}));

vi.mock('@/features/env-vars/services', () => ({ envService: { importFromNodeRed, apply } }));
vi.mock('sonner', () => ({ toast: { success: toastSuccess, error: toastError } }));

function setup() {
  const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
  const invalidate = vi.spyOn(client, 'invalidateQueries');
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  return { invalidate, ...renderHook(() => useEnvVarsActions(), { wrapper }) };
}

describe('useEnvVarsActions', () => {
  beforeEach(() => vi.clearAllMocks());

  it('adopt commits the Node-RED import and refreshes the list', async () => {
    importFromNodeRed.mockResolvedValue({ lines: [], issues: [], valid: true, summary: '', status: 'synced' });
    const { result, invalidate } = setup();

    act(() => result.current.adoptMutation.mutate());

    await waitFor(() => expect(toastSuccess).toHaveBeenCalledWith('Node-RED variables adopted'));
    expect(importFromNodeRed).toHaveBeenCalledWith(true);
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['envVars'] });
  });

  it('adopt surfaces an unavailable import as an error toast without refreshing', async () => {
    importFromNodeRed.mockResolvedValue({ lines: [], issues: [], valid: false, summary: 'managed runtime disabled', status: 'unavailable' });
    const { result, invalidate } = setup();

    act(() => result.current.adoptMutation.mutate());

    await waitFor(() => expect(toastError).toHaveBeenCalledWith('Could not adopt Node-RED variables: managed runtime disabled'));
    expect(invalidate).not.toHaveBeenCalled();
  });

  it('apply restarts once through envService.apply and refreshes the list', async () => {
    apply.mockResolvedValue({ message: 'ok', restarted: true, pendingRestart: false });
    const { result, invalidate } = setup();

    act(() => result.current.applyMutation.mutate());

    await waitFor(() => expect(toastSuccess).toHaveBeenCalledWith('Environment applied'));
    expect(apply).toHaveBeenCalledTimes(1);
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['envVars'] });
  });

  it('apply shows the server error message, such as an apply already in flight', async () => {
    apply.mockRejectedValue({ response: { data: { error: { message: 'apply in flight' } } } });
    const { result, invalidate } = setup();

    act(() => result.current.applyMutation.mutate());

    await waitFor(() => expect(toastError).toHaveBeenCalledWith('apply in flight'));
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['envVars'] });
  });
});
