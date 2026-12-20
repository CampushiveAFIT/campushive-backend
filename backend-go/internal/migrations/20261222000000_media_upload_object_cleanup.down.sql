DROP INDEX "MediaAsset_uploadObjectDeletedAt_uploadExpiresAt_idx";

ALTER TABLE "MediaAsset"
    DROP COLUMN "uploadObjectDeletedAt";
