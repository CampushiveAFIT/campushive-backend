-- PostgreSQL cannot remove an enum value while it may have been used. Keep the
-- MENTION label on rollback; the schema remains compatible with older code.
ALTER TABLE "User" DROP COLUMN IF EXISTS "messagingPrivacy";
DROP TYPE IF EXISTS "MessagingPrivacy";
