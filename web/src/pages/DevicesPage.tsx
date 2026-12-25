import { useCallback, useMemo, useState } from 'react';
import {
  Activity,
  Laptop,
  Network,
  Router,
  Shield,
  Wifi,
  WifiOff,
} from 'lucide-react';
import { api } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import type { DevicesListHost, DevicesResponse } from '../types/api';
import {
  formatRelativeTime,
  formatTimestamp,
  normalizeBandLabel,
} from '../utils/format';
import { ipv4ToNumber } from '../utils/table';
import {
  classifyHost,
  getHostSignalDbm,
  getHostSignalPercent,
  getHostSignalSortScore,
  isWifiHost,
} from '../utils/hosts';
import { isMasterRole } from '../utils/meshLayout';
import { useSseReload } from '../hooks/useSseReload';
import type { RoutePath } from '../components/AppShell';
import { DataTable, type DataTableColumn } from '../components/DataTable';
import { SignalBars } from '../components/SignalBars';
import { ErrorBanner, PageSkeleton, StatusPill } from '../components/StateBlocks';

interface DevicesPageProps {
  revisions: StreamRevisions;
  onOpenDevice: (mac: string) => void;
  onNavigate: (path: RoutePath, section?: string) => void;
}

type DeviceFilter = 'all' | 'active' | 'offline' | 'lan' | 'wifi' | 'guest' | 'vpn' | 'guest_vpn';
type DeviceSortKey =
  | 'name'
  | 'status'
  | 'ip'
  | 'connection'
  | 'via'
  | 'speed'
  | 'signal'
  | 'last_seen';

function connectionLabel(host: DevicesListHost): string {
  if (isWifiHost(host)) return 'Wi-Fi';
  const iface = (host.interface || '').trim();
  if (!iface) return 'LAN';
  return iface;
}

export function DevicesPage({ revisions, onOpenDevice, onNavigate }: DevicesPageProps) {
  const [data, setData] = useState<DevicesResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [filter, setFilter] = useState<DeviceFilter>('all');

  const load = useCallback(async (signal?: AbortSignal, background = false) => {
    try {
      const res = await api.devices(signal, background);
      setData(res);
      setError(null);
    } catch (err) {
      if (signal?.aborted) return;
      setError(err instanceof Error ? err.message : 'Failed to load devices inventory.');
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, []);

  const revSum = revisions.clients + revisions.wlan;
  useSseReload(load, revSum);

  const hosts = useMemo(() => data?.hosts ?? [], [data?.hosts]);

  const summary = useMemo(() => {
    let active = 0;
    let lan = 0;
    let wifi = 0;
    let guest = 0;
    let vpn = 0;
    let activeLan = 0;
    let activeWifi = 0;
    let activeGuest = 0;
    let activeVpn = 0;
    for (const h of hosts) {
      if (h.active) active += 1;
      const category = classifyHost(h);
      if (category === 'lan') {
        lan += 1;
        if (h.active) activeLan += 1;
      } else if (category === 'wifi') {
        wifi += 1;
        if (h.active) activeWifi += 1;
      } else if (category === 'guest') {
        guest += 1;
        if (h.active) activeGuest += 1;
      } else if (category === 'vpn') {
        vpn += 1;
        if (h.active) activeVpn += 1;
      }
    }
    return {
      total: hosts.length,
      active,
      offline: Math.max(0, hosts.length - active),
      lan,
      wifi,
      guest,
      vpn,
      activeLan,
      activeWifi,
      activeGuest,
      activeVpn,
    };
  }, [hosts]);

  const filteredRows = useMemo(() => {
    switch (filter) {
      case 'active':
        return hosts.filter((h) => h.active);
      case 'offline':
        return hosts.filter((h) => !h.active);
      case 'lan':
        return hosts.filter((h) => classifyHost(h) === 'lan');
      case 'wifi':
        return hosts.filter((h) => classifyHost(h) === 'wifi');
      case 'guest':
        return hosts.filter((h) => classifyHost(h) === 'guest');
      case 'vpn':
        return hosts.filter((h) => classifyHost(h) === 'vpn');
      case 'guest_vpn':
        return hosts.filter((h) => {
          const category = classifyHost(h);
          return category === 'guest' || category === 'vpn';
        });
      default:
        return hosts;
    }
  }, [hosts, filter]);

  const columns = useMemo<DataTableColumn<DevicesListHost, DeviceSortKey>[]>(
    () => [
      {
        key: 'name',
        label: 'Device / MAC',
        sortValue: (row) => (row.name || row.mac).toLowerCase(),
        searchValue: (row) => `${row.name} ${row.mac}`,
        render: (row) => (
          <div className="min-w-0">
            {row.mac ? (
              <button
                type="button"
                onClick={() => onOpenDevice(row.mac)}
                className="block max-w-[240px] cursor-pointer truncate text-left font-medium text-cyan-700 hover:underline dark:text-cyan-300"
              >
                {row.name || row.mac}
              </button>
            ) : (
              <span className="block max-w-[240px] truncate text-left font-medium text-slate-700 dark:text-slate-200">
                {row.name || 'Unknown Device'}
              </span>
            )}
            <div className="font-mono text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
              {row.mac || '—'}
            </div>
          </div>
        ),
      },
      {
        key: 'status',
        label: 'Status',
        sortValue: (row) => (row.active ? 1 : 0),
        searchValue: (row) => (row.active ? 'active online' : 'offline inactive'),
        render: (row) => (
          <StatusPill tone={row.active ? 'emerald' : 'slate'} dot>
            {row.active ? 'Active' : 'Offline'}
          </StatusPill>
        ),
      },
      {
        key: 'ip',
        label: 'IP Address',
        sortValue: (row) => ipv4ToNumber(row.ip || ''),
        searchValue: (row) => row.ip || '',
        cellClassName: 'font-mono whitespace-nowrap tabular-nums text-slate-700 dark:text-slate-300',
        render: (row) => row.ip || '—',
      },
      {
        key: 'connection',
        label: 'Connection',
        sortValue: (row) =>
          `${connectionLabel(row)} ${row.band ? normalizeBandLabel(row.band) : ''} ${
            row.guest ? 'Guest' : ''
          } ${row.vpn ? 'VPN' : ''}`.trim(),
        searchValue: (row) => {
          const wifi = isWifiHost(row);
          const bandLabel = row.band ? normalizeBandLabel(row.band) : '';
          return `${row.interface} ${wifi ? 'wi-fi wifi wlan' : 'lan wired ethernet'} ${
            row.band
          } ${bandLabel} ${row.guest ? 'guest' : ''} ${row.vpn ? 'vpn' : ''}`;
        },
        render: (row) => {
          const wifi = isWifiHost(row);
          const label = connectionLabel(row);
          return (
            <div className="flex flex-wrap items-center gap-1.5">
              <StatusPill tone={wifi ? 'emerald' : 'cyan'}>{label}</StatusPill>
              {row.band ? (
                <StatusPill tone="slate">{normalizeBandLabel(row.band)}</StatusPill>
              ) : null}
              {row.guest ? <StatusPill tone="amber">Guest</StatusPill> : null}
              {row.vpn ? <StatusPill tone="slate">VPN</StatusPill> : null}
            </div>
          );
        },
      },
      {
        key: 'via',
        label: 'Connected Via',
        sortValue: (row) => {
          const val = (row.via_name || row.via_mac || '').trim();
          return val ? val.toLowerCase() : null;
        },
        searchValue: (row) => {
          const hops = row.hop_count ?? 0;
          const hopText = hops >= 2 ? `${hops} hops multi-hop` : hops === 1 ? '1 hop direct' : '';
          return `${row.via_name ?? ''} ${row.via_mac ?? ''} ${row.via_role ?? ''} ${hopText}`;
        },
        render: (row) => {
          const viaName = row.via_name || row.via_mac;
          if (!viaName) {
            return <span className="text-slate-400 dark:text-slate-500">—</span>;
          }
          const isMaster = isMasterRole(row.via_role ?? '');
          const hopCount = row.hop_count ?? 0;
          return (
            <div className="flex flex-wrap items-center gap-1.5">
              {isMaster ? (
                <button
                  type="button"
                  onClick={() => onNavigate('/system')}
                  className="inline-flex max-w-[180px] cursor-pointer items-center gap-1 truncate text-left font-medium text-cyan-700 hover:underline dark:text-cyan-300"
                >
                  <Router className="h-3.5 w-3.5 shrink-0" />
                  <span className="truncate">{viaName}</span>
                </button>
              ) : row.via_mac ? (
                <button
                  type="button"
                  onClick={() => onOpenDevice(row.via_mac!)}
                  className="inline-flex max-w-[180px] cursor-pointer items-center gap-1 truncate text-left font-medium text-cyan-700 hover:underline dark:text-cyan-300"
                >
                  <span className="truncate">{viaName}</span>
                </button>
              ) : (
                <span className="inline-flex max-w-[180px] items-center gap-1 truncate font-medium text-slate-700 dark:text-slate-300">
                  <span className="truncate">{viaName}</span>
                </span>
              )}
              {hopCount >= 2 ? (
                <StatusPill tone="amber" className="px-2 py-0 text-[11px]">
                  {hopCount} hops
                </StatusPill>
              ) : null}
            </div>
          );
        },
      },
      {
        key: 'speed',
        label: 'Link Speed',
        align: 'right',
        sortValue: (row) => (row.speed_mbps > 0 ? row.speed_mbps : null),
        searchValue: (row) => {
          const base = row.speed_mbps > 0 ? `${row.speed_mbps} mbit/s` : '';
          const effRx = row.effective_rx_mbps ?? 0;
          const effTx = row.effective_tx_mbps ?? 0;
          const eff = effRx > 0 || effTx > 0 ? `effective ${effRx} ${effTx} mbit/s` : '';
          return `${base} ${eff}`;
        },
        cellClassName: 'whitespace-nowrap',
        render: (row) => {
          const hopCount = row.hop_count ?? 0;
          const effRx = row.effective_rx_mbps ?? 0;
          const effTx = row.effective_tx_mbps ?? 0;
          const showEffective = hopCount >= 2 && (effRx > 0 || effTx > 0);
          return (
            <div className="font-mono tabular-nums">
              <div className="text-slate-700 dark:text-slate-200">
                {row.speed_mbps > 0 ? `${row.speed_mbps} Mbit/s` : '—'}
              </div>
              {showEffective ? (
                <div
                  className="text-[10px] text-amber-600 dark:text-amber-400"
                  title="Estimated effective end-to-end bottleneck across mesh hops"
                >
                  eff. ↓ {effRx > 0 ? effRx : '—'} / ↑ {effTx > 0 ? effTx : '—'}
                </div>
              ) : null}
            </div>
          );
        },
      },
      {
        key: 'signal',
        label: 'Signal',
        align: 'right',
        sortValue: (row) => getHostSignalSortScore(row),
        searchValue: (row) => {
          const pct = getHostSignalPercent(row);
          const dbm = getHostSignalDbm(row);
          return `${pct !== null ? `${pct}%` : ''} ${dbm !== null ? `${dbm} dbm` : ''}`;
        },
        cellClassName: 'whitespace-nowrap',
        render: (row) => {
          const pct = getHostSignalPercent(row);
          const dbm = getHostSignalDbm(row);
          if (pct === null && dbm === null) {
            return <span className="text-slate-400 dark:text-slate-500">—</span>;
          }
          return (
            <div className="inline-flex flex-col items-end font-mono tabular-nums">
              {pct !== null ? (
                <div className="inline-flex items-center gap-1.5 text-slate-700 dark:text-slate-200">
                  <SignalBars percent={pct} />
                  <span>{pct}%</span>
                </div>
              ) : null}
              {dbm !== null ? (
                <span className={pct !== null ? 'text-[10px] text-slate-500 dark:text-slate-400' : 'text-slate-700 dark:text-slate-200'}>
                  {dbm} dBm
                </span>
              ) : null}
            </div>
          );
        },
      },
      {
        key: 'last_seen',
        label: 'Last Seen',
        align: 'right',
        sortValue: (row) =>
          row.active ? Number.MAX_SAFE_INTEGER : row.last_seen > 0 ? row.last_seen : null,
        searchValue: (row) =>
          row.active
            ? 'active now online'
            : row.last_seen > 0
              ? `${formatRelativeTime(row.last_seen)} ${formatTimestamp(row.last_seen, true)}`
              : '',
        cellClassName: 'whitespace-nowrap tabular-nums',
        render: (row) => {
          if (row.active) {
            return (
              <span className="font-medium text-emerald-600 dark:text-emerald-400">
                Active now
              </span>
            );
          }
          if (row.last_seen > 0) {
            return (
              <span
                className="font-mono text-slate-500 dark:text-slate-400"
                title={formatTimestamp(row.last_seen, true)}
              >
                {formatRelativeTime(row.last_seen)}
              </span>
            );
          }
          return <span className="text-slate-400 dark:text-slate-500">—</span>;
        },
      },
    ],
    [onNavigate, onOpenDevice],
  );

  if (loading && !data) {
    return <PageSkeleton cards={6} charts={1} />;
  }

  if (error && !data) {
    return <ErrorBanner message={error} onRetry={() => void load()} />;
  }

  const toggleFilter = (target: DeviceFilter) => {
    setFilter((prev) => (prev === target && target !== 'all' ? 'all' : target));
  };

  const kpiCards: Array<{
    id: DeviceFilter;
    label: string;
    value: number;
    hint: string;
    activeHint?: string;
    icon: typeof Laptop;
    activeClass: string;
    valueClass: string;
    isActive: boolean;
  }> = [
    {
      id: 'all',
      label: 'Total',
      value: summary.total,
      hint: 'All known hosts',
      icon: Laptop,
      activeClass: 'border-cyan-500 ring-1 ring-cyan-500/30 dark:border-cyan-400',
      valueClass: 'text-slate-900 dark:text-slate-100',
      isActive: filter === 'all',
    },
    {
      id: 'active',
      label: 'Active',
      value: summary.active,
      hint: 'Connected now',
      icon: Activity,
      activeClass: 'border-emerald-500 ring-1 ring-emerald-500/30 dark:border-emerald-400',
      valueClass: 'text-emerald-600 dark:text-emerald-400',
      isActive: filter === 'active',
    },
    {
      id: 'offline',
      label: 'Offline',
      value: summary.offline,
      hint: 'Previously seen',
      icon: WifiOff,
      activeClass: 'border-cyan-500 ring-1 ring-cyan-500/30 dark:border-cyan-400',
      valueClass: 'text-slate-600 dark:text-slate-300',
      isActive: filter === 'offline',
    },
    {
      id: 'lan',
      label: 'LAN',
      value: summary.lan,
      hint: 'Wired Ethernet',
      activeHint: `${summary.activeLan} active`,
      icon: Network,
      activeClass: 'border-cyan-500 ring-1 ring-cyan-500/30 dark:border-cyan-400',
      valueClass: 'text-cyan-600 dark:text-cyan-400',
      isActive: filter === 'lan',
    },
    {
      id: 'wifi',
      label: 'Wi-Fi',
      value: summary.wifi,
      hint: 'Wireless stations',
      activeHint: `${summary.activeWifi} active`,
      icon: Wifi,
      activeClass: 'border-emerald-500 ring-1 ring-emerald-500/30 dark:border-emerald-400',
      valueClass: 'text-emerald-600 dark:text-emerald-400',
      isActive: filter === 'wifi',
    },
    {
      id: 'guest_vpn',
      label: 'Guest / VPN',
      value: summary.guest + summary.vpn,
      hint: `Guest ${summary.guest} · VPN ${summary.vpn}`,
      activeHint: `${summary.activeGuest + summary.activeVpn} active`,
      icon: Shield,
      activeClass: 'border-cyan-500 ring-1 ring-cyan-500/30 dark:border-cyan-400',
      valueClass: 'text-amber-600 dark:text-amber-400',
      isActive: filter === 'guest_vpn' || filter === 'guest' || filter === 'vpn',
    },
  ];

  const filterChips: Array<{ id: DeviceFilter; label: string; count: number }> = [
    { id: 'all', label: 'All', count: summary.total },
    { id: 'active', label: 'Active', count: summary.active },
    { id: 'offline', label: 'Offline', count: summary.offline },
    { id: 'lan', label: 'LAN', count: summary.lan },
    { id: 'wifi', label: 'Wi-Fi', count: summary.wifi },
    { id: 'guest', label: 'Guest', count: summary.guest },
    { id: 'vpn', label: 'VPN', count: summary.vpn },
  ];

  return (
    <div className="space-y-6">
      {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}

      {/* Summary KPI quick-filter strip */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-6">
        {kpiCards.map((card) => {
          const Icon = card.icon;
          return (
            <button
              key={card.id}
              type="button"
              onClick={() => toggleFilter(card.id)}
              aria-pressed={card.isActive}
              className={`cursor-pointer rounded-xl border bg-white p-4 text-left shadow-xs transition dark:bg-slate-900 ${
                card.isActive
                  ? card.activeClass
                  : 'border-slate-200 hover:border-cyan-500/40 dark:border-slate-800 dark:hover:border-cyan-400/40'
              }`}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
                  {card.label}
                </span>
                <Icon className="h-4 w-4 shrink-0 text-slate-400" />
              </div>
              <div className="mt-2 flex items-baseline justify-between gap-2">
                <span className={`text-2xl font-bold tabular-nums ${card.valueClass}`}>
                  {card.value}
                </span>
                {card.activeHint ? (
                  <span className="text-[11px] font-medium text-emerald-600 tabular-nums dark:text-emerald-400">
                    {card.activeHint}
                  </span>
                ) : null}
              </div>
              <div className="mt-1 truncate text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
                {card.hint}
              </div>
            </button>
          );
        })}
      </div>

      {/* Devices table with integrated filter chips, full-row search, and sortable columns */}
      <DataTable
        title="Network Devices"
        subtitle="Unified inventory of active and offline clients with mesh uplink paths"
        icon={<Laptop className="h-4 w-4" />}
        searchPlaceholder="Search name, MAC, IP, band, via…"
        rows={filteredRows}
        totalCount={hosts.length}
        columns={columns}
        rowKey={(row, idx) => row.mac || `${row.ip}-${row.name}-${idx}`}
        defaultSort={{ key: 'status', dir: 'desc' }}
        onRowClick={(row) => {
          if (row.mac) onOpenDevice(row.mac);
        }}
        emptyTitle="No devices in this filter"
        emptyDescription="Try selecting another quick filter to inspect other network hosts."
        filterBar={
          <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="Device filters">
            {filterChips.map((chip) => {
              const active = filter === chip.id;
              return (
                <button
                  key={chip.id}
                  type="button"
                  onClick={() => setFilter(chip.id)}
                  aria-pressed={active}
                  className={`inline-flex cursor-pointer items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition ${
                    active
                      ? 'border-cyan-500/40 bg-cyan-500/15 text-cyan-700 dark:border-cyan-400/50 dark:text-cyan-300'
                      : 'border-slate-200 bg-slate-50 text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:border-slate-700 dark:bg-slate-800/70 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-slate-100'
                  }`}
                >
                  <span>{chip.label}</span>
                  <span className="font-mono text-[11px] opacity-75 tabular-nums">
                    {chip.count}
                  </span>
                </button>
              );
            })}
          </div>
        }
      />
    </div>
  );
}
