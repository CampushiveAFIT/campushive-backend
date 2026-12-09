import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { ArrowRight, Check, LogOut, Search } from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { universityService } from '../services/universityService';
import { CampusHiveLogo } from '../components/retro/CampusHiveLogo';
import { RetroButton } from '../components/retro/RetroButton';

function schoolCode(slug: string): string {
  const clean = slug.split('-')[0] || slug;
  return clean.slice(0, 4).toUpperCase();
}

export function CampusOnboardingPage() {
  const navigate = useNavigate();
  const { university: currentMembership, setUniversityMembership, logout } = useAuth();

  const [search, setSearch] = useState('');
  const [selectedId, setSelectedId] = useState<string>(
    currentMembership?.universityId ?? '',
  );
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const { data: universities = [], isLoading } = useQuery({
    queryKey: ['universities'],
    queryFn: () => universityService.listUniversities(),
  });

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return universities;
    return universities.filter(
      (u) =>
        u.name.toLowerCase().includes(q) ||
        u.slug.toLowerCase().includes(q) ||
        (u.domain?.toLowerCase().includes(q) ?? false),
    );
  }, [universities, search]);

  const handleJoin = async () => {
    if (!selectedId) {
      setError('Pick your campus to continue.');
      return;
    }
    setError(null);
    setSubmitting(true);
    try {
      const membership = await universityService.joinUniversity(selectedId);
      setUniversityMembership(membership);
      navigate('/', { replace: true });
    } catch (err) {
      setError(
        err instanceof Error ? err.message : 'Could not join university right now.',
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-dvh retro-grid-white text-black flex flex-col">
      {/* Seamless Top Bar */}
      <header
        className="sticky top-0 z-20 bg-gradient-to-b from-white via-white/92 to-transparent px-5 sm:px-8 pb-4 max-w-3xl w-full mx-auto flex items-center justify-between gap-4"
        style={{ paddingTop: 'max(1rem, env(safe-area-inset-top))' }}
      >
        <CampusHiveLogo size="sm" showWordmark={false} />
        <button
          type="button"
          onClick={async () => {
            await logout();
            navigate('/login', { replace: true });
          }}
          aria-label="Sign out"
          className="retro-press inline-flex items-center gap-1.5 rounded-full border-2 border-black bg-white px-3.5 py-1.5 text-xs font-bold shadow-[2px_2px_0px_#000000] hover:bg-danger-bg hover:text-danger cursor-pointer"
        >
          <LogOut className="h-3.5 w-3.5" aria-hidden="true" />
          <span>Sign out</span>
        </button>
      </header>

      {/* Main Content */}
      <main className="flex-1 max-w-3xl w-full mx-auto px-5 sm:px-8 pb-28 space-y-6 animate-window-in">
        <div className="space-y-4 pt-2">
          <h1 className="font-display text-3xl sm:text-4xl leading-[1.02] tracking-[-0.03em]">
            Choose your campus
          </h1>

          {/* Floating Pill Search */}
          <div className="relative">
            <Search
              className="pointer-events-none absolute left-4 top-1/2 -translate-y-1/2 h-4 w-4 text-black/60"
              aria-hidden="true"
            />
            <input
              type="search"
              enterKeyHint="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search AFIT, ABU, UNILAG, FUTMinna..."
              aria-label="Search universities"
              className="w-full rounded-full border-2 border-black bg-white pl-11 pr-4 py-3 text-base sm:text-sm font-semibold text-black placeholder:text-black/45 shadow-[3px_3px_0px_#000000] focus:bg-surface-tint focus:outline-none"
            />
          </div>
        </div>

        {error && (
          <div
            role="alert"
            className="rounded-xl border-2 border-black bg-danger-bg px-4 py-3 text-sm font-bold text-danger shadow-[3px_3px_0px_#000000]"
          >
            {error}
          </div>
        )}

        {/* Zine Campus Grid */}
        <div
          className="grid sm:grid-cols-2 gap-4"
          role="radiogroup"
          aria-label="Active universities"
        >
          {isLoading ? (
            [1, 2, 3, 4].map((i) => (
              <div
                key={i}
                className="h-36 rounded-xl border-2 border-black/20 bg-white animate-pulse"
              />
            ))
          ) : filtered.length === 0 ? (
            <div className="sm:col-span-2 rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000]">
              <p className="font-display text-lg">No matching schools</p>
            </div>
          ) : (
            filtered.map((uni) => {
              const isSelected = selectedId === uni.id;
              return (
                <button
                  key={uni.id}
                  type="button"
                  role="radio"
                  aria-checked={isSelected}
                  onClick={() => {
                    setSelectedId(uni.id);
                    setError(null);
                  }}
                  className={`retro-card-interactive overflow-hidden rounded-xl border-2 border-black text-left flex flex-col justify-between min-h-[156px] cursor-pointer shadow-[4px_4px_0px_#000000] ${
                    isSelected ? 'bg-brand-lime' : 'bg-white'
                  }`}
                >
                  <div className="p-5 flex items-start justify-between gap-3">
                    <div className="relative h-12 w-12 shrink-0 flex items-center justify-center select-none">
                      <svg
                        viewBox="0 0 44 44"
                        className="absolute inset-0 h-full w-full drop-shadow-[2px_2px_0px_#000000]"
                        aria-hidden="true"
                      >
                        <polygon
                          points="22,2 40,12 40,32 22,42 4,32 4,12"
                          fill={isSelected ? '#000000' : '#0BA365'}
                          stroke="#000000"
                          strokeWidth="2.4"
                          strokeLinejoin="round"
                        />
                      </svg>
                      <span
                        className={`relative z-10 font-mono text-[10px] font-bold ${
                          isSelected ? 'text-brand-lime' : 'text-black'
                        }`}
                      >
                        {schoolCode(uni.slug)}
                      </span>
                    </div>

                    <span
                      className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-full border-2 border-black ${
                        isSelected ? 'bg-black text-brand-lime' : 'bg-white'
                      }`}
                    >
                      {isSelected && (
                        <Check className="h-3.5 w-3.5 stroke-[3]" aria-hidden="true" />
                      )}
                    </span>
                  </div>

                  <div className="px-5 pb-4 space-y-1">
                    <p className="font-display text-base leading-snug text-black">
                      {uni.name}
                    </p>
                    {uni.domain && (
                      <p className="font-mono text-xs font-semibold text-black/70">
                        @{uni.domain}
                      </p>
                    )}
                  </div>
                </button>
              );
            })
          )}
        </div>
      </main>

      {/* Sticky Bottom Floating Action Bar */}
      <div
        className="fixed bottom-0 inset-x-0 z-30 bg-gradient-to-t from-white via-white/95 to-transparent px-5 pt-4"
        style={{ paddingBottom: 'max(1.25rem, env(safe-area-inset-bottom))' }}
      >
        <div className="max-w-3xl mx-auto flex items-center justify-end gap-3">
          {currentMembership && (
            <RetroButton
              variant="white"
              onClick={() => navigate('/')}
              className="rounded-full px-5"
            >
              Cancel
            </RetroButton>
          )}
          <RetroButton
            variant="primary"
            loading={submitting}
            disabled={!selectedId}
            onClick={handleJoin}
            icon={<ArrowRight className="h-4 w-4" aria-hidden="true" />}
            className="rounded-full px-6"
          >
            Enter Campus Hive
          </RetroButton>
        </div>
      </div>
    </div>
  );
}
