import { getDataSourceMode } from '../config';
import { ApiError, apiRequest } from '../lib/apiClient';
import {
  mockCurrentUser,
  mockEvents,
  mockTickets,
} from '../lib/mockData';
import type {
  EventItem,
  EventStatus,
  EventType,
  EventVisibility,
  PageResult,
  Ticket,
} from '../types/api';

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

let mockEventsStore: EventItem[] = [...mockEvents];
let mockTicketsStore: Ticket[] = [...mockTickets];

export interface EventFilters {
  upcoming?: boolean;
  mine?: boolean;
  status?: EventStatus;
  communityId?: string;
}

export interface CreateEventInput {
  title: string;
  description?: string;
  type: EventType;
  location?: string;
  startsAt: string;
  endsAt?: string;
  capacity: number;
  registrationDeadline?: string;
  visibility: EventVisibility;
  communityId?: string;
}

export interface UpdateEventInput extends Partial<CreateEventInput> {
  status?: EventStatus;
}

function generateMockTicketCode(): string {
  const bytes = new Uint8Array(24);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

export const eventService = {
  async list(filters: EventFilters = {}): Promise<EventItem[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(180);
      const nowMs = Date.now();
      return mockEventsStore.filter((ev) => {
        if (filters.mine && ev.organizerId !== mockCurrentUser.id) return false;
        if (filters.upcoming && Date.parse(ev.startsAt) < nowMs) return false;
        if (filters.status && ev.status !== filters.status) return false;
        if (filters.communityId && ev.communityId !== filters.communityId) return false;
        return true;
      });
    }

    const page = await apiRequest<PageResult<EventItem>>('/events', {
      query: {
        limit: 50,
        upcoming: filters.upcoming,
        mine: filters.mine,
        status: filters.status,
        communityId: filters.communityId,
      },
    });
    return page.items;
  },

  async getDetail(id: string): Promise<EventItem> {
    if (getDataSourceMode() === 'mock') {
      await delay(150);
      const found = mockEventsStore.find((e) => e.id === id);
      if (!found) throw new ApiError(404, 'NOT_FOUND', 'Event not found.');
      return found;
    }

    return apiRequest<EventItem>(`/events/${id}`);
  },

  async create(input: CreateEventInput): Promise<EventItem> {
    if (getDataSourceMode() === 'mock') {
      await delay(240);
      const now = new Date().toISOString();
      const created: EventItem = {
        id: `evt-${Date.now()}`,
        organizerId: mockCurrentUser.id,
        organizer: mockCurrentUser,
        universityId: 'uni-afit-001',
        communityId: input.communityId || null,
        title: input.title.trim(),
        description: input.description?.trim() || null,
        type: input.type,
        location: input.location?.trim() || null,
        startsAt: input.startsAt,
        endsAt: input.endsAt || null,
        capacity: input.capacity,
        registrationDeadline: input.registrationDeadline || null,
        visibility: input.visibility,
        // Matches Go backend: new events start as DRAFT
        status: 'DRAFT',
        registeredCount: 0,
        createdAt: now,
        updatedAt: now,
      };
      mockEventsStore = [created, ...mockEventsStore];
      return created;
    }

    return apiRequest<EventItem>('/events', {
      method: 'POST',
      body: input,
    });
  },

  async update(id: string, input: UpdateEventInput): Promise<EventItem> {
    if (getDataSourceMode() === 'mock') {
      await delay(200);
      const idx = mockEventsStore.findIndex((e) => e.id === id);
      if (idx === -1) throw new ApiError(404, 'NOT_FOUND', 'Event not found.');
      const updated: EventItem = {
        ...mockEventsStore[idx],
        ...input,
        updatedAt: new Date().toISOString(),
      };
      mockEventsStore[idx] = updated;
      return updated;
    }

    return apiRequest<EventItem>(`/events/${id}`, {
      method: 'PATCH',
      body: input,
    });
  },

  async cancelEvent(id: string): Promise<EventItem> {
    if (getDataSourceMode() === 'mock') {
      await delay(200);
      const idx = mockEventsStore.findIndex((e) => e.id === id);
      if (idx === -1) throw new ApiError(404, 'NOT_FOUND', 'Event not found.');
      const cancelled: EventItem = {
        ...mockEventsStore[idx],
        status: 'CANCELLED',
        updatedAt: new Date().toISOString(),
      };
      mockEventsStore[idx] = cancelled;
      return cancelled;
    }

    return apiRequest<EventItem>(`/events/${id}`, { method: 'DELETE' });
  },

  async register(eventId: string): Promise<Ticket> {
    if (getDataSourceMode() === 'mock') {
      await delay(220);
      const evIdx = mockEventsStore.findIndex((e) => e.id === eventId);
      if (evIdx === -1) throw new ApiError(404, 'NOT_FOUND', 'Event not found.');
      const ev = mockEventsStore[evIdx];
      if (ev.status !== 'PUBLISHED') {
        throw new ApiError(400, 'VALIDATION_ERROR', 'Event is not open for registration.');
      }

      const existingIdx = mockTicketsStore.findIndex(
        (t) => t.eventId === eventId && t.userId === mockCurrentUser.id,
      );
      if (existingIdx !== -1 && mockTicketsStore[existingIdx].status === 'ACTIVE') {
        return mockTicketsStore[existingIdx];
      }

      if (ev.registeredCount >= ev.capacity) {
        throw new ApiError(409, 'CONFLICT', 'Event has reached capacity.');
      }

      const now = new Date().toISOString();
      const ticket: Ticket = {
        id: existingIdx !== -1 ? mockTicketsStore[existingIdx].id : `tkt-${Date.now()}`,
        eventId,
        event: ev,
        userId: mockCurrentUser.id,
        user: mockCurrentUser,
        ticketCode: generateMockTicketCode(),
        status: 'ACTIVE',
        registeredAt: now,
        cancelledAt: null,
        checkedInAt: null,
        createdAt: now,
        updatedAt: now,
      };

      if (existingIdx !== -1) {
        mockTicketsStore[existingIdx] = ticket;
      } else {
        mockTicketsStore = [ticket, ...mockTicketsStore];
      }

      mockEventsStore[evIdx] = { ...ev, registeredCount: ev.registeredCount + 1 };
      return ticket;
    }

    return apiRequest<Ticket>(`/events/${eventId}/register`, { method: 'POST' });
  },

  async cancelRegistration(eventId: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(180);
      const tktIdx = mockTicketsStore.findIndex(
        (t) => t.eventId === eventId && t.userId === mockCurrentUser.id && t.status === 'ACTIVE',
      );
      if (tktIdx === -1) return;
      mockTicketsStore[tktIdx] = {
        ...mockTicketsStore[tktIdx],
        status: 'CANCELLED',
        cancelledAt: new Date().toISOString(),
      };
      mockEventsStore = mockEventsStore.map((e) =>
        e.id === eventId
          ? { ...e, registeredCount: Math.max(0, e.registeredCount - 1) }
          : e,
      );
      return;
    }

    await apiRequest(`/events/${eventId}/registration`, { method: 'DELETE' });
  },

  async myTickets(): Promise<Ticket[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      return mockTicketsStore.map((t) => ({
        ...t,
        event: mockEventsStore.find((e) => e.id === t.eventId) ?? t.event,
      }));
    }

    const page = await apiRequest<PageResult<Ticket>>('/users/me/tickets', {
      query: { limit: 50 },
    });
    return page.items;
  },

  async getTicket(id: string): Promise<Ticket> {
    if (getDataSourceMode() === 'mock') {
      await delay(150);
      const found = mockTicketsStore.find((t) => t.id === id);
      if (!found) throw new ApiError(404, 'NOT_FOUND', 'Ticket not found.');
      return {
        ...found,
        event: mockEventsStore.find((e) => e.id === found.eventId) ?? found.event,
      };
    }

    return apiRequest<Ticket>(`/tickets/${id}`);
  },

  async verifyTicket(eventId: string, ticketCode: string): Promise<Ticket> {
    if (getDataSourceMode() === 'mock') {
      await delay(220);
      const idx = mockTicketsStore.findIndex(
        (t) => t.eventId === eventId && t.ticketCode === ticketCode.trim(),
      );
      if (idx === -1) {
        throw new ApiError(404, 'NOT_FOUND', 'Invalid ticket code for this event.');
      }
      const ticket = mockTicketsStore[idx];
      if (ticket.status === 'CANCELLED') {
        throw new ApiError(409, 'CONFLICT', 'This ticket was cancelled.');
      }
      if (ticket.status === 'CHECKED_IN') {
        throw new ApiError(409, 'CONFLICT', 'Ticket already checked in.');
      }
      const checked: Ticket = {
        ...ticket,
        status: 'CHECKED_IN',
        checkedInAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      };
      mockTicketsStore[idx] = checked;
      return checked;
    }

    return apiRequest<Ticket>(`/events/${eventId}/tickets/verify`, {
      method: 'POST',
      body: { ticketCode: ticketCode.trim() },
    });
  },
};
