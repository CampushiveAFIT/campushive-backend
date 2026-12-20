-- DropForeignKey
ALTER TABLE "Post" DROP CONSTRAINT IF EXISTS "Post_sharedPostId_fkey";

-- DropIndex
DROP INDEX IF EXISTS "Post_sharedPostId_idx";

-- DropColumn
ALTER TABLE "Post" DROP COLUMN IF EXISTS "shareCount";
ALTER TABLE "Post" DROP COLUMN IF EXISTS "sharedPostId";
