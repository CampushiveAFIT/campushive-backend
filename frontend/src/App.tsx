import { useEffect, type ReactNode } from 'react';
import { Navigate, Route, Routes } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { useAuth } from './context/AuthContext';
import { showRealtimeNotification } from './lib/pwa';
import { realtime } from './lib/realtime';
import { AuthPage } from './pages/AuthPage';
import { CampusOnboardingPage } from './pages/CampusOnboardingPage';
import { CommunitiesPage } from './pages/CommunitiesPage';
import { CommunityDetailPage } from './pages/CommunityDetailPage';
import { EventCheckInPage } from './pages/EventCheckInPage';
import { EventDetailPage } from './pages/EventDetailPage';
import { EventsPage } from './pages/EventsPage';
import { FeedPage } from './pages/FeedPage';
import { MessagesPage } from './pages/MessagesPage';
import { NotificationsPage } from './pages/NotificationsPage';
import { PostDetailPage } from './pages/PostDetailPage';
import { ProfilePage } from './pages/ProfilePage';
import { SearchPage } from './pages/SearchPage';
import { MyTicketsPage, TicketDetailPage } from './pages/TicketsPage';
import {
  UniversitiesDirectoryPage,
  UniversityHubPage,
} from './pages/UniversitiesPage';

function RequireAuth({
  children,
  requireCampus = true,
}: {
  children: ReactNode;
  requireCampus?: boolean;
}) {
  const { user, university, bootstrapping } = useAuth();

  if (bootstrapping) {
    return (
      <div className="min-h-screen retro-grid-white flex items-center justify-center p-6">
        <div className="rounded-xl border-2 border-black bg-brand-lime px-5 py-3 font-mono text-xs font-bold shadow-[4px_4px_0px_#000000]">
          Loading Campus Hive...
        </div>
      </div>
    );
  }

  if (!user) {
    return <Navigate to="/login" replace />;
  }

  if (requireCampus && !university) {
    return <Navigate to="/onboarding/university" replace />;
  }

  return <>{children}</>;
}

export function App() {
  const { setSessionUser } = useAuth();
  const queryClient = useQueryClient();

  useEffect(() => {
    realtime.setListeners({
      onConnect: () => {
        // Notifications are persisted; refetch after every socket reconnect to
        // recover events emitted while this client was offline.
        void queryClient.invalidateQueries({ queryKey: ['notifications'] });
        void queryClient.invalidateQueries({ queryKey: ['unread-counts'] });
        void queryClient.invalidateQueries({ queryKey: ['conversations'] });
        void queryClient.invalidateQueries({ queryKey: ['messages'] });
      },
      onNotificationCreated: (notif) => {
        void queryClient.invalidateQueries({ queryKey: ['notifications'] });
        void queryClient.invalidateQueries({ queryKey: ['unread-counts'] });
        const postId = notif.data?.postId;
        const url = typeof postId === 'string' ? `/posts/${postId}` : '/notifications';
        void showRealtimeNotification(notif.title, notif.body, url, notif.id);
      },
      onMessageCreated: (msg) => {
        void queryClient.invalidateQueries({ queryKey: ['messages', msg.conversationId] });
        void queryClient.invalidateQueries({ queryKey: ['conversations'] });
        void queryClient.invalidateQueries({ queryKey: ['unread-counts'] });
        void showRealtimeNotification(
          msg.sender?.displayName ?? 'New message',
          msg.body,
          `/messages/${msg.conversationId}`,
          msg.id,
        );
      },
      onMessageUpdated: (msg) => {
        void queryClient.invalidateQueries({ queryKey: ['messages', msg.conversationId] });
        void queryClient.invalidateQueries({ queryKey: ['conversations'] });
      },
      onMessageDeleted: (payload) => {
        void queryClient.invalidateQueries({ queryKey: ['messages', payload.conversationId] });
        void queryClient.invalidateQueries({ queryKey: ['conversations'] });
      },
    });
  }, [queryClient]);

  return (
    <Routes>
      {/* Auth */}
      <Route
        path="/login"
        element={<AuthPage view="login" onAuthenticated={setSessionUser} />}
      />
      <Route
        path="/register"
        element={<AuthPage view="register" onAuthenticated={setSessionUser} />}
      />
      <Route
        path="/forgot-password"
        element={<AuthPage view="forgot" onAuthenticated={setSessionUser} />}
      />
      <Route
        path="/verify-email"
        element={<AuthPage view="verify" onAuthenticated={setSessionUser} />}
      />

      {/* Campus Onboarding */}
      <Route
        path="/onboarding/university"
        element={
          <RequireAuth requireCampus={false}>
            <CampusOnboardingPage />
          </RequireAuth>
        }
      />

      {/* Feeds & Posts */}
      <Route
        path="/"
        element={
          <RequireAuth>
            <FeedPage initialTab="home" />
          </RequireAuth>
        }
      />
      <Route
        path="/explore"
        element={
          <RequireAuth>
            <FeedPage initialTab="explore" />
          </RequireAuth>
        }
      />
      <Route
        path="/posts/:id"
        element={
          <RequireAuth>
            <PostDetailPage />
          </RequireAuth>
        }
      />

      {/* Communities, Universities & Search */}
      <Route
        path="/communities"
        element={
          <RequireAuth>
            <CommunitiesPage />
          </RequireAuth>
        }
      />
      <Route
        path="/communities/:id"
        element={
          <RequireAuth>
            <CommunityDetailPage />
          </RequireAuth>
        }
      />
      <Route
        path="/universities"
        element={
          <RequireAuth>
            <UniversitiesDirectoryPage />
          </RequireAuth>
        }
      />
      <Route
        path="/universities/:slug"
        element={
          <RequireAuth>
            <UniversityHubPage />
          </RequireAuth>
        }
      />
      <Route
        path="/search"
        element={
          <RequireAuth>
            <SearchPage />
          </RequireAuth>
        }
      />

      {/* Events & Free QR Ticketing */}
      <Route
        path="/events"
        element={
          <RequireAuth>
            <EventsPage />
          </RequireAuth>
        }
      />
      <Route
        path="/events/:id"
        element={
          <RequireAuth>
            <EventDetailPage />
          </RequireAuth>
        }
      />
      <Route
        path="/events/:id/check-in"
        element={
          <RequireAuth>
            <EventCheckInPage />
          </RequireAuth>
        }
      />
      <Route
        path="/tickets"
        element={
          <RequireAuth>
            <MyTicketsPage />
          </RequireAuth>
        }
      />
      <Route
        path="/tickets/:id"
        element={
          <RequireAuth>
            <TicketDetailPage />
          </RequireAuth>
        }
      />

      {/* 1:1 Direct Messaging & Notifications */}
      <Route
        path="/messages"
        element={
          <RequireAuth>
            <MessagesPage />
          </RequireAuth>
        }
      />
      <Route
        path="/messages/:id"
        element={
          <RequireAuth>
            <MessagesPage />
          </RequireAuth>
        }
      />
      <Route
        path="/notifications"
        element={
          <RequireAuth>
            <NotificationsPage />
          </RequireAuth>
        }
      />

      {/* Profiles & Settings */}
      <Route
        path="/profile"
        element={
          <RequireAuth>
            <ProfilePage />
          </RequireAuth>
        }
      />
      <Route
        path="/users/:id"
        element={
          <RequireAuth>
            <ProfilePage />
          </RequireAuth>
        }
      />
      <Route
        path="/settings"
        element={<Navigate to="/profile?tab=settings" replace />}
      />

      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}

export default App;
