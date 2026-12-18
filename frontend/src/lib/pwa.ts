import { getDataSourceMode } from '../config';
import { apiRequest } from './apiClient';

export async function registerServiceWorker(): Promise<ServiceWorkerRegistration | null> {
  if (typeof window === 'undefined' || !('serviceWorker' in navigator)) return null;
  try {
    return await navigator.serviceWorker.register('/sw.js', { scope: '/' });
  } catch {
    return null;
  }
}

export function getNotificationPermission(): NotificationPermission | 'unsupported' {
  if (typeof window === 'undefined' || !('Notification' in window)) {
    return 'unsupported';
  }
  return Notification.permission;
}

export async function requestNotificationPermission(): Promise<
  NotificationPermission | 'unsupported'
> {
  if (typeof window === 'undefined' || !('Notification' in window)) {
    return 'unsupported';
  }
  return Notification.requestPermission();
}

function urlBase64ToUint8Array(base64String: string): Uint8Array<ArrayBuffer> {
  const padding = '='.repeat((4 - (base64String.length % 4)) % 4);
  const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/');
  const rawData = window.atob(base64);
  const buffer = new ArrayBuffer(rawData.length);
  const outputArray = new Uint8Array(buffer);
  for (let i = 0; i < rawData.length; i++) {
    outputArray[i] = rawData.charCodeAt(i);
  }
  return outputArray;
}

/**
 * Requests OS notification permission and, when running against the live Go
 * backend with VAPID configured, registers the browser's Web Push subscription
 * via POST /api/v1/push/subscriptions.
 */
export async function enableWebPush(): Promise<{
  permission: NotificationPermission | 'unsupported';
  subscribed: boolean;
}> {
  const permission = await requestNotificationPermission();
  if (permission !== 'granted') {
    return { permission, subscribed: false };
  }

  if (getDataSourceMode() !== 'live' || !('PushManager' in window)) {
    return { permission, subscribed: false };
  }

  try {
    const reg =
      (await navigator.serviceWorker?.getRegistration()) ??
      (await registerServiceWorker());
    if (!reg) return { permission, subscribed: false };

    const { enabled, publicKey } = await apiRequest<{
      enabled: boolean;
      publicKey: string;
    }>('/push/vapid-public-key');

    if (!enabled || !publicKey) {
      return { permission, subscribed: false };
    }

    let sub = await reg.pushManager.getSubscription();
    if (!sub) {
      sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(publicKey),
      });
    }

    const json = sub.toJSON();
    if (json.endpoint && json.keys?.p256dh && json.keys?.auth) {
      await apiRequest('/push/subscriptions', {
        method: 'POST',
        body: {
          endpoint: json.endpoint,
          keys: { p256dh: json.keys.p256dh, auth: json.keys.auth },
        },
      });
      return { permission, subscribed: true };
    }
  } catch {
    // Gracefully fall back to foreground Socket.IO notifications
  }

  return { permission, subscribed: false };
}

export async function showRealtimeNotification(
  title: string,
  body?: string | null,
  url = '/',
  tag?: string,
): Promise<void> {
  if (typeof window === 'undefined' || !('Notification' in window)) return;
  if (Notification.permission !== 'granted') return;

  try {
    const reg = await navigator.serviceWorker?.getRegistration();
    if (reg) {
      await reg.showNotification(title, {
        body: body ?? undefined,
        icon: '/icon.svg',
        badge: '/icon.svg',
        data: { url },
        tag,
      });
      return;
    }
    new Notification(title, { body: body ?? undefined, icon: '/icon.svg', tag });
  } catch {
    // Ignore when blocked by browser background policy
  }
}
