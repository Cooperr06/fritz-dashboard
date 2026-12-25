import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Radio, Wifi } from 'lucide-react';
import type { EChartsCoreOption } from 'echarts/core';
import { api } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import type { TimeRange, WifiResponse, WifiStation } from '../types/api';
import { bucketLabelForRange, bucketTimeSeries } from '../utils/chartBuckets';
import { formatNumber, formatShortTime, normalizeBandLabel } from '../utils/format';
import { ipv4ToNumber } from '../utils/table';
import type { ThemeMode } from '../utils/theme';
import { chartThemeTokens, EChart, timeSeriesDataZoom } from '../components/EChart';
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

interface WifiPageProps {
  range: TimeRange;
  theme: ThemeMode;
  revisions: StreamRevisions;
  onOpenDevice: (mac: string) => void;
}

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function average(values: number[]): number {
  if (values.length === 0) return 0;
  return values.reduce((acc, v) => acc + v, 0) / values.length;
}

export function WifiPage({ range, theme, revisions, onOpenDevice }: WifiPageProps) {
  const [data, setData] = useState<WifiResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [bandFilter, setBandFilter] = useState<string>('all');

  const load = useCallback(
    async (signal?: AbortSignal, background = false) => {
      try {
        const res = await api.wifi(range, signal, background);
        setData(res);
        setError(null);
      } catch (err) {
        if (signal?.aborted) return;
        setError(err instanceof Error ? err.message : 'Failed to load Wi-Fi metrics.');
      } finally {
        if (!signal?.aborted) setLoading(false);
      }
    },
    [range],
  );

  const revSum = revisions.wlan;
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

  const bucketedAssociations = useMemo(() => {
    const series = data?.associations_series ?? [];
    return bucketTimeSeries(
      series,
      range,
      (p) => p.ts,
      (bucketTs, group) => ({
        ts: bucketTs,
        band_24: Math.round(average(group.map((g) => g.band_24))),
        band_5: Math.round(average(group.map((g) => g.band_5))),
        band_6: Math.round(average(group.map((g) => g.band_6))),
        guest: Math.round(average(group.map((g) => g.guest))),
      }),
    );
  }, [data?.associations_series, range]);

  const associationsOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const radios = data?.radios ?? [];
    const showBand6 =
      radios.some((r) => r.band.toLowerCase().includes('6')) ||
      bucketedAssociations.some((p) => p.band_6 > 0);
    const showGuest =
      radios.some((r) => r.band.toLowerCase().includes('guest')) ||
      bucketedAssociations.some((p) => p.guest > 0);

    const seriesList: Array<Record<string, unknown>> = [
      {
        name: '2.4 GHz',
        type: 'bar',
        stack: 'wifi',
        barMaxWidth: 28,
        itemStyle: { color: tokens.cyan },
        data: bucketedAssociations.map((p) => p.band_24),
      },
      {
        name: '5 GHz',
        type: 'bar',
        stack: 'wifi',
        barMaxWidth: 28,
        itemStyle: { color: tokens.emerald },
        data: bucketedAssociations.map((p) => p.band_5),
      },
    ];
    if (showBand6) {
      seriesList.push({
        name: '6 GHz',
        type: 'bar',
        stack: 'wifi',
        barMaxWidth: 28,
        itemStyle: { color: tokens.violet },
        data: bucketedAssociations.map((p) => p.band_6),
      });
    }
    if (showGuest) {
      seriesList.push({
        name: 'Guest',
        type: 'bar',
        stack: 'wifi',
        barMaxWidth: 28,
        itemStyle: { color: tokens.amber },
        data: bucketedAssociations.map((p) => p.guest),
      });
    }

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
              <span>Total Wi-Fi</span>
              <span style="font-variant-numeric:tabular-nums;">${total}</span>
            </div>
          </div>`;
        },
      },
      legend: { top: 0, textStyle: { color: tokens.muted, fontSize: 11 } },
      xAxis: {
        type: 'category',
        boundaryGap: true,
        data: bucketedAssociations.map((p) => formatShortTime(p.ts, range)),
        axisLine: { lineStyle: { color: tokens.axisLine } },
        axisLabel: { color: tokens.muted, fontSize: 11 },
      },
      yAxis: {
        type: 'value',
        minInterval: 1,
        axisLabel: { color: tokens.muted, fontSize: 11 },
        splitLine: { lineStyle: { color: tokens.splitLine } },
      },
      series: seriesList,
    };
  }, [bucketedAssociations, data?.radios, range, theme]);

  const availableBands = useMemo(() => {
    const set = new Set<string>();
    for (const s of data?.stations ?? []) {
      if (s.band) set.add(normalizeBandLabel(s.band));
    }
    return ['All', ...Array.from(set).sort()];
  }, [data?.stations]);

  useEffect(() => {
    if (bandFilter !== 'all' && !availableBands.includes(bandFilter)) {
      setBandFilter('all');
    }
  }, [bandFilter, availableBands]);

  const filteredStations = useMemo(() => {
    const list = data?.stations ?? [];
    if (bandFilter === 'all') return list;
    return list.filter((s) => normalizeBandLabel(s.band) === bandFilter);
  }, [data?.stations, bandFilter]);

  const stationColumns = useMemo<DataTableColumn<WifiStation>[]>(
    () => [
      {
        key: 'name',
        label: 'Hostname / MAC',
        sortValue: (st) => st.name || st.mac || '',
        searchValue: (st) => `${st.name} ${st.mac}`,
        render: (st) => (
          <>
            {st.mac ? (
              <button
                type="button"
                onClick={() => onOpenDevice(st.mac)}
                className="cursor-pointer text-left font-medium text-cyan-700 hover:underline dark:text-cyan-300"
              >
                {st.name || 'Unnamed station'}
              </button>
            ) : (
              <div className="font-medium text-slate-900 dark:text-slate-100">
                {st.name || 'Unnamed station'}
              </div>
            )}
            <div className="font-mono text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
              {st.mac}
            </div>
          </>
        ),
      },
      {
        key: 'band',
        label: 'Band',
        sortValue: (st) => normalizeBandLabel(st.band),
        searchValue: (st) => `${st.band} ${normalizeBandLabel(st.band)}`,
        render: (st) => <StatusPill tone="emerald">{normalizeBandLabel(st.band)}</StatusPill>,
      },
      {
        key: 'signal',
        label: 'Signal Quality',
        sortValue: (st) => (st.signal_percent > 0 ? st.signal_percent : null),
        searchValue: (st) =>
          st.signal_percent > 0
            ? `${st.signal_percent}%${st.signal_dbm !== null && st.signal_dbm !== 0 ? ` ${st.signal_dbm} dBm` : ''}`
            : '',
        render: (st) =>
          st.signal_percent > 0 ? (
            <div className="flex items-center gap-2 font-mono tabular-nums">
              <SignalBars percent={st.signal_percent} />
              <span>{st.signal_percent}%</span>
              {st.signal_dbm !== null && st.signal_dbm !== 0 && st.signal_percent > 0 ? (
                <span className="text-[11px] text-slate-500 dark:text-slate-400">
                  ({st.signal_dbm} dBm)
                </span>
              ) : null}
            </div>
          ) : (
            <span className="font-mono text-slate-400 dark:text-slate-500">—</span>
          ),
      },
      {
        key: 'rx_mbps',
        label: 'RX Rate',
        sortValue: (st) => (st.rx_mbps > 0 ? st.rx_mbps : null),
        searchValue: (st) => (st.rx_mbps > 0 ? `${st.rx_mbps} Mbit/s` : ''),
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (st) => (st.rx_mbps > 0 ? `${st.rx_mbps} Mbit/s` : '—'),
      },
      {
        key: 'tx_mbps',
        label: 'TX Rate',
        sortValue: (st) => (st.tx_mbps > 0 ? st.tx_mbps : null),
        searchValue: (st) => (st.tx_mbps > 0 ? `${st.tx_mbps} Mbit/s` : ''),
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (st) => (st.tx_mbps > 0 ? `${st.tx_mbps} Mbit/s` : '—'),
      },
      {
        key: 'ip',
        label: 'IP Address',
        sortValue: (st) => ipv4ToNumber(st.ip),
        searchValue: (st) => st.ip || '',
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (st) => st.ip || '—',
      },
    ],
    [onOpenDevice],
  );

  if (loading && !data) {
    return <PageSkeleton cards={3} charts={1} />;
  }

  if (error && !data) {
    return <ErrorBanner message={error} onRetry={() => void load()} />;
  }

  if (!data) return null;

  return (
    <div className="space-y-6">
      {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}

      {/* Dynamic Per-Radio Cards */}
      {data.radios.length === 0 ? (
        <Card>
          <EmptyState
            icon={<Radio className="h-5 w-5" />}
            title="No Wi-Fi radios reported"
            description="Radio status will appear once the FRITZ!Box WLAN services respond."
          />
        </Card>
      ) : (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
          {data.radios.map((radio) => (
            <Card key={`${radio.id}-${radio.band}`} className="p-5">
              <div className="flex items-start justify-between gap-3">
                <div>
                  <div className="flex items-center gap-2">
                    <Wifi
                      className={`h-4 w-4 ${
                        radio.enabled
                          ? 'text-emerald-500 dark:text-emerald-400'
                          : 'text-slate-400 dark:text-slate-500'
                      }`}
                    />
                    <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                      {normalizeBandLabel(radio.band)}
                    </h2>
                  </div>
                  <p className="mt-1 truncate text-xs text-slate-500 dark:text-slate-400">
                    {radio.ssid || 'Hidden / Unset SSID'}
                  </p>
                </div>
                <StatusPill tone={radio.enabled ? 'emerald' : 'slate'} dot>
                  {radio.enabled ? 'Enabled' : 'Disabled'}
                </StatusPill>
              </div>

              <dl className="mt-4 grid grid-cols-2 gap-x-4 gap-y-2.5 text-xs">
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">Channel</dt>
                  <dd className="mt-0.5 flex items-center gap-1.5 font-mono font-medium text-slate-900 tabular-nums dark:text-slate-100">
                    {radio.channel > 0 ? radio.channel : '—'}
                    {radio.auto_channel ? (
                      <span className="rounded bg-cyan-500/10 px-1.5 py-0.5 font-sans text-[10px] font-medium text-cyan-700 dark:text-cyan-300">
                        Auto
                      </span>
                    ) : null}
                  </dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">Clients</dt>
                  <dd className="mt-0.5 font-mono font-semibold text-slate-900 tabular-nums dark:text-slate-100">
                    {radio.client_count}
                  </dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">Standard / Width</dt>
                  <dd className="mt-0.5 font-mono text-slate-900 tabular-nums dark:text-slate-100">
                    {radio.standard || '—'}
                    {radio.width_mhz !== null && radio.width_mhz > 0 ? ` · ${radio.width_mhz} MHz` : ''}
                  </dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">Security</dt>
                  <dd className="mt-0.5 truncate text-slate-900 dark:text-slate-100">
                    {radio.security || '—'}
                  </dd>
                </div>
                <div className="col-span-2">
                  <dt className="text-slate-500 dark:text-slate-400">BSSID</dt>
                  <dd className="mt-0.5 font-mono text-[11px] text-slate-700 tabular-nums dark:text-slate-300">
                    {radio.bssid || '—'}
                  </dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">TX / RX Packets</dt>
                  <dd className="mt-0.5 font-mono text-[11px] text-slate-700 tabular-nums dark:text-slate-300">
                    {formatNumber(radio.tx_packets)} / {formatNumber(radio.rx_packets)}
                  </dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">TX / RX Errors</dt>
                  <dd
                    className={`mt-0.5 font-mono text-[11px] tabular-nums ${
                      (radio.tx_errors ?? 0) > 0 || (radio.rx_errors ?? 0) > 0
                        ? 'text-amber-600 dark:text-amber-400'
                        : 'text-slate-700 dark:text-slate-300'
                    }`}
                  >
                    {radio.tx_errors === null && radio.rx_errors === null
                      ? '—'
                      : `${formatNumber(radio.tx_errors)} / ${formatNumber(radio.rx_errors)}`}
                  </dd>
                </div>
              </dl>

              {radio.night_control ? (
                <div className="mt-3 border-t border-slate-200 pt-2.5 dark:border-slate-800">
                  <StatusPill tone="amber">Night control schedule active</StatusPill>
                </div>
              ) : null}
            </Card>
          ))}
        </div>
      )}

      {/* Associations Over Time */}
      <Card>
        <CardHeader
          title="Associations Over Time"
          subtitle={`Connected Wi-Fi stations by band (${range} · ${bucketLabelForRange(range)} buckets)`}
          icon={<Radio className="h-4 w-4" />}
        />
        <div className="p-4">
          {bucketedAssociations.length === 0 ? (
            <EmptyState compact title="No association history available in selected range" />
          ) : (
            <EChart option={associationsOption} height={255} />
          )}
        </div>
      </Card>

      {/* Connected Wi-Fi Stations Table */}
      <DataTable
        title="Connected Wi-Fi Stations"
        subtitle={`${data.stations.length} stations connected`}
        searchPlaceholder="Search station, band, signal, IP…"
        rows={filteredStations}
        columns={stationColumns}
        rowKey={(st) => `${st.mac}-${st.band}`}
        defaultSort={{ key: 'signal', dir: 'desc' }}
        onRowClick={(st) => {
          if (st.mac) onOpenDevice(st.mac);
        }}
        emptyTitle="No Wi-Fi stations match the current filter"
        filterBar={
          <div className="flex flex-wrap items-center gap-1.5">
            {availableBands.map((b) => {
              const value = b === 'All' ? 'all' : b;
              const active = bandFilter === value;
              return (
                <button
                  key={b}
                  type="button"
                  onClick={() => setBandFilter(value)}
                  className={`cursor-pointer rounded-full border px-3 py-1 text-xs font-medium transition ${
                    active
                      ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                      : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:bg-slate-800'
                  }`}
                >
                  {b}
                </button>
              );
            })}
          </div>
        }
      />
    </div>
  );
}
