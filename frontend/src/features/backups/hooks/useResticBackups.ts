import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { resticBackupService } from '../services/resticBackupService';

const keys = { config: ['restic-backup-config'], status: ['restic-backup-status'], snapshots: ['restic-backup-snapshots'] };

export function useResticBackups(enabled: boolean) {
  const client = useQueryClient();
  const config = useQuery({ queryKey: keys.config, queryFn: resticBackupService.getConfig, enabled });
  const status = useQuery({ queryKey: keys.status, queryFn: resticBackupService.getStatus, refetchInterval: 15000, enabled });
  const snapshots = useQuery({ queryKey: keys.snapshots, queryFn: resticBackupService.listSnapshots, enabled });
  const refresh = () => Promise.all([client.invalidateQueries({ queryKey: keys.config }), client.invalidateQueries({ queryKey: keys.status }), client.invalidateQueries({ queryKey: keys.snapshots })]);
  const saveConfig = useMutation({ mutationFn: resticBackupService.saveConfig, onSuccess: refresh });
  const saveRetention = useMutation({ mutationFn: resticBackupService.saveRetention, onSuccess: refresh });
  const initialize = useMutation({ mutationFn: resticBackupService.initialize, onSuccess: refresh });
  const test = useMutation({ mutationFn: resticBackupService.test });
  const restore = useMutation({ mutationFn: resticBackupService.restore, onSuccess: refresh });
  return { config, status, snapshots, saveConfig, saveRetention, initialize, test, restore };
}
