import { useAuth } from '@/features/auth/hooks/useAuth';
import { useLibraryUpdates } from '@/features/libraries/hooks';
import { useUpdateStatus } from '@/features/updates/hooks';

/** What is waiting to be updated: Node-RED and npm libraries. Admin only (the pages are admin-only). */
export function usePendingUpdates() {
  const isAdmin = useAuth().user?.role === 'admin';
  const { data: status } = useUpdateStatus();
  const { data: libraryUpdates, isPending: librariesPending } = useLibraryUpdates(isAdmin);

  const nodeRed = isAdmin && !!status?.updateAvailable && !status?.error;
  const latestVersion = nodeRed ? status?.latestVersion ?? '' : '';
  const libraries = isAdmin ? (libraryUpdates ?? []).filter((u) => u.updateAvailable) : [];
  // Dismissal key: changes when the Node-RED target or any library target changes.
  // Node-RED alone yields the bare version, matching the pre-existing stored value.
  const signature = [
    ...(nodeRed ? [latestVersion] : []),
    ...libraries.map((u) => `${u.name}@${u.latest}`).sort(),
  ].join('|');

  return { loading: isAdmin && librariesPending, nodeRed, latestVersion, libraries: libraries.length, total: libraries.length + (nodeRed ? 1 : 0), signature };
}
