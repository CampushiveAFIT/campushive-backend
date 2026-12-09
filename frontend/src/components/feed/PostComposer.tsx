import { useRef, useState, type FormEvent } from 'react';
import { Calendar, Globe, Lock, Send, Users, X } from 'lucide-react';
import { mockCommunities, mockEvents } from '../../lib/mockData';
import type { PostVisibility } from '../../types/api';
import { RetroButton } from '../retro/RetroButton';
import { RetroWindow } from '../retro/RetroWindow';

interface PostComposerProps {
  onSubmit: (payload: {
    content: string;
    visibility: PostVisibility;
    communityId?: string;
    eventId?: string;
  }) => Promise<void>;
  onClose?: () => void;
  onHiveCatch?: () => void;
}

const VISIBILITY_OPTIONS: Array<{
  value: PostVisibility;
  label: string;
  icon: typeof Globe;
}> = [
  { value: 'UNIVERSITY', label: 'University', icon: Users },
  { value: 'PUBLIC', label: 'Public', icon: Globe },
  { value: 'COMMUNITY', label: 'Community', icon: Users },
  { value: 'FOLLOWERS', label: 'Followers', icon: Lock },
];

export function PostComposer({
  onSubmit,
  onClose,
  onHiveCatch,
}: PostComposerProps) {
  const wrapperRef = useRef<HTMLDivElement | null>(null);
  const [content, setContent] = useState('');
  const [visibility, setVisibility] = useState<PostVisibility>('UNIVERSITY');
  const [communityId, setCommunityId] = useState('');
  const [eventId, setEventId] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [flying, setFlying] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const remaining = 5000 - content.length;

  const animateIntoHiveLogo = async () => {
    const el = wrapperRef.current;
    const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    if (!el || reduceMotion) return;

    const logoEl = document.getElementById('hive-header-logo');
    const cardRect = el.getBoundingClientRect();
    const logoRect = logoEl?.getBoundingClientRect();

    const targetX = logoRect
      ? logoRect.left + logoRect.width / 2 - (cardRect.left + cardRect.width / 2)
      : -cardRect.width * 0.4;
    const targetY = logoRect
      ? logoRect.top + logoRect.height / 2 - (cardRect.top + cardRect.height / 2)
      : -220;

    setFlying(true);

    const anim = el.animate(
      [
        {
          transform: 'translate(0px, 0px) scale(1) rotate(0deg)',
          clipPath: 'polygon(0% 0%, 100% 0%, 100% 100%, 0% 100%)',
          opacity: 1,
        },
        {
          transform: 'translate(0px, -12px) scale(0.72) rotate(12deg)',
          clipPath: 'polygon(50% 0%, 95% 25%, 95% 75%, 50% 100%, 5% 75%, 5% 25%)',
          opacity: 1,
          offset: 0.38,
        },
        {
          transform: `translate(${targetX}px, ${targetY}px) scale(0.11) rotate(60deg)`,
          clipPath: 'polygon(50% 0%, 95% 25%, 95% 75%, 50% 100%, 5% 75%, 5% 25%)',
          opacity: 0.15,
        },
      ],
      {
        duration: 520,
        easing: 'cubic-bezier(0.23, 1, 0.32, 1)',
        fill: 'forwards',
      },
    );

    await anim.finished.catch(() => undefined);
    onHiveCatch?.();
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!content.trim()) {
      setError('Write something before posting.');
      return;
    }
    if (visibility === 'COMMUNITY' && !communityId) {
      setError('Pick a community when posting with Community visibility.');
      return;
    }
    setError(null);
    setSubmitting(true);
    try {
      await onSubmit({
        content,
        visibility,
        communityId: communityId || undefined,
        eventId: eventId || undefined,
      });
      await animateIntoHiveLogo();
      setContent('');
      setCommunityId('');
      setEventId('');
      onClose?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to publish post.');
    } finally {
      setSubmitting(false);
      setFlying(false);
    }
  };

  return (
    <div ref={wrapperRef} className="will-change-transform">
      <RetroWindow
        title="New post"
        barTone={flying ? 'lime' : 'deep'}
        shadow="lg"
        rightSlot={
          onClose ? (
            <button
              type="button"
              onClick={onClose}
              aria-label="Close composer"
              className="rounded-md p-0.5 hover:bg-black/15 cursor-pointer"
            >
              <X className="h-4 w-4" aria-hidden="true" />
            </button>
          ) : undefined
        }
        bodyClassName={`p-5 sm:p-6 transition-colors duration-200 ${
          flying ? 'bg-brand-lime' : 'bg-white'
        }`}
      >
        <form onSubmit={handleSubmit} className="space-y-4">
          {error && (
            <div
              role="alert"
              className="rounded-lg border-2 border-black bg-danger-bg px-3 py-2 text-xs font-bold text-danger"
            >
              {error}
            </div>
          )}

          <div className="space-y-1.5">
            <label htmlFor="post-composer-body" className="sr-only">
              Post content
            </label>
            <textarea
              id="post-composer-body"
              rows={5}
              autoFocus
              maxLength={5000}
              value={content}
              onChange={(e) => setContent(e.target.value)}
              placeholder="What's happening on campus?"
              className="w-full rounded-lg border-2 border-black bg-white p-3.5 text-base font-medium text-black placeholder:text-black/45 focus:bg-surface-tint focus:shadow-[3px_3px_0px_#000000] focus:outline-none resize-y"
            />
            <div className="flex justify-end">
              <span className="font-mono text-[11px] font-semibold text-ink-muted tabular-nums">
                {remaining} chars left
              </span>
            </div>
          </div>

          <div className="space-y-1.5">
            <span className="block text-xs font-bold text-black">
              Visibility
            </span>
            <div className="flex flex-wrap gap-2">
              {VISIBILITY_OPTIONS.map((opt) => {
                const Icon = opt.icon;
                const active = visibility === opt.value;
                return (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() => setVisibility(opt.value)}
                    className={`inline-flex items-center gap-1.5 rounded-full border-2 border-black px-3 py-1 text-xs font-bold cursor-pointer transition-colors ${
                      active
                        ? 'bg-black text-brand-lime shadow-[2px_2px_0px_#5FC935]'
                        : 'bg-white text-black hover:bg-surface-tint'
                    }`}
                  >
                    <Icon className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>{opt.label}</span>
                  </button>
                );
              })}
            </div>
          </div>

          <div className="grid sm:grid-cols-2 gap-3">
            <div className="space-y-1">
              <label
                htmlFor="composer-community"
                className="block text-xs font-bold text-black"
              >
                Community (optional)
              </label>
              <select
                id="composer-community"
                value={communityId}
                onChange={(e) => setCommunityId(e.target.value)}
                className="w-full rounded-lg border-2 border-black bg-white px-3 py-2 text-xs font-semibold text-black focus:bg-surface-tint focus:outline-none"
              >
                <option value="">No community</option>
                {mockCommunities.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </div>

            <div className="space-y-1">
              <label
                htmlFor="composer-event"
                className="flex items-center gap-1 text-xs font-bold text-black"
              >
                <Calendar className="h-3 w-3" aria-hidden="true" />
                Attach event (optional)
              </label>
              <select
                id="composer-event"
                value={eventId}
                onChange={(e) => setEventId(e.target.value)}
                className="w-full rounded-lg border-2 border-black bg-white px-3 py-2 text-xs font-semibold text-black focus:bg-surface-tint focus:outline-none"
              >
                <option value="">No event attached</option>
                {mockEvents.map((ev) => (
                  <option key={ev.id} value={ev.id}>
                    {ev.title}
                  </option>
                ))}
              </select>
            </div>
          </div>

          <div className="flex justify-end pt-1">
            <RetroButton
              type="submit"
              variant="primary"
              loading={submitting}
              icon={<Send className="h-4 w-4" aria-hidden="true" />}
            >
              Publish post
            </RetroButton>
          </div>
        </form>
      </RetroWindow>
    </div>
  );
}
