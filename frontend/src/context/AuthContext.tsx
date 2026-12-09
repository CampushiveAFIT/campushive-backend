import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useState,
  type ReactNode,
} from 'react';
import { getDataSourceMode, setDataSourceMode, type DataSourceMode } from '../config';
import { apiRequest, refreshAccessToken, tokenStore } from '../lib/apiClient';
import { realtime } from '../lib/realtime';
import { authService } from '../services/authService';
import { universityService } from '../services/universityService';
import type { UniversityMembership, UserProfile } from '../types/api';

const MOCK_USER_STORAGE_KEY = 'campushive_mock_user';

interface AuthContextValue {
  user: UserProfile | null;
  university: UniversityMembership | null;
  bootstrapping: boolean;
  dataSource: DataSourceMode;
  setDataSource: (mode: DataSourceMode) => void;
  setSessionUser: (user: UserProfile) => Promise<void>;
  setUniversityMembership: (membership: UniversityMembership | null) => void;
  logout: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<UserProfile | null>(null);
  const [university, setUniversity] = useState<UniversityMembership | null>(null);
  const [bootstrapping, setBootstrapping] = useState(true);
  const [dataSource, setDataSourceState] = useState<DataSourceMode>(getDataSourceMode);

  const loadMembership = useCallback(async () => {
    const membership = await universityService.getMyUniversity();
    setUniversity(membership);
    return membership;
  }, []);

  useEffect(() => {
    tokenStore.onRevoked(() => {
      setUser(null);
      setUniversity(null);
      realtime.disconnect();
    });

    tokenStore.onRefreshed((token) => {
      if (getDataSourceMode() === 'live') {
        realtime.connect(token);
      }
    });

    let active = true;
    const bootstrap = async () => {
      try {
        if (getDataSourceMode() === 'mock') {
          const saved = window.sessionStorage.getItem(MOCK_USER_STORAGE_KEY);
          if (saved) {
            const parsed = JSON.parse(saved) as UserProfile;
            if (active) {
              setUser(parsed);
              await loadMembership();
            }
          }
        } else {
          const refreshed = await refreshAccessToken();
          if (refreshed) {
            const me = await apiRequest<UserProfile>('/users/me');
            if (active) {
              setUser(me);
              await loadMembership();
            }
          }
        }
      } catch {
        if (active) {
          setUser(null);
          setUniversity(null);
        }
      } finally {
        if (active) setBootstrapping(false);
      }
    };

    void bootstrap();
    return () => {
      active = false;
    };
  }, [loadMembership]);

  const setSessionUser = useCallback(
    async (nextUser: UserProfile) => {
      setUser(nextUser);
      if (getDataSourceMode() === 'mock') {
        window.sessionStorage.setItem(MOCK_USER_STORAGE_KEY, JSON.stringify(nextUser));
      }
      await loadMembership();
    },
    [loadMembership],
  );

  const logout = useCallback(async () => {
    await authService.logout();
    window.sessionStorage.removeItem(MOCK_USER_STORAGE_KEY);
    setUser(null);
    setUniversity(null);
  }, []);

  const setDataSource = useCallback((mode: DataSourceMode) => {
    setDataSourceMode(mode);
    setDataSourceState(mode);
  }, []);

  return (
    <AuthContext.Provider
      value={{
        user,
        university,
        bootstrapping,
        dataSource,
        setDataSource,
        setSessionUser,
        setUniversityMembership: setUniversity,
        logout,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error('useAuth must be used inside AuthProvider');
  }
  return ctx;
}
