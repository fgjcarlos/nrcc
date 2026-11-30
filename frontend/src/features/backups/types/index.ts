/**
 * Pagination and sorting types for backup list
 */

export type SortOrder = 'asc' | 'desc';

export interface PaginationParams {
  page: number;
  limit: number;
  sort?: 'date' | 'size' | 'status';
  order?: SortOrder;
}

export interface PaginatedResponse<T> {
  items: T[];
  total: number;
  page: number;
  limit: number;
}

export interface ResticConfigView {
  enabled: boolean;
  repositoryType?: string;
  repository?: string;
  endpoint?: string;
  bucket?: string;
  accessKeyConfigured: boolean;
  secretKeyConfigured: boolean;
  accountIdConfigured: boolean;
  applicationKeyConfigured: boolean;
  passwordConfigured: boolean;
  usernameConfigured: boolean;
  backendPasswordConfigured: boolean;
  sshPrivateKeyConfigured: boolean;
  sshKnownHostsConfigured: boolean;
}

export interface ResticConfigInput {
  enabled: boolean;
  repositoryType: 'local' | 'sftp' | 's3' | 'b2' | 'rest';
  repository: string;
  endpoint?: string;
  bucket?: string;
  accessKey?: string;
  secretKey?: string;
  accountId?: string;
  applicationKey?: string;
  password?: string;
  username?: string;
  backendPassword?: string;
  sshPrivateKey?: string;
  sshKnownHosts?: string;
}

export interface ResticRetention {
  keepDaily: number;
  keepWeekly: number;
  keepMonthly: number;
}

export interface ResticStatus extends ResticRetention {
  enabled: boolean;
  lastRunAt?: string;
  lastResult?: 'success' | 'error' | 'retention_failed' | 'local_backup_failed';
  lastError?: string;
  snapshotCount: number;
  repositorySizeBytes: number;
}

export interface ResticSnapshot {
  id: string;
  time: string;
  size: number;
}
