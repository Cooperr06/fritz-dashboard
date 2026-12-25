import type { TimeRange } from '../types/api';
import { toEpochMs } from './format';

const BUCKET_SECONDS_BY_RANGE: Record<TimeRange, number> = {
  '1h': 120,
  '6h': 600,
  '24h': 1800,
  '7d': 10800,
  '30d': 43200,
  '90d': 86400,
};

const BUCKET_LABEL_BY_RANGE: Record<TimeRange, string> = {
  '1h': '2m',
  '6h': '10m',
  '24h': '30m',
  '7d': '3h',
  '30d': '12h',
  '90d': '1d',
};

export function bucketSecondsForRange(range: TimeRange): number {
  return BUCKET_SECONDS_BY_RANGE[range];
}

export function bucketLabelForRange(range: TimeRange): string {
  return BUCKET_LABEL_BY_RANGE[range];
}

/**
 * Group time-series points into fixed buckets for the active time range.
 * Accepts timestamps in either Unix seconds or Unix milliseconds via `toEpochMs`.
 * Returns aggregated entries sorted ascending by bucket timestamp (Unix seconds).
 */
export function bucketTimeSeries<T, R>(
  items: readonly T[],
  range: TimeRange,
  getTs: (item: T) => number,
  aggregate: (bucketTs: number, group: T[]) => R,
): R[] {
  if (items.length === 0) return [];
  const bucketSecs = bucketSecondsForRange(range);
  const groups = new Map<number, T[]>();

  for (const item of items) {
    const ms = toEpochMs(getTs(item));
    if (ms <= 0) continue;
    const epochSec = ms / 1000;
    const bucketTs = Math.floor(epochSec / bucketSecs) * bucketSecs;
    const existing = groups.get(bucketTs);
    if (existing) {
      existing.push(item);
    } else {
      groups.set(bucketTs, [item]);
    }
  }

  const sortedKeys = Array.from(groups.keys()).sort((a, b) => a - b);
  return sortedKeys.map((bucketTs) => aggregate(bucketTs, groups.get(bucketTs)!));
}
