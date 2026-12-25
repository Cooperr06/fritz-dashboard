import { useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import {
  Globe,
  Laptop,
  LayoutDashboard,
  LogOut,
  Menu,
  Moon,
  Network,
  Phone,
  Server,
  ShieldCheck,
  Sun,
  Wifi,
  X,
} from 'lucide-react';
import type { AuthUser, TimeRange } from '../types/api';
import { TIME_RANGES } from '../types/api';
import type { StreamStatus } from '../api/useEventStream';
import type { ThemeMode } from '../utils/theme';
import { StatusPill } from './StateBlocks';

export type RoutePath =
  | '/'
  | '/internet'
  | '/network'
  | '/devices'
  | '/wifi'
  | '/system'
  | '/telephony';

export interface NavItem {
  path: RoutePath;
  label: string;
  title: string;
  icon: typeof LayoutDashboard;
}

export const NAV_ITEMS: readonly NavItem[] = [
  { path: '/', label: 'Overview', title: 'Overview', icon: LayoutDashboard },
  { path: '/internet', label: 'Internet & DSL', title: 'Internet & DSL', icon: Globe },
  { path: '/network', label: 'Network & Mesh', title: 'Network & Mesh', icon: Network },
  { path: '/devices', label: 'Devices', title: 'Devices', icon: Laptop },
  { path: '/wifi', label: 'Wi-Fi', title: 'Wi-Fi', icon: Wifi },
  { path: '/system', label: 'System & Logs', title: 'System & Logs', icon: Server },
  {
    path: '/telephony',
    label: 'Telephony & Smart Home',
    title: 'Telephony & Smart Home',
    icon: Phone,
  },
];

interface AppShellProps {
  currentPath: RoutePath;
  onNavigate: (path: RoutePath) => void;
  user: AuthUser;
  onLogout: () => void;
  range: TimeRange;
  onRangeChange: (range: TimeRange) => void;
  theme: ThemeMode;
  onToggleTheme: () => void;
  streamStatus: StreamStatus;
  deviceBadge?: {
    model: string;
    fritzOs: string;
    updateAvailable: boolean;
  } | null;
  pageTitleOverride?: string;
  children: ReactNode;
}

export function AppShell({
  currentPath,
  onNavigate,
  user,
  onLogout,
  range,
  onRangeChange,
  theme,
  onToggleTheme,
  streamStatus,
  deviceBadge,
  pageTitleOverride,
  children,
}: AppShellProps) {
  const [drawerOpen, setDrawerOpen] = useState(false);

  const activeItem = NAV_ITEMS.find((i) => i.path === currentPath) ?? NAV_ITEMS[0];

  useEffect(() => {
    if (!drawerOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setDrawerOpen(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [drawerOpen]);

  const handleNavClick = (path: RoutePath) => {
    onNavigate(path);
    setDrawerOpen(false);
  };

  const ssePillTone =
    streamStatus === 'connected'
      ? 'emerald'
      : streamStatus === 'reconnecting'
        ? 'amber'
        : 'slate';
  const ssePillLabel =
    streamStatus === 'connected'
      ? 'Live'
      : streamStatus === 'reconnecting'
        ? 'Reconnecting'
        : streamStatus === 'paused'
          ? 'Idle'
          : 'Connecting';

  const sidebarContent = (
    <div className="flex h-full flex-col">
      {/* Brand header */}
      <div className="flex h-16 shrink-0 items-center justify-between border-b border-slate-200 px-5 dark:border-slate-800">
        <button
          type="button"
          onClick={() => handleNavClick('/')}
          className="flex cursor-pointer items-center gap-2.5 text-left"
        >
          <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-slate-900 text-cyan-400 dark:bg-cyan-500/15">
            <svg viewBox="0 0 24 24" className="h-5 w-5" aria-hidden="true">
              <path d="M4 18h3.5v-6H4v6zm6.25 0h3.5V7h-3.5v11zm6.25 0H20v-3.5h-3.5V18z" fill="currentColor" />
              <circle cx="18.25" cy="7.5" r="2.25" fill="#34d399" />
            </svg>
          </span>
          <div className="leading-tight">
            <div className="text-sm font-semibold tracking-tight text-slate-900 dark:text-slate-100">
              FRITZ!Dashboard
            </div>
            <div className="text-[11px] text-slate-500 dark:text-slate-400">Read-only Monitor</div>
          </div>
        </button>
        <button
          type="button"
          onClick={() => setDrawerOpen(false)}
          className="cursor-pointer rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 lg:hidden dark:text-slate-400 dark:hover:bg-slate-800"
          aria-label="Close navigation menu"
        >
          <X className="h-5 w-5" />
        </button>
      </div>

      {/* Navigation */}
      <nav className="flex-1 space-y-1 overflow-y-auto px-3 py-4" aria-label="Primary navigation">
        {NAV_ITEMS.map((item) => {
          const Icon = item.icon;
          const active = currentPath === item.path;
          return (
            <button
              key={item.path}
              type="button"
              onClick={() => handleNavClick(item.path)}
              aria-current={active ? 'page' : undefined}
              className={`flex w-full cursor-pointer items-center gap-3 rounded-lg px-3 py-2.5 text-left text-sm font-medium transition ${
                active
                  ? 'bg-cyan-500/12 text-cyan-700 dark:bg-cyan-500/15 dark:text-cyan-300'
                  : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/70 dark:hover:text-slate-100'
              }`}
            >
              <Icon
                className={`h-4 w-4 shrink-0 ${
                  active ? 'text-cyan-600 dark:text-cyan-400' : 'text-slate-400 dark:text-slate-500'
                }`}
              />
              <span className="truncate">{item.label}</span>
            </button>
          );
        })}
      </nav>

      {/* Footer read-only badge */}
      <div className="border-t border-slate-200 px-4 py-3 dark:border-slate-800">
        <div className="flex items-center gap-2 rounded-lg bg-slate-100 px-3 py-2 text-xs text-slate-600 dark:bg-slate-800/60 dark:text-slate-400">
          <ShieldCheck className="h-4 w-4 shrink-0 text-emerald-500 dark:text-emerald-400" />
          <span>Strict read-only telemetry</span>
        </div>
      </div>
    </div>
  );

  return (
    <div className="min-h-screen bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      {/* Desktop fixed sidebar (240px) */}
      <aside className="fixed inset-y-0 left-0 z-30 hidden w-[240px] border-r border-slate-200 bg-white lg:block dark:border-slate-800 dark:bg-slate-900">
        {sidebarContent}
      </aside>

      {/* Mobile slide-over drawer */}
      {drawerOpen ? (
        <div className="fixed inset-0 z-50 lg:hidden" role="dialog" aria-modal="true" aria-label="Navigation menu">
          <div
            className="fixed inset-0 cursor-pointer bg-slate-950/60 backdrop-blur-xs"
            onClick={() => setDrawerOpen(false)}
          />
          <aside className="fixed inset-y-0 left-0 w-[260px] max-w-[85vw] border-r border-slate-200 bg-white shadow-xl dark:border-slate-800 dark:bg-slate-900">
            {sidebarContent}
          </aside>
        </div>
      ) : null}

      {/* Main layout shifted right on lg+ */}
      <div className="lg:pl-[240px]">
        {/* Sticky top bar */}
        <header className="sticky top-0 z-20 border-b border-slate-200 bg-white/90 backdrop-blur-md dark:border-slate-800 dark:bg-slate-950/90">
          <div className="mx-auto flex max-w-[1600px] flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6">
            {/* Left cluster */}
            <div className="flex min-w-0 items-center gap-3">
              <button
                type="button"
                onClick={() => setDrawerOpen(true)}
                className="cursor-pointer rounded-lg border border-slate-200 p-1.5 text-slate-600 hover:bg-slate-100 lg:hidden dark:border-slate-800 dark:text-slate-300 dark:hover:bg-slate-800"
                aria-label="Open navigation menu"
              >
                <Menu className="h-5 w-5" />
              </button>
              <h1 className="truncate text-base font-semibold text-slate-900 sm:text-lg dark:text-slate-100">
                {pageTitleOverride ?? activeItem?.title ?? 'Overview'}
              </h1>
              {deviceBadge && (deviceBadge.model || deviceBadge.fritzOs) ? (
                <button
                  type="button"
                  onClick={() => onNavigate('/system')}
                  className="hidden cursor-pointer items-center gap-1.5 rounded-full border border-slate-200 bg-slate-100 px-2.5 py-0.5 text-xs font-medium text-slate-700 tabular-nums transition hover:border-cyan-500/40 hover:text-cyan-700 md:inline-flex dark:border-slate-700/80 dark:bg-slate-900 dark:text-slate-300 dark:hover:border-cyan-400/50 dark:hover:text-cyan-300"
                  title="Open System & Logs"
                >
                  <span>{deviceBadge.model || 'FRITZ!Box'}</span>
                  {deviceBadge.fritzOs ? (
                    <>
                      <span className="text-slate-400">·</span>
                      <span>OS {deviceBadge.fritzOs}</span>
                    </>
                  ) : null}
                  {deviceBadge.updateAvailable ? (
                    <span
                      className="h-2 w-2 rounded-full bg-amber-400"
                      title="FRITZ!OS update available"
                      aria-label="Update available"
                    />
                  ) : null}
                </button>
              ) : null}
              <StatusPill tone={ssePillTone} dot pulse={streamStatus === 'connected'}>
                {ssePillLabel}
              </StatusPill>
            </div>

            {/* Right cluster */}
            <div className="flex flex-wrap items-center gap-2 sm:gap-2.5">
              {/* Segmented range selector */}
              <div
                role="group"
                aria-label="Time range selector"
                className="inline-flex rounded-lg border border-slate-200 bg-slate-100 p-0.5 dark:border-slate-800 dark:bg-slate-900"
              >
                {TIME_RANGES.map((r) => {
                  const active = range === r;
                  return (
                    <button
                      key={r}
                      type="button"
                      onClick={() => onRangeChange(r)}
                      aria-pressed={active}
                      className={`cursor-pointer rounded-md px-2 py-1 text-xs font-medium tabular-nums transition sm:px-2.5 ${
                        active
                          ? 'bg-white text-cyan-700 shadow-xs dark:bg-slate-800 dark:text-cyan-300'
                          : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-100'
                      }`}
                    >
                      {r}
                    </button>
                  );
                })}
              </div>

              {/* Theme toggle */}
              <button
                type="button"
                onClick={onToggleTheme}
                className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border border-slate-200 bg-white text-slate-600 transition hover:bg-slate-100 hover:text-slate-900 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-slate-100"
                title={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
                aria-label={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
              >
                {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
              </button>

              {/* User + logout */}
              <div className="flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white py-1 pr-1 pl-2.5 dark:border-slate-800 dark:bg-slate-900">
                <span className="max-w-[120px] truncate text-xs font-medium text-slate-700 dark:text-slate-300">
                  {user.username}
                </span>
                <button
                  type="button"
                  onClick={onLogout}
                  className="inline-flex cursor-pointer items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-slate-600 transition hover:bg-rose-500/10 hover:text-rose-600 dark:text-slate-400 dark:hover:text-rose-400"
                  title="Sign out"
                >
                  <LogOut className="h-3.5 w-3.5" />
                  <span className="hidden sm:inline">Logout</span>
                </button>
              </div>
            </div>
          </div>
        </header>

        {/* Main view content */}
        <main className="mx-auto max-w-[1600px] px-4 py-6 sm:px-6">{children}</main>
      </div>
    </div>
  );
}
