import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { envService } from '@/features/env-vars/services';
import { useT } from '@/i18n';

import { queryKeys } from '@/shared/lib/queryKeys';

// Prefer the server's message; fall back to the localized copy.
function serverMessage(error: unknown, fallback: string): string {
  const err = error as { response?: { data?: { error?: { message?: string } } } } | undefined;
  return err?.response?.data?.error?.message || fallback;
}

export function useEnvVarsActions() {
  const queryClient = useQueryClient();
  const { t } = useT();
  const refresh = () => queryClient.invalidateQueries({ queryKey: queryKeys.envVars.root });

  const createMutation = useMutation({
    mutationFn: envService.create,
    onSuccess: () => {
      void refresh();
      toast.success(t('env-vars:toastCreated'));
    },
    onError: (error: unknown) => toast.error(serverMessage(error, t('env-vars:toastCreateFailed'))),
  });

  const deleteMutation = useMutation({
    mutationFn: envService.delete,
    onSuccess: () => {
      void refresh();
      toast.success(t('env-vars:toastDeleted'));
    },
    onError: (error: unknown) => toast.error(serverMessage(error, t('env-vars:toastDeleteFailed'))),
  });

  // Adopt: commit Node-RED's unmanaged global-config entries into NRCC (no restart).
  const adoptMutation = useMutation({
    mutationFn: async () => {
      const result = await envService.importFromNodeRed(true);
      if (result.status !== 'synced') throw new Error(result.summary);
      return result;
    },
    onSuccess: () => {
      void refresh();
      toast.success(t('env-vars:toastAdopted'));
    },
    onError: (error: Error) => toast.error(t('env-vars:toastAdoptFailed', { reason: error.message })),
  });

  // Apply: the single Node-RED restart that picks up every staged change.
  const applyMutation = useMutation({
    mutationFn: envService.apply,
    onSuccess: () => {
      void refresh();
      toast.success(t('env-vars:toastApplied'));
    },
    onError: (error: unknown) => {
      void refresh(); // a rolled back apply changed the stored variables
      toast.error(serverMessage(error, t('env-vars:toastApplyFailed')));
    },
  });

  return { createMutation, deleteMutation, adoptMutation, applyMutation };
}
