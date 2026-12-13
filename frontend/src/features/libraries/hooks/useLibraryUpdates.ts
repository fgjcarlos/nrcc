import { useQuery } from '@tanstack/react-query';
import { libraryService } from '@/features/libraries/services';
import { queryKeys } from '@/shared/lib/queryKeys';

/** Registry answers are cached server-side for hours; no need to refetch often. */
export const UPDATES_STALE_MS = 10 * 60_000;

/** Packages with a newer npm release. One cache entry shared by the page and the header chip. */
export function useLibraryUpdates(enabled = true) {
  return useQuery({
    queryKey: queryKeys.libraries.updates,
    queryFn: libraryService.getUpdates,
    staleTime: UPDATES_STALE_MS,
    enabled,
  });
}
