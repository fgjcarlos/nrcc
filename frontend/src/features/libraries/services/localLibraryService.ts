import { api } from 'shared/lib/api';
import type { LocalLibraryInfo, LocalLibraryUploadKind } from '../types';

export const localLibraryService = {
  list: async (): Promise<LocalLibraryInfo[]> => {
    const response = await api.get<{ data: LocalLibraryInfo[] }>('/libraries/local');
    return Array.isArray(response.data.data) ? response.data.data : [];
  },

  register: async (
    alias: string,
    kind: LocalLibraryUploadKind,
    files: File[],
    entryPoint?: string,
    exposePackage = false,
  ): Promise<LocalLibraryInfo> => {
    const body = new FormData();
    body.append('kind', kind);
    if (entryPoint) body.append('entryPoint', entryPoint);
    if (exposePackage && kind !== 'single') body.append('exposePackage', 'true');
    if (kind === 'directory') {
      for (const file of files) {
        const path = (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name;
        body.append(`file:${path.split('/').slice(1).join('/') || file.name}`, file, file.name);
      }
    } else if (files[0]) {
      body.append('file', files[0], files[0].name);
    }
    const response = await api.put<{ data: LocalLibraryInfo }>(`/libraries/local/${encodeURIComponent(alias)}`, body, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 5 * 60_000,
    });
    return response.data.data;
  },

  remove: async (alias: string): Promise<void> => {
    await api.delete(`/libraries/local/${encodeURIComponent(alias)}`, { timeout: 5 * 60_000 });
  },
};
