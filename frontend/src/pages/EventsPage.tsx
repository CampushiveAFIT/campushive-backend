import { useState, type FormEvent } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Calendar, MapPin, Plus, Ticket, X } from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { mockCommunities } from '../lib/mockData';
import { eventService } from '../services/eventService';
import type { EventType, EventVisibility } from '../types/api';
import { AppShell } from '../components/layout/AppShell';
import { RetroButton } from '../components/retro/RetroButton';
import { RetroInput } from '../components/retro/RetroInput';
import { RetroWindow } from '../components/retro/RetroWindow';

type EventFilterTab = 'upcoming' | 'all' | 'mine';

const EVENT_TYPES: EventType[] = [
  'MEETUP',
  'WORKSHOP',
  'SEMINAR',
  'SOCIAL',
  'SPORTS',
  'ACADEMIC',
  'OTHER',
];

function formatLabel(raw: string): string {
  return raw.charAt(0) + raw.slice(1).toLowerCase().replace(/_/g, ' ');
}

function formatDate(iso: string) {
  const d = new Date(iso);
  return {
    month: d.toLocaleDateString(undefined, { month: 'short' }),
    day: d.toLocaleDateString(undefined, { day: '2-digit' }),
    time: d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' }),
  };
}

export function EventsPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { dataSource } = useAuth();

  const [filterTab, setFilterTab] = useState<EventFilterTab>('upcoming');
  const [showCreate, setShowCreate] = useState(false);

  // Create Event form state
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [type, setType] = useState<EventType>('WORKSHOP');
  const [location, setLocation] = useState('');
  const [startsAt, setStartsAt] = useState('');
  const [capacity, setCapacity] = useState('100');
  const [visibility, setVisibility] = useState<EventVisibility>('UNIVERSITY');
  const [communityId, setCommunityId] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const { data: events = [], isLoading } = useQuery({
    queryKey: ['events', filterTab, dataSource],
    queryFn: () =>
      eventService.list({
        upcoming: filterTab === 'upcoming' ? true : undefined,
        mine: filterTab === 'mine' ? true : undefined,
      }),
  });

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    if (!title.trim() || !startsAt) {
      setError('Enter an event title and start date.');
      return;
    }
    const cap = Number(capacity);
    if (!Number.isInteger(cap) || cap < 1 || cap > 100000) {
      setError('Capacity must be between 1 and 100,000.');
      return;
    }
    setSubmitting(true);
    try {
      const created = await eventService.create({
        title,
        description: description || undefined,
        type,
        location: location || undefined,
        startsAt: new Date(startsAt).toISOString(),
        capacity: cap,
        visibility,
        communityId: communityId || undefined,
      });
      await queryClient.invalidateQueries({ queryKey: ['events'] });
      setTitle('');
      setDescription('');
      setLocation('');
      setStartsAt('');
      setShowCreate(false);
      navigate(`/events/${created.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not create event.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <AppShell
      onOpenComposer={() => setShowCreate((v) => !v)}
      actionLabel={showCreate ? 'Close' : 'New event'}
      actionIcon={
        showCreate ? (
          <X className="h-5 w-5" aria-hidden="true" />
        ) : (
          <Plus className="h-5 w-5" aria-hidden="true" />
        )
      }
    >
      <div className="space-y-5">
        {/* Filter Pills + My Tickets Shortcut */}
        <div className="flex items-center justify-between gap-3 flex-wrap">
          <div className="flex items-center gap-2 flex-wrap" role="tablist">
            {(
              [
                { id: 'upcoming', label: 'Upcoming' },
                { id: 'all', label: 'All events' },
                { id: 'mine', label: 'Hosting' },
              ] as const
            ).map((tab) => {
              const active = filterTab === tab.id;
              return (
                <button
                  key={tab.id}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => setFilterTab(tab.id)}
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

          <Link
            to="/tickets"
            className="retro-press inline-flex items-center gap-1.5 rounded-full border-2 border-black bg-brand-lime px-4 py-1.5 text-xs font-bold text-black shadow-[2px_2px_0px_#000000] hover:bg-brand-vibrant"
          >
            <Ticket className="h-3.5 w-3.5" aria-hidden="true" />
            My tickets
          </Link>
        </div>

        {/* Create Event Form (starts as DRAFT per backend) */}
        {showCreate && (
          <div className="animate-window-in">
            <RetroWindow
              title="New event"
              barTone="deep"
              shadow="md"
              bodyClassName="p-5 sm:p-6"
            >
              <form onSubmit={handleCreate} className="space-y-4">
                {error && (
                  <div
                    role="alert"
                    className="rounded-lg border-2 border-black bg-danger-bg px-3.5 py-2 text-xs font-bold text-danger"
                  >
                    {error}
                  </div>
                )}

                <RetroInput
                  label="Event title"
                  required
                  maxLength={200}
                  placeholder="AFIT Robotics Demo Day"
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                />

                <div className="grid sm:grid-cols-2 gap-4">
                  <RetroInput
                    label="Starts at"
                    type="datetime-local"
                    required
                    value={startsAt}
                    onChange={(e) => setStartsAt(e.target.value)}
                  />
                  <RetroInput
                    label="Capacity"
                    type="number"
                    min={1}
                    max={100000}
                    required
                    value={capacity}
                    onChange={(e) => setCapacity(e.target.value)}
                  />
                </div>

                <RetroInput
                  label="Location"
                  hint="Optional"
                  maxLength={500}
                  placeholder="ICT Auditorium, Block C"
                  value={location}
                  onChange={(e) => setLocation(e.target.value)}
                />

                <div className="space-y-1.5">
                  <label
                    htmlFor="event-desc"
                    className="block text-xs font-bold text-black"
                  >
                    Description
                  </label>
                  <textarea
                    id="event-desc"
                    rows={3}
                    maxLength={5000}
                    value={description}
                    onChange={(e) => setDescription(e.target.value)}
                    placeholder="Details, agenda, or what to bring..."
                    className="w-full rounded-lg border-2 border-black bg-white p-3 text-sm font-medium focus:bg-surface-tint focus:outline-none"
                  />
                </div>

                <div className="grid sm:grid-cols-3 gap-3">
                  <div className="space-y-1.5">
                    <label htmlFor="event-type" className="block text-xs font-bold">
                      Type
                    </label>
                    <select
                      id="event-type"
                      value={type}
                      onChange={(e) => setType(e.target.value as EventType)}
                      className="w-full rounded-lg border-2 border-black bg-white px-3 py-2.5 text-sm font-semibold focus:bg-surface-tint focus:outline-none"
                    >
                      {EVENT_TYPES.map((t) => (
                        <option key={t} value={t}>
                          {formatLabel(t)}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="space-y-1.5">
                    <label htmlFor="event-vis" className="block text-xs font-bold">
                      Visibility
                    </label>
                    <select
                      id="event-vis"
                      value={visibility}
                      onChange={(e) =>
                        setVisibility(e.target.value as EventVisibility)
                      }
                      className="w-full rounded-lg border-2 border-black bg-white px-3 py-2.5 text-sm font-semibold focus:bg-surface-tint focus:outline-none"
                    >
                      <option value="UNIVERSITY">University</option>
                      <option value="PUBLIC">Public</option>
                      <option value="COMMUNITY">Community</option>
                    </select>
                  </div>

                  <div className="space-y-1.5">
                    <label htmlFor="event-comm" className="block text-xs font-bold">
                      Community
                    </label>
                    <select
                      id="event-comm"
                      value={communityId}
                      onChange={(e) => setCommunityId(e.target.value)}
                      className="w-full rounded-lg border-2 border-black bg-white px-3 py-2.5 text-sm font-semibold focus:bg-surface-tint focus:outline-none"
                    >
                      <option value="">None</option>
                      {mockCommunities.map((c) => (
                        <option key={c.id} value={c.id}>
                          {c.name}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                <div className="flex items-center justify-between gap-3 pt-1 flex-wrap">
                  <span className="font-mono text-xs text-ink-muted">
                    Created as draft — publish from event page
                  </span>
                  <RetroButton type="submit" variant="primary" loading={submitting}>
                    Create draft event
                  </RetroButton>
                </div>
              </form>
            </RetroWindow>
          </div>
        )}

        {/* Events List */}
        {isLoading ? (
          <div className="space-y-4">
            {[1, 2, 3].map((i) => (
              <div
                key={i}
                className="h-44 rounded-xl border-2 border-black/25 bg-white animate-pulse"
              />
            ))}
          </div>
        ) : events.length === 0 ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000] space-y-3">
            <p className="font-display text-xl">No events found</p>
            <RetroButton variant="primary" onClick={() => setShowCreate(true)}>
              Host an event
            </RetroButton>
          </div>
        ) : (
          <div className="space-y-5">
            {events.map((ev) => {
              const dt = formatDate(ev.startsAt);
              const pct = Math.min(
                100,
                Math.round((ev.registeredCount / Math.max(1, ev.capacity)) * 100),
              );
              return (
                <article
                  key={ev.id}
                  onClick={() => navigate(`/events/${ev.id}`)}
                  className="retro-card-interactive overflow-hidden rounded-xl border-2 border-black bg-white shadow-[5px_5px_0px_#000000] flex flex-col justify-between cursor-pointer"
                >
                  <div className="p-6 flex items-start gap-5">
                    {/* Date Badge */}
                    <div className="w-16 shrink-0 rounded-lg border-2 border-black bg-brand-lime py-2 px-1 text-center shadow-[2px_2px_0px_#000000]">
                      <p className="font-mono text-[11px] font-bold">{dt.month}</p>
                      <p className="font-display text-2xl leading-none">{dt.day}</p>
                    </div>

                    {/* Event Details */}
                    <div className="flex-1 min-w-0 space-y-2">
                      <div className="flex items-start justify-between gap-2 flex-wrap">
                        <h2 className="font-display text-lg sm:text-xl leading-tight text-black">
                          {ev.title}
                        </h2>
                        <div className="flex items-center gap-1.5 shrink-0">
                          <span className="rounded-full border-2 border-black bg-surface-subtle px-2.5 py-0.5 font-mono text-[11px] font-bold">
                            {formatLabel(ev.type)}
                          </span>
                          {ev.status !== 'PUBLISHED' && (
                            <span
                              className={`rounded-full border-2 border-black px-2.5 py-0.5 font-mono text-[11px] font-bold ${
                                ev.status === 'CANCELLED'
                                  ? 'bg-danger-bg text-danger'
                                  : 'bg-brand-lime text-black'
                              }`}
                            >
                              {formatLabel(ev.status)}
                            </span>
                          )}
                        </div>
                      </div>

                      {ev.description && (
                        <p className="text-sm font-medium text-ink-muted line-clamp-2">
                          {ev.description}
                        </p>
                      )}

                      <div className="flex items-center gap-4 flex-wrap text-xs font-bold text-black/80 pt-1">
                        <span className="inline-flex items-center gap-1 font-mono">
                          <Calendar className="h-3.5 w-3.5 text-brand-deep" aria-hidden="true" />
                          {dt.time}
                        </span>
                        {ev.location && (
                          <span className="inline-flex items-center gap-1">
                            <MapPin className="h-3.5 w-3.5 text-brand-deep" aria-hidden="true" />
                            {ev.location}
                          </span>
                        )}
                      </div>
                    </div>
                  </div>

                  {/* Anchored Black Footer with Capacity Bar */}
                  <div className="bg-black text-white px-6 py-3 flex items-center justify-between gap-4">
                    <div className="flex items-center gap-3 flex-1 max-w-xs">
                      <div className="flex-1 h-2 rounded-full bg-white/20 overflow-hidden">
                        <div
                          className="h-full bg-brand-lime rounded-full"
                          style={{ width: `${pct}%` }}
                        />
                      </div>
                      <span className="font-mono text-xs font-bold text-brand-lime tabular-nums">
                        {ev.registeredCount}/{ev.capacity}
                      </span>
                    </div>
                    <span className="rounded-full bg-brand-vibrant px-3 py-0.5 font-mono text-[11px] font-bold text-black">
                      Free
                    </span>
                  </div>
                </article>
              );
            })}

            {/* Dashed New Event Slot */}
            <button
              type="button"
              onClick={() => setShowCreate(true)}
              className="retro-card-interactive w-full rounded-xl border-2 border-dashed border-black bg-surface-tint/70 hover:bg-brand-lime/40 py-8 px-6 flex items-center justify-center gap-3 text-black cursor-pointer"
            >
              <span className="flex h-10 w-10 items-center justify-center rounded-full border-2 border-black bg-brand-vibrant shadow-[2px_2px_0px_#000000]">
                <Plus className="h-5 w-5" aria-hidden="true" />
              </span>
              <span className="font-display text-base">Host an event</span>
            </button>
          </div>
        )}
      </div>
    </AppShell>
  );
}
