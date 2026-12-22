-- Add matricNumber to UniversityMembership (private by default, unique per university).
ALTER TABLE "UniversityMembership" ADD COLUMN "matricNumber" TEXT;

-- Enforce uniqueness of matricNumber within a university, allowing multiple NULLs
-- (students who have not yet provided a matric number).
CREATE UNIQUE INDEX "UniversityMembership_universityId_matricNumber_key"
    ON "UniversityMembership"("universityId", "matricNumber")
    WHERE "matricNumber" IS NOT NULL;

-- Membership-scoped verification history: every change to verificationStatus is
-- recorded with the actor who made it and an optional reason.
CREATE TABLE "UniversityMembershipVerificationHistory" (
    "id" TEXT NOT NULL,
    "membershipId" TEXT NOT NULL,
    "previousStatus" "MemberVerification" NOT NULL,
    "newStatus" "MemberVerification" NOT NULL,
    "actorId" TEXT NOT NULL,
    "reason" TEXT,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT "UniversityMembershipVerificationHistory_pkey" PRIMARY KEY ("id")
);

CREATE INDEX "UniversityMembershipVerificationHistory_membershipId_idx"
    ON "UniversityMembershipVerificationHistory"("membershipId");

CREATE INDEX "UniversityMembershipVerificationHistory_createdAt_idx"
    ON "UniversityMembershipVerificationHistory"("createdAt");

-- AddForeignKey
ALTER TABLE "UniversityMembershipVerificationHistory" ADD CONSTRAINT "UniversityMembershipVerificationHistory_membershipId_fkey" FOREIGN KEY ("membershipId") REFERENCES "UniversityMembership"("id") ON DELETE CASCADE ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "UniversityMembershipVerificationHistory" ADD CONSTRAINT "UniversityMembershipVerificationHistory_actorId_fkey" FOREIGN KEY ("actorId") REFERENCES "User"("id") ON DELETE CASCADE ON UPDATE CASCADE;
