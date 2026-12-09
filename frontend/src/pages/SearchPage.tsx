import { useEffect, useState, type FormEvent } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Calendar, GraduationCap, MapPin, Search, Users } from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { feedService } from '../services/feedService';
import { searchService } from '../services/searchService';
import type { SearchType } from '../types/api';
import { AppShell } from '../components/layout/AppShell';
import { PostCard } from '../components/feed/PostCard';

type FilterTab = 'all' | SearchType;

const TABS: Array<{ id: FilterTab; label: string }> = [
  { id: 'all', label: 'All' },
  { id: 'users', label: 'People' },
  { id: 'communities', label: 'Communities' },
  { id: 'events', label: 'Events' },
  { id: 'posts', label: 'Posts' },
  { id: 'universities', label: 'Campuses' },
];

export function SearchPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { user, dataSource } = useAuth();

  const urlQuery = searchParams.get('q') ?? '';
  const [input, setInput] = useState(urlQuery);
  const [tab, setTab] = useState<FilterTab>('all');

  useEffect(() => {
    setInput(urlQuery);
  }, [urlQuery]);

  const { data: results, isLoading } = useQuery({
    queryKey: ['search', urlQuery, tab, dataSource],
    queryFn: () =>
      searchService.search(urlQuery, tab === 'all' ? undefined : tab),
    enabled: Boolean(urlQuery.trim()),
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    const q = input.trim();
    if (!q) return;
    setSearchParams({ q });
  };

  const totalCount = results
    ? results.users.length +
      results.communities.length +
      results.events.length +
      results.posts.length +
      results.universities.length
    : 0;

  return (
    <AppShell>
      <div className="space-y-5">
        {/* Search Input Bar */}
        <form onSubmit={handleSubmit} className="relative">
          <Search
            className="pointer-events-none absolute left-4 top-1/2 -translate-y-1/2 h-4 w-4 text-black/60"
            aria-hidden="true"
          />
          <input
            type="search"
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder="Search people, communities, events, posts..."
            aria-label="Search Campus Hive"
            className="w-full rounded-xl border-2 border-black bg-white pl-11 pr-4 py-3 text-base font-semibold text-black placeholder:text-black/45 shadow-[4px_4px_0px_#000000] focus:bg-surface-tint focus:outline-none"
          />
        </form>

        {/* Entity Filter Pill Chips */}
        <div className="flex items-center gap-2 flex-wrap" role="tablist">
          {TABS.map((t) => {
            const active = tab === t.id;
            return (
              <button
                key={t.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setTab(t.id)}
                className={`retro-press inline-flex items-center rounded-full border-2 border-black px-3.5 py-1.5 text-xs font-bold cursor-pointer active:scale-95 ${
                  active
                    ? 'bg-black text-brand-lime shadow-[3px_3px_0px_#5FC935]'
                    : 'bg-white text-black shadow-[2px_2px_0px_#000000] hover:bg-surface-tint'
                }`}
              >
                {t.label}
              </button>
            );
          })}
        </div>

        {/* Results */}
        {!urlQuery.trim() ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
            <p className="font-display text-xl">Search the hive</p>
          </div>
        ) : isLoading ? (
          <div className="space-y-4">
            {[1, 2, 3].map((i) => (
              <div
                key={i}
                className="h-28 rounded-xl border-2 border-black/25 bg-white animate-pulse"
              />
            ))}
          </div>
        ) : !results || totalCount === 0 ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
            <p className="font-display text-xl">No results for &ldquo;{urlQuery}&rdquo;</p>
          </div>
        ) : (
          <div className="space-y-6">
            {/* Users */}
            {results.users.length > 0 && (
              <section className="space-y-3">
                <h2 className="font-display text-lg">People</h2>
                <div className="grid sm:grid-cols-2 gap-3">
                  {results.users.map((u) => (
                    <Link
                      key={u.id}
                      to={`/users/${u.id}`}
                      state={{ user: u }}
                      className="retro-card-interactive rounded-xl border-2 border-black bg-white p-4 shadow-[4px_4px_0px_#000000] flex items-center gap-3"
                    >
                      <div className="h-10 w-10 shrink-0 rounded-lg border-2 border-black bg-black text-brand-lime font-display text-xs flex items-center justify-center">
                        {(u.displayName ?? 'S')
                          .split(/\s+/)
                          .slice(0, 2)
                          .map((s) => s[0]?.toUpperCase() ?? '')
                          .join('')}
                      </div>
                      <div className="min-w-0">
                        <p className="font-bold text-sm text-black truncate">
                          {u.displayName ?? 'Student'}
                        </p>
                        {u.bio && (
                          <p className="text-xs text-ink-muted truncate">{u.bio}</p>
                        )}
                      </div>
                    </Link>
                  ))}
                </div>
              </section>
            )}

            {/* Communities */}
            {results.communities.length > 0 && (
              <section className="space-y-3">
                <h2 className="font-display text-lg">Communities</h2>
                <div className="grid sm:grid-cols-2 gap-3">
                  {results.communities.map((comm) => (
                    <article
                      key={comm.id}
                      onClick={() => navigate(`/communities/${comm.id}`)}
                      className="retro-card-interactive overflow-hidden rounded-xl border-2 border-black bg-white shadow-[4px_4px_0px_#000000] cursor-pointer"
                    >
                      <div className="p-4 space-y-1.5">
                        <p className="font-display text-base text-black">
                          {comm.name}
                        </p>
                        {comm.description && (
                          <p className="text-xs text-ink-muted line-clamp-2">
                            {comm.description}
                          </p>
                        )}
                      </div>
                      <div className="bg-black text-white px-4 py-2 font-mono text-xs font-bold flex items-center gap-1.5">
                        <Users className="h-3.5 w-3.5 text-brand-lime" aria-hidden="true" />
                        {comm.memberCount ?? 1} members
                      </div>
                    </article>
                  ))}
                </div>
              </section>
            )}

            {/* Events */}
            {results.events.length > 0 && (
              <section className="space-y-3">
                <h2 className="font-display text-lg">Events</h2>
                <div className="space-y-3">
                  {results.events.map((ev) => (
                    <Link
                      key={ev.id}
                      to={`/events/${ev.id}`}
                      className="retro-card-interactive block rounded-xl border-2 border-black bg-brand-lime p-4 shadow-[4px_4px_0px_#000000]"
                    >
                      <div className="flex items-center justify-between gap-3 flex-wrap">
                        <div className="space-y-1">
                          <p className="font-display text-base text-black">
                            {ev.title}
                          </p>
                          <div className="flex items-center gap-3 font-mono text-xs font-bold text-black/80">
                            <span className="inline-flex items-center gap-1">
                              <Calendar className="h-3.5 w-3.5" aria-hidden="true" />
                              {new Date(ev.startsAt).toLocaleDateString(undefined, {
                                month: 'short',
                                day: 'numeric',
                              })}
                            </span>
                            {ev.location && (
                              <span className="inline-flex items-center gap-1">
                                <MapPin className="h-3.5 w-3.5" aria-hidden="true" />
                                {ev.location}
                              </span>
                            )}
                          </div>
                        </div>
                        <span className="rounded-md bg-black px-2.5 py-1 font-mono text-xs font-bold text-brand-lime">
                          {ev.registeredCount}/{ev.capacity}
                        </span>
                      </div>
                    </Link>
                  ))}
                </div>
              </section>
            )}

            {/* Universities */}
            {results.universities.length > 0 && (
              <section className="space-y-3">
                <h2 className="font-display text-lg">Campuses</h2>
                <div className="grid sm:grid-cols-2 gap-3">
                  {results.universities.map((uni) => (
                    <Link
                      key={uni.id}
                      to={`/universities/${uni.slug}`}
                      className="retro-card-interactive rounded-xl border-2 border-black bg-white p-4 shadow-[4px_4px_0px_#000000] flex items-center gap-3"
                    >
                      <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border-2 border-black bg-brand-deep">
                        <GraduationCap className="h-5 w-5" aria-hidden="true" />
                      </span>
                      <div className="min-w-0">
                        <p className="font-bold text-sm text-black truncate">
                          {uni.name}
                        </p>
                        {uni.domain && (
                          <p className="font-mono text-xs text-ink-muted">
                            @{uni.domain}
                          </p>
                        )}
                      </div>
                    </Link>
                  ))}
                </div>
              </section>
            )}

            {/* Posts */}
            {results.posts.length > 0 && (
              <section className="space-y-3">
                <h2 className="font-display text-lg">Posts</h2>
                <div className="space-y-4">
                  {results.posts.map((post) => (
                    <PostCard
                      key={post.id}
                      post={post}
                      currentUserId={user?.id}
                      onToggleLike={async (postId, liked) => {
                        await feedService.toggleLike(postId, liked);
                        await queryClient.invalidateQueries({ queryKey: ['search'] });
                      }}
                    />
                  ))}
                </div>
              </section>
            )}
          </div>
        )}
      </div>
    </AppShell>
  );
}
