import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowLeft,
  Check,
  MessageSquarePlus,
  Pencil,
  Send,
  Trash2,
  X,
} from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { useConfirm } from '../context/ConfirmContext';
import { mockUsers } from '../lib/mockData';
import { messagingService } from '../services/messagingService';
import { AppShell } from '../components/layout/AppShell';
import { ProgressiveBlurEdge } from '../components/retro/ProgressiveBlurEdge';
import { RetroButton } from '../components/retro/RetroButton';

function formatRelative(iso?: string | null): string {
  if (!iso) return '';
  const diffSec = Math.max(0, Math.floor((Date.now() - Date.parse(iso)) / 1000));
  if (diffSec < 60) return 'now';
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins}m`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs}h`;
  return `${Math.floor(hrs / 24)}d`;
}

function formatClock(iso: string): string {
  return new Date(iso).toLocaleTimeString([], {
    hour: '2-digit',
    minute: '2-digit',
  });
}

function getInitials(name?: string | null): string {
  return (name || 'S')
    .split(/\s+/)
    .slice(0, 2)
    .map((s) => s[0]?.toUpperCase() ?? '')
    .join('');
}

function HexAvatar({
  initials,
  size = 44,
}: {
  initials: string;
  size?: number;
}) {
  return (
    <div
      className="relative shrink-0 flex items-center justify-center select-none"
      style={{ width: size, height: size }}
    >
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
      <span className="relative z-10 font-display text-xs leading-none text-brand-lime">
        {initials}
      </span>
    </div>
  );
}

export function MessagesPage() {
  const { id: activeConvId } = useParams();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const queryClient = useQueryClient();
  const { user, dataSource } = useAuth();

  const [filter, setFilter] = useState<'all' | 'unread'>('all');
  const [draft, setDraft] = useState('');
  const [sending, setSending] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingBody, setEditingBody] = useState('');
  const [showNewChat, setShowNewChat] = useState(false);

  const threadEndRef = useRef<HTMLDivElement | null>(null);

  const { data: conversations = [], isLoading: loadingConvs } = useQuery({
    queryKey: ['conversations', dataSource],
    queryFn: () => messagingService.listConversations(),
  });

  const filteredConversations =
    filter === 'unread'
      ? conversations.filter((c) => c.unreadCount > 0)
      : conversations;

  const activeConversation =
    conversations.find((c) => c.id === activeConvId) ?? null;

  const { data: rawMessages = [], isLoading: loadingMessages } = useQuery({
    queryKey: ['messages', activeConvId, dataSource],
    queryFn: () => messagingService.listMessages(activeConvId!),
    enabled: Boolean(activeConvId),
  });

  const messages = [...rawMessages].reverse();

  useEffect(() => {
    if (!activeConvId) return;
    void messagingService.markRead(activeConvId).then(() => {
      void queryClient.invalidateQueries({ queryKey: ['conversations'] });
      void queryClient.invalidateQueries({ queryKey: ['unread-counts'] });
    });
  }, [activeConvId, queryClient]);

  useEffect(() => {
    threadEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages.length, activeConvId]);

  const handleSend = async (e: FormEvent) => {
    e.preventDefault();
    if (!activeConvId || !draft.trim() || sending) return;
    const text = draft.trim();
    const clientMessageId = crypto.randomUUID();
    setSending(true);
    setDraft('');
    try {
      await messagingService.sendMessage(
        activeConvId,
        text,
        clientMessageId,
        user ?? undefined,
      );
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['messages', activeConvId] }),
        queryClient.invalidateQueries({ queryKey: ['conversations'] }),
      ]);
    } finally {
      setSending(false);
    }
  };

  const handleSaveEdit = async (messageId: string) => {
    if (!editingBody.trim()) return;
    await messagingService.editMessage(messageId, editingBody);
    setEditingId(null);
    setEditingBody('');
    await queryClient.invalidateQueries({ queryKey: ['messages', activeConvId] });
  };

  const handleDelete = async (messageId: string) => {
    const ok = await confirm({
      title: 'Delete message?',
      confirmLabel: 'Delete',
    });
    if (!ok) return;
    await messagingService.deleteMessage(messageId);
    await queryClient.invalidateQueries({ queryKey: ['messages', activeConvId] });
  };

  const handleStartDirect = async (targetUserId: string) => {
    const conv = await messagingService.getOrCreateDirect(targetUserId);
    await queryClient.invalidateQueries({ queryKey: ['conversations'] });
    setShowNewChat(false);
    navigate(`/messages/${conv.id}`);
  };

  // ============================================================================
  // ACTIVE 1:1 DM THREAD — Full-screen on honeycomb ground, no app header/cards
  // ============================================================================
  if (activeConvId) {
    const peerName = activeConversation?.otherUser.displayName ?? 'Direct chat';
    return (
      <div className="relative h-dvh retro-grid-white text-black flex flex-col overflow-hidden">
        <ProgressiveBlurEdge
          position="top"
          className="absolute inset-x-0 top-0 z-10 h-24"
        />

        {/* Seamless Person Header */}
        <header
          className="relative z-20 px-4 sm:px-6 pb-3 flex items-center gap-3 max-w-2xl w-full mx-auto"
          style={{ paddingTop: 'max(0.85rem, env(safe-area-inset-top))' }}
        >
          <button
            type="button"
            onClick={() => navigate('/messages')}
            aria-label="Back to messages"
            className="retro-press shrink-0 inline-flex h-10 w-10 items-center justify-center rounded-full border-2 border-black bg-white shadow-[2px_2px_0px_#000000] cursor-pointer active:scale-90"
          >
            <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          </button>

          <HexAvatar initials={getInitials(peerName)} size={40} />

          <h1 className="font-display text-lg sm:text-xl tracking-[-0.02em] text-black truncate">
            {peerName}
          </h1>
        </header>

        {/* Messages Stream Directly on Honeycomb Ground */}
        <main className="flex-1 overflow-y-auto overscroll-contain px-4 sm:px-6 py-2">
          <div className="max-w-2xl mx-auto space-y-3.5 pb-4">
            {loadingMessages ? (
              <div className="space-y-3 pt-4">
                {[1, 2].map((i) => (
                  <div
                    key={i}
                    className="h-12 w-2/3 rounded-2xl border-2 border-black/15 bg-white animate-pulse"
                  />
                ))}
              </div>
            ) : messages.length === 0 ? (
              <p className="text-center font-mono text-xs text-ink-muted py-12">
                Say hi to {peerName}
              </p>
            ) : (
              messages.map((msg) => {
                const isMine = msg.senderId === user?.id;
                const isEditing = editingId === msg.id;

                return (
                  <div
                    key={msg.id}
                    className={`flex flex-col ${isMine ? 'items-end' : 'items-start'}`}
                  >
                    <div
                      className={`max-w-[82%] rounded-2xl border-2 border-black px-4 py-2.5 shadow-[3px_3px_0px_#000000] ${
                        msg.deletedAt
                          ? 'bg-surface-subtle text-ink-muted italic'
                          : isMine
                            ? 'bg-brand-lime text-black rounded-br-sm'
                            : 'bg-white text-black rounded-bl-sm'
                      }`}
                    >
                      {isEditing ? (
                        <div className="flex items-center gap-1.5">
                          <input
                            type="text"
                            value={editingBody}
                            onChange={(e) => setEditingBody(e.target.value)}
                            className="min-w-0 flex-1 rounded-md border border-black bg-white px-2 py-1 text-base sm:text-sm font-medium focus:outline-none"
                          />
                          <button
                            type="button"
                            onClick={() => handleSaveEdit(msg.id)}
                            aria-label="Save edit"
                            className="rounded-md border border-black bg-brand-vibrant p-1 cursor-pointer"
                          >
                            <Check className="h-3.5 w-3.5" aria-hidden="true" />
                          </button>
                          <button
                            type="button"
                            onClick={() => setEditingId(null)}
                            aria-label="Cancel"
                            className="rounded-md border border-black bg-white p-1 cursor-pointer"
                          >
                            <X className="h-3.5 w-3.5" aria-hidden="true" />
                          </button>
                        </div>
                      ) : (
                        <p className="text-[15px] font-medium leading-snug whitespace-pre-wrap break-words">
                          {msg.deletedAt ? 'Message deleted' : msg.body}
                        </p>
                      )}
                    </div>

                    <div className="flex items-center gap-2 mt-1 px-1">
                      <span className="font-mono text-[10px] text-ink-muted">
                        {formatClock(msg.createdAt)}
                      </span>
                      {isMine && !msg.deletedAt && !isEditing && (
                        <>
                          <button
                            type="button"
                            onClick={() => {
                              setEditingId(msg.id);
                              setEditingBody(msg.body);
                            }}
                            aria-label="Edit message"
                            className="p-0.5 text-black/50 hover:text-black cursor-pointer"
                          >
                            <Pencil className="h-3 w-3" aria-hidden="true" />
                          </button>
                          <button
                            type="button"
                            onClick={() => handleDelete(msg.id)}
                            aria-label="Delete message"
                            className="p-0.5 text-black/50 hover:text-danger cursor-pointer"
                          >
                            <Trash2 className="h-3 w-3" aria-hidden="true" />
                          </button>
                        </>
                      )}
                    </div>
                  </div>
                );
              })
            )}
            <div ref={threadEndRef} />
          </div>
        </main>

        <ProgressiveBlurEdge
          position="bottom"
          className="absolute inset-x-0 bottom-0 z-10 h-24"
        />

        {/* Bottom Floating Pill Compose Bar */}
        <form
          onSubmit={handleSend}
          className="relative z-20 px-4 sm:px-6 pt-2 max-w-2xl w-full mx-auto flex items-center gap-2.5"
          style={{ paddingBottom: 'max(0.85rem, env(safe-area-inset-bottom))' }}
        >
          <label htmlFor="dm-input" className="sr-only">
            Message
          </label>
          <input
            id="dm-input"
            type="text"
            enterKeyHint="send"
            maxLength={4000}
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder="Message..."
            className="min-w-0 flex-1 rounded-full border-2 border-black bg-white px-4 py-2.5 text-base sm:text-sm font-medium text-black placeholder:text-black/45 shadow-[3px_3px_0px_#000000] focus:bg-surface-tint focus:outline-none"
          />
          <button
            type="submit"
            disabled={sending || !draft.trim()}
            aria-label="Send message"
            className="retro-press shrink-0 inline-flex h-11 w-11 items-center justify-center rounded-full border-2 border-black bg-brand-vibrant text-black shadow-[3px_3px_0px_#000000] cursor-pointer disabled:opacity-45 disabled:shadow-none active:scale-90"
          >
            <Send className="h-4 w-4" aria-hidden="true" />
          </button>
        </form>
      </div>
    );
  }

  // ============================================================================
  // INBOX VIEW (/messages)
  // ============================================================================
  const suggestedUsers = Object.values(mockUsers).filter(
    (u) => u.id !== user?.id,
  );

  return (
    <AppShell
      onOpenComposer={() => setShowNewChat((v) => !v)}
      actionLabel={showNewChat ? 'Close' : 'New chat'}
      actionIcon={
        showNewChat ? (
          <X className="h-5 w-5" aria-hidden="true" />
        ) : (
          <MessageSquarePlus className="h-5 w-5" aria-hidden="true" />
        )
      }
    >
      <div className="space-y-4 min-w-0">
        {showNewChat && (
          <div className="animate-window-in rounded-xl border-2 border-black bg-brand-lime p-4 shadow-[4px_4px_0px_#000000] space-y-3">
            <div className="flex items-center justify-between gap-2">
              <span className="font-display text-sm">Start a chat</span>
              <button
                type="button"
                onClick={() => setShowNewChat(false)}
                aria-label="Close"
                className="rounded-md p-1 hover:bg-black/10 cursor-pointer"
              >
                <X className="h-4 w-4" aria-hidden="true" />
              </button>
            </div>
            <div className="flex items-center gap-2 flex-wrap">
              {suggestedUsers.map((person) => (
                <button
                  key={person.id}
                  type="button"
                  onClick={() => handleStartDirect(person.id)}
                  className="retro-press inline-flex items-center gap-2 rounded-full border-2 border-black bg-white px-3.5 py-1.5 text-xs font-bold shadow-[2px_2px_0px_#000000] cursor-pointer"
                >
                  <span>{person.displayName}</span>
                </button>
              ))}
            </div>
          </div>
        )}

        {/* Filter Pills */}
        <div className="flex items-center gap-2" role="tablist" aria-label="Filter messages">
          {(
            [
              { id: 'all', label: 'All' },
              { id: 'unread', label: 'Unread' },
            ] as const
          ).map((item) => {
            const active = filter === item.id;
            return (
              <button
                key={item.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setFilter(item.id)}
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

        {/* Conversation Cards */}
        <div className="space-y-3 min-w-0">
          {loadingConvs ? (
            <div className="space-y-3">
              {[1, 2, 3].map((i) => (
                <div
                  key={i}
                  className="h-24 rounded-xl border-2 border-black/25 bg-white animate-pulse"
                />
              ))}
            </div>
          ) : filteredConversations.length === 0 ? (
            <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000] space-y-3">
              <p className="font-display text-lg">
                {filter === 'unread' ? 'No unread chats' : 'No messages yet'}
              </p>
              {filter === 'all' && (
                <RetroButton
                  variant="primary"
                  onClick={() => setShowNewChat(true)}
                  className="py-2 text-xs"
                >
                  Start a chat
                </RetroButton>
              )}
            </div>
          ) : (
            filteredConversations.map((conv) => {
              const hasUnread = conv.unreadCount > 0;
              return (
                <button
                  key={conv.id}
                  type="button"
                  onClick={() => navigate(`/messages/${conv.id}`)}
                  className={`retro-card-interactive w-full min-w-0 overflow-hidden text-left rounded-xl border-2 border-black p-4 flex items-center gap-3.5 cursor-pointer shadow-[4px_4px_0px_#000000] ${
                    hasUnread ? 'bg-surface-tint' : 'bg-white'
                  }`}
                >
                  <HexAvatar
                    initials={getInitials(conv.otherUser.displayName)}
                    size={44}
                  />

                  <div className="flex-1 min-w-0 space-y-1">
                    <div className="flex items-center justify-between gap-2 min-w-0">
                      <span className="font-display text-sm text-black truncate">
                        {conv.otherUser.displayName ?? 'Student'}
                      </span>
                      <div className="flex items-center gap-1.5 shrink-0">
                        {conv.lastMessageAt && (
                          <span className="font-mono text-[11px] font-semibold text-ink-muted">
                            {formatRelative(conv.lastMessageAt)}
                          </span>
                        )}
                        {hasUnread && (
                          <span className="h-5 min-w-5 px-1.5 rounded-full border-[1.5px] border-black bg-brand-vibrant font-mono text-[10px] font-bold text-black flex items-center justify-center">
                            {conv.unreadCount}
                          </span>
                        )}
                      </div>
                    </div>

                    <p className="text-xs font-medium text-ink-muted truncate">
                      {conv.lastMessage?.deletedAt
                        ? 'Message deleted'
                        : conv.lastMessage?.body ?? 'Start chatting'}
                    </p>
                  </div>
                </button>
              );
            })
          )}
        </div>
      </div>
    </AppShell>
  );
}
