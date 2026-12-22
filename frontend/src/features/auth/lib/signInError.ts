import type { TFunction } from 'i18next';

interface ApiFailure {
  response?: { status?: number; data?: { error?: { code?: string } } };
}

export function apiErrorCode(err: unknown): string | undefined {
  return (err as ApiFailure)?.response?.data?.error?.code;
}

/** Copy by outcome: no response = network, then 401, 429, anything else. */
export function signInErrorMessage(err: unknown, t: TFunction): string {
  const status = (err as ApiFailure)?.response?.status;
  if (status === undefined) return t('auth:login.errors.network');
  if (status === 401) return t('auth:login.errors.invalidCredentials');
  if (status === 429) return t('auth:login.errors.rateLimited');
  return t('auth:login.errors.unexpected', { status });
}
