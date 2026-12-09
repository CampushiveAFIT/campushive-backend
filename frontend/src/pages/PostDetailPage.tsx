import { useState, type FormEvent } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, Check, Pencil, Send, Trash2, X } from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { useConfirm } from '../context/ConfirmContext';
import { feedService } from '../services/feedService';
import { AppShell } from '../components/layout/AppShell';
import { PostCard } from '../components/feed/PostCard';
import { RetroButton } from '../components/retro/RetroButton';
import { RetroWindow } from '../components/retro/RetroWindow';

export function PostDetailPage() {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const queryClient = useQueryClient();
  const { user, dataSource } = useAuth();

  const [commentBody, setCommentBody] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingBody, setEditingBody] = useState('');

  const {
    data: post,
    isLoading: loadingPost,
    isError: postError,
  } = useQuery({
    queryKey: ['post', id, dataSource],
    queryFn: () => feedService.getPost(id),
    enabled: Boolean(id),
  });

  const { data: commentsPage, isLoading: loadingComments } = useQuery({
    queryKey: ['post-comments', id, dataSource],
    queryFn: () => feedService.getComments(id),
    enabled: Boolean(id),
  });

  const comments = commentsPage?.items ?? [];

  const invalidate = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['post', id] }),
      queryClient.invalidateQueries({ queryKey: ['post-comments', id] }),
      queryClient.invalidateQueries({ queryKey: ['feed'] }),
    ]);
  };

  const handleToggleLike = async (postId: string, currentlyLiked: boolean) => {
    await feedService.toggleLike(postId, currentlyLiked);
    await invalidate();
  };

  const handleDeletePost = async (postId: string) => {
    await feedService.deletePost(postId);
    await queryClient.invalidateQueries({ queryKey: ['feed'] });
    navigate('/', { replace: true });
  };

  const handleAddComment = async (e: FormEvent) => {
    e.preventDefault();
    if (!commentBody.trim() || !id) return;
    setSubmitting(true);
    try {
      await feedService.createComment(id, commentBody, user ?? undefined);
      setCommentBody('');
      await invalidate();
    } finally {
      setSubmitting(false);
    }
  };

  const handleSaveEdit = async (commentId: string) => {
    if (!editingBody.trim()) return;
    await feedService.updateComment(commentId, editingBody);
    setEditingId(null);
    setEditingBody('');
    await invalidate();
  };

  const handleDeleteComment = async (commentId: string) => {
    if (!id) return;
    const ok = await confirm({
      title: 'Delete comment?',
      confirmLabel: 'Delete',
    });
    if (!ok) return;
    await feedService.deleteComment(id, commentId);
    await invalidate();
  };

  return (
    <AppShell>
      <div className="space-y-6">
        <div>
          <Link
            to="/"
            className="retro-press inline-flex items-center gap-2 rounded-lg border-2 border-black bg-white px-3.5 py-2 text-xs font-bold shadow-[3px_3px_0px_#000000] hover:bg-brand-lime"
          >
            <ArrowLeft className="h-4 w-4" aria-hidden="true" />
            Back to feed
          </Link>
        </div>

        {loadingPost ? (
          <div className="h-52 rounded-xl border-2 border-black/25 bg-white animate-pulse" />
        ) : postError || !post ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000] space-y-2">
            <h1 className="font-display text-2xl">Post not found</h1>
            <p className="text-sm text-ink-muted">
              It may have been deleted or restricted to another campus/community.
            </p>
          </div>
        ) : (
          <>
            <PostCard
              post={post}
              currentUserId={user?.id}
              onToggleLike={handleToggleLike}
              onDelete={handleDeletePost}
              isDetailView
            />

            {/* Comments Window (Oldest First per backend contract) */}
            <RetroWindow
              title={`Comments · ${comments.length}`}
              barTone="lime"
              shadow="md"
              bodyClassName="p-4 sm:p-5 space-y-5"
            >
              {loadingComments ? (
                <div className="space-y-3">
                  {[1, 2].map((i) => (
                    <div key={i} className="h-16 bg-surface-subtle animate-pulse" />
                  ))}
                </div>
              ) : comments.length === 0 ? (
                <p className="text-sm font-medium text-ink-muted py-2">
                  No replies yet. Be the first to chime in.
                </p>
              ) : (
                <ul className="divide-y-2 divide-black/15">
                  {comments.map((cmt) => {
                    const isCommentAuthor = user?.id === cmt.authorId;
                    const canDelete = isCommentAuthor || user?.id === post.authorId;
                    const isEditing = editingId === cmt.id;

                    return (
                      <li key={cmt.id} className="py-3.5 first:pt-0 last:pb-0 space-y-2">
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-2">
                            <span className="font-bold text-sm">
                              {cmt.author?.displayName ?? 'Student'}
                            </span>
                            <span className="font-mono text-[11px] text-ink-muted">
                              {new Date(cmt.createdAt).toLocaleTimeString([], {
                                hour: '2-digit',
                                minute: '2-digit',
                              })}
                            </span>
                          </div>

                          <div className="flex items-center gap-1.5">
                            {isCommentAuthor && !isEditing && (
                              <button
                                type="button"
                                onClick={() => {
                                  setEditingId(cmt.id);
                                  setEditingBody(cmt.content);
                                }}
                                aria-label="Edit comment"
                                className="rounded-md p-1 border border-black bg-white hover:bg-brand-lime cursor-pointer"
                              >
                                <Pencil className="h-3.5 w-3.5" aria-hidden="true" />
                              </button>
                            )}
                            {canDelete && (
                              <button
                                type="button"
                                onClick={() => handleDeleteComment(cmt.id)}
                                aria-label="Delete comment"
                                className="rounded-md p-1 border border-black bg-white hover:bg-danger-bg hover:text-danger cursor-pointer"
                              >
                                <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                              </button>
                            )}
                          </div>
                        </div>

                        {isEditing ? (
                          <div className="flex items-center gap-2">
                            <input
                              type="text"
                              value={editingBody}
                              onChange={(e) => setEditingBody(e.target.value)}
                              className="flex-1 rounded-lg border-2 border-black bg-surface-tint px-3 py-1.5 text-sm font-medium focus:outline-none"
                            />
                            <button
                              type="button"
                              onClick={() => handleSaveEdit(cmt.id)}
                              aria-label="Save edit"
                              className="rounded-lg p-2 border-2 border-black bg-brand-vibrant cursor-pointer"
                            >
                              <Check className="h-4 w-4" aria-hidden="true" />
                            </button>
                            <button
                              type="button"
                              onClick={() => setEditingId(null)}
                              aria-label="Cancel edit"
                              className="rounded-lg p-2 border-2 border-black bg-white cursor-pointer"
                            >
                              <X className="h-4 w-4" aria-hidden="true" />
                            </button>
                          </div>
                        ) : (
                          <p className="text-sm font-medium text-black leading-relaxed whitespace-pre-wrap">
                            {cmt.content}
                          </p>
                        )}
                      </li>
                    );
                  })}
                </ul>
              )}

              {/* Add Comment Form */}
              <form
                onSubmit={handleAddComment}
                className="pt-4 border-t-2 border-black flex items-center gap-2.5"
              >
                <label htmlFor="new-comment-input" className="sr-only">
                  Add a reply
                </label>
                <input
                  id="new-comment-input"
                  type="text"
                  maxLength={2000}
                  value={commentBody}
                  onChange={(e) => setCommentBody(e.target.value)}
                  placeholder="Write a reply..."
                  className="flex-1 rounded-lg border-2 border-black bg-white px-3.5 py-2.5 text-sm font-medium text-black placeholder:text-black/45 focus:bg-surface-tint focus:shadow-[3px_3px_0px_#000000] focus:outline-none"
                />
                <RetroButton
                  type="submit"
                  variant="primary"
                  loading={submitting}
                  disabled={!commentBody.trim()}
                  icon={<Send className="h-4 w-4" aria-hidden="true" />}
                  className="py-2.5"
                >
                  Reply
                </RetroButton>
              </form>
            </RetroWindow>
          </>
        )}
      </div>
    </AppShell>
  );
}
