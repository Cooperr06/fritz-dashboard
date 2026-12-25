import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  BarChart3,
  Cable,
  Globe,
  History,
  Info,
  Shield,
  ShieldCheck,
} from 'lucide-react';
import type { EChartsCoreOption } from 'echarts/core';
import { api } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import type { DslResponse, InternetResponse, TimeRange } from '../types/api';
import {
  formatDb,
  formatDuration,
  formatKbps,
  formatNumber,
  formatShortTime,
  formatTimestamp,
  trafficAxisUnit,
} from '../utils/format';
import type { ThemeMode } from '../utils/theme';
import { chartThemeTokens, EChart } from '../components/EChart';
import type { RoutePath } from '../components/AppShell';
import {
  Card,
  CardHeader,
  EmptyState,
  ErrorBanner,
  PageSkeleton,
  StatusPill,
} from '../components/StateBlocks';

interface InternetDslPageProps {
  range: TimeRange;
  theme: ThemeMode;
  revisions: StreamRevisions;
  onNavigate: (path: RoutePath) => void;
}

export function InternetDslPage({ range, theme, revisions, onNavigate }: InternetDslPageProps) {
  const [internet, setInternet] = useState<InternetResponse | null>(null);
  const [dsl, setDsl] = useState<DslResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [internetError, setInternetError] = useState<string | null>(null);
  const [dslError, setDslError] = useState<string | null>(null);

  const load = useCallback(
    async (signal?: AbortSignal, background = false) => {
      const [inetResult, dslResult] = await Promise.allSettled([
        api.internet(range, signal, background),
        api.dsl(range, signal, background),
      ]);
      if (signal?.aborted) return;

      if (inetResult.status === 'fulfilled') {
        setInternet(inetResult.value);
        setInternetError(null);
      } else {
        setInternetError(
          inetResult.reason instanceof Error
            ? inetResult.reason.message
            : 'Failed to load internet metrics.',
        );
      }

      if (dslResult.status === 'fulfilled') {
        setDsl(dslResult.value);
        setDslError(null);
      } else {
        setDslError(
          dslResult.reason instanceof Error
            ? dslResult.reason.message
            : 'Failed to load DSL diagnostics.',
        );
      }

      setLoading(false);
    },
    [range],
  );

  const revSum = revisions.wan + revisions.dsl;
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

  const throughputOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const series = internet?.series ?? [];
    const maxVal = series.reduce((acc, p) => Math.max(acc, p.down_bps, p.up_bps), 10_000);
    const { divisor, unit } = trafficAxisUnit(maxVal);

    return {
      grid: { top: 36, right: 20, bottom: 28, left: 64 },
      tooltip: {
        trigger: 'axis',
        backgroundColor: tokens.tooltipBg,
        borderColor: tokens.tooltipBorder,
        textStyle: { color: tokens.tooltipText, fontSize: 12 },
        valueFormatter: (val: unknown) =>
          typeof val === 'number' ? `${val.toFixed(2)} ${unit}` : String(val ?? ''),
      },
      legend: {
        top: 0,
        right: 8,
        textStyle: { color: tokens.muted, fontSize: 12 },
      },
      xAxis: {
        type: 'category',
        boundaryGap: false,
        data: series.map((p) => formatShortTime(p.ts, range)),
        axisLine: { lineStyle: { color: tokens.axisLine } },
        axisLabel: { color: tokens.muted, fontSize: 11 },
      },
      yAxis: {
        type: 'value',
        min: 0,
        name: unit,
        nameTextStyle: { color: tokens.muted, fontSize: 11, align: 'right' },
        axisLabel: { color: tokens.muted, fontSize: 11 },
        splitLine: { lineStyle: { color: tokens.splitLine } },
      },
      series: [
        {
          name: 'Downstream',
          type: 'line',
          showSymbol: false,
          smooth: 0.2,
          lineStyle: { color: tokens.cyan, width: 2 },
          itemStyle: { color: tokens.cyan },
          areaStyle: { color: tokens.cyanSoft },
          data: series.map((p) => Number((p.down_bps / divisor).toFixed(3))),
        },
        {
          name: 'Upstream',
          type: 'line',
          showSymbol: false,
          smooth: 0.2,
          lineStyle: { color: tokens.emerald, width: 2 },
          itemStyle: { color: tokens.emerald },
          areaStyle: { color: tokens.emeraldSoft },
          data: series.map((p) => Number((p.up_bps / divisor).toFixed(3))),
        },
      ],
    };
  }, [internet?.series, range, theme]);

  const dailyVolumeOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const items = internet?.daily_volume ?? [];
    const maxBytes = items.reduce((acc, d) => Math.max(acc, d.rx_bytes, d.tx_bytes), 1024 * 1024);
    const useGib = maxBytes >= 1024 ** 3;
    const divisor = useGib ? 1024 ** 3 : 1024 ** 2;
    const unit = useGib ? 'GiB' : 'MiB';

    return {
      grid: { top: 36, right: 20, bottom: 32, left: 60 },
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        backgroundColor: tokens.tooltipBg,
        borderColor: tokens.tooltipBorder,
        textStyle: { color: tokens.tooltipText, fontSize: 12 },
        valueFormatter: (val: unknown) =>
          typeof val === 'number' ? `${val.toFixed(2)} ${unit}` : String(val ?? ''),
      },
      legend: {
        top: 0,
        right: 8,
        textStyle: { color: tokens.muted, fontSize: 12 },
      },
      xAxis: {
        type: 'category',
        data: items.map((d) => d.day),
        axisLine: { lineStyle: { color: tokens.axisLine } },
        axisLabel: { color: tokens.muted, fontSize: 11 },
      },
      yAxis: {
        type: 'value',
        name: unit,
        nameTextStyle: { color: tokens.muted, fontSize: 11, align: 'right' },
        axisLabel: { color: tokens.muted, fontSize: 11 },
        splitLine: { lineStyle: { color: tokens.splitLine } },
      },
      series: [
        {
          name: 'Received',
          type: 'bar',
          barMaxWidth: 26,
          itemStyle: { color: tokens.cyan, borderRadius: [4, 4, 0, 0] },
          data: items.map((d) => Number((d.rx_bytes / divisor).toFixed(2))),
        },
        {
          name: 'Sent',
          type: 'bar',
          barMaxWidth: 26,
          itemStyle: { color: tokens.emerald, borderRadius: [4, 4, 0, 0] },
          data: items.map((d) => Number((d.tx_bytes / divisor).toFixed(2))),
        },
      ],
    };
  }, [internet?.daily_volume, theme]);

  const dslSyncOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const series = dsl?.series ?? [];
    return {
      grid: { top: 38, right: 20, bottom: 28, left: 64 },
      tooltip: {
        trigger: 'axis',
        backgroundColor: tokens.tooltipBg,
        borderColor: tokens.tooltipBorder,
        textStyle: { color: tokens.tooltipText, fontSize: 12 },
        valueFormatter: (val: unknown) =>
          typeof val === 'number' ? `${val.toFixed(1)} Mbit/s` : String(val ?? ''),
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
        name: 'Mbit/s',
        nameTextStyle: { color: tokens.muted, fontSize: 11 },
        axisLabel: { color: tokens.muted, fontSize: 11 },
        splitLine: { lineStyle: { color: tokens.splitLine } },
      },
      series: [
        {
          name: 'Down Sync',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.cyan, width: 2 },
          itemStyle: { color: tokens.cyan },
          data: series.map((p) => Number((p.down_sync_kbps / 1000).toFixed(2))),
        },
        {
          name: 'Down Max',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.sky, width: 1.5, type: 'dashed' },
          itemStyle: { color: tokens.sky },
          data: series.map((p) => Number((p.down_max_kbps / 1000).toFixed(2))),
        },
        {
          name: 'Up Sync',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.emerald, width: 2 },
          itemStyle: { color: tokens.emerald },
          data: series.map((p) => Number((p.up_sync_kbps / 1000).toFixed(2))),
        },
        {
          name: 'Up Max',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.amber, width: 1.5, type: 'dashed' },
          itemStyle: { color: tokens.amber },
          data: series.map((p) => Number((p.up_max_kbps / 1000).toFixed(2))),
        },
      ],
    };
  }, [dsl?.series, range, theme]);

  const dslSnrOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const series = dsl?.series ?? [];
    return {
      grid: { top: 38, right: 20, bottom: 28, left: 52 },
      tooltip: {
        trigger: 'axis',
        backgroundColor: tokens.tooltipBg,
        borderColor: tokens.tooltipBorder,
        textStyle: { color: tokens.tooltipText, fontSize: 12 },
        valueFormatter: (val: unknown) =>
          typeof val === 'number' ? `${val.toFixed(1)} dB` : String(val ?? ''),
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
        name: 'dB',
        nameTextStyle: { color: tokens.muted, fontSize: 11 },
        axisLabel: { color: tokens.muted, fontSize: 11 },
        splitLine: { lineStyle: { color: tokens.splitLine } },
      },
      series: [
        {
          name: 'SNR Down',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.cyan, width: 2 },
          itemStyle: { color: tokens.cyan },
          data: series.map((p) => p.snr_down_db),
        },
        {
          name: 'SNR Up',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.emerald, width: 2 },
          itemStyle: { color: tokens.emerald },
          data: series.map((p) => p.snr_up_db),
        },
        {
          name: 'Atten. Down',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.amber, width: 1.5, type: 'dashed' },
          itemStyle: { color: tokens.amber },
          data: series.map((p) => p.attenuation_down_db),
        },
        {
          name: 'Atten. Up',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.rose, width: 1.5, type: 'dashed' },
          itemStyle: { color: tokens.rose },
          data: series.map((p) => p.attenuation_up_db),
        },
      ],
    };
  }, [dsl?.series, range, theme]);

  const dslErrorOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const series = dsl?.series ?? [];
    const delta = (key: 'crc_down' | 'fec_down' | 'hec_down' | 'ses_down') =>
      series.map((p, idx) => {
        if (idx === 0) return 0;
        const prev = series[idx - 1];
        if (!prev) return 0;
        const diff = p[key] - prev[key];
        return diff >= 0 ? diff : p[key];
      });

    return {
      grid: { top: 38, right: 20, bottom: 28, left: 56 },
      tooltip: {
        trigger: 'axis',
        backgroundColor: tokens.tooltipBg,
        borderColor: tokens.tooltipBorder,
        textStyle: { color: tokens.tooltipText, fontSize: 12 },
      },
      legend: { top: 0, textStyle: { color: tokens.muted, fontSize: 11 } },
      xAxis: {
        type: 'category',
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
          name: 'CRC Δ',
          type: 'bar',
          itemStyle: { color: tokens.rose },
          data: delta('crc_down'),
        },
        {
          name: 'FEC Δ',
          type: 'bar',
          itemStyle: { color: tokens.amber },
          data: delta('fec_down'),
        },
        {
          name: 'HEC Δ',
          type: 'bar',
          itemStyle: { color: tokens.violet },
          data: delta('hec_down'),
        },
        {
          name: 'SES Δ',
          type: 'line',
          showSymbol: false,
          lineStyle: { color: tokens.rose, width: 2, type: 'dashed' },
          itemStyle: { color: tokens.rose },
          data: delta('ses_down'),
        },
      ],
    };
  }, [dsl?.series, range, theme]);

  if (loading && !internet && !dsl) {
    return <PageSkeleton cards={4} charts={3} />;
  }

  return (
    <div className="space-y-6">
      {internetError ? <ErrorBanner message={internetError} onRetry={() => void load()} /> : null}
      {dslError ? <ErrorBanner message={dslError} onRetry={() => void load()} /> : null}

      {/* Throughput History */}
      <Card>
        <CardHeader
          title="WAN Throughput History"
          subtitle={`Range: ${range}`}
          icon={<Activity className="h-4 w-4" />}
          action={
            internet?.resolution ? (
              <StatusPill tone="cyan" className="font-mono uppercase">
                {internet.resolution}
              </StatusPill>
            ) : null
          }
        />
        <div className="p-4">
          {!internet || internet.series.length === 0 ? (
            <EmptyState
              compact
              title="No throughput samples in selected range"
              description="Data points appear as the collector records WAN traffic."
            />
          ) : (
            <EChart option={throughputOption} height={290} />
          )}
        </div>
      </Card>

      {/* Daily Volume */}
      <Card>
        <CardHeader
          title="Daily Transferred Volume"
          subtitle="Total received and sent bytes per day"
          icon={<BarChart3 className="h-4 w-4" />}
        />
        <div className="p-4">
          {!internet || internet.daily_volume.length === 0 ? (
            <EmptyState compact title="No daily volume history available yet" />
          ) : (
            <EChart option={dailyVolumeOption} height={240} />
          )}
        </div>
      </Card>

      {/* DSL Section */}
      {dsl && dsl.available ? (
        <div className="space-y-4">
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <Card className="p-4">
              <div className="text-xs text-slate-500 dark:text-slate-400">Sync / Max Down</div>
              <div className="mt-1.5 text-lg font-semibold text-cyan-600 tabular-nums dark:text-cyan-400">
                {formatKbps(dsl.current.down_sync_kbps)}
              </div>
              <div className="mt-1 text-xs text-slate-500 tabular-nums dark:text-slate-400">
                Capacity: {formatKbps(dsl.current.down_max_kbps)}
              </div>
            </Card>
            <Card className="p-4">
              <div className="text-xs text-slate-500 dark:text-slate-400">Sync / Max Up</div>
              <div className="mt-1.5 text-lg font-semibold text-emerald-600 tabular-nums dark:text-emerald-400">
                {formatKbps(dsl.current.up_sync_kbps)}
              </div>
              <div className="mt-1 text-xs text-slate-500 tabular-nums dark:text-slate-400">
                Capacity: {formatKbps(dsl.current.up_max_kbps)}
              </div>
            </Card>
            <Card className="p-4">
              <div className="text-xs text-slate-500 dark:text-slate-400">SNR Margin (D / U)</div>
              <div className="mt-1.5 text-lg font-semibold text-slate-900 tabular-nums dark:text-slate-100">
                {formatDb(dsl.current.snr_down_db)} / {formatDb(dsl.current.snr_up_db)}
              </div>
              <div className="mt-1 text-xs text-slate-500 tabular-nums dark:text-slate-400">
                Atten: {formatDb(dsl.current.attenuation_down_db)} /{' '}
                {formatDb(dsl.current.attenuation_up_db)}
              </div>
            </Card>
            <Card className="p-4">
              <div className="text-xs text-slate-500 dark:text-slate-400">Line Retrains</div>
              <div className="mt-1.5 flex items-center gap-2">
                <span
                  className={`text-lg font-semibold tabular-nums ${
                    dsl.current.retrains > 0
                      ? 'text-rose-600 dark:text-rose-400'
                      : 'text-slate-900 dark:text-slate-100'
                  }`}
                >
                  {formatNumber(dsl.current.retrains)}
                </span>
                {dsl.current.retrains > 0 ? <StatusPill tone="rose">Attention</StatusPill> : null}
              </div>
              <div className="mt-1 text-xs text-slate-500 tabular-nums dark:text-slate-400">
                ES: {formatNumber(dsl.current.es_down)} · SES: {formatNumber(dsl.current.ses_down)}
              </div>
            </Card>
          </div>

          <div className="grid grid-cols-1 gap-6 xl:grid-cols-2">
            <Card>
              <CardHeader
                title="Sync Rate vs. Max Capacity"
                icon={<Cable className="h-4 w-4" />}
              />
              <div className="p-4">
                {dsl.series.length === 0 ? (
                  <EmptyState compact title="No DSL sync history" />
                ) : (
                  <EChart option={dslSyncOption} height={240} />
                )}
              </div>
            </Card>
            <Card>
              <CardHeader title="SNR Margin & Attenuation" icon={<Cable className="h-4 w-4" />} />
              <div className="p-4">
                {dsl.series.length === 0 ? (
                  <EmptyState compact title="No DSL SNR history" />
                ) : (
                  <EChart option={dslSnrOption} height={240} />
                )}
              </div>
            </Card>
          </div>

          <Card>
            <CardHeader
              title="DSL Error Counters & Trend"
              subtitle="CRC, FEC, HEC, ES, SES, and retrain counters"
            />
            <div className="grid grid-cols-2 gap-3 border-b border-slate-200 px-5 py-4 text-xs sm:grid-cols-4 lg:grid-cols-7 dark:border-slate-800">
              {[
                { label: 'CRC Down', value: dsl.current.crc_down, warn: 'rose' as const },
                { label: 'CRC Up', value: dsl.current.crc_up, warn: 'rose' as const },
                { label: 'FEC Down', value: dsl.current.fec_down, warn: 'amber' as const },
                { label: 'FEC Up', value: dsl.current.fec_up, warn: 'amber' as const },
                { label: 'HEC Down', value: dsl.current.hec_down, warn: 'amber' as const },
                { label: 'ES Down', value: dsl.current.es_down, warn: 'amber' as const },
                { label: 'SES Down', value: dsl.current.ses_down, warn: 'rose' as const },
              ].map((item) => (
                <div
                  key={item.label}
                  className={`rounded-lg border px-3 py-2 ${
                    item.value > 0
                      ? item.warn === 'rose'
                        ? 'border-rose-500/30 bg-rose-500/10'
                        : 'border-amber-500/30 bg-amber-500/10'
                      : 'border-slate-200 bg-slate-50 dark:border-slate-800 dark:bg-slate-800/40'
                  }`}
                >
                  <div className="text-[11px] text-slate-500 dark:text-slate-400">{item.label}</div>
                  <div
                    className={`mt-0.5 font-mono text-sm font-semibold tabular-nums ${
                      item.value > 0
                        ? item.warn === 'rose'
                          ? 'text-rose-700 dark:text-rose-300'
                          : 'text-amber-700 dark:text-amber-300'
                        : 'text-slate-900 dark:text-slate-100'
                    }`}
                  >
                    {formatNumber(item.value)}
                  </div>
                </div>
              ))}
            </div>
            <div className="p-4">
              {dsl.series.length < 2 ? (
                <EmptyState compact title="Not enough samples to compute error deltas yet" />
              ) : (
                <EChart option={dslErrorOption} height={210} />
              )}
            </div>
          </Card>
        </div>
      ) : dsl && !dsl.available ? (
        <Card className="p-5">
          <div className="flex items-start gap-3">
            <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-slate-100 text-slate-500 dark:bg-slate-800 dark:text-slate-400">
              <Info className="h-5 w-5" />
            </div>
            <div>
              <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                DSL Line Diagnostics Unavailable
              </h3>
              <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
                This device does not expose DSL line statistics (for example Fiber, Cable, LTE, or
                IP-Client setups). WAN throughput, addressing, and port mappings remain available.
              </p>
            </div>
          </div>
        </Card>
      ) : null}

      {/* Addressing & Security Grid */}
      {internet ? (
        <Card>
          <CardHeader
            title="Addressing & Security"
            subtitle="External IP assignment, DNS resolvers, firewall, and dynamic DNS"
            icon={<Globe className="h-4 w-4" />}
          />
          <dl className="grid grid-cols-1 gap-5 p-5 text-sm sm:grid-cols-2 lg:grid-cols-3">
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">IPv4 Address</dt>
              <dd className="mt-1 font-mono text-slate-900 tabular-nums dark:text-slate-100">
                {internet.addressing.ipv4 || '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">IPv4 Gateway</dt>
              <dd className="mt-1 font-mono text-slate-900 tabular-nums dark:text-slate-100">
                {internet.addressing.gateway || '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">IPv4 DNS Servers</dt>
              <dd className="mt-1 font-mono text-xs text-slate-900 tabular-nums dark:text-slate-100">
                {internet.addressing.dns_ipv4.length > 0
                  ? internet.addressing.dns_ipv4.join(', ')
                  : '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">IPv6 Address</dt>
              <dd className="mt-1 font-mono text-xs break-all text-slate-900 tabular-nums dark:text-slate-100">
                {internet.addressing.ipv6 || '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">Delegated IPv6 Prefix</dt>
              <dd className="mt-1 font-mono text-xs break-all text-slate-900 tabular-nums dark:text-slate-100">
                {internet.addressing.ipv6_prefix || '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">IPv6 DNS Servers</dt>
              <dd className="mt-1 font-mono text-xs break-all text-slate-900 tabular-nums dark:text-slate-100">
                {internet.addressing.dns_ipv6.length > 0
                  ? internet.addressing.dns_ipv6.join(', ')
                  : '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">IPv6 Firewall</dt>
              <dd className="mt-1.5">
                {internet.addressing.ipv6_firewall_enabled === null ? (
                  <StatusPill tone="slate">Unknown</StatusPill>
                ) : internet.addressing.ipv6_firewall_enabled ? (
                  <StatusPill tone="emerald">
                    <ShieldCheck className="h-3.5 w-3.5" /> Enabled
                  </StatusPill>
                ) : (
                  <StatusPill tone="amber">
                    <Shield className="h-3.5 w-3.5" /> Disabled
                  </StatusPill>
                )}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">Dynamic DNS (DDNS)</dt>
              <dd className="mt-1.5 space-y-1">
                <StatusPill tone={internet.addressing.ddns.enabled ? 'cyan' : 'slate'}>
                  {internet.addressing.ddns.enabled
                    ? internet.addressing.ddns.status || 'Enabled'
                    : 'Disabled'}
                </StatusPill>
                {internet.addressing.ddns.enabled &&
                (internet.addressing.ddns.provider || internet.addressing.ddns.domain) ? (
                  <div className="font-mono text-xs text-slate-600 dark:text-slate-400">
                    {[internet.addressing.ddns.provider, internet.addressing.ddns.domain]
                      .filter(Boolean)
                      .join(' · ')}
                  </div>
                ) : null}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">MyFRITZ!</dt>
              <dd className="mt-1.5">
                <StatusPill tone={internet.addressing.myfritz.enabled ? 'emerald' : 'slate'}>
                  {internet.addressing.myfritz.enabled
                    ? internet.addressing.myfritz.state || 'Enabled'
                    : 'Disabled'}
                </StatusPill>
              </dd>
            </div>
          </dl>
        </Card>
      ) : null}

      {/* Read-Only IPv4 Port Mappings */}
      {internet ? (
        <Card>
          <CardHeader
            title="IPv4 Port Mappings"
            subtitle="Read-only view of configured forwarding rules"
            action={<StatusPill tone="slate">Read-only</StatusPill>}
          />
          {internet.port_mappings.length === 0 ? (
            <EmptyState compact title="No IPv4 port mappings configured" />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs">
                <thead className="sticky top-0 bg-slate-100 text-[11px] font-semibold tracking-wide text-slate-500 uppercase dark:bg-slate-800/70 dark:text-slate-400">
                  <tr>
                    <th className="px-5 py-2.5">Status</th>
                    <th className="px-4 py-2.5">Description</th>
                    <th className="px-4 py-2.5">Protocol</th>
                    <th className="px-4 py-2.5">External Port</th>
                    <th className="px-4 py-2.5">Internal Client</th>
                    <th className="px-4 py-2.5">Internal Port</th>
                    <th className="px-5 py-2.5">Lease</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
                  {internet.port_mappings.map((pm, idx) => (
                    <tr
                      key={`${pm.protocol}-${pm.external_port}-${pm.internal_client}-${idx}`}
                      className="hover:bg-slate-50 dark:hover:bg-slate-800/40"
                    >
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
                      <td className="px-4 py-2.5 font-mono tabular-nums">
                        <button
                          type="button"
                          onClick={() => onNavigate('/network')}
                          className="cursor-pointer text-cyan-700 hover:underline dark:text-cyan-300"
                          title="Open Network & Mesh"
                        >
                          {pm.internal_client}
                        </button>
                      </td>
                      <td className="px-4 py-2.5 font-mono tabular-nums">{pm.internal_port}</td>
                      <td className="px-5 py-2.5 font-mono text-slate-500 tabular-nums dark:text-slate-400">
                        {pm.lease_duration > 0 ? formatDuration(pm.lease_duration) : 'Permanent'}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      ) : null}

      {/* WAN IP & Reconnect History */}
      {internet ? (
        <Card>
          <CardHeader
            title="WAN IP & Reconnect History"
            subtitle="Chronological log of external address changes and reconnects"
            icon={<History className="h-4 w-4" />}
          />
          {internet.wan_history.length === 0 ? (
            <EmptyState compact title="No WAN IP changes recorded in selected range" />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs">
                <thead className="sticky top-0 bg-slate-100 text-[11px] font-semibold tracking-wide text-slate-500 uppercase dark:bg-slate-800/70 dark:text-slate-400">
                  <tr>
                    <th className="px-5 py-2.5">Timestamp</th>
                    <th className="px-4 py-2.5">Type</th>
                    <th className="px-4 py-2.5">Previous Value</th>
                    <th className="px-5 py-2.5">New Value</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
                  {internet.wan_history.map((row, idx) => (
                    <tr key={`${row.ts}-${idx}`} className="hover:bg-slate-50 dark:hover:bg-slate-800/40">
                      <td className="px-5 py-2.5 font-mono whitespace-nowrap text-slate-600 tabular-nums dark:text-slate-400">
                        {formatTimestamp(row.ts, true)}
                      </td>
                      <td className="px-4 py-2.5">
                        <StatusPill
                          tone={row.type.toLowerCase().includes('recon') ? 'amber' : 'cyan'}
                        >
                          {row.type}
                        </StatusPill>
                      </td>
                      <td className="px-4 py-2.5 font-mono text-slate-500 tabular-nums dark:text-slate-400">
                        {row.old_value || '—'}
                      </td>
                      <td className="px-5 py-2.5 font-mono font-medium text-slate-900 tabular-nums dark:text-slate-100">
                        {row.new_value || '—'}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      ) : null}

    </div>
  );
}
