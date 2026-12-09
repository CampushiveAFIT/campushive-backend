import { useState, type FormEvent } from 'react';
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Ban,
  Check,
  GraduationCap,
  LogOut,
  MessageSquare,
  UserCheck,
  UserPlus,
} from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { useConfirm } from '../context/ConfirmContext';
import { mockUsers } from '../lib/mockData';
import { enableWebPush, getNotificationPermission } from '../lib/pwa';
import { PASSWORD_RULES } from '../services/authService';
import { feedService } from '../services/feedService';
import { messagingService } from '../services/messagingService';
import { userService } from '../services/userService';
import type { NotificationPreferences, UserSummary } from '../types/api';
import { AppShell } from '../components/layout/AppShell';
import { PostCard } from '../components/feed/PostCard';
import { RetroButton } from '../components/retro/RetroButton';
import { RetroInput } from '../components/retro/RetroInput';
import { RetroWindow } from '../components/retro/RetroWindow';

type ProfileTab = 'posts' | 'followers' | 'following' | 'settings';

function getInitials(name?: string | null): string {
  return (name || 'CH')
    .split(/\s+/)
    .slice(0, 2)
    .map((s) => s[0]?.toUpperCase() ?? '')
    .join('');
}

export function ProfilePage() {
  const { id: paramId } = useParams();
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const queryClient = useQueryClient();
  const {
    user: currentUser,
    university,
    setSessionUser,
    logout,
    dataSource,
    setDataSource,
  } = useAuth();

  const targetId = paramId ?? currentUser?.id ?? '';
  const isSelf = !paramId || paramId === currentUser?.id;

  const stateUser = (location.state as { user?: UserSummary } | null)?.user;
  const mockMatch = Object.values(mockUsers).find((u) => u.id === targetId);

  const profileUser: UserSummary =
    isSelf && currentUser
      ? currentUser
      : stateUser ??
        mockMatch ?? {
          id: targetId,
          displayName: 'Campus Student',
          avatarUrl: null,
          bio: null,
        };

  const initialTabParam = searchParams.get('tab');
  const [tab, setTab] = useState<ProfileTab>(
    isSelf && initialTabParam === 'settings' ? 'settings' : 'posts',
  );
  const [following, setFollowing] = useState(() =>
    userService.isFollowingMock(targetId),
  );
  const [blocked, setBlocked] = useState(() =>
    userService.isBlockedMock(targetId),
  );
  const [busy, setBusy] = useState(false);

  // Merged Settings state (for self)
  const [editDisplayName, setEditDisplayName] = useState(
    currentUser?.displayName ?? '',
  );
  const [editBio, setEditBio] = useState(currentUser?.bio ?? '');
  const [editAvatarUrl, setEditAvatarUrl] = useState(currentUser?.avatarUrl ?? '');
  const [profileStatus, setProfileStatus] = useState<string | null>(null);
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [securityError, setSecurityError] = useState<string | null>(null);
  const [pushPerm, setPushPerm] = useState(getNotificationPermission);

  const { data: posts = [], isLoading: loadingPosts } = useQuery({
    queryKey: ['user-posts', targetId, dataSource],
    queryFn: () => userService.getUserPosts(targetId),
    enabled: Boolean(targetId) && tab === 'posts',
  });

  const { data: followers = [] } = useQuery({
    queryKey: ['user-followers', targetId, dataSource],
    queryFn: () => userService.getFollowers(targetId),
    enabled: Boolean(targetId) && tab === 'followers',
  });

  const { data: followingList = [] } = useQuery({
    queryKey: ['user-following', targetId, dataSource],
    queryFn: () => userService.getFollowing(targetId),
    enabled: Boolean(targetId) && tab === 'following',
  });

  const { data: prefs } = useQuery({
    queryKey: ['notification-prefs', dataSource],
    queryFn: () => userService.getNotificationPreferences(),
    enabled: isSelf && tab === 'settings',
  });

  const switchTab = (next: ProfileTab) => {
    setTab(next);
    if (next === 'settings') {
      setSearchParams({ tab: 'settings' }, { replace: true });
    } else if (searchParams.has('tab')) {
      setSearchParams({}, { replace: true });
    }
  };

  const handleToggleFollow = async () => {
    setBusy(true);
    try {
      if (following) {
        await userService.unfollow(targetId);
        setFollowing(false);
      } else {
        await userService.follow(targetId);
        setFollowing(true);
      }
      await queryClient.invalidateQueries({ queryKey: ['user-followers', targetId] });
    } finally {
      setBusy(false);
    }
  };

  const handleToggleBlock = async () => {
    if (!blocked) {
      const ok = await confirm({
        title: `Block ${displayName}?`,
        message: 'They will be unfollowed and unable to message or see your posts.',
        confirmLabel: 'Block',
      });
      if (!ok) return;
    }
    setBusy(true);
    try {
      if (blocked) {
        await userService.unblock(targetId);
        setBlocked(false);
      } else {
        await userService.block(targetId);
        setBlocked(true);
        setFollowing(false);
      }
    } finally {
      setBusy(false);
    }
  };

  const handleSignOut = async () => {
    const ok = await confirm({
      title: 'Sign out of Campus Hive?',
      confirmLabel: 'Sign out',
      tone: 'primary',
    });
    if (!ok) return;
    await logout();
    navigate('/login', { replace: true });
  };

  const handleMessage = async () => {
    setBusy(true);
    try {
      const conv = await messagingService.getOrCreateDirect(targetId);
      navigate(`/messages/${conv.id}`);
    } finally {
      setBusy(false);
    }
  };

  const handleSaveProfile = async (e: FormEvent) => {
    e.preventDefault();
    if (!currentUser) return;
    setBusy(true);
    setProfileStatus(null);
    try {
      const updated = await userService.updateProfile(
        {
          displayName: editDisplayName,
          bio: editBio,
          avatarUrl: editAvatarUrl || undefined,
        },
        currentUser,
      );
      await setSessionUser(updated);
      setProfileStatus('Saved');
    } finally {
      setBusy(false);
    }
  };

  const handleChangePassword = async (e: FormEvent) => {
    e.preventDefault();
    setSecurityError(null);
    setBusy(true);
    try {
      await userService.changePassword(currentPassword, newPassword);
      await logout();
      navigate('/login', { replace: true });
    } catch (err) {
      setSecurityError(
        err instanceof Error ? err.message : 'Could not update password.',
      );
    } finally {
      setBusy(false);
    }
  };

  const handleTogglePref = async (
    key: keyof Omit<NotificationPreferences, 'userId'>,
  ) => {
    if (!prefs) return;
    await userService.updateNotificationPreferences({ [key]: !prefs[key] });
    await queryClient.invalidateQueries({ queryKey: ['notification-prefs'] });
  };

  const displayName = profileUser.displayName ?? 'Campus Student';

  const tabs: Array<{ id: ProfileTab; label: string }> = [
    { id: 'posts', label: 'Posts' },
    { id: 'followers', label: 'Followers' },
    { id: 'following', label: 'Following' },
    ...(isSelf ? [{ id: 'settings' as const, label: 'Settings' }] : []),
  ];

  return (
    <AppShell hideHeader>
      <div className="space-y-5 min-w-0">
        {/* Profile Header Card */}
        <section className="overflow-hidden rounded-xl border-2 border-black bg-white shadow-[5px_5px_0px_#000000]">
          <div className="p-5 sm:p-6 flex items-start justify-between gap-4 flex-wrap">
            <div className="flex items-start gap-4 min-w-0">
              <div className="relative h-16 w-16 shrink-0 flex items-center justify-center select-none">
                <svg
                  viewBox="0 0 44 44"
                  className="absolute inset-0 h-full w-full drop-shadow-[2px_2px_0px_#000000]"
                  aria-hidden="true"
                >
                  <polygon
                    points="22,2 40,12 40,32 22,42 4,32 4,12"
                    fill="#000000"
                    stroke="#000000"
                    strokeWidth="2.4"
                    strokeLinejoin="round"
                  />
                </svg>
                <span className="relative z-10 font-display text-base text-brand-lime">
                  {getInitials(displayName)}
                </span>
              </div>

              <div className="min-w-0 space-y-1.5">
                <h1 className="font-display text-2xl leading-tight tracking-[-0.02em] text-black">
                  {displayName}
                </h1>
                {profileUser.bio && (
                  <p className="text-sm font-medium text-ink-muted max-w-lg leading-relaxed">
                    {profileUser.bio}
                  </p>
                )}
              </div>
            </div>

            {/* Profile Actions */}
            {isSelf ? (
              <button
                type="button"
                onClick={handleSignOut}
                aria-label="Sign out"
                className="retro-press inline-flex items-center gap-1.5 rounded-full border-2 border-black bg-white px-3.5 py-1.5 text-xs font-bold shadow-[2px_2px_0px_#000000] hover:bg-danger-bg hover:text-danger cursor-pointer"
              >
                <LogOut className="h-3.5 w-3.5" aria-hidden="true" />
                <span>Sign out</span>
              </button>
            ) : (
              <div className="flex items-center gap-2 flex-wrap">
                {!blocked && (
                  <>
                    <RetroButton
                      variant={following ? 'white' : 'primary'}
                      loading={busy}
                      onClick={handleToggleFollow}
                      icon={
                        following ? (
                          <UserCheck className="h-4 w-4" aria-hidden="true" />
                        ) : (
                          <UserPlus className="h-4 w-4" aria-hidden="true" />
                        )
                      }
                      className="py-2 px-3.5 text-xs"
                    >
                      {following ? 'Following' : 'Follow'}
                    </RetroButton>

                    <RetroButton
                      variant="lime"
                      loading={busy}
                      onClick={handleMessage}
                      icon={<MessageSquare className="h-4 w-4" aria-hidden="true" />}
                      className="py-2 px-3.5 text-xs"
                    >
                      Message
                    </RetroButton>
                  </>
                )}

                <RetroButton
                  variant="white"
                  loading={busy}
                  onClick={handleToggleBlock}
                  icon={<Ban className="h-4 w-4 text-danger" aria-hidden="true" />}
                  className="py-2 px-3 text-xs text-danger border-danger"
                >
                  {blocked ? 'Unblock' : 'Block'}
                </RetroButton>
              </div>
            )}
          </div>

          <div className="bg-black text-white px-5 sm:px-6 py-2.5 flex items-center justify-between gap-3 text-xs font-mono font-bold flex-wrap">
            {isSelf && university?.university ? (
              <Link
                to={`/universities/${university.university.slug}`}
                className="inline-flex items-center gap-1.5 text-brand-lime hover:underline"
              >
                <GraduationCap className="h-3.5 w-3.5" aria-hidden="true" />
                {university.university.name}
              </Link>
            ) : (
              <span className="text-brand-lime">Campus Hive member</span>
            )}
            {isSelf && currentUser?.email && (
              <span className="text-white/75 truncate">{currentUser.email}</span>
            )}
          </div>
        </section>

        {/* Floating Pill Tabs (Merged Profile + Settings) */}
        <div className="flex items-center gap-2 flex-wrap" role="tablist">
          {tabs.map((item) => {
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => switchTab(item.id)}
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

        {/* Posts Tab */}
        {tab === 'posts' && (
          <div className="space-y-5">
            {loadingPosts ? (
              <div className="h-44 rounded-xl border-2 border-black/25 bg-white animate-pulse" />
            ) : posts.length === 0 ? (
              <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
                <p className="font-display text-lg">No posts yet</p>
              </div>
            ) : (
              posts.map((post) => (
                <PostCard
                  key={post.id}
                  post={post}
                  currentUserId={currentUser?.id}
                  onToggleLike={async (postId, liked) => {
                    await feedService.toggleLike(postId, liked);
                    await queryClient.invalidateQueries({
                      queryKey: ['user-posts', targetId],
                    });
                  }}
                  onDelete={
                    isSelf
                      ? async (postId) => {
                          await feedService.deletePost(postId);
                          await queryClient.invalidateQueries({
                            queryKey: ['user-posts', targetId],
                          });
                        }
                      : undefined
                  }
                />
              ))
            )}
          </div>
        )}

        {/* Followers / Following Lists */}
        {(tab === 'followers' || tab === 'following') && (
          <div className="space-y-3">
            {(tab === 'followers' ? followers : followingList).length === 0 ? (
              <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
                <p className="font-display text-lg">
                  {tab === 'followers' ? 'No followers yet' : 'Not following anyone yet'}
                </p>
              </div>
            ) : (
              (tab === 'followers' ? followers : followingList).map((person) => (
                <Link
                  key={person.id}
                  to={`/users/${person.id}`}
                  state={{ user: person }}
                  className="retro-card-interactive rounded-xl border-2 border-black bg-white p-4 shadow-[4px_4px_0px_#000000] flex items-center gap-3"
                >
                  <div className="h-10 w-10 shrink-0 rounded-lg border-2 border-black bg-black text-brand-lime font-display text-xs flex items-center justify-center">
                    {getInitials(person.displayName)}
                  </div>
                  <div className="min-w-0">
                    <p className="font-bold text-sm text-black truncate">
                      {person.displayName ?? 'Student'}
                    </p>
                    {person.bio && (
                      <p className="text-xs text-ink-muted truncate">{person.bio}</p>
                    )}
                  </div>
                </Link>
              ))
            )}
          </div>
        )}

        {/* Merged Settings Tab (Self Only) */}
        {tab === 'settings' && isSelf && (
          <div className="space-y-5">
            {/* Edit Profile */}
            <RetroWindow
              title="Edit profile"
              barTone="deep"
              shadow="md"
              bodyClassName="p-5 sm:p-6"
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
                  value={editDisplayName}
                  onChange={(e) => setEditDisplayName(e.target.value)}
                />

                <div className="space-y-1.5">
                  <label htmlFor="merged-bio" className="block text-xs font-bold">
                    Bio
                  </label>
                  <textarea
                    id="merged-bio"
                    rows={3}
                    maxLength={500}
                    value={editBio}
                    onChange={(e) => setEditBio(e.target.value)}
                    className="w-full rounded-lg border-2 border-black bg-white p-3 text-base sm:text-sm font-medium focus:bg-surface-tint focus:outline-none"
                  />
                </div>

                <RetroInput
                  label="Avatar URL"
                  type="url"
                  hint="Optional"
                  placeholder="https://..."
                  value={editAvatarUrl}
                  onChange={(e) => setEditAvatarUrl(e.target.value)}
                />

                <RetroButton type="submit" variant="primary" loading={busy}>
                  Save profile
                </RetroButton>
              </form>
            </RetroWindow>

            {/* Campus & Data Source */}
            <RetroWindow
              title="Campus & connection"
              barTone="lime"
              shadow="md"
              bodyClassName="p-5 sm:p-6 space-y-4"
            >
              <div className="flex items-center justify-between gap-3 flex-wrap">
                <span className="font-bold text-sm">
                  {university?.university?.name ?? 'No campus selected'}
                </span>
                <Link to="/onboarding/university">
                  <RetroButton variant="white" className="py-1.5 px-3 text-xs">
                    Switch campus
                  </RetroButton>
                </Link>
              </div>

              <div className="pt-3 border-t-2 border-black/15 flex items-center justify-between gap-3 flex-wrap">
                <span className="font-bold text-sm">Backend mode</span>
                <div
                  className="inline-flex rounded-full border-2 border-black bg-surface-subtle p-0.5"
                  role="group"
                  aria-label="Data source mode"
                >
                  <button
                    type="button"
                    onClick={() => setDataSource('mock')}
                    className={`rounded-full px-3 py-1 font-mono text-xs font-bold cursor-pointer ${
                      dataSource === 'mock' ? 'bg-black text-white' : 'text-black'
                    }`}
                  >
                    Mock
                  </button>
                  <button
                    type="button"
                    onClick={() => setDataSource('live')}
                    className={`rounded-full px-3 py-1 font-mono text-xs font-bold cursor-pointer ${
                      dataSource === 'live' ? 'bg-brand-deep text-black' : 'text-black'
                    }`}
                  >
                    Live Go
                  </button>
                </div>
              </div>
            </RetroWindow>

            {/* Notifications & Push */}
            <RetroWindow
              title="Notifications"
              barTone="deep"
              shadow="md"
              bodyClassName="divide-y-2 divide-black/15"
            >
              <div className="px-5 py-4 flex items-center justify-between gap-4 bg-surface-tint">
                <span className="font-bold text-sm text-black">
                  Device alerts
                </span>
                {pushPerm === 'granted' ? (
                  <span className="rounded-full border-2 border-black bg-brand-lime px-3 py-1 font-mono text-xs font-bold">
                    Enabled
                  </span>
                ) : pushPerm === 'unsupported' ? (
                  <span className="font-mono text-xs text-ink-muted">
                    Add to Home Screen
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
                  { key: 'eventUpdatesEnabled', label: 'Event updates' },
                ] as const
              ).map((item) => {
                const on = prefs ? prefs[item.key] : true;
                return (
                  <div
                    key={item.key}
                    className="px-5 py-3.5 flex items-center justify-between gap-4"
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

            {/* Security & Sign Out */}
            <RetroWindow
              title="Security"
              barTone="black"
              shadow="md"
              bodyClassName="p-5 sm:p-6 space-y-5"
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

                <RetroButton type="submit" variant="primary" loading={busy}>
                  Update password
                </RetroButton>
              </form>

              <div className="pt-4 border-t-2 border-black flex items-center justify-between">
                <span className="text-sm font-bold">Session</span>
                <RetroButton
                  variant="white"
                  onClick={handleSignOut}
                  icon={<LogOut className="h-4 w-4" aria-hidden="true" />}
                  className="py-2 px-3.5 text-xs"
                >
                  Sign out
                </RetroButton>
              </div>
            </RetroWindow>
          </div>
        )}
      </div>
    </AppShell>
  );
}
