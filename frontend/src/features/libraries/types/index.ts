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

/** An npm package NRCC installs by default. */
export interface DefaultPackage {
  name: string;
  pinnedVersion: string;
  /** Empty when the package is not in the Node-RED user dir. */
  installedVersion: string;
  optedOut: boolean;
  lastOutcome?: 'installed' | 'present' | 'opted-out' | 'failed';
  lastError?: string;
}

/** An installed package compared with the npm registry. */
export interface LibraryUpdate {
  name: string;
  installed: string;
  /** Empty when the registry lookup failed. */
  latest: string;
  updateAvailable: boolean;
  homepage?: string;
  repository?: string;
}

/** One release between the installed and the latest version. */
export interface ReleaseNote {
  version: string;
  title?: string;
  publishedAt?: string;
  url: string;
  /** Plain Markdown text, trimmed. */
  body?: string;
  truncated?: boolean;
}

export interface LibraryChangelog {
  name: string;
  installed: string;
  latest: string;
  notes: ReleaseNote[];
  changelogUrl: string;
}

export interface LibraryUpdateResult {
  name: string;
  version: string;
  /** Set when the package installed but Node-RED did not restart cleanly. */
  warning?: string;
}
