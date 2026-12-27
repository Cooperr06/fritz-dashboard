import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ChevronLeft,
  ChevronRight,
  Clock,
  Cpu,
  HardDrive,
  Info,
  ScrollText,
  Search,
  Server,
  ShieldCheck,
  X,
} from 'lucide-react';
import type { EChartsCoreOption } from 'echarts/core';
import { api } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import { useSseReload } from '../hooks/useSseReload';
import type { LogCategory, LogsResponse, SystemResponse, TimeRange } from '../types/api';
import { buildUnitTooltipFormatter, roundOneDecimal } from '../utils/chartTooltip';
import {
  formatBytes,
  formatDuration,
  formatRelativeTime,
  formatShortTime,
  formatTimestamp,
} from '../utils/format';
import type { ThemeMode } from '../utils/theme';
import { chartThemeTokens, EChart, timeSeriesDataZoom } from '../components/EChart';
import { DataTable, type DataTableColumn } from '../components/DataTable';
import {
  Card,
  CardHeader,
  EmptyState,
  ErrorBanner,
  PageSkeleton,
  StatusPill,
} from '../components/StateBlocks';

interface SystemLogsPageProps {
  range: TimeRange;
  theme: ThemeMode;
  revisions: StreamRevisions;
  scrollSection?: { section: string; seq: number } | null;
}

type CollectorRow = SystemResponse['collectors'][number];
type LogSortField = 'ts' | 'category' | 'message';

const LOG_CATEGORIES: Array<{ id: LogCategory; label: string }> = [
  { id: 'all', label: 'All' },
  { id: 'internet', label: 'Internet' },
  { id: 'system', label: 'System' },
  { id: 'wifi', label: 'Wi-Fi' },
  { id: 'telephony', label: 'Telephony' },
  { id: 'usb', label: 'USB' },
];

const PAGE_LIMIT = 50;

function collectorTone(status: string): 'emerald' | 'amber' | 'rose' | 'slate' {
  const s = status.toLowerCase();
  if (s === 'ok' || s === 'healthy') return 'emerald';
  if (s === 'degraded' || s === 'stale') return 'amber';
  if (s === 'error' || s === 'failed') return 'rose';
  return 'slate';
}

export function SystemLogsPage({
  range,
  theme,
  revisions,
  scrollSection,
}: SystemLogsPageProps) {
  const [sys, setSys] = useState<SystemResponse | null>(null);
  const [sysError, setSysError] = useState<string | null>(null);
  const [loadingSys, setLoadingSys] = useState(true);

  const [category, setCategory] = useState<LogCategory>('all');
  const [searchInput, setSearchInput] = useState('');
  const [debouncedQuery, setDebouncedQuery] = useState('');
  const [offset, setOffset] = useState(0);
  const [sortBy, setSortBy] = useState<LogSortField>('ts');
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc');
  const [logs, setLogs] = useState<LogsResponse | null>(null);
  const [logsError, setLogsError] = useState<string | null>(null);
  const [loadingLogs, setLoadingLogs] = useState(true);
  const lastScrollSeqRef = useRef<number | null>(null);

  // Debounce log search ~300ms
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedQuery(searchInput.trim());
      setOffset(0);
    }, 300);
    return () => window.clearTimeout(timer);
  }, [searchInput]);

  const loadSystem = useCallback(
    async (signal?: AbortSignal, background = false) => {
      try {
        const res = await api.system(range, signal, background);
        setSys(res);
        setSysError(null);
      } catch (err) {
        if (signal?.aborted) return;
        setSysError(err instanceof Error ? err.message : 'Failed to load system diagnostics.');
      } finally {
        if (!signal?.aborted) setLoadingSys(false);
      }
    },
    [range],
  );

  const loadLogs = useCallback(
    async (signal?: AbortSignal, background = false) => {
      if (!background) {
        setLoadingLogs(true);
      }
      try {
        const res = await api.logs(
          {
            category,
            q: debouncedQuery,
            limit: PAGE_LIMIT,
            offset,
            sort_by: sortBy,
            sort_dir: sortDir,
          },
          signal,
          background,
        );
        setLogs(res);
        setLogsError(null);
      } catch (err) {
        if (signal?.aborted) return;
        setLogsError(err instanceof Error ? err.message : 'Failed to load event logs.');
      } finally {
        if (!signal?.aborted) setLoadingLogs(false);
      }
    },
    [category, debouncedQuery, offset, sortBy, sortDir],
  );

  const sysRevSum = revisions.resources + revisions.device;
  useSseReload(loadSystem, sysRevSum);

  const logsRevSum = revisions.logs;
  useSseReload(loadLogs, logsRevSum);

  useEffect(() => {
    if (!logs) return;
    if ((logs.total === 0 && offset > 0) || (logs.total > 0 && offset >= logs.total)) {
      setOffset(0);
    }
  }, [logs, offset]);

  useEffect(() => {
    if (!scrollSection || loadingSys) return;
    if (lastScrollSeqRef.current === scrollSection.seq) return;
    const el = document.getElementById(scrollSection.section);
    if (!el) return;
    lastScrollSeqRef.current = scrollSection.seq;
    const rafId = window.requestAnimationFrame(() => {
      el.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
    return () => window.cancelAnimationFrame(rafId);
  }, [scrollSection, loadingSys, sys]);

  const resourceOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const series = sys?.resources.series ?? [];
    return {
      grid: { top: 38, right: 54, bottom: 48, left: 52 },
      dataZoom: timeSeriesDataZoom(tokens),
      tooltip: {
        trigger: 'axis',
        backgroundColor: tokens.tooltipBg,
        borderColor: tokens.tooltipBorder,
        textStyle: { color: tokens.tooltipText, fontSize: 12 },
        formatter: buildUnitTooltipFormatter(
          { 'CPU %': '%', 'RAM %': '%', 'Temp °C': '°C' },
          1,
        ),
      },
      legend: { top: 0, textStyle: { color: tokens.muted, fontSize: 11 } },
      xAxis: {
        type: 'category',
        boundaryGap: false,
        data: series.map((p) => formatShortTime(p.ts, range)),
        axisLine: { lineStyle: { color: tokens.axisLine } },
        axisLabel: { color: tokens.muted, fontSize: 11 },
      },
      yAxis: [
        {
          type: 'value',
          name: '%',
          min: 0,
          max: 100,
          nameTextStyle: { color: tokens.muted, fontSize: 11 },
          axisLabel: { color: tokens.muted, fontSize: 11 },
          splitLine: { lineStyle: { color: tokens.splitLine } },
        },
        {
          type: 'value',
          name: '°C',
          nameTextStyle: { color: tokens.amber, fontSize: 11 },
          axisLabel: { color: tokens.amber, fontSize: 11 },
          splitLine: { show: false },
        },
      ],
      series: [
        {
          name: 'CPU %',
          type: 'line',
          yAxisIndex: 0,
          showSymbol: false,
          lineStyle: { color: tokens.cyan, width: 2 },
          itemStyle: { color: tokens.cyan },
          areaStyle: { color: tokens.cyanSoft },
          data: series.map((p) => roundOneDecimal(p.cpu_percent)),
        },
        {
          name: 'RAM %',
          type: 'line',
          yAxisIndex: 0,
          showSymbol: false,
          lineStyle: { color: tokens.emerald, width: 2 },
          itemStyle: { color: tokens.emerald },
          data: series.map((p) => roundOneDecimal(p.ram_percent)),
        },
        {
          name: 'Temp °C',
          type: 'line',
          yAxisIndex: 1,
          showSymbol: false,
          lineStyle: { color: tokens.amber, width: 1.8, type: 'dashed' },
          itemStyle: { color: tokens.amber },
          data: series.map((p) => roundOneDecimal(p.temp_c)),
        },
      ],
    };
  }, [sys?.resources.series, range, theme]);

  const collectorColumns = useMemo<DataTableColumn<CollectorRow>[]>(
    () => [
      {
        key: 'tier',
        label: 'Tier',
        sortValue: (c) => c.tier,
        searchValue: (c) => c.tier,
        cellClassName: 'font-mono font-semibold uppercase text-slate-900 dark:text-slate-100',
        render: (c) => c.tier,
      },
      {
        key: 'status',
        label: 'Status',
        sortValue: (c) => c.status || 'pending',
        searchValue: (c) => c.status || 'pending',
        render: (c) => (
          <StatusPill tone={collectorTone(c.status)} dot>
            {c.status || 'pending'}
          </StatusPill>
        ),
      },
      {
        key: 'interval_seconds',
        label: 'Interval',
        sortValue: (c) => c.interval_seconds,
        searchValue: (c) =>
          c.tier === 'fast' ? `${c.interval_seconds}s adaptive` : `${c.interval_seconds}s`,
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (c) =>
          c.tier === 'fast' ? (
            <span className="inline-flex items-baseline gap-1.5">
              <span>{c.interval_seconds}s</span>
              <span
                className="text-[10px] text-slate-500 dark:text-slate-400"
                title="Adaptive polling: uses active interval while a dashboard tab is visible and switches to idle interval when hidden or closed"
              >
                adaptive
              </span>
            </span>
          ) : (
            `${c.interval_seconds}s`
          ),
      },
      {
        key: 'last_run_ts',
        label: 'Last Run',
        sortValue: (c) => (c.last_run_ts > 0 ? c.last_run_ts : null),
        searchValue: (c) =>
          `${formatRelativeTime(c.last_run_ts)} ${formatTimestamp(c.last_run_ts, true)}`,
        cellClassName: 'font-mono whitespace-nowrap text-slate-600 tabular-nums dark:text-slate-400',
        render: (c) => (
          <span title={formatTimestamp(c.last_run_ts, true)}>
            {formatRelativeTime(c.last_run_ts)}
          </span>
        ),
      },
      {
        key: 'last_ok_ts',
        label: 'Last OK',
        sortValue: (c) => (c.last_ok_ts > 0 ? c.last_ok_ts : null),
        searchValue: (c) =>
          `${formatRelativeTime(c.last_ok_ts)} ${formatTimestamp(c.last_ok_ts, true)}`,
        cellClassName: 'font-mono whitespace-nowrap text-slate-600 tabular-nums dark:text-slate-400',
        render: (c) => (
          <span title={formatTimestamp(c.last_ok_ts, true)}>
            {formatRelativeTime(c.last_ok_ts)}
          </span>
        ),
      },
      {
        key: 'duration_ms',
        label: 'Duration',
        sortValue: (c) => c.duration_ms,
        searchValue: (c) => `${c.duration_ms} ms`,
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (c) => `${c.duration_ms} ms`,
      },
      {
        key: 'consecutive_errors',
        label: 'Errors',
        sortValue: (c) => c.consecutive_errors,
        searchValue: (c) => String(c.consecutive_errors),
        cellClassName: 'font-mono tabular-nums',
        render: (c) => (
          <span
            className={
              c.consecutive_errors > 0
                ? 'font-semibold text-rose-600 dark:text-rose-400'
                : 'text-slate-600 dark:text-slate-400'
            }
          >
            {c.consecutive_errors}
          </span>
        ),
      },
      {
        key: 'last_error',
        label: 'Last Error',
        sortValue: (c) => c.last_error || null,
        searchValue: (c) => c.last_error || '',
        cellClassName: 'max-w-xs truncate text-slate-500 dark:text-slate-400',
        render: (c) => (
          <span title={c.last_error || undefined}>{c.last_error || '—'}</span>
        ),
      },
    ],
    [],
  );

  const handleLogSort = (field: LogSortField) => {
    setOffset(0);
    if (sortBy === field) {
      setSortDir((prev) => (prev === 'asc' ? 'desc' : 'asc'));
    } else {
      setSortBy(field);
      setSortDir(field === 'ts' ? 'desc' : 'asc');
    }
  };

  const renderLogSortIcon = (field: LogSortField) => {
    if (sortBy !== field) {
      return <ArrowUpDown className="h-3 w-3 shrink-0 opacity-45" aria-hidden="true" />;
    }
    return sortDir === 'asc' ? (
      <ArrowUp className="h-3 w-3 shrink-0" aria-hidden="true" />
    ) : (
      <ArrowDown className="h-3 w-3 shrink-0" aria-hidden="true" />
    );
  };

  if (loadingSys && !sys) {
    return <PageSkeleton cards={2} charts={2} />;
  }

  const totalLogs = logs?.total ?? 0;
  const safeOffset = totalLogs === 0 ? 0 : Math.min(offset, Math.max(0, totalLogs - 1));
  const currentStart = totalLogs === 0 ? 0 : safeOffset + 1;
  const currentEnd = Math.min(safeOffset + PAGE_LIMIT, totalLogs);
  const canPrev = safeOffset > 0;
  const canNext = safeOffset + PAGE_LIMIT < totalLogs;

  return (
    <div className="space-y-6">
      {sysError ? <ErrorBanner message={sysError} onRetry={() => void loadSystem()} /> : null}

      {/* Device / Firmware & Time / Storage */}
      {sys ? (
        <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
          <Card>
            <CardHeader
              title="Device & Firmware"
              subtitle="Hardware identity and FRITZ!OS release status"
              icon={<Server className="h-4 w-4" />}
              action={
                sys.device.update_available ? (
                  <StatusPill tone="amber" dot>
                    Update available
                  </StatusPill>
                ) : (
                  <StatusPill tone="emerald" dot>
                    Up to date
                  </StatusPill>
                )
              }
            />
            <dl className="grid grid-cols-2 gap-4 p-5 text-sm">
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">Model</dt>
                <dd className="mt-1 font-semibold text-slate-900 dark:text-slate-100">
                  {sys.device.model || 'FRITZ!Box'}
                </dd>
              </div>
              {sys.device.manufacturer?.trim() ? (
                <div>
                  <dt className="text-xs text-slate-500 dark:text-slate-400">Manufacturer</dt>
                  <dd className="mt-1 text-slate-900 dark:text-slate-100">
                    {sys.device.manufacturer.trim()}
                  </dd>
                </div>
              ) : null}
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">Hardware Revision</dt>
                <dd className="mt-1 font-mono text-slate-900 tabular-nums dark:text-slate-100">
                  {sys.device.hardware_rev || '—'}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">FRITZ!OS Version</dt>
                <dd className="mt-1 font-mono text-slate-900 tabular-nums dark:text-slate-100">
                  {sys.device.fritz_os || '—'}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">Uptime</dt>
                <dd className="mt-1 font-mono text-slate-900 tabular-nums dark:text-slate-100">
                  {formatDuration(sys.device.uptime_seconds)}
                </dd>
              </div>
              {sys.device.auto_update_mode?.trim() ? (
                <div>
                  <dt className="text-xs text-slate-500 dark:text-slate-400">Auto-Update</dt>
                  <dd className="mt-1 font-mono text-xs text-slate-900 dark:text-slate-100">
                    {sys.device.auto_update_mode.trim()}
                  </dd>
                </div>
              ) : null}
              {sys.device.update_state?.trim() ? (
                <div>
                  <dt className="text-xs text-slate-500 dark:text-slate-400">Update State</dt>
                  <dd className="mt-1 font-mono text-xs text-slate-900 dark:text-slate-100">
                    {sys.device.update_state.trim()}
                  </dd>
                </div>
              ) : null}
              {sys.device.update_available && sys.device.available_version?.trim() ? (
                <div>
                  <dt className="text-xs text-slate-500 dark:text-slate-400">Available Version</dt>
                  <dd className="mt-1 font-mono text-xs font-semibold text-amber-700 tabular-nums dark:text-amber-300">
                    {sys.device.available_version.trim()}
                  </dd>
                </div>
              ) : null}
            </dl>
          </Card>

          <Card>
            <CardHeader
              title="Time / NTP & USB / NAS Storage"
              icon={<Clock className="h-4 w-4" />}
              action={
                <StatusPill tone={sys.storage.nas_enabled ? 'emerald' : 'slate'}>
                  NAS {sys.storage.nas_enabled ? 'On' : 'Off'}
                </StatusPill>
              }
            />
            <div className="space-y-4 p-5 text-xs">
              <dl className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">Local Time</dt>
                  <dd className="mt-0.5 font-mono text-slate-900 tabular-nums dark:text-slate-100">
                    {formatTimestamp(sys.time.local_time, true)}
                  </dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">Timezone</dt>
                  <dd className="mt-0.5 flex flex-wrap items-center gap-1.5 font-mono text-slate-900 dark:text-slate-100">
                    <span>{sys.time.timezone || '—'}</span>
                    {sys.time.daylight_savings_used === true ? (
                      <StatusPill tone="cyan" className="px-1.5 py-0 text-[10px]">
                        DST
                      </StatusPill>
                    ) : null}
                  </dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">NTP Server</dt>
                  <dd className="mt-0.5 truncate font-mono text-slate-900 dark:text-slate-100">
                    {sys.time.ntp_server || '—'}
                  </dd>
                </div>
                {sys.time.ntp_server_2?.trim() ? (
                  <div>
                    <dt className="text-slate-500 dark:text-slate-400">NTP Server 2</dt>
                    <dd className="mt-0.5 truncate font-mono text-slate-900 dark:text-slate-100">
                      {sys.time.ntp_server_2.trim()}
                    </dd>
                  </div>
                ) : null}
              </dl>

              <div className="border-t border-slate-200 pt-3 dark:border-slate-800">
                <div className="mb-2 flex items-center gap-1.5 font-medium text-slate-700 dark:text-slate-300">
                  <HardDrive className="h-3.5 w-3.5 text-slate-400" />
                  {sys.storage.devices.length === 0 ? 'Storage Services' : 'Attached Storage'}
                </div>
                {sys.storage.devices.length === 0 ? (
                  <div className="flex flex-wrap items-center gap-2">
                    <StatusPill tone={sys.storage.smb_enabled ?? sys.storage.nas_enabled ? 'emerald' : 'slate'}>
                      SMB / FRITZ!NAS: {(sys.storage.smb_enabled ?? sys.storage.nas_enabled) ? 'On' : 'Off'}
                    </StatusPill>
                    {sys.storage.ftp_enabled !== undefined ? (
                      <StatusPill tone={sys.storage.ftp_enabled ? 'emerald' : 'slate'}>
                        FTP: {sys.storage.ftp_enabled ? sys.storage.ftp_status?.trim() || 'On' : 'Off'}
                      </StatusPill>
                    ) : null}
                    {sys.storage.ftp_wan_enabled !== undefined ? (
                      <StatusPill tone={sys.storage.ftp_wan_enabled ? 'amber' : 'slate'}>
                        FTP WAN:{' '}
                        {sys.storage.ftp_wan_enabled
                          ? [
                              'On',
                              sys.storage.ftp_wan_ssl_only ? 'FTPS Only' : '',
                              sys.storage.ftp_wan_port && sys.storage.ftp_wan_port > 0
                                ? `:${sys.storage.ftp_wan_port}`
                                : '',
                            ]
                              .filter(Boolean)
                              .join(' · ')
                          : 'Off'}
                      </StatusPill>
                    ) : null}
                  </div>
                ) : (
                  <div className="space-y-2">
                    {sys.storage.devices.map((dev, idx) => {
                      const hasCap =
                        typeof dev.capacity_bytes === 'number' &&
                        dev.capacity_bytes > 0 &&
                        typeof dev.used_bytes === 'number';
                      const usedPct = hasCap
                        ? Math.min(100, Math.round(((dev.used_bytes ?? 0) / (dev.capacity_bytes ?? 1)) * 100))
                        : 0;
                      return (
                        <div
                          key={`${dev.name}-${idx}`}
                          className="rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 dark:border-slate-800 dark:bg-slate-800/40"
                        >
                          <div className="flex items-center justify-between gap-2">
                            <span className="font-medium text-slate-900 dark:text-slate-100">
                              {dev.name}
                            </span>
                            <StatusPill tone="slate">{dev.status || dev.type}</StatusPill>
                          </div>
                          {hasCap ? (
                            <div className="mt-2">
                              <div className="h-1.5 w-full overflow-hidden rounded-full bg-slate-200 dark:bg-slate-700">
                                <div
                                  className="h-full rounded-full bg-cyan-500"
                                  style={{ width: `${usedPct}%` }}
                                />
                              </div>
                              <div className="mt-1 flex justify-between font-mono text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
                                <span>{formatBytes(dev.used_bytes)} used</span>
                                <span>{formatBytes(dev.capacity_bytes)} total</span>
                              </div>
                            </div>
                          ) : null}
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            </div>
          </Card>
        </div>
      ) : null}

      {/* Router Services & Security */}
      {sys?.services && (() => {
        const svc = sys.services;
        const items: Array<{ label: string; value: string; tone: 'emerald' | 'amber' | 'slate'; detail?: string }> = [];
        if (svc.upnp_enabled !== undefined && svc.upnp_enabled !== null) {
          items.push({
            label: 'UPnP Status',
            value: svc.upnp_enabled ? 'Enabled' : 'Disabled',
            tone: svc.upnp_enabled ? 'emerald' : 'slate',
          });
        }
        if (svc.upnp_media_server !== undefined && svc.upnp_media_server !== null) {
          items.push({
            label: 'UPnP Media Server',
            value: svc.upnp_media_server ? 'Enabled' : 'Disabled',
            tone: svc.upnp_media_server ? 'emerald' : 'slate',
          });
        }
        if (svc.two_factor_enabled !== undefined && svc.two_factor_enabled !== null) {
          items.push({
            label: '2FA Confirmation',
            value: svc.two_factor_enabled ? 'Enabled' : 'Disabled',
            tone: svc.two_factor_enabled ? 'emerald' : 'amber',
          });
        }
        if (svc.remote_access_enabled !== undefined && svc.remote_access_enabled !== null) {
          items.push({
            label: 'Remote HTTPS Access',
            value: svc.remote_access_enabled ? 'Enabled' : 'Disabled',
            tone: svc.remote_access_enabled ? 'amber' : 'slate',
          });
        }
        if (svc.lets_encrypt_enabled !== undefined && svc.lets_encrypt_enabled !== null) {
          items.push({
            label: "Let's Encrypt",
            value: svc.lets_encrypt_enabled
              ? svc.lets_encrypt_state?.trim() || 'Enabled'
              : 'Disabled',
            tone: svc.lets_encrypt_enabled ? 'emerald' : 'slate',
          });
        }
        if (svc.webdav_enabled !== undefined && svc.webdav_enabled !== null) {
          items.push({
            label: 'WebDAV',
            value: svc.webdav_enabled ? 'Enabled' : 'Disabled',
            tone: svc.webdav_enabled ? 'emerald' : 'slate',
            detail:
              svc.webdav_enabled && svc.webdav_mountpoint?.trim()
                ? svc.webdav_mountpoint.trim()
                : undefined,
          });
        }
        if (svc.tr069_upgrades_managed !== undefined && svc.tr069_upgrades_managed !== null) {
          items.push({
            label: 'ISP TR-069 Management',
            value: svc.tr069_upgrades_managed ? 'Enabled' : 'Disabled',
            tone: svc.tr069_upgrades_managed ? 'amber' : 'slate',
            detail:
              svc.tr069_periodic_inform === true ? 'Periodic inform active' : undefined,
          });
        }

        if (items.length === 0) return null;

        return (
          <Card>
            <CardHeader
              title="Router Services & Security"
              subtitle="Read-only state of local discovery, remote access, and management features"
              icon={<ShieldCheck className="h-4 w-4" />}
            />
            <div className="flex flex-wrap gap-3 p-5">
              {items.map((item) => (
                <div
                  key={item.label}
                  className="flex flex-col gap-1 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 dark:border-slate-800 dark:bg-slate-800/40"
                >
                  <span className="text-[11px] text-slate-500 dark:text-slate-400">
                    {item.label}
                  </span>
                  <StatusPill tone={item.tone} dot className="w-fit">
                    {item.value}
                  </StatusPill>
                  {item.detail ? (
                    <span className="font-mono text-[10px] text-slate-500 dark:text-slate-400">
                      {item.detail}
                    </span>
                  ) : null}
                </div>
              ))}
            </div>
          </Card>
        );
      })()}

      {/* 4-tier Collector Health Matrix */}
      {sys ? (
        <DataTable
          title="Collector Health Matrix"
          subtitle="Status and latency of the 4-tier background polling engine"
          searchPlaceholder="Search collectors…"
          rows={sys.collectors}
          columns={collectorColumns}
          rowKey={(c) => c.tier}
          defaultSort={{ key: 'tier', dir: 'asc' }}
          emptyTitle="No collector status data reported yet"
        />
      ) : null}

      {/* Dual-axis CPU / RAM / Temperature Chart */}
      {sys ? (
        <div id="resources" className="scroll-mt-20">
          <Card>
            <CardHeader
              title="Box CPU / RAM / Temperature"
              subtitle={`Optional ecoStat telemetry (${range})`}
              icon={<Cpu className="h-4 w-4" />}
            />
            <div className="p-4">
              {!sys.resources.available ? (
                <div className="flex items-start gap-3 rounded-lg border border-slate-200 bg-slate-50 p-4 dark:border-slate-800 dark:bg-slate-800/40">
                  <Info className="mt-0.5 h-4 w-4 shrink-0 text-slate-400" />
                  <div className="text-xs text-slate-600 dark:text-slate-400">
                    WebUI energy/resource metrics (<code>ecoStat</code>) are disabled or not exposed
                    by this FRITZ!Box model. Enable <code>FRITZ_ENABLE_WEBUI_METRICS</code> if
                    supported by your router.
                  </div>
                </div>
              ) : sys.resources.series.length === 0 ? (
                <EmptyState compact title="No resource samples collected in selected range" />
              ) : (
                <EChart option={resourceOption} height={275} resetKey={`${theme}:${range}`} />
              )}
            </div>
          </Card>
        </div>
      ) : null}

      {/* Persistent Reboot-Surviving Event Log */}
      <div id="logs" className="scroll-mt-20">
        <Card>
          <CardHeader
            title="Persistent Event Log"
            subtitle="Deduplicated FRITZ!Box events stored across router restarts"
            icon={<ScrollText className="h-4 w-4" />}
            action={
              <div className="relative">
                <Search
                  className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-400"
                  aria-hidden="true"
                />
                <input
                  type="text"
                  value={searchInput}
                  onChange={(e) => setSearchInput(e.target.value)}
                  placeholder="Search time, category, or message…"
                  aria-label="Search time, category, or message…"
                  className="h-8 w-56 rounded-lg border border-slate-200 bg-slate-50 pr-7 pl-8 text-xs text-slate-900 placeholder:text-slate-400 focus:border-cyan-500 focus:bg-white focus:outline-none sm:w-64 dark:border-slate-700 dark:bg-slate-800/70 dark:text-slate-100 dark:placeholder:text-slate-500 dark:focus:border-cyan-400 dark:focus:bg-slate-900"
                />
                {searchInput.length > 0 ? (
                  <button
                    type="button"
                    onClick={() => {
                      setSearchInput('');
                      setDebouncedQuery('');
                      setOffset(0);
                    }}
                    className="absolute top-1/2 right-1.5 -translate-y-1/2 cursor-pointer rounded p-0.5 text-slate-400 transition hover:bg-slate-200 hover:text-slate-700 dark:hover:bg-slate-700 dark:hover:text-slate-200"
                    aria-label="Clear search"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                ) : null}
              </div>
            }
          />

          {/* Category tabs */}
          <div className="flex flex-wrap items-center gap-1.5 border-b border-slate-200 px-5 py-3 dark:border-slate-800">
            {LOG_CATEGORIES.map((tab) => {
              const active = category === tab.id;
              return (
                <button
                  key={tab.id}
                  type="button"
                  aria-pressed={active}
                  onClick={() => {
                    setCategory(tab.id);
                    setOffset(0);
                  }}
                  className={`cursor-pointer rounded-full border px-3 py-1 text-xs font-medium transition ${
                    active
                      ? 'border-cyan-500/40 bg-cyan-500/15 text-cyan-700 dark:text-cyan-300'
                      : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:bg-slate-800'
                  }`}
                >
                  {tab.label}
                </button>
              );
            })}
          </div>

          {logsError ? (
            <div className="p-4">
              <ErrorBanner message={logsError} onRetry={() => void loadLogs()} />
            </div>
          ) : loadingLogs && !logs ? (
            <div className="p-6 text-center text-xs text-slate-500 dark:text-slate-400">
              Loading event logs…
            </div>
          ) : !logs || logs.entries.length === 0 ? (
            <EmptyState compact title="No log entries match your filter" />
          ) : (
            <>
              <div className={`overflow-x-auto transition-opacity ${loadingLogs ? 'opacity-60' : ''}`}>
                <table className="w-full text-left text-xs">
                  <thead className="bg-slate-100 text-[11px] font-semibold tracking-wide text-slate-500 uppercase dark:bg-slate-800/70 dark:text-slate-400">
                    <tr>
                      {(
                        [
                          ['ts', 'Timestamp', 'px-5 py-2.5 whitespace-nowrap'],
                          ['category', 'Category', 'px-4 py-2.5 whitespace-nowrap'],
                          ['message', 'Message', 'px-5 py-2.5 whitespace-nowrap'],
                        ] as Array<[LogSortField, string, string]>
                      ).map(([field, label, cls]) => {
                        const isActive = sortBy === field;
                        return (
                          <th
                            key={field}
                            scope="col"
                            aria-sort={
                              isActive
                                ? sortDir === 'asc'
                                  ? 'ascending'
                                  : 'descending'
                                : 'none'
                            }
                            className={cls}
                          >
                            <button
                              type="button"
                              onClick={() => handleLogSort(field)}
                              className={`inline-flex cursor-pointer items-center gap-1 font-semibold uppercase transition hover:text-slate-900 dark:hover:text-slate-100 ${
                                isActive ? 'text-cyan-700 dark:text-cyan-300' : ''
                              }`}
                            >
                              <span>{label}</span>
                              {renderLogSortIcon(field)}
                            </button>
                          </th>
                        );
                      })}
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
                    {logs.entries.map((entry) => (
                      <tr key={entry.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/40">
                        <td className="px-5 py-2.5 font-mono whitespace-nowrap text-slate-600 tabular-nums dark:text-slate-400">
                          {formatTimestamp(entry.ts, true)}
                        </td>
                        <td className="px-4 py-2.5">
                          <StatusPill tone="slate" className="uppercase">
                            {entry.category}
                          </StatusPill>
                        </td>
                        <td className="px-5 py-2.5 text-slate-900 dark:text-slate-100">
                          {entry.message}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>

              {/* Pagination footer */}
              <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-200 px-5 py-3 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">
                <span className="tabular-nums">
                  Showing {currentStart}–{currentEnd} of {totalLogs}
                </span>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    disabled={!canPrev}
                    onClick={() => setOffset((prev) => Math.max(0, prev - PAGE_LIMIT))}
                    className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 transition hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"
                  >
                    <ChevronLeft className="h-3.5 w-3.5" />
                    Prev
                  </button>
                  <button
                    type="button"
                    disabled={!canNext}
                    onClick={() => setOffset((prev) => prev + PAGE_LIMIT)}
                    className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 transition hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"
                  >
                    Next
                    <ChevronRight className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            </>
          )}
        </Card>
      </div>
    </div>
  );
}
