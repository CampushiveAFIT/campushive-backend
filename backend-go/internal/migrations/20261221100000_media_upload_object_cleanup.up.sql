ALTER TABLE "MediaAsset"
    ADD COLUMN "uploadObjectDeletedAt" TIMESTAMPTZ(3);

CREATE INDEX "MediaAsset_uploadObjectDeletedAt_uploadExpiresAt_idx"
    ON "MediaAsset" ("uploadExpiresAt")
    WHERE "uploadObjectDeletedAt" IS NULL;
