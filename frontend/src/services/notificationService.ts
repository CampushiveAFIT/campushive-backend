import { getDataSourceMode } from '../config';
import { apiRequest } from '../lib/apiClient';
import { mockNotifications, mockUsers } from '../lib/mockData';
import type { NotificationItem, PageResult } from '../types/api';

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
const minsAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString();

let mockNotifsStore: NotificationItem[] = [
  ...mockNotifications,
  {
    id: 'notif-002',
    recipientId: 'u-demo-001',
    actorId: mockUsers.zainab.id,
    actor: mockUsers.zainab,
    type: 'COMMENT',
    title: 'Zainab Bello commented on your post',
    body: 'Are hardware + software hybrid projects allowed?',
    data: { postId: 'post-001' },
    isRead: false,
    readAt: null,
    createdAt: minsAgo(32),
  },
  {
    id: 'notif-003',
    recipientId: 'u-demo-001',
    actorId: mockUsers.chidi.id,
    actor: mockUsers.chidi,
    type: 'FOLLOW',
    title: 'Chidi Eze started following you',
    body: null,
    data: { userId: mockUsers.chidi.id },
    isRead: true,
    readAt: minsAgo(90),
    createdAt: minsAgo(110),
  },
];

export const notificationService = {
  async list(unreadOnly = false): Promise<NotificationItem[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(140);
      return unreadOnly
        ? mockNotifsStore.filter((n) => !n.isRead)
        : [...mockNotifsStore];
    }

    const page = await apiRequest<PageResult<NotificationItem>>('/notifications', {
      query: { limit: 50, unread: unreadOnly || undefined },
    });
    return page.items;
  },

  async markRead(id: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      mockNotifsStore = mockNotifsStore.map((n) =>
        n.id === id ? { ...n, isRead: true, readAt: new Date().toISOString() } : n,
      );
      return;
    }

    await apiRequest(`/notifications/${id}/read`, { method: 'POST' });
  },

  async markAllRead(): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      const now = new Date().toISOString();
      mockNotifsStore = mockNotifsStore.map((n) => ({
        ...n,
        isRead: true,
        readAt: n.readAt ?? now,
      }));
      return;
    }

    await apiRequest('/notifications/read-all', { method: 'POST' });
  },
};
