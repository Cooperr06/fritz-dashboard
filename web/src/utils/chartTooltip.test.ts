import { describe, expect, it } from 'vitest';
import {
  buildStackedBarTooltipFormatter,
  buildUnitTooltipFormatter,
  escapeHtml,
  roundOneDecimal,
} from './chartTooltip';

describe('escapeHtml', () => {
  it('escapes HTML metacharacters safely', () => {
    expect(escapeHtml(`<script>"a" & 'b'</script>`)).toBe(
      '&lt;script&gt;&quot;a&quot; &amp; &#39;b&#39;&lt;/script&gt;',
    );
  });
});

describe('roundOneDecimal', () => {
  it('rounds finite numbers to one decimal place and returns null otherwise', () => {
    expect(roundOneDecimal(24.34)).toBe(24.3);
    expect(roundOneDecimal(24.36)).toBe(24.4);
    expect(roundOneDecimal(0)).toBe(0);
    expect(roundOneDecimal(null)).toBeNull();
    expect(roundOneDecimal(undefined)).toBeNull();
    expect(roundOneDecimal(Number.NaN)).toBeNull();
    expect(roundOneDecimal(Number.POSITIVE_INFINITY)).toBeNull();
  });
});

describe('buildStackedBarTooltipFormatter', () => {
  it('formats escaped series rows and bold total sum', () => {
    const format = buildStackedBarTooltipFormatter('Total <clients>');
    const html = format([
      { axisValueLabel: '12:00 <UTC>', seriesName: 'LAN & Eth', value: 4, color: '#06b6d4' },
      { axisValueLabel: '12:00 <UTC>', seriesName: 'Wi-Fi', value: 6, color: '#10b981' },
    ]);

    expect(html).toContain('12:00 &lt;UTC&gt;');
    expect(html).toContain('LAN &amp; Eth');
    expect(html).toContain('Wi-Fi');
    expect(html).toContain('Total &lt;clients&gt;');
    expect(html).toContain('>10<');
    expect(html).not.toContain('<UTC>');
  });

  it('returns empty string for empty or non-array input', () => {
    const format = buildStackedBarTooltipFormatter('Total');
    expect(format([])).toBe('');
    expect(format(null)).toBe('');
  });
});

describe('buildUnitTooltipFormatter', () => {
  it('formats values with configured units and renders em dash for missing values', () => {
    const format = buildUnitTooltipFormatter({ CPU: '%', Temp: '°C' }, 1);
    const html = format([
      { axisValueLabel: '14:05', seriesName: 'CPU', value: 24.34, color: '#06b6d4' },
      { axisValueLabel: '14:05', seriesName: 'Temp', value: null, color: '#fb7185' },
      { axisValueLabel: '14:05', seriesName: 'RAM', value: 61.52, color: '#a78bfa' },
    ]);

    expect(html).toContain('14:05');
    expect(html).toContain('24.3 %');
    expect(html).toContain('—');
    expect(html).toContain('61.5');
  });

  it('escapes series names and headers', () => {
    const format = buildUnitTooltipFormatter({ '<b>CPU</b>': '%' });
    const html = format([
      { axisValueLabel: '<time>', seriesName: '<b>CPU</b>', value: 12, color: '#06b6d4' },
    ]);

    expect(html).toContain('&lt;time&gt;');
    expect(html).toContain('&lt;b&gt;CPU&lt;/b&gt;');
    expect(html).not.toContain('<b>CPU</b>');
  });
});
