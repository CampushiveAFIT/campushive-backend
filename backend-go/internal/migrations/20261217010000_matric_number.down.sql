-- Drop verification history table and matricNumber from UniversityMembership.
ALTER TABLE "UniversityMembershipVerificationHistory" DROP CONSTRAINT IF EXISTS "UniversityMembershipVerificationHistory_membershipId_fkey";
ALTER TABLE "UniversityMembershipVerificationHistory" DROP CONSTRAINT IF EXISTS "UniversityMembershipVerificationHistory_actorId_fkey";
DROP INDEX IF EXISTS "UniversityMembershipVerificationHistory_createdAt_idx";
DROP INDEX IF EXISTS "UniversityMembershipVerificationHistory_membershipId_idx";
DROP TABLE IF EXISTS "UniversityMembershipVerificationHistory";

DROP INDEX IF EXISTS "UniversityMembership_universityId_matricNumber_key";
ALTER TABLE "UniversityMembership" DROP COLUMN IF EXISTS "matricNumber";
