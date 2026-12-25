import { useEffect, useRef } from 'react';
import * as echarts from 'echarts/core';
import { BarChart, LineChart } from 'echarts/charts';
import {
  DataZoomComponent,
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import type { EChartsCoreOption, EChartsType } from 'echarts/core';
import type { ThemeMode } from '../utils/theme';

echarts.use([
  LineChart,
  BarChart,
  DataZoomComponent,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  CanvasRenderer,
]);

export interface ChartThemeTokens {
  text: string;
  muted: string;
  axisLine: string;
  splitLine: string;
  tooltipBg: string;
  tooltipBorder: string;
  tooltipText: string;
  cyan: string;
  cyanSoft: string;
  emerald: string;
  emeraldSoft: string;
  amber: string;
  amberSoft: string;
  rose: string;
  roseSoft: string;
  slate: string;
  violet: string;
  sky: string;
}

export function chartThemeTokens(theme: ThemeMode): ChartThemeTokens {
  if (theme === 'dark') {
    return {
      text: '#e2e8f0',
      muted: '#94a3b8',
      axisLine: '#334155',
      splitLine: 'rgba(51, 65, 85, 0.45)',
      tooltipBg: 'rgba(15, 23, 42, 0.96)',
      tooltipBorder: '#334155',
      tooltipText: '#f1f5f9',
      cyan: '#22d3ee',
      cyanSoft: 'rgba(34, 211, 238, 0.16)',
      emerald: '#34d399',
      emeraldSoft: 'rgba(52, 211, 153, 0.16)',
      amber: '#fbbf24',
      amberSoft: 'rgba(251, 191, 36, 0.16)',
      rose: '#fb7185',
      roseSoft: 'rgba(251, 113, 133, 0.16)',
      slate: '#94a3b8',
      violet: '#a78bfa',
      sky: '#38bdf8',
    };
  }
  return {
    text: '#0f172a',
    muted: '#64748b',
    axisLine: '#cbd5e1',
    splitLine: 'rgba(203, 213, 225, 0.7)',
    tooltipBg: 'rgba(255, 255, 255, 0.98)',
    tooltipBorder: '#cbd5e1',
    tooltipText: '#0f172a',
    cyan: '#0891b2',
    cyanSoft: 'rgba(8, 145, 178, 0.12)',
    emerald: '#059669',
    emeraldSoft: 'rgba(5, 150, 105, 0.12)',
    amber: '#d97706',
    amberSoft: 'rgba(217, 119, 6, 0.12)',
    rose: '#e11d48',
    roseSoft: 'rgba(225, 29, 72, 0.12)',
    slate: '#64748b',
    violet: '#7c3aed',
    sky: '#0284c7',
  };
}

export function timeSeriesDataZoom(tokens: ChartThemeTokens) {
  return [
    {
      type: 'inside' as const,
      xAxisIndex: 0,
      filterMode: 'none' as const,
      zoomOnMouseWheel: 'shift' as const,
      moveOnMouseMove: true,
      moveOnMouseWheel: false,
    },
    {
      type: 'slider' as const,
      xAxisIndex: 0,
      filterMode: 'none' as const,
      height: 18,
      bottom: 4,
      borderColor: tokens.axisLine,
      backgroundColor: 'transparent',
      fillerColor: tokens.cyanSoft,
      handleStyle: { color: tokens.cyan, borderColor: tokens.cyan },
      moveHandleStyle: { color: tokens.muted },
      textStyle: { color: tokens.muted, fontSize: 10 },
      showDetail: false,
    },
  ];
}

function stripDataZoomRangeItem(item: unknown): unknown {
  if (!item || typeof item !== 'object') return item;
  const { start: _s, end: _e, startValue: _sv, endValue: _ev, ...rest } = item as Record<
    string,
    unknown
  >;
  return rest;
}

function stripDataZoomRange(dataZoom: unknown): unknown {
  if (Array.isArray(dataZoom)) {
    return dataZoom.map(stripDataZoomRangeItem);
  }
  return stripDataZoomRangeItem(dataZoom);
}

function withoutAnimation(opt: EChartsCoreOption): EChartsCoreOption {
  return {
    ...opt,
    animation: false,
    animationDuration: 0,
    animationDurationUpdate: 0,
  };
}

interface EChartProps {
  option: EChartsCoreOption;
  className?: string;
  height?: number | string;
  /** Changing this key resets `dataZoom` state cleanly without replaying animations. */
  resetKey?: string | number;
}

function optionSignature(opt: EChartsCoreOption): string {
  const series = Array.isArray((opt as { series?: unknown }).series)
    ? ((opt as { series: Array<{ name?: unknown; type?: unknown }> }).series)
    : [];
  const seriesSig = series
    .map((s) => `${String(s?.name ?? '')}:${String(s?.type ?? '')}`)
    .join('\u0000');
  const tooltipBg = String(
    ((opt as { tooltip?: { backgroundColor?: unknown } }).tooltip?.backgroundColor) ?? '',
  );
  return `${series.length}|${seriesSig}|${tooltipBg}`;
}

export function EChart({ option, className = '', height = 260, resetKey }: EChartProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const instanceRef = useRef<EChartsType | null>(null);
  const hasRenderedRef = useRef(false);
  const prevSignatureRef = useRef('');
  const prevResetKeyRef = useRef<string | number | undefined>(undefined);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const chart = echarts.init(el, undefined, { renderer: 'canvas' });
    instanceRef.current = chart;
    hasRenderedRef.current = false;
    prevSignatureRef.current = '';
    prevResetKeyRef.current = undefined;

    let rafId: number | null = null;
    const resizeObserver = new ResizeObserver(() => {
      if (rafId !== null) window.cancelAnimationFrame(rafId);
      rafId = window.requestAnimationFrame(() => {
        if (instanceRef.current && !instanceRef.current.isDisposed()) {
          instanceRef.current.resize();
        }
      });
    });
    resizeObserver.observe(el);

    return () => {
      if (rafId !== null) window.cancelAnimationFrame(rafId);
      resizeObserver.disconnect();
      if (instanceRef.current && !instanceRef.current.isDisposed()) {
        instanceRef.current.dispose();
      }
      instanceRef.current = null;
      hasRenderedRef.current = false;
      prevSignatureRef.current = '';
      prevResetKeyRef.current = undefined;
    };
  }, []);

  useEffect(() => {
    const chart = instanceRef.current;
    if (!chart || chart.isDisposed()) return;
    try {
      const sig = optionSignature(option);
      const shouldReset =
        !hasRenderedRef.current ||
        prevSignatureRef.current !== sig ||
        prevResetKeyRef.current !== resetKey;
      if (shouldReset) {
        const nextOption = hasRenderedRef.current ? withoutAnimation(option) : option;
        chart.setOption(nextOption, { notMerge: true, lazyUpdate: true });
        hasRenderedRef.current = true;
        prevSignatureRef.current = sig;
        prevResetKeyRef.current = resetKey;
      } else {
        const base = withoutAnimation(option);
        const rawOpt = base as Record<string, unknown>;
        const nextOption: EChartsCoreOption =
          rawOpt.dataZoom !== undefined
            ? { ...base, dataZoom: stripDataZoomRange(rawOpt.dataZoom) }
            : base;
        chart.setOption(nextOption, { notMerge: false, lazyUpdate: true });
      }
    } catch (err) {
      if (import.meta.env.DEV) {
        console.warn('EChart setOption error:', err);
      }
    }
  }, [option, resetKey]);

  return (
    <div
      ref={containerRef}
      className={`w-full ${className}`}
      style={{ height: typeof height === 'number' ? `${height}px` : height }}
    />
  );
}
