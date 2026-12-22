import { io, type Socket } from 'socket.io-client';
import { config } from '../config';
import type { MessageItem, NotificationItem } from '../types/api';

export const REALTIME_EVENTS = {
  NOTIFICATION_CREATED: 'notification.created',
  MESSAGE_CREATED: 'message.created',
  MESSAGE_UPDATED: 'message.updated',
  MESSAGE_DELETED: 'message.deleted',
} as const;

export interface RealtimeListeners {
	onConnect?: () => void;
  onNotificationCreated?: (payload: NotificationItem) => void;
  onMessageCreated?: (payload: MessageItem) => void;
  onMessageUpdated?: (payload: MessageItem) => void;
  onMessageDeleted?: (payload: { id: string; conversationId: string }) => void;
}

class RealtimeManager {
  private socket: Socket | null = null;
  private listeners: RealtimeListeners = {};
  private readonly seenDeliveryIDs = new Set<string>();

  private isFirstDelivery(kind: string, id: string): boolean {
    const key = `${kind}:${id}`;
    if (this.seenDeliveryIDs.has(key)) return false;
    this.seenDeliveryIDs.add(key);
    if (this.seenDeliveryIDs.size > 1000) {
      const oldest = this.seenDeliveryIDs.values().next().value;
      if (oldest) this.seenDeliveryIDs.delete(oldest);
    }
    return true;
  }

  connect(accessToken: string): void {
    this.disconnect();
    this.socket = io(config.wsOrigin, {
      auth: { token: accessToken },
      transports: ['websocket', 'polling'],
      autoConnect: true,
    });

    this.socket.on('connect', () => {
      this.listeners.onConnect?.();
    });

    this.socket.on(REALTIME_EVENTS.NOTIFICATION_CREATED, (payload: NotificationItem) => {
      if (!this.isFirstDelivery('notification', payload.id)) return;
      this.listeners.onNotificationCreated?.(payload);
    });
    this.socket.on(REALTIME_EVENTS.MESSAGE_CREATED, (payload: MessageItem) => {
      if (!this.isFirstDelivery('message', payload.id)) return;
      this.listeners.onMessageCreated?.(payload);
    });
    this.socket.on(REALTIME_EVENTS.MESSAGE_UPDATED, (payload: MessageItem) => {
      this.listeners.onMessageUpdated?.(payload);
    });
    this.socket.on(
      REALTIME_EVENTS.MESSAGE_DELETED,
      (payload: { id: string; conversationId: string }) => {
        this.listeners.onMessageDeleted?.(payload);
      },
    );
  }

  setListeners(listeners: RealtimeListeners): void {
    this.listeners = listeners;
    if (this.socket?.connected) {
      this.listeners.onConnect?.();
    }
  }

  disconnect(): void {
    if (this.socket) {
      this.socket.removeAllListeners();
      this.socket.disconnect();
      this.socket = null;
    }
  }
}

export const realtime = new RealtimeManager();
