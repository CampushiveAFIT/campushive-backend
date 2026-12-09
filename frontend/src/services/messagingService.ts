import { getDataSourceMode } from '../config';
import { ApiError, apiRequest } from '../lib/apiClient';
import {
  mockConversations,
  mockCurrentUser,
  mockUsers,
} from '../lib/mockData';
import type { Conversation, MessageItem, PageResult } from '../types/api';

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

const minsAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString();

let mockConvStore: Conversation[] = [
  ...mockConversations,
  {
    id: 'conv-002',
    type: 'DIRECT',
    otherUser: mockUsers.zainab,
    lastMessageAt: minsAgo(48),
    lastMessage: {
      id: 'msg-002',
      conversationId: 'conv-002',
      senderId: mockUsers.zainab.id,
      clientMessageId: 'client-msg-002',
      body: 'Bringing the CSC 304 past questions to Hall B at 7pm.',
      deletedAt: null,
      createdAt: minsAgo(48),
      updatedAt: minsAgo(48),
    },
    unreadCount: 0,
    createdAt: minsAgo(120),
    updatedAt: minsAgo(48),
  },
];

// Stored newest-first to match backend GET /conversations/:id/messages
const mockMessagesStore: Record<string, MessageItem[]> = {
  'conv-001': [
    {
      id: 'msg-001',
      conversationId: 'conv-001',
      senderId: mockUsers.ibrahim.id,
      sender: mockUsers.ibrahim,
      clientMessageId: 'client-msg-001',
      body: 'Are you teaming up for the hackathon this weekend?',
      deletedAt: null,
      createdAt: minsAgo(10),
      updatedAt: minsAgo(10),
    },
    {
      id: 'msg-000',
      conversationId: 'conv-001',
      senderId: mockCurrentUser.id,
      sender: mockCurrentUser,
      clientMessageId: 'client-msg-000',
      body: 'Hey Ibrahim! Saw your drone hover test update—looks solid.',
      deletedAt: null,
      createdAt: minsAgo(16),
      updatedAt: minsAgo(16),
    },
  ],
  'conv-002': [
    {
      id: 'msg-002',
      conversationId: 'conv-002',
      senderId: mockUsers.zainab.id,
      sender: mockUsers.zainab,
      clientMessageId: 'client-msg-002',
      body: 'Bringing the CSC 304 past questions to Hall B at 7pm.',
      deletedAt: null,
      createdAt: minsAgo(48),
      updatedAt: minsAgo(48),
    },
  ],
};

export const messagingService = {
  async listConversations(): Promise<Conversation[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(140);
      return [...mockConvStore].sort(
        (a, b) =>
          Date.parse(b.lastMessageAt ?? b.updatedAt) -
          Date.parse(a.lastMessageAt ?? a.updatedAt),
      );
    }

    const page = await apiRequest<PageResult<Conversation>>('/conversations', {
      query: { limit: 50 },
    });
    return page.items;
  },

  async getOrCreateDirect(userId: string): Promise<Conversation> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      const existing = mockConvStore.find((c) => c.otherUser.id === userId);
      if (existing) return existing;

      const target =
        Object.values(mockUsers).find((u) => u.id === userId) ?? {
          id: userId,
          displayName: 'Campus Student',
          avatarUrl: null,
        };
      const now = new Date().toISOString();
      const created: Conversation = {
        id: `conv-${Date.now()}`,
        type: 'DIRECT',
        otherUser: target,
        lastMessageAt: null,
        lastMessage: null,
        unreadCount: 0,
        createdAt: now,
        updatedAt: now,
      };
      mockConvStore = [created, ...mockConvStore];
      mockMessagesStore[created.id] = [];
      return created;
    }

    return apiRequest<Conversation>('/conversations/direct', {
      method: 'POST',
      body: { userId },
    });
  },

  async listMessages(conversationId: string): Promise<MessageItem[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(120);
      return [...(mockMessagesStore[conversationId] ?? [])];
    }

    const page = await apiRequest<PageResult<MessageItem>>(
      `/conversations/${conversationId}/messages`,
      { query: { limit: 50 } },
    );
    return page.items;
  },

  async sendMessage(
    conversationId: string,
    body: string,
    clientMessageId: string,
    sender = mockCurrentUser,
  ): Promise<MessageItem> {
    if (getDataSourceMode() === 'mock') {
      await delay(140);
      const list = mockMessagesStore[conversationId] ?? [];
      // Idempotency check matching backend (senderId, clientMessageId)
      const duplicate = list.find((m) => m.clientMessageId === clientMessageId);
      if (duplicate) return duplicate;

      const now = new Date().toISOString();
      const created: MessageItem = {
        id: `msg-${Date.now()}`,
        conversationId,
        senderId: sender.id,
        sender,
        clientMessageId,
        body: body.trim(),
        deletedAt: null,
        createdAt: now,
        updatedAt: now,
      };
      mockMessagesStore[conversationId] = [created, ...list];
      mockConvStore = mockConvStore.map((c) =>
        c.id === conversationId
          ? { ...c, lastMessage: created, lastMessageAt: now, updatedAt: now }
          : c,
      );
      return created;
    }

    return apiRequest<MessageItem>(`/conversations/${conversationId}/messages`, {
      method: 'POST',
      body: { body: body.trim(), clientMessageId },
    });
  },

  async editMessage(messageId: string, body: string): Promise<MessageItem> {
    if (getDataSourceMode() === 'mock') {
      await delay(120);
      for (const convId of Object.keys(mockMessagesStore)) {
        const list = mockMessagesStore[convId];
        const idx = list.findIndex((m) => m.id === messageId);
        if (idx !== -1) {
          const updated: MessageItem = {
            ...list[idx],
            body: body.trim(),
            updatedAt: new Date().toISOString(),
          };
          list[idx] = updated;
          return updated;
        }
      }
      throw new ApiError(404, 'NOT_FOUND', 'Message not found.');
    }

    return apiRequest<MessageItem>(`/messages/${messageId}`, {
      method: 'PATCH',
      body: { body: body.trim() },
    });
  },

  async deleteMessage(messageId: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(120);
      for (const convId of Object.keys(mockMessagesStore)) {
        const list = mockMessagesStore[convId];
        const idx = list.findIndex((m) => m.id === messageId);
        if (idx !== -1) {
          list[idx] = {
            ...list[idx],
            deletedAt: new Date().toISOString(),
          };
          return;
        }
      }
      return;
    }

    await apiRequest(`/messages/${messageId}`, { method: 'DELETE' });
  },

  async markRead(conversationId: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      mockConvStore = mockConvStore.map((c) =>
        c.id === conversationId ? { ...c, unreadCount: 0 } : c,
      );
      return;
    }

    await apiRequest(`/conversations/${conversationId}/read`, { method: 'POST' });
  },
};
