export type DataSourceMode = 'mock' | 'live';

const DATA_SOURCE_STORAGE_KEY = 'campushive_data_source';

/**
 * Zero-.env runtime configuration.
 * Works locally out of the box with no .env file required.
 * Optional VITE_* overrides still work when deploying.
 */
export const config = {
  apiBaseUrl:
    (import.meta.env.VITE_API_URL as string | undefined)?.replace(/\/$/, '') ??
    'http://localhost:3000/api/v1',
  wsOrigin:
    (import.meta.env.VITE_WS_URL as string | undefined)?.replace(/\/$/, '') ??
    'http://localhost:3000',
  defaultDataSource:
    ((import.meta.env.VITE_DATA_SOURCE as DataSourceMode | undefined) ?? 'mock') as DataSourceMode,
};

export function getDataSourceMode(): DataSourceMode {
  if (typeof window === 'undefined') return config.defaultDataSource;
  const saved = window.localStorage.getItem(DATA_SOURCE_STORAGE_KEY);
  if (saved === 'mock' || saved === 'live') return saved;
  return config.defaultDataSource;
}

export function setDataSourceMode(mode: DataSourceMode): void {
  if (typeof window === 'undefined') return;
  window.localStorage.setItem(DATA_SOURCE_STORAGE_KEY, mode);
}
