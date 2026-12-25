export interface TooltipSeriesParam {
  axisValueLabel?: string | number;
  seriesName?: string;
  value?: unknown;
  color?: string;
}

export function escapeHtml(raw: string): string {
  return raw
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}

export function roundOneDecimal(value: number | null | undefined): number | null {
  if (value === null || value === undefined || !Number.isFinite(value)) {
    return null;
  }
  return Math.round(value * 10) / 10;
}

function toNumericValue(value: unknown): number | null {
  if (typeof value === 'number') {
    return Number.isFinite(value) ? value : null;
  }
  if (Array.isArray(value) && value.length >= 2) {
    const second = value[1];
    return typeof second === 'number' && Number.isFinite(second) ? second : null;
  }
  if (typeof value === 'string' && value.trim() !== '') {
    const num = Number(value);
    return Number.isFinite(num) ? num : null;
  }
  return null;
}

/**
 * Build an ECharts axis tooltip formatter for stacked bar charts showing each
 * series dot/count and a bold summary total row. All dynamic strings are HTML-escaped.
 */
export function buildStackedBarTooltipFormatter(totalLabel: string) {
  const safeTotalLabel = escapeHtml(totalLabel);
  return (params: unknown): string => {
    const items = Array.isArray(params) ? (params as TooltipSeriesParam[]) : [];
    if (items.length === 0) return '';

    const header = escapeHtml(String(items[0]?.axisValueLabel ?? ''));
    let total = 0;
    const rows: string[] = [];

    for (const item of items) {
      const numeric = toNumericValue(item.value) ?? 0;
      total += numeric;
      const color = escapeHtml(String(item.color ?? '#94a3b8'));
      const name = escapeHtml(String(item.seriesName ?? ''));
      rows.push(
        `<div style="display:flex;align-items:center;justify-content:space-between;gap:14px;line-height:1.5;">` +
          `<span style="display:inline-flex;align-items:center;gap:6px;">` +
          `<span style="width:8px;height:8px;border-radius:9999px;background:${color};display:inline-block;"></span>` +
          `<span>${name}</span>` +
          `</span>` +
          `<span style="font-variant-numeric:tabular-nums;">${escapeHtml(String(numeric))}</span>` +
          `</div>`,
      );
    }

    return (
      `<div style="font-size:12px;">` +
      `<div style="margin-bottom:4px;font-weight:600;">${header}</div>` +
      rows.join('') +
      `<div style="margin-top:4px;padding-top:4px;border-top:1px solid rgba(148,163,184,0.35);display:flex;justify-content:space-between;gap:14px;font-weight:600;">` +
      `<span>${safeTotalLabel}</span>` +
      `<span style="font-variant-numeric:tabular-nums;">${escapeHtml(String(total))}</span>` +
      `</div>` +
      `</div>`
    );
  };
}

/**
 * Build an ECharts axis tooltip formatter displaying each series value rounded
 * with its configured unit suffix (e.g. `24.3 %`, `61.5 °C`), or `—` when missing.
 */
export function buildUnitTooltipFormatter(
  seriesUnits: Record<string, string>,
  decimals = 1,
) {
  return (params: unknown): string => {
    const items = Array.isArray(params) ? (params as TooltipSeriesParam[]) : [];
    if (items.length === 0) return '';

    const header = escapeHtml(String(items[0]?.axisValueLabel ?? ''));
    const rows: string[] = [];

    for (const item of items) {
      const rawName = String(item.seriesName ?? '');
      const color = escapeHtml(String(item.color ?? '#94a3b8'));
      const name = escapeHtml(rawName);
      const numeric = toNumericValue(item.value);
      const unit = seriesUnits[rawName] ?? '';
      const formatted =
        numeric === null
          ? '—'
          : unit
            ? `${numeric.toFixed(decimals)} ${unit}`
            : numeric.toFixed(decimals);
      rows.push(
        `<div style="display:flex;align-items:center;justify-content:space-between;gap:14px;line-height:1.5;">` +
          `<span style="display:inline-flex;align-items:center;gap:6px;">` +
          `<span style="width:8px;height:8px;border-radius:9999px;background:${color};display:inline-block;"></span>` +
          `<span>${name}</span>` +
          `</span>` +
          `<span style="font-variant-numeric:tabular-nums;font-weight:500;">${escapeHtml(formatted)}</span>` +
          `</div>`,
      );
    }

    return (
      `<div style="font-size:12px;">` +
      `<div style="margin-bottom:4px;font-weight:600;">${header}</div>` +
      rows.join('') +
      `</div>`
    );
  };
}
