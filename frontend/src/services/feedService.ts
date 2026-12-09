import { getDataSourceMode } from '../config';
import { ApiError, apiRequest } from '../lib/apiClient';
import {
  mockCommentsByPost,
  mockCommunities,
  mockConversations,
  mockCurrentUser,
  mockEvents,
  mockNotifications,
  mockPosts,
} from '../lib/mockData';
import type {
  Comment,
  PageResult,
  Post,
  PostVisibility,
} from '../types/api';

export type FeedTab = 'home' | 'university' | 'explore';

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

// In-memory mutable mock store for instant local interaction
let mockPostsStore: Post[] = [...mockPosts];
const mockCommentsStore: Record<string, Comment[]> = Object.fromEntries(
  Object.entries(mockCommentsByPost).map(([k, v]) => [k, [...v]]),
);

export interface CreatePostInput {
  content: string;
  visibility: PostVisibility;
  communityId?: string;
  eventId?: string;
}

export const feedService = {
  async getFeed(tab: FeedTab, cursor?: string): Promise<PageResult<Post>> {
    if (getDataSourceMode() === 'mock') {
      await delay(220);
      const filtered =
        tab === 'explore'
          ? mockPostsStore.filter((p) => p.visibility === 'PUBLIC' && !p.deletedAt)
          : tab === 'university'
            ? mockPostsStore.filter((p) => !p.deletedAt)
            : mockPostsStore.filter((p) => !p.deletedAt);
      return { items: filtered, nextCursor: null };
    }

    const endpoint =
      tab === 'home'
        ? '/feed/home'
        : tab === 'university'
          ? '/feed/university'
          : '/feed/explore';

    return apiRequest<PageResult<Post>>(endpoint, {
      query: { limit: 20, cursor },
    });
  },

  async getPost(id: string): Promise<Post> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      const found = mockPostsStore.find((p) => p.id === id && !p.deletedAt);
      if (!found) {
        throw new ApiError(404, 'NOT_FOUND', 'Post not found.');
      }
      return found;
    }

    return apiRequest<Post>(`/posts/${id}`);
  },

  async createPost(input: CreatePostInput, author = mockCurrentUser): Promise<Post> {
    if (getDataSourceMode() === 'mock') {
      await delay(260);
      const community = input.communityId
        ? mockCommunities.find((c) => c.id === input.communityId) ?? null
        : null;
      const event = input.eventId
        ? mockEvents.find((e) => e.id === input.eventId) ?? null
        : null;
      const created: Post = {
        id: `post-${Date.now()}`,
        authorId: author.id,
        author,
        universityId: 'uni-afit-001',
        communityId: community?.id ?? null,
        community: community
          ? { id: community.id, name: community.name, slug: community.slug }
          : null,
        eventId: event?.id ?? null,
        event,
        content: input.content.trim(),
        visibility: input.visibility,
        likeCount: 0,
        commentCount: 0,
        likedByMe: false,
        deletedAt: null,
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      };
      mockPostsStore = [created, ...mockPostsStore];
      return created;
    }

    return apiRequest<Post>('/posts', {
      method: 'POST',
      body: {
        content: input.content.trim(),
        visibility: input.visibility,
        ...(input.communityId ? { communityId: input.communityId } : {}),
        ...(input.eventId ? { eventId: input.eventId } : {}),
      },
    });
  },

  async deletePost(id: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(180);
      mockPostsStore = mockPostsStore.filter((p) => p.id !== id);
      return;
    }

    await apiRequest(`/posts/${id}`, { method: 'DELETE' });
  },

  async toggleLike(
    postId: string,
    currentlyLiked: boolean,
  ): Promise<{ liked: boolean; likeCount: number }> {
    if (getDataSourceMode() === 'mock') {
      await delay(120);
      const idx = mockPostsStore.findIndex((p) => p.id === postId);
      if (idx === -1) throw new ApiError(404, 'NOT_FOUND', 'Post not found.');
      const nextLiked = !currentlyLiked;
      const nextCount = Math.max(0, mockPostsStore[idx].likeCount + (nextLiked ? 1 : -1));
      mockPostsStore[idx] = {
        ...mockPostsStore[idx],
        likedByMe: nextLiked,
        likeCount: nextCount,
      };
      return { liked: nextLiked, likeCount: nextCount };
    }

    return apiRequest<{ liked: boolean; likeCount: number }>(
      `/posts/${postId}/like`,
      { method: currentlyLiked ? 'DELETE' : 'POST' },
    );
  },

  async getComments(postId: string, cursor?: string): Promise<PageResult<Comment>> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      return { items: mockCommentsStore[postId] ?? [], nextCursor: null };
    }

    return apiRequest<PageResult<Comment>>(`/posts/${postId}/comments`, {
      query: { limit: 30, cursor },
    });
  },

  async createComment(
    postId: string,
    content: string,
    author = mockCurrentUser,
  ): Promise<Comment> {
    if (getDataSourceMode() === 'mock') {
      await delay(200);
      const created: Comment = {
        id: `cmt-${Date.now()}`,
        postId,
        authorId: author.id,
        author,
        content: content.trim(),
        deletedAt: null,
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      };
      mockCommentsStore[postId] = [...(mockCommentsStore[postId] ?? []), created];
      mockPostsStore = mockPostsStore.map((p) =>
        p.id === postId ? { ...p, commentCount: p.commentCount + 1 } : p,
      );
      return created;
    }

    return apiRequest<Comment>(`/posts/${postId}/comments`, {
      method: 'POST',
      body: { content: content.trim() },
    });
  },

  async updateComment(commentId: string, content: string): Promise<Comment> {
    if (getDataSourceMode() === 'mock') {
      await delay(180);
      for (const postId of Object.keys(mockCommentsStore)) {
        const list = mockCommentsStore[postId];
        const idx = list.findIndex((c) => c.id === commentId);
        if (idx !== -1) {
          const updated: Comment = {
            ...list[idx],
            content: content.trim(),
            updatedAt: new Date().toISOString(),
          };
          list[idx] = updated;
          return updated;
        }
      }
      throw new ApiError(404, 'NOT_FOUND', 'Comment not found.');
    }

    return apiRequest<Comment>(`/comments/${commentId}`, {
      method: 'PATCH',
      body: { content: content.trim() },
    });
  },

  async deleteComment(postId: string, commentId: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      mockCommentsStore[postId] = (mockCommentsStore[postId] ?? []).filter(
        (c) => c.id !== commentId,
      );
      mockPostsStore = mockPostsStore.map((p) =>
        p.id === postId ? { ...p, commentCount: Math.max(0, p.commentCount - 1) } : p,
      );
      return;
    }

    await apiRequest(`/comments/${commentId}`, { method: 'DELETE' });
  },

  async getUnreadCounts(): Promise<{ notifications: number; messages: number }> {
    if (getDataSourceMode() === 'mock') {
      return {
        notifications: mockNotifications.filter((n) => !n.isRead).length,
        messages: mockConversations.reduce((sum, c) => sum + c.unreadCount, 0),
      };
    }

    type UnreadResponse = { count?: number; unreadCount?: number };
    const [notifs, msgs] = await Promise.all([
      apiRequest<UnreadResponse>('/notifications/unread-count').catch(
        (): UnreadResponse => ({ count: 0 }),
      ),
      apiRequest<UnreadResponse>('/conversations/unread-count').catch(
        (): UnreadResponse => ({ count: 0 }),
      ),
    ]);
    return {
      notifications: notifs.unreadCount ?? notifs.count ?? 0,
      messages: msgs.unreadCount ?? msgs.count ?? 0,
    };
  },
};
