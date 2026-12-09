import { getDataSourceMode } from '../config';
import { ApiError, apiRequest, tokenStore } from '../lib/apiClient';
import { mockCurrentUser } from '../lib/mockData';
import { realtime } from '../lib/realtime';
import type { LoginResponse, UserProfile } from '../types/api';

// Matches backend-go / NestJS exact password policy
export const PASSWORD_RULES = [
  { id: 'length', label: '8+ chars', test: (v: string) => v.length >= 8 },
  { id: 'lower', label: 'a–z', test: (v: string) => /[a-z]/.test(v) },
  { id: 'upper', label: 'A–Z', test: (v: string) => /[A-Z]/.test(v) },
  { id: 'digit', label: '0–9', test: (v: string) => /\d/.test(v) },
] as const;

export function isPasswordValid(password: string): boolean {
  return PASSWORD_RULES.every((rule) => rule.test(password)) && password.length <= 128;
}

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

const mockRegisteredEmails = new Set<string>(['adaeze@afit.edu.ng']);

export interface LoginInput {
  email: string;
  password: string;
}

export interface RegisterInput {
  email: string;
  password: string;
  displayName?: string;
}

export interface RegisterResult {
  id: string;
  email: string;
  displayName: string | null;
  verificationStatus: 'UNVERIFIED';
}

export const authService = {
  async login(input: LoginInput): Promise<LoginResponse> {
    const email = input.email.trim().toLowerCase();

    if (getDataSourceMode() === 'mock') {
      await delay(320);
      if (!email || !input.password) {
        throw new ApiError(400, 'VALIDATION_ERROR', 'Enter both your email and password.');
      }
      if (input.password.length < 6) {
        throw new ApiError(
          401,
          'INVALID_CREDENTIALS',
          'Email or password is incorrect. Try the demo AFIT account or check your password.',
        );
      }

      const user: UserProfile = {
        ...mockCurrentUser,
        email,
        displayName:
          email === mockCurrentUser.email
            ? mockCurrentUser.displayName
            : email.split('@')[0].replace(/[._-]+/g, ' '),
      };
      const tokens = {
        accessToken: 'mock.access.jwt.token',
        refreshToken: 'mock-refresh-token-session',
      };
      tokenStore.setTokens(tokens);
      return { ...tokens, user };
    }

    const res = await apiRequest<LoginResponse>('/auth/login', {
      method: 'POST',
      skipAuth: true,
      body: { email, password: input.password },
    });
    tokenStore.setTokens({
      accessToken: res.accessToken,
      refreshToken: res.refreshToken,
    });
    realtime.connect(res.accessToken);
    return res;
  },

  async register(input: RegisterInput): Promise<RegisterResult> {
    const email = input.email.trim().toLowerCase();
    const displayName = input.displayName?.trim() || undefined;

    if (getDataSourceMode() === 'mock') {
      await delay(380);
      if (mockRegisteredEmails.has(email)) {
        throw new ApiError(
          409,
          'DUPLICATE_EMAIL',
          'An account with this email already exists. Try signing in instead.',
        );
      }
      if (!isPasswordValid(input.password)) {
        throw new ApiError(
          400,
          'WEAK_PASSWORD',
          'Password must be at least 8 characters with uppercase, lowercase, and a number.',
        );
      }
      mockRegisteredEmails.add(email);
      return {
        id: `u-mock-${Date.now()}`,
        email,
        displayName: displayName ?? null,
        verificationStatus: 'UNVERIFIED',
      };
    }

    return apiRequest<RegisterResult>('/auth/register', {
      method: 'POST',
      skipAuth: true,
      body: { email, password: input.password, displayName },
    });
  },

  async requestPasswordReset(email: string): Promise<void> {
    const normalized = email.trim().toLowerCase();
    if (getDataSourceMode() === 'mock') {
      await delay(300);
      return;
    }
    await apiRequest('/auth/password/reset/request', {
      method: 'POST',
      skipAuth: true,
      body: { email: normalized },
    });
  },

  async requestEmailVerification(email: string): Promise<void> {
    const normalized = email.trim().toLowerCase();
    if (getDataSourceMode() === 'mock') {
      await delay(300);
      return;
    }
    await apiRequest('/auth/email/verify/request', {
      method: 'POST',
      skipAuth: true,
      body: { email: normalized },
    });
  },

  async confirmEmailVerification(token: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(300);
      return;
    }
    await apiRequest('/auth/email/verify/confirm', {
      method: 'POST',
      skipAuth: true,
      body: { token },
    });
  },

  async logout(): Promise<void> {
    const refreshToken = tokenStore.getRefreshToken();
    if (getDataSourceMode() === 'live' && refreshToken) {
      await apiRequest('/auth/logout', {
        method: 'POST',
        skipAuth: true,
        body: { refreshToken },
      }).catch(() => undefined);
    }
    tokenStore.clear();
    realtime.disconnect();
  },
};
