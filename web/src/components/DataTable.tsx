import { useMemo, useState } from 'react';
import type { MouseEvent, ReactNode } from 'react';
import { ArrowDown, ArrowUp, ArrowUpDown, Search, X } from 'lucide-react';
import {
  filterAndSortRows,
  type SortState,
  type SortValue,
  type TableColumnConfig,
} from '../utils/table';
import { Card, EmptyState } from './StateBlocks';

export interface DataTableColumn<T, K extends string = string>
  extends TableColumnConfig<T, K> {
  label: string;
  render: (row: T, idx: number) => ReactNode;
  sortable?: boolean;
  sortValue?: (row: T) => SortValue;
  searchValue?: (row: T) => string;
  headerClassName?: string;
  cellClassName?: string;
  align?: 'left' | 'right';
}

export interface DataTableProps<T, K extends string = string> {
  title?: string;
  subtitle?: string;
  icon?: ReactNode;
  headerExtra?: ReactNode;
  filterBar?: ReactNode;
  searchPlaceholder?: string;
  rows: readonly T[];
  /**
   * Optional unfiltered total row count when the caller applies external filters
   * (such as chip filters) before passing `rows`.
   *
   * Subtitle contract:
   * - If `subtitle` is omitted, always renders `${visible} of ${effectiveTotal} shown`.
   * - If `subtitle` is provided and neither search nor external filtering reduced the count,
   *   renders `subtitle`.
   * - If `subtitle` is provided and the count is filtered:
   *   - When `totalCount` is set or `subtitle` already contains `' of '`, renders
   *     `${visible} of ${effectiveTotal} shown` to avoid double counting.
   *   - Otherwise renders `${subtitle} · ${visible} of ${effectiveTotal} shown`.
   */
  totalCount?: number;
  columns: readonly DataTableColumn<T, K>[];
  rowKey: (row: T, idx: number) => string;
  defaultSort?: SortState<K>;
  onRowClick?: (row: T) => void;
  emptyTitle?: string;
  emptyDescription?: string;
  noMatchTitle?: string;
  maxHeightClassName?: string;
  compact?: boolean;
  bare?: boolean;
}

export function DataTable<T, K extends string = string>({
  title,
  subtitle,
  icon,
  headerExtra,
  filterBar,
  searchPlaceholder = 'Search all columns…',
  rows,
  totalCount,
  columns,
  rowKey,
  defaultSort,
  onRowClick,
  emptyTitle = 'No entries available',
  emptyDescription,
  noMatchTitle = 'No matching entries',
  maxHeightClassName,
  compact = false,
  bare = false,
}: DataTableProps<T, K>) {
  const [search, setSearch] = useState('');
  const [sort, setSort] = useState<SortState<K> | null>(defaultSort ?? null);

  const visibleRows = useMemo(
    () => filterAndSortRows(rows, columns, search, sort),
    [rows, columns, search, sort],
  );

  const hasSearch = search.trim().length > 0;
  const effectiveTotal = totalCount ?? rows.length;
  const countSummary = `${visibleRows.length} of ${effectiveTotal} shown`;
  const effectiveSubtitle = useMemo(() => {
    if (!subtitle) {
      return countSummary;
    }
    if (visibleRows.length === effectiveTotal && !hasSearch) {
      return subtitle;
    }
    if (totalCount !== undefined || subtitle.includes(' of ')) {
      return countSummary;
    }
    return `${subtitle} · ${countSummary}`;
  }, [subtitle, visibleRows.length, effectiveTotal, hasSearch, totalCount, countSummary]);

  const handleSortClick = (col: DataTableColumn<T, K>) => {
    const canSort = (col.sortable ?? true) && Boolean(col.sortValue);
    if (!canSort) return;
    setSort((prev) => {
      if (prev && prev.key === col.key) {
        return { key: col.key, dir: prev.dir === 'asc' ? 'desc' : 'asc' };
      }
      return { key: col.key, dir: 'asc' };
    });
  };

  const handleRowClick = (e: MouseEvent<HTMLTableRowElement>, row: T) => {
    if (!onRowClick) return;
    const target = e.target as Element | null;
    if (target?.closest('button, a, input, select, textarea')) {
      return;
    }
    onRowClick(row);
  };

  const cellPad = compact ? 'px-3 py-2' : 'px-4 py-2.5';
  const headPad = compact ? 'px-3 py-2' : 'px-4 py-2.5';

  const inner = (
    <>
      {/* Header with optional title/subtitle, extra actions, and top-right search bar */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-5 py-3.5 dark:border-slate-800">
        <div className="flex min-w-0 items-center gap-2.5">
          {icon ? (
            <span className="shrink-0 text-slate-500 dark:text-slate-400">{icon}</span>
          ) : null}
          <div className="min-w-0">
            {title ? (
              <h2 className="truncate text-sm font-semibold text-slate-900 dark:text-slate-100">
                {title}
              </h2>
            ) : null}
            <p className="truncate text-xs text-slate-500 tabular-nums dark:text-slate-400">
              {effectiveSubtitle}
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {headerExtra}
          <div className="relative">
            <Search
              className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-400"
              aria-hidden="true"
            />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={searchPlaceholder}
              aria-label={searchPlaceholder}
              className="h-8 w-48 rounded-lg border border-slate-200 bg-slate-50 pr-7 pl-8 text-xs text-slate-900 placeholder:text-slate-400 focus:border-cyan-500 focus:bg-white focus:outline-none sm:w-56 dark:border-slate-700 dark:bg-slate-800/70 dark:text-slate-100 dark:placeholder:text-slate-500 dark:focus:border-cyan-400 dark:focus:bg-slate-900"
            />
            {hasSearch ? (
              <button
                type="button"
                onClick={() => setSearch('')}
                className="absolute top-1/2 right-1.5 -translate-y-1/2 cursor-pointer rounded p-0.5 text-slate-400 transition hover:bg-slate-200 hover:text-slate-700 dark:hover:bg-slate-700 dark:hover:text-slate-200"
                aria-label="Clear search"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            ) : null}
          </div>
        </div>
      </div>

      {/* Optional filter bar */}
      {filterBar ? (
        <div className="border-b border-slate-200 px-5 py-2.5 dark:border-slate-800">
          {filterBar}
        </div>
      ) : null}

      {/* Table body or empty state */}
      {rows.length === 0 ? (
        <EmptyState title={emptyTitle} description={emptyDescription} compact={compact} />
      ) : visibleRows.length === 0 ? (
        <EmptyState
          icon={<Search className="h-5 w-5" />}
          title={noMatchTitle}
          description={`No rows match "${search.trim()}". Try clearing or broadening your search.`}
          compact={compact}
        />
      ) : (
        <div className={`overflow-x-auto ${maxHeightClassName ? `overflow-y-auto ${maxHeightClassName}` : ''}`}>
          <table className="w-full min-w-full border-collapse text-left text-xs">
            <thead className="sticky top-0 z-10 border-b border-slate-200 bg-slate-50 text-[11px] font-semibold tracking-wide text-slate-500 uppercase dark:border-slate-800 dark:bg-slate-900/95 dark:text-slate-400">
              <tr>
                {columns.map((col) => {
                  const canSort = (col.sortable ?? true) && Boolean(col.sortValue);
                  const isActive = sort?.key === col.key;
                  const ariaSort: 'ascending' | 'descending' | 'none' | undefined = canSort
                    ? isActive
                      ? sort?.dir === 'asc'
                        ? 'ascending'
                        : 'descending'
                      : 'none'
                    : undefined;
                  const alignRight = col.align === 'right';
                  return (
                    <th
                      key={col.key}
                      scope="col"
                      aria-sort={ariaSort}
                      className={`${headPad} whitespace-nowrap ${alignRight ? 'text-right' : 'text-left'} ${col.headerClassName ?? ''}`}
                    >
                      {canSort ? (
                        <button
                          type="button"
                          onClick={() => handleSortClick(col)}
                          className={`inline-flex cursor-pointer items-center gap-1 font-semibold uppercase transition hover:text-slate-900 dark:hover:text-slate-100 ${
                            isActive ? 'text-cyan-700 dark:text-cyan-300' : ''
                          } ${alignRight ? 'flex-row-reverse' : ''}`}
                        >
                          <span>{col.label}</span>
                          {isActive ? (
                            sort?.dir === 'asc' ? (
                              <ArrowUp className="h-3 w-3 shrink-0" aria-hidden="true" />
                            ) : (
                              <ArrowDown className="h-3 w-3 shrink-0" aria-hidden="true" />
                            )
                          ) : (
                            <ArrowUpDown
                              className="h-3 w-3 shrink-0 opacity-45"
                              aria-hidden="true"
                            />
                          )}
                        </button>
                      ) : (
                        <span>{col.label}</span>
                      )}
                    </th>
                  );
                })}
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800/70">
              {visibleRows.map((row, idx) => (
                <tr
                  key={rowKey(row, idx)}
                  onClick={onRowClick ? (e) => handleRowClick(e, row) : undefined}
                  className={`transition-colors hover:bg-slate-50 dark:hover:bg-slate-800/50 ${
                    onRowClick ? 'cursor-pointer' : ''
                  }`}
                >
                  {columns.map((col) => (
                    <td
                      key={col.key}
                      className={`${cellPad} ${col.align === 'right' ? 'text-right' : 'text-left'} ${col.cellClassName ?? ''}`}
                    >
                      {col.render(row, idx)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  );

  if (bare) {
    return <div>{inner}</div>;
  }

  return <Card className="overflow-hidden">{inner}</Card>;
}
