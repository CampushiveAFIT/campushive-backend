-- DropForeignKey
ALTER TABLE "PostMedia" DROP CONSTRAINT "PostMedia_mediaId_fkey";

-- DropIndex
DROP INDEX "PostMedia_mediaId_idx";

-- AlterTable
ALTER TABLE "PostMedia" DROP COLUMN "mediaId";

-- DropForeignKey
ALTER TABLE "User" DROP CONSTRAINT "User_avatarMediaId_fkey";

-- DropIndex
DROP INDEX "User_avatarMediaId_idx";

-- AlterTable
ALTER TABLE "User" DROP COLUMN "avatarMediaId";

-- DropTable
DROP TABLE "MediaAsset";
