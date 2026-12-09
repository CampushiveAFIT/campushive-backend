import { useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowLeft,
  Calendar,
  CheckCircle2,
  MapPin,
  QrCode,
  Rocket,
  Ticket as TicketIcon,
  XCircle,
} from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { useConfirm } from '../context/ConfirmContext';
import { eventService } from '../services/eventService';
import { AppShell } from '../components/layout/AppShell';
import { RetroButton } from '../components/retro/RetroButton';
import { RetroWindow } from '../components/retro/RetroWindow';

function formatLabel(raw: string): string {
  return raw.charAt(0) + raw.slice(1).toLowerCase().replace(/_/g, ' ');
}

export function EventDetailPage() {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const queryClient = useQueryClient();
  const { user, dataSource } = useAuth();

  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const { data: event, isLoading } = useQuery({
    queryKey: ['event', id, dataSource],
    queryFn: () => eventService.getDetail(id),
    enabled: Boolean(id),
  });

  const { data: myTickets = [] } = useQuery({
    queryKey: ['my-tickets', dataSource],
    queryFn: () => eventService.myTickets(),
  });

  const myActiveTicket = myTickets.find(
    (t) => t.eventId === id && (t.status === 'ACTIVE' || t.status === 'CHECKED_IN'),
  );

  const isOrganizer = Boolean(event && user && event.organizerId === user.id);

  const refresh = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['event', id] }),
      queryClient.invalidateQueries({ queryKey: ['events'] }),
      queryClient.invalidateQueries({ queryKey: ['my-tickets'] }),
    ]);
  };

  const handleRegister = async () => {
    if (!id) return;
    setError(null);
    setBusy(true);
    try {
      const ticket = await eventService.register(id);
      await refresh();
      navigate(`/tickets/${ticket.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Registration failed.');
    } finally {
      setBusy(false);
    }
  };

  const handleCancelRegistration = async () => {
    if (!id) return;
    const ok = await confirm({
      title: 'Cancel your RSVP?',
      message: 'Your QR ticket will be deactivated and your seat released.',
      confirmLabel: 'Cancel RSVP',
    });
    if (!ok) return;
    setError(null);
    setBusy(true);
    try {
      await eventService.cancelRegistration(id);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not cancel registration.');
    } finally {
      setBusy(false);
    }
  };

  const handleStatusChange = async (status: 'PUBLISHED' | 'COMPLETED') => {
    if (!id) return;
    setError(null);
    setBusy(true);
    try {
      await eventService.update(id, { status });
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Status update failed.');
    } finally {
      setBusy(false);
    }
  };

  const handleCancelEvent = async () => {
    if (!id) return;
    const ok = await confirm({
      title: 'Cancel this event?',
      message: 'Registered attendees will be notified of the cancellation.',
      confirmLabel: 'Cancel event',
    });
    if (!ok) return;
    setError(null);
    setBusy(true);
    try {
      await eventService.cancelEvent(id);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not cancel event.');
    } finally {
      setBusy(false);
    }
  };

  const pct = event
    ? Math.min(100, Math.round((event.registeredCount / Math.max(1, event.capacity)) * 100))
    : 0;

  return (
    <AppShell>
      <div className="space-y-5">
        <div>
          <Link
            to="/events"
            className="retro-press inline-flex items-center gap-2 rounded-lg border-2 border-black bg-white px-3.5 py-2 text-xs font-bold shadow-[3px_3px_0px_#000000] hover:bg-brand-lime"
          >
            <ArrowLeft className="h-4 w-4" aria-hidden="true" />
            Events
          </Link>
        </div>

        {isLoading ? (
          <div className="h-64 rounded-xl border-2 border-black/25 bg-white animate-pulse" />
        ) : !event ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
            <h1 className="font-display text-2xl">Event not found</h1>
          </div>
        ) : (
          <>
            {error && (
              <div
                role="alert"
                className="rounded-xl border-2 border-black bg-danger-bg px-4 py-3 text-sm font-bold text-danger shadow-[3px_3px_0px_#000000]"
              >
                {error}
              </div>
            )}

            {/* Main Event Card */}
            <section className="overflow-hidden rounded-xl border-2 border-black bg-white shadow-[5px_5px_0px_#000000]">
              <div className="p-6 space-y-5">
                <div className="flex items-start justify-between gap-4 flex-wrap">
                  <div className="space-y-2 min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="rounded-full border-2 border-black bg-brand-lime px-2.5 py-0.5 font-mono text-[11px] font-bold">
                        {formatLabel(event.type)}
                      </span>
                      <span className="rounded-full border-2 border-black bg-surface-subtle px-2.5 py-0.5 font-mono text-[11px] font-bold">
                        {formatLabel(event.visibility)}
                      </span>
                      <span
                        className={`rounded-full border-2 border-black px-2.5 py-0.5 font-mono text-[11px] font-bold ${
                          event.status === 'PUBLISHED'
                            ? 'bg-brand-vibrant text-black'
                            : event.status === 'CANCELLED'
                              ? 'bg-danger-bg text-danger'
                              : 'bg-black text-brand-lime'
                        }`}
                      >
                        {formatLabel(event.status)}
                      </span>
                    </div>

                    <h1 className="font-display text-2xl sm:text-3xl leading-tight tracking-[-0.02em] text-black">
                      {event.title}
                    </h1>
                  </div>
                </div>

                {event.description && (
                  <p className="text-[15px] font-medium leading-relaxed text-black whitespace-pre-wrap max-w-[66ch]">
                    {event.description}
                  </p>
                )}

                <div className="grid sm:grid-cols-2 gap-3 pt-1">
                  <div className="rounded-lg border-2 border-black bg-surface-tint p-3.5 flex items-center gap-3">
                    <Calendar className="h-5 w-5 shrink-0 text-brand-deep" aria-hidden="true" />
                    <div className="min-w-0">
                      <p className="text-xs font-bold text-ink-muted">Date &amp; time</p>
                      <p className="font-mono text-xs font-bold text-black">
                        {new Date(event.startsAt).toLocaleString(undefined, {
                          weekday: 'short',
                          month: 'short',
                          day: 'numeric',
                          hour: 'numeric',
                          minute: '2-digit',
                        })}
                      </p>
                    </div>
                  </div>

                  {event.location && (
                    <div className="rounded-lg border-2 border-black bg-surface-tint p-3.5 flex items-center gap-3">
                      <MapPin className="h-5 w-5 shrink-0 text-brand-deep" aria-hidden="true" />
                      <div className="min-w-0">
                        <p className="text-xs font-bold text-ink-muted">Location</p>
                        <p className="text-sm font-bold text-black truncate">
                          {event.location}
                        </p>
                      </div>
                    </div>
                  )}
                </div>

                {/* Attendee Registration CTA */}
                <div className="flex items-center gap-3 flex-wrap pt-2">
                  {myActiveTicket ? (
                    <>
                      <Link to={`/tickets/${myActiveTicket.id}`}>
                        <RetroButton
                          variant="primary"
                          icon={<TicketIcon className="h-4 w-4" aria-hidden="true" />}
                        >
                          View QR ticket
                        </RetroButton>
                      </Link>
                      {myActiveTicket.status === 'ACTIVE' && (
                        <RetroButton
                          variant="white"
                          loading={busy}
                          onClick={handleCancelRegistration}
                        >
                          Cancel RSVP
                        </RetroButton>
                      )}
                    </>
                  ) : event.status === 'PUBLISHED' ? (
                    <RetroButton
                      variant="primary"
                      loading={busy}
                      disabled={event.registeredCount >= event.capacity}
                      onClick={handleRegister}
                      icon={<TicketIcon className="h-4 w-4" aria-hidden="true" />}
                    >
                      {event.registeredCount >= event.capacity
                        ? 'Sold out'
                        : 'Claim free ticket'}
                    </RetroButton>
                  ) : null}
                </div>
              </div>

              {/* Anchored Black Capacity Bar */}
              <div className="bg-black text-white px-6 py-3 flex items-center justify-between gap-4">
                <div className="flex items-center gap-3 flex-1 max-w-sm">
                  <div className="flex-1 h-2 rounded-full bg-white/20 overflow-hidden">
                    <div
                      className="h-full bg-brand-lime rounded-full"
                      style={{ width: `${pct}%` }}
                    />
                  </div>
                  <span className="font-mono text-xs font-bold text-brand-lime tabular-nums">
                    {event.registeredCount}/{event.capacity} going
                  </span>
                </div>
                <span className="font-mono text-xs text-white/80">
                  Hosted by {event.organizer?.displayName ?? 'Organizer'}
                </span>
              </div>
            </section>

            {/* Organizer Controls */}
            {isOrganizer && (
              <RetroWindow
                title="Organizer controls"
                barTone="lime"
                shadow="md"
                bodyClassName="p-5 flex items-center gap-3 flex-wrap"
              >
                {event.status === 'DRAFT' && (
                  <RetroButton
                    variant="primary"
                    loading={busy}
                    onClick={() => handleStatusChange('PUBLISHED')}
                    icon={<Rocket className="h-4 w-4" aria-hidden="true" />}
                    className="py-2.5 text-xs"
                  >
                    Publish event
                  </RetroButton>
                )}

                {event.status === 'PUBLISHED' && (
                  <>
                    <Link to={`/events/${event.id}/check-in`}>
                      <RetroButton
                        variant="black"
                        icon={<QrCode className="h-4 w-4" aria-hidden="true" />}
                        className="py-2.5 text-xs"
                      >
                        Ticket check-in
                      </RetroButton>
                    </Link>
                    <RetroButton
                      variant="white"
                      loading={busy}
                      onClick={() => handleStatusChange('COMPLETED')}
                      icon={<CheckCircle2 className="h-4 w-4" aria-hidden="true" />}
                      className="py-2.5 text-xs"
                    >
                      Mark completed
                    </RetroButton>
                  </>
                )}

                {event.status !== 'CANCELLED' && event.status !== 'COMPLETED' && (
                  <RetroButton
                    variant="white"
                    loading={busy}
                    onClick={handleCancelEvent}
                    icon={<XCircle className="h-4 w-4 text-danger" aria-hidden="true" />}
                    className="py-2.5 text-xs text-danger border-danger"
                  >
                    Cancel event
                  </RetroButton>
                )}
              </RetroWindow>
            )}
          </>
        )}
      </div>
    </AppShell>
  );
}
