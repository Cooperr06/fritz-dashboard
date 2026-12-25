import { useCallback, useEffect, useRef, useState } from 'react';
import {
  Activity,
  ArrowLeft,
  ArrowRight,
  Clock,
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
import type { DeviceDetailResponse } from '../types/api';
import {
  formatDuration,
  formatRelativeTime,
  formatTimestamp,
  normalizeBandLabel,
} from '../utils/format';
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
  onOpenInternet: () => void;
  onOpenSystem: () => void;
}

function isWifiType(raw: string): boolean {
  const s = raw.toLowerCase();
  return s.includes('wi-fi') || s.includes('wifi') || s.includes('wlan') || s.includes('802.11');
}

function SignalBars({ percent }: { percent: number }) {
  const clamped = Math.max(0, Math.min(100, percent));
  const filled = clamped >= 80 ? 4 : clamped >= 55 ? 3 : clamped >= 30 ? 2 : clamped > 0 ? 1 : 0;
  const activeColor =
    filled >= 3
      ? 'bg-emerald-500 dark:bg-emerald-400'
      : filled === 2
        ? 'bg-amber-500 dark:bg-amber-400'
        : 'bg-rose-500 dark:bg-rose-400';

  return (
    <div className="inline-flex h-4 items-end gap-0.5" aria-hidden="true">
      {[1, 2, 3, 4].map((bar) => (
        <span
          key={bar}
          className={`w-1 rounded-xs ${bar <= filled ? activeColor : 'bg-slate-300 dark:bg-slate-700'}`}
          style={{ height: `${bar * 3 + 3}px` }}
        />
      ))}
    </div>
  );
}

export function DeviceDetailPage({
  mac,
  revisions,
  onBack,
  onOpenDevice,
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

  // Clear previous device state only when the selected MAC changes, not on SSE refreshes.
  useEffect(() => {
    setData(null);
    setError(null);
    setLoading(true);
  }, [mac]);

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
          Back to Network &amp; Mesh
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
  const iface = host?.interface || (station ? 'Wi-Fi' : data.mesh.link ? (isWifiType(data.mesh.link.type) ? 'Wi-Fi' : 'LAN') : '—');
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

  return (
    <div className="space-y-6">
      {/* Header & breadcrumb */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-2">
          <button
            type="button"
            onClick={onBack}
            className="inline-flex cursor-pointer items-center gap-1.5 text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            Network &amp; Mesh
          </button>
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
            {host && host.last_seen > 0 ? formatTimestamp(host.last_seen, true) : 'No active observation yet'}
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
            <StatusPill tone={isWifiType(iface) ? 'emerald' : 'cyan'}>{iface}</StatusPill>
            {band ? (
              <span className="text-slate-500 dark:text-slate-400">{normalizeBandLabel(band)}</span>
            ) : null}
          </div>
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
            {signalDbm !== null ? `${signalDbm} dBm` : isWifiType(iface) ? 'Not reported' : 'Wired / non-Wi-Fi'}
          </div>
        </Card>
      </div>

      {/* Mesh connection & children */}
      <Card>
        <CardHeader
          title="Mesh Topology"
          subtitle="Uplink parent and connected downstream devices"
          icon={<Network className="h-4 w-4" />}
        />
        {!data.mesh.in_mesh ? (
          <EmptyState
            compact
            icon={<Network className="h-5 w-5" />}
            title="Not currently listed in the active mesh graph"
            description="Offline or legacy hosts appear in the mesh diagram while connected."
          />
        ) : (
          <div className="grid grid-cols-1 gap-6 p-5 lg:grid-cols-2">
            <div>
              <div className="text-xs font-semibold tracking-wide text-slate-500 uppercase dark:text-slate-400">
                Uplink Connection
              </div>
              {data.mesh.parent ? (
                <div className="mt-3 rounded-lg border border-slate-200 bg-slate-50 p-4 dark:border-slate-800 dark:bg-slate-800/40">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2.5">
                      <Router className="h-4 w-4 text-cyan-600 dark:text-cyan-400" />
                      {data.mesh.parent.role === 'master' || !data.mesh.parent.mac ? (
                        <button
                          type="button"
                          onClick={onOpenSystem}
                          className="cursor-pointer font-semibold text-cyan-700 hover:underline dark:text-cyan-300"
                        >
                          {data.mesh.parent.name || 'Mesh Master'}
                        </button>
                      ) : (
                        <button
                          type="button"
                          onClick={() => onOpenDevice(data.mesh.parent!.mac)}
                          className="cursor-pointer font-semibold text-cyan-700 hover:underline dark:text-cyan-300"
                        >
                          {data.mesh.parent.name || data.mesh.parent.mac}
                        </button>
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
                      {typeof data.mesh.link.signal_percent === 'number' && data.mesh.link.signal_percent > 0 ? (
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

            <div>
              <div className="text-xs font-semibold tracking-wide text-slate-500 uppercase dark:text-slate-400">
                Connected Downstream Devices ({data.mesh.children.length})
              </div>
              {data.mesh.children.length === 0 ? (
                <p className="mt-3 text-sm text-slate-500 dark:text-slate-400">
                  No downstream devices connected directly to this node.
                </p>
              ) : (
                <ul className="mt-3 divide-y divide-slate-200 rounded-lg border border-slate-200 dark:divide-slate-800 dark:border-slate-800">
                  {data.mesh.children.map((child) => (
                    <li
                      key={child.id}
                      className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 text-xs"
                    >
                      <div className="min-w-0">
                        {child.mac ? (
                          <button
                            type="button"
                            onClick={() => onOpenDevice(child.mac)}
                            className="cursor-pointer font-medium text-cyan-700 hover:underline dark:text-cyan-300"
                          >
                            {child.name || child.mac}
                          </button>
                        ) : (
                          <span className="font-medium text-slate-900 dark:text-slate-100">
                            {child.name}
                          </span>
                        )}
                        {child.ip ? (
                          <span className="ml-2 font-mono text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
                            {child.ip}
                          </span>
                        ) : null}
                      </div>
                      <StatusPill tone={isWifiType(child.type) ? 'emerald' : 'cyan'}>
                        {isWifiType(child.type) ? 'Wi-Fi' : 'LAN'}
                        {child.band ? ` · ${normalizeBandLabel(child.band)}` : ''}
                      </StatusPill>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </div>
        )}
      </Card>

      {/* Port Mappings targeting this device (read-only) */}
      {data.port_mappings.length > 0 ? (
        <Card>
          <CardHeader
            title="IPv4 Port Mappings"
            subtitle={`Forwarding rules targeting ${ip}`}
            icon={<Shield className="h-4 w-4" />}
            action={
              <button
                type="button"
                onClick={onOpenInternet}
                className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
              >
                All rules <ArrowRight className="h-3.5 w-3.5" />
              </button>
            }
          />
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="bg-slate-100 text-[11px] font-semibold tracking-wide text-slate-500 uppercase dark:bg-slate-800/70 dark:text-slate-400">
                <tr>
                  <th className="px-5 py-2.5">Status</th>
                  <th className="px-4 py-2.5">Description</th>
                  <th className="px-4 py-2.5">Protocol</th>
                  <th className="px-4 py-2.5">External Port</th>
                  <th className="px-4 py-2.5">Internal Port</th>
                  <th className="px-5 py-2.5">Lease</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
                {data.port_mappings.map((pm, idx) => (
                  <tr key={`${pm.protocol}-${pm.external_port}-${idx}`}>
                    <td className="px-5 py-2.5">
                      <StatusPill tone={pm.enabled ? 'emerald' : 'slate'} dot>
                        {pm.enabled ? 'Active' : 'Disabled'}
                      </StatusPill>
                    </td>
                    <td className="px-4 py-2.5 font-medium text-slate-900 dark:text-slate-100">
                      {pm.description || '—'}
                    </td>
                    <td className="px-4 py-2.5 font-mono uppercase">{pm.protocol}</td>
                    <td className="px-4 py-2.5 font-mono tabular-nums">{pm.external_port}</td>
                    <td className="px-4 py-2.5 font-mono tabular-nums">{pm.internal_port}</td>
                    <td className="px-5 py-2.5 font-mono text-slate-500 tabular-nums dark:text-slate-400">
                      {pm.lease_duration > 0 ? formatDuration(pm.lease_duration) : 'Permanent'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
      ) : null}

      {/* Device Activity History */}
      <Card>
        <CardHeader
          title="Activity History"
          subtitle="Recent online, offline, IP, and interface transitions"
        />
        {data.transitions.length === 0 ? (
          <EmptyState compact title="No transitions recorded for this device yet" />
        ) : (
          <ul className="divide-y divide-slate-200 dark:divide-slate-800">
            {data.transitions.map((t, idx) => {
              const lower = t.state.toLowerCase();
              const tone =
                lower === 'online' || lower === 'connected'
                  ? 'emerald'
                  : lower === 'offline' || lower === 'disconnected'
                    ? 'rose'
                    : lower === 'iface_change'
                      ? 'amber'
                      : 'cyan';
              const label =
                lower === 'online' || lower === 'connected'
                  ? 'Online'
                  : lower === 'offline' || lower === 'disconnected'
                    ? 'Offline'
                    : lower === 'ip_change'
                      ? 'IP changed'
                      : lower === 'iface_change'
                        ? 'Interface changed'
                        : t.state;
              return (
                <li
                  key={`${t.ts}-${idx}`}
                  className="flex flex-wrap items-center justify-between gap-2 px-5 py-3 text-xs"
                >
                  <div className="flex flex-wrap items-center gap-2.5">
                    <StatusPill tone={tone} dot>
                      {label}
                    </StatusPill>
                    {t.details ? (
                      <span className="font-mono text-slate-600 tabular-nums dark:text-slate-300">
                        {t.details}
                      </span>
                    ) : t.interface ? (
                      <span className="text-slate-500 dark:text-slate-400">{t.interface}</span>
                    ) : null}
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
