import { useCallback, useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  Clock,
  History,
  Laptop,
  Network,
  Radio,
  Router,
  Shield,
  Signal,
  Wifi,
} from 'lucide-react';
import { api, ApiError } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import type {
  DeviceDetailResponse,
  DeviceIPHistoryEntry,
  DeviceMeshChild,
  DeviceMeshPathHop,
  DeviceMeshPeer,
} from '../types/api';
import {
  formatDuration,
  formatRelativeTime,
  formatTimestamp,
  normalizeBandLabel,
} from '../utils/format';
import { ipv4ToNumber } from '../utils/table';
import { isMasterRole } from '../utils/meshLayout';
import { getTransitionMeta } from '../utils/transitions';
import { useSseReload } from '../hooks/useSseReload';
import { DataTable, type DataTableColumn } from '../components/DataTable';
import { SignalBars } from '../components/SignalBars';
import {
  Card,
  CardHeader,
  EmptyState,
  ErrorBanner,
  PageSkeleton,
  StatusPill,
} from '../components/StateBlocks';

interface DeviceDetailPageProps {
  mac: string;
  revisions: StreamRevisions;
  onBack: () => void;
  onOpenDevice: (mac: string) => void;
  onOpenNetwork?: () => void;
  onOpenWifi?: () => void;
  onOpenInternet: () => void;
  onOpenSystem: () => void;
}

type PortMappingRow = DeviceDetailResponse['port_mappings'][number];
type TransitionRow = DeviceDetailResponse['transitions'][number];

function isWifiType(raw: string): boolean {
  const s = raw.toLowerCase();
  return s.includes('wi-fi') || s.includes('wifi') || s.includes('wlan') || s.includes('802.11');
}

function formatHopRates(rx: number, tx: number): string | null {
  if (rx <= 0 && tx <= 0) return null;
  if (rx > 0 && tx > 0) return `${rx}/${tx} Mbit/s`;
  return `${rx > 0 ? rx : tx} Mbit/s`;
}

export function DeviceDetailPage({
  mac,
  revisions,
  onBack,
  onOpenDevice,
  onOpenNetwork,
  onOpenWifi,
  onOpenInternet,
  onOpenSystem,
}: DeviceDetailPageProps) {
  const [data, setData] = useState<DeviceDetailResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(
    async (signal?: AbortSignal, background = false) => {
      try {
        const res = await api.deviceDetail(mac, signal, background);
        setData(res);
        setError(null);
      } catch (err) {
        if (signal?.aborted) return;
        if (err instanceof ApiError && err.status === 404) {
          setData(null);
          setError('Device not found in the current inventory or event history.');
        } else {
          setError(err instanceof Error ? err.message : 'Failed to load device details.');
        }
      } finally {
        if (!signal?.aborted) setLoading(false);
      }
    },
    [mac],
  );

  const revSum = revisions.clients + revisions.wlan;
  useSseReload(load, revSum);

  const ipHistoryColumns = useMemo<
    DataTableColumn<DeviceIPHistoryEntry, 'ip' | 'current' | 'first_seen' | 'last_seen'>[]
  >(
    () => [
      {
        key: 'ip',
        label: 'IP Address',
        sortValue: (row) => ipv4ToNumber(row.ip || ''),
        searchValue: (row) => row.ip || '',
        cellClassName: 'font-mono whitespace-nowrap tabular-nums text-slate-900 dark:text-slate-100',
        render: (row) => row.ip || '—',
      },
      {
        key: 'current',
        label: 'Status',
        sortValue: (row) => (row.current ? 1 : 0),
        searchValue: (row) => (row.current ? 'current active' : 'previous old historical'),
        render: (row) => (
          <StatusPill tone={row.current ? 'emerald' : 'slate'} dot={row.current}>
            {row.current ? 'Current' : 'Previous'}
          </StatusPill>
        ),
      },
      {
        key: 'first_seen',
        label: 'First Seen',
        sortValue: (row) => (row.first_seen > 0 ? row.first_seen : null),
        searchValue: (row) => (row.first_seen > 0 ? formatTimestamp(row.first_seen, true) : ''),
        cellClassName: 'font-mono whitespace-nowrap tabular-nums text-slate-600 dark:text-slate-300',
        render: (row) => (row.first_seen > 0 ? formatTimestamp(row.first_seen, true) : '—'),
      },
      {
        key: 'last_seen',
        label: 'Last Seen',
        align: 'right',
        sortValue: (row) => (row.last_seen > 0 ? row.last_seen : null),
        searchValue: (row) =>
          row.last_seen > 0
            ? `${formatRelativeTime(row.last_seen)} ${formatTimestamp(row.last_seen, true)}`
            : '',
        cellClassName: 'whitespace-nowrap tabular-nums',
        render: (row) =>
          row.last_seen > 0 ? (
            <span
              className="font-mono text-slate-600 dark:text-slate-300"
              title={formatTimestamp(row.last_seen, true)}
            >
              {formatRelativeTime(row.last_seen)}
            </span>
          ) : (
            <span className="text-slate-400 dark:text-slate-500">—</span>
          ),
      },
    ],
    [],
  );

  const downstreamColumns = useMemo<
    DataTableColumn<DeviceMeshChild, 'name' | 'connection' | 'speed' | 'signal'>[]
  >(
    () => [
      {
        key: 'name',
        label: 'Device',
        sortValue: (row) => (row.name || row.mac).toLowerCase(),
        searchValue: (row) => `${row.name} ${row.mac} ${row.ip}`,
        render: (row) => (
          <div className="min-w-0">
            {row.mac ? (
              <button
                type="button"
                onClick={() => onOpenDevice(row.mac)}
                className="cursor-pointer font-medium text-cyan-700 hover:underline dark:text-cyan-300"
              >
                {row.name || row.mac}
              </button>
            ) : (
              <span className="font-medium text-slate-900 dark:text-slate-100">{row.name}</span>
            )}
            <div className="font-mono text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
              {row.ip || row.mac || '—'}
            </div>
          </div>
        ),
      },
      {
        key: 'connection',
        label: 'Connection',
        sortValue: (row) =>
          `${isWifiType(row.type) ? 'Wi-Fi' : 'LAN'} ${row.band ? normalizeBandLabel(row.band) : ''}`.trim(),
        searchValue: (row) =>
          `${row.type} ${isWifiType(row.type) ? 'wi-fi wifi wlan' : 'lan wired'} ${row.band} ${
            row.band ? normalizeBandLabel(row.band) : ''
          }`,
        render: (row) => (
          <StatusPill tone={isWifiType(row.type) ? 'emerald' : 'cyan'}>
            {isWifiType(row.type) ? 'Wi-Fi' : 'LAN'}
            {row.band ? ` · ${normalizeBandLabel(row.band)}` : ''}
          </StatusPill>
        ),
      },
      {
        key: 'speed',
        label: 'Link Speed',
        align: 'right',
        sortValue: (row) => {
          const max = Math.max(row.rx_mbps || 0, row.tx_mbps || 0);
          return max > 0 ? max : null;
        },
        searchValue: (row) => formatHopRates(row.rx_mbps, row.tx_mbps) ?? '',
        cellClassName: 'font-mono whitespace-nowrap tabular-nums text-slate-700 dark:text-slate-300',
        render: (row) => formatHopRates(row.rx_mbps, row.tx_mbps) ?? '—',
      },
      {
        key: 'signal',
        label: 'Signal',
        align: 'right',
        sortValue: (row) =>
          typeof row.signal_percent === 'number' && row.signal_percent > 0
            ? row.signal_percent
            : null,
        searchValue: (row) =>
          typeof row.signal_percent === 'number' && row.signal_percent > 0
            ? `${row.signal_percent}%`
            : '',
        cellClassName: 'whitespace-nowrap',
        render: (row) =>
          typeof row.signal_percent === 'number' && row.signal_percent > 0 ? (
            <div className="inline-flex items-center gap-1.5 font-mono text-slate-700 tabular-nums dark:text-slate-200">
              <SignalBars percent={row.signal_percent} />
              <span>{row.signal_percent}%</span>
            </div>
          ) : (
            <span className="text-slate-400 dark:text-slate-500">—</span>
          ),
      },
    ],
    [onOpenDevice],
  );

  const portMappingColumns = useMemo<
    DataTableColumn<
      PortMappingRow,
      'status' | 'description' | 'protocol' | 'external_port' | 'internal_port' | 'lease'
    >[]
  >(
    () => [
      {
        key: 'status',
        label: 'Status',
        sortValue: (row) => (row.enabled ? 1 : 0),
        searchValue: (row) => (row.enabled ? 'active enabled' : 'disabled inactive'),
        render: (row) => (
          <StatusPill tone={row.enabled ? 'emerald' : 'slate'} dot>
            {row.enabled ? 'Active' : 'Disabled'}
          </StatusPill>
        ),
      },
      {
        key: 'description',
        label: 'Description',
        sortValue: (row) => (row.description || '').toLowerCase() || null,
        searchValue: (row) => row.description || '',
        cellClassName: 'font-medium text-slate-900 dark:text-slate-100',
        render: (row) => row.description || '—',
      },
      {
        key: 'protocol',
        label: 'Protocol',
        sortValue: (row) => row.protocol.toUpperCase(),
        searchValue: (row) => row.protocol,
        cellClassName: 'font-mono uppercase',
        render: (row) => row.protocol,
      },
      {
        key: 'external_port',
        label: 'External Port',
        align: 'right',
        sortValue: (row) => row.external_port,
        searchValue: (row) => String(row.external_port),
        cellClassName: 'font-mono tabular-nums',
        render: (row) => row.external_port,
      },
      {
        key: 'internal_port',
        label: 'Internal Port',
        align: 'right',
        sortValue: (row) => row.internal_port,
        searchValue: (row) => String(row.internal_port),
        cellClassName: 'font-mono tabular-nums',
        render: (row) => row.internal_port,
      },
      {
        key: 'lease',
        label: 'Lease',
        align: 'right',
        sortValue: (row) => (row.lease_duration > 0 ? row.lease_duration : Number.MAX_SAFE_INTEGER),
        searchValue: (row) =>
          row.lease_duration > 0 ? formatDuration(row.lease_duration) : 'permanent',
        cellClassName: 'font-mono whitespace-nowrap text-slate-500 tabular-nums dark:text-slate-400',
        render: (row) =>
          row.lease_duration > 0 ? formatDuration(row.lease_duration) : 'Permanent',
      },
    ],
    [],
  );

  const transitionColumns = useMemo<
    DataTableColumn<TransitionRow, 'state' | 'details' | 'ts'>[]
  >(
    () => [
      {
        key: 'state',
        label: 'Event',
        sortValue: (row) => getTransitionMeta(row.state).label,
        searchValue: (row) => `${row.state} ${getTransitionMeta(row.state).label}`,
        render: (row) => {
          const { tone, label } = getTransitionMeta(row.state);
          return (
            <StatusPill tone={tone} dot>
              {label}
            </StatusPill>
          );
        },
      },
      {
        key: 'details',
        label: 'Details',
        sortValue: (row) => (row.details || row.interface || '').toLowerCase() || null,
        searchValue: (row) => `${row.details ?? ''} ${row.interface ?? ''}`,
        render: (row) =>
          row.details ? (
            <span className="font-mono text-slate-600 tabular-nums dark:text-slate-300">
              {row.details}
            </span>
          ) : row.interface ? (
            <span className="text-slate-500 dark:text-slate-400">{row.interface}</span>
          ) : (
            <span className="text-slate-400 dark:text-slate-500">—</span>
          ),
      },
      {
        key: 'ts',
        label: 'Timestamp',
        align: 'right',
        sortValue: (row) => (row.ts > 0 ? row.ts : null),
        searchValue: (row) =>
          row.ts > 0 ? `${formatTimestamp(row.ts, true)} ${formatRelativeTime(row.ts)}` : '',
        cellClassName: 'font-mono whitespace-nowrap text-slate-500 tabular-nums dark:text-slate-400',
        render: (row) => (
          <span title={formatRelativeTime(row.ts)}>{formatTimestamp(row.ts, true)}</span>
        ),
      },
    ],
    [],
  );

  if (loading && !data) {
    return <PageSkeleton cards={4} charts={1} />;
  }

  if (error && !data) {
    return (
      <div className="space-y-4">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex cursor-pointer items-center gap-1.5 text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          Back to Devices
        </button>
        <ErrorBanner message={error} onRetry={() => void load()} />
      </div>
    );
  }

  if (!data) return null;

  const host = data.host;
  const station = data.station;
  const name =
    host?.name ||
    station?.name ||
    data.mesh.name ||
    data.transitions[0]?.name ||
    data.mac;
  const ip = host?.ip || station?.ip || data.mesh.ip || '—';
  const active = Boolean(host?.active || station || data.mesh.in_mesh);
  const iface =
    host?.interface ||
    (station
      ? 'Wi-Fi'
      : data.mesh.link
        ? isWifiType(data.mesh.link.type)
          ? 'Wi-Fi'
          : 'LAN'
        : '—');
  const isWifi = isWifiType(iface) || Boolean(station);
  const band = station?.band || host?.band || data.mesh.link?.band || '';
  const rawPercent =
    station?.signal_percent ??
    host?.signal_percent ??
    data.mesh.link?.signal_percent ??
    null;
  const signalPercent = typeof rawPercent === 'number' && rawPercent > 0 ? rawPercent : null;
  const rawDbm = host?.signal_dbm ?? station?.signal_dbm ?? null;
  const signalDbm =
    rawDbm !== null && rawDbm !== 0 && !(rawPercent === 0 && rawDbm <= -100)
      ? rawDbm
      : null;
  const rxMbps = station?.rx_mbps || data.mesh.link?.rx_mbps || host?.speed_mbps || 0;
  const txMbps = station?.tx_mbps || data.mesh.link?.tx_mbps || host?.speed_mbps || 0;

  const meshPath: DeviceMeshPathHop[] = data.mesh.path ?? [];
  const firstHop = meshPath[0];
  const hopCount = data.mesh.hop_count ?? meshPath.length;
  const isMultiHop = hopCount >= 2;

  const positiveRxRates = meshPath.map((h) => h.rx_mbps).filter((r) => r > 0);
  const positiveTxRates = meshPath.map((h) => h.tx_mbps).filter((r) => r > 0);
  const minPathRx = positiveRxRates.length > 0 ? Math.min(...positiveRxRates) : 0;
  const maxPathRx = positiveRxRates.length > 0 ? Math.max(...positiveRxRates) : 0;
  const minPathTx = positiveTxRates.length > 0 ? Math.min(...positiveTxRates) : 0;
  const maxPathTx = positiveTxRates.length > 0 ? Math.max(...positiveTxRates) : 0;

  const hasRxBottleneck = positiveRxRates.length >= 2 && minPathRx < maxPathRx;
  const hasTxBottleneck = positiveTxRates.length >= 2 && minPathTx < maxPathTx;

  const effectiveRx =
    data.mesh.effective_rx_mbps && data.mesh.effective_rx_mbps > 0
      ? data.mesh.effective_rx_mbps
      : minPathRx;
  const effectiveTx =
    data.mesh.effective_tx_mbps && data.mesh.effective_tx_mbps > 0
      ? data.mesh.effective_tx_mbps
      : minPathTx;

  const isLimitingHop = (hop: DeviceMeshPathHop): boolean =>
    isMultiHop &&
    ((hasRxBottleneck && hop.rx_mbps > 0 && hop.rx_mbps <= minPathRx) ||
      (hasTxBottleneck && hop.tx_mbps > 0 && hop.tx_mbps <= minPathTx));

  const limitingHops = isMultiHop ? meshPath.filter(isLimitingHop) : [];

  const renderPeerNode = (peer: DeviceMeshPeer, isCurrent: boolean) => {
    const isMaster = isMasterRole(peer.role ?? '');
    const label = peer.name || (isMaster ? 'Mesh Master' : peer.mac || 'Mesh Node');
    const Icon = isCurrent ? Laptop : isMaster ? Router : peer.mac ? Radio : Network;

    if (isCurrent) {
      return (
        <div className="inline-flex shrink-0 items-center gap-2 rounded-lg border-2 border-cyan-500 bg-cyan-500/10 px-3 py-2 text-xs dark:border-cyan-400">
          <Icon className="h-4 w-4 shrink-0 text-cyan-600 dark:text-cyan-400" />
          <div className="leading-tight">
            <div className="font-semibold text-cyan-800 dark:text-cyan-200">{label}</div>
            {peer.ip ? (
              <div className="font-mono text-[10px] text-cyan-700/80 tabular-nums dark:text-cyan-300/80">
                {peer.ip}
              </div>
            ) : null}
          </div>
        </div>
      );
    }

    if (!isMaster && !peer.mac) {
      return (
        <div className="inline-flex shrink-0 items-center gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-left text-xs dark:border-slate-700 dark:bg-slate-800/60">
          <Icon className="h-4 w-4 shrink-0 text-slate-500 dark:text-slate-400" />
          <div className="leading-tight">
            <div className="font-semibold text-slate-700 dark:text-slate-200">{label}</div>
            {peer.ip ? (
              <div className="font-mono text-[10px] text-slate-500 tabular-nums dark:text-slate-400">
                {peer.ip}
              </div>
            ) : null}
          </div>
        </div>
      );
    }

    return (
      <button
        type="button"
        onClick={() => {
          if (isMaster) {
            onOpenSystem();
          } else {
            onOpenDevice(peer.mac);
          }
        }}
        className="inline-flex shrink-0 cursor-pointer items-center gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-left text-xs transition hover:border-cyan-500/50 hover:bg-white dark:border-slate-700 dark:bg-slate-800/60 dark:hover:border-cyan-400/50 dark:hover:bg-slate-800"
      >
        <Icon className="h-4 w-4 shrink-0 text-slate-500 dark:text-slate-400" />
        <div className="leading-tight">
          <div className="font-semibold text-cyan-700 hover:underline dark:text-cyan-300">
            {label}
          </div>
          {peer.ip ? (
            <div className="font-mono text-[10px] text-slate-500 tabular-nums dark:text-slate-400">
              {peer.ip}
            </div>
          ) : null}
        </div>
      </button>
    );
  };

  return (
    <div className="space-y-6">
      {/* Header & breadcrumb */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <button
              type="button"
              onClick={onBack}
              className="inline-flex cursor-pointer items-center gap-1.5 font-medium text-cyan-600 hover:underline dark:text-cyan-400"
            >
              <ArrowLeft className="h-3.5 w-3.5" />
              Devices
            </button>
            {onOpenNetwork ? (
              <>
                <span className="text-slate-300 dark:text-slate-700">·</span>
                <button
                  type="button"
                  onClick={onOpenNetwork}
                  className="cursor-pointer text-slate-500 transition hover:text-cyan-600 hover:underline dark:text-slate-400 dark:hover:text-cyan-400"
                >
                  Network &amp; Mesh
                </button>
              </>
            ) : null}
            {onOpenWifi && isWifi ? (
              <>
                <span className="text-slate-300 dark:text-slate-700">·</span>
                <button
                  type="button"
                  onClick={onOpenWifi}
                  className="cursor-pointer text-slate-500 transition hover:text-cyan-600 hover:underline dark:text-slate-400 dark:hover:text-cyan-400"
                >
                  Wi-Fi
                </button>
              </>
            ) : null}
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-cyan-500/15 text-cyan-600 dark:text-cyan-400">
              {data.mesh.children.length > 0 ? (
                <Radio className="h-5 w-5" />
              ) : (
                <Laptop className="h-5 w-5" />
              )}
            </span>
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-xl font-bold text-slate-900 dark:text-slate-100">{name}</h2>
                <StatusPill tone={active ? 'emerald' : 'slate'} dot>
                  {active ? 'Active' : 'Offline'}
                </StatusPill>
                {host?.guest ? <StatusPill tone="amber">Guest</StatusPill> : null}
                {host?.vpn ? <StatusPill tone="slate">VPN</StatusPill> : null}
                {host?.update_available ? <StatusPill tone="amber">Update available</StatusPill> : null}
                {host?.wan_blocked ? <StatusPill tone="rose">WAN Blocked</StatusPill> : null}
              </div>
              <div className="mt-0.5 flex flex-wrap items-center gap-x-3 font-mono text-xs text-slate-500 tabular-nums dark:text-slate-400">
                <span>{data.mac}</span>
                {ip !== '—' ? <span>· {ip}</span> : null}
              </div>
            </div>
          </div>
        </div>
      </div>

      {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}

      {/* 4 KPI summary cards */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Card className="p-5">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
              Last Seen
            </span>
            <Clock className="h-4 w-4 text-slate-400" />
          </div>
          <div className="mt-3 text-base font-semibold text-slate-900 tabular-nums dark:text-slate-100">
            {active ? (
              <span className="text-emerald-600 dark:text-emerald-400">Active now</span>
            ) : host && host.last_seen > 0 ? (
              formatRelativeTime(host.last_seen)
            ) : (
              <span className="text-slate-500 dark:text-slate-400">Not seen active</span>
            )}
          </div>
          <div className="mt-1.5 font-mono text-xs text-slate-500 tabular-nums dark:text-slate-400">
            {host && host.last_seen > 0
              ? formatTimestamp(host.last_seen, true)
              : active
                ? 'Currently connected'
                : 'No active observation yet'}
          </div>
        </Card>

        <Card className="p-5">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
              IP &amp; Interface
            </span>
            <Wifi className="h-4 w-4 text-slate-400" />
          </div>
          <div className="mt-3 font-mono text-base font-semibold text-slate-900 tabular-nums dark:text-slate-100">
            {ip}
          </div>
          <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-xs">
            <StatusPill tone={isWifi ? 'emerald' : 'cyan'}>{iface}</StatusPill>
            {band ? (
              <span className="text-slate-500 dark:text-slate-400">{normalizeBandLabel(band)}</span>
            ) : null}
            {!isWifi && host?.port && host.port > 0 ? (
              <span className="font-mono text-slate-500 tabular-nums dark:text-slate-400">
                LAN Port {host.port}
              </span>
            ) : null}
          </div>
          {host?.address_source?.trim() ||
          (host?.lease_time_remaining && host.lease_time_remaining > 0) ? (
            <div className="mt-1.5 flex flex-wrap items-center gap-x-2 text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
              {host?.address_source?.trim() ? (
                <span className="uppercase">{host.address_source.trim()}</span>
              ) : null}
              {host?.lease_time_remaining && host.lease_time_remaining > 0 ? (
                <span className="font-mono">
                  Lease: {formatDuration(host.lease_time_remaining)}
                </span>
              ) : null}
            </div>
          ) : null}
        </Card>

        <Card className="p-5">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
              Link Speed
            </span>
            <Activity className="h-4 w-4 text-slate-400" />
          </div>
          <div className="mt-3 font-mono text-base font-semibold text-slate-900 tabular-nums dark:text-slate-100">
            {rxMbps > 0 || txMbps > 0 ? `${rxMbps} / ${txMbps} Mbit/s` : '—'}
          </div>
          <div className="mt-1.5 text-xs text-slate-500 dark:text-slate-400">
            RX / TX negotiated rate
          </div>
        </Card>

        <Card className="p-5">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
              Wi-Fi Signal
            </span>
            <Signal className="h-4 w-4 text-slate-400" />
          </div>
          <div className="mt-3 flex items-center gap-2.5 font-mono text-base font-semibold text-slate-900 tabular-nums dark:text-slate-100">
            {typeof signalPercent === 'number' && signalPercent > 0 ? (
              <>
                <SignalBars percent={signalPercent} />
                <span>{signalPercent}%</span>
              </>
            ) : (
              <span>—</span>
            )}
          </div>
          <div className="mt-1.5 font-mono text-xs text-slate-500 tabular-nums dark:text-slate-400">
            {signalDbm !== null ? `${signalDbm} dBm` : isWifi ? 'Not reported' : 'Wired / non-Wi-Fi'}
          </div>
        </Card>
      </div>

      {/* Mesh connection path & downstream children */}
      <Card className="overflow-hidden">
        <CardHeader
          title="Mesh Topology"
          subtitle="Multi-hop uplink path and connected downstream devices"
          icon={<Network className="h-4 w-4" />}
          action={
            onOpenNetwork ? (
              <button
                type="button"
                onClick={onOpenNetwork}
                className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
              >
                Full graph <ArrowRight className="h-3.5 w-3.5" />
              </button>
            ) : null
          }
        />
        {!data.mesh.in_mesh ? (
          <EmptyState
            compact
            icon={<Network className="h-5 w-5" />}
            title="Not currently listed in the active mesh graph"
            description="Offline or legacy hosts appear in the mesh diagram while connected."
          />
        ) : (
          <div>
            <div className="p-5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="text-xs font-semibold tracking-wide text-slate-500 uppercase dark:text-slate-400">
                  {meshPath.length > 0 ? 'Uplink Connection Path' : 'Uplink Connection'}
                </div>
                {meshPath.length > 0 ? (
                  <StatusPill tone={isMultiHop ? 'amber' : 'slate'}>
                    {hopCount} {hopCount === 1 ? 'hop' : 'hops'}
                  </StatusPill>
                ) : null}
              </div>

              {firstHop ? (
                <div className="mt-3 space-y-3">
                  {/* Horizontal scrollable / wrapping multi-hop chain */}
                  <div className="flex flex-wrap items-center gap-2 overflow-x-auto pb-1">
                    {renderPeerNode(firstHop.from, false)}
                    {meshPath.map((hop, idx) => {
                      const hopWifi = isWifiType(hop.type);
                      const limiting = isLimitingHop(hop);
                      const rateText = formatHopRates(hop.rx_mbps, hop.tx_mbps);
                      const isLast = idx === meshPath.length - 1;
                      const toIsCurrent =
                        isLast ||
                        (hop.to.mac && hop.to.mac.toUpperCase() === data.mac.toUpperCase());
                      return (
                        <div key={`${hop.from.id}-${hop.to.id}-${idx}`} className="flex items-center gap-2">
                          {/* Link connector pill */}
                          <div
                            className={`flex shrink-0 flex-col items-center rounded-lg border px-2.5 py-1 text-[11px] ${
                              limiting
                                ? 'border-amber-500/50 bg-amber-500/10 ring-1 ring-amber-500/25 dark:border-amber-400/50'
                                : 'border-slate-200 bg-slate-50 dark:border-slate-700/80 dark:bg-slate-800/40'
                            }`}
                          >
                            <div className="flex items-center gap-1.5">
                              <ArrowRight
                                className={`h-3 w-3 shrink-0 ${
                                  limiting
                                    ? 'text-amber-600 dark:text-amber-400'
                                    : 'text-slate-400'
                                }`}
                                aria-hidden="true"
                              />
                              <span
                                className={`font-semibold ${
                                  hopWifi
                                    ? 'text-emerald-700 dark:text-emerald-400'
                                    : 'text-cyan-700 dark:text-cyan-400'
                                }`}
                              >
                                {hopWifi ? 'Wi-Fi' : 'LAN'}
                              </span>
                              {hop.band ? (
                                <span className="text-slate-500 dark:text-slate-400">
                                  {normalizeBandLabel(hop.band)}
                                </span>
                              ) : null}
                            </div>
                            {rateText || (typeof hop.signal_percent === 'number' && hop.signal_percent > 0) ? (
                              <div className="mt-0.5 flex items-center gap-2 font-mono text-[10px] text-slate-600 tabular-nums dark:text-slate-300">
                                {rateText ? <span>{rateText}</span> : null}
                                {typeof hop.signal_percent === 'number' && hop.signal_percent > 0 ? (
                                  <span>{hop.signal_percent}%</span>
                                ) : null}
                              </div>
                            ) : null}
                            {limiting ? (
                              <span className="mt-0.5 text-[10px] font-semibold tracking-wide text-amber-700 uppercase dark:text-amber-300">
                                Bottleneck
                              </span>
                            ) : null}
                          </div>

                          {renderPeerNode(hop.to, Boolean(toIsCurrent))}
                        </div>
                      );
                    })}
                  </div>

                  {/* Effective end-to-end throughput banner for multi-hop paths */}
                  {isMultiHop && (effectiveRx > 0 || effectiveTx > 0) ? (
                    <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-xs text-amber-900 dark:border-amber-400/30 dark:bg-amber-500/10 dark:text-amber-200">
                      <div className="flex items-start gap-2.5">
                        <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
                        <div>
                          <div className="font-semibold">
                            Effective End-to-End Throughput ({hopCount} hops)
                          </div>
                          <div className="mt-0.5 text-amber-800/90 dark:text-amber-200/80">
                            {limitingHops.length > 0 ? (
                              <>
                                Limited by the lowest hop rate along the path:{' '}
                                <span className="font-medium">
                                  {limitingHops
                                    .map((h) => `${h.from.name || 'Node'} → ${h.to.name || 'Node'}`)
                                    .join(', ')}
                                </span>
                              </>
                            ) : (
                              'Effective throughput based on reported hop rates along the path'
                            )}
                          </div>
                        </div>
                      </div>
                      <div className="font-mono text-sm font-bold whitespace-nowrap tabular-nums">
                        ↓ {effectiveRx > 0 ? effectiveRx : '—'} / ↑{' '}
                        {effectiveTx > 0 ? effectiveTx : '—'} Mbit/s
                      </div>
                    </div>
                  ) : null}
                </div>
              ) : data.mesh.parent ? (
                <div className="mt-3 max-w-xl rounded-lg border border-slate-200 bg-slate-50 p-4 dark:border-slate-800 dark:bg-slate-800/40">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2.5">
                      {isMasterRole(data.mesh.parent.role ?? '') ? (
                        <>
                          <Router className="h-4 w-4 text-cyan-600 dark:text-cyan-400" />
                          <button
                            type="button"
                            onClick={onOpenSystem}
                            className="cursor-pointer font-semibold text-cyan-700 hover:underline dark:text-cyan-300"
                          >
                            {data.mesh.parent.name || 'Mesh Master'}
                          </button>
                        </>
                      ) : data.mesh.parent.mac ? (
                        <>
                          <Radio className="h-4 w-4 text-cyan-600 dark:text-cyan-400" />
                          <button
                            type="button"
                            onClick={() => onOpenDevice(data.mesh.parent!.mac)}
                            className="cursor-pointer font-semibold text-cyan-700 hover:underline dark:text-cyan-300"
                          >
                            {data.mesh.parent.name || data.mesh.parent.mac}
                          </button>
                        </>
                      ) : (
                        <>
                          <Network className="h-4 w-4 text-slate-500 dark:text-slate-400" />
                          <span className="font-semibold text-slate-700 dark:text-slate-200">
                            {data.mesh.parent.name || 'Parent Node'}
                          </span>
                        </>
                      )}
                    </div>
                    {data.mesh.link ? (
                      <StatusPill tone={isWifiType(data.mesh.link.type) ? 'emerald' : 'cyan'}>
                        {isWifiType(data.mesh.link.type) ? 'Wi-Fi' : 'LAN'}
                        {data.mesh.link.band ? ` · ${normalizeBandLabel(data.mesh.link.band)}` : ''}
                      </StatusPill>
                    ) : null}
                  </div>
                  {data.mesh.link ? (
                    <div className="mt-2 flex flex-wrap gap-x-4 font-mono text-xs text-slate-500 tabular-nums dark:text-slate-400">
                      {data.mesh.link.rx_mbps > 0 || data.mesh.link.tx_mbps > 0 ? (
                        <span>
                          RX/TX: {data.mesh.link.rx_mbps}/{data.mesh.link.tx_mbps} Mbit/s
                        </span>
                      ) : null}
                      {typeof data.mesh.link.signal_percent === 'number' &&
                      data.mesh.link.signal_percent > 0 ? (
                        <span>Signal: {data.mesh.link.signal_percent}%</span>
                      ) : null}
                    </div>
                  ) : null}
                </div>
              ) : (
                <p className="mt-3 text-sm text-slate-500 dark:text-slate-400">
                  Root node (Mesh Master)
                </p>
              )}
            </div>

            {/* Connected Downstream Devices DataTable */}
            <div className="border-t border-slate-200 dark:border-slate-800">
              <DataTable
                bare
                compact
                title={`Connected Downstream Devices (${data.mesh.children.length})`}
                subtitle="Devices connected directly through this mesh node"
                searchPlaceholder="Search downstream devices…"
                rows={data.mesh.children}
                columns={downstreamColumns}
                rowKey={(row, idx) => row.id || row.mac || String(idx)}
                defaultSort={{ key: 'name', dir: 'asc' }}
                onRowClick={(row) => {
                  if (row.mac) onOpenDevice(row.mac);
                }}
                emptyTitle="No downstream devices connected directly to this node"
              />
            </div>
          </div>
        )}
      </Card>

      {/* IP Address History (Last 30 Days) */}
      <DataTable
        title="IP Address History (Last 30 Days)"
        subtitle="Observed IPv4/IPv6 assignments for this device"
        icon={<History className="h-4 w-4" />}
        searchPlaceholder="Search IP addresses…"
        rows={data.ip_history ?? []}
        columns={ipHistoryColumns}
        rowKey={(row, idx) => `${row.ip}-${row.first_seen}-${idx}`}
        defaultSort={{ key: 'current', dir: 'desc' }}
        emptyTitle="No IP address history recorded in the last 30 days"
        compact
      />

      {/* Port Mappings targeting this device (read-only) */}
      {data.port_mappings.length > 0 ? (
        <DataTable
          title="IPv4 Port Mappings"
          subtitle={`Forwarding rules targeting ${ip}`}
          icon={<Shield className="h-4 w-4" />}
          headerExtra={
            <button
              type="button"
              onClick={onOpenInternet}
              className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
            >
              All rules <ArrowRight className="h-3.5 w-3.5" />
            </button>
          }
          searchPlaceholder="Search port rules…"
          rows={data.port_mappings}
          columns={portMappingColumns}
          rowKey={(row, idx) => `${row.protocol}-${row.external_port}-${idx}`}
          defaultSort={{ key: 'external_port', dir: 'asc' }}
          compact
        />
      ) : null}

      {/* Device Activity History */}
      <DataTable
        title="Activity History"
        subtitle="Recent online, offline, IP, and interface transitions"
        icon={<Activity className="h-4 w-4" />}
        searchPlaceholder="Search activity events…"
        rows={data.transitions}
        columns={transitionColumns}
        rowKey={(row, idx) => `${row.ts}-${row.state}-${idx}`}
        defaultSort={{ key: 'ts', dir: 'desc' }}
        emptyTitle="No transitions recorded for this device yet"
        compact
      />
    </div>
  );
}
