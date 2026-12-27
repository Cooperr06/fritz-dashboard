import { useCallback, useEffect, useMemo, useState } from 'react';
import { Radio, Wifi } from 'lucide-react';
import type { EChartsCoreOption } from 'echarts/core';
import { api } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import { useSseReload } from '../hooks/useSseReload';
import type { TimeRange, WifiResponse, WifiStation } from '../types/api';
import { bucketLabelForRange, bucketTimeSeries } from '../utils/chartBuckets';
import { buildStackedBarTooltipFormatter } from '../utils/chartTooltip';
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
  useSseReload(load, revSum);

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
        formatter: buildStackedBarTooltipFormatter('Total Wi-Fi'),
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
        searchValue: (st) =>
          `${st.band} ${normalizeBandLabel(st.band)}${st.channel_width && st.channel_width > 0 ? ` ${st.channel_width} MHz` : ''}`,
        render: (st) => (
          <div className="flex flex-wrap items-center gap-1.5">
            <StatusPill tone="emerald">{normalizeBandLabel(st.band)}</StatusPill>
            {st.channel_width && st.channel_width > 0 ? (
              <span className="font-mono text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
                {st.channel_width} MHz
              </span>
            ) : null}
          </div>
        ),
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
                    <div>
                      {radio.standard || '—'}
                      {radio.width_mhz !== null && radio.width_mhz > 0 ? ` · ${radio.width_mhz} MHz` : ''}
                    </div>
                    {radio.max_bit_rate?.trim() ? (
                      <div className="text-[11px] text-slate-500 dark:text-slate-400">
                        Max: {radio.max_bit_rate.trim()}
                      </div>
                    ) : null}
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
                  <dt className="text-slate-500 dark:text-slate-400">Radio Controls</dt>
                  <dd className="mt-0.5 space-y-0.5 text-[11px] text-slate-700 dark:text-slate-300">
                    {radio.mac_filter_enabled !== undefined ? (
                      <div>
                        MAC Filter:{' '}
                        <span className="font-medium">
                          {radio.mac_filter_enabled ? 'On' : 'Off'}
                        </span>
                      </div>
                    ) : null}
                    {radio.wps_status?.trim() || radio.wps_mode?.trim() ? (
                      <div>
                        WPS:{' '}
                        <span className="font-medium">
                          {[radio.wps_status?.trim(), radio.wps_mode?.trim()]
                            .filter(Boolean)
                            .join(' · ')}
                        </span>
                      </div>
                    ) : null}
                    {radio.mac_filter_enabled === undefined &&
                    !radio.wps_status?.trim() &&
                    !radio.wps_mode?.trim() ? (
                      <span className="font-mono text-slate-400 dark:text-slate-500">—</span>
                    ) : null}
                  </dd>
                </div>
              </dl>

              {radio.night_control || radio.iptv_optimized || radio.user_isolation ? (
                <div className="mt-3 flex flex-wrap items-center gap-1.5 border-t border-slate-200 pt-2.5 dark:border-slate-800">
                  {radio.night_control ? (
                    <StatusPill tone="amber">Night control schedule active</StatusPill>
                  ) : null}
                  {radio.iptv_optimized ? (
                    <StatusPill tone="cyan">IPTV Optimized</StatusPill>
                  ) : null}
                  {radio.user_isolation ? (
                    <StatusPill tone="slate">Client Isolation</StatusPill>
                  ) : null}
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
            <EChart option={associationsOption} height={255} resetKey={`${theme}:${range}`} />
          )}
        </div>
      </Card>

      {/* Connected Wi-Fi Stations Table */}
      <DataTable
        title="Connected Wi-Fi Stations"
        subtitle={`${data.stations.length} stations connected`}
        searchPlaceholder="Search station, band, signal, IP…"
        rows={filteredStations}
        totalCount={data.stations.length}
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
                  aria-pressed={active}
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
