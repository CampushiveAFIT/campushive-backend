-- Drop UserPreference table and username from User.
ALTER TABLE "UserPreference" DROP CONSTRAINT IF EXISTS "UserPreference_userId_fkey";
DROP TABLE IF EXISTS "UserPreference";

DROP INDEX IF EXISTS "User_username_key";
ALTER TABLE "User" DROP COLUMN IF EXISTS "username";
