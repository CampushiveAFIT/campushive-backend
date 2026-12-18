CREATE TYPE "MessagingPrivacy" AS ENUM ('ANYONE', 'FOLLOWERS', 'UNIVERSITY');

ALTER TABLE "User"
    ADD COLUMN "messagingPrivacy" "MessagingPrivacy" NOT NULL DEFAULT 'FOLLOWERS';

-- The down migration cannot remove an enum label that may already be in use.
-- Make re-application after a reset safe when MENTION was retained.
ALTER TYPE "NotificationType" ADD VALUE IF NOT EXISTS 'MENTION';
