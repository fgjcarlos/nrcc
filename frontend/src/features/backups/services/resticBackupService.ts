import api from '@/shared/lib';
import type { ResticConfigInput, ResticConfigView, ResticRetention, ResticSnapshot, ResticStatus } from '../types';

type Envelope<T> = { data?: T };
const data = <T,>(payload: T | Envelope<T>): T => payload && typeof payload === 'object' && 'data' in payload ? (payload as Envelope<T>).data as T : payload as T;

export const resticBackupService = {
  getConfig: async () => data((await api.get<Envelope<ResticConfigView> | ResticConfigView>('/backups/restic/config')).data),
  saveConfig: async (config: ResticConfigInput) => data((await api.put<Envelope<ResticConfigView> | ResticConfigView>('/backups/restic/config', config)).data),
  getStatus: async () => data((await api.get<Envelope<ResticStatus> | ResticStatus>('/backups/restic/status')).data),
  saveRetention: async (retention: ResticRetention) => data((await api.put<Envelope<ResticRetention> | ResticRetention>('/backups/restic/retention', retention)).data),
  listSnapshots: async () => {
    const result = data((await api.get<Envelope<{ snapshots: ResticSnapshot[] }> | { snapshots: ResticSnapshot[] }>('/backups/provider/snapshots')).data);
    return result.snapshots ?? [];
  },
  initialize: async () => api.post('/backups/restic/initialize'),
  test: async () => api.post('/backups/restic/test'),
  restore: async (id: string) => api.post('/backups/provider/restore', { id }, { timeout: 10 * 60_000 }),
};
