import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { localLibraryService } from '@/features/libraries/services';
import type { LocalLibraryUploadKind } from '@/features/libraries/types';

const localLibrariesKey = ['libraries', 'local'] as const;

export function useLocalLibraries(isAdmin: boolean) {
  const queryClient = useQueryClient();
  const libraries = useQuery({
    queryKey: localLibrariesKey,
    queryFn: localLibraryService.list,
    enabled: isAdmin,
  });
  const upload = useMutation({
    mutationFn: ({ alias, kind, files, entryPoint, exposePackage }: { alias: string; kind: LocalLibraryUploadKind; files: File[]; entryPoint?: string; exposePackage?: boolean }) =>
      localLibraryService.register(alias, kind, files, entryPoint, exposePackage),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: localLibrariesKey }),
  });
  const remove = useMutation({
    mutationFn: localLibraryService.remove,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: localLibrariesKey }),
  });
  return { libraries, upload, remove };
}
