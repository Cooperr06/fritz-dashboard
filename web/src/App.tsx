import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { api, setUnauthorizedHandler } from './api/client';
import { useEventStream } from './api/useEventStream';
import type { AuthUser, TimeRange } from './types/api';
import { useTheme } from './utils/theme';
import { AppShell } from './components/AppShell';
import type { RoutePath } from './components/AppShell';
import { PageSkeleton } from './components/StateBlocks';
import { LoginView } from './pages/LoginView';

const OverviewPage = lazy(() =>
  import('./pages/OverviewPage').then((m) => ({ default: m.OverviewPage })),
);
const InternetDslPage = lazy(() =>
  import('./pages/InternetDslPage').then((m) => ({ default: m.InternetDslPage })),
);
const NetworkMeshPage = lazy(() =>
  import('./pages/NetworkMeshPage').then((m) => ({ default: m.NetworkMeshPage })),
);
const WifiPage = lazy(() =>
  import('./pages/WifiPage').then((m) => ({ default: m.WifiPage })),
);
const SystemLogsPage = lazy(() =>
  import('./pages/SystemLogsPage').then((m) => ({ default: m.SystemLogsPage })),
);
const TelephonySmartHomePage = lazy(() =>
  import('./pages/TelephonySmartHomePage').then((m) => ({ default: m.TelephonySmartHomePage })),
);
const DevicesPage = lazy(() =>
  import('./pages/DevicesPage').then((m) => ({ default: m.DevicesPage })),
);
const DeviceDetailPage = lazy(() =>
  import('./pages/DeviceDetailPage').then((m) => ({ default: m.DeviceDetailPage })),
);

const DEVICE_ROUTE_PREFIX = '/devices/';
const LEGACY_DEVICE_ROUTE_PREFIX = '/network/device/';

interface ScrollSectionState {
  section: string;
  seq: number;
}

interface ParsedRoute {
  navPath: RoutePath;
  deviceMac: string | null;
}

const VALID_ROUTES = new Set<RoutePath>([
  '/',
  '/internet',
  '/network',
  '/devices',
  '/wifi',
  '/system',
  '/telephony',
]);

function parseHashSection(hash: string): string | null {
  const raw = hash.startsWith('#') ? hash.slice(1) : hash;
  const trimmed = raw.trim();
  if (!trimmed) return null;
  try {
    return decodeURIComponent(trimmed) || null;
  } catch {
    return trimmed;
  }
}

function parseRoute(pathname: string): ParsedRoute {
  const prefix = pathname.startsWith(DEVICE_ROUTE_PREFIX)
    ? DEVICE_ROUTE_PREFIX
    : pathname.startsWith(LEGACY_DEVICE_ROUTE_PREFIX)
      ? LEGACY_DEVICE_ROUTE_PREFIX
      : null;
  if (prefix) {
    const rawMac = pathname.slice(prefix.length).replace(/\/+$/, '');
    if (rawMac.trim() !== '') {
      try {
        return { navPath: '/devices', deviceMac: decodeURIComponent(rawMac).trim().toUpperCase() };
      } catch {
        return { navPath: '/devices', deviceMac: rawMac.trim().toUpperCase() };
      }
    }
  }
  const cleaned = pathname.length > 1 && pathname.endsWith('/') ? pathname.slice(0, -1) : pathname;
  if (VALID_ROUTES.has(cleaned as RoutePath)) {
    return { navPath: cleaned as RoutePath, deviceMac: null };
  }
  return { navPath: '/', deviceMac: null };
}

export function App() {
  const { theme, toggleTheme } = useTheme();
  const [authChecked, setAuthChecked] = useState(false);
  const [user, setUser] = useState<AuthUser | null>(null);
  const [route, setRoute] = useState<ParsedRoute>(() => parseRoute(window.location.pathname));
  const [scrollSection, setScrollSection] = useState<ScrollSectionState | null>(() => {
    const section = parseHashSection(window.location.hash);
    return section ? { section, seq: 1 } : null;
  });
  const scrollSeqRef = useRef(scrollSection ? 1 : 0);
  const [range, setRange] = useState<TimeRange>('24h');
  const [deviceBadge, setDeviceBadge] = useState<{
    model: string;
    fritzOs: string;
    updateAvailable: boolean;
  } | null>(null);

  const navigate = useCallback((path: RoutePath, section?: string) => {
    setRoute({ navPath: path, deviceMac: null });
    const nextHash = section ? `#${encodeURIComponent(section)}` : '';
    const nextUrl = `${path}${nextHash}`;
    if (window.location.pathname !== path || window.location.hash !== nextHash) {
      window.history.pushState(null, '', nextUrl);
    }
    if (section) {
      setScrollSection({ section, seq: ++scrollSeqRef.current });
    } else {
      setScrollSection(null);
    }
  }, []);

  const openDevice = useCallback((mac: string) => {
    const norm = mac.trim().toUpperCase();
    if (!norm) return;
    const urlPath = `${DEVICE_ROUTE_PREFIX}${encodeURIComponent(norm)}`;
    setRoute({ navPath: '/devices', deviceMac: norm });
    setScrollSection(null);
    if (window.location.pathname !== urlPath || window.location.hash !== '') {
      window.history.pushState(null, '', urlPath);
    }
  }, []);

  // Sync browser back/forward history
  useEffect(() => {
    const onPopState = () => {
      setRoute(parseRoute(window.location.pathname));
      const section = parseHashSection(window.location.hash);
      setScrollSection(section ? { section, seq: ++scrollSeqRef.current } : null);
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

  // Fetch lightweight device badge on authenticated mount when starting on non-overview route,
  // and refresh whenever stream.revisions.device increments so updateAvailable stays current.
  const prevBadgeDeviceRevRef = useRef<number>(stream.revisions.device);
  const badgeFetchedRef = useRef<boolean>(false);
  useEffect(() => {
    if (!user) {
      badgeFetchedRef.current = false;
      prevBadgeDeviceRevRef.current = stream.revisions.device;
      return;
    }
    if (route.navPath === '/' && !route.deviceMac) {
      return;
    }
    const deviceRevChanged = prevBadgeDeviceRevRef.current !== stream.revisions.device;
    prevBadgeDeviceRevRef.current = stream.revisions.device;
    if (!deviceRevChanged && badgeFetchedRef.current) {
      return;
    }
    const controller = new AbortController();
    api
      .overview(controller.signal, true)
      .then((res) => {
        if (!controller.signal.aborted) {
          badgeFetchedRef.current = true;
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
  }, [user, route.navPath, route.deviceMac, stream.revisions.device]);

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
          const parsed = parseRoute(window.location.pathname);
          setRoute(parsed);
          const section = parseHashSection(window.location.hash);
          setScrollSection(section ? { section, seq: ++scrollSeqRef.current } : null);
          const canonical = parsed.deviceMac
            ? `${DEVICE_ROUTE_PREFIX}${encodeURIComponent(parsed.deviceMac)}`
            : `${parsed.navPath}${window.location.hash}`;
          const current = `${window.location.pathname}${window.location.hash}`;
          if (current !== canonical) {
            window.history.replaceState(null, '', canonical);
          }
        }}
      />
    );
  }

  return (
    <AppShell
      currentPath={route.navPath}
      onNavigate={navigate}
      user={user}
      onLogout={() => void handleLogout()}
      range={range}
      onRangeChange={setRange}
      theme={theme}
      onToggleTheme={toggleTheme}
      streamStatus={stream.status}
      deviceBadge={deviceBadge}
      pageTitleOverride={route.deviceMac ? 'Device Details' : undefined}
    >
      <Suspense fallback={<PageSkeleton cards={4} charts={2} />}>
        {route.deviceMac ? (
          <DeviceDetailPage
            key={route.deviceMac}
            mac={route.deviceMac}
            revisions={stream.revisions}
            onBack={() => navigate('/devices')}
            onOpenDevice={openDevice}
            onOpenNetwork={() => navigate('/network')}
            onOpenWifi={() => navigate('/wifi')}
            onOpenInternet={() => navigate('/internet')}
            onOpenSystem={() => navigate('/system')}
          />
        ) : route.navPath === '/' ? (
          <OverviewPage
            theme={theme}
            latestTraffic={stream.latestTraffic}
            trafficHistory={stream.trafficHistory}
            revisions={stream.revisions}
            onNavigate={navigate}
            onDeviceInfo={handleDeviceInfo}
          />
        ) : route.navPath === '/internet' ? (
          <InternetDslPage
            range={range}
            theme={theme}
            revisions={stream.revisions}
            onNavigate={navigate}
            onOpenDevice={openDevice}
            scrollSection={scrollSection}
          />
        ) : route.navPath === '/devices' ? (
          <DevicesPage
            revisions={stream.revisions}
            onOpenDevice={openDevice}
            onNavigate={navigate}
          />
        ) : route.navPath === '/network' ? (
          <NetworkMeshPage
            range={range}
            theme={theme}
            revisions={stream.revisions}
            onOpenDevice={openDevice}
            onNavigate={navigate}
          />
        ) : route.navPath === '/wifi' ? (
          <WifiPage
            range={range}
            theme={theme}
            revisions={stream.revisions}
            onOpenDevice={openDevice}
          />
        ) : route.navPath === '/system' ? (
          <SystemLogsPage
            range={range}
            theme={theme}
            revisions={stream.revisions}
            scrollSection={scrollSection}
          />
        ) : (
          <TelephonySmartHomePage revisions={stream.revisions} />
        )}
      </Suspense>
    </AppShell>
  );
}
