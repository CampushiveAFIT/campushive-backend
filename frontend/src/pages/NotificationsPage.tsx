import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query';
import {
  CalendarX,
  CheckCheck,
  Heart,
  MessageSquare,
  UserPlus,
} from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { notificationService } from '../services/notificationService';
import type { NotificationItem, NotificationType } from '../types/api';
import { AppShell } from '../components/layout/AppShell';

function formatRelative(iso: string): string {
  const diffSec = Math.max(0, Math.floor((Date.now() - Date.parse(iso)) / 1000));
  if (diffSec < 60) return 'now';
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins}m`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs}h`;
  return `${Math.floor(hrs / 24)}d`;
}

function getTypeStyle(type: NotificationType) {
  switch (type) {
    case 'LIKE':
      return { icon: Heart, fill: '#B6EA36', iconColor: 'text-black' };
    case 'COMMENT':
      return { icon: MessageSquare, fill: '#5FC935', iconColor: 'text-black' };
    case 'FOLLOW':
      return { icon: UserPlus, fill: '#0BA365', iconColor: 'text-black' };
    case 'EVENT_CANCELLED':
      return { icon: CalendarX, fill: '#FEF3F2', iconColor: 'text-danger' };
  }
}

export function NotificationsPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { dataSource } = useAuth();
  const [filter, setFilter] = useState<'all' | 'unread'>('all');
  const [markingAll, setMarkingAll] = useState(false);

  const { data, isLoading, hasNextPage, isFetchingNextPage, fetchNextPage } = useInfiniteQuery({
    queryKey: ['notifications', filter, dataSource],
    initialPageParam: null as string | null,
    queryFn: ({ pageParam }) => notificationService.list(filter === 'unread', pageParam),
    getNextPageParam: (lastPage) => lastPage.nextCursor ?? undefined,
  });
  const seenNotificationIDs = new Set<string>();
  const notifications = (data?.pages.flatMap((page) => page.items) ?? []).filter((item) => {
    if (seenNotificationIDs.has(item.id)) return false;
    seenNotificationIDs.add(item.id);
    return true;
  });

  const refresh = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['notifications'] }),
      queryClient.invalidateQueries({ queryKey: ['unread-counts'] }),
    ]);
  };

  const handleOpen = async (item: NotificationItem) => {
    if (!item.isRead) {
      await notificationService.markRead(item.id);
      await refresh();
    }
    const postId = item.data?.postId;
    const eventId = item.data?.eventId;
    const userId = item.data?.userId;
    if (typeof postId === 'string') {
      navigate(`/posts/${postId}`);
    } else if (typeof eventId === 'string') {
      navigate(`/events/${eventId}`);
    } else if (typeof userId === 'string') {
      navigate(`/users/${userId}`);
    }
  };

  const handleMarkAll = async () => {
    setMarkingAll(true);
    try {
      await notificationService.markAllRead();
      await refresh();
    } finally {
      setMarkingAll(false);
    }
  };

  return (
    <AppShell hideHeader>
      <div className="space-y-5 min-w-0">
        {/* Seamless Header Row */}
        <div className="flex items-center justify-between gap-3 flex-wrap">
          <h1 className="font-display text-2xl sm:text-3xl tracking-[-0.02em]">
            Notifications
          </h1>
          <button
            type="button"
            disabled={markingAll}
            onClick={handleMarkAll}
            className="retro-press inline-flex items-center gap-1.5 rounded-full border-2 border-black bg-white px-3.5 py-1.5 text-xs font-bold shadow-[2px_2px_0px_#000000] hover:bg-brand-lime cursor-pointer disabled:opacity-50"
          >
            <CheckCheck className="h-3.5 w-3.5" aria-hidden="true" />
            <span>Mark all read</span>
          </button>
        </div>

        {/* Filter Pills */}
        <div className="flex items-center gap-2" role="tablist">
          {(
            [
              { id: 'all', label: 'All' },
              { id: 'unread', label: 'Unread' },
            ] as const
          ).map((tab) => {
            const active = filter === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setFilter(tab.id)}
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

        {/* Floating Individual Zine Notification Cards */}
        {isLoading ? (
          <div className="space-y-3">
            {[1, 2, 3].map((i) => (
              <div
                key={i}
                className="h-24 rounded-xl border-2 border-black/20 bg-white animate-pulse"
              />
            ))}
          </div>
        ) : notifications.length === 0 ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
            <p className="font-display text-xl">All caught up</p>
          </div>
        ) : (
          <div className="space-y-3">
            {notifications.map((item) => {
              const style = getTypeStyle(item.type);
              const Icon = style.icon;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => handleOpen(item)}
                  className={`retro-card-interactive w-full min-w-0 overflow-hidden text-left rounded-xl border-2 border-black p-4 flex items-start gap-3.5 cursor-pointer shadow-[4px_4px_0px_#000000] ${
                    item.isRead ? 'bg-white' : 'bg-surface-tint'
                  }`}
                >
                  {/* Hex Type Icon */}
                  <div className="relative h-11 w-11 shrink-0 flex items-center justify-center select-none">
                    <svg
                      viewBox="0 0 44 44"
                      className="absolute inset-0 h-full w-full drop-shadow-[2px_2px_0px_#000000]"
                      aria-hidden="true"
                    >
                      <polygon
                        points="22,2 40,12 40,32 22,42 4,32 4,12"
                        fill={style.fill}
                        stroke="#000000"
                        strokeWidth="2.4"
                        strokeLinejoin="round"
                      />
                    </svg>
                    <Icon
                      className={`relative z-10 h-4 w-4 ${style.iconColor}`}
                      aria-hidden="true"
                    />
                  </div>

                  <div className="flex-1 min-w-0 space-y-1">
                    <div className="flex items-start justify-between gap-2">
                      <p className="font-bold text-sm text-black leading-snug">
                        {item.title}
                      </p>
                      <div className="flex items-center gap-1.5 shrink-0 pt-0.5">
                        <span className="font-mono text-[11px] font-semibold text-ink-muted">
                          {formatRelative(item.createdAt)}
                        </span>
                        {!item.isRead && (
                          <span
                            className="h-2.5 w-2.5 rounded-full border border-black bg-brand-vibrant"
                            aria-label="Unread"
                          />
                        )}
                      </div>
                    </div>

                    {item.body && (
                      <p className="text-xs font-medium text-ink-muted line-clamp-2 leading-relaxed">
                        {item.body}
                      </p>
                    )}
                  </div>
                </button>
              );
            })}
            {hasNextPage && (
              <button
                type="button"
                disabled={isFetchingNextPage}
                onClick={() => void fetchNextPage()}
                className="retro-press mx-auto block rounded-full border-2 border-black bg-white px-5 py-2 text-sm font-bold shadow-[2px_2px_0px_#000000] disabled:opacity-50"
              >
                {isFetchingNextPage ? 'Loading…' : 'Load older notifications'}
              </button>
            )}
          </div>
        )}
      </div>
    </AppShell>
  );
}
