-- Share flows: a share is a post referencing an original via sharedPostId.
-- shareCount lives on the original; shares are university-scoped and never
-- nested (no share-of-share).
ALTER TABLE "Post" ADD COLUMN "sharedPostId" TEXT;
ALTER TABLE "Post" ADD COLUMN "shareCount" INTEGER NOT NULL DEFAULT 0;

CREATE INDEX "Post_sharedPostId_idx" ON "Post"("sharedPostId");

ALTER TABLE "Post" ADD CONSTRAINT "Post_sharedPostId_fkey" FOREIGN KEY ("sharedPostId") REFERENCES "Post"("id") ON DELETE SET NULL ON UPDATE CASCADE;
