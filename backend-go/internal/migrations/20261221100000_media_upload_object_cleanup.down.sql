DROP INDEX IF EXISTS "MediaAsset_uploadObjectDeletedAt_uploadExpiresAt_idx";

ALTER TABLE "MediaAsset"
    DROP COLUMN IF EXISTS "uploadObjectDeletedAt";
