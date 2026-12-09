import { useState } from 'react';
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { feedService, type FeedTab } from '../services/feedService';
import type { PostVisibility } from '../types/api';
import { AppShell } from '../components/layout/AppShell';
import { PostCard } from '../components/feed/PostCard';
import { PostComposer } from '../components/feed/PostComposer';
import { RetroButton } from '../components/retro/RetroButton';

interface FeedPageProps {
  initialTab?: FeedTab;
}

const FEED_TABS: Array<{ id: FeedTab; label: string }> = [
  { id: 'home', label: 'For You' },
  { id: 'university', label: 'My Campus' },
];

export function FeedPage({ initialTab = 'home' }: FeedPageProps) {
  const queryClient = useQueryClient();
  const { user, dataSource } = useAuth();
  const [activeTab, setActiveTab] = useState<FeedTab>(initialTab);
  const [composerOpen, setComposerOpen] = useState(false);
  const [logoPulse, setLogoPulse] = useState(false);

  const {
    data,
    isLoading,
    isError,
    error,
    fetchNextPage,
    hasNextPage,
    isFetchingNextPage,
  } = useInfiniteQuery({
    queryKey: ['feed', activeTab, dataSource],
    queryFn: ({ pageParam }) => feedService.getFeed(activeTab, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.nextCursor ?? undefined,
  });

  const posts = data?.pages.flatMap((page) => page.items) ?? [];

  const refreshFeeds = async () => {
    await queryClient.invalidateQueries({ queryKey: ['feed'] });
  };

  const handleCreatePost = async (payload: {
    content: string;
    visibility: PostVisibility;
    communityId?: string;
    eventId?: string;
  }) => {
    await feedService.createPost(payload, user ?? undefined);
    await refreshFeeds();
  };

  const handleHiveCatch = () => {
    setLogoPulse(true);
    window.setTimeout(() => setLogoPulse(false), 320);
  };

  const handleToggleLike = async (postId: string, currentlyLiked: boolean) => {
    await feedService.toggleLike(postId, currentlyLiked);
    await refreshFeeds();
  };

  const handleDeletePost = async (postId: string) => {
    await feedService.deletePost(postId);
    await refreshFeeds();
  };

  return (
    <AppShell
      onOpenComposer={() => setComposerOpen((v) => !v)}
      actionLabel={composerOpen ? 'Close' : 'New post'}
      actionIcon={composerOpen ? <X className="h-5 w-5" aria-hidden="true" /> : undefined}
      logoPulse={logoPulse}
    >
      {/* Full-Focus Composer Mode: clears the whole home feed */}
      {composerOpen ? (
        <div className="py-4 sm:py-8 max-w-xl mx-auto animate-window-in">
          <PostComposer
            onSubmit={handleCreatePost}
            onClose={() => setComposerOpen(false)}
            onHiveCatch={handleHiveCatch}
          />
        </div>
      ) : (
        <div className="space-y-5">
          {/* Floating Pill Chips Switcher */}
          {initialTab !== 'explore' && (
            <div
              className="flex items-center gap-2 flex-wrap"
              role="tablist"
              aria-label="Feed switcher"
            >
              {FEED_TABS.map((tab) => {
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
                    <span>{tab.label}</span>
                  </button>
                );
              })}
            </div>
          )}

          {/* Feed Stream */}
          {isLoading ? (
            <div className="space-y-4">
              {[1, 2, 3].map((i) => (
                <div
                  key={i}
                  className="h-44 rounded-xl border-2 border-black/25 bg-white animate-pulse"
                />
              ))}
            </div>
          ) : isError ? (
            <div
              role="alert"
              className="rounded-xl border-2 border-black bg-danger-bg p-5 shadow-[4px_4px_0px_#000000] space-y-2"
            >
              <p className="font-bold text-sm text-danger">Could not load feed</p>
              <p className="text-xs font-medium text-ink-muted">
                {error instanceof Error
                  ? error.message
                  : 'Check your Go backend connection or switch to Mock Mode.'}
              </p>
            </div>
          ) : posts.length === 0 ? (
            <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000] space-y-3">
              <p className="font-display text-xl">Quiet in the hive</p>
              <RetroButton variant="primary" onClick={() => setComposerOpen(true)}>
                Write the first post
              </RetroButton>
            </div>
          ) : (
            <div key={activeTab} className="space-y-5">
              {posts.map((post, index) => (
                <PostCard
                  key={post.id}
                  post={post}
                  currentUserId={user?.id}
                  onToggleLike={handleToggleLike}
                  onDelete={handleDeletePost}
                  revealDelayMs={index < 3 ? index * 45 : 0}
                />
              ))}

              {hasNextPage && (
                <div className="flex justify-center pt-2">
                  <RetroButton
                    variant="white"
                    loading={isFetchingNextPage}
                    onClick={() => fetchNextPage()}
                  >
                    Load older posts
                  </RetroButton>
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </AppShell>
  );
}
