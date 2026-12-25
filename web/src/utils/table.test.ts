import { describe, expect, it } from 'vitest';
import {
  compareSortValues,
  filterAndSortRows,
  ipv4ToNumber,
  type TableColumnConfig,
} from './table';

describe('ipv4ToNumber', () => {
  it('converts valid IPv4 addresses to unsigned 32-bit integers preserving order', () => {
    const a = ipv4ToNumber('192.0.2.2');
    const b = ipv4ToNumber('192.0.2.10');
    const c = ipv4ToNumber('127.255.255.255');
    const d = ipv4ToNumber('192.0.2.1');
    expect(ipv4ToNumber('0.0.0.0')).toBe(0);
    expect(a).not.toBeNull();
    expect(b).not.toBeNull();
    expect(c).not.toBeNull();
    expect(d).not.toBeNull();
    expect(a!).toBeLessThan(b!);
    expect(c!).toBeLessThan(d!);
    expect(ipv4ToNumber('255.255.255.255')).toBe(4_294_967_295);
  });

  it('returns null for invalid, empty, or non-IPv4 addresses', () => {
    expect(ipv4ToNumber('')).toBeNull();
    expect(ipv4ToNumber('   ')).toBeNull();
    expect(ipv4ToNumber('2001:db8::1')).toBeNull();
    expect(ipv4ToNumber('999.0.0.1')).toBeNull();
    expect(ipv4ToNumber('not-an-ip')).toBeNull();
  });
});

describe('compareSortValues', () => {
  it('always sorts null, undefined, NaN, and empty strings last in both asc and desc order', () => {
    expect(compareSortValues(null, 5, 'asc')).toBe(1);
    expect(compareSortValues(null, 5, 'desc')).toBe(1);
    expect(compareSortValues(5, undefined, 'asc')).toBe(-1);
    expect(compareSortValues(5, undefined, 'desc')).toBe(-1);
    expect(compareSortValues(Number.NaN, 'a', 'asc')).toBe(1);
    expect(compareSortValues(Number.NaN, 'a', 'desc')).toBe(1);
    expect(compareSortValues('', 'alpha', 'asc')).toBe(1);
    expect(compareSortValues('', 'alpha', 'desc')).toBe(1);
    expect(compareSortValues('   ', 'alpha', 'asc')).toBe(1);
    expect(compareSortValues('   ', 'alpha', 'desc')).toBe(1);
    expect(compareSortValues('alpha', '', 'asc')).toBe(-1);
    expect(compareSortValues('alpha', '  ', 'desc')).toBe(-1);
    expect(compareSortValues(null, undefined, 'asc')).toBe(0);
    expect(compareSortValues('', '   ', 'asc')).toBe(0);
  });

  it('compares numbers numerically', () => {
    expect(compareSortValues(2, 10, 'asc')).toBe(-1);
    expect(compareSortValues(2, 10, 'desc')).toBe(1);
    expect(compareSortValues(7, 7, 'asc')).toBe(0);
  });

  it('compares booleans with false < true in asc and true > false in desc', () => {
    expect(compareSortValues(false, true, 'asc')).toBe(-1);
    expect(compareSortValues(true, false, 'asc')).toBe(1);
    expect(compareSortValues(true, false, 'desc')).toBe(-1);
    expect(compareSortValues(false, true, 'desc')).toBe(1);
  });

  it('compares strings naturally and case-insensitively', () => {
    expect(compareSortValues('LAN 2', 'lan 10', 'asc')).toBeLessThan(0);
    expect(compareSortValues('LAN 2', 'lan 10', 'desc')).toBeGreaterThan(0);
  });
});

describe('filterAndSortRows', () => {
  interface SampleRow {
    id: string;
    name: string;
    ip: string;
    speed: number | null;
    active: boolean;
    tags: string;
  }

  const columns: TableColumnConfig<SampleRow, 'name' | 'ip' | 'speed' | 'active' | 'tags'>[] = [
    { key: 'name', sortValue: (r) => r.name },
    { key: 'ip', sortValue: (r) => ipv4ToNumber(r.ip), searchValue: (r) => r.ip },
    { key: 'speed', sortValue: (r) => r.speed },
    { key: 'active', sortValue: (r) => r.active, searchValue: (r) => (r.active ? 'online' : 'offline') },
    { key: 'tags', searchValue: (r) => r.tags },
  ];

  const rows: SampleRow[] = [
    { id: '1', name: 'Office PC', ip: '192.0.2.10', speed: 1000, active: true, tags: 'wired lan' },
    { id: '2', name: 'Phone', ip: '192.0.2.2', speed: 866, active: true, tags: 'wifi 5ghz' },
    { id: '3', name: 'Printer', ip: '192.0.2.50', speed: null, active: false, tags: 'wifi 2.4ghz' },
  ];

  it('matches all whitespace-separated tokens across all columns', () => {
    const res = filterAndSortRows(rows, columns, 'wifi online 192.0.2.2', null);
    expect(res.map((r) => r.id)).toEqual(['2']);
  });

  it('sorts without mutating the input array and places null speeds last', () => {
    const originalOrder = rows.map((r) => r.id);
    const asc = filterAndSortRows(rows, columns, '', { key: 'speed', dir: 'asc' });
    const desc = filterAndSortRows(rows, columns, '', { key: 'speed', dir: 'desc' });
    const byIp = filterAndSortRows(rows, columns, '', { key: 'ip', dir: 'asc' });

    expect(asc.map((r) => r.id)).toEqual(['2', '1', '3']);
    expect(desc.map((r) => r.id)).toEqual(['1', '2', '3']);
    expect(byIp.map((r) => r.id)).toEqual(['2', '1', '3']);
    expect(rows.map((r) => r.id)).toEqual(originalOrder);
  });

  it('places empty and IPv6 addresses last when sorting IPv4 asc and desc', () => {
    const mixed: SampleRow[] = [
      { id: 'v6', name: 'IPv6 Host', ip: '2001:db8::1', speed: 100, active: true, tags: 'lan' },
      { id: 'a', name: 'Alpha', ip: '192.0.2.2', speed: 100, active: true, tags: 'lan' },
      { id: 'empty', name: '', ip: '', speed: 100, active: true, tags: 'lan' },
      { id: 'b', name: '  ', ip: '198.51.100.1', speed: 100, active: true, tags: 'lan' },
    ];

    const ipAsc = filterAndSortRows(mixed, columns, '', { key: 'ip', dir: 'asc' });
    const ipDesc = filterAndSortRows(mixed, columns, '', { key: 'ip', dir: 'desc' });
    expect(ipAsc.slice(0, 2).map((r) => r.id)).toEqual(['a', 'b']);
    expect(ipAsc.slice(2).map((r) => r.id).sort()).toEqual(['empty', 'v6']);
    expect(ipDesc.slice(0, 2).map((r) => r.id)).toEqual(['b', 'a']);
    expect(ipDesc.slice(2).map((r) => r.id).sort()).toEqual(['empty', 'v6']);

    const nameAsc = filterAndSortRows(mixed, columns, '', { key: 'name', dir: 'asc' });
    const nameDesc = filterAndSortRows(mixed, columns, '', { key: 'name', dir: 'desc' });
    expect(nameAsc.slice(0, 2).map((r) => r.id)).toEqual(['a', 'v6']);
    expect(nameAsc.slice(2).map((r) => r.id).sort()).toEqual(['b', 'empty']);
    expect(nameDesc.slice(0, 2).map((r) => r.id)).toEqual(['v6', 'a']);
    expect(nameDesc.slice(2).map((r) => r.id).sort()).toEqual(['b', 'empty']);
  });
});
