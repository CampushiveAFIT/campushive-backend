import { useState, type FormEvent } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Check, GraduationCap, LogOut } from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import {
  enableWebPush,
  getNotificationPermission,
} from '../lib/pwa';
import { PASSWORD_RULES } from '../services/authService';
import { userService } from '../services/userService';
import type { NotificationPreferences } from '../types/api';
import { AppShell } from '../components/layout/AppShell';
import { RetroButton } from '../components/retro/RetroButton';
import { RetroInput } from '../components/retro/RetroInput';
import { RetroWindow } from '../components/retro/RetroWindow';

type SettingsTab = 'profile' | 'campus' | 'security' | 'notifications';

export function SettingsPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { user, university, setSessionUser, logout, dataSource } = useAuth();

  const [tab, setTab] = useState<SettingsTab>('profile');

  // Profile state
  const [displayName, setDisplayName] = useState(user?.displayName ?? '');
  const [bio, setBio] = useState(user?.bio ?? '');
  const [avatarUrl, setAvatarUrl] = useState(user?.avatarUrl ?? '');
  const [profileStatus, setProfileStatus] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  // Security state
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [securityError, setSecurityError] = useState<string | null>(null);
  const [pushPerm, setPushPerm] = useState(getNotificationPermission);

  // Notification preferences
  const { data: prefs } = useQuery({
    queryKey: ['notification-prefs', dataSource],
    queryFn: () => userService.getNotificationPreferences(),
    enabled: tab === 'notifications',
  });

  const handleSaveProfile = async (e: FormEvent) => {
    e.preventDefault();
    if (!user) return;
    setSaving(true);
    setProfileStatus(null);
    try {
      const updated = await userService.updateProfile(
        { displayName, bio, avatarUrl: avatarUrl || undefined },
        user,
      );
      await setSessionUser(updated);
      setProfileStatus('Profile updated');
    } finally {
      setSaving(false);
    }
  };

  const handleChangePassword = async (e: FormEvent) => {
    e.preventDefault();
    setSecurityError(null);
    setSaving(true);
    try {
      await userService.changePassword(currentPassword, newPassword);
      // Backend invalidates all sessions on password change -> force re-login
      await logout();
      navigate('/login', { replace: true });
    } catch (err) {
      setSecurityError(
        err instanceof Error ? err.message : 'Could not update password.',
      );
    } finally {
      setSaving(false);
    }
  };

  const handleTogglePref = async (
    key: keyof Omit<NotificationPreferences, 'userId'>,
  ) => {
    if (!prefs) return;
    await userService.updateNotificationPreferences({ [key]: !prefs[key] });
    await queryClient.invalidateQueries({ queryKey: ['notification-prefs'] });
  };

  return (
    <AppShell>
      <div className="space-y-5">
        {/* Settings Pill Tabs */}
        <div className="flex items-center gap-2 flex-wrap" role="tablist">
          {(
            [
              { id: 'profile', label: 'Profile' },
              { id: 'campus', label: 'Campus' },
              { id: 'security', label: 'Security' },
              { id: 'notifications', label: 'Notifications' },
            ] as const
          ).map((item) => {
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setTab(item.id)}
                className={`retro-press inline-flex items-center rounded-full border-2 border-black px-4 py-1.5 text-sm font-bold cursor-pointer active:scale-95 ${
                  active
                    ? 'bg-black text-brand-lime shadow-[3px_3px_0px_#5FC935]'
                    : 'bg-white text-black shadow-[2px_2px_0px_#000000] hover:bg-surface-tint'
                }`}
              >
                {item.label}
              </button>
            );
          })}
        </div>

        {/* Profile Tab */}
        {tab === 'profile' && (
          <RetroWindow
            title="Profile settings"
            barTone="deep"
            shadow="md"
            bodyClassName="p-6"
          >
            <form onSubmit={handleSaveProfile} className="space-y-4">
              {profileStatus && (
                <div className="rounded-lg border-2 border-black bg-brand-lime px-3.5 py-2 text-xs font-bold">
                  {profileStatus}
                </div>
              )}

              <RetroInput
                label="Display name"
                maxLength={120}
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
              />

              <div className="space-y-1.5">
                <label htmlFor="settings-bio" className="block text-xs font-bold">
                  Bio
                </label>
                <textarea
                  id="settings-bio"
                  rows={3}
                  maxLength={500}
                  value={bio}
                  onChange={(e) => setBio(e.target.value)}
                  className="w-full rounded-lg border-2 border-black bg-white p-3 text-sm font-medium focus:bg-surface-tint focus:shadow-[3px_3px_0px_#000000] focus:outline-none"
                />
              </div>

              <RetroInput
                label="Avatar URL"
                type="url"
                hint="Optional"
                placeholder="https://..."
                value={avatarUrl}
                onChange={(e) => setAvatarUrl(e.target.value)}
              />

              <RetroButton type="submit" variant="primary" loading={saving}>
                Save profile
              </RetroButton>
            </form>
          </RetroWindow>
        )}

        {/* Campus Identity Tab */}
        {tab === 'campus' && (
          <RetroWindow
            title="Campus identity"
            barTone="lime"
            shadow="md"
            bodyClassName="p-6 space-y-4"
          >
            <div className="rounded-xl border-2 border-black bg-surface-tint p-4 flex items-center justify-between gap-4 flex-wrap">
              <div className="flex items-center gap-3 min-w-0">
                <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border-2 border-black bg-brand-deep">
                  <GraduationCap className="h-5 w-5" aria-hidden="true" />
                </span>
                <div className="min-w-0">
                  <p className="font-bold text-sm text-black truncate">
                    {university?.university?.name ?? 'No campus selected'}
                  </p>
                  {university?.university?.domain && (
                    <p className="font-mono text-xs text-ink-muted">
                      @{university.university.domain}
                    </p>
                  )}
                </div>
              </div>

              <Link to="/onboarding/university">
                <RetroButton variant="primary" className="py-2 px-3.5 text-xs">
                  Switch campus
                </RetroButton>
              </Link>
            </div>
          </RetroWindow>
        )}

        {/* Security Tab */}
        {tab === 'security' && (
          <RetroWindow
            title="Change password"
            barTone="black"
            shadow="md"
            bodyClassName="p-6 space-y-5"
          >
            {securityError && (
              <div
                role="alert"
                className="rounded-lg border-2 border-black bg-danger-bg px-3.5 py-2 text-xs font-bold text-danger"
              >
                {securityError}
              </div>
            )}

            <form onSubmit={handleChangePassword} className="space-y-4">
              <RetroInput
                label="Current password"
                type="password"
                required
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
              />

              <div className="space-y-2">
                <RetroInput
                  label="New password"
                  type="password"
                  required
                  value={newPassword}
                  onChange={(e) => setNewPassword(e.target.value)}
                />
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-1.5">
                  {PASSWORD_RULES.map((rule) => {
                    const met = rule.test(newPassword);
                    return (
                      <div
                        key={rule.id}
                        className={`flex items-center justify-center gap-1 rounded-md border-[1.5px] border-black px-2 py-1 font-mono text-[11px] font-bold ${
                          met ? 'bg-brand-lime text-black' : 'bg-white text-black/55'
                        }`}
                      >
                        {met && <Check className="h-3 w-3 stroke-[3]" aria-hidden="true" />}
                        <span>{rule.label}</span>
                      </div>
                    );
                  })}
                </div>
              </div>

              <RetroButton type="submit" variant="primary" loading={saving}>
                Update password
              </RetroButton>
            </form>

            <div className="pt-4 border-t-2 border-black flex items-center justify-between">
              <span className="text-sm font-bold">Session</span>
              <RetroButton
                variant="white"
                onClick={async () => {
                  await logout();
                  navigate('/login', { replace: true });
                }}
                icon={<LogOut className="h-4 w-4" aria-hidden="true" />}
                className="py-2 px-3.5 text-xs"
              >
                Sign out
              </RetroButton>
            </div>
          </RetroWindow>
        )}

        {/* Notification Preferences Tab */}
        {tab === 'notifications' && (
          <RetroWindow
            title="Notification preferences"
            barTone="deep"
            shadow="md"
            bodyClassName="divide-y-2 divide-black/15"
          >
            <div className="px-6 py-4 flex items-center justify-between gap-4 bg-surface-tint">
              <span className="font-bold text-sm text-black">
                Device notifications
              </span>
              {pushPerm === 'granted' ? (
                <span className="rounded-full border-2 border-black bg-brand-lime px-3 py-1 font-mono text-xs font-bold">
                  Enabled
                </span>
              ) : pushPerm === 'unsupported' ? (
                <span className="font-mono text-xs text-ink-muted">
                  Add to Home Screen first
                </span>
              ) : (
                <RetroButton
                  variant="primary"
                  onClick={async () => {
                    const res = await enableWebPush();
                    setPushPerm(res.permission);
                  }}
                  className="py-1.5 px-3 text-xs"
                >
                  Enable alerts
                </RetroButton>
              )}
            </div>

            {(
              [
                { key: 'likesEnabled', label: 'Post likes' },
                { key: 'commentsEnabled', label: 'Comments & replies' },
                { key: 'followsEnabled', label: 'New followers' },
                { key: 'eventUpdatesEnabled', label: 'Event updates & cancellations' },
              ] as const
            ).map((item) => {
              const on = prefs ? prefs[item.key] : true;
              return (
                <div
                  key={item.key}
                  className="px-6 py-4 flex items-center justify-between gap-4"
                >
                  <span className="font-bold text-sm text-black">{item.label}</span>
                  <button
                    type="button"
                    role="switch"
                    aria-checked={on}
                    onClick={() => handleTogglePref(item.key)}
                    className={`relative h-7 w-12 rounded-full border-2 border-black transition-colors cursor-pointer ${
                      on ? 'bg-brand-vibrant' : 'bg-surface-subtle'
                    }`}
                  >
                    <span
                      className={`block h-5 w-5 rounded-full border-2 border-black bg-white transition-transform ${
                        on ? 'translate-x-5' : 'translate-x-0.5'
                      }`}
                    />
                  </button>
                </div>
              );
            })}
          </RetroWindow>
        )}
      </div>
    </AppShell>
  );
}
