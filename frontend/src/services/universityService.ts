import { getDataSourceMode } from '../config';
import { apiRequest } from '../lib/apiClient';
import { mockCurrentUser, mockUniversities } from '../lib/mockData';
import type { PageResult, University, UniversityMembership } from '../types/api';

const MOCK_UNI_STORAGE_KEY = 'campushive_mock_university_id';
const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

export const universityService = {
  async listUniversities(): Promise<University[]> {
    if (getDataSourceMode() === 'mock') {
      await delay(180);
      return mockUniversities;
    }
    const page = await apiRequest<PageResult<University>>('/universities', {
      query: { limit: 100 },
    });
    return page.items;
  },

  async getMyUniversity(): Promise<UniversityMembership | null> {
    if (getDataSourceMode() === 'mock') {
      const savedId = window.sessionStorage.getItem(MOCK_UNI_STORAGE_KEY);
      if (!savedId) return null;
      const uni = mockUniversities.find((u) => u.id === savedId);
      if (!uni) return null;
      return {
        id: `um-mock-${uni.id}`,
        userId: mockCurrentUser.id,
        universityId: uni.id,
        university: uni,
        status: 'ACTIVE',
        role: 'STUDENT',
        verificationStatus: 'VERIFIED',
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      };
    }

    try {
      return await apiRequest<UniversityMembership>('/users/me/university');
    } catch {
      return null;
    }
  },

  async joinUniversity(universityId: string): Promise<UniversityMembership> {
    if (getDataSourceMode() === 'mock') {
      await delay(260);
      window.sessionStorage.setItem(MOCK_UNI_STORAGE_KEY, universityId);
      const uni =
        mockUniversities.find((u) => u.id === universityId) ?? mockUniversities[0];
      return {
        id: `um-mock-${uni.id}`,
        userId: mockCurrentUser.id,
        universityId: uni.id,
        university: uni,
        status: 'ACTIVE',
        role: 'STUDENT',
        verificationStatus: 'VERIFIED',
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      };
    }

    return apiRequest<UniversityMembership>('/users/me/university', {
      method: 'POST',
      body: { universityId },
    });
  },

  clearMockUniversity(): void {
    window.sessionStorage.removeItem(MOCK_UNI_STORAGE_KEY);
  },
};
