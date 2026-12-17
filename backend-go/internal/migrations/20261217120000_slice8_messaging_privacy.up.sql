CREATE TYPE "MessagingPrivacy" AS ENUM ('ANYONE', 'FOLLOWERS', 'UNIVERSITY');

ALTER TABLE "User"
    ADD COLUMN "messagingPrivacy" "MessagingPrivacy" NOT NULL DEFAULT 'ANYONE';

ALTER TYPE "NotificationType" ADD VALUE 'MENTION';
