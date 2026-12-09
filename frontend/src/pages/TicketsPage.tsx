import { useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { ArrowLeft, Calendar, Check, Copy, MapPin, Ticket as TicketIcon } from 'lucide-react';
import { QRCodeSVG } from 'qrcode.react';
import { useAuth } from '../context/AuthContext';
import { eventService } from '../services/eventService';
import { AppShell } from '../components/layout/AppShell';
import { RetroButton } from '../components/retro/RetroButton';

function formatStatus(status: string): string {
  return status.charAt(0) + status.slice(1).toLowerCase().replace(/_/g, ' ');
}

export function MyTicketsPage() {
  const navigate = useNavigate();
  const { dataSource } = useAuth();

  const { data: tickets = [], isLoading } = useQuery({
    queryKey: ['my-tickets', dataSource],
    queryFn: () => eventService.myTickets(),
  });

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
          <div className="space-y-4">
            {[1, 2].map((i) => (
              <div
                key={i}
                className="h-36 rounded-xl border-2 border-black/25 bg-white animate-pulse"
              />
            ))}
          </div>
        ) : tickets.length === 0 ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000] space-y-3">
            <p className="font-display text-xl">No tickets yet</p>
            <Link to="/events">
              <RetroButton variant="primary">Browse events</RetroButton>
            </Link>
          </div>
        ) : (
          <div className="space-y-4">
            {tickets.map((tkt) => (
              <article
                key={tkt.id}
                onClick={() => navigate(`/tickets/${tkt.id}`)}
                className="retro-card-interactive overflow-hidden rounded-xl border-2 border-black bg-white shadow-[5px_5px_0px_#000000] flex cursor-pointer"
              >
                <div className="w-24 shrink-0 bg-brand-lime border-r-2 border-dashed border-black flex items-center justify-center p-3">
                  <QRCodeSVG
                    value={tkt.ticketCode}
                    size={64}
                    bgColor="#B6EA36"
                    fgColor="#000000"
                  />
                </div>

                <div className="flex-1 min-w-0 p-4 flex flex-col justify-between gap-2">
                  <div className="flex items-start justify-between gap-2 flex-wrap">
                    <h2 className="font-display text-base sm:text-lg text-black leading-tight">
                      {tkt.event?.title ?? 'Campus event'}
                    </h2>
                    <span
                      className={`rounded-full border-2 border-black px-2.5 py-0.5 font-mono text-[11px] font-bold ${
                        tkt.status === 'ACTIVE'
                          ? 'bg-brand-vibrant text-black'
                          : tkt.status === 'CHECKED_IN'
                            ? 'bg-black text-brand-lime'
                            : 'bg-danger-bg text-danger'
                      }`}
                    >
                      {formatStatus(tkt.status)}
                    </span>
                  </div>

                  {tkt.event && (
                    <div className="flex items-center gap-3 flex-wrap font-mono text-xs font-bold text-ink-muted">
                      <span className="inline-flex items-center gap-1">
                        <Calendar className="h-3.5 w-3.5" aria-hidden="true" />
                        {new Date(tkt.event.startsAt).toLocaleDateString(undefined, {
                          month: 'short',
                          day: 'numeric',
                        })}
                      </span>
                      {tkt.event.location && (
                        <span className="inline-flex items-center gap-1">
                          <MapPin className="h-3.5 w-3.5" aria-hidden="true" />
                          {tkt.event.location}
                        </span>
                      )}
                    </div>
                  )}
                </div>
              </article>
            ))}
          </div>
        )}
      </div>
    </AppShell>
  );
}

export function TicketDetailPage() {
  const { id = '' } = useParams();
  const { dataSource } = useAuth();
  const [copied, setCopied] = useState(false);

  const { data: ticket, isLoading } = useQuery({
    queryKey: ['ticket', id, dataSource],
    queryFn: () => eventService.getTicket(id),
    enabled: Boolean(id),
  });

  const handleCopy = async () => {
    if (!ticket) return;
    await navigator.clipboard.writeText(ticket.ticketCode);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1800);
  };

  return (
    <AppShell>
      <div className="space-y-5 max-w-md mx-auto">
        <div>
          <Link
            to="/tickets"
            className="retro-press inline-flex items-center gap-2 rounded-lg border-2 border-black bg-white px-3.5 py-2 text-xs font-bold shadow-[3px_3px_0px_#000000] hover:bg-brand-lime"
          >
            <ArrowLeft className="h-4 w-4" aria-hidden="true" />
            My tickets
          </Link>
        </div>

        {isLoading ? (
          <div className="h-96 rounded-xl border-2 border-black/25 bg-white animate-pulse" />
        ) : !ticket ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
            <h1 className="font-display text-2xl">Ticket not found</h1>
          </div>
        ) : (
          <article className="animate-window-in overflow-hidden rounded-xl border-2 border-black bg-white shadow-[6px_6px_0px_#000000]">
            {/* Top Pass Header */}
            <div className="bg-black text-white px-5 py-4 flex items-center justify-between gap-2">
              <span className="inline-flex items-center gap-2 font-mono text-xs font-bold text-brand-lime">
                <TicketIcon className="h-4 w-4" aria-hidden="true" />
                Free entry pass
              </span>
              <span
                className={`rounded-full px-2.5 py-0.5 font-mono text-[11px] font-bold ${
                  ticket.status === 'ACTIVE'
                    ? 'bg-brand-vibrant text-black'
                    : ticket.status === 'CHECKED_IN'
                      ? 'bg-brand-lime text-black'
                      : 'bg-danger text-white'
                }`}
              >
                {formatStatus(ticket.status)}
              </span>
            </div>

            {/* Event Info */}
            <div className="p-6 space-y-3 border-b-2 border-dashed border-black">
              <h1 className="font-display text-2xl leading-tight text-black">
                {ticket.event?.title ?? 'Campus event'}
              </h1>
              {ticket.event && (
                <div className="space-y-1 text-xs font-bold text-ink-muted">
                  <p className="inline-flex items-center gap-1.5 font-mono">
                    <Calendar className="h-3.5 w-3.5 text-brand-deep" aria-hidden="true" />
                    {new Date(ticket.event.startsAt).toLocaleString(undefined, {
                      weekday: 'short',
                      month: 'short',
                      day: 'numeric',
                      hour: 'numeric',
                      minute: '2-digit',
                    })}
                  </p>
                  {ticket.event.location && (
                    <p className="flex items-center gap-1.5">
                      <MapPin className="h-3.5 w-3.5 text-brand-deep" aria-hidden="true" />
                      {ticket.event.location}
                    </p>
                  )}
                </div>
              )}
            </div>

            {/* QR Code Block */}
            <div className="p-6 flex flex-col items-center gap-4 bg-surface-tint">
              <div className="rounded-xl border-2 border-black bg-brand-lime p-4 shadow-[4px_4px_0px_#000000]">
                <QRCodeSVG
                  value={ticket.ticketCode}
                  size={196}
                  bgColor="#B6EA36"
                  fgColor="#000000"
                />
              </div>

              <div className="w-full space-y-2">
                <p className="font-mono text-[11px] font-semibold text-center text-ink-muted break-all">
                  {ticket.ticketCode}
                </p>
                <RetroButton
                  variant="white"
                  fullWidth
                  onClick={handleCopy}
                  icon={
                    copied ? (
                      <Check className="h-4 w-4 text-brand-deep" aria-hidden="true" />
                    ) : (
                      <Copy className="h-4 w-4" aria-hidden="true" />
                    )
                  }
                  className="py-2 text-xs"
                >
                  {copied ? 'Code copied' : 'Copy ticket code'}
                </RetroButton>
              </div>
            </div>
          </article>
        )}
      </div>
    </AppShell>
  );
}
