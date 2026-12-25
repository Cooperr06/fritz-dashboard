import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowRight,
  Cable,
  Network,
  Server,
  Users,
} from 'lucide-react';
import type { EChartsCoreOption } from 'echarts/core';
import { api } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import type { NetworkHost, NetworkResponse, TimeRange } from '../types/api';
import { bucketLabelForRange, bucketTimeSeries } from '../utils/chartBuckets';
import {
  formatBytes,
  formatNumber,
  formatRelativeTime,
  formatShortTime,
  formatTimestamp,
} from '../utils/format';
import { ipv4ToNumber } from '../utils/table';
import { getTransitionMeta } from '../utils/transitions';
import type { ThemeMode } from '../utils/theme';
import { chartThemeTokens, EChart, timeSeriesDataZoom } from '../components/EChart';
import { DataTable, type DataTableColumn } from '../components/DataTable';
import { MeshTopologySvg } from '../components/MeshTopologySvg';
import type { RoutePath } from '../components/AppShell';
import {
  Card,
  CardHeader,
  EmptyState,
  ErrorBanner,
  PageSkeleton,
  StatusPill,
} from '../components/StateBlocks';

interface NetworkMeshPageProps {
  range: TimeRange;
  theme: ThemeMode;
  revisions: StreamRevisions;
  onOpenDevice: (mac: string) => void;
  onNavigate: (path: RoutePath) => void;
}

type HostFilter = 'all' | 'active' | 'lan' | 'wifi' | 'guest' | 'vpn';
type LanPort = NetworkResponse['lan']['ports'][number];
type TransitionRow = NetworkResponse['transitions'][number];

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function isWifiInterface(host: NetworkHost): boolean {
  const s = `${host.interface} ${host.band}`.toLowerCase();
  return (
    s.includes('wi-fi') ||
    s.includes('wifi') ||
    s.includes('wlan') ||
    s.includes('802.11') ||
    s.includes('2.4') ||
    s.includes('5g') ||
    s.includes('6g')
  );
}

function getHostSignalDbm(host: NetworkHost): number | null {
  if (host.signal_dbm === null || host.signal_dbm === 0) return null;
  if (host.signal_percent === 0 && host.signal_dbm <= -100) return null;
  return host.signal_dbm;
}

function getHostSignalPercent(host: NetworkHost): number | null {
  return typeof host.signal_percent === 'number' && host.signal_percent > 0
    ? host.signal_percent
    : null;
}

function signalSortScore(host: NetworkHost): number | null {
  const dbm = getHostSignalDbm(host);
  if (dbm !== null) return dbm;
  const pct = getHostSignalPercent(host);
  if (pct !== null) return pct - 100;
  return null;
}

function isLanInterface(host: NetworkHost): boolean {
  const s = host.interface.toLowerCase();
  return s.includes('lan') || s.includes('eth');
}

function isGuestHost(host: NetworkHost): boolean {
  return Boolean(host.guest) || `${host.interface} ${host.band}`.toLowerCase().includes('guest');
}

function isVpnHost(host: NetworkHost): boolean {
  return Boolean(host.vpn) || host.interface.toLowerCase().includes('vpn');
}

function average(values: number[]): number {
  if (values.length === 0) return 0;
  return values.reduce((acc, v) => acc + v, 0) / values.length;
}

export function NetworkMeshPage({
  range,
  theme,
  revisions,
  onOpenDevice,
  onNavigate,
}: NetworkMeshPageProps) {
  const [data, setData] = useState<NetworkResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [filter, setFilter] = useState<HostFilter>('all');

  const load = useCallback(
    async (signal?: AbortSignal, background = false) => {
      try {
        const res = await api.network(range, signal, background);
        setData(res);
        setError(null);
      } catch (err) {
        if (signal?.aborted) return;
        setError(err instanceof Error ? err.message : 'Failed to load network & mesh data.');
      } finally {
        if (!signal?.aborted) setLoading(false);
      }
    },
    [range],
  );

  const revSum = revisions.clients + revisions.wlan;
  const prevRevRef = useRef<number | null>(null);

  useEffect(() => {
    const isSseReload = prevRevRef.current !== null && prevRevRef.current !== revSum;
    prevRevRef.current = revSum;

    const controller = new AbortController();
    if (!isSseReload) {
      void load(controller.signal, false);
      return () => controller.abort();
    }
    const timer = window.setTimeout(() => {
      void load(controller.signal, true);
    }, 150);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [load, revSum]);

  const bucketedPresence = useMemo(() => {
    const series = data?.presence_series ?? [];
    return bucketTimeSeries(
      series,
      range,
      (p) => p.ts,
      (bucketTs, group) => ({
        ts: bucketTs,
        lan: Math.round(average(group.map((g) => g.lan))),
        wifi: Math.round(average(group.map((g) => g.wifi))),
        guest: Math.round(average(group.map((g) => g.guest))),
        vpn: Math.round(average(group.map((g) => g.vpn))),
      }),
    );
  }, [data?.presence_series, range]);

  const presenceOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    return {
      grid: { top: 38, right: 20, bottom: 48, left: 48 },
      dataZoom: timeSeriesDataZoom(tokens),
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        backgroundColor: tokens.tooltipBg,
        borderColor: tokens.tooltipBorder,
        textStyle: { color: tokens.tooltipText, fontSize: 12 },
        formatter: (params: unknown) => {
          const items = Array.isArray(params)
            ? (params as Array<{
                axisValueLabel?: string;
                seriesName?: string;
                value?: number;
                color?: string;
              }>)
            : [];
          if (items.length === 0) return '';
          const header = escapeHtml(String(items[0]?.axisValueLabel ?? ''));
          let total = 0;
          const rows = items.map((it) => {
            const val = typeof it.value === 'number' && Number.isFinite(it.value) ? it.value : 0;
            total += val;
            const color = escapeHtml(String(it.color ?? tokens.muted));
            const name = escapeHtml(String(it.seriesName ?? ''));
            return `<div style="display:flex;align-items:center;justify-content:space-between;gap:14px;margin-top:2px;">
              <span style="display:inline-flex;align-items:center;gap:6px;">
                <span style="display:inline-block;width:8px;height:8px;border-radius:2px;background:${color};"></span>
                <span>${name}</span>
              </span>
              <span style="font-variant-numeric:tabular-nums;">${val}</span>
            </div>`;
          });
          return `<div style="font-size:12px;">
            <div style="font-weight:600;margin-bottom:4px;">${header}</div>
            ${rows.join('')}
            <div style="display:flex;align-items:center;justify-content:space-between;gap:14px;margin-top:6px;padding-top:4px;border-top:1px solid ${tokens.tooltipBorder};font-weight:700;">
              <span>Total</span>
              <span style="font-variant-numeric:tabular-nums;">${total}</span>
            </div>
          </div>`;
        },
      },
      legend: { top: 0, textStyle: { color: tokens.muted, fontSize: 11 } },
      xAxis: {
        type: 'category',
        boundaryGap: true,
        data: bucketedPresence.map((p) => formatShortTime(p.ts, range)),
        axisLine: { lineStyle: { color: tokens.axisLine } },
        axisLabel: { color: tokens.muted, fontSize: 11 },
      },
      yAxis: {
        type: 'value',
        minInterval: 1,
        axisLabel: { color: tokens.muted, fontSize: 11 },
        splitLine: { lineStyle: { color: tokens.splitLine } },
      },
      series: [
        {
          name: 'LAN',
          type: 'bar',
          stack: 'clients',
          barMaxWidth: 28,
          itemStyle: { color: tokens.cyan },
          data: bucketedPresence.map((p) => p.lan),
        },
        {
          name: 'Wi-Fi',
          type: 'bar',
          stack: 'clients',
          barMaxWidth: 28,
          itemStyle: { color: tokens.emerald },
          data: bucketedPresence.map((p) => p.wifi),
        },
        {
          name: 'Guest',
          type: 'bar',
          stack: 'clients',
          barMaxWidth: 28,
          itemStyle: { color: tokens.amber },
          data: bucketedPresence.map((p) => p.guest),
        },
        {
          name: 'VPN',
          type: 'bar',
          stack: 'clients',
          barMaxWidth: 28,
          itemStyle: { color: tokens.violet },
          data: bucketedPresence.map((p) => p.vpn),
        },
      ],
    };
  }, [bucketedPresence, range, theme]);

  const lanPortColumns = useMemo<DataTableColumn<LanPort>[]>(
    () => [
      {
        key: 'name',
        label: 'Port',
        sortValue: (port) => port.name || `LAN ${port.index}`,
        searchValue: (port) => `${port.name} LAN ${port.index}`,
        render: (port) => (
          <span className="font-semibold text-slate-900 dark:text-slate-100">
            {port.name || `LAN ${port.index}`}
          </span>
        ),
      },
      {
        key: 'status',
        label: 'Status',
        sortValue: (port) => port.status || (port.enabled ? 'Enabled' : 'Disabled'),
        searchValue: (port) => port.status || (port.enabled ? 'Enabled' : 'Disabled'),
        render: (port) => {
          const up =
            port.status.toLowerCase() === 'up' || port.status.toLowerCase().includes('connect');
          return (
            <StatusPill tone={up ? 'emerald' : 'slate'} dot>
              {port.status || (port.enabled ? 'Enabled' : 'Disabled')}
            </StatusPill>
          );
        },
      },
      {
        key: 'max_bit_rate',
        label: 'Max Speed',
        sortValue: (port) => port.max_bit_rate,
        searchValue: (port) => (port.max_bit_rate > 0 ? `${port.max_bit_rate} Mbit/s` : ''),
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (port) => (port.max_bit_rate > 0 ? `${port.max_bit_rate} Mbit/s` : '—'),
      },
      {
        key: 'duplex_mode',
        label: 'Duplex',
        sortValue: (port) => port.duplex_mode || null,
        searchValue: (port) => port.duplex_mode || '',
        cellClassName: 'font-mono whitespace-nowrap text-slate-600 dark:text-slate-400',
        render: (port) => port.duplex_mode || '—',
      },
      {
        key: 'mac',
        label: 'MAC',
        sortValue: (port) => port.mac || null,
        searchValue: (port) => port.mac || '',
        cellClassName: 'font-mono tabular-nums whitespace-nowrap text-slate-500 dark:text-slate-400',
        render: (port) => port.mac || '—',
      },
    ],
    [],
  );

  const filteredHosts = useMemo(() => {
    const hosts = data?.hosts ?? [];
    return hosts.filter((h) => {
      if (filter === 'active' && !h.active) return false;
      if (filter === 'lan' && !isLanInterface(h)) return false;
      if (filter === 'wifi' && !isWifiInterface(h)) return false;
      if (filter === 'guest' && !isGuestHost(h)) return false;
      if (filter === 'vpn' && !isVpnHost(h)) return false;
      return true;
    });
  }, [data?.hosts, filter]);

  const hostColumns = useMemo<DataTableColumn<NetworkHost>[]>(
    () => [
      {
        key: 'name',
        label: 'Name / MAC',
        sortValue: (host) => host.name || host.mac || '',
        searchValue: (host) => `${host.name} ${host.mac}`,
        render: (host) => (
          <>
            {host.mac ? (
              <button
                type="button"
                onClick={() => onOpenDevice(host.mac)}
                className="cursor-pointer text-left font-medium text-cyan-700 hover:underline dark:text-cyan-300"
              >
                {host.name || 'Unnamed device'}
              </button>
            ) : (
              <div className="font-medium text-slate-900 dark:text-slate-100">
                {host.name || 'Unnamed device'}
              </div>
            )}
            <div className="font-mono text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
              {host.mac || '—'}
            </div>
          </>
        ),
      },
      {
        key: 'ip',
        label: 'IP Address',
        sortValue: (host) => ipv4ToNumber(host.ip),
        searchValue: (host) => host.ip || '',
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (host) => host.ip || '—',
      },
      {
        key: 'interface',
        label: 'Interface',
        sortValue: (host) => `${host.interface} ${host.band}`.trim(),
        searchValue: (host) =>
          [
            host.interface,
            host.band,
            isGuestHost(host) ? 'Guest' : '',
            isVpnHost(host) ? 'VPN' : '',
          ]
            .filter(Boolean)
            .join(' '),
        render: (host) => (
          <div className="flex flex-wrap items-center gap-1">
            <StatusPill tone={isWifiInterface(host) ? 'emerald' : 'cyan'}>
              {host.interface || '—'}
            </StatusPill>
            {host.band ? (
              <span className="text-[11px] text-slate-500 dark:text-slate-400">{host.band}</span>
            ) : null}
            {isGuestHost(host) ? <StatusPill tone="amber">Guest</StatusPill> : null}
            {isVpnHost(host) ? <StatusPill tone="slate">VPN</StatusPill> : null}
          </div>
        ),
      },
      {
        key: 'speed_mbps',
        label: 'Link Speed',
        sortValue: (host) => (host.speed_mbps > 0 ? host.speed_mbps : null),
        searchValue: (host) => (host.speed_mbps > 0 ? `${host.speed_mbps} Mbit/s` : ''),
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (host) => (host.speed_mbps > 0 ? `${host.speed_mbps} Mbit/s` : '—'),
      },
      {
        key: 'signal',
        label: 'Signal',
        sortValue: (host) => signalSortScore(host),
        searchValue: (host) => {
          const dbm = getHostSignalDbm(host);
          if (dbm !== null) return `${dbm} dBm`;
          const pct = getHostSignalPercent(host);
          if (pct !== null) return `${pct}%`;
          return '';
        },
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (host) => {
          const dbm = getHostSignalDbm(host);
          if (dbm !== null) return `${dbm} dBm`;
          const pct = getHostSignalPercent(host);
          if (pct !== null) return `${pct}%`;
          return '—';
        },
      },
      {
        key: 'active',
        label: 'Status',
        sortValue: (host) => (host.active ? 1 : 0),
        searchValue: (host) => (host.active ? 'Active' : 'Offline'),
        render: (host) => (
          <StatusPill tone={host.active ? 'emerald' : 'slate'} dot>
            {host.active ? 'Active' : 'Offline'}
          </StatusPill>
        ),
      },
      {
        key: 'last_seen',
        label: 'Last Seen',
        sortValue: (host) =>
          host.active ? Number.MAX_SAFE_INTEGER : host.last_seen > 0 ? host.last_seen : null,
        searchValue: (host) =>
          host.active
            ? 'Active now'
            : host.last_seen > 0
              ? `${formatRelativeTime(host.last_seen)} ${formatTimestamp(host.last_seen, true)}`
              : 'Not seen active',
        cellClassName: 'font-mono whitespace-nowrap tabular-nums',
        render: (host) => (
          <span
            title={
              host.last_seen > 0
                ? formatTimestamp(host.last_seen, true)
                : 'Not yet observed active by fritz-dashboard'
            }
          >
            {host.active ? (
              <span className="text-emerald-600 dark:text-emerald-400">Active now</span>
            ) : host.last_seen > 0 ? (
              <span className="text-slate-500 dark:text-slate-400">
                {formatRelativeTime(host.last_seen)}
              </span>
            ) : (
              <span className="text-slate-400 dark:text-slate-500">Not seen active</span>
            )}
          </span>
        ),
      },
    ],
    [onOpenDevice],
  );

  const transitionColumns = useMemo<DataTableColumn<TransitionRow>[]>(
    () => [
      {
        key: 'ts',
        label: 'Timestamp',
        sortValue: (t) => t.ts,
        searchValue: (t) => formatTimestamp(t.ts, true),
        cellClassName:
          'font-mono text-[11px] whitespace-nowrap text-slate-500 tabular-nums dark:text-slate-400',
        render: (t) => formatTimestamp(t.ts, true),
      },
      {
        key: 'state',
        label: 'Event',
        sortValue: (t) => getTransitionMeta(t.state).label,
        searchValue: (t) => `${t.state} ${getTransitionMeta(t.state).label}`,
        render: (t) => {
          const { tone, label } = getTransitionMeta(t.state);
          return (
            <StatusPill tone={tone} dot>
              <ArrowRight className="h-3 w-3" />
              {label}
            </StatusPill>
          );
        },
      },
      {
        key: 'name',
        label: 'Device',
        sortValue: (t) => t.name || t.mac || '',
        searchValue: (t) => `${t.name} ${t.mac}`,
        render: (t) =>
          t.mac ? (
            <button
              type="button"
              onClick={() => onOpenDevice(t.mac)}
              className="cursor-pointer text-left font-medium text-cyan-700 hover:underline dark:text-cyan-300"
            >
              {t.name || t.mac}
            </button>
          ) : (
            <span className="font-medium text-slate-900 dark:text-slate-100">
              {t.name || t.mac || '—'}
            </span>
          ),
      },
      {
        key: 'details',
        label: 'Interface / Details',
        sortValue: (t) => [t.interface, t.details].filter(Boolean).join(' ') || null,
        searchValue: (t) => [t.interface, t.details].filter(Boolean).join(' '),
        render: (t) => {
          const showInterface =
            Boolean(t.interface) &&
            (!t.details ||
              (t.details !== t.interface &&
                !t.details.toLowerCase().includes(t.interface.toLowerCase())));
          if (!showInterface && !t.details) {
            return <span className="text-slate-400 dark:text-slate-500">—</span>;
          }
          return (
            <div className="flex flex-wrap items-center gap-2 text-slate-600 dark:text-slate-400">
              {showInterface ? <span>{t.interface}</span> : null}
              {t.details ? <span className="text-[11px]">{t.details}</span> : null}
            </div>
          );
        },
      },
    ],
    [onOpenDevice],
  );

  if (loading && !data) {
    return <PageSkeleton cards={2} charts={2} />;
  }

  if (error && !data) {
    return <ErrorBanner message={error} onRetry={() => void load()} />;
  }

  if (!data) return null;

  const filterChips: Array<{ id: HostFilter; label: string }> = [
    { id: 'all', label: 'All' },
    { id: 'active', label: 'Active' },
    { id: 'lan', label: 'LAN' },
    { id: 'wifi', label: 'Wi-Fi' },
    { id: 'guest', label: 'Guest' },
    { id: 'vpn', label: 'VPN' },
  ];

  return (
    <div className="space-y-6">
      {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}

      {/* Mesh Topology */}
      <Card>
        <CardHeader
          title="Mesh Topology"
          subtitle="Hierarchical FRITZ!Mesh view (Master → Repeaters → Clients)"
          icon={<Network className="h-4 w-4" />}
        />
        <MeshTopologySvg
          available={data.topology.available}
          nodes={data.topology.nodes}
          links={data.topology.links}
          hosts={data.hosts}
          onOpenDevice={onOpenDevice}
          onOpenSystem={() => onNavigate('/system')}
        />
      </Card>

      {/* Active Clients Presence History */}
      <Card>
        <CardHeader
          title="Active Clients Presence History"
          subtitle={`Range: ${range} · ${bucketLabelForRange(range)} buckets`}
          icon={<Users className="h-4 w-4" />}
        />
        <div className="p-4">
          {bucketedPresence.length === 0 ? (
            <EmptyState compact title="No presence history recorded in selected range" />
          ) : (
            <EChart option={presenceOption} height={255} />
          )}
        </div>
      </Card>

      {/* LAN Ethernet & DHCP Summary */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader
            title="LAN Ethernet"
            subtitle="Port states and aggregate interface counters"
            icon={<Cable className="h-4 w-4" />}
          />
          <div className="space-y-4 p-5">
            <div className="grid grid-cols-2 gap-3 text-xs sm:grid-cols-4">
              <div className="rounded-lg border border-slate-200 bg-slate-50 p-3 dark:border-slate-800 dark:bg-slate-800/40">
                <div className="text-[11px] text-slate-500 dark:text-slate-400">RX Bytes</div>
                <div className="mt-1 font-mono font-semibold text-cyan-600 tabular-nums dark:text-cyan-400">
                  {formatBytes(data.lan.bytes_rx)}
                </div>
              </div>
              <div className="rounded-lg border border-slate-200 bg-slate-50 p-3 dark:border-slate-800 dark:bg-slate-800/40">
                <div className="text-[11px] text-slate-500 dark:text-slate-400">TX Bytes</div>
                <div className="mt-1 font-mono font-semibold text-emerald-600 tabular-nums dark:text-emerald-400">
                  {formatBytes(data.lan.bytes_tx)}
                </div>
              </div>
              <div className="rounded-lg border border-slate-200 bg-slate-50 p-3 dark:border-slate-800 dark:bg-slate-800/40">
                <div className="text-[11px] text-slate-500 dark:text-slate-400">RX Errors</div>
                <div
                  className={`mt-1 font-mono font-semibold tabular-nums ${
                    (data.lan.errors_rx ?? 0) > 0
                      ? 'text-rose-600 dark:text-rose-400'
                      : 'text-slate-900 dark:text-slate-100'
                  }`}
                >
                  {formatNumber(data.lan.errors_rx)}
                </div>
              </div>
              <div className="rounded-lg border border-slate-200 bg-slate-50 p-3 dark:border-slate-800 dark:bg-slate-800/40">
                <div className="text-[11px] text-slate-500 dark:text-slate-400">TX Errors</div>
                <div
                  className={`mt-1 font-mono font-semibold tabular-nums ${
                    (data.lan.errors_tx ?? 0) > 0
                      ? 'text-rose-600 dark:text-rose-400'
                      : 'text-slate-900 dark:text-slate-100'
                  }`}
                >
                  {formatNumber(data.lan.errors_tx)}
                </div>
              </div>
            </div>

            {data.lan.ports.length > 0 ? (
              <div className="overflow-hidden rounded-lg border border-slate-200 dark:border-slate-800">
                <DataTable
                  bare
                  compact
                  title="Ethernet Ports"
                  searchPlaceholder="Search ports…"
                  rows={data.lan.ports}
                  columns={lanPortColumns}
                  rowKey={(port) => `${port.index}-${port.name}`}
                  defaultSort={{ key: 'name', dir: 'asc' }}
                  emptyTitle="No LAN ports reported"
                />
              </div>
            ) : (
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Per-port Ethernet details are not exposed by this FRITZ!Box model.
              </p>
            )}
          </div>
        </Card>

        <Card>
          <CardHeader
            title="DHCP Server"
            subtitle="Local address pool configuration (read-only)"
            icon={<Server className="h-4 w-4" />}
            action={
              <StatusPill tone={data.dhcp.enabled ? 'emerald' : 'slate'} dot>
                {data.dhcp.enabled ? 'Enabled' : 'Disabled'}
              </StatusPill>
            }
          />
          <dl className="grid grid-cols-1 gap-4 p-5 text-sm sm:grid-cols-2">
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">Pool Range</dt>
              <dd className="mt-1 font-mono text-xs font-medium text-slate-900 tabular-nums dark:text-slate-100">
                {data.dhcp.min_ip || '—'} – {data.dhcp.max_ip || '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">Subnet Mask</dt>
              <dd className="mt-1 font-mono text-xs font-medium text-slate-900 tabular-nums dark:text-slate-100">
                {data.dhcp.subnet_mask || '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">Gateway</dt>
              <dd className="mt-1 font-mono text-xs font-medium text-slate-900 tabular-nums dark:text-slate-100">
                {data.dhcp.gateway || '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">Local Domain</dt>
              <dd className="mt-1 font-mono text-xs font-medium text-slate-900 tabular-nums dark:text-slate-100">
                {data.dhcp.domain || '—'}
              </dd>
            </div>
          </dl>
        </Card>
      </div>

      {/* Hosts Inventory Table */}
      <DataTable
        title="Hosts Inventory"
        subtitle={`${data.hosts.length} known hosts`}
        searchPlaceholder="Search host, IP, MAC, status…"
        rows={filteredHosts}
        columns={hostColumns}
        rowKey={(host) => `${host.mac}-${host.ip}`}
        defaultSort={{ key: 'active', dir: 'desc' }}
        onRowClick={(host) => {
          if (host.mac) onOpenDevice(host.mac);
        }}
        maxHeightClassName="max-h-[520px]"
        emptyTitle="No matching hosts found"
        headerExtra={
          <button
            type="button"
            onClick={() => onNavigate('/devices')}
            className="cursor-pointer rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-cyan-700 transition hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-cyan-300 dark:hover:bg-slate-800"
          >
            Open Devices tab →
          </button>
        }
        filterBar={
          <div className="flex flex-wrap items-center gap-1.5">
            {filterChips.map((chip) => {
              const active = filter === chip.id;
              return (
                <button
                  key={chip.id}
                  type="button"
                  onClick={() => setFilter(chip.id)}
                  className={`cursor-pointer rounded-full border px-3 py-1 text-xs font-medium transition ${
                    active
                      ? 'border-cyan-500/40 bg-cyan-500/15 text-cyan-700 dark:text-cyan-300'
                      : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:bg-slate-800'
                  }`}
                >
                  {chip.label}
                </button>
              );
            })}
          </div>
        }
      />

      {/* Online / Offline Transitions Timeline */}
      <DataTable
        title="Online / Offline Transitions"
        subtitle="Recent client connect and disconnect events"
        searchPlaceholder="Search transitions…"
        rows={data.transitions}
        columns={transitionColumns}
        rowKey={(t, idx) => `${t.ts}-${t.mac}-${idx}`}
        defaultSort={{ key: 'ts', dir: 'desc' }}
        onRowClick={(t) => {
          if (t.mac) onOpenDevice(t.mac);
        }}
        maxHeightClassName="max-h-[420px]"
        emptyTitle="No client transitions recorded yet"
      />
    </div>
  );
}
