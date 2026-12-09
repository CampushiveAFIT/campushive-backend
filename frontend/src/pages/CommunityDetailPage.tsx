import { useState, type FormEvent } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowLeft,
  Calendar,
  MapPin,
  Shield,
  Trash2,
  UserMinus,
  Users,
} from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { useConfirm } from '../context/ConfirmContext';
import { communityService } from '../services/communityService';
import { feedService } from '../services/feedService';
import type { CommunityRole, CommunityVisibility } from '../types/api';
import { AppShell } from '../components/layout/AppShell';
import { PostCard } from '../components/feed/PostCard';
import { RetroButton } from '../components/retro/RetroButton';
import { RetroInput } from '../components/retro/RetroInput';
import { RetroWindow } from '../components/retro/RetroWindow';

type DetailTab = 'posts' | 'events' | 'members' | 'manage';

function formatLabel(raw: string): string {
  return raw.charAt(0) + raw.slice(1).toLowerCase();
}

export function CommunityDetailPage() {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const queryClient = useQueryClient();
  const { user, dataSource } = useAuth();

  const [activeTab, setActiveTab] = useState<DetailTab>('posts');
  const [actionBusy, setActionBusy] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  // Edit form state (populated lazily on Manage tab)
  const [editName, setEditName] = useState('');
  const [editDescription, setEditDescription] = useState('');
  const [editVisibility, setEditVisibility] =
    useState<CommunityVisibility>('UNIVERSITY');
  const [editInitialized, setEditInitialized] = useState(false);

  const { data: detail, isLoading } = useQuery({
    queryKey: ['community', id, dataSource],
    queryFn: () => communityService.getDetail(id),
    enabled: Boolean(id),
  });

  const community = detail?.community;
  const myMembership = detail?.myMembership;
  const isOwner = myMembership?.role === 'OWNER';
  const canModerate = isOwner || myMembership?.role === 'MODERATOR';

  if (community && !editInitialized) {
    setEditName(community.name);
    setEditDescription(community.description ?? '');
    setEditVisibility(community.visibility);
    setEditInitialized(true);
  }

  const { data: posts = [] } = useQuery({
    queryKey: ['community-posts', id, dataSource],
    queryFn: () => communityService.listPosts(id),
    enabled: Boolean(id) && activeTab === 'posts',
  });

  const { data: events = [] } = useQuery({
    queryKey: ['community-events', id, dataSource],
    queryFn: () => communityService.listEvents(id),
    enabled: Boolean(id) && activeTab === 'events',
  });

  const { data: members = [] } = useQuery({
    queryKey: ['community-members', id, dataSource],
    queryFn: () => communityService.listMembers(id),
    enabled: Boolean(id) && activeTab === 'members',
  });

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['community', id] }),
      queryClient.invalidateQueries({ queryKey: ['community-members', id] }),
      queryClient.invalidateQueries({ queryKey: ['community-posts', id] }),
      queryClient.invalidateQueries({ queryKey: ['communities'] }),
    ]);
  };

  const handleJoinLeave = async () => {
    if (!id) return;
    if (myMembership) {
      const ok = await confirm({
        title: `Leave ${community?.name ?? 'community'}?`,
        confirmLabel: 'Leave',
      });
      if (!ok) return;
    }
    setActionError(null);
    setActionBusy(true);
    try {
      if (myMembership) {
        await communityService.leave(id);
      } else {
        await communityService.join(id);
      }
      await refreshAll();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : 'Action failed.');
    } finally {
      setActionBusy(false);
    }
  };

  const handleRoleToggle = async (
    targetUserId: string,
    currentRole: CommunityRole,
  ) => {
    if (!id || currentRole === 'OWNER') return;
    const nextRole = currentRole === 'MODERATOR' ? 'MEMBER' : 'MODERATOR';
    await communityService.updateMemberRole(id, targetUserId, nextRole);
    await refreshAll();
  };

  const handleBan = async (targetUserId: string) => {
    if (!id) return;
    const ok = await confirm({
      title: 'Remove member?',
      message: 'They will be banned from rejoining this community.',
      confirmLabel: 'Remove',
    });
    if (!ok) return;
    await communityService.banMember(id, targetUserId);
    await refreshAll();
  };

  const handleSaveSettings = async (e: FormEvent) => {
    e.preventDefault();
    if (!id) return;
    setActionBusy(true);
    setActionError(null);
    try {
      await communityService.update(id, {
        name: editName.trim(),
        description: editDescription.trim(),
        visibility: editVisibility,
      });
      await refreshAll();
      setActiveTab('posts');
    } catch (err) {
      setActionError(err instanceof Error ? err.message : 'Update failed.');
    } finally {
      setActionBusy(false);
    }
  };

  const handleDeactivate = async () => {
    if (!id) return;
    const ok = await confirm({
      title: 'Deactivate community?',
      message: 'Members will no longer be able to access or post here.',
      confirmLabel: 'Deactivate',
    });
    if (!ok) return;
    setActionBusy(true);
    try {
      await communityService.deactivate(id);
      await queryClient.invalidateQueries({ queryKey: ['communities'] });
      navigate('/communities', { replace: true });
    } finally {
      setActionBusy(false);
    }
  };

  const tabs: Array<{ id: DetailTab; label: string }> = [
    { id: 'posts', label: 'Posts' },
    { id: 'events', label: 'Events' },
    { id: 'members', label: 'Members' },
    ...(isOwner ? [{ id: 'manage' as const, label: 'Manage' }] : []),
  ];

  return (
    <AppShell>
      <div className="space-y-5">
        <div>
          <Link
            to="/communities"
            className="retro-press inline-flex items-center gap-2 rounded-lg border-2 border-black bg-white px-3.5 py-2 text-xs font-bold shadow-[3px_3px_0px_#000000] hover:bg-brand-lime"
          >
            <ArrowLeft className="h-4 w-4" aria-hidden="true" />
            Communities
          </Link>
        </div>

        {isLoading ? (
          <div className="h-44 rounded-xl border-2 border-black/25 bg-white animate-pulse" />
        ) : !community ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
            <h1 className="font-display text-2xl">Community not found</h1>
          </div>
        ) : (
          <>
            {/* Community Header Card */}
            <section className="overflow-hidden rounded-xl border-2 border-black bg-white shadow-[5px_5px_0px_#000000]">
              <div className="p-6 space-y-4">
                <div className="flex items-start justify-between gap-4 flex-wrap">
                  <div className="space-y-1.5 min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <h1 className="font-display text-2xl sm:text-3xl tracking-[-0.02em] text-black">
                        {community.name}
                      </h1>
                      <span className="rounded-full border-2 border-black bg-brand-lime px-2.5 py-0.5 font-mono text-[11px] font-bold">
                        {formatLabel(community.type)}
                      </span>
                      <span className="rounded-full border-2 border-black bg-surface-subtle px-2.5 py-0.5 font-mono text-[11px] font-bold">
                        {formatLabel(community.visibility)}
                      </span>
                    </div>
                    {community.description && (
                      <p className="text-sm font-medium text-ink-muted max-w-2xl">
                        {community.description}
                      </p>
                    )}
                  </div>

                  {!isOwner && (
                    <RetroButton
                      variant={myMembership ? 'white' : 'primary'}
                      loading={actionBusy}
                      onClick={handleJoinLeave}
                      className="py-2 px-4 text-xs"
                    >
                      {myMembership ? 'Leave' : 'Join'}
                    </RetroButton>
                  )}
                </div>

                {actionError && (
                  <div
                    role="alert"
                    className="rounded-lg border-2 border-black bg-danger-bg px-3 py-2 text-xs font-bold text-danger"
                  >
                    {actionError}
                  </div>
                )}
              </div>

              <div className="bg-black text-white px-6 py-2.5 flex items-center justify-between gap-3 text-xs font-bold">
                <span className="inline-flex items-center gap-1.5 font-mono">
                  <Users className="h-3.5 w-3.5 text-brand-lime" aria-hidden="true" />
                  {community.memberCount ?? members.length} members
                </span>
                {myMembership && (
                  <span className="rounded-full bg-brand-lime px-2.5 py-0.5 font-mono text-[11px] font-bold text-black">
                    {formatLabel(myMembership.role)}
                  </span>
                )}
              </div>
            </section>

            {/* Floating Pill Tabs */}
            <div className="flex items-center gap-2 flex-wrap" role="tablist">
              {tabs.map((tab) => {
                const active = activeTab === tab.id;
                return (
                  <button
                    key={tab.id}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    onClick={() => setActiveTab(tab.id)}
                    className={`retro-press inline-flex items-center rounded-full border-2 border-black px-4 py-1.5 text-sm font-bold cursor-pointer active:scale-95 ${
                      active
                        ? 'bg-black text-brand-lime shadow-[3px_3px_0px_#5FC935]'
                        : 'bg-white text-black shadow-[2px_2px_0px_#000000] hover:bg-surface-tint'
                    }`}
                  >
                    {tab.label}
                  </button>
                );
              })}
            </div>

            {/* Posts Tab */}
            {activeTab === 'posts' && (
              <div className="space-y-5">
                {posts.length === 0 ? (
                  <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
                    <p className="font-display text-lg">No posts in this community</p>
                  </div>
                ) : (
                  posts.map((post, idx) => (
                    <PostCard
                      key={post.id}
                      post={post}
                      currentUserId={user?.id}
                      revealDelayMs={idx < 3 ? idx * 45 : 0}
                      onToggleLike={async (postId, liked) => {
                        await feedService.toggleLike(postId, liked);
                        await refreshAll();
                      }}
                      onDelete={async (postId) => {
                        await feedService.deletePost(postId);
                        await refreshAll();
                      }}
                    />
                  ))
                )}
              </div>
            )}

            {/* Events Tab */}
            {activeTab === 'events' && (
              <div className="space-y-4">
                {events.length === 0 ? (
                  <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
                    <p className="font-display text-lg">No upcoming events</p>
                  </div>
                ) : (
                  events.map((ev) => (
                    <Link
                      key={ev.id}
                      to={`/events/${ev.id}`}
                      className="retro-card-interactive block rounded-xl border-2 border-black bg-brand-lime p-5 shadow-[4px_4px_0px_#000000]"
                    >
                      <div className="flex items-center justify-between gap-4 flex-wrap">
                        <div className="space-y-1">
                          <h3 className="font-display text-lg text-black">
                            {ev.title}
                          </h3>
                          <div className="flex items-center gap-3 flex-wrap font-mono text-xs font-bold text-black/80">
                            <span className="inline-flex items-center gap-1">
                              <Calendar className="h-3.5 w-3.5" aria-hidden="true" />
                              {new Date(ev.startsAt).toLocaleDateString(undefined, {
                                month: 'short',
                                day: 'numeric',
                              })}
                            </span>
                            {ev.location && (
                              <span className="inline-flex items-center gap-1">
                                <MapPin className="h-3.5 w-3.5" aria-hidden="true" />
                                {ev.location}
                              </span>
                            )}
                          </div>
                        </div>
                        <span className="rounded-md bg-black px-3 py-1 font-mono text-xs font-bold text-brand-lime">
                          {ev.registeredCount}/{ev.capacity}
                        </span>
                      </div>
                    </Link>
                  ))
                )}
              </div>
            )}

            {/* Members Tab */}
            {activeTab === 'members' && (
              <div className="overflow-hidden rounded-xl border-2 border-black bg-white shadow-[4px_4px_0px_#000000] divide-y-2 divide-black/15">
                {members.map((member) => {
                  const isSelf = member.userId === user?.id;
                  const memberName = member.user?.displayName ?? 'Student';
                  return (
                    <div
                      key={member.id}
                      className="px-5 py-3.5 flex items-center justify-between gap-3 flex-wrap"
                    >
                      <div className="flex items-center gap-3 min-w-0">
                        <span className="font-bold text-sm text-black truncate">
                          {memberName}
                        </span>
                        <span
                          className={`rounded-full border-[1.5px] border-black px-2 py-0.5 font-mono text-[10px] font-bold ${
                            member.role === 'OWNER'
                              ? 'bg-black text-brand-lime'
                              : member.role === 'MODERATOR'
                                ? 'bg-brand-lime text-black'
                                : 'bg-surface-subtle text-black'
                          }`}
                        >
                          {formatLabel(member.role)}
                        </span>
                      </div>

                      {canModerate && !isSelf && member.role !== 'OWNER' && (
                        <div className="flex items-center gap-2">
                          {isOwner && (
                            <button
                              type="button"
                              onClick={() =>
                                handleRoleToggle(member.userId, member.role)
                              }
                              className="inline-flex items-center gap-1 rounded-md border-[1.5px] border-black bg-white px-2.5 py-1 text-xs font-bold hover:bg-brand-lime cursor-pointer"
                            >
                              <Shield className="h-3.5 w-3.5" aria-hidden="true" />
                              {member.role === 'MODERATOR'
                                ? 'Demote'
                                : 'Make mod'}
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={() => handleBan(member.userId)}
                            className="inline-flex items-center gap-1 rounded-md border-[1.5px] border-black bg-white px-2.5 py-1 text-xs font-bold hover:bg-danger-bg hover:text-danger cursor-pointer"
                          >
                            <UserMinus className="h-3.5 w-3.5" aria-hidden="true" />
                            Remove
                          </button>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}

            {/* Owner Manage Tab */}
            {activeTab === 'manage' && isOwner && (
              <RetroWindow
                title="Manage community"
                barTone="lime"
                shadow="md"
                bodyClassName="p-5 sm:p-6 space-y-6"
              >
                <form onSubmit={handleSaveSettings} className="space-y-4">
                  <RetroInput
                    label="Community name"
                    required
                    value={editName}
                    onChange={(e) => setEditName(e.target.value)}
                  />
                  <div className="space-y-1.5">
                    <label
                      htmlFor="edit-comm-desc"
                      className="block text-xs font-bold text-black"
                    >
                      Description
                    </label>
                    <textarea
                      id="edit-comm-desc"
                      rows={3}
                      value={editDescription}
                      onChange={(e) => setEditDescription(e.target.value)}
                      className="w-full rounded-lg border-2 border-black bg-white p-3 text-sm font-medium focus:bg-surface-tint focus:outline-none"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <label
                      htmlFor="edit-comm-vis"
                      className="block text-xs font-bold text-black"
                    >
                      Visibility
                    </label>
                    <select
                      id="edit-comm-vis"
                      value={editVisibility}
                      onChange={(e) =>
                        setEditVisibility(e.target.value as CommunityVisibility)
                      }
                      className="w-full rounded-lg border-2 border-black bg-white px-3 py-2.5 text-sm font-semibold focus:bg-surface-tint focus:outline-none"
                    >
                      <option value="UNIVERSITY">University</option>
                      <option value="PUBLIC">Public</option>
                      <option value="PRIVATE">Private</option>
                    </select>
                  </div>
                  <RetroButton type="submit" variant="primary" loading={actionBusy}>
                    Save changes
                  </RetroButton>
                </form>

                <div className="pt-4 border-t-2 border-black flex items-center justify-between gap-4 flex-wrap">
                  <span className="text-sm font-bold text-danger">
                    Deactivate community
                  </span>
                  <RetroButton
                    variant="white"
                    loading={actionBusy}
                    onClick={handleDeactivate}
                    icon={<Trash2 className="h-4 w-4 text-danger" aria-hidden="true" />}
                    className="text-danger border-danger"
                  >
                    Deactivate
                  </RetroButton>
                </div>
              </RetroWindow>
            )}
          </>
        )}
      </div>
    </AppShell>
  );
}
