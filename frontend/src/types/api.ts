// ============================================================================
// Campus Hive — TypeScript types mirroring backend-go / Prisma domain models
// ============================================================================

export type ApiErrorCode =
  | 'VALIDATION_ERROR'
  | 'INVALID_CREDENTIALS'
  | 'DUPLICATE_EMAIL'
  | 'EXPIRED_TOKEN'
  | 'REVOKED_TOKEN'
  | 'WEAK_PASSWORD'
  | 'NOT_FOUND'
  | 'FORBIDDEN'
  | 'RATE_LIMITED'
  | 'CONFLICT'
  | 'PAYLOAD_TOO_LARGE'
  | 'INTERNAL_ERROR';

export interface ApiSuccess<T> {
  success: true;
  data: T;
}

export interface ApiFailure {
  success: false;
  error: {
    code: ApiErrorCode | string;
    message: string;
    details?: Record<string, unknown>;
  };
}

export type ApiEnvelope<T> = ApiSuccess<T> | ApiFailure;

export interface PageResult<T> {
  items: T[];
  nextCursor: string | null;
}

// ----------------------------------------------------------------------------
// Enums
// ----------------------------------------------------------------------------

export type Role = 'STUDENT' | 'STAFF' | 'MODERATOR' | 'UNIVERSITY_ADMIN';
export type VerificationStatus = 'UNVERIFIED' | 'PENDING' | 'VERIFIED' | 'REJECTED';

export type MembershipStatus = 'PENDING' | 'ACTIVE' | 'SUSPENDED' | 'REVOKED';
export type MembershipRole = 'STUDENT' | 'STAFF' | 'MODERATOR' | 'ADMIN';
export type MemberVerification = 'UNVERIFIED' | 'PENDING' | 'VERIFIED' | 'REJECTED';

export type CommunityType =
  | 'DEPARTMENT'
  | 'FACULTY'
  | 'HALL'
  | 'CLASS'
  | 'CLUB'
  | 'SOCIETY'
  | 'SPORTS'
  | 'GAMING'
  | 'PROJECT'
  | 'INTEREST'
  | 'OTHER';

export type CommunityVisibility = 'PUBLIC' | 'UNIVERSITY' | 'PRIVATE';
export type CommunityRole = 'MEMBER' | 'MODERATOR' | 'OWNER';
export type CommunityMemberStatus = 'ACTIVE' | 'SUSPENDED' | 'BANNED';

export type PostVisibility = 'PUBLIC' | 'UNIVERSITY' | 'COMMUNITY' | 'FOLLOWERS';

export type EventVisibility = 'PUBLIC' | 'UNIVERSITY' | 'COMMUNITY';
export type EventStatus = 'DRAFT' | 'PUBLISHED' | 'CANCELLED' | 'COMPLETED';
export type EventType =
  | 'MEETUP'
  | 'WORKSHOP'
  | 'SEMINAR'
  | 'SOCIAL'
  | 'SPORTS'
  | 'ACADEMIC'
  | 'OTHER';

export type TicketStatus = 'ACTIVE' | 'CANCELLED' | 'CHECKED_IN';

export type NotificationType = 'LIKE' | 'COMMENT' | 'FOLLOW' | 'EVENT_CANCELLED';

export type SearchType = 'users' | 'universities' | 'communities' | 'events' | 'posts';

// ----------------------------------------------------------------------------
// Entities
// ----------------------------------------------------------------------------

export interface UserSummary {
  id: string;
  displayName: string | null;
  avatarUrl: string | null;
  bio?: string | null;
  role?: Role;
}

export interface UserProfile extends UserSummary {
  email: string;
  role: Role;
  verificationStatus: VerificationStatus;
  isActive: boolean;
  emailVerifiedAt: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface AuthTokens {
  accessToken: string;
  refreshToken: string;
}

export interface LoginResponse extends AuthTokens {
  user: UserProfile;
}

export interface University {
  id: string;
  name: string;
  slug: string;
  domain: string | null;
  description: string | null;
  logoUrl: string | null;
  isActive: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface UniversityMembership {
  id: string;
  userId: string;
  universityId: string;
  university?: University;
  status: MembershipStatus;
  role: MembershipRole;
  verificationStatus: MemberVerification;
  createdAt: string;
  updatedAt: string;
}

export interface Community {
  id: string;
  universityId: string;
  name: string;
  slug: string;
  description: string | null;
  type: CommunityType;
  visibility: CommunityVisibility;
  ownerId: string | null;
  isActive: boolean;
  memberCount?: number;
  createdAt: string;
  updatedAt: string;
}

export interface CommunityMembership {
  id: string;
  userId: string;
  communityId: string;
  role: CommunityRole;
  status: CommunityMemberStatus;
  user?: UserSummary;
  createdAt: string;
  updatedAt: string;
}

export interface CommunityDetailResponse {
  community: Community;
  myMembership: CommunityMembership | null;
}

export interface EventItem {
  id: string;
  organizerId: string;
  organizer?: UserSummary;
  universityId: string;
  communityId: string | null;
  title: string;
  description: string | null;
  type: EventType;
  location: string | null;
  startsAt: string;
  endsAt: string | null;
  capacity: number;
  registrationDeadline: string | null;
  visibility: EventVisibility;
  status: EventStatus;
  registeredCount: number;
  createdAt: string;
  updatedAt: string;
}

export interface Ticket {
  id: string;
  eventId: string;
  event?: EventItem;
  userId: string;
  user?: UserSummary;
  ticketCode: string;
  status: TicketStatus;
  registeredAt: string;
  cancelledAt: string | null;
  checkedInAt: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface Post {
  id: string;
  authorId: string;
  author?: UserSummary;
  universityId: string;
  communityId: string | null;
  community?: Pick<Community, 'id' | 'name' | 'slug'> | null;
  eventId: string | null;
  event?: EventItem | null;
  content: string;
  visibility: PostVisibility;
  likeCount: number;
  commentCount: number;
  likedByMe?: boolean;
  deletedAt: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface Comment {
  id: string;
  postId: string;
  authorId: string;
  author?: UserSummary;
  content: string;
  deletedAt: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface NotificationItem {
  id: string;
  recipientId: string;
  actorId: string | null;
  actor?: UserSummary | null;
  type: NotificationType;
  title: string;
  body: string | null;
  data: Record<string, unknown> | null;
  isRead: boolean;
  readAt: string | null;
  createdAt: string;
}

export interface NotificationPreferences {
  userId: string;
  likesEnabled: boolean;
  commentsEnabled: boolean;
  followsEnabled: boolean;
  eventUpdatesEnabled: boolean;
}

export interface MessageItem {
  id: string;
  conversationId: string;
  senderId: string;
  sender?: UserSummary;
  clientMessageId: string;
  body: string;
  deletedAt: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface Conversation {
  id: string;
  type: 'DIRECT';
  otherUser: UserSummary;
  lastMessageAt: string | null;
  lastMessage: MessageItem | null;
  unreadCount: number;
  createdAt: string;
  updatedAt: string;
}
