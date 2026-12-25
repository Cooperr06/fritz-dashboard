import { useCallback, useMemo, useState } from 'react';
import {
  Activity,
  ArrowDown,
  ArrowRight,
  ArrowUp,
  Cpu,
  Globe,
  Layers,
  Router,
  Users,
  Wifi,
} from 'lucide-react';
import type { EChartsCoreOption } from 'echarts/core';
import { api } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import type { OverviewResponse, TrafficEventPayload } from '../types/api';
import {
  formatBps,
  formatBytes,
  formatDb,
  formatDuration,
  formatKbps,
  formatRelativeTime,
  formatShortTime,
  normalizeBandLabel,
  trafficAxisUnit,
} from '../utils/format';
import type { ThemeMode } from '../utils/theme';
import { useSseReload } from '../hooks/useSseReload';
import { chartThemeTokens, EChart } from '../components/EChart';
import {
  Card,
  CardHeader,
  EmptyState,
  ErrorBanner,
  PageSkeleton,
  StatusPill,
} from '../components/StateBlocks';
import type { RoutePath } from '../components/AppShell';

interface OverviewPageProps {
  theme: ThemeMode;
  latestTraffic: TrafficEventPayload | null;
  trafficHistory: TrafficEventPayload[];
  revisions: StreamRevisions;
  onNavigate: (path: RoutePath, section?: string) => void;
  onDeviceInfo?: (info: { model: string; fritzOs: string; updateAvailable: boolean }) => void;
}

function internetTone(status: string): 'emerald' | 'amber' | 'rose' | 'slate' {
  const s = status.toLowerCase();
  if (s.includes('connect') && !s.includes('dis') && !s.includes('ing')) return 'emerald';
  if (s === 'online' || s === 'up') return 'emerald';
  if (s.includes('connecting') || s.includes('pending') || s.includes('init')) return 'amber';
  if (s.includes('dis') || s.includes('offline') || s.includes('down')) return 'rose';
  return 'slate';
}

function roundOneDecimal(value: number): string {
  const rounded = Math.round(value * 10) / 10;
  return Number.isInteger(rounded) ? String(rounded === 0 ? 0 : rounded) : rounded.toFixed(1);
}

export function OverviewPage({
  theme,
  latestTraffic,
  trafficHistory,
  revisions,
  onNavigate,
  onDeviceInfo,
}: OverviewPageProps) {
  const [data, setData] = useState<OverviewResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [showQos, setShowQos] = useState(false);

  const load = useCallback(async (signal?: AbortSignal, background = false) => {
    try {
      const res = await api.overview(signal, background);
      setData(res);
      setError(null);
      if (onDeviceInfo) {
        onDeviceInfo({
          model: res.device.model,
          fritzOs: res.device.fritz_os,
          updateAvailable: res.device.update_available,
        });
      }
    } catch (err) {
      if (signal?.aborted) return;
      setError(err instanceof Error ? err.message : 'Failed to load overview metrics.');
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, [onDeviceInfo]);

  const revSum =
    revisions.wan +
    revisions.dsl +
    revisions.resources +
    revisions.clients +
    revisions.wlan +
    revisions.device +
    revisions.logs;
  useSseReload(load, revSum);

  const useLiveTraffic = latestTraffic !== null && latestTraffic.ts >= (data?.traffic.ts ?? 0);
  const effectiveDownBps = useLiveTraffic ? latestTraffic.down_bps : (data?.traffic.down_bps ?? 0);
  const effectiveUpBps = useLiveTraffic ? latestTraffic.up_bps : (data?.traffic.up_bps ?? 0);
  const effectiveMcBps = useLiveTraffic
    ? (latestTraffic.mc_bps ?? data?.traffic.mc_bps ?? 0)
    : (data?.traffic.mc_bps ?? 0);

  const livePoints = useMemo<TrafficEventPayload[]>(() => {
    const byTS = new Map<number, TrafficEventPayload>();
    for (const p of data?.traffic.history ?? []) {
      if (Number.isFinite(p.ts) && p.ts > 0) {
        byTS.set(p.ts, p);
      }
    }
    for (const p of trafficHistory) {
      if (Number.isFinite(p.ts) && p.ts > 0) {
        byTS.set(p.ts, p);
      }
    }
    if (byTS.size === 0 && data?.traffic && data.traffic.ts > 0) {
      byTS.set(data.traffic.ts, {
        ts: data.traffic.ts,
        down_bps: data.traffic.down_bps,
        up_bps: data.traffic.up_bps,
        mc_bps: data.traffic.mc_bps,
        qos: data.traffic.qos,
      });
    }
    const merged = Array.from(byTS.values()).sort((a, b) => a.ts - b.ts);
    return merged.length > 120 ? merged.slice(merged.length - 120) : merged;
  }, [trafficHistory, data?.traffic]);

  const chartOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const labels = livePoints.map((p) => formatShortTime(p.ts, 'live'));

    if (!showQos) {
      const maxVal = livePoints.reduce(
        (acc, p) => Math.max(acc, p.down_bps, p.up_bps),
        10_000,
      );
      const { divisor, unit } = trafficAxisUnit(maxVal);

      return {
        grid: { top: 36, right: 20, bottom: 28, left: 62 },
        tooltip: {
          trigger: 'axis',
          backgroundColor: tokens.tooltipBg,
          borderColor: tokens.tooltipBorder,
          textStyle: { color: tokens.tooltipText, fontSize: 12 },
          valueFormatter: (value: unknown) =>
            typeof value === 'number' ? `${value.toFixed(2)} ${unit}` : String(value ?? ''),
        },
        legend: {
          top: 0,
          right: 8,
          textStyle: { color: tokens.muted, fontSize: 12 },
          itemWidth: 12,
          itemHeight: 8,
        },
        xAxis: {
          type: 'category',
          data: labels,
          boundaryGap: false,
          axisLine: { lineStyle: { color: tokens.axisLine } },
          axisLabel: { color: tokens.muted, fontSize: 11 },
        },
        yAxis: {
          type: 'value',
          name: unit,
          nameTextStyle: { color: tokens.muted, fontSize: 11, align: 'right' },
          min: 0,
          axisLabel: { color: tokens.muted, fontSize: 11 },
          splitLine: { lineStyle: { color: tokens.splitLine } },
        },
        series: [
          {
            name: 'Downstream',
            type: 'line',
            smooth: 0.25,
            showSymbol: livePoints.length <= 2,
            data: livePoints.map((p) => Number((p.down_bps / divisor).toFixed(3))),
            lineStyle: { color: tokens.cyan, width: 2 },
            itemStyle: { color: tokens.cyan },
            areaStyle: { color: tokens.cyanSoft },
          },
          {
            name: 'Upstream',
            type: 'line',
            smooth: 0.25,
            showSymbol: livePoints.length <= 2,
            data: livePoints.map((p) => Number((p.up_bps / divisor).toFixed(3))),
            lineStyle: { color: tokens.emerald, width: 2 },
            itemStyle: { color: tokens.emerald },
            areaStyle: { color: tokens.emeraldSoft },
          },
        ],
      };
    }

    // QoS Priority Stack view:
    // Downstream stacked: DS Unicast (qos.ds[0] fallback max(0, down_bps - mc_bps)) + DS Multicast (qos.ds[1] fallback mc_bps).
    // Upstream stacked: US Realtime, US High, US Default, US Background (qos.us[0..3]).
    const getQos = (p: TrafficEventPayload, dir: 'ds' | 'us', idx: number): number => {
      const arr = p.qos?.[dir];
      if (!arr || idx >= arr.length) return 0;
      const val = arr[idx];
      return typeof val === 'number' && Number.isFinite(val) ? val : 0;
    };

    const getDsUnicast = (p: TrafficEventPayload): number => {
      const arr = p.qos?.ds;
      const mc = Number.isFinite(p.mc_bps) ? (p.mc_bps ?? 0) : 0;
      if (arr && arr.length > 0 && typeof arr[0] === 'number' && Number.isFinite(arr[0])) {
        if (arr[0] > 0 || (arr[1] ?? 0) > 0) return arr[0];
      }
      return Math.max(0, p.down_bps - mc);
    };

    const getDsMulticast = (p: TrafficEventPayload): number => {
      const arr = p.qos?.ds;
      const mc = Number.isFinite(p.mc_bps) ? (p.mc_bps ?? 0) : 0;
      if (arr && arr.length > 1 && typeof arr[1] === 'number' && Number.isFinite(arr[1])) {
        if ((arr[0] ?? 0) > 0 || arr[1] > 0) return arr[1];
      }
      return mc;
    };

    const maxVal = livePoints.reduce((acc, p) => {
      const dsSum = getDsUnicast(p) + getDsMulticast(p);
      const usSum = (p.qos?.us ?? []).reduce((a, b) => a + (Number.isFinite(b) ? b : 0), 0);
      return Math.max(acc, dsSum, usSum, p.down_bps, p.up_bps);
    }, 10_000);
    const { divisor, unit } = trafficAxisUnit(maxVal);

    return {
      grid: { top: 44, right: 20, bottom: 28, left: 62 },
      tooltip: {
        trigger: 'axis',
        backgroundColor: tokens.tooltipBg,
        borderColor: tokens.tooltipBorder,
        textStyle: { color: tokens.tooltipText, fontSize: 12 },
        valueFormatter: (value: unknown) =>
          typeof value === 'number' ? `${value.toFixed(2)} ${unit}` : String(value ?? ''),
      },
      legend: {
        top: 0,
        textStyle: { color: tokens.muted, fontSize: 11 },
        itemWidth: 10,
        itemHeight: 8,
      },
      xAxis: {
        type: 'category',
        data: labels,
        boundaryGap: false,
        axisLine: { lineStyle: { color: tokens.axisLine } },
        axisLabel: { color: tokens.muted, fontSize: 11 },
      },
      yAxis: {
        type: 'value',
        name: unit,
        nameTextStyle: { color: tokens.muted, fontSize: 11, align: 'right' },
        min: 0,
        axisLabel: { color: tokens.muted, fontSize: 11 },
        splitLine: { lineStyle: { color: tokens.splitLine } },
      },
      series: [
        {
          name: 'DS Unicast',
          type: 'line',
          stack: 'ds',
          showSymbol: false,
          areaStyle: { opacity: 0.45 },
          lineStyle: { width: 1.2 },
          itemStyle: { color: tokens.cyan },
          data: livePoints.map((p) => Number((getDsUnicast(p) / divisor).toFixed(3))),
        },
        {
          name: 'DS Multicast',
          type: 'line',
          stack: 'ds',
          showSymbol: false,
          areaStyle: { opacity: 0.45 },
          lineStyle: { width: 1.2 },
          itemStyle: { color: tokens.violet },
          data: livePoints.map((p) => Number((getDsMulticast(p) / divisor).toFixed(3))),
        },
        {
          name: 'US Realtime',
          type: 'line',
          stack: 'us',
          showSymbol: false,
          lineStyle: { width: 1.5, type: 'dashed' },
          itemStyle: { color: tokens.emerald },
          data: livePoints.map((p) => Number((getQos(p, 'us', 0) / divisor).toFixed(3))),
        },
        {
          name: 'US High',
          type: 'line',
          stack: 'us',
          showSymbol: false,
          lineStyle: { width: 1.5, type: 'dashed' },
          itemStyle: { color: tokens.amber },
          data: livePoints.map((p) => Number((getQos(p, 'us', 1) / divisor).toFixed(3))),
        },
        {
          name: 'US Default',
          type: 'line',
          stack: 'us',
          showSymbol: false,
          lineStyle: { width: 1.5, type: 'dashed' },
          itemStyle: { color: '#14b8a6' },
          data: livePoints.map((p) => Number((getQos(p, 'us', 2) / divisor).toFixed(3))),
        },
        {
          name: 'US Background',
          type: 'line',
          stack: 'us',
          showSymbol: false,
          lineStyle: { width: 1.2, type: 'dotted' },
          itemStyle: { color: tokens.rose },
          data: livePoints.map((p) => Number((getQos(p, 'us', 3) / divisor).toFixed(3))),
        },
      ],
    };
  }, [livePoints, showQos, theme]);

  if (loading && !data) {
    return <PageSkeleton cards={4} charts={2} />;
  }

  if (error && !data) {
    return <ErrorBanner message={error} onRetry={() => void load()} />;
  }

  if (!data) return null;

  const hasQosData = livePoints.some(
    (p) => (p.qos?.ds?.length ?? 0) > 0 || (p.qos?.us?.length ?? 0) > 0,
  );

  return (
    <div className="space-y-6">
      {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}

      {/* 4 Hero Metric Cards */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        {/* 1. Internet Status */}
        <Card className="transition hover:border-cyan-500/40">
          <button
            type="button"
            onClick={() => onNavigate('/internet')}
            className="w-full cursor-pointer p-5 text-left"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
                Internet Status
              </span>
              <Globe className="h-4 w-4 text-slate-400" />
            </div>
            <div className="mt-3 flex items-center gap-2.5">
              <StatusPill tone={internetTone(data.internet.status)} dot>
                {data.internet.status || 'Unknown'}
              </StatusPill>
            </div>
            <div className="mt-3 flex items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400">
              <span className="truncate">{data.internet.provider || 'WAN Link'}</span>
              <span className="shrink-0 font-mono tabular-nums">
                Up {formatDuration(data.internet.uptime_seconds)}
              </span>
            </div>
          </button>
        </Card>

        {/* 2. Throughput & 24h Volume */}
        <Card className="transition hover:border-cyan-500/40">
          <button
            type="button"
            onClick={() => onNavigate('/internet')}
            className="w-full cursor-pointer p-5 text-left"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
                Live Throughput
              </span>
              <Activity className="h-4 w-4 text-slate-400" />
            </div>
            <div className="mt-3 flex flex-wrap items-baseline gap-x-4 gap-y-1">
              <div className="inline-flex items-center gap-1 text-lg font-semibold text-cyan-600 tabular-nums dark:text-cyan-400">
                <ArrowDown className="h-4 w-4" />
                {formatBps(effectiveDownBps)}
              </div>
              <div className="inline-flex items-center gap-1 text-lg font-semibold text-emerald-600 tabular-nums dark:text-emerald-400">
                <ArrowUp className="h-4 w-4" />
                {formatBps(effectiveUpBps)}
              </div>
            </div>
            <div className="mt-3 flex items-center justify-between text-xs text-slate-500 tabular-nums dark:text-slate-400">
              <span>24h RX: {formatBytes(data.traffic.volume_24h_rx_bytes)}</span>
              <span>TX: {formatBytes(data.traffic.volume_24h_tx_bytes)}</span>
            </div>
          </button>
        </Card>

        {/* 3. Active Clients */}
        <Card className="transition hover:border-cyan-500/40">
          <button
            type="button"
            onClick={() => onNavigate('/devices')}
            className="w-full cursor-pointer p-5 text-left"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
                Active Clients
              </span>
              <Users className="h-4 w-4 text-slate-400" />
            </div>
            <div className="mt-2.5 text-2xl font-bold text-slate-900 tabular-nums dark:text-slate-100">
              {data.clients.total}
            </div>
            <div className="mt-2.5 flex flex-wrap gap-1.5 text-[11px] font-medium tabular-nums">
              <span className="rounded bg-cyan-500/10 px-1.5 py-0.5 text-cyan-700 dark:text-cyan-300">
                LAN {data.clients.lan}
              </span>
              <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 text-emerald-700 dark:text-emerald-300">
                2.4G {data.clients.wifi_24}
              </span>
              <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 text-emerald-700 dark:text-emerald-300">
                5G {data.clients.wifi_5}
              </span>
              {data.clients.wifi_6 > 0 ? (
                <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 text-emerald-700 dark:text-emerald-300">
                  6G {data.clients.wifi_6}
                </span>
              ) : null}
              {(data.clients.wifi_other ?? 0) > 0 ? (
                <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 text-emerald-700 dark:text-emerald-300">
                  Wi-Fi {data.clients.wifi_other}
                </span>
              ) : null}
              <span className="rounded bg-amber-500/10 px-1.5 py-0.5 text-amber-700 dark:text-amber-300">
                Guest {data.clients.guest}
              </span>
              <span className="rounded bg-slate-200/80 px-1.5 py-0.5 text-slate-700 dark:bg-slate-800 dark:text-slate-300">
                VPN {data.clients.vpn}
              </span>
              {(data.clients.other ?? 0) > 0 ? (
                <span className="rounded bg-slate-200/80 px-1.5 py-0.5 text-slate-700 dark:bg-slate-800 dark:text-slate-300">
                  Other {data.clients.other}
                </span>
              ) : null}
            </div>
          </button>
        </Card>

        {/* 4. DSL Sync & SNR or Box CPU/RAM/Temp Fallback */}
        {data.dsl.available ? (
          <Card className="transition hover:border-cyan-500/40">
            <button
              type="button"
              onClick={() => onNavigate('/internet', 'dsl')}
              className="w-full cursor-pointer p-5 text-left"
            >
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
                  DSL Sync &amp; SNR
                </span>
                <Router className="h-4 w-4 text-slate-400" />
              </div>
              <div className="mt-3 flex flex-wrap items-baseline gap-x-3 gap-y-1 text-base font-semibold tabular-nums">
                <span className="text-cyan-600 dark:text-cyan-400">
                  ↓ {formatKbps(data.dsl.down_sync_kbps)}
                </span>
                <span className="text-emerald-600 dark:text-emerald-400">
                  ↑ {formatKbps(data.dsl.up_sync_kbps)}
                </span>
              </div>
              <div className="mt-3 flex items-center justify-between text-xs text-slate-500 tabular-nums dark:text-slate-400">
                <span>SNR Down: {formatDb(data.dsl.snr_down_db)}</span>
                <span>Up: {formatDb(data.dsl.snr_up_db)}</span>
              </div>
            </button>
          </Card>
        ) : data.system.available ? (
          <Card className="transition hover:border-cyan-500/40">
            <button
              type="button"
              onClick={() => onNavigate('/system', 'resources')}
              className="w-full cursor-pointer p-5 text-left"
            >
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
                  Box Resources
                </span>
                <Cpu className="h-4 w-4 text-slate-400" />
              </div>
              <div className="mt-3 grid grid-cols-3 gap-2 tabular-nums">
                <div>
                  <div className="text-[11px] text-slate-500 dark:text-slate-400">CPU</div>
                  <div className="text-lg font-semibold text-cyan-600 dark:text-cyan-400">
                    {data.system.cpu_percent !== null ? `${roundOneDecimal(data.system.cpu_percent)}%` : '—'}
                  </div>
                </div>
                <div>
                  <div className="text-[11px] text-slate-500 dark:text-slate-400">RAM</div>
                  <div className="text-lg font-semibold text-emerald-600 dark:text-emerald-400">
                    {data.system.ram_percent !== null ? `${roundOneDecimal(data.system.ram_percent)}%` : '—'}
                  </div>
                </div>
                <div>
                  <div className="text-[11px] text-slate-500 dark:text-slate-400">Temp</div>
                  <div className="text-lg font-semibold text-amber-600 dark:text-amber-400">
                    {data.system.temp_c !== null ? `${roundOneDecimal(data.system.temp_c)}°C` : '—'}
                  </div>
                </div>
              </div>
              <div className="mt-2 text-xs text-slate-500 dark:text-slate-400">
                Non-DSL uplink · System fallback
              </div>
            </button>
          </Card>
        ) : (
          <Card className="transition hover:border-cyan-500/40">
            <button
              type="button"
              onClick={() => onNavigate('/internet')}
              className="w-full cursor-pointer p-5 text-left"
            >
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium tracking-wide text-slate-500 uppercase dark:text-slate-400">
                  WAN Link Rate
                </span>
                <Router className="h-4 w-4 text-slate-400" />
              </div>
              <div className="mt-3 text-lg font-semibold text-slate-900 tabular-nums dark:text-slate-100">
                {formatBps(effectiveDownBps)} / {formatBps(effectiveUpBps)}
              </div>
              <div className="mt-3 text-xs text-slate-500 dark:text-slate-400">
                Multicast: <span className="tabular-nums">{formatBps(effectiveMcBps)}</span>
              </div>
            </button>
          </Card>
        )}
      </div>

      {/* Live Online-Monitor Chart */}
      <Card>
        <CardHeader
          title="Live Online Monitor"
          subtitle="Adaptive polling: 10s while viewing · 60s when idle"
          icon={<Activity className="h-4 w-4" />}
          action={
            <div className="flex items-center gap-3">
              <button
                type="button"
                aria-pressed={showQos}
                onClick={() => setShowQos((prev) => !prev)}
                className={`inline-flex cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition ${
                  showQos
                    ? 'border-cyan-500/40 bg-cyan-500/15 text-cyan-700 dark:text-cyan-300'
                    : 'border-slate-200 bg-slate-50 text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700'
                }`}
                title={
                  hasQosData
                    ? 'Toggle QoS priority breakdown'
                    : 'QoS priority queues will display when reported by the router'
                }
              >
                <Layers className="h-3.5 w-3.5" />
                QoS Priority Stack
              </button>
              <button
                type="button"
                onClick={() => onNavigate('/internet')}
                className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
              >
                History <ArrowRight className="h-3.5 w-3.5" />
              </button>
            </div>
          }
        />
        <div className="p-4">
          {livePoints.length === 0 ? (
            <EmptyState
              compact
              icon={<Activity className="h-5 w-5" />}
              title="Waiting for live traffic samples"
              description="Samples stream automatically as the fast collector polls the FRITZ!Box."
            />
          ) : (
            <EChart option={chartOption} height={280} resetKey={theme} />
          )}
        </div>
      </Card>

      {/* Wi-Fi Summary + Connection Details */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader
            title="Wi-Fi Bands"
            subtitle="Active radios and associated client counts"
            icon={<Wifi className="h-4 w-4" />}
            action={
              <button
                type="button"
                onClick={() => onNavigate('/wifi')}
                className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
              >
                Details <ArrowRight className="h-3.5 w-3.5" />
              </button>
            }
          />
          <div className="p-5">
            {data.wifi_summary.length === 0 ? (
              <EmptyState
                compact
                icon={<Wifi className="h-5 w-5" />}
                title="No Wi-Fi radios reported"
              />
            ) : (
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                {data.wifi_summary.map((radio, idx) => (
                  <button
                    type="button"
                    key={`${radio.band}-${idx}`}
                    onClick={() => onNavigate('/wifi')}
                    className="flex cursor-pointer items-center justify-between rounded-lg border border-slate-200 bg-slate-50 px-3.5 py-3 text-left transition hover:border-cyan-500/40 dark:border-slate-800 dark:bg-slate-800/40"
                  >
                    <div>
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                          {normalizeBandLabel(radio.band)}
                        </span>
                        <StatusPill tone={radio.enabled ? 'emerald' : 'slate'} dot>
                          {radio.enabled ? 'On' : 'Off'}
                        </StatusPill>
                      </div>
                      <div className="mt-1 text-xs text-slate-500 tabular-nums dark:text-slate-400">
                        Channel {radio.channel > 0 ? radio.channel : '—'}
                      </div>
                    </div>
                    <div className="text-right">
                      <div className="text-lg font-semibold text-slate-900 tabular-nums dark:text-slate-100">
                        {radio.clients}
                      </div>
                      <div className="text-[11px] text-slate-500 dark:text-slate-400">clients</div>
                    </div>
                  </button>
                ))}
              </div>
            )}
          </div>
        </Card>

        <Card>
          <CardHeader
            title="Connection Details"
            subtitle="External addressing and device metadata"
            icon={<Router className="h-4 w-4" />}
            action={
              <button
                type="button"
                onClick={() => onNavigate('/internet')}
                className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
              >
                Internet <ArrowRight className="h-3.5 w-3.5" />
              </button>
            }
          />
          <dl className="grid grid-cols-1 gap-x-6 gap-y-4 p-5 text-sm sm:grid-cols-2">
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">External IPv4</dt>
              <dd className="mt-1 font-mono text-sm font-medium text-slate-900 tabular-nums dark:text-slate-100">
                {data.internet.ipv4 || '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">IPv6 Prefix</dt>
              <dd className="mt-1 font-mono text-sm font-medium break-all text-slate-900 tabular-nums dark:text-slate-100">
                {data.internet.ipv6_prefix || '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">FRITZ!OS Version</dt>
              <dd className="mt-1">
                <button
                  type="button"
                  onClick={() => onNavigate('/system')}
                  className="flex cursor-pointer flex-wrap items-center gap-2 rounded-md text-left font-mono font-medium text-slate-900 tabular-nums transition hover:text-cyan-700 hover:underline dark:text-slate-100 dark:hover:text-cyan-300"
                >
                  <span>{data.device.fritz_os || '—'}</span>
                  {data.device.update_available ? (
                    <StatusPill tone="amber" dot>
                      Update available
                    </StatusPill>
                  ) : null}
                </button>
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">Router Uptime</dt>
              <dd className="mt-1">
                <button
                  type="button"
                  onClick={() => onNavigate('/system')}
                  className="cursor-pointer font-mono font-medium text-slate-900 tabular-nums transition hover:text-cyan-700 hover:underline dark:text-slate-100 dark:hover:text-cyan-300"
                >
                  {formatDuration(data.device.uptime_seconds)}
                </button>
              </dd>
            </div>
          </dl>
        </Card>
      </div>

      {/* Recent Events & WAN Changes */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader
            title="Recent Events"
            subtitle="Latest entries from the reboot-surviving event log"
            action={
              <button
                type="button"
                onClick={() => onNavigate('/system', 'logs')}
                className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
              >
                All logs <ArrowRight className="h-3.5 w-3.5" />
              </button>
            }
          />
          {data.recent_events.length === 0 ? (
            <EmptyState compact title="No recent events" />
          ) : (
            <ul className="divide-y divide-slate-200 dark:divide-slate-800">
              {data.recent_events.slice(0, 8).map((ev, idx) => (
                <li key={`${ev.ts}-${idx}`} className="flex items-start gap-3 px-5 py-3 text-xs">
                  <StatusPill tone="slate" className="mt-0.5 shrink-0 uppercase">
                    {ev.category}
                  </StatusPill>
                  <div className="min-w-0 flex-1">
                    <p className="text-slate-800 dark:text-slate-200">{ev.message}</p>
                    <p className="mt-0.5 text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
                      {formatRelativeTime(ev.ts)}
                    </p>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Card>

        <Card>
          <CardHeader
            title="Recent WAN Changes"
            subtitle="IP changes and reconnect events"
            action={
              <button
                type="button"
                onClick={() => onNavigate('/internet', 'wan-history')}
                className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
              >
                History <ArrowRight className="h-3.5 w-3.5" />
              </button>
            }
          />
          {data.recent_wan_changes.length === 0 ? (
            <EmptyState compact title="No recent WAN changes recorded" />
          ) : (
            <ul className="divide-y divide-slate-200 dark:divide-slate-800">
              {data.recent_wan_changes.slice(0, 8).map((ch, idx) => (
                <li key={`${ch.ts}-${idx}`} className="px-5 py-3 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <StatusPill tone={ch.type.toLowerCase().includes('recon') ? 'amber' : 'cyan'}>
                      {ch.type}
                    </StatusPill>
                    <span className="text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
                      {formatRelativeTime(ch.ts)}
                    </span>
                  </div>
                  <div className="mt-1.5 flex flex-wrap items-center gap-1.5 font-mono text-[11px] tabular-nums">
                    <span className="text-slate-500 line-through dark:text-slate-400">
                      {ch.old_value || '—'}
                    </span>
                    <ArrowRight className="h-3 w-3 text-slate-400" />
                    <span className="font-medium text-slate-900 dark:text-slate-100">
                      {ch.new_value || '—'}
                    </span>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>
    </div>
  );
}
