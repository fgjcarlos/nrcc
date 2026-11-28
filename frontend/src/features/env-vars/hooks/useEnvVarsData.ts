import { useQuery } from '@tanstack/react-query';
import { envService } from '@/features/env-vars/services';

import { queryKeys } from '@/shared/lib/queryKeys';
export function useEnvVarsData() {
  // Effective list: every variable Node-RED receives, plus drift and pending state.
  const envVarsQuery = useQuery({
    queryKey: queryKeys.envVars.root,
    queryFn: envService.getEffective,
  });

  return {
    envVars: envVarsQuery.data?.variables ?? [],
    unmanaged: envVarsQuery.data?.unmanaged ?? [],
    pendingRestart: envVarsQuery.data?.pendingRestart ?? false,
    isLoading: envVarsQuery.isLoading,
    isError: envVarsQuery.isError,
    error: envVarsQuery.error,
    refetchEnvVars: envVarsQuery.refetch,
  };
}
