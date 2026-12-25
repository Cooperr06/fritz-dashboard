import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Radio, Search, Wifi } from 'lucide-react';
import type { EChartsCoreOption } from 'echarts/core';
import { api } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import type { TimeRange, WifiResponse } from '../types/api';
import { formatNumber, formatShortTime, normalizeBandLabel } from '../utils/format';
import type { ThemeMode } from '../utils/theme';
import { chartThemeTokens, EChart } from '../components/EChart';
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

export function WifiPage({ range, theme, revisions, onOpenDevice }: WifiPageProps) {
  const [data, setData] = useState<WifiResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [bandFilter, setBandFilter] = useState<string>('all');
  const [search, setSearch] = useState('');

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

  const associationsOption = useMemo<EChartsCoreOption>(() => {
    const tokens = chartThemeTokens(theme);
    const series = data?.associations_series ?? [];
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
          name: '2.4 GHz',
          type: 'line',
          stack: 'total',
          showSymbol: false,
          areaStyle: { opacity: 0.35 },
          lineStyle: { color: tokens.cyan, width: 1.8 },
          itemStyle: { color: tokens.cyan },
          data: series.map((p) => p.band_24),
        },
        {
          name: '5 GHz',
          type: 'line',
          stack: 'total',
          showSymbol: false,
          areaStyle: { opacity: 0.35 },
          lineStyle: { color: tokens.emerald, width: 1.8 },
          itemStyle: { color: tokens.emerald },
          data: series.map((p) => p.band_5),
        },
        {
          name: '6 GHz',
          type: 'line',
          stack: 'total',
          showSymbol: false,
          areaStyle: { opacity: 0.35 },
          lineStyle: { color: tokens.violet, width: 1.8 },
          itemStyle: { color: tokens.violet },
          data: series.map((p) => p.band_6),
        },
        {
          name: 'Guest',
          type: 'line',
          stack: 'total',
          showSymbol: false,
          areaStyle: { opacity: 0.35 },
          lineStyle: { color: tokens.amber, width: 1.5, type: 'dashed' },
          itemStyle: { color: tokens.amber },
          data: series.map((p) => p.guest),
        },
      ],
    };
  }, [data?.associations_series, range, theme]);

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
    const q = search.trim().toLowerCase();
    return list.filter((s) => {
      if (bandFilter !== 'all' && normalizeBandLabel(s.band) !== bandFilter) return false;
      if (!q) return true;
      return (
        s.name.toLowerCase().includes(q) ||
        s.mac.toLowerCase().includes(q) ||
        s.ip.toLowerCase().includes(q) ||
        s.band.toLowerCase().includes(q)
      );
    });
  }, [data?.stations, bandFilter, search]);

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
                    {radio.width_mhz > 0 ? ` · ${radio.width_mhz} MHz` : ''}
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
                      radio.tx_errors > 0 || radio.rx_errors > 0
                        ? 'text-amber-600 dark:text-amber-400'
                        : 'text-slate-700 dark:text-slate-300'
                    }`}
                  >
                    {formatNumber(radio.tx_errors)} / {formatNumber(radio.rx_errors)}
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
          subtitle={`Connected Wi-Fi stations by band (${range})`}
          icon={<Radio className="h-4 w-4" />}
        />
        <div className="p-4">
          {data.associations_series.length === 0 ? (
            <EmptyState compact title="No association history available in selected range" />
          ) : (
            <EChart option={associationsOption} height={240} />
          )}
        </div>
      </Card>

      {/* Connected Wi-Fi Stations Table */}
      <Card>
        <CardHeader
          title="Connected Wi-Fi Stations"
          subtitle={`${filteredStations.length} stations shown`}
          action={
            <div className="relative">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search station, IP, MAC…"
                className="w-52 rounded-lg border border-slate-200 bg-slate-50 py-1.5 pr-3 pl-8 text-xs text-slate-900 placeholder:text-slate-400 focus:border-cyan-500 focus:outline-none sm:w-64 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
          }
        />

        <div className="flex flex-wrap items-center gap-1.5 border-b border-slate-200 px-5 py-3 dark:border-slate-800">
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

        {filteredStations.length === 0 ? (
          <EmptyState compact title="No Wi-Fi stations match the current filter" />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="sticky top-0 bg-slate-100 text-[11px] font-semibold tracking-wide text-slate-500 uppercase dark:bg-slate-800/70 dark:text-slate-400">
                <tr>
                  <th className="px-5 py-2.5">Hostname / MAC</th>
                  <th className="px-4 py-2.5">Band</th>
                  <th className="px-4 py-2.5">Signal Quality</th>
                  <th className="px-4 py-2.5">RX Rate</th>
                  <th className="px-4 py-2.5">TX Rate</th>
                  <th className="px-5 py-2.5">IP Address</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
                {filteredStations.map((st) => (
                  <tr
                    key={`${st.mac}-${st.band}`}
                    className="hover:bg-slate-50 dark:hover:bg-slate-800/40"
                  >
                    <td className="px-5 py-2.5">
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
                    </td>
                    <td className="px-4 py-2.5">
                      <StatusPill tone="emerald">{normalizeBandLabel(st.band)}</StatusPill>
                    </td>
                    <td className="px-4 py-2.5">
                      {st.signal_percent > 0 ? (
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
                      )}
                    </td>
                    <td className="px-4 py-2.5 font-mono tabular-nums">
                      {st.rx_mbps > 0 ? `${st.rx_mbps} Mbit/s` : '—'}
                    </td>
                    <td className="px-4 py-2.5 font-mono tabular-nums">
                      {st.tx_mbps > 0 ? `${st.tx_mbps} Mbit/s` : '—'}
                    </td>
                    <td className="px-5 py-2.5 font-mono tabular-nums">{st.ip || '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}
