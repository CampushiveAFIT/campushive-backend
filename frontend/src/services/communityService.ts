import { getDataSourceMode } from '../config';
import { ApiError, apiRequest } from '../lib/apiClient';
import {
  mockCommunities,
  mockCurrentUser,
  mockEvents,
  mockPosts,
  mockUsers,
} from '../lib/mockData';
import type {
  Community,
  CommunityDetailResponse,
  CommunityMembership,
  CommunityRole,
  CommunityType,
  CommunityVisibility,
  EventItem,
  PageResult,
  Post,
} from '../types/api';

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

let mockCommunitiesStore: Community[] = [...mockCommunities];

const mockMembersStore: Record<string, CommunityMembership[]> = {
  'comm-cs-001': [
    {
      id: 'cm-001',
      userId: mockCurrentUser.id,
      communityId: 'comm-cs-001',
      role: 'OWNER',
      status: 'ACTIVE',
      user: mockCurrentUser,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    },
    {
      id: 'cm-002',
      userId: mockUsers.ibrahim.id,
      communityId: 'comm-cs-001',
      role: 'MODERATOR',
      status: 'ACTIVE',
      user: mockUsers.ibrahim,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    },
    {
      id: 'cm-003',
      userId: mockUsers.zainab.id,
      communityId: 'comm-cs-001',
      role: 'MEMBER',
      status: 'ACTIVE',
      user: mockUsers.zainab,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    },
  ],
  'comm-aero-002': [
    {
      id: 'cm-004',
      userId: mockUsers.ibrahim.id,
      communityId: 'comm-aero-002',
      role: 'OWNER',
      status: 'ACTIVE',
      user: mockUsers.ibrahim,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    },
  ],
  'comm-cyber-003': [
    {
      id: 'cm-005',
      userId: mockUsers.zainab.id,
      communityId: 'comm-cyber-003',
      role: 'OWNER',
      status: 'ACTIVE',
      user: mockUsers.zainab,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    },
  ],
};

export interface CreateCommunityInput {
  universityId: string;
  name: string;
  slug: string;
  description?: string;
  type: CommunityType;
  visibility: CommunityVisibility;
}

export interface UpdateCommunityInput {
  name?: string;
  slug?: string;
  description?: string;
  type?: CommunityType;
  visibility?: CommunityVisibility;
}

export const SLUG_PATTERN = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;

export function slugifyCommunityName(name: string): string {
  return name
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 80);
}

export const communityService = {
  async listByUniversity(slug: string): Promise<Community[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(180);
      return mockCommunitiesStore.filter((c) => c.isActive);
    }
    const page = await apiRequest<PageResult<Community>>(
      `/universities/${encodeURIComponent(slug)}/communities`,
      { query: { limit: 100 } },
    );
    return page.items;
  },

  async create(input: CreateCommunityInput): Promise<Community> {
    if (getDataSourceMode() === 'mock') {
      await delay(260);
      if (!SLUG_PATTERN.test(input.slug)) {
        throw new ApiError(
          400,
          'VALIDATION_ERROR',
          'Slug must be lowercase letters, numbers, and single hyphens.',
        );
      }
      if (mockCommunitiesStore.some((c) => c.slug === input.slug && c.isActive)) {
        throw new ApiError(409, 'CONFLICT', 'A community with this slug already exists.');
      }
      const created: Community = {
        id: `comm-${Date.now()}`,
        universityId: input.universityId,
        name: input.name.trim(),
        slug: input.slug.trim(),
        description: input.description?.trim() || null,
        type: input.type,
        visibility: input.visibility,
        ownerId: mockCurrentUser.id,
        isActive: true,
        memberCount: 1,
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      };
      mockCommunitiesStore = [created, ...mockCommunitiesStore];
      mockMembersStore[created.id] = [
        {
          id: `cm-${Date.now()}`,
          userId: mockCurrentUser.id,
          communityId: created.id,
          role: 'OWNER',
          status: 'ACTIVE',
          user: mockCurrentUser,
          createdAt: created.createdAt,
          updatedAt: created.updatedAt,
        },
      ];
      return created;
    }

    return apiRequest<Community>('/communities', {
      method: 'POST',
      body: input,
    });
  },

  async getDetail(id: string): Promise<CommunityDetailResponse> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      const community = mockCommunitiesStore.find((c) => c.id === id && c.isActive);
      if (!community) throw new ApiError(404, 'NOT_FOUND', 'Community not found.');
      const members = mockMembersStore[id] ?? [];
      const myMembership =
        members.find((m) => m.userId === mockCurrentUser.id && m.status === 'ACTIVE') ?? null;
      return { community, myMembership };
    }

    return apiRequest<CommunityDetailResponse>(`/communities/${id}`);
  },

  async update(id: string, input: UpdateCommunityInput): Promise<Community> {
    if (getDataSourceMode() === 'mock') {
      await delay(200);
      const idx = mockCommunitiesStore.findIndex((c) => c.id === id);
      if (idx === -1) throw new ApiError(404, 'NOT_FOUND', 'Community not found.');
      const updated: Community = {
        ...mockCommunitiesStore[idx],
        ...input,
        updatedAt: new Date().toISOString(),
      };
      mockCommunitiesStore[idx] = updated;
      return updated;
    }

    return apiRequest<Community>(`/communities/${id}`, {
      method: 'PATCH',
      body: input,
    });
  },

  async deactivate(id: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(200);
      mockCommunitiesStore = mockCommunitiesStore.map((c) =>
        c.id === id ? { ...c, isActive: false } : c,
      );
      return;
    }

    await apiRequest(`/communities/${id}`, { method: 'DELETE' });
  },

  async join(id: string): Promise<CommunityMembership> {
    if (getDataSourceMode() === 'mock') {
      await delay(180);
      const list = mockMembersStore[id] ?? [];
      const existing = list.find((m) => m.userId === mockCurrentUser.id);
      if (existing) {
        existing.status = 'ACTIVE';
        return existing;
      }
      const created: CommunityMembership = {
        id: `cm-${Date.now()}`,
        userId: mockCurrentUser.id,
        communityId: id,
        role: 'MEMBER',
        status: 'ACTIVE',
        user: mockCurrentUser,
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      };
      mockMembersStore[id] = [...list, created];
      mockCommunitiesStore = mockCommunitiesStore.map((c) =>
        c.id === id ? { ...c, memberCount: (c.memberCount ?? 0) + 1 } : c,
      );
      return created;
    }

    return apiRequest<CommunityMembership>(`/communities/${id}/join`, {
      method: 'POST',
    });
  },

  async leave(id: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(180);
      const list = mockMembersStore[id] ?? [];
      const mine = list.find((m) => m.userId === mockCurrentUser.id);
      if (mine?.role === 'OWNER') {
        throw new ApiError(400, 'VALIDATION_ERROR', 'Community owners cannot leave.');
      }
      mockMembersStore[id] = list.filter((m) => m.userId !== mockCurrentUser.id);
      mockCommunitiesStore = mockCommunitiesStore.map((c) =>
        c.id === id ? { ...c, memberCount: Math.max(0, (c.memberCount ?? 1) - 1) } : c,
      );
      return;
    }

    await apiRequest(`/communities/${id}/leave`, { method: 'DELETE' });
  },

  async listMembers(id: string): Promise<CommunityMembership[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(150);
      return (mockMembersStore[id] ?? []).filter((m) => m.status === 'ACTIVE');
    }

    const page = await apiRequest<PageResult<CommunityMembership>>(
      `/communities/${id}/members`,
      { query: { limit: 100 } },
    );
    return page.items;
  },

  async updateMemberRole(
    communityId: string,
    userId: string,
    role: Exclude<CommunityRole, 'OWNER'>,
  ): Promise<CommunityMembership> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      const list = mockMembersStore[communityId] ?? [];
      const member = list.find((m) => m.userId === userId);
      if (!member) throw new ApiError(404, 'NOT_FOUND', 'Member not found.');
      member.role = role;
      return { ...member };
    }

    return apiRequest<CommunityMembership>(
      `/communities/${communityId}/members/${userId}`,
      { method: 'PATCH', body: { role } },
    );
  },

  async banMember(communityId: string, userId: string): Promise<void> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      mockMembersStore[communityId] = (mockMembersStore[communityId] ?? []).filter(
        (m) => m.userId !== userId,
      );
      mockCommunitiesStore = mockCommunitiesStore.map((c) =>
        c.id === communityId
          ? { ...c, memberCount: Math.max(0, (c.memberCount ?? 1) - 1) }
          : c,
      );
      return;
    }

    await apiRequest(`/communities/${communityId}/members/${userId}`, {
      method: 'DELETE',
    });
  },

  async listPosts(communityId: string): Promise<Post[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      return mockPosts.filter((p) => p.communityId === communityId && !p.deletedAt);
    }
    const page = await apiRequest<PageResult<Post>>(`/feed/community/${communityId}`, {
      query: { limit: 30 },
    });
    return page.items;
  },

  async listEvents(communityId: string): Promise<EventItem[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(160);
      return mockEvents.filter((e) => e.communityId === communityId);
    }
    const page = await apiRequest<PageResult<EventItem>>(
      `/communities/${communityId}/events`,
      { query: { limit: 30 } },
    );
    return page.items;
  },
};
