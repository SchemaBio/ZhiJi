'use client';

import { useEffect, useMemo, useRef, useState } from 'react';
import { ChevronRight } from 'lucide-react';
import { TableViewControls, useTableView } from '@/components/shared/TableViewControls';
import { useBusinessPermissions } from '@/components/providers/BusinessPermissionProvider';
import { useText } from '@/i18n/useText';
import { focusVariant, getOncologyResultTable, pinVariant, queryOncologyParquetTable } from '../result-api';
import { retainBrowserTable } from '@/lib/parquet-browser';
import {
  oncologyColumnValue,
  oncologyParquetTables,
  oncologyResultModules,
  oncologyReviewTables,
  type OncologyResultRow,
  type OncologyResultSummary,
  type OncologyResultTab,
  type OncologyValue,
  type OncologyTab,
  type SNVResultLocus,
} from '../oncology-results';
import type { ResultContext, TabConfig } from '../types';
import { FocusCheckbox, FocusColumnHeader, PinCheckbox, PinColumnHeader } from './ReviewCheckboxes';
import { OncologyResultInspector } from './OncologyResultInspector';
import { CopyTableButton } from './CopyTableButton';
import { SomaticFilterToolbar } from './SomaticFilterToolbar';
import {
  compileSomaticFilter,
  createSomaticFilterPreset,
  describeFilterTag,
  splitFilterTags,
  type SomaticAnalysisMode,
  type SomaticFilterState,
  type SomaticFilterTable,
} from '@/lib/somatic-filters';

type Props = {
  taskId: string;
  referenceGenome?: string;
  tab: OncologyResultTab;
  summary?: OncologyResultSummary;
  somaticMode?: SomaticAnalysisMode;
  parquetTables?: string[];
  activeRow: string | null;
  tabs: TabConfig[];
  permissions?: ResultContext['permissions'];
  onNavigate: (tab: OncologyTab, rowId?: string, locus?: SNVResultLocus) => void;
};

function valueTone(key: string, value: OncologyValue | undefined) {
  const str = typeof value === 'string' ? value : '';
  if (key === 'event') {
    switch (str.toUpperCase()) {
      case 'HOM_DEL':
        return 'bg-blue-700 text-white font-semibold';
      case 'HET_DEL':
        return 'bg-sky-100 text-sky-800 dark:bg-sky-950 dark:text-sky-200 font-medium';
      case 'GAIN':
        return 'bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-200 font-medium';
      case 'AMP':
        return 'bg-red-100 text-red-800 dark:bg-red-950 dark:text-red-200 font-semibold';
      case 'NEUTRAL':
        return 'bg-canvas-subtle text-fg-muted';
    }
  }
  if (key === 'svClass') {
    if (str === 'IGH_HIJACK') return 'bg-purple-100 text-purple-800 dark:bg-purple-950 dark:text-purple-200 font-semibold';
    if (str === 'FUSION') return 'bg-accent-subtle text-accent-fg font-medium';
    return 'bg-canvas-subtle text-fg-muted';
  }
  if (key === 'frame') {
    if (str === 'IN_FRAME') return 'bg-success-subtle text-success-fg font-medium';
    if (str === 'OUT_OF_FRAME') return 'bg-warning-subtle text-warning-fg';
    return 'bg-canvas-subtle text-fg-muted';
  }
  if (key === 'filter' || key === 'qc') {
    if (str === 'PASS') return 'bg-success-subtle text-success-fg font-medium';
    if (str) return 'bg-canvas-subtle text-fg-muted';
  }
  switch (value) {
    case 'oncologyResults.ready':
    case 'oncologyResults.detected':
    case 'oncologyResults.pass':
      return 'bg-success-subtle text-success-fg';
    case 'oncologyResults.lowCoverage':
    case 'oncologyResults.indeterminate':
    case 'oncologyResults.pending':
      return 'bg-warning-subtle text-warning-fg';
    default:
      return 'bg-canvas-subtle text-fg-muted';
  }
}

export function OncologyResultView({
  taskId,
  referenceGenome,
  tab,
  summary,
  somaticMode = 'pair',
  parquetTables,
  activeRow,
  tabs,
  permissions,
  onNavigate,
}: Props) {
  const t = useText();
  const { hasPermission } = useBusinessPermissions();
  const showReviewMarks = oncologyReviewTables.has(tab);
  const canManage = hasPermission('interpretation_reports.manage');
  const pendingRows = useRef(new Set<string>());
  const [savingRows, setSavingRows] = useState<Set<string>>(() => new Set());
  const [historyRevision, setHistoryRevision] = useState(0);
  const [markError, setMarkError] = useState<string | null>(null);
  const config = oncologyResultModules[tab];
  const optionalColumns = 'optionalColumns' in config ? config.optionalColumns : [];
  const view = useTableView(optionalColumns);
  const state = summary?.state ?? 'unavailable';

  const isParquetBacked = oncologyParquetTables.has(tab) && Boolean(parquetTables?.includes(tab));
  const [somaticFilter, setSomaticFilter] = useState<SomaticFilterState | null>(() =>
    oncologyParquetTables.has(tab)
      ? createSomaticFilterPreset(tab as SomaticFilterTable, somaticMode, 'strict_default')
      : null,
  );
  useEffect(() => {
    if (!oncologyParquetTables.has(tab)) {
      setSomaticFilter(null);
      return;
    }
    setSomaticFilter(prev =>
      prev && prev.table === tab && prev.mode === somaticMode
        ? prev
        : createSomaticFilterPreset(tab as SomaticFilterTable, somaticMode, 'strict_default'),
    );
  }, [taskId, tab, somaticMode]);

  useEffect(() => {
    if (!isParquetBacked) return;
    return retainBrowserTable(taskId, tab);
  }, [isParquetBacked, taskId, tab]);

  const compiledWhere = useMemo(
    () => (somaticFilter ? compileSomaticFilter(somaticFilter) : undefined),
    [somaticFilter],
  );

  const [result, setResult] = useState<OncologyResultRow[] | null>(null);
  const [totalCount, setTotalCount] = useState<number>(0);
  const [unfilteredCount, setUnfilteredCount] = useState<number | undefined>(undefined);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const [errorDetail, setErrorDetail] = useState<string | null>(null);
  const [retry, setRetry] = useState(0);
  const [query, setQuery] = useState('');
  const [debouncedQuery, setDebouncedQuery] = useState('');
  const [filter, setFilter] = useState<{ key: string; value: string } | null>(null);
  const [sort, setSort] = useState<{ key: string; direction: 1 | -1 } | null>(null);
  const [page, setPage] = useState(0);
  const [selection, setSelection] = useState<string | null | undefined>(undefined);
  const pageSize = 50;

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(query), 200);
    return () => window.clearTimeout(timer);
  }, [query]);

  useEffect(() => {
    if (state !== 'ready') return;
    const controller = new AbortController();
    setFailed(false);
    setErrorDetail(null);
    setLoading(true);

    if (isParquetBacked) {
      queryOncologyParquetTable(
        taskId,
        tab as 'cnv-gene' | 'cnv-exon' | 'cnv-chrom' | 'fusion',
        {
          page,
          pageSize,
          search: debouncedQuery.trim() || undefined,
          sortKey: sort?.key,
          sortDirection: sort ? (sort.direction === 1 ? 'asc' : 'desc') : undefined,
          whereExpr: compiledWhere,
        },
        controller.signal,
      )
        .then(table => {
          if (!controller.signal.aborted) {
            setResult(table.rows);
            setTotalCount(table.total ?? table.rows.length);
            setUnfilteredCount(table.unfilteredTotal);
            setLoading(false);
          }
        })
        .catch(parquetErr => {
          if (!controller.signal.aborted) {
            console.error('[OncologyResultView] Browser Parquet query failed for', tab, parquetErr);
            // Fallback to JSON table if browser Parquet fails
            getOncologyResultTable(taskId, tab, controller.signal)
              .then(table => {
                if (!controller.signal.aborted) {
                  setResult(table.rows);
                  setTotalCount(table.total ?? table.rows.length);
                  setUnfilteredCount(table.unfilteredTotal ?? table.rows.length);
                  setLoading(false);
                }
              })
              .catch(() => {
                if (!controller.signal.aborted) {
                  setErrorDetail(parquetErr instanceof Error ? parquetErr.message : String(parquetErr));
                  setFailed(true);
                  setLoading(false);
                }
              });
          }
        });
    } else {
      getOncologyResultTable(taskId, tab, controller.signal)
        .then(table => {
          if (!controller.signal.aborted) {
            setResult(table.rows);
            setTotalCount(table.rows.length);
            setUnfilteredCount(table.rows.length);
            setLoading(false);
          }
        })
        .catch(err => {
          if (!controller.signal.aborted) {
            setErrorDetail(err instanceof Error ? err.message : String(err));
            setFailed(true);
            setLoading(false);
          }
        });
    }
    return () => controller.abort();
  }, [state, taskId, tab, retry, isParquetBacked, page, debouncedQuery, sort, compiledWhere]);

  const label = (key: string) => t('oncologyResults.' + key);
  const display = (value: OncologyValue | undefined) => {
    if (value == null || value === '') return '—';
    if (typeof value === 'bigint') return Number(value).toLocaleString(t.locale);
    if (typeof value === 'number') return value.toLocaleString(t.locale, { maximumFractionDigits: 6 });
    if (typeof value !== 'string') return String(value);
    return value.startsWith('oncologyResults.') ? t(value) : value;
  };
  const tableColumns = [...config.columns, ...optionalColumns].map(id => ({
    id,
    header: label(id),
    accessor: (row: OncologyResultRow) => display(oncologyColumnValue(row, id)),
  }));
  const columns = view.apply(tableColumns).filter(column => column.visible).map(column => column.id);
  const cellPadding = view.density === 'compact' ? 'px-3 py-2' : 'px-3 py-3';
  const rows = result ?? [];

  // In Parquet mode, filtering/sorting/paging happen in DuckDB-Wasm. In JSON mode, do in-memory.
  const matches = useMemo(() => {
    if (isParquetBacked) return rows;
    const filtered = rows.filter(
      row =>
        (!filter || String(oncologyColumnValue(row, filter.key)) === filter.value) &&
        (!query.trim() ||
          Object.values({ ...row.details, ...row.values }).some(value =>
            display(value).toLocaleLowerCase(t.locale).includes(query.trim().toLocaleLowerCase(t.locale)),
          )),
    );
    const priority = (row: OncologyResultRow) => (row.focused ? 0 : row.pinned ? 1 : 2);
    if (showReviewMarks || sort) {
      filtered.sort((left, right) => {
        const markedOrder = showReviewMarks ? priority(left) - priority(right) : 0;
        if (markedOrder !== 0 || !sort) return markedOrder;
        const a = oncologyColumnValue(left, sort.key),
          b = oncologyColumnValue(right, sort.key);
        if (a == null) return b == null ? 0 : 1;
        if (b == null) return -1;
        const order =
          typeof a === 'number' && typeof b === 'number'
            ? a - b
            : display(a).localeCompare(display(b), t.locale, { numeric: true });
        return sort.direction * order;
      });
    }
    return filtered;
  }, [isParquetBacked, rows, filter, query, showReviewMarks, sort, t.locale]);

  const effectiveTotal = isParquetBacked ? totalCount : matches.length;
  const lastPage = Math.max(0, Math.ceil(effectiveTotal / pageSize) - 1);
  const current = Math.min(page, lastPage);
  const pageRows = isParquetBacked ? rows : matches.slice(current * pageSize, (current + 1) * pageSize);
  const selected = rows.find(row => row.id === (selection === undefined ? activeRow : selection));
  const title = label(config.label);
  const linked = (row: OncologyResultRow) => row.related?.filter(link => tabs.some(item => item.id === link.tab)) ?? [];
  const openRelated = (link: NonNullable<OncologyResultRow['related']>[number]) =>
    onNavigate(link.tab, link.id, link.tab === 'snv-indel' ? link.locus : undefined);
  const resetPage = () => setPage(0);
  const close = () => {
    if (activeRow) onNavigate(tab);
    else setSelection(null);
  };

  const handleJumpReciprocal = (reciprocalEventId: string) => {
    const found = rows.find(r => r.details?.eventId === reciprocalEventId || r.id === reciprocalEventId);
    if (found) {
      setSelection(found.id);
    } else {
      setQuery(reciprocalEventId);
      resetPage();
    }
  };

  async function setMark(rowId: string, mark: 'focused' | 'pinned', value: boolean) {
    if (pendingRows.current.has(rowId)) return;
    pendingRows.current.add(rowId);
    setSavingRows(new Set(pendingRows.current));
    setMarkError(null);
    try {
      const save = mark === 'focused' ? focusVariant : pinVariant;
      await save(taskId, tab, rowId, value);
      setHistoryRevision(revision => revision + 1);
      setResult(current => current?.map(row => (row.id === rowId ? { ...row, [mark]: value } : row)) ?? null);
    } catch {
      setMarkError(t(mark === 'focused' ? 'tasks.unableToSaveFocusSelection594b1f' : 'tasks.unableToSavePinStatus87ecc6'));
    } finally {
      pendingRows.current.delete(rowId);
      setSavingRows(new Set(pendingRows.current));
    }
  }

  return (
    <section aria-label={title} className="flex h-full min-h-0 flex-col gap-3 pt-3">
      <header className="flex shrink-0 flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="text-base font-semibold text-fg-default">{title}</h2>
          {tab === 'neoantigen' && <p className="text-xs text-fg-muted">{label('prediction')}</p>}
        </div>
        {state === 'ready' && pageRows.length > 0 && (
          <CopyTableButton
            rows={[columns.map(label), ...pageRows.map(row => columns.map(key => display(oncologyColumnValue(row, key))))]}
          />
        )}
      </header>

      {isParquetBacked && somaticFilter && state === 'ready' && (
        <SomaticFilterToolbar
          taskId={taskId}
          state={somaticFilter}
          onChange={next => {
            setSomaticFilter(next);
            resetPage();
          }}
          filteredTotal={effectiveTotal}
          unfilteredTotal={unfilteredCount}
          loading={loading}
        />
      )}

      {markError && (
        <p role="alert" className="text-sm text-danger-fg">
          {markError}
        </p>
      )}
      {state !== 'ready' ? (
        <p role="status" className="rounded-lg border border-border-default bg-canvas-default p-6 text-sm text-fg-muted">
          {label(state)}
        </p>
      ) : failed ? (
        <div role="alert" className="rounded-lg border border-border-default bg-canvas-default p-6 text-sm text-fg-muted">
          <p>{label('loadError')}</p>
          {errorDetail && <p className="mt-1 font-mono text-xs text-danger-fg">{errorDetail}</p>}
          <button
            type="button"
            className="mt-2 text-accent-fg hover:underline"
            onClick={() => {
              setFailed(false);
              setRetry(value => value + 1);
            }}
          >
            {label('retry')}
          </button>
        </div>
      ) : !result ? (
        <p role="status" className="p-6 text-sm text-fg-muted">
          {label('loading')}
        </p>
      ) : (
        <>
          {tab === 'biomarkers' && rows.length > 0 && (
            <div className="grid shrink-0 grid-cols-2 gap-2 lg:grid-cols-5">
              {rows
                .filter(row => ['MSI', 'HRD', 'DLBCL', 'HLA', 'TMB'].includes(row.id))
                .map(row => (
                  <button
                    key={row.id}
                    type="button"
                    onClick={() => setSelection(row.id)}
                    className="rounded-lg border border-border-default bg-canvas-default px-3 py-2 text-left hover:bg-canvas-subtle"
                  >
                    <span className="block text-xs text-fg-muted">{display(row.values.metric)}</span>
                    <span className="font-semibold text-fg-default">
                      {display(row.values.result === null ? row.values.status : row.values.result)}
                    </span>
                    {row.values.interpretation && (
                      <span className="block text-[11px] text-fg-muted">{display(row.values.interpretation)}</span>
                    )}
                  </button>
                ))}
            </div>
          )}
          <div className={'relative flex min-h-0 flex-1 gap-3 ' + (selected ? 'yj-has-inspector' : '')}>
            <div className="flex min-w-0 flex-1 flex-col overflow-hidden rounded-lg border border-border-default bg-canvas-default">
              <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-border-default px-3 py-2">
                <input
                  aria-label={label('search')}
                  placeholder={label('search')}
                  type="search"
                  value={query}
                  onChange={event => {
                    setQuery(event.target.value);
                    resetPage();
                  }}
                  className="min-w-0 rounded-md border border-border-default bg-canvas-default px-2.5 py-1.5 text-sm"
                />
                {!isParquetBacked &&
                  config.filters.map(key => {
                    const options = [
                      ...new Map(
                        rows.flatMap(row => {
                          const value = oncologyColumnValue(row, key);
                          return value == null ? [] : [[String(value), display(value)] as const];
                        }),
                      ).entries(),
                    ];
                    if (options.length === 0) return null;
                    return (
                      <select
                        key={key}
                        aria-label={label(key)}
                        value={filter?.key === key ? filter.value : ''}
                        onChange={event => {
                          setFilter(event.target.value ? { key, value: event.target.value } : null);
                          resetPage();
                        }}
                        className="rounded-md border border-border-default bg-canvas-default px-2 py-1.5 text-sm"
                      >
                        <option value="">{label(key)}</option>
                        {options.map(([value, text]) => (
                          <option key={value} value={value}>
                            {text}
                          </option>
                        ))}
                      </select>
                    );
                  })}
                {'optionalColumns' in config && <TableViewControls columns={tableColumns} view={view} />}
                <span className="ml-auto text-xs tabular-nums text-fg-muted">
                  {label('count')} {effectiveTotal.toLocaleString(t.locale)}
                </span>
              </div>
              <div className="min-h-0 flex-1 overflow-auto">
                <table className="w-full border-collapse text-left text-sm">
                  <thead className="sticky top-0 bg-canvas-subtle text-xs text-fg-muted">
                    <tr>
                      {showReviewMarks && (
                        <>
                          <th scope="col" className="w-14 whitespace-nowrap px-2 py-2 text-center font-medium">
                            <FocusColumnHeader />
                          </th>
                          <th scope="col" className="w-14 whitespace-nowrap px-2 py-2 text-center font-medium">
                            <PinColumnHeader />
                          </th>
                        </>
                      )}
                      {columns.map(key => (
                        <th
                          scope="col"
                          key={key}
                          className="whitespace-nowrap px-3 py-2 font-medium"
                          aria-sort={sort?.key === key ? (sort.direction === 1 ? 'ascending' : 'descending') : undefined}
                        >
                          <button
                            type="button"
                            onClick={() => {
                              setSort({ key, direction: sort?.key === key && sort.direction === 1 ? -1 : 1 });
                              resetPage();
                            }}
                          >
                            {label(key)} {sort?.key === key && (sort.direction === 1 ? '↑' : '↓')}
                          </button>
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {pageRows.map(row => (
                      <tr
                        key={row.id}
                        onClick={event => {
                          if (event.target instanceof Element && !event.target.closest('button, a, input, select'))
                            setSelection(row.id);
                        }}
                        className={
                          'cursor-pointer border-t border-border-default ' +
                          (selected?.id === row.id ? 'bg-accent-subtle' : 'hover:bg-canvas-subtle')
                        }
                      >
                        {showReviewMarks && (
                          <>
                            <td className="px-2 py-1 text-center">
                              <FocusCheckbox
                                checked={row.focused === true}
                                disabled={!canManage || !permissions?.canFocus || savingRows.has(row.id)}
                                onChange={value => void setMark(row.id, 'focused', value)}
                              />
                            </td>
                            <td className="px-2 py-1 text-center">
                              <PinCheckbox
                                checked={row.pinned === true}
                                disabled={!canManage || !permissions?.canReview || savingRows.has(row.id)}
                                onChange={value => void setMark(row.id, 'pinned', value)}
                              />
                            </td>
                          </>
                        )}
                        {columns.map((key, index) => {
                          const value = oncologyColumnValue(row, key);
                          const text = display(value);
                          if (index === 0)
                            return (
                              <th scope="row" key={key} className={cellPadding + ' font-medium'}>
                                <button
                                  type="button"
                                  aria-expanded={selected?.id === row.id}
                                  onClick={() => setSelection(row.id)}
                                  className="inline-flex items-center gap-1 whitespace-nowrap text-left text-accent-fg hover:underline"
                                >
                                  {text}
                                  <ChevronRight size={13} aria-hidden="true" />
                                </button>
                              </th>
                            );
                          const links = key === 'related' ? linked(row) : [];
                          const recipId =
                            key === 'isReciprocal' && row.details?.isReciprocalFlag === 'true'
                              ? String(row.details?.reciprocalEventId ?? '')
                              : '';
                          const isBadgeCol = ['status', 'review', 'qc', 'event', 'svClass', 'frame', 'filter'].includes(key);
                          const filterHint =
                            (key === 'filter' || key === 'qc') && typeof value === 'string' && value !== 'PASS'
                              ? splitFilterTags(value)
                                  .map(tag => `${tag}: ${describeFilterTag(tag)}`)
                                  .join(' · ')
                              : undefined;
                          return (
                            <td key={key} className={cellPadding + ' whitespace-nowrap tabular-nums'}>
                              {links.length ? (
                                <button
                                  type="button"
                                  className="text-accent-fg hover:underline"
                                  onClick={() => openRelated(links[0])}
                                >
                                  {display(links[0].label)}
                                </button>
                              ) : recipId ? (
                                <button
                                  type="button"
                                  onClick={() => handleJumpReciprocal(recipId)}
                                  className="rounded bg-accent-subtle px-1.5 py-0.5 text-xs font-medium text-accent-fg hover:underline"
                                  title={t('oncologyResults.jumpReciprocal')}
                                >
                                  {text}
                                </button>
                              ) : isBadgeCol && value ? (
                                <span
                                  title={filterHint}
                                  className={'rounded px-1.5 py-0.5 text-xs ' + valueTone(key, value)}
                                >
                                  {text}
                                </span>
                              ) : (
                                text
                              )}
                            </td>
                          );
                        })}
                      </tr>
                    ))}
                  </tbody>
                </table>
                {pageRows.length === 0 && (
                  <p role="status" className="p-6 text-center text-sm text-fg-muted">
                    {label(unfilteredCount ? 'noMatches' : 'noRows')}
                  </p>
                )}
              </div>
              {lastPage > 0 && (
                <div className="flex shrink-0 items-center justify-end gap-3 border-t border-border-default px-3 py-2 text-xs">
                  <button
                    type="button"
                    disabled={current === 0}
                    onClick={() => setPage(current - 1)}
                    className="disabled:opacity-40"
                  >
                    {label('previous')}
                  </button>
                  <span className="tabular-nums">
                    {current + 1} / {lastPage + 1}
                  </span>
                  <button
                    type="button"
                    disabled={current === lastPage}
                    onClick={() => setPage(current + 1)}
                    className="disabled:opacity-40"
                  >
                    {label('next')}
                  </button>
                </div>
              )}
            </div>
            {selected && (
              <OncologyResultInspector
                key={selected.id}
                taskId={taskId}
                tab={tab}
                row={selected}
                referenceGenome={referenceGenome}
                related={linked(selected)}
                onNavigate={openRelated}
                onJumpReciprocal={tab === 'fusion' ? handleJumpReciprocal : undefined}
                onClose={close}
                historyRevision={historyRevision}
              />
            )}
          </div>
        </>
      )}
    </section>
  );
}
