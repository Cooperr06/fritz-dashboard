import { describe, expect, it } from 'vitest';
import {
  bucketLabelForRange,
  bucketSecondsForRange,
  bucketTimeSeries,
} from './chartBuckets';

describe('chartBuckets helpers', () => {
  it('returns expected bucket sizes and labels for all time ranges', () => {
    expect(bucketSecondsForRange('1h')).toBe(120);
    expect(bucketSecondsForRange('6h')).toBe(600);
    expect(bucketSecondsForRange('24h')).toBe(1800);
    expect(bucketSecondsForRange('7d')).toBe(10800);
    expect(bucketSecondsForRange('30d')).toBe(43200);
    expect(bucketSecondsForRange('90d')).toBe(86400);

    expect(bucketLabelForRange('1h')).toBe('2m');
    expect(bucketLabelForRange('6h')).toBe('10m');
    expect(bucketLabelForRange('24h')).toBe('30m');
    expect(bucketLabelForRange('7d')).toBe('3h');
    expect(bucketLabelForRange('30d')).toBe('12h');
    expect(bucketLabelForRange('90d')).toBe('1d');
  });

  it('returns empty array for empty input', () => {
    const result = bucketTimeSeries(
      [] as Array<{ ts: number; val: number }>,
      '1h',
      (p) => p.ts,
      (bucketTs, group) => ({ bucketTs, count: group.length }),
    );
    expect(result).toEqual([]);
  });

  it('groups Unix-second points by bucket, sorts ascending, and aggregates', () => {
    const base = 1_700_000_400; // divisible by 120 (1h bucket)
    const items = [
      { ts: base + 130, val: 30 },
      { ts: base + 10, val: 10 },
      { ts: base + 90, val: 20 },
      { ts: base + 150, val: 50 },
    ];

    const result = bucketTimeSeries(
      items,
      '1h',
      (item) => item.ts,
      (bucketTs, group) => ({
        bucketTs,
        avg: group.reduce((acc, g) => acc + g.val, 0) / group.length,
        count: group.length,
      }),
    );

    expect(result).toEqual([
      { bucketTs: base, avg: 15, count: 2 },
      { bucketTs: base + 120, avg: 40, count: 2 },
    ]);
  });

  it('handles Unix-millisecond timestamps and ignores invalid timestamps', () => {
    const baseSec = 1_700_000_400; // divisible by 600 (6h bucket)
    const items = [
      { ts: (baseSec + 100) * 1000, val: 4 },
      { ts: (baseSec + 200) * 1000, val: 6 },
      { ts: 0, val: 99 },
      { ts: -10, val: 99 },
      { ts: Number.NaN, val: 99 },
    ];

    const result = bucketTimeSeries(
      items,
      '6h',
      (item) => item.ts,
      (bucketTs, group) => ({
        bucketTs,
        sum: group.reduce((acc, g) => acc + g.val, 0),
      }),
    );

    expect(result).toEqual([{ bucketTs: baseSec, sum: 10 }]);
  });
});
