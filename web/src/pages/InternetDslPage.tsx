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
import { useSseReload } from '../hooks/useSseReload';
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
import { ipv4ToNumber } from '../utils/table';
import type { ThemeMode } from '../utils/theme';
import { chartThemeTokens, EChart, timeSeriesDataZoom } from '../components/EChart';
import { DataTable, type DataTableColumn } from '../components/DataTable';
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
  onNavigate: (path: RoutePath, section?: string) => void;
  onOpenDevice?: (mac: string) => void;
  scrollSection?: { section: string; seq: number } | null;
}

type PortMappingRow = InternetResponse['port_mappings'][number];
type WanHistoryRow = InternetResponse['wan_history'][number];

export function InternetDslPage({
  range,
  theme,
  revisions,
  onNavigate,
  onOpenDevice,
  scrollSection,
}: InternetDslPageProps) {
  const [internet, setInternet] = useState<InternetResponse | null>(null);
  const [dsl, setDsl] = useState<DslResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [internetError, setInternetError] = useState<string | null>(null);
  const [dslError, setDslError] = useState<string | null>(null);
  const lastScrollSeqRef = useRef<number | null>(null);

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
  useSseReload(load, revSum);

  useEffect(() => {
    if (!scrollSection || loading) return;
    if (lastScrollSeqRef.current === scrollSection.seq) return;
    const el = document.getElementById(scrollSection.section);
    if (!el) return;
    lastScrollSeqRef.current = scrollSection.seq;
    const rafId = window.requestAnimationFrame(() => {
      el.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
    return () => window.cancelAnimationFrame(rafId);
  }, [scrollSection, loading, internet, dsl]);

  const throughputOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const series = internet?.series ?? [];
    const maxVal = series.reduce((acc, p) => Math.max(acc, p.down_bps, p.up_bps), 10_000);
    const { divisor, unit } = trafficAxisUnit(maxVal);

    return {
      grid: { top: 36, right: 20, bottom: 48, left: 64 },
      dataZoom: timeSeriesDataZoom(tokens),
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
      grid: { top: 38, right: 20, bottom: 48, left: 64 },
      dataZoom: timeSeriesDataZoom(tokens),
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
      grid: { top: 38, right: 20, bottom: 48, left: 52 },
      dataZoom: timeSeriesDataZoom(tokens),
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

  const portMappingColumns = useMemo<DataTableColumn<PortMappingRow>[]>(
    () => [
      {
        key: 'enabled',
        label: 'Status',
        sortValue: (pm) => (pm.enabled ? 1 : 0),
        searchValue: (pm) => (pm.enabled ? 'Active' : 'Disabled'),
        render: (pm) => (
          <StatusPill tone={pm.enabled ? 'emerald' : 'slate'} dot>
            {pm.enabled ? 'Active' : 'Disabled'}
          </StatusPill>
        ),
      },
      {
        key: 'description',
        label: 'Description',
        sortValue: (pm) => pm.description || '',
        searchValue: (pm) => pm.description || '',
        cellClassName: 'font-medium text-slate-900 dark:text-slate-100',
        render: (pm) => pm.description || '—',
      },
      {
        key: 'protocol',
        label: 'Protocol',
        sortValue: (pm) => pm.protocol || '',
        searchValue: (pm) => pm.protocol || '',
        cellClassName: 'font-mono uppercase',
        render: (pm) => pm.protocol || '—',
      },
      {
        key: 'external_port',
        label: 'External Port',
        sortValue: (pm) => pm.external_port,
        searchValue: (pm) => String(pm.external_port),
        cellClassName: 'font-mono tabular-nums',
        render: (pm) => pm.external_port,
      },
      {
        key: 'internal_client',
        label: 'Internal Client',
        sortValue: (pm) => ipv4ToNumber(pm.internal_client),
        searchValue: (pm) => `${pm.internal_client} ${pm.device_name ?? ''} ${pm.device_mac ?? ''}`,
        render: (pm) => {
          const canOpenDevice = Boolean(pm.device_mac && onOpenDevice);
          return (
            <div className="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                onClick={() => {
                  if (pm.device_mac && onOpenDevice) {
                    onOpenDevice(pm.device_mac);
                  } else {
                    onNavigate('/devices');
                  }
                }}
                className="cursor-pointer font-mono tabular-nums text-cyan-700 hover:underline dark:text-cyan-300"
                title={canOpenDevice ? `Open device ${pm.device_name || pm.device_mac}` : 'Open Devices'}
              >
                {pm.internal_client}
              </button>
              {pm.device_name ? (
                <span className="text-[11px] text-slate-500 dark:text-slate-400">
                  {pm.device_name}
                </span>
              ) : null}
            </div>
          );
        },
      },
      {
        key: 'internal_port',
        label: 'Internal Port',
        sortValue: (pm) => pm.internal_port,
        searchValue: (pm) => String(pm.internal_port),
        cellClassName: 'font-mono tabular-nums',
        render: (pm) => pm.internal_port,
      },
      {
        key: 'lease_duration',
        label: 'Lease',
        sortValue: (pm) =>
          pm.lease_duration > 0 ? pm.lease_duration : Number.MAX_SAFE_INTEGER,
        searchValue: (pm) => (pm.lease_duration > 0 ? formatDuration(pm.lease_duration) : 'Permanent'),
        cellClassName: 'font-mono text-slate-500 tabular-nums dark:text-slate-400 whitespace-nowrap',
        render: (pm) => (pm.lease_duration > 0 ? formatDuration(pm.lease_duration) : 'Permanent'),
      },
    ],
    [onNavigate, onOpenDevice],
  );

  const wanHistoryColumns = useMemo<DataTableColumn<WanHistoryRow>[]>(
    () => [
      {
        key: 'ts',
        label: 'Timestamp',
        sortValue: (row) => row.ts,
        searchValue: (row) => formatTimestamp(row.ts, true),
        cellClassName: 'font-mono whitespace-nowrap text-slate-600 tabular-nums dark:text-slate-400',
        render: (row) => formatTimestamp(row.ts, true),
      },
      {
        key: 'type',
        label: 'Type',
        sortValue: (row) => row.type,
        searchValue: (row) => row.type,
        render: (row) => (
          <StatusPill tone={row.type.toLowerCase().includes('recon') ? 'amber' : 'cyan'}>
            {row.type}
          </StatusPill>
        ),
      },
      {
        key: 'old_value',
        label: 'Previous Value',
        sortValue: (row) => row.old_value || null,
        searchValue: (row) => row.old_value || '',
        cellClassName: 'font-mono text-slate-500 tabular-nums dark:text-slate-400',
        render: (row) => row.old_value || '—',
      },
      {
        key: 'new_value',
        label: 'New Value',
        sortValue: (row) => row.new_value || null,
        searchValue: (row) => row.new_value || '',
        cellClassName: 'font-mono font-medium text-slate-900 tabular-nums dark:text-slate-100',
        render: (row) => row.new_value || '—',
      },
    ],
    [],
  );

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
            <EChart option={throughputOption} height={290} resetKey={`${theme}:${range}`} />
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
            <EChart option={dailyVolumeOption} height={240} resetKey={`${theme}:${range}`} />
          )}
        </div>
      </Card>

      {/* DSL Section */}
      {dsl && dsl.available ? (
        <div id="dsl" className="scroll-mt-20 space-y-4">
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

          {(() => {
            const cur = dsl.current;
            const hasPower =
              (cur.power_down_dbm !== undefined && cur.power_down_dbm > 0) ||
              (cur.power_up_dbm !== undefined && cur.power_up_dbm > 0);
            const vendorLabel = [
              cur.atur_vendor?.trim(),
              cur.atur_country?.trim() ? `(${cur.atur_country.trim()})` : '',
            ]
              .filter(Boolean)
              .join(' ');
            const hasDistance =
              cur.cable_nok_distance !== undefined &&
              cur.cable_nok_distance !== null &&
              cur.cable_nok_distance >= 0;
            const diagLabel = [
              cur.diagnose_state?.trim(),
              hasDistance ? `${formatNumber(cur.cable_nok_distance)} m` : '',
            ]
              .filter(Boolean)
              .join(' · ');

            const profileItems = [
              cur.modulation?.trim()
                ? { label: 'Modulation', value: cur.modulation.trim() }
                : null,
              cur.profile?.trim() ? { label: 'Profile', value: cur.profile.trim() } : null,
              cur.data_path?.trim() ? { label: 'Data Path', value: cur.data_path.trim() } : null,
              hasPower
                ? {
                    label: 'TX Power (D / U)',
                    value: `${cur.power_down_dbm ?? 0} / ${cur.power_up_dbm ?? 0} dBm`,
                  }
                : null,
              vendorLabel ? { label: 'DSLAM Vendor', value: vendorLabel } : null,
              diagLabel ? { label: 'Diagnostics', value: diagLabel } : null,
            ].filter((item): item is { label: string; value: string } => item !== null);

            if (profileItems.length === 0) return null;

            return (
              <Card className="px-5 py-3.5">
                <div className="mb-2 text-[11px] font-semibold tracking-wide text-slate-500 uppercase dark:text-slate-400">
                  Line Profile &amp; Diagnostics
                </div>
                <dl className="grid grid-cols-2 gap-x-5 gap-y-2.5 text-xs sm:grid-cols-3 lg:grid-cols-6">
                  {profileItems.map((item) => (
                    <div key={item.label} className="min-w-0">
                      <dt className="text-[11px] text-slate-500 dark:text-slate-400">
                        {item.label}
                      </dt>
                      <dd className="mt-0.5 truncate font-mono font-medium text-slate-900 tabular-nums dark:text-slate-100" title={item.value}>
                        {item.value}
                      </dd>
                    </div>
                  ))}
                </dl>
              </Card>
            );
          })()}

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
                  <EChart option={dslSyncOption} height={240} resetKey={`${theme}:${range}`} />
                )}
              </div>
            </Card>
            <Card>
              <CardHeader title="SNR Margin & Attenuation" icon={<Cable className="h-4 w-4" />} />
              <div className="p-4">
                {dsl.series.length === 0 ? (
                  <EmptyState compact title="No DSL SNR history" />
                ) : (
                  <EChart option={dslSnrOption} height={240} resetKey={`${theme}:${range}`} />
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
                <EChart option={dslErrorOption} height={210} resetKey={`${theme}:${range}`} />
              )}
            </div>
          </Card>
        </div>
      ) : dsl && !dsl.available ? (
        <div id="dsl" className="scroll-mt-20">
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
        </div>
      ) : null}

      {/* Addressing & Security Grid */}
      {internet ? (() => {
        const addr = internet.addressing;
        const isDslite = addr.dslite_active === true;
        const ddns = addr.ddns;
        const ddnsPrimary = ddns.status || 'Enabled';
        const ddnsV4 = ddns.status_ipv4?.trim() ?? '';
        const ddnsV6 = ddns.status_ipv6?.trim() ?? '';
        const showDdnsSplit =
          ddns.enabled &&
          ((ddnsV4.length > 0 && ddnsV4 !== ddnsPrimary) ||
            (ddnsV6.length > 0 && ddnsV6 !== ddnsPrimary) ||
            (ddnsV4.length > 0 && ddnsV6.length > 0));
        const fallbackMode = addr.fallback_protection?.mode?.trim() ?? '';
        const showFallback =
          fallbackMode.length > 0 &&
          fallbackMode.toLowerCase() !== 'disabled' &&
          fallbackMode.toLowerCase() !== 'none';
        const remote = addr.remote_access;

        return (
          <Card>
            <CardHeader
              title="Addressing & Security"
              subtitle="External IP assignment, DNS resolvers, firewall, and dynamic DNS"
              icon={<Globe className="h-4 w-4" />}
              action={
                <div className="flex flex-wrap items-center gap-1.5">
                  {addr.access_type?.trim() ? (
                    <StatusPill tone="cyan">{addr.access_type.trim()}</StatusPill>
                  ) : null}
                  {isDslite ? <StatusPill tone="amber">DS-Lite</StatusPill> : null}
                  {addr.nat_enabled !== undefined && addr.nat_enabled !== null ? (
                    <StatusPill tone={addr.nat_enabled ? 'emerald' : 'slate'}>
                      NAT {addr.nat_enabled ? 'On' : 'Off'}
                    </StatusPill>
                  ) : null}
                </div>
              }
            />
            <dl className="grid grid-cols-1 gap-5 p-5 text-sm sm:grid-cols-2 lg:grid-cols-3">
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">IPv4 Address</dt>
                <dd className="mt-1 font-mono text-slate-900 tabular-nums dark:text-slate-100">
                  {addr.ipv4 || '—'}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">IPv4 Gateway</dt>
                <dd className="mt-1 font-mono text-slate-900 tabular-nums dark:text-slate-100">
                  {addr.gateway ? (
                    addr.gateway
                  ) : isDslite ? (
                    <span className="font-sans text-xs text-slate-400 italic dark:text-slate-500">
                      Not assigned (DS-Lite)
                    </span>
                  ) : (
                    '—'
                  )}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">IPv4 DNS Servers</dt>
                <dd className="mt-1 font-mono text-xs text-slate-900 tabular-nums dark:text-slate-100">
                  {addr.dns_ipv4.length > 0 ? (
                    addr.dns_ipv4.join(', ')
                  ) : isDslite ? (
                    <span className="font-sans text-xs text-slate-400 italic dark:text-slate-500">
                      Not assigned (DS-Lite)
                    </span>
                  ) : (
                    '—'
                  )}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">IPv6 Address</dt>
                <dd className="mt-1 space-y-1">
                  <div className="font-mono text-xs break-all text-slate-900 tabular-nums dark:text-slate-100">
                    {addr.ipv6 || '—'}
                  </div>
                  {addr.ipv6_status?.trim() ||
                  (addr.ipv6_uptime_seconds !== undefined && addr.ipv6_uptime_seconds > 0) ? (
                    <div className="text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
                      {[
                        addr.ipv6_status?.trim(),
                        addr.ipv6_uptime_seconds && addr.ipv6_uptime_seconds > 0
                          ? `up ${formatDuration(addr.ipv6_uptime_seconds)}`
                          : '',
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </div>
                  ) : null}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">
                  Delegated IPv6 Prefix
                </dt>
                <dd className="mt-1 font-mono text-xs break-all text-slate-900 tabular-nums dark:text-slate-100">
                  {addr.ipv6_prefix || '—'}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">IPv6 DNS Servers</dt>
                <dd className="mt-1 font-mono text-xs break-all text-slate-900 tabular-nums dark:text-slate-100">
                  {addr.dns_ipv6.length > 0 ? addr.dns_ipv6.join(', ') : '—'}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">IPv6 Firewall</dt>
                <dd className="mt-1.5 flex flex-wrap items-center gap-1.5">
                  {addr.ipv6_firewall_enabled === null ? (
                    <StatusPill tone="slate">Unknown</StatusPill>
                  ) : addr.ipv6_firewall_enabled ? (
                    <StatusPill tone="emerald">
                      <ShieldCheck className="h-3.5 w-3.5" /> Enabled
                    </StatusPill>
                  ) : (
                    <StatusPill tone="amber">
                      <Shield className="h-3.5 w-3.5" /> Disabled
                    </StatusPill>
                  )}
                  {addr.ipv6_inbound_pinhole_allowed !== undefined &&
                  addr.ipv6_inbound_pinhole_allowed !== null ? (
                    <StatusPill tone={addr.ipv6_inbound_pinhole_allowed ? 'amber' : 'emerald'}>
                      Inbound Pinhole: {addr.ipv6_inbound_pinhole_allowed ? 'Allowed' : 'Blocked'}
                    </StatusPill>
                  ) : null}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">Dynamic DNS (DDNS)</dt>
                <dd className="mt-1.5 space-y-1">
                  <StatusPill tone={ddns.enabled ? 'cyan' : 'slate'}>
                    {ddns.enabled ? ddnsPrimary : 'Disabled'}
                  </StatusPill>
                  {showDdnsSplit ? (
                    <div className="text-[11px] text-slate-500 dark:text-slate-400">
                      {[
                        ddnsV4 ? `IPv4: ${ddnsV4}` : '',
                        ddnsV6 ? `IPv6: ${ddnsV6}` : '',
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </div>
                  ) : null}
                  {ddns.enabled && (ddns.provider || ddns.domain) ? (
                    <div className="font-mono text-xs break-all text-slate-600 dark:text-slate-400">
                      {[ddns.provider, ddns.domain].filter(Boolean).join(' · ')}
                    </div>
                  ) : null}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500 dark:text-slate-400">MyFRITZ!</dt>
                <dd className="mt-1.5 space-y-1">
                  <StatusPill tone={addr.myfritz.enabled ? 'emerald' : 'slate'}>
                    {addr.myfritz.enabled ? addr.myfritz.state || 'Enabled' : 'Disabled'}
                  </StatusPill>
                  {addr.myfritz.dyndns_name?.trim() ? (
                    <div className="font-mono text-xs break-all text-slate-600 dark:text-slate-400">
                      {addr.myfritz.dyndns_name.trim()}
                    </div>
                  ) : null}
                </dd>
              </div>
              {remote && remote.enabled !== undefined && remote.enabled !== null ? (
                <div>
                  <dt className="text-xs text-slate-500 dark:text-slate-400">
                    Remote HTTPS Access
                  </dt>
                  <dd className="mt-1.5 flex flex-wrap items-center gap-1.5">
                    <StatusPill tone={remote.enabled ? 'amber' : 'slate'}>
                      {remote.enabled
                        ? remote.port && remote.port > 0
                          ? `Enabled (:${remote.port})`
                          : 'Enabled'
                        : 'Disabled'}
                    </StatusPill>
                    {remote.lets_encrypt_enabled ? (
                      <StatusPill tone="emerald">
                        {remote.lets_encrypt_state?.trim()
                          ? `Let's Encrypt: ${remote.lets_encrypt_state.trim()}`
                          : "Let's Encrypt"}
                      </StatusPill>
                    ) : null}
                  </dd>
                </div>
              ) : null}
              {showFallback ? (
                <div>
                  <dt className="text-xs text-slate-500 dark:text-slate-400">
                    Fallback Protection
                  </dt>
                  <dd className="mt-1.5 space-y-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <StatusPill tone={addr.fallback_protection?.active ? 'amber' : 'slate'}>
                        {fallbackMode}
                      </StatusPill>
                      {addr.fallback_protection?.active ? (
                        <StatusPill tone="amber" dot>
                          Active
                        </StatusPill>
                      ) : null}
                    </div>
                    {addr.fallback_protection?.primary_access ||
                    addr.fallback_protection?.secondary_access ? (
                      <div className="text-[11px] text-slate-500 dark:text-slate-400">
                        {[
                          addr.fallback_protection.primary_access,
                          addr.fallback_protection.secondary_access,
                        ]
                          .filter(Boolean)
                          .join(' → ')}
                      </div>
                    ) : null}
                  </dd>
                </div>
              ) : null}
            </dl>
          </Card>
        );
      })() : null}

      {/* Read-Only IPv4 Port Mappings */}
      {internet ? (
        <div id="port-mappings" className="scroll-mt-20">
          <DataTable
            title="IPv4 Port Mappings"
            subtitle="Read-only view of configured forwarding rules"
            headerExtra={<StatusPill tone="slate">Read-only</StatusPill>}
            searchPlaceholder="Search mappings, IP, device…"
            rows={internet.port_mappings}
            columns={portMappingColumns}
            rowKey={(pm, idx) => `${pm.protocol}-${pm.external_port}-${pm.internal_client}-${idx}`}
            defaultSort={{ key: 'external_port', dir: 'asc' }}
            emptyTitle="No IPv4 port mappings configured"
          />
        </div>
      ) : null}

      {/* WAN IP & Reconnect History */}
      {internet ? (
        <div id="wan-history" className="scroll-mt-20">
          <DataTable
            title="WAN IP & Reconnect History"
            subtitle="Chronological log of external address changes and reconnects"
            icon={<History className="h-4 w-4" />}
            searchPlaceholder="Search IP changes & events…"
            rows={internet.wan_history}
            columns={wanHistoryColumns}
            rowKey={(row, idx) => `${row.ts}-${idx}`}
            defaultSort={{ key: 'ts', dir: 'desc' }}
            emptyTitle="No WAN IP changes recorded in selected range"
          />
        </div>
      ) : null}

    </div>
  );
}
