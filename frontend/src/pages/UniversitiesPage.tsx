import { useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, Calendar, GraduationCap, MapPin, Users } from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { communityService } from '../services/communityService';
import { feedService } from '../services/feedService';
import { searchService } from '../services/searchService';
import { universityService } from '../services/universityService';
import { AppShell } from '../components/layout/AppShell';
import { PostCard } from '../components/feed/PostCard';
import { RetroButton } from '../components/retro/RetroButton';

export function UniversitiesDirectoryPage() {
  const navigate = useNavigate();
  const { university: myUni, dataSource } = useAuth();

  const { data: universities = [], isLoading } = useQuery({
    queryKey: ['universities', dataSource],
    queryFn: () => universityService.listUniversities(),
  });

  return (
    <AppShell>
      <div className="space-y-5">
        {isLoading ? (
          <div className="grid sm:grid-cols-2 gap-5">
            {[1, 2, 3, 4].map((i) => (
              <div
                key={i}
                className="h-44 rounded-xl border-2 border-black/25 bg-white animate-pulse"
              />
            ))}
          </div>
        ) : (
          <div className="grid sm:grid-cols-2 gap-5">
            {universities.map((uni) => {
              const isMine = myUni?.universityId === uni.id;
              return (
                <article
                  key={uni.id}
                  onClick={() => navigate(`/universities/${uni.slug}`)}
                  className="retro-card-interactive overflow-hidden rounded-xl border-2 border-black bg-white shadow-[5px_5px_0px_#000000] flex flex-col justify-between min-h-[180px] cursor-pointer"
                >
                  <div className="p-5 space-y-2.5">
                    <div className="flex items-start justify-between gap-2">
                      <h2 className="font-display text-lg leading-tight text-black">
                        {uni.name}
                      </h2>
                      {isMine && (
                        <span className="shrink-0 rounded-full border-2 border-black bg-brand-lime px-2.5 py-0.5 font-mono text-[10px] font-bold">
                          Your campus
                        </span>
                      )}
                    </div>
                    {uni.description && (
                      <p className="text-sm font-medium text-ink-muted line-clamp-2">
                        {uni.description}
                      </p>
                    )}
                  </div>

                  <div className="bg-black text-white px-5 py-2.5 flex items-center justify-between text-xs font-mono font-bold">
                    <span className="inline-flex items-center gap-1.5 text-brand-lime">
                      <GraduationCap className="h-3.5 w-3.5" aria-hidden="true" />
                      {uni.slug}
                    </span>
                    {uni.domain && <span className="text-white/80">@{uni.domain}</span>}
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>
    </AppShell>
  );
}

type UniTab = 'communities' | 'posts' | 'events';

export function UniversityHubPage() {
  const { slug = '' } = useParams();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { user, university: myUni, setUniversityMembership, dataSource } = useAuth();
  const [tab, setTab] = useState<UniTab>('communities');
  const [joining, setJoining] = useState(false);

  const { data: uni, isLoading } = useQuery({
    queryKey: ['university', slug, dataSource],
    queryFn: () => searchService.getUniversityBySlug(slug),
    enabled: Boolean(slug),
  });

  const { data: communities = [] } = useQuery({
    queryKey: ['university-communities', slug, dataSource],
    queryFn: () => communityService.listByUniversity(slug),
    enabled: Boolean(slug) && tab === 'communities',
  });

  const { data: posts = [] } = useQuery({
    queryKey: ['university-posts', slug, dataSource],
    queryFn: () => searchService.listUniversityPosts(slug),
    enabled: Boolean(slug) && tab === 'posts',
  });

  const { data: events = [] } = useQuery({
    queryKey: ['university-events', slug, dataSource],
    queryFn: () => searchService.listUniversityEvents(slug),
    enabled: Boolean(slug) && tab === 'events',
  });

  const isMember = Boolean(uni && myUni?.universityId === uni.id);

  const handleSwitch = async () => {
    if (!uni) return;
    setJoining(true);
    try {
      const membership = await universityService.joinUniversity(uni.id);
      setUniversityMembership(membership);
      await queryClient.invalidateQueries({ queryKey: ['feed'] });
    } finally {
      setJoining(false);
    }
  };

  return (
    <AppShell>
      <div className="space-y-5">
        <div>
          <Link
            to="/universities"
            className="retro-press inline-flex items-center gap-2 rounded-lg border-2 border-black bg-white px-3.5 py-2 text-xs font-bold shadow-[3px_3px_0px_#000000] hover:bg-brand-lime"
          >
            <ArrowLeft className="h-4 w-4" aria-hidden="true" />
            Universities
          </Link>
        </div>

        {isLoading ? (
          <div className="h-40 rounded-xl border-2 border-black/25 bg-white animate-pulse" />
        ) : !uni ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
            <h1 className="font-display text-2xl">University not found</h1>
          </div>
        ) : (
          <>
            <section className="overflow-hidden rounded-xl border-2 border-black bg-white shadow-[5px_5px_0px_#000000]">
              <div className="p-6 flex items-start justify-between gap-4 flex-wrap">
                <div className="space-y-1.5 min-w-0">
                  <h1 className="font-display text-2xl sm:text-3xl tracking-[-0.02em]">
                    {uni.name}
                  </h1>
                  {uni.description && (
                    <p className="text-sm font-medium text-ink-muted max-w-2xl">
                      {uni.description}
                    </p>
                  )}
                </div>

                {isMember ? (
                  <span className="rounded-full border-2 border-black bg-brand-lime px-3.5 py-1.5 font-mono text-xs font-bold">
                    Your campus
                  </span>
                ) : (
                  <RetroButton
                    variant="primary"
                    loading={joining}
                    onClick={handleSwitch}
                    className="py-2 px-4 text-xs"
                  >
                    Switch to campus
                  </RetroButton>
                )}
              </div>
              <div className="bg-black text-white px-6 py-2.5 flex items-center justify-between text-xs font-mono font-bold">
                <span className="text-brand-lime">{uni.slug}</span>
                {uni.domain && <span>@{uni.domain}</span>}
              </div>
            </section>

            <div className="flex items-center gap-2 flex-wrap" role="tablist">
              {(
                [
                  { id: 'communities', label: 'Communities' },
                  { id: 'posts', label: 'Posts' },
                  { id: 'events', label: 'Events' },
                ] as const
              ).map((item) => {
                const active = tab === item.id;
                return (
                  <button
                    key={item.id}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    onClick={() => setTab(item.id)}
                    className={`retro-press inline-flex items-center rounded-full border-2 border-black px-4 py-1.5 text-sm font-bold cursor-pointer active:scale-95 ${
                      active
                        ? 'bg-black text-brand-lime shadow-[3px_3px_0px_#5FC935]'
                        : 'bg-white text-black shadow-[2px_2px_0px_#000000] hover:bg-surface-tint'
                    }`}
                  >
                    {item.label}
                  </button>
                );
              })}
            </div>

            {tab === 'communities' && (
              <div className="grid sm:grid-cols-2 gap-4">
                {communities.map((comm) => (
                  <article
                    key={comm.id}
                    onClick={() => navigate(`/communities/${comm.id}`)}
                    className="retro-card-interactive overflow-hidden rounded-xl border-2 border-black bg-white shadow-[4px_4px_0px_#000000] cursor-pointer"
                  >
                    <div className="p-4 space-y-2">
                      <h2 className="font-display text-base text-black">
                        {comm.name}
                      </h2>
                      {comm.description && (
                        <p className="text-xs font-medium text-ink-muted line-clamp-2">
                          {comm.description}
                        </p>
                      )}
                    </div>
                    <div className="bg-black text-white px-4 py-2 text-xs font-mono font-bold flex items-center gap-1.5">
                      <Users className="h-3.5 w-3.5 text-brand-lime" aria-hidden="true" />
                      {comm.memberCount ?? 1} members
                    </div>
                  </article>
                ))}
              </div>
            )}

            {tab === 'posts' && (
              <div className="space-y-5">
                {posts.map((post) => (
                  <PostCard
                    key={post.id}
                    post={post}
                    currentUserId={user?.id}
                    onToggleLike={async (postId, liked) => {
                      await feedService.toggleLike(postId, liked);
                      await queryClient.invalidateQueries({
                        queryKey: ['university-posts', slug],
                      });
                    }}
                  />
                ))}
              </div>
            )}

            {tab === 'events' && (
              <div className="space-y-4">
                {events.map((ev) => (
                  <Link
                    key={ev.id}
                    to={`/events/${ev.id}`}
                    className="retro-card-interactive block rounded-xl border-2 border-black bg-brand-lime p-5 shadow-[4px_4px_0px_#000000]"
                  >
                    <div className="flex items-center justify-between gap-3 flex-wrap">
                      <div className="space-y-1">
                        <h3 className="font-display text-base text-black">
                          {ev.title}
                        </h3>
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
            )}
          </>
        )}
      </div>
    </AppShell>
  );
}
