import { describe, expect, it } from 'vitest';
import {
  formatBps,
  formatBytes,
  formatDb,
  formatDuration,
  formatKbps,
  normalizeBandLabel,
  toEpochMs,
  trafficAxisUnit,
} from './format';

describe('toEpochMs', () => {
  it('converts Unix seconds to milliseconds and preserves milliseconds', () => {
    expect(toEpochMs(1_700_000_000)).toBe(1_700_000_000_000);
    expect(toEpochMs(1_700_000_000_123)).toBe(1_700_000_000_123);
  });

  it('returns 0 for non-positive or non-finite values', () => {
    expect(toEpochMs(0)).toBe(0);
    expect(toEpochMs(-100)).toBe(0);
    expect(toEpochMs(Number.NaN)).toBe(0);
    expect(toEpochMs(Number.POSITIVE_INFINITY)).toBe(0);
  });
});

describe('formatBps', () => {
  it('formats bit/s, Kbit/s, Mbit/s, and Gbit/s scales', () => {
    expect(formatBps(0)).toBe('0 bit/s');
    expect(formatBps(512.4)).toBe('512 bit/s');
    expect(formatBps(1_500)).toBe('1.5 Kbit/s');
    expect(formatBps(250_000)).toBe('250 Kbit/s');
    expect(formatBps(12_340_000)).toBe('12.34 Mbit/s');
    expect(formatBps(123_400_000)).toBe('123.4 Mbit/s');
    expect(formatBps(2_500_000_000)).toBe('2.50 Gbit/s');
    expect(formatBps(-2_000_000, 1)).toBe('-2.0 Mbit/s');
  });

  it('returns em dash for null, undefined, and non-finite inputs', () => {
    expect(formatBps(null)).toBe('—');
    expect(formatBps(undefined)).toBe('—');
    expect(formatBps(Number.NaN)).toBe('—');
    expect(formatBps(Number.NEGATIVE_INFINITY)).toBe('—');
  });
});

describe('formatKbps', () => {
  it('formats Kbit/s, Mbit/s, and Gbit/s sync rates', () => {
    expect(formatKbps(0)).toBe('0 Kbit/s');
    expect(formatKbps(768.2)).toBe('768 Kbit/s');
    expect(formatKbps(40_500)).toBe('40.50 Mbit/s');
    expect(formatKbps(250_400)).toBe('250.4 Mbit/s');
    expect(formatKbps(1_000_000)).toBe('1.00 Gbit/s');
  });

  it('returns em dash for null, undefined, and non-finite inputs', () => {
    expect(formatKbps(null)).toBe('—');
    expect(formatKbps(undefined)).toBe('—');
    expect(formatKbps(Number.NaN)).toBe('—');
  });
});

describe('formatBytes', () => {
  it('formats binary byte units including zero and negative values', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1024)).toBe('1.0 KiB');
    expect(formatBytes(1536, 2)).toBe('1.50 KiB');
    expect(formatBytes(1024 ** 2)).toBe('1.0 MiB');
    expect(formatBytes(1024 ** 3)).toBe('1.0 GiB');
    expect(formatBytes(1024 ** 4)).toBe('1.0 TiB');
    expect(formatBytes(1024 ** 5)).toBe('1.0 PiB');
    expect(formatBytes(-2048)).toBe('-2.0 KiB');
  });

  it('returns em dash for null, undefined, and non-finite inputs', () => {
    expect(formatBytes(null)).toBe('—');
    expect(formatBytes(undefined)).toBe('—');
    expect(formatBytes(Number.NaN)).toBe('—');
    expect(formatBytes(Number.POSITIVE_INFINITY)).toBe('—');
  });
});

describe('formatDuration', () => {
  it('formats seconds, minutes, hours, and days', () => {
    expect(formatDuration(0)).toBe('0s');
    expect(formatDuration(45.9)).toBe('45s');
    expect(formatDuration(125)).toBe('2m 5s');
    expect(formatDuration(3_720)).toBe('1h 2m');
    expect(formatDuration(90_060)).toBe('1d 1h 1m');
  });

  it('returns em dash for null, undefined, negative, and non-finite inputs', () => {
    expect(formatDuration(null)).toBe('—');
    expect(formatDuration(undefined)).toBe('—');
    expect(formatDuration(-1)).toBe('—');
    expect(formatDuration(Number.NaN)).toBe('—');
    expect(formatDuration(Number.POSITIVE_INFINITY)).toBe('—');
  });
});

describe('formatDb', () => {
  it('formats valid decibel values to one decimal place', () => {
    expect(formatDb(0)).toBe('0.0 dB');
    expect(formatDb(6.46)).toBe('6.5 dB');
    expect(formatDb(-12.3)).toBe('-12.3 dB');
  });

  it('returns em dash for null, undefined, and non-finite inputs', () => {
    expect(formatDb(null)).toBe('—');
    expect(formatDb(undefined)).toBe('—');
    expect(formatDb(Number.NaN)).toBe('—');
    expect(formatDb(Number.POSITIVE_INFINITY)).toBe('—');
  });
});

describe('trafficAxisUnit', () => {
  it('chooses the appropriate axis divisor and unit label', () => {
    expect(trafficAxisUnit(0)).toEqual({ divisor: 1, unit: 'bit/s' });
    expect(trafficAxisUnit(999)).toEqual({ divisor: 1, unit: 'bit/s' });
    expect(trafficAxisUnit(1_000)).toEqual({ divisor: 1_000, unit: 'Kbit/s' });
    expect(trafficAxisUnit(1_000_000)).toEqual({ divisor: 1_000_000, unit: 'Mbit/s' });
    expect(trafficAxisUnit(1_000_000_000)).toEqual({ divisor: 1_000_000_000, unit: 'Gbit/s' });
  });
});

describe('normalizeBandLabel', () => {
  it('normalizes known Wi-Fi band strings and falls back gracefully', () => {
    expect(normalizeBandLabel('6ghz')).toBe('6 GHz');
    expect(normalizeBandLabel('5 GHz')).toBe('5 GHz');
    expect(normalizeBandLabel('2.4ghz')).toBe('2.4 GHz');
    expect(normalizeBandLabel('wifi_24')).toBe('2.4 GHz');
    expect(normalizeBandLabel('2_4')).toBe('2.4 GHz');
    expect(normalizeBandLabel('Guest Wi-Fi')).toBe('Guest');
    expect(normalizeBandLabel('Custom Band')).toBe('Custom Band');
    expect(normalizeBandLabel('')).toBe('Wi-Fi');
  });
});
