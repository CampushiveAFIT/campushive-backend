import { config } from '../config';
import type { ApiEnvelope, AuthTokens } from '../types/api';

const REFRESH_TOKEN_KEY = 'campushive_refresh_token';

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly details?: Record<string, unknown>;

  constructor(
    status: number,
    code: string,
    message: string,
    details?: Record<string, unknown>,
  ) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

// Access token lives strictly in memory (never localStorage)
let accessTokenMemory: string | null = null;
let refreshInFlight: Promise<string | null> | null = null;
let onSessionRevoked: (() => void) | null = null;
let onTokenRefreshed: ((token: string) => void) | null = null;

export const tokenStore = {
  getAccessToken(): string | null {
    return accessTokenMemory;
  },
  getRefreshToken(): string | null {
    if (typeof window === 'undefined') return null;
    return window.sessionStorage.getItem(REFRESH_TOKEN_KEY);
  },
  setTokens(tokens: AuthTokens): void {
    accessTokenMemory = tokens.accessToken;
    if (typeof window !== 'undefined') {
      window.sessionStorage.setItem(REFRESH_TOKEN_KEY, tokens.refreshToken);
    }
    onTokenRefreshed?.(tokens.accessToken);
  },
  clear(): void {
    accessTokenMemory = null;
    if (typeof window !== 'undefined') {
      window.sessionStorage.removeItem(REFRESH_TOKEN_KEY);
    }
  },
  onRevoked(handler: () => void): void {
    onSessionRevoked = handler;
  },
  onRefreshed(handler: (token: string) => void): void {
    onTokenRefreshed = handler;
  },
};

/**
 * Single-flight refresh lock.
 * Because backend-go revokes the entire token family on refresh-token replay,
 * concurrent 401s must await one shared /auth/refresh call.
 */
export async function refreshAccessToken(): Promise<string | null> {
  if (refreshInFlight) return refreshInFlight;

  const refreshToken = tokenStore.getRefreshToken();
  if (!refreshToken) return null;

  refreshInFlight = (async () => {
    try {
      const res = await fetch(`${config.apiBaseUrl}/auth/refresh`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ refreshToken }),
      });

      const body = (await res.json().catch(() => null)) as ApiEnvelope<AuthTokens> | null;

      if (!res.ok || !body || !body.success) {
        const code = body && !body.success ? body.error.code : 'UNAUTHORIZED';
        tokenStore.clear();
        if (code === 'REVOKED_TOKEN' || res.status === 401) {
          onSessionRevoked?.();
        }
        return null;
      }

      tokenStore.setTokens(body.data);
      return body.data.accessToken;
    } catch {
      return null;
    } finally {
      refreshInFlight = null;
    }
  })();

  return refreshInFlight;
}

export interface RequestOptions extends Omit<RequestInit, 'body'> {
  body?: unknown;
  skipAuth?: boolean;
  query?: Record<string, string | number | boolean | undefined | null>;
}

function buildUrl(
  path: string,
  query?: RequestOptions['query'],
): string {
  const normalized = path.startsWith('/') ? path : `/${path}`;
  const url = new URL(`${config.apiBaseUrl}${normalized}`);
  if (query) {
    for (const [k, v] of Object.entries(query)) {
      if (v !== undefined && v !== null && v !== '') {
        url.searchParams.set(k, String(v));
      }
    }
  }
  return url.toString();
}

export async function apiRequest<T>(
  path: string,
  options: RequestOptions = {},
  _retried = false,
): Promise<T> {
  const { body, skipAuth = false, query, headers: customHeaders, ...rest } = options;
  const headers = new Headers(customHeaders);

  if (body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  if (!skipAuth) {
    const token = tokenStore.getAccessToken();
    if (token) {
      headers.set('Authorization', `Bearer ${token}`);
    }
  }

  const res = await fetch(buildUrl(path, query), {
    ...rest,
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });

  if (res.status === 401 && !skipAuth && !_retried) {
    const newToken = await refreshAccessToken();
    if (newToken) {
      return apiRequest<T>(path, options, true);
    }
  }

  const payload = (await res.json().catch(() => null)) as ApiEnvelope<T> | null;

  if (!res.ok || !payload || !payload.success) {
    const err = payload && !payload.success ? payload.error : null;
    throw new ApiError(
      res.status,
      err?.code ?? 'INTERNAL_ERROR',
      err?.message ?? `Request failed with status ${res.status}`,
      err?.details,
    );
  }

  return payload.data;
}
