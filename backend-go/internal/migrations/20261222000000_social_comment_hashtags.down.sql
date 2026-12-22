-- DropForeignKey
ALTER TABLE "CommentHashtag" DROP CONSTRAINT IF EXISTS "CommentHashtag_hashtagId_fkey";
ALTER TABLE "CommentHashtag" DROP CONSTRAINT IF EXISTS "CommentHashtag_commentId_fkey";

-- DropIndex
DROP INDEX IF EXISTS "CommentHashtag_hashtagId_idx";

-- DropTable
DROP TABLE IF EXISTS "CommentHashtag";
