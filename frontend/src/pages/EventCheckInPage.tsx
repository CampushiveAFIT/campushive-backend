import { useState, type FormEvent } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowLeft,
  CheckCircle2,
  QrCode,
  Sparkles,
  XCircle,
} from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { mockTickets } from '../lib/mockData';
import { eventService } from '../services/eventService';
import type { Ticket } from '../types/api';
import { AppShell } from '../components/layout/AppShell';
import { RetroButton } from '../components/retro/RetroButton';
import { RetroInput } from '../components/retro/RetroInput';
import { RetroWindow } from '../components/retro/RetroWindow';

export function EventCheckInPage() {
  const { id = '' } = useParams();
  const queryClient = useQueryClient();
  const { dataSource } = useAuth();

  const [ticketCode, setTicketCode] = useState('');
  const [verifying, setVerifying] = useState(false);
  const [verifiedTicket, setVerifiedTicket] = useState<Ticket | null>(null);
  const [error, setError] = useState<string | null>(null);

  const { data: event } = useQuery({
    queryKey: ['event', id, dataSource],
    queryFn: () => eventService.getDetail(id),
    enabled: Boolean(id),
  });

  const handleVerify = async (e: FormEvent) => {
    e.preventDefault();
    if (!id || !ticketCode.trim()) return;
    setError(null);
    setVerifiedTicket(null);
    setVerifying(true);
    try {
      const checked = await eventService.verifyTicket(id, ticketCode);
      setVerifiedTicket(checked);
      setTicketCode('');
      await queryClient.invalidateQueries({ queryKey: ['my-tickets'] });
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Ticket verification failed.');
    } finally {
      setVerifying(false);
    }
  };

  return (
    <AppShell>
      <div className="space-y-5 max-w-lg mx-auto">
        <div>
          <Link
            to={`/events/${id}`}
            className="retro-press inline-flex items-center gap-2 rounded-lg border-2 border-black bg-white px-3.5 py-2 text-xs font-bold shadow-[3px_3px_0px_#000000] hover:bg-brand-lime"
          >
            <ArrowLeft className="h-4 w-4" aria-hidden="true" />
            Back to event
          </Link>
        </div>

        <RetroWindow
          title={event ? `Check-in · ${event.title}` : 'Ticket check-in'}
          barTone="deep"
          shadow="lg"
          bodyClassName="p-6 space-y-5"
        >
          <h1 className="font-display text-2xl tracking-[-0.02em]">
            Verify attendee ticket
          </h1>

          {verifiedTicket && (
            <div className="rounded-xl border-2 border-black bg-brand-vibrant p-4 shadow-[3px_3px_0px_#000000] flex items-start gap-3">
              <CheckCircle2 className="h-6 w-6 shrink-0 text-black" aria-hidden="true" />
              <div className="space-y-0.5">
                <p className="font-display text-base text-black">Checked in</p>
                <p className="text-sm font-bold text-black">
                  {verifiedTicket.user?.displayName ?? 'Attendee'}
                </p>
              </div>
            </div>
          )}

          {error && (
            <div
              role="alert"
              className="rounded-xl border-2 border-black bg-danger-bg p-4 shadow-[3px_3px_0px_#000000] flex items-start gap-3 text-danger"
            >
              <XCircle className="h-6 w-6 shrink-0" aria-hidden="true" />
              <p className="text-sm font-bold">{error}</p>
            </div>
          )}

          <form onSubmit={handleVerify} className="space-y-4">
            <RetroInput
              label="Ticket code"
              required
              placeholder="Scan or paste ticket code"
              value={ticketCode}
              onChange={(e) => setTicketCode(e.target.value)}
              className="font-mono text-xs"
            />

            <div className="space-y-2.5">
              <RetroButton
                type="submit"
                variant="primary"
                fullWidth
                loading={verifying}
                icon={<QrCode className="h-4 w-4" aria-hidden="true" />}
              >
                Verify &amp; check in
              </RetroButton>

              {dataSource === 'mock' && mockTickets[0] && (
                <RetroButton
                  type="button"
                  variant="white"
                  fullWidth
                  onClick={() => {
                    setTicketCode(mockTickets[0].ticketCode);
                    setError(null);
                  }}
                  icon={<Sparkles className="h-4 w-4 text-brand-deep" aria-hidden="true" />}
                >
                  Fill demo ticket code
                </RetroButton>
              )}
            </div>
          </form>
        </RetroWindow>
      </div>
    </AppShell>
  );
}
