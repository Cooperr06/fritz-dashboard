import { useCallback, useEffect, useState } from 'react';
import { api, setUnauthorizedHandler } from './api/client';
import { useEventStream } from './api/useEventStream';
import type { AuthUser, TimeRange } from './types/api';
import { useTheme } from './utils/theme';
import { AppShell } from './components/AppShell';
import type { RoutePath } from './components/AppShell';
import { LoginView } from './pages/LoginView';
import { OverviewPage } from './pages/OverviewPage';
import { InternetDslPage } from './pages/InternetDslPage';
import { NetworkMeshPage } from './pages/NetworkMeshPage';
import { WifiPage } from './pages/WifiPage';
import { SystemLogsPage } from './pages/SystemLogsPage';
import { TelephonySmartHomePage } from './pages/TelephonySmartHomePage';

const VALID_ROUTES = new Set<RoutePath>([
  '/',
  '/internet',
  '/network',
  '/wifi',
  '/system',
  '/telephony',
]);

function normalizeRoute(pathname: string): RoutePath {
  const cleaned = pathname.length > 1 && pathname.endsWith('/') ? pathname.slice(0, -1) : pathname;
  if (VALID_ROUTES.has(cleaned as RoutePath)) {
    return cleaned as RoutePath;
  }
  return '/';
}

export function App() {
  const { theme, toggleTheme } = useTheme();
  const [authChecked, setAuthChecked] = useState(false);
  const [user, setUser] = useState<AuthUser | null>(null);
  const [currentPath, setCurrentPath] = useState<RoutePath>(() =>
    normalizeRoute(window.location.pathname),
  );
  const [range, setRange] = useState<TimeRange>('24h');
  const [deviceBadge, setDeviceBadge] = useState<{
    model: string;
    fritzOs: string;
    updateAvailable: boolean;
  } | null>(null);

  const navigate = useCallback((path: RoutePath) => {
    setCurrentPath(path);
    if (window.location.pathname !== path) {
      window.history.pushState(null, '', path);
    }
  }, []);

  // Sync browser back/forward history
  useEffect(() => {
    const onPopState = () => {
      setCurrentPath(normalizeRoute(window.location.pathname));
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  // Global 401 handler returns user to LoginView immediately
  useEffect(() => {
    setUnauthorizedHandler(() => {
      setUser(null);
      setDeviceBadge(null);
    });
    return () => setUnauthorizedHandler(null);
  }, []);

  // Single auth session check on mount; zero telemetry requested before authenticated
  useEffect(() => {
    const controller = new AbortController();
    api
      .authMe(controller.signal)
      .then((me) => {
        if (!controller.signal.aborted) {
          setUser(me);
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) {
          setUser(null);
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setAuthChecked(true);
        }
      });
    return () => controller.abort();
  }, []);

  const handleLogout = useCallback(async () => {
    try {
      await api.logout();
    } catch {
      // Clear local session state even if network call fails.
    }
    setUser(null);
    setDeviceBadge(null);
  }, []);

  const handleDeviceInfo = useCallback(
    (info: { model: string; fritzOs: string; updateAvailable: boolean }) => {
      setDeviceBadge(info);
    },
    [],
  );

  // Only open SSE stream while authenticated
  const stream = useEventStream(Boolean(user));

  // Fetch lightweight device badge on authenticated mount when starting on non-overview route
  useEffect(() => {
    if (!user || currentPath === '/' || deviceBadge) return;
    const controller = new AbortController();
    api
      .overview(controller.signal)
      .then((res) => {
        if (!controller.signal.aborted) {
          setDeviceBadge({
            model: res.device.model,
            fritzOs: res.device.fritz_os,
            updateAvailable: res.device.update_available,
          });
        }
      })
      .catch(() => {
        // Ignore badge preload errors; active view handles its own error state.
      });
    return () => controller.abort();
  }, [user, currentPath, deviceBadge]);

  if (!authChecked) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-slate-50 dark:bg-slate-950">
        <div className="h-8 w-8 animate-spin rounded-full border-2 border-slate-300 border-t-cyan-500 dark:border-slate-700 dark:border-t-cyan-400" />
      </div>
    );
  }

  if (!user) {
    return (
      <LoginView
        theme={theme}
        onToggleTheme={toggleTheme}
        onSuccess={(authenticatedUser) => {
          setUser(authenticatedUser);
          const normalized = normalizeRoute(window.location.pathname);
          setCurrentPath(normalized);
          if (window.location.pathname !== normalized) {
            window.history.replaceState(null, '', normalized);
          }
        }}
      />
    );
  }

  return (
    <AppShell
      currentPath={currentPath}
      onNavigate={navigate}
      user={user}
      onLogout={() => void handleLogout()}
      range={range}
      onRangeChange={setRange}
      theme={theme}
      onToggleTheme={toggleTheme}
      streamStatus={stream.status}
      deviceBadge={deviceBadge}
    >
      {currentPath === '/' ? (
        <OverviewPage
          theme={theme}
          latestTraffic={stream.latestTraffic}
          trafficHistory={stream.trafficHistory}
          revisions={stream.revisions}
          onNavigate={navigate}
          onDeviceInfo={handleDeviceInfo}
        />
      ) : currentPath === '/internet' ? (
        <InternetDslPage range={range} theme={theme} revisions={stream.revisions} />
      ) : currentPath === '/network' ? (
        <NetworkMeshPage range={range} theme={theme} revisions={stream.revisions} />
      ) : currentPath === '/wifi' ? (
        <WifiPage range={range} theme={theme} revisions={stream.revisions} />
      ) : currentPath === '/system' ? (
        <SystemLogsPage range={range} theme={theme} revisions={stream.revisions} />
      ) : (
        <TelephonySmartHomePage revisions={stream.revisions} />
      )}
    </AppShell>
  );
}
