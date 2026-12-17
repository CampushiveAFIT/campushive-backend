-- DropForeignKey
ALTER TABLE "PostMention" DROP CONSTRAINT IF EXISTS "PostMention_userId_fkey";
ALTER TABLE "PostMention" DROP CONSTRAINT IF EXISTS "PostMention_postId_fkey";
ALTER TABLE "PostHashtag" DROP CONSTRAINT IF EXISTS "PostHashtag_hashtagId_fkey";
ALTER TABLE "PostHashtag" DROP CONSTRAINT IF EXISTS "PostHashtag_postId_fkey";

-- DropIndex
DROP INDEX IF EXISTS "PostMention_userId_idx";
DROP INDEX IF EXISTS "PostHashtag_hashtagId_idx";
DROP INDEX IF EXISTS "Hashtag_postCount_idx";
DROP INDEX IF EXISTS "Hashtag_name_idx";
DROP INDEX IF EXISTS "Hashtag_name_key";

-- DropTable
DROP TABLE IF EXISTS "PostMention";
DROP TABLE IF EXISTS "PostHashtag";
DROP TABLE IF EXISTS "Hashtag";
