import { api, registerTokenAccessors } from '@/shared/lib/api';
import type { Schemas } from '@/shared/api';

export interface User {
  id: string;
  username: string;
  role: 'admin' | 'viewer';
  createdAt: string;
  updatedAt?: string;
}

export interface AuthResponse {
  token: string;
  user: User;
}

/** The password was right, but the user has MFA on: no session yet. */
export type MfaChallenge = Schemas['MfaLoginResponse'];
export type LoginResult = AuthResponse | MfaChallenge;
export type MfaStatus = Schemas['MfaStatusResponse'];
export type MfaEnrollment = Schemas['MfaEnrollBeginResponse'];

export function isMfaChallenge(result: LoginResult): result is MfaChallenge {
  return 'mfaRequired' in result;
}

export interface AuthStatus {
  initialized: boolean;
  /** True while the first admin can be created without the setup token. */
  setupWindowOpen?: boolean;
}

let accessToken: string | null = null;

function setToken(token: string | null): void {
  accessToken = token;
}

async function logout(): Promise<void> {
  const token = accessToken;
  setToken(null);
  try {
    if (token) {
      await fetch('/api/auth/logout', {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
        credentials: 'include',
      });
    }
  } finally {
    setToken(null);
  }
}

export const authService = {
  getStatus: async (): Promise<AuthStatus> => {
    const response = await api.get<{ data: AuthStatus }>('/auth/status');
    return response.data.data;
  },

  setup: async (username: string, password: string, setupToken: string): Promise<AuthResponse> => {
    const response = await api.post<{ data: AuthResponse }>('/auth/setup', {
      username,
      password,
      confirmPassword: password,
    }, {
      // An empty token means the first-run setup window authorizes the request.
      headers: setupToken ? { 'X-Setup-Reset-Token': setupToken } : {},
    });
    const { token, user } = response.data.data;
    setToken(token);
    return { token, user };
  },

  login: async (username: string, password: string): Promise<LoginResult> => {
    const response = await api.post<{ data: LoginResult }>('/auth/login', {
      username,
      password,
    });
    const result = response.data.data;
    if (isMfaChallenge(result)) return result;
    setToken(result.token);
    return { token: result.token, user: result.user };
  },

  /** Second sign-in step. The server accepts each mfaToken for one attempt only. */
  verifyMfa: async (mfaToken: string, code: string): Promise<AuthResponse> => {
    const response = await api.post<{ data: AuthResponse }>('/auth/mfa/verify', { mfaToken, code });
    const { token, user } = response.data.data;
    setToken(token);
    return { token, user };
  },

  getMfaStatus: async (): Promise<MfaStatus> => {
    const response = await api.get<{ data: MfaStatus }>('/auth/mfa/status');
    return response.data.data;
  },

  /** Creates a new candidate secret; MFA stays off until confirmMfa succeeds. */
  startMfa: async (): Promise<MfaEnrollment> => {
    const response = await api.post<{ data: MfaEnrollment }>('/auth/mfa/enroll');
    return response.data.data;
  },

  /** Turns MFA on and returns the recovery codes, which the server shows only once. */
  confirmMfa: async (code: string): Promise<string[]> => {
    const response = await api.post<{ data: Schemas['MfaEnrollConfirmResponse'] }>('/auth/mfa/enroll/confirm', { code });
    return response.data.data.recoveryCodes;
  },

  disableMfa: async (password: string): Promise<void> => {
    const response = await api.post<Schemas['SuccessEnvelope_CredentialChange']>('/auth/mfa/disable', { password });
    // Disabling ends every earlier session, this one included.
    const token = response.data.data?.token;
    if (token) setToken(token);
  },

  logout,

  getToken: (): string | null => {
    return accessToken;
  },

  setToken,

  getMe: async (): Promise<User> => {
    const response = await api.get<{ data: User }>('/auth/me');
    return response.data.data;
  },

  getUsers: async (): Promise<User[]> => {
    const response = await api.get<Schemas['SuccessEnvelope_UserListResponse']>('/auth/users');
    return response.data.data?.users ?? [];
  },

  createUser: async (username: string, password: string, role: 'admin' | 'viewer'): Promise<User> => {
    const response = await api.post<{ data: User }>('/auth/users', {
      username,
      password,
      role,
    });
    return response.data.data;
  },

  deleteUser: async (id: string): Promise<void> => {
    await api.delete(`/auth/users/${id}`);
  },

  // currentPassword is required by the backend when users change their own password.
  changePassword: async (id: string, password: string, currentPassword?: string): Promise<void> => {
    const response = await api.patch<Schemas['SuccessEnvelope_CredentialChange']>(
      `/auth/users/${id}/password`, currentPassword ? { password, currentPassword } : { password },
    );
    const token = response.data.data?.token;
    if (token) setToken(token);
  },

  updateUserRole: async (id: string, role: 'admin' | 'viewer'): Promise<User> => {
    const response = await api.patch<{ data: User }>(`/auth/users/${id}`, { role });
    return response.data.data;
  },
};

registerTokenAccessors(
  () => accessToken,
  (token: string) => authService.setToken(token),
);
