import { api } from '@/shared/lib';
import type { components } from '@/shared/api/schema';

export type TailscaleStatus = components['schemas']['TailscaleStatus'];
export type TailscaleConnectInput = components['schemas']['TailscaleConnectInput'];

const BASE = '/access/tailscale';

export const accessService = {
  async getStatus(): Promise<TailscaleStatus> {
    const response = await api.get<{ data: TailscaleStatus }>(BASE);
    return response.data.data;
  },

  async connect(input: TailscaleConnectInput): Promise<TailscaleStatus> {
    const response = await api.post<{ data: TailscaleStatus }>(`${BASE}/connect`, input);
    return response.data.data;
  },

  async disconnect(): Promise<TailscaleStatus> {
    const response = await api.post<{ data: TailscaleStatus }>(`${BASE}/disconnect`);
    return response.data.data;
  },

  async logout(): Promise<TailscaleStatus> {
    const response = await api.post<{ data: TailscaleStatus }>(`${BASE}/logout`);
    return response.data.data;
  },
};
