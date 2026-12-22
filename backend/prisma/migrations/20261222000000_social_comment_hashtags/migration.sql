-- Comment-level hashtag links: discovery for threaded discussion.
-- Comment hashtags never feed trending (PostHashtag) or Hashtag.postCount.
CREATE TABLE "CommentHashtag" (
    "commentId" TEXT NOT NULL,
    "hashtagId" TEXT NOT NULL,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT "CommentHashtag_pkey" PRIMARY KEY ("commentId","hashtagId")
);

CREATE INDEX "CommentHashtag_hashtagId_idx" ON "CommentHashtag"("hashtagId");

ALTER TABLE "CommentHashtag" ADD CONSTRAINT "CommentHashtag_commentId_fkey" FOREIGN KEY ("commentId") REFERENCES "Comment"("id") ON DELETE CASCADE ON UPDATE CASCADE;
ALTER TABLE "CommentHashtag" ADD CONSTRAINT "CommentHashtag_hashtagId_fkey" FOREIGN KEY ("hashtagId") REFERENCES "Hashtag"("id") ON DELETE CASCADE ON UPDATE CASCADE;
