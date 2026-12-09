import { getDataSourceMode } from '../config';
import { ApiError, apiRequest } from '../lib/apiClient';
import {
  mockCommunities,
  mockEvents,
  mockPosts,
  mockUniversities,
  mockUsers,
} from '../lib/mockData';
import type {
  Community,
  EventItem,
  PageResult,
  Post,
  SearchType,
  University,
  UserSummary,
} from '../types/api';

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

export interface SearchResults {
  users: UserSummary[];
  universities: University[];
  communities: Community[];
  events: EventItem[];
  posts: Post[];
}

export const searchService = {
  async search(query: string, type?: SearchType): Promise<SearchResults> {
    const q = query.trim();
    if (!q) {
      return { users: [], universities: [], communities: [], events: [], posts: [] };
    }

    if (getDataSourceMode() === 'mock') {
      await delay(180);
      const lc = q.toLowerCase();
      const allUsers = Object.values(mockUsers);
      const users =
        !type || type === 'users'
          ? allUsers.filter(
              (u) =>
                (u.displayName?.toLowerCase().includes(lc) ?? false) ||
                (u.bio?.toLowerCase().includes(lc) ?? false),
            )
          : [];
      const universities =
        !type || type === 'universities'
          ? mockUniversities.filter(
              (u) =>
                u.name.toLowerCase().includes(lc) ||
                u.slug.toLowerCase().includes(lc) ||
                (u.domain?.toLowerCase().includes(lc) ?? false),
            )
          : [];
      const communities =
        !type || type === 'communities'
          ? mockCommunities.filter(
              (c) =>
                c.name.toLowerCase().includes(lc) ||
                c.slug.toLowerCase().includes(lc) ||
                (c.description?.toLowerCase().includes(lc) ?? false),
            )
          : [];
      const events =
        !type || type === 'events'
          ? mockEvents.filter(
              (e) =>
                e.title.toLowerCase().includes(lc) ||
                (e.location?.toLowerCase().includes(lc) ?? false) ||
                (e.description?.toLowerCase().includes(lc) ?? false),
            )
          : [];
      const posts =
        !type || type === 'posts'
          ? mockPosts.filter((p) => p.content.toLowerCase().includes(lc))
          : [];

      return { users, universities, communities, events, posts };
    }

    const res = await apiRequest<Partial<SearchResults>>('/search', {
      query: { q, type, limit: 20 },
    });
    return {
      users: res.users ?? [],
      universities: res.universities ?? [],
      communities: res.communities ?? [],
      events: res.events ?? [],
      posts: res.posts ?? [],
    };
  },

  async getUniversityBySlug(slug: string): Promise<University> {
    if (getDataSourceMode() === 'mock') {
      await delay(150);
      const found = mockUniversities.find((u) => u.slug === slug);
      if (!found) throw new ApiError(404, 'NOT_FOUND', 'University not found.');
      return found;
    }

    return apiRequest<University>(`/universities/${encodeURIComponent(slug)}`);
  },

  async listUniversityPosts(slug: string): Promise<Post[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      const uni = mockUniversities.find((u) => u.slug === slug);
      if (!uni) return [];
      return mockPosts.filter((p) => p.universityId === uni.id && !p.deletedAt);
    }

    const page = await apiRequest<PageResult<Post>>(
      `/universities/${encodeURIComponent(slug)}/posts`,
      { query: { limit: 30 } },
    );
    return page.items;
  },

  async listUniversityEvents(slug: string): Promise<EventItem[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      const uni = mockUniversities.find((u) => u.slug === slug);
      if (!uni) return [];
      return mockEvents.filter((e) => e.universityId === uni.id);
    }

    const page = await apiRequest<PageResult<EventItem>>(
      `/universities/${encodeURIComponent(slug)}/events`,
      { query: { limit: 30 } },
    );
    return page.items;
  },
};
