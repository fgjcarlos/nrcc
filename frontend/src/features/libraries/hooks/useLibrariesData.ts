import { useQuery } from '@tanstack/react-query';
import { libraryService } from '@/features/libraries/services';

import { queryKeys } from '@/shared/lib/queryKeys';
export function useLibrariesData() {
  const librariesQuery = useQuery({
    queryKey: queryKeys.libraries.root,
    queryFn: libraryService.getLibraries,
  });

  const defaultsQuery = useQuery({
    queryKey: queryKeys.libraries.defaults,
    queryFn: libraryService.getDefaultPackages,
  });

  return {
    libraries: librariesQuery.data ?? [],
    defaultPackages: defaultsQuery.data ?? [],
    isLoading: librariesQuery.isLoading,
    isError: librariesQuery.isError,
    error: librariesQuery.error,
    refetch: librariesQuery.refetch,
  };
}
