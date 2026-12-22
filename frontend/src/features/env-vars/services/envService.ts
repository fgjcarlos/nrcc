import { api } from '@/shared/lib';
import { unwrap, type Schemas } from '@/shared/api';

/**
 * Environment variable shape, sourced from the OpenAPI spec (`EnvVar`) instead
 * of a hand-written duplicate. If the spec changes, this — and every consumer —
 * breaks at compile time. Re-exported for components that render env vars.
 */
export type EnvVar = Schemas['EnvVar'];
export type EffectiveEnvList = Schemas['EffectiveEnvList'];
export type EffectiveEnvVar = Schemas['EffectiveEnvVar'];
export type EffectiveEnvSource = EffectiveEnvVar['source'];

// The call waits until Node-RED answers and, when it does not, until the
// previous environment is running again.
export const ENV_APPLY_TIMEOUT_MS = 180_000;

export const envService = {
  // Read-only: every variable Node-RED receives, with source and shadowing.
  getEffective: async (): Promise<EffectiveEnvList> => {
    const response = await api.get<Schemas['SuccessEnvelope_EffectiveEnvList']>('/env/effective');
    return unwrap(response.data);
  },

  // Admin-only: one Node-RED restart that launches with the staged environment,
  // undone by the server when Node-RED does not start with it.
  apply: async (): Promise<Schemas['EnvSetResult']> => {
    const response = await api.post<Schemas['SuccessEnvelope_EnvSetResult']>('/env/apply', undefined, {
      timeout: ENV_APPLY_TIMEOUT_MS,
    });
    return unwrap(response.data);
  },

  create: async (data: Schemas['SetEnvRequest']): Promise<Schemas['EnvSetResult']> => {
    const response = await api.post<Schemas['SuccessEnvelope_EnvSetResult']>('/env', data);
    return unwrap(response.data);
  },

  delete: async (key: string): Promise<void> => {
    await api.delete(`/env/${encodeURIComponent(key)}`);
  },

  // .env file support
  getDotenv: async (): Promise<Schemas['DotenvContent']> => {
    const response = await api.get<Schemas['SuccessEnvelope_DotenvContent']>('/env/dotenv');
    return unwrap(response.data);
  },

  saveDotenv: async (content: string): Promise<Schemas['EnvSetResult']> => {
    const response = await api.put<Schemas['SuccessEnvelope_EnvSetResult']>('/env/dotenv', { content });
    return unwrap(response.data);
  },

  bulkImport: async (content: string, commit: boolean): Promise<BulkEnvResult> => {
    try {
      const response = await api.post<unknown>('/env/bulk', { content, commit });
      const body = response.data;
      const data = (body as { data?: BulkEnvResult })?.data ?? (body as BulkEnvResult);
      return {
        lines: data?.lines ?? [],
        issues: data?.issues ?? [],
        valid: data?.valid ?? false,
        summary: data?.summary ?? '',
      };
    } catch (err) {
      // ponytail: backend errors come back without a BulkEnvResult envelope;
      // surface a synthetic report so the modal never crashes on undefined.
      const reason =
        (err as { response?: { data?: { error?: { code?: string; message?: string } } } })?.response?.data
          ?.error?.message ?? 'Import failed';
      return { lines: [], issues: [{ line: 0, reason }], valid: false, summary: reason };
    }
  },

  importFromNodeRed: async (commit: boolean): Promise<NodeRedEnvImportResult> => {
    try {
      const response = await api.post<Schemas['SuccessEnvelope_NodeRedEnvImportResult']>('/env/import-from-node-red', { commit });
      const data = unwrap(response.data);
      return {
        lines: data?.lines ?? [],
        issues: data?.issues ?? [],
        valid: data?.valid ?? false,
        summary: data?.summary ?? '',
        status: 'synced',
      };
    } catch (err) {
      const response = (err as { response?: { status?: number; data?: { error?: { message?: string } } } })?.response;
      const reason = response?.data?.error?.message ?? 'Import failed';
      return {
        lines: [],
        issues: [{ line: 0, reason }],
        valid: false,
        summary: reason,
        status: response?.status === 503 ? 'unavailable' : 'error',
      };
    }
  },
};

export interface BulkEnvIssue {
  line: number;
  key?: string;
  reason: string;
}

export interface BulkEnvLine {
  line: number;
  key: string;
  value: string;
  type: string;
}

export interface BulkEnvResult {
  lines: BulkEnvLine[];
  issues: BulkEnvIssue[];
  valid: boolean;
  summary: string;
}

export interface NodeRedEnvImportResult {
  lines: Schemas['NodeRedEnvImportLine'][];
  issues: Schemas['NodeRedEnvImportIssue'][];
  valid: boolean;
  summary: string;
  status: 'synced' | 'unavailable' | 'error';
}
