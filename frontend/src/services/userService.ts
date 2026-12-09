import { getDataSourceMode } from '../config';
import { ApiError, apiRequest } from '../lib/apiClient';
import {
  mockCurrentUser,
  mockPosts,
  mockUsers,
} from '../lib/mockData';
import type {
  NotificationPreferences,
  PageResult,
  Post,
  UserProfile,
  UserSummary,
} from '../types/api';
import { isPasswordValid } from './authService';

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

const mockFollowingIds = new Set<string>([mockUsers.ibrahim.id, mockUsers.zainab.id]);
const mockBlockedIds = new Set<string>();
let mockNotifPrefs: NotificationPreferences = {
  userId: mockCurrentUser.id,
  likesEnabled: true,
  commentsEnabled: true,
  followsEnabled: true,
  eventUpdatesEnabled: true,
};

export interface UpdateProfileInput {
  displayName?: string;
  bio?: string;
  avatarUrl?: string;
}

export const userService = {
  async getUserPosts(userId: string): Promise<Post[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(150);
      return mockPosts.filter((p) => p.authorId === userId && !p.deletedAt);
    }

    const page = await apiRequest<PageResult<Post>>(`/users/${userId}/posts`, {
      query: { limit: 30 },
    });
    return page.items;
  },

  async getFollowers(userId: string): Promise<UserSummary[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(140);
      return Object.values(mockUsers).filter((u) => u.id !== userId);
    }

    const page = await apiRequest<PageResult<UserSummary>>(
      `/users/${userId}/followers`,
      { query: { limit: 50 } },
    );
    return page.items;
  },

  async getFollowing(userId: string): Promise<UserSummary[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(140);
      if (userId === mockCurrentUser.id) {
        return Object.values(mockUsers).filter((u) => mockFollowingIds.has(u.id));
      }
      return [mockUsers.adaeze];
    }

    const page = await apiRequest<PageResult<UserSummary>>(
      `/users/${userId}/following`,
      { query: { limit: 50 } },
    );
    return page.items;
  },

  isFollowingMock(userId: string): boolean {
    return mockFollowingIds.has(userId);
  },

  isBlockedMock(userId: string): boolean {
    return mockBlockedIds.has(userId);
  },

  async follow(userId: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(120);
      mockFollowingIds.add(userId);
      return;
    }
    await apiRequest(`/users/${userId}/follow`, { method: 'POST' });
  },

  async unfollow(userId: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(120);
      mockFollowingIds.delete(userId);
      return;
    }
    await apiRequest(`/users/${userId}/follow`, { method: 'DELETE' });
  },

  async block(userId: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(140);
      mockBlockedIds.add(userId);
      mockFollowingIds.delete(userId);
      return;
    }
    await apiRequest(`/users/${userId}/block`, { method: 'POST' });
  },

  async unblock(userId: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(140);
      mockBlockedIds.delete(userId);
      return;
    }
    await apiRequest(`/users/${userId}/block`, { method: 'DELETE' });
  },

  async updateProfile(
    input: UpdateProfileInput,
    currentUser: UserProfile,
  ): Promise<UserProfile> {
    if (getDataSourceMode() === 'mock') {
      await delay(200);
      return {
        ...currentUser,
        displayName: input.displayName?.trim() || currentUser.displayName,
        bio: input.bio !== undefined ? input.bio.trim() || null : currentUser.bio,
        avatarUrl:
          input.avatarUrl !== undefined
            ? input.avatarUrl.trim() || null
            : currentUser.avatarUrl,
        updatedAt: new Date().toISOString(),
      };
    }

    return apiRequest<UserProfile>('/users/me', {
      method: 'PATCH',
      body: {
        ...(input.displayName !== undefined ? { displayName: input.displayName.trim() } : {}),
        ...(input.bio !== undefined ? { bio: input.bio.trim() } : {}),
        ...(input.avatarUrl ? { avatarUrl: input.avatarUrl.trim() } : {}),
      },
    });
  },

  async changePassword(currentPassword: string, newPassword: string): Promise<void> {
    if (!isPasswordValid(newPassword)) {
      throw new ApiError(
        400,
        'WEAK_PASSWORD',
        'New password needs 8+ characters, uppercase, lowercase, and a number.',
      );
    }
    if (getDataSourceMode() === 'mock') {
      await delay(260);
      if (!currentPassword) {
        throw new ApiError(401, 'INVALID_CREDENTIALS', 'Enter your current password.');
      }
      return;
    }

    await apiRequest('/auth/password/change', {
      method: 'POST',
      body: { currentPassword, newPassword },
    });
  },

  async getNotificationPreferences(): Promise<NotificationPreferences> {
    if (getDataSourceMode() === 'mock') {
      await delay(120);
      return { ...mockNotifPrefs };
    }
    return apiRequest<NotificationPreferences>('/users/me/notification-preferences');
  },

  async updateNotificationPreferences(
    patch: Partial<Omit<NotificationPreferences, 'userId'>>,
  ): Promise<NotificationPreferences> {
    if (getDataSourceMode() === 'mock') {
      await delay(140);
      mockNotifPrefs = { ...mockNotifPrefs, ...patch };
      return { ...mockNotifPrefs };
    }
    return apiRequest<NotificationPreferences>('/users/me/notification-preferences', {
      method: 'PATCH',
      body: patch,
    });
  },
};
