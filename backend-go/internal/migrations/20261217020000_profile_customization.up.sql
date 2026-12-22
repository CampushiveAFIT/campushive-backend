-- Add username handle to User (unique, case-insensitive, optional).
ALTER TABLE "User" ADD COLUMN "username" TEXT;

-- Case-insensitive unique username index (multiple NULLs allowed).
CREATE UNIQUE INDEX "User_username_key" ON "User"(lower("username"))
    WHERE "username" IS NOT NULL;

-- User-level account and privacy preferences.
CREATE TABLE "UserPreference" (
    "userId" TEXT NOT NULL,
    "profileVisibility" TEXT NOT NULL DEFAULT 'PUBLIC'
        CHECK ("profileVisibility" IN ('PUBLIC', 'UNIVERSITY', 'FOLLOWERS', 'PRIVATE')),
    "followPrivacy" TEXT NOT NULL DEFAULT 'ANYONE'
        CHECK ("followPrivacy" IN ('ANYONE', 'FOLLOWERS', 'UNIVERSITY')),
    "emailDigestEnabled" BOOLEAN NOT NULL DEFAULT true,
    "marketingEmailsEnabled" BOOLEAN NOT NULL DEFAULT false,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updatedAt" TIMESTAMP(3) NOT NULL,

    CONSTRAINT "UserPreference_pkey" PRIMARY KEY ("userId")
);

-- AddForeignKey
ALTER TABLE "UserPreference" ADD CONSTRAINT "UserPreference_userId_fkey" FOREIGN KEY ("userId") REFERENCES "User"("id") ON DELETE CASCADE ON UPDATE CASCADE;
