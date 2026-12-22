-- DropForeignKey
ALTER TABLE "Bookmark" DROP CONSTRAINT IF EXISTS "Bookmark_postId_fkey";
ALTER TABLE "Bookmark" DROP CONSTRAINT IF EXISTS "Bookmark_userId_fkey";

-- DropIndex
DROP INDEX IF EXISTS "Bookmark_postId_idx";
DROP INDEX IF EXISTS "Bookmark_userId_createdAt_idx";
DROP INDEX IF EXISTS "Bookmark_userId_postId_key";

-- DropTable
DROP TABLE IF EXISTS "Bookmark";
