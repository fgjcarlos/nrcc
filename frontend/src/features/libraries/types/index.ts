export interface InstalledLibrary {
  name: string;
  version: string;
  description?: string;
  keywords?: string[];
  category?: string;
  author?: string;
  license?: string;
  homepage?: string;
  repository?: string;
  npm?: string;
  downloads?: number;
  date?: string;
}

export type NpmSearchResult = InstalledLibrary;

export interface InstallResponse {
  jobId: string;
  message: string;
}

export interface LocalLibraryInfo {
  alias: string;
  entryPoint: string;
  size: number;
  updatedAt: string;
  packageName?: string;
}

export type LocalLibraryUploadKind = 'single' | 'directory' | 'zip';

/** An npm package NRCC installs by default (issue #1167). */
export interface DefaultPackage {
  name: string;
  pinnedVersion: string;
  /** Empty when the package is not in the Node-RED user dir. */
  installedVersion: string;
  optedOut: boolean;
  lastOutcome?: 'installed' | 'present' | 'opted-out' | 'failed';
  lastError?: string;
}
