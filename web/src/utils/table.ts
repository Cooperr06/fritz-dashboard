export type SortDirection = 'asc' | 'desc';

export interface SortState<K extends string = string> {
  key: K;
  dir: SortDirection;
}

export type SortValue = string | number | boolean | null | undefined;

export interface TableColumnConfig<T, K extends string = string> {
  key: K;
  sortValue?: (row: T) => SortValue;
  searchValue?: (row: T) => string;
}

const IPV4_PATTERN = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/;

/**
 * Convert a dotted IPv4 address string to an unsigned 32-bit integer for numeric sorting.
 * Returns `null` for empty, IPv6, or invalid IPv4 strings so they always sort last.
 */
export function ipv4ToNumber(ip: string): number | null {
  const trimmed = ip.trim();
  const match = IPV4_PATTERN.exec(trimmed);
  if (!match) return null;
  const a = Number(match[1]);
  const b = Number(match[2]);
  const c = Number(match[3]);
  const d = Number(match[4]);
  if (a > 255 || b > 255 || c > 255 || d > 255) {
    return null;
  }
  return ((a * 256 + b) * 256 + c) * 256 + d;
}

function isEmptySortValue(value: SortValue): value is null | undefined | '' {
  return (
    value === null ||
    value === undefined ||
    (typeof value === 'number' && Number.isNaN(value)) ||
    (typeof value === 'string' && value.trim() === '')
  );
}

/**
 * Compare two cell values for sorting.
 * Null, undefined, NaN, and empty/whitespace-only string values always sort last regardless of direction.
 */
export function compareSortValues(
  a: SortValue,
  b: SortValue,
  dir: SortDirection,
): number {
  const aEmpty = isEmptySortValue(a);
  const bEmpty = isEmptySortValue(b);
  if (aEmpty && bEmpty) return 0;
  if (aEmpty) return 1;
  if (bEmpty) return -1;

  const mult = dir === 'asc' ? 1 : -1;

  if (typeof a === 'number' && typeof b === 'number') {
    if (a === b) return 0;
    return (a < b ? -1 : 1) * mult;
  }

  if (typeof a === 'boolean' && typeof b === 'boolean') {
    if (a === b) return 0;
    return (a ? 1 : -1) * mult;
  }

  return (
    String(a).localeCompare(String(b), undefined, {
      numeric: true,
      sensitivity: 'base',
    }) * mult
  );
}

function columnSearchText<T, K extends string>(
  col: TableColumnConfig<T, K>,
  row: T,
): string {
  if (col.searchValue) {
    return col.searchValue(row).toLowerCase();
  }
  if (col.sortValue) {
    const val = col.sortValue(row);
    if (isEmptySortValue(val)) return '';
    return String(val).toLowerCase();
  }
  return '';
}

/**
 * Filter rows so every whitespace-separated search token matches at least one column,
 * then sort by the active column state without mutating the input array.
 */
export function filterAndSortRows<T, K extends string>(
  rows: readonly T[],
  columns: readonly TableColumnConfig<T, K>[],
  search: string,
  sort: SortState<K> | null,
): T[] {
  const tokens = search
    .trim()
    .toLowerCase()
    .split(/\s+/)
    .filter((token) => token.length > 0);

  let filtered: T[];
  if (tokens.length === 0) {
    filtered = rows.slice();
  } else {
    filtered = rows.filter((row) => {
      const colTexts = columns.map((col) => columnSearchText(col, row));
      return tokens.every((token) => colTexts.some((text) => text.includes(token)));
    });
  }

  if (!sort) {
    return filtered;
  }

  const sortCol = columns.find((col) => col.key === sort.key);
  if (!sortCol || !sortCol.sortValue) {
    return filtered;
  }

  const getValue = sortCol.sortValue;
  return filtered.sort((a, b) => compareSortValues(getValue(a), getValue(b), sort.dir));
}
