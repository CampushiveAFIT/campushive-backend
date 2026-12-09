import { useEffect, useRef, useState, type MouseEvent } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import {
  Calendar,
  Heart,
  MapPin,
  MessageSquare,
  Trash2,
} from 'lucide-react';
import { useConfirm } from '../../context/ConfirmContext';
import type { Post } from '../../types/api';

interface PostCardProps {
  post: Post;
  currentUserId?: string;
  onToggleLike: (postId: string, currentlyLiked: boolean) => Promise<void>;
  onDelete?: (postId: string) => Promise<void>;
  isDetailView?: boolean;
}

function formatRelativeTime(iso: string): string {
  const diffSec = Math.max(0, Math.floor((Date.now() - Date.parse(iso)) / 1000));
  if (diffSec < 60) return 'now';
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins}m`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs}h`;
  const days = Math.floor(hrs / 24);
  return `${days}d`;
}

function formatEventParts(iso: string) {
  const d = new Date(iso);
  return {
    month: d.toLocaleDateString(undefined, { month: 'short' }),
    day: d.toLocaleDateString(undefined, { day: '2-digit' }),
    time: d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' }),
  };
}

function formatVisibility(v: Post['visibility']): string {
  return v.charAt(0) + v.slice(1).toLowerCase();
}

function HexAvatar({
  initials,
  size = 46,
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

export function PostCard({
  post,
  currentUserId,
  onToggleLike,
  onDelete,
  isDetailView = false,
  revealDelayMs = 0,
}: PostCardProps & { revealDelayMs?: number }) {
  const navigate = useNavigate();
  const confirm = useConfirm();
  const cardRef = useRef<HTMLElement | null>(null);
  const [visible, setVisible] = useState(isDetailView);
  const [liking, setLiking] = useState(false);
  const [justLiked, setJustLiked] = useState(false);
  const [deleting, setDeleting] = useState(false);

  useEffect(() => {
    if (isDetailView) {
      setVisible(true);
      return;
    }
    const el = cardRef.current;
    if (!el || typeof IntersectionObserver === 'undefined') {
      setVisible(true);
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries[0]?.isIntersecting) {
          setVisible(true);
          observer.disconnect();
        }
      },
      { threshold: 0.08, rootMargin: '0px 0px -24px 0px' },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, [isDetailView]);

  const authorName = post.author?.displayName || 'Campus Student';
  const initials = authorName
    .split(/\s+/)
    .slice(0, 2)
    .map((s) => s[0]?.toUpperCase() ?? '')
    .join('');

  const isAuthor = Boolean(currentUserId && currentUserId === post.authorId);
  const ev = post.event ? formatEventParts(post.event.startsAt) : null;

  const handleCardClick = () => {
    if (isDetailView) return;
    navigate(`/posts/${post.id}`);
  };

  const handleLike = async (e: MouseEvent) => {
    e.stopPropagation();
    if (liking) return;
    setLiking(true);
    if (!post.likedByMe) {
      setJustLiked(true);
      window.setTimeout(() => setJustLiked(false), 240);
    }
    try {
      await onToggleLike(post.id, Boolean(post.likedByMe));
    } finally {
      setLiking(false);
    }
  };

  const handleDelete = async (e: MouseEvent) => {
    e.stopPropagation();
    if (!onDelete || deleting) return;
    const ok = await confirm({
      title: 'Delete post?',
      message: 'This removes the post from the feed.',
      confirmLabel: 'Delete',
    });
    if (!ok) return;
    setDeleting(true);
    try {
      await onDelete(post.id);
    } finally {
      setDeleting(false);
    }
  };

  return (
    <article
      ref={cardRef}
      data-visible={visible ? 'true' : 'false'}
      style={!isDetailView && revealDelayMs > 0 ? { transitionDelay: `${revealDelayMs}ms` } : undefined}
      onClick={handleCardClick}
      className={`overflow-hidden rounded-xl border-2 border-black bg-white shadow-[5px_5px_0px_#000000] flex flex-col justify-between min-h-[224px] ${
        isDetailView
          ? 'animate-window-in'
          : 'scroll-reveal retro-card-interactive cursor-pointer'
      }`}
    >
      {/* Top & Main Content */}
      <div className="p-6 flex-1 flex flex-col justify-between gap-5">
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-3.5 min-w-0">
            <HexAvatar initials={initials} />
            <div className="min-w-0">
              <p className="font-display text-base tracking-[-0.02em] text-black truncate">
                {authorName}
              </p>
              <div className="flex items-center gap-2 text-xs font-bold text-brand-deep mt-0.5 flex-wrap">
                {post.community && (
                  <Link
                    to={`/communities/${post.community.id}`}
                    onClick={(e) => e.stopPropagation()}
                    className="hover:underline"
                  >
                    {post.community.name}
                  </Link>
                )}
                <span className="font-mono text-[11px] text-ink-muted">
                  {formatRelativeTime(post.createdAt)}
                </span>
              </div>
            </div>
          </div>

          <span
            className={`shrink-0 rounded-full border-2 border-black px-2.5 py-0.5 font-mono text-[11px] font-bold text-black ${
              post.visibility === 'PUBLIC'
                ? 'bg-brand-vibrant'
                : post.visibility === 'UNIVERSITY'
                  ? 'bg-brand-lime'
                  : 'bg-surface-subtle'
            }`}
          >
            {formatVisibility(post.visibility)}
          </span>
        </div>

        <p className="text-[15px] sm:text-base font-medium leading-relaxed text-black whitespace-pre-wrap max-w-[66ch]">
          {post.content}
        </p>

        {post.event && ev && (
          <Link
            to={`/events/${post.event.id}`}
            onClick={(e) => e.stopPropagation()}
            className="retro-press block rounded-lg border-2 border-black bg-brand-lime p-4 shadow-[3px_3px_0px_#000000]"
          >
            <div className="flex items-center justify-between gap-3 flex-wrap">
              <div className="min-w-0 space-y-1">
                <p className="font-display text-sm tracking-tight text-black truncate">
                  {post.event.title}
                </p>
                <div className="flex items-center gap-3 flex-wrap font-mono text-[11px] font-bold text-black/80">
                  <span className="inline-flex items-center gap-1">
                    <Calendar className="h-3.5 w-3.5" aria-hidden="true" />
                    {ev.month} {ev.day} · {ev.time}
                  </span>
                  {post.event.location && (
                    <span className="inline-flex items-center gap-1">
                      <MapPin className="h-3.5 w-3.5" aria-hidden="true" />
                      {post.event.location}
                    </span>
                  )}
                </div>
              </div>
              <span className="shrink-0 rounded-md bg-black px-2.5 py-1 font-mono text-[11px] font-bold text-brand-lime">
                {post.event.registeredCount}/{post.event.capacity}
              </span>
            </div>
          </Link>
        )}
      </div>

      {/* Anchored Solid Black Retro Footer Bar */}
      <div className="bg-black text-white px-6 py-3 flex items-center justify-between gap-3">
        <div className="flex items-center gap-2.5">
          <button
            type="button"
            onClick={handleLike}
            disabled={liking}
            aria-pressed={Boolean(post.likedByMe)}
            className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1 text-xs font-bold cursor-pointer transition-[transform,background-color,color] duration-150 active:scale-90 ${
              post.likedByMe
                ? 'bg-brand-lime text-black'
                : 'bg-white/15 text-white hover:bg-white/25'
            }`}
          >
            <Heart
              className={`h-3.5 w-3.5 ${post.likedByMe ? 'fill-black' : ''} ${
                justLiked ? 'animate-heart-pop' : ''
              }`}
              aria-hidden="true"
            />
            <span className="font-mono tabular-nums">{post.likeCount}</span>
          </button>

          <Link
            to={`/posts/${post.id}`}
            onClick={(e) => e.stopPropagation()}
            className="inline-flex items-center gap-1.5 rounded-full bg-white/15 px-3.5 py-1 text-xs font-bold text-white hover:bg-white/25 transition-[transform,background-color] duration-150 active:scale-90"
          >
            <MessageSquare className="h-3.5 w-3.5" aria-hidden="true" />
            <span className="font-mono tabular-nums">{post.commentCount}</span>
          </Link>
        </div>

        {isAuthor && onDelete && (
          <button
            type="button"
            disabled={deleting}
            onClick={handleDelete}
            aria-label="Delete post"
            className="rounded-md p-1.5 text-white/75 hover:bg-white/15 hover:text-white cursor-pointer"
          >
            <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        )}
      </div>
    </article>
  );
}
