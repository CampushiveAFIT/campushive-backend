-- DropForeignKey
ALTER TABLE "PostMedia" DROP CONSTRAINT IF EXISTS "PostMedia_postId_fkey";

-- DropIndex
DROP INDEX IF EXISTS "PostMedia_postId_sortOrder_idx";

-- DropTable
DROP TABLE IF EXISTS "PostMedia";
