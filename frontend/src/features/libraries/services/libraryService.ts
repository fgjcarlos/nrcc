import { api } from 'shared/lib/api';
import type {
  DefaultPackage,
  InstalledLibrary,
  InstallResponse,
  LibraryChangelog,
  LibraryUpdate,
  LibraryUpdateResult,
  NpmSearchResult,
} from '../types';

export const libraryService = {
  getLibraries: async (): Promise<InstalledLibrary[]> => {
    const response = await api.get<{ data: InstalledLibrary[] }>('/libraries');
    return Array.isArray(response.data.data) ? response.data.data : [];
  },

  getDefaultPackages: async (): Promise<DefaultPackage[]> => {
    const response = await api.get<{ data: DefaultPackage[] }>('/libraries/defaults');
    return Array.isArray(response.data.data) ? response.data.data : [];
  },

  searchLibraries: async (query: string): Promise<NpmSearchResult[]> => {
    const response = await api.post<{ data: NpmSearchResult[] }>('/libraries/search', { query });
    return Array.isArray(response.data.data) ? response.data.data : [];
  },

  installLibrary: async (name: string, alias?: string): Promise<InstallResponse> => {
    const response = await api.post<{ data: InstallResponse }>('/libraries/install', {
      name,
      alias: alias || name,
    }, { timeout: 5 * 60_000 });
    return response.data.data;
  },

  uninstallLibrary: async (name: string): Promise<void> => {
    await api.delete(`/libraries/${encodeURIComponent(name)}`, { timeout: 5 * 60_000 });
  },

  getUpdates: async (): Promise<LibraryUpdate[]> => {
    const response = await api.get<{ data: LibraryUpdate[] }>('/libraries/updates', { timeout: 60_000 });
    return Array.isArray(response.data.data) ? response.data.data : [];
  },

  getChangelog: async (name: string): Promise<LibraryChangelog> => {
    const response = await api.get<{ data: LibraryChangelog }>(
      `/libraries/${encodeURIComponent(name)}/changelog`,
      { timeout: 60_000 },
    );
    return response.data.data;
  },

  updateLibrary: async (name: string): Promise<LibraryUpdateResult> => {
    const response = await api.post<{ data: LibraryUpdateResult }>(
      `/libraries/${encodeURIComponent(name)}/update`,
      undefined,
      { timeout: 5 * 60_000 },
    );
    return response.data.data;
  },

  checkLibrary: async (name: string): Promise<{ name: string; installed: boolean }> => {
    const response = await api.get<{ data: { name: string; installed: boolean } }>(
      `/libraries/${encodeURIComponent(name)}/check`
    );
    return response.data.data;
  },
};
