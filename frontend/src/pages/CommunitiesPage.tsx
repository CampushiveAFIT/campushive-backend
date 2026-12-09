import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus, Users, X } from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import {
  communityService,
  SLUG_PATTERN,
  slugifyCommunityName,
} from '../services/communityService';
import type { CommunityType, CommunityVisibility } from '../types/api';
import { AppShell } from '../components/layout/AppShell';
import { RetroButton } from '../components/retro/RetroButton';
import { RetroInput } from '../components/retro/RetroInput';
import { RetroWindow } from '../components/retro/RetroWindow';

const FILTER_TYPES: Array<{ value: 'ALL' | CommunityType; label: string }> = [
  { value: 'ALL', label: 'All' },
  { value: 'CLUB', label: 'Club' },
  { value: 'PROJECT', label: 'Project' },
  { value: 'SOCIETY', label: 'Society' },
  { value: 'DEPARTMENT', label: 'Department' },
  { value: 'SPORTS', label: 'Sports' },
  { value: 'HALL', label: 'Hall' },
];

const ALL_TYPES: CommunityType[] = [
  'CLUB',
  'DEPARTMENT',
  'FACULTY',
  'HALL',
  'CLASS',
  'SOCIETY',
  'SPORTS',
  'GAMING',
  'PROJECT',
  'INTEREST',
  'OTHER',
];

const VISIBILITIES: CommunityVisibility[] = ['UNIVERSITY', 'PUBLIC', 'PRIVATE'];

function formatLabel(raw: string): string {
  return raw.charAt(0) + raw.slice(1).toLowerCase();
}

export function CommunitiesPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { university, dataSource } = useAuth();

  const uniSlug = university?.university?.slug ?? 'afit';
  const uniId = university?.universityId ?? 'uni-afit-001';

  const [typeFilter, setTypeFilter] = useState<'ALL' | CommunityType>('ALL');
  const [showCreate, setShowCreate] = useState(false);

  // Create form state
  const [name, setName] = useState('');
  const [slug, setSlug] = useState('');
  const [slugTouched, setSlugTouched] = useState(false);
  const [description, setDescription] = useState('');
  const [type, setType] = useState<CommunityType>('CLUB');
  const [visibility, setVisibility] = useState<CommunityVisibility>('UNIVERSITY');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const { data: communities = [], isLoading } = useQuery({
    queryKey: ['communities', uniSlug, dataSource],
    queryFn: () => communityService.listByUniversity(uniSlug),
  });

  const visibleCommunities =
    typeFilter === 'ALL'
      ? communities
      : communities.filter((c) => c.type === typeFilter);

  const handleNameChange = (value: string) => {
    setName(value);
    if (!slugTouched) {
      setSlug(slugifyCommunityName(value));
    }
  };

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    if (!name.trim()) {
      setError('Enter a community name.');
      return;
    }
    if (!SLUG_PATTERN.test(slug)) {
      setError('Slug must use lowercase letters, numbers, and single hyphens.');
      return;
    }
    setSubmitting(true);
    try {
      const created = await communityService.create({
        universityId: uniId,
        name,
        slug,
        description: description || undefined,
        type,
        visibility,
      });
      await queryClient.invalidateQueries({ queryKey: ['communities'] });
      setName('');
      setSlug('');
      setSlugTouched(false);
      setDescription('');
      setShowCreate(false);
      navigate(`/communities/${created.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not create community.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <AppShell
      onOpenComposer={() => setShowCreate((v) => !v)}
      actionLabel={showCreate ? 'Close' : 'New community'}
      actionIcon={
        showCreate ? (
          <X className="h-5 w-5" aria-hidden="true" />
        ) : (
          <Plus className="h-5 w-5" aria-hidden="true" />
        )
      }
    >
      <div className="space-y-5">
        {/* Filter Pills */}
        <div
          className="flex items-center gap-2 flex-wrap"
          role="tablist"
          aria-label="Filter communities"
        >
          {FILTER_TYPES.map((item) => {
            const active = typeFilter === item.value;
            return (
              <button
                key={item.value}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setTypeFilter(item.value)}
                className={`retro-press inline-flex items-center rounded-full border-2 border-black px-3.5 py-1.5 text-xs font-bold cursor-pointer active:scale-95 ${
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

        {/* Create Community Form */}
        {showCreate && (
          <div className="animate-window-in">
            <RetroWindow
              title="New community"
              barTone="deep"
              shadow="md"
              bodyClassName="p-5 sm:p-6"
            >
              <form onSubmit={handleCreate} className="space-y-4">
                {error && (
                  <div
                    role="alert"
                    className="rounded-lg border-2 border-black bg-danger-bg px-3.5 py-2 text-xs font-bold text-danger"
                  >
                    {error}
                  </div>
                )}

                <div className="grid sm:grid-cols-2 gap-4">
                  <RetroInput
                    label="Community name"
                    required
                    maxLength={120}
                    placeholder="AFIT Design Guild"
                    value={name}
                    onChange={(e) => handleNameChange(e.target.value)}
                  />
                  <RetroInput
                    label="Slug"
                    required
                    maxLength={80}
                    placeholder="design-guild"
                    value={slug}
                    onChange={(e) => {
                      setSlugTouched(true);
                      setSlug(e.target.value.toLowerCase());
                    }}
                    className="font-mono text-sm"
                  />
                </div>

                <div className="space-y-1.5">
                  <label
                    htmlFor="community-description"
                    className="block text-xs font-bold text-black"
                  >
                    Description
                  </label>
                  <textarea
                    id="community-description"
                    rows={3}
                    maxLength={2000}
                    value={description}
                    onChange={(e) => setDescription(e.target.value)}
                    placeholder="What is this community about?"
                    className="w-full rounded-lg border-2 border-black bg-white p-3 text-sm font-medium text-black placeholder:text-black/45 focus:bg-surface-tint focus:shadow-[3px_3px_0px_#000000] focus:outline-none"
                  />
                </div>

                <div className="grid sm:grid-cols-2 gap-4">
                  <div className="space-y-1.5">
                    <label
                      htmlFor="community-type"
                      className="block text-xs font-bold text-black"
                    >
                      Type
                    </label>
                    <select
                      id="community-type"
                      value={type}
                      onChange={(e) => setType(e.target.value as CommunityType)}
                      className="w-full rounded-lg border-2 border-black bg-white px-3 py-2.5 text-sm font-semibold text-black focus:bg-surface-tint focus:outline-none"
                    >
                      {ALL_TYPES.map((t) => (
                        <option key={t} value={t}>
                          {formatLabel(t)}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="space-y-1.5">
                    <label
                      htmlFor="community-visibility"
                      className="block text-xs font-bold text-black"
                    >
                      Visibility
                    </label>
                    <select
                      id="community-visibility"
                      value={visibility}
                      onChange={(e) =>
                        setVisibility(e.target.value as CommunityVisibility)
                      }
                      className="w-full rounded-lg border-2 border-black bg-white px-3 py-2.5 text-sm font-semibold text-black focus:bg-surface-tint focus:outline-none"
                    >
                      {VISIBILITIES.map((v) => (
                        <option key={v} value={v}>
                          {formatLabel(v)}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                <div className="flex justify-end pt-1">
                  <RetroButton type="submit" variant="primary" loading={submitting}>
                    Create community
                  </RetroButton>
                </div>
              </form>
            </RetroWindow>
          </div>
        )}

        {/* Communities Grid */}
        {isLoading ? (
          <div className="grid sm:grid-cols-2 gap-5">
            {[1, 2, 3, 4].map((i) => (
              <div
                key={i}
                className="h-48 rounded-xl border-2 border-black/25 bg-white animate-pulse"
              />
            ))}
          </div>
        ) : visibleCommunities.length === 0 ? (
          <div className="rounded-xl border-2 border-black bg-white p-8 text-center shadow-[4px_4px_0px_#000000] space-y-3">
            <p className="font-display text-xl">No communities yet</p>
            <RetroButton variant="primary" onClick={() => setShowCreate(true)}>
              Start one
            </RetroButton>
          </div>
        ) : (
          <div className="grid sm:grid-cols-2 gap-5">
            {visibleCommunities.map((comm) => (
              <article
                key={comm.id}
                onClick={() => navigate(`/communities/${comm.id}`)}
                className="retro-card-interactive overflow-hidden rounded-xl border-2 border-black bg-white shadow-[5px_5px_0px_#000000] flex flex-col justify-between min-h-[196px] cursor-pointer"
              >
                <div className="p-5 space-y-3">
                  <div className="flex items-start justify-between gap-2">
                    <h2 className="font-display text-lg leading-tight tracking-[-0.02em] text-black">
                      {comm.name}
                    </h2>
                    <span className="shrink-0 rounded-full border-2 border-black bg-brand-lime px-2.5 py-0.5 font-mono text-[11px] font-bold">
                      {formatLabel(comm.type)}
                    </span>
                  </div>

                  {comm.description && (
                    <p className="text-sm font-medium text-ink-muted line-clamp-2 leading-relaxed">
                      {comm.description}
                    </p>
                  )}
                </div>

                <div className="bg-black text-white px-5 py-2.5 flex items-center justify-between gap-2 text-xs font-bold">
                  <span className="inline-flex items-center gap-1.5 font-mono">
                    <Users className="h-3.5 w-3.5 text-brand-lime" aria-hidden="true" />
                    {comm.memberCount ?? 1} members
                  </span>
                  <span className="rounded-full bg-white/15 px-2.5 py-0.5 font-mono text-[11px]">
                    {formatLabel(comm.visibility)}
                  </span>
                </div>
              </article>
            ))}

            {/* Inline Dashed Create Card */}
            <button
              type="button"
              onClick={() => setShowCreate(true)}
              className="retro-card-interactive rounded-xl border-2 border-dashed border-black bg-surface-tint/70 hover:bg-brand-lime/40 min-h-[196px] p-6 flex flex-col items-center justify-center gap-2.5 text-black cursor-pointer"
            >
              <span className="flex h-11 w-11 items-center justify-center rounded-full border-2 border-black bg-brand-vibrant shadow-[2px_2px_0px_#000000]">
                <Plus className="h-5 w-5" aria-hidden="true" />
              </span>
              <span className="font-display text-base">New community</span>
            </button>
          </div>
        )}
      </div>
    </AppShell>
  );
}
