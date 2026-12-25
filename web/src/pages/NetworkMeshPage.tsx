import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowRight,
  ArrowUp,
  ArrowUpDown,
  Cable,
  Network,
  Search,
  Server,
  Users,
} from 'lucide-react';
import type { EChartsCoreOption } from 'echarts/core';
import { api } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import type { NetworkHost, NetworkResponse, TimeRange } from '../types/api';
import {
  formatBytes,
  formatNumber,
  formatRelativeTime,
  formatShortTime,
  formatTimestamp,
} from '../utils/format';
import type { ThemeMode } from '../utils/theme';
import { chartThemeTokens, EChart } from '../components/EChart';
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
type SortField = 'name' | 'ip' | 'interface' | 'speed_mbps' | 'signal' | 'active' | 'last_seen';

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

function ipv4SortKey(ip: string): number {
  const parts = ip.split('.').map((p) => Number.parseInt(p, 10));
  if (parts.length !== 4 || parts.some((n) => !Number.isFinite(n))) return Number.MAX_SAFE_INTEGER;
  return (
    ((parts[0] ?? 0) << 24 >>> 0) +
    ((parts[1] ?? 0) << 16) +
    ((parts[2] ?? 0) << 8) +
    (parts[3] ?? 0)
  );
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
  const [search, setSearch] = useState('');
  const [filter, setFilter] = useState<HostFilter>('all');
  const [sortField, setSortField] = useState<SortField>('active');
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc');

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

  const presenceOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const series = data?.presence_series ?? [];
    return {
      grid: { top: 38, right: 20, bottom: 28, left: 48 },
      tooltip: {
        trigger: 'axis',
        backgroundColor: tokens.tooltipBg,
        borderColor: tokens.tooltipBorder,
        textStyle: { color: tokens.tooltipText, fontSize: 12 },
      },
      legend: { top: 0, textStyle: { color: tokens.muted, fontSize: 11 } },
      xAxis: {
        type: 'category',
        boundaryGap: false,
        data: series.map((p) => formatShortTime(p.ts, range)),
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
          name: 'Total',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.text, width: 2 },
          itemStyle: { color: tokens.text },
          data: series.map((p) => p.total),
        },
        {
          name: 'LAN',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.cyan, width: 1.8 },
          itemStyle: { color: tokens.cyan },
          data: series.map((p) => p.lan),
        },
        {
          name: 'Wi-Fi',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.emerald, width: 1.8 },
          itemStyle: { color: tokens.emerald },
          data: series.map((p) => p.wifi),
        },
        {
          name: 'Guest',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.amber, width: 1.5, type: 'dashed' },
          itemStyle: { color: tokens.amber },
          data: series.map((p) => p.guest),
        },
        {
          name: 'VPN',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.violet, width: 1.5, type: 'dashed' },
          itemStyle: { color: tokens.violet },
          data: series.map((p) => p.vpn),
        },
      ],
    };
  }, [data?.presence_series, range, theme]);

  const toggleSort = (field: SortField) => {
    if (sortField === field) {
      setSortDir((prev) => (prev === 'asc' ? 'desc' : 'asc'));
    } else {
      setSortField(field);
      setSortDir(field === 'name' || field === 'ip' || field === 'interface' ? 'asc' : 'desc');
    }
  };

  const filteredHosts = useMemo(() => {
    const hosts = data?.hosts ?? [];
    const q = search.trim().toLowerCase();

    const filtered = hosts.filter((h) => {
      if (filter === 'active' && !h.active) return false;
      if (filter === 'lan' && !isLanInterface(h)) return false;
      if (filter === 'wifi' && !isWifiInterface(h)) return false;
      if (filter === 'guest' && !isGuestHost(h)) return false;
      if (filter === 'vpn' && !isVpnHost(h)) return false;

      if (!q) return true;
      return (
        h.name.toLowerCase().includes(q) ||
        h.ip.toLowerCase().includes(q) ||
        h.mac.toLowerCase().includes(q) ||
        h.interface.toLowerCase().includes(q) ||
        h.band.toLowerCase().includes(q)
      );
    });

    const mult = sortDir === 'asc' ? 1 : -1;
    return [...filtered].sort((a, b) => {
      switch (sortField) {
        case 'name':
          return a.name.localeCompare(b.name) * mult;
        case 'ip':
          return (ipv4SortKey(a.ip) - ipv4SortKey(b.ip)) * mult;
        case 'interface':
          return `${a.interface} ${a.band}`.localeCompare(`${b.interface} ${b.band}`) * mult;
        case 'speed_mbps':
          return (a.speed_mbps - b.speed_mbps) * mult;
        case 'signal': {
          const av = signalSortScore(a);
          const bv = signalSortScore(b);
          if (av === null && bv === null) return 0;
          if (av === null) return 1;
          if (bv === null) return -1;
          return (av - bv) * mult;
        }
        case 'active':
          return (Number(a.active) - Number(b.active)) * mult || a.name.localeCompare(b.name);
        case 'last_seen':
          return (a.last_seen - b.last_seen) * mult;
      }
    });
  }, [data?.hosts, search, filter, sortField, sortDir]);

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

  const renderSortIcon = (field: SortField) => {
    if (sortField !== field) return <ArrowUpDown className="h-3 w-3 opacity-40" />;
    return sortDir === 'asc' ? (
      <ArrowUp className="h-3 w-3 text-cyan-500" />
    ) : (
      <ArrowDown className="h-3 w-3 text-cyan-500" />
    );
  };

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
          subtitle={`Range: ${range}`}
          icon={<Users className="h-4 w-4" />}
        />
        <div className="p-4">
          {data.presence_series.length === 0 ? (
            <EmptyState compact title="No presence history recorded in selected range" />
          ) : (
            <EChart option={presenceOption} height={240} />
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
                    data.lan.errors_rx > 0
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
                    data.lan.errors_tx > 0
                      ? 'text-rose-600 dark:text-rose-400'
                      : 'text-slate-900 dark:text-slate-100'
                  }`}
                >
                  {formatNumber(data.lan.errors_tx)}
                </div>
              </div>
            </div>

            {data.lan.ports.length > 0 ? (
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {data.lan.ports.map((port) => {
                  const up = port.status.toLowerCase() === 'up' || port.status.toLowerCase().includes('connect');
                  return (
                    <div
                      key={`${port.index}-${port.name}`}
                      className="flex items-center justify-between rounded-lg border border-slate-200 px-3 py-2 text-xs dark:border-slate-800"
                    >
                      <div>
                        <div className="font-semibold text-slate-900 dark:text-slate-100">
                          {port.name || `LAN ${port.index}`}
                        </div>
                        <div className="font-mono text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
                          {port.max_bit_rate > 0 ? `${port.max_bit_rate} Mbit/s` : '—'}
                          {port.duplex_mode ? ` · ${port.duplex_mode}` : ''}
                        </div>
                      </div>
                      <StatusPill tone={up ? 'emerald' : 'slate'} dot>
                        {port.status || (port.enabled ? 'Enabled' : 'Disabled')}
                      </StatusPill>
                    </div>
                  );
                })}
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
              <dd className="mt-1 font-mono text-xs font-medium text-slate-900 dark:text-slate-100">
                {data.dhcp.domain || '—'}
              </dd>
            </div>
          </dl>
        </Card>
      </div>

      {/* Hosts Inventory Table */}
      <Card>
        <CardHeader
          title="Hosts Inventory"
          subtitle={`${filteredHosts.length} of ${data.hosts.length} hosts shown`}
          action={
            <div className="relative">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search host, IP, MAC…"
                className="w-52 rounded-lg border border-slate-200 bg-slate-50 py-1.5 pr-3 pl-8 text-xs text-slate-900 placeholder:text-slate-400 focus:border-cyan-500 focus:outline-none sm:w-64 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
          }
        />

        {/* Filter chips */}
        <div className="flex flex-wrap items-center gap-1.5 border-b border-slate-200 px-5 py-3 dark:border-slate-800">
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

        {filteredHosts.length === 0 ? (
          <EmptyState compact title="No matching hosts found" />
        ) : (
          <div className="max-h-[520px] overflow-auto">
            <table className="w-full text-left text-xs">
              <thead className="sticky top-0 z-10 bg-slate-100 text-[11px] font-semibold tracking-wide text-slate-500 uppercase dark:bg-slate-800 dark:text-slate-400">
                <tr>
                  {(
                    [
                      ['name', 'Name / MAC'],
                      ['ip', 'IP Address'],
                      ['interface', 'Interface'],
                      ['speed_mbps', 'Link Speed'],
                      ['signal', 'Signal'],
                      ['active', 'Status'],
                      ['last_seen', 'Last Seen'],
                    ] as Array<[SortField, string]>
                  ).map(([field, label]) => (
                    <th key={field} className="px-4 py-2.5 first:pl-5 last:pr-5">
                      <button
                        type="button"
                        onClick={() => toggleSort(field)}
                        className="inline-flex cursor-pointer items-center gap-1 hover:text-slate-900 dark:hover:text-slate-100"
                      >
                        {label}
                        {renderSortIcon(field)}
                      </button>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
                {filteredHosts.map((host) => (
                  <tr
                    key={`${host.mac}-${host.ip}`}
                    className="hover:bg-slate-50 dark:hover:bg-slate-800/40"
                  >
                    <td className="py-2.5 pr-4 pl-5">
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
                    </td>
                    <td className="px-4 py-2.5 font-mono tabular-nums">{host.ip || '—'}</td>
                    <td className="px-4 py-2.5">
                      <div className="flex flex-wrap items-center gap-1">
                        <StatusPill tone={isWifiInterface(host) ? 'emerald' : 'cyan'}>
                          {host.interface || '—'}
                        </StatusPill>
                        {host.band ? (
                          <span className="text-[11px] text-slate-500 dark:text-slate-400">
                            {host.band}
                          </span>
                        ) : null}
                        {isGuestHost(host) ? <StatusPill tone="amber">Guest</StatusPill> : null}
                        {isVpnHost(host) ? <StatusPill tone="slate">VPN</StatusPill> : null}
                      </div>
                    </td>
                    <td className="px-4 py-2.5 font-mono tabular-nums">
                      {host.speed_mbps > 0 ? `${host.speed_mbps} Mbit/s` : '—'}
                    </td>
                    <td className="px-4 py-2.5 font-mono tabular-nums">
                      {(() => {
                        const dbm = getHostSignalDbm(host);
                        if (dbm !== null) return `${dbm} dBm`;
                        const pct = getHostSignalPercent(host);
                        if (pct !== null) return `${pct}%`;
                        return '—';
                      })()}
                    </td>
                    <td className="px-4 py-2.5">
                      <StatusPill tone={host.active ? 'emerald' : 'slate'} dot>
                        {host.active ? 'Active' : 'Offline'}
                      </StatusPill>
                    </td>
                    <td
                      className="py-2.5 pr-5 pl-4 font-mono whitespace-nowrap tabular-nums"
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
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      {/* Online / Offline Transitions Timeline */}
      <Card>
        <CardHeader
          title="Online / Offline Transitions"
          subtitle="Recent client connect and disconnect events"
        />
        {data.transitions.length === 0 ? (
          <EmptyState compact title="No client transitions recorded yet" />
        ) : (
          <ul className="divide-y divide-slate-200 dark:divide-slate-800">
            {data.transitions.slice(0, 30).map((t, idx) => {
              const lower = t.state.toLowerCase();
              const isOnline = lower === 'online' || lower === 'connected';
              const isOffline = lower === 'offline' || lower === 'disconnected';
              const isIpChange = lower === 'ip_change';
              const isIfaceChange = lower === 'iface_change';
              const tone = isOnline
                ? 'emerald'
                : isOffline
                  ? 'rose'
                  : isIpChange
                    ? 'cyan'
                    : isIfaceChange
                      ? 'amber'
                      : 'slate';
              const label = isOnline
                ? 'Online'
                : isOffline
                  ? 'Offline'
                  : isIpChange
                    ? 'IP changed'
                    : isIfaceChange
                      ? 'Interface changed'
                      : t.state;
              const showInterface =
                Boolean(t.interface) &&
                (!t.details ||
                  (t.details !== t.interface &&
                    !t.details.toLowerCase().includes(t.interface.toLowerCase())));
              return (
                <li
                  key={`${t.ts}-${t.mac}-${idx}`}
                  className="flex flex-wrap items-center justify-between gap-2 px-5 py-3 text-xs"
                >
                  <div className="flex min-w-0 items-center gap-3">
                    <StatusPill tone={tone} dot>
                      <ArrowRight className="h-3 w-3" />
                      {label}
                    </StatusPill>
                    <div className="min-w-0">
                      {t.mac ? (
                        <button
                          type="button"
                          onClick={() => onOpenDevice(t.mac)}
                          className="cursor-pointer font-medium text-cyan-700 hover:underline dark:text-cyan-300"
                        >
                          {t.name || t.mac}
                        </button>
                      ) : (
                        <span className="font-medium text-slate-900 dark:text-slate-100">
                          {t.name || t.mac}
                        </span>
                      )}
                      {showInterface ? (
                        <span className="ml-2 text-slate-500 dark:text-slate-400">
                          {t.interface}
                        </span>
                      ) : null}
                      {t.details ? (
                        <span className="ml-2 text-[11px] text-slate-500 dark:text-slate-400">
                          {t.details}
                        </span>
                      ) : null}
                    </div>
                  </div>
                  <span className="font-mono text-[11px] whitespace-nowrap text-slate-500 tabular-nums dark:text-slate-400">
                    {formatTimestamp(t.ts, true)}
                  </span>
                </li>
              );
            })}
          </ul>
        )}
      </Card>
    </div>
  );
}
