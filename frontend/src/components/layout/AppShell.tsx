import { useState, type FormEvent, type ReactNode } from 'react';
import { Link, NavLink, useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  Bell,
  Calendar,
  GraduationCap,
  Hexagon,
  Home,
  MessageSquare,
  PenSquare,
  Search,
  User,
} from 'lucide-react';
import { useAuth } from '../../context/AuthContext';
import { feedService } from '../../services/feedService';
import { CampusHiveLogo } from '../retro/CampusHiveLogo';
import { ProgressiveBlurEdge } from '../retro/ProgressiveBlurEdge';

interface AppShellProps {
  children: ReactNode;
  onOpenComposer?: () => void;
  actionLabel?: string;
  actionIcon?: ReactNode;
  hideHeader?: boolean;
  logoPulse?: boolean;
}

export function AppShell({
  children,
  onOpenComposer,
  actionLabel = 'New post',
  actionIcon,
  hideHeader = false,
  logoPulse = false,
}: AppShellProps) {
  const navigate = useNavigate();
  const { user, university, dataSource, setDataSource } = useAuth();
  const [searchQuery, setSearchQuery] = useState('');

  const { data: unread = { notifications: 0, messages: 0 } } = useQuery({
    queryKey: ['unread-counts', dataSource],
    queryFn: () => feedService.getUnreadCounts(),
    staleTime: 20_000,
  });

  const handleSearchSubmit = (e: FormEvent) => {
    e.preventDefault();
    const q = searchQuery.trim();
    if (!q) return;
    navigate(`/search?q=${encodeURIComponent(q)}`);
  };

  const navItems = [
    { to: '/', label: 'Home', icon: Home, end: true },
    { to: '/communities', label: 'Communities', icon: Hexagon },
    { to: '/events', label: 'Events', icon: Calendar },
    {
      to: '/messages',
      label: 'Messages',
      icon: MessageSquare,
      badge: unread.messages,
      badgeTone: 'bg-brand-lime',
    },
    { to: '/profile', label: 'Profile', icon: User },
  ];

  return (
    <div className="min-h-dvh retro-grid-white text-black flex flex-col">
      {/* SEAMLESS STICKY TOP BAR WITH iOS 26 PROGRESSIVE SCROLL BLUR */}
      {!hideHeader && (
        <>
          <ProgressiveBlurEdge
            position="top"
            className="fixed inset-x-0 top-0 z-20 h-24"
          />
          <header
            className="sticky top-0 z-30 px-4 sm:px-6 pb-4 flex items-center justify-between gap-3"
            style={{ paddingTop: 'max(0.75rem, env(safe-area-inset-top))' }}
          >
          <div className="flex items-center gap-3">
            <Link
              id="hive-header-logo"
              to="/"
              aria-label="Campus Hive Home"
              className={`inline-flex transition-transform duration-200 ${
                logoPulse ? 'animate-hive-catch' : ''
              }`}
            >
              <CampusHiveLogo size="sm" showWordmark={false} />
            </Link>
            <Link
              to="/onboarding/university"
              title="Switch campus"
              className="hidden sm:inline-flex items-center gap-1.5 rounded-full border-2 border-black bg-brand-lime px-3 py-1 font-mono text-xs font-bold shadow-[2px_2px_0px_#000000] hover:bg-brand-vibrant transition-colors"
            >
              <GraduationCap className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
              <span>{university?.university?.slug.toUpperCase() ?? 'Campus'}</span>
            </Link>
          </div>

          <form onSubmit={handleSearchSubmit} className="flex-1 max-w-md relative">
            <Search
              className="pointer-events-none absolute left-3.5 top-1/2 -translate-y-1/2 h-4 w-4 text-black/60"
              aria-hidden="true"
            />
            <input
              type="search"
              enterKeyHint="search"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="Search..."
              aria-label="Global search"
              className="w-full rounded-full border-2 border-black bg-surface-subtle pl-10 pr-4 py-1.5 text-sm font-medium text-black placeholder:text-black/45 focus:bg-surface-tint focus:shadow-[3px_3px_0px_#000000] focus:outline-none"
            />
          </form>

          <div className="flex items-center gap-2">
            <div
              className="hidden md:inline-flex rounded-full border-2 border-black bg-surface-subtle p-0.5 shadow-[2px_2px_0px_#000000]"
              role="group"
              aria-label="Data source mode"
            >
              <button
                type="button"
                onClick={() => setDataSource('mock')}
                className={`rounded-full px-2.5 py-1 font-mono text-[11px] font-bold cursor-pointer transition-colors ${
                  dataSource === 'mock' ? 'bg-black text-white' : 'text-black hover:bg-brand-lime/50'
                }`}
              >
                Mock
              </button>
              <button
                type="button"
                onClick={() => setDataSource('live')}
                className={`rounded-full px-2.5 py-1 font-mono text-[11px] font-bold cursor-pointer transition-colors ${
                  dataSource === 'live'
                    ? 'bg-brand-deep text-black'
                    : 'text-black hover:bg-brand-lime/50'
                }`}
              >
                Live
              </button>
            </div>

            {onOpenComposer && (
              <button
                type="button"
                onClick={onOpenComposer}
                aria-label={actionLabel}
                className="lg:hidden retro-press inline-flex items-center justify-center h-9 w-9 rounded-full border-2 border-black bg-brand-vibrant shadow-[2px_2px_0px_#000000] cursor-pointer"
              >
                {actionIcon ?? <PenSquare className="h-4 w-4" aria-hidden="true" />}
              </button>
            )}

            <Link
              to="/notifications"
              title="Notifications"
              aria-label="Notifications"
              className="retro-press relative inline-flex items-center justify-center h-9 w-9 rounded-full border-2 border-black bg-white hover:bg-brand-lime shadow-[2px_2px_0px_#000000]"
            >
              <Bell className="h-4 w-4" aria-hidden="true" />
              {unread.notifications > 0 && (
                <span className="absolute -top-1 -right-1 h-4 min-w-4 px-1 rounded-full border-[1.5px] border-black bg-brand-vibrant font-mono text-[9px] font-bold leading-none flex items-center justify-center">
                  {unread.notifications}
                </span>
              )}
            </Link>
          </div>
        </header>
        </>
      )}

      {/* Unverified Email Bar */}
      {!hideHeader && user && !user.emailVerifiedAt && (
        <div className="bg-brand-lime border-b-2 border-black px-4 sm:px-6 py-1.5 flex items-center justify-center gap-3 text-xs font-bold">
          <span>Email unverified</span>
          <Link
            to="/verify-email"
            className="underline decoration-2 underline-offset-4 hover:text-brand-deep"
          >
            Verify →
          </Link>
        </div>
      )}

      {/* BODY: Floating Vertical Pill Dock (Desktop) + Main Stage */}
      <div className="flex-1 flex relative pb-24 lg:pb-8">
        {/* FLOATING VERTICAL PILL DOCK (Desktop) */}
        <aside
          aria-label="Main navigation"
          className="hidden lg:flex fixed left-5 top-1/2 -translate-y-1/2 z-30 flex-col items-center gap-2 rounded-full border-2 border-black bg-white px-2.5 py-3.5 shadow-[5px_5px_0px_#000000]"
        >
          <nav className="flex flex-col items-center gap-1.5">
            {navItems.map((item) => {
              const Icon = item.icon;
              return (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  aria-label={item.label}
                  className={({ isActive }) =>
                    `group relative flex h-11 w-11 items-center justify-center rounded-full border-2 transition-[transform,background-color,border-color,box-shadow] duration-150 active:scale-90 ${
                      isActive
                        ? 'border-black bg-brand-lime text-black shadow-[2px_2px_0px_#000000]'
                        : 'border-transparent text-black hover:border-black hover:bg-surface-tint'
                    }`
                  }
                >
                  <Icon className="h-5 w-5" aria-hidden="true" />

                  {item.badge !== undefined && item.badge > 0 && (
                    <span
                      className={`absolute -top-0.5 -right-0.5 h-4 min-w-4 px-1 rounded-full border-[1.5px] border-black font-mono text-[9px] font-bold leading-none flex items-center justify-center ${item.badgeTone}`}
                    >
                      {item.badge}
                    </span>
                  )}

                  <span className="pointer-events-none absolute left-full ml-3 whitespace-nowrap rounded-md border-2 border-black bg-black px-2.5 py-1 font-mono text-xs font-bold text-white opacity-0 -translate-x-1 transition-all duration-150 group-hover:opacity-100 group-hover:translate-x-0 shadow-[2px_2px_0px_#B6EA36]">
                    {item.label}
                  </span>
                </NavLink>
              );
            })}
          </nav>

          {onOpenComposer && (
            <>
              <div className="w-6 h-0.5 bg-black/20 my-1" aria-hidden="true" />
              <button
                type="button"
                onClick={onOpenComposer}
                aria-label={actionLabel}
                className="group relative retro-press flex h-11 w-11 items-center justify-center rounded-full border-2 border-black bg-brand-vibrant text-black shadow-[2px_2px_0px_#000000] cursor-pointer"
              >
                {actionIcon ?? <PenSquare className="h-5 w-5" aria-hidden="true" />}
                <span className="pointer-events-none absolute left-full ml-3 whitespace-nowrap rounded-md border-2 border-black bg-black px-2.5 py-1 font-mono text-xs font-bold text-white opacity-0 -translate-x-1 transition-all duration-150 group-hover:opacity-100 group-hover:translate-x-0 shadow-[2px_2px_0px_#B6EA36]">
                  {actionLabel}
                </span>
              </button>
            </>
          )}
        </aside>

        {/* MAIN CONTENT */}
        <main
          className="flex-1 w-full max-w-3xl mx-auto px-4 sm:px-6 lg:pl-24 pb-6"
          style={{
            paddingTop: hideHeader
              ? 'max(1.25rem, env(safe-area-inset-top))'
              : '1.5rem',
          }}
        >
          {children}
        </main>
      </div>

      {/* iOS 26 PROGRESSIVE BLUR SCRIM AT BOTTOM SCROLL EDGE (Mobile) */}
      <ProgressiveBlurEdge
        position="bottom"
        className="lg:hidden fixed inset-x-0 bottom-0 z-30 h-24"
      />

      {/* FLOATING HORIZONTAL PILL DOCK (Mobile — includes Profile!) */}
      <nav
        aria-label="Mobile navigation"
        className="lg:hidden fixed left-1/2 -translate-x-1/2 z-40 inline-flex items-center gap-1 rounded-full border-2 border-black bg-white px-2 py-1.5 shadow-[4px_4px_0px_#000000]"
        style={{ bottom: 'max(1rem, env(safe-area-inset-bottom))' }}
      >
        {navItems.map((tab) => {
          const Icon = tab.icon;
          return (
            <NavLink
              key={tab.to}
              to={tab.to}
              end={tab.end}
              aria-label={tab.label}
              className={({ isActive }) =>
                `relative flex h-10 w-10 items-center justify-center rounded-full border-2 transition-[transform,background-color,border-color] duration-150 active:scale-90 ${
                  isActive
                    ? 'border-black bg-brand-lime text-black'
                    : 'border-transparent text-black/80'
                }`
              }
            >
              <Icon className="h-[19px] w-[19px]" aria-hidden="true" />
              {tab.badge !== undefined && tab.badge > 0 && (
                <span className="absolute top-0 right-0 h-4 min-w-4 px-1 rounded-full border border-black bg-brand-vibrant font-mono text-[9px] font-bold leading-none flex items-center justify-center">
                  {tab.badge}
                </span>
              )}
            </NavLink>
          );
        })}
      </nav>
    </div>
  );
}
