import type { MetricsSnapshot } from '../lib/overviewBoard';
import api from '@/shared/lib';
import type { ApiResponse, SystemInfo } from '@/shared/types';

export const systemService = {
  getInfo: () => api.get<ApiResponse<SystemInfo>>('/system/info'),
  getHistory: (n = 120) => api.get<ApiResponse<MetricsSnapshot[]>>('/system/history', { params: { n } }),
};

export const healthService = {
  check: () => api.get<ApiResponse<{ status: string; uptime: number }>>('/health'),
};
