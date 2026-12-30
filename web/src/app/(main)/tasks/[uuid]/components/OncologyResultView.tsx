'use client';

import { useEffect, useMemo, useRef, useState } from 'react';
import { cnvInterval } from '../utils/somatic-cnv';
import { IGVViewer, PositionLink } from './IGVViewer';
import type { SomaticWhereNode } from '@/lib/somatic-filters/types';
import { BarChart3, ChevronRight } from 'lucide-react';
import { TableViewControls, useTableView } from '@/components/shared/TableViewControls';
import { useBusinessPermissions } from '@/components/providers/BusinessPermissionProvider';
import { useText } from '@/i18n/useText';
import { focusVariant, getOncologyResultTable, pinVariant, queryOncologyParquetTable } from '../result-api';
import { retainBrowserTable } from '@/lib/parquet-browser';
import {
  formatFusionVaf,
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
import type { ResultTarget } from '@/lib/parquet-browser-sql';
import { useResultNavigation } from './ResultNavigation';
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
  cnvReference?: ResultContext['cnvReference'];
  somaticMode?: SomaticAnalysisMode;
  parquetTables?: string[];
  activeRow: string | null;
  clearActiveRow?: () => void;
  tabs: TabConfig[];
  permissions?: ResultContext['permissions'];
  onNavigate: (tab: OncologyTab, rowId?: string, locus?: SNVResultLocus) => void;
};

function matchesTarget(row: OncologyResultRow, target: ResultTarget) {
  return 'rowId' in target ? row.id === target.rowId
    : row.details?.eventId === target.eventId || row.id === target.eventId;
}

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
  cnvReference = 'unknown',
  somaticMode = 'pair',
  parquetTables,
  activeRow,
  clearActiveRow,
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

  const [fallback, setFallback] = useState(false);
  const isParquetBacked = !fallback && oncologyParquetTables.has(tab) && Boolean(parquetTables?.includes(tab));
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

  const [igv, setIgv] = useState<(Breakpoint & { partner?: Breakpoint }) | null>(null);
  const compiledWhere = useMemo<SomaticWhereNode | undefined>(() => {
    const filter = somaticFilter ? compileSomaticFilter(somaticFilter) : undefined;
    if (tab !== 'fusion') return filter;
    // Scope the table before paging, even for unfiltered and marked rows.
    const scope: SomaticWhereNode = { kind: 'or', children: [
      { kind: 'is_null', column: 'Event_Type' },
      { kind: 'not', child: { kind: 'in', column: 'Event_Type', values: ['Deletion', 'Duplication', 'DELETION', 'DUPLICATION', 'deletion', 'duplication'] } },
    ] };
    return filter ? { kind: 'and', children: [scope, filter] } : scope;
  }, [somaticFilter, tab]);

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
  const [selection, setSelection] = useState<string>();
  const [open, setOpen] = useState(false);
  const [plotOpen, setPlotOpen] = useState(false);
  const cnv = tab === 'cnv-gene' || tab === 'cnv-exon' || tab === 'cnv-chrom';
  const [loadedPage, setLoadedPage] = useState(0);
  const [missing, setMissing] = useState(false);
  const target = useRef<ResultTarget | null>(null);
  const pendingIndex = useRef<number | null>(null);
  useEffect(() => {
    target.current = activeRow ? { rowId: activeRow } : null;
    setMissing(false);
  }, [activeRow]);
  const pageSize = 50;

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(query), 200);
    return () => window.clearTimeout(timer);
  }, [query]);

  const remoteQuery = useMemo(() => isParquetBacked ? {
    page, pageSize,
    search: debouncedQuery.trim() || undefined,
    sortKey: sort?.key,
    sortDirection: sort ? (sort.direction === 1 ? 'asc' as const : 'desc' as const) : undefined,
    whereExpr: compiledWhere,
  } : null, [isParquetBacked, page, debouncedQuery, sort, compiledWhere]);
  const remoteRow = isParquetBacked ? activeRow : null;

  function select(row: OncologyResultRow) {
    target.current = null;
    pendingIndex.current = null;
    setMissing(false);
    if (cnv && !cnvInterval(row)) setPlotOpen(false);
    setSelection(row.id);
    setOpen(true);
  }

  useEffect(() => {
    if (state !== 'ready') return;
    const controller = new AbortController();
    const { signal } = controller;
    setFailed(false);
    setErrorDetail(null);
    setLoading(true);
    async function load() {
      try {
        const locate = target.current;
        const table = remoteQuery
          ? await queryOncologyParquetTable(
              taskId, tab as 'cnv-gene' | 'cnv-exon' | 'cnv-chrom' | 'fusion',
              { ...remoteQuery, locate: locate ?? undefined }, signal,
            )
          : await getOncologyResultTable(taskId, tab, signal);
        if (signal.aborted) return;
        setResult(tab === 'fusion' && !remoteQuery
          ? table.rows.filter(row => !/^(deletion|duplication)$/i.test(String(oncologyColumnValue(row, 'eventType'))))
          : table.rows);
        setTotalCount(table.total ?? table.rows.length);
        setUnfilteredCount(table.unfilteredTotal ?? table.rows.length);
        if (remoteQuery) {
          const resolved = table.offset == null ? remoteQuery.page : Math.floor(table.offset / pageSize);
          setLoadedPage(resolved);
          setPage(resolved);
          if (locate && locate === target.current) {
            const found = table.rows.find(row => matchesTarget(row, locate));
            target.current = null;
            if (found) select(found);
            else setMissing(true);
          } else if (pendingIndex.current !== null) {
            const found = table.rows[pendingIndex.current - resolved * pageSize];
            pendingIndex.current = null;
            if (found) select(found);
          }
        }
      } catch (err) {
        if (signal.aborted) return;
        if (remoteQuery) {
          console.error('[OncologyResultView] Browser Parquet query failed for', tab, err);
          setFallback(true);
          return;
        }
        pendingIndex.current = null;
        setErrorDetail(err instanceof Error ? err.message : String(err));
        setFailed(true);
      } finally {
        if (!signal.aborted) setLoading(false);
      }
    }
    void load();
    return () => controller.abort();
  }, [state, taskId, tab, retry, remoteQuery, remoteRow]);

  const label = (key: string) => t('oncologyResults.' + key);
  const display = (value: OncologyValue | undefined) => {
    if (value == null || value === '') return '—';
    if (typeof value === 'boolean') return t(value ? 'kinship.yes' : 'kinship.no');
    if (typeof value === 'bigint') return Number(value).toLocaleString(t.locale);
    if (typeof value === 'number') return value.toLocaleString(t.locale, { maximumFractionDigits: 6 });
    if (typeof value !== 'string') return String(value);
    return value.startsWith('oncologyResults.') ? t(value) : value;
  };
  const cellText = (row: OncologyResultRow, key: string) => {
    const value = oncologyColumnValue(row, key);
    return tab === 'fusion' && key === 'af' ? formatFusionVaf(value) : display(value);
  };
  const tableColumns = [...config.columns, ...optionalColumns].map(id => ({
    id,
    header: label(id),
    accessor: (row: OncologyResultRow) => cellText(row, id),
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
  const current = Math.min(isParquetBacked ? loadedPage : page, lastPage);
  const pageRows = isParquetBacked ? rows : matches.slice(current * pageSize, (current + 1) * pageSize);
  const highlighted = pageRows.find(row => row.id === selection);
  const selected = open ? highlighted : undefined;

  useEffect(() => {
    if (isParquetBacked || !result || !target.current) return;
    const locate = target.current;
    target.current = null;
    const index = matches.findIndex(row => matchesTarget(row, locate));
    if (index < 0) setMissing(true);
    else {
      setPage(Math.floor(index / pageSize));
      select(matches[index]);
    }
  }, [isParquetBacked, result, matches, activeRow]);

  useEffect(() => {
    if (selection && !highlighted && !loading) {
      setSelection(undefined);
      setPlotOpen(false);
      setOpen(false);
    }
  }, [selection, highlighted, loading]);
  const title = label(config.label);
  const linked = (row: OncologyResultRow) => row.related?.filter(link => tabs.some(item => item.id === link.tab)) ?? [];
  const openRelated = (link: NonNullable<OncologyResultRow['related']>[number]) =>
    onNavigate(link.tab, link.id, link.tab === 'snv-indel' ? link.locus : undefined);
  const resetPage = () => {
    pendingIndex.current = null;
    setMissing(false);
    setPage(0);
  };
  const close = () => {
    target.current = null;
    pendingIndex.current = null;
    setOpen(false);
    setPlotOpen(false);
    setMissing(false);
    if (activeRow) {
      if (clearActiveRow) clearActiveRow();
      else onNavigate(tab);
    }
  };

  function locateRow(locate: ResultTarget) {
    const index = matches.findIndex(row => matchesTarget(row, locate));
    if (index >= 0) {
      if (!isParquetBacked) setPage(Math.floor(index / pageSize));
      select(matches[index]);
    } else if (isParquetBacked) {
      target.current = locate;
      setRetry(value => value + 1);
    } else setMissing(true);
  }
  const handleJumpReciprocal = (eventId: string) => locateRow({ eventId });

  const grid = useResultNavigation({
    rows: pageRows,
    offset: current * pageSize,
    total: effectiveTotal,
    selectedId: selection,
    open,
    busy: loading,
    select,
    close,
    goToIndex(index) {
      if (isParquetBacked) pendingIndex.current = index;
      else select(matches[index]);
      setPage(Math.floor(index / pageSize));
    },
  });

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
      {igv && <IGVViewer taskId={taskId} {...igv} showSoftClips isOpen onClose={() => setIgv(null)} />}
      <header className="flex shrink-0 flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="text-base font-semibold text-fg-default">{title}</h2>
          {tab === 'fusion' && <p className="text-xs text-fg-muted">{t('oncologyResults.fusionExonHint')}</p>}
          {tab === 'neoantigen' && <p className="text-xs text-fg-muted">{label('prediction')}</p>}
        </div>
        {state === 'ready' && pageRows.length > 0 && (
          <CopyTableButton
            rows={[columns.map(label), ...pageRows.map(row => columns.map(key => cellText(row, key)))]}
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

      {missing && !selected && <p role="status" className="text-sm text-fg-muted">{t('resultNavigation.missing')}</p>}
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
              setFallback(false);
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
                    onClick={() => locateRow({ rowId: row.id })}
                    className={`rounded-lg border border-border-default bg-canvas-default px-3 py-2 text-left hover:bg-canvas-subtle ${row.id === 'MSI' ? 'col-span-2' : ''}`}
                  >
                    <span className="block text-xs text-fg-muted">{display(row.values.metric)}</span>
                    <span className="font-semibold text-fg-default">
                      {display(row.id !== 'MSI' && row.values.result === null ? row.values.status : row.values.result)}
                    </span>
                    {row.id === 'MSI' && (
                      <span className="ml-2 text-sm font-medium">{display(row.values.interpretation)}</span>
                    )}
                    {row.id === 'MSI' && row.details && (
                      <span className="mt-1 flex flex-wrap gap-x-3 text-xs text-fg-muted">
                        <span>{label('unstableSites')} / {label('analyzableSites')} {display(row.details.unstableSites ?? row.details.variantCount)} / {display(row.details.analyzableSites)}</span>
                        <span>{label('threshold')} {display(row.details.threshold)}</span>
                        <span>{label('usedBaseline')} {display(row.details.usedBaseline)}</span>
                      </span>
                    )}
                    {row.id !== 'MSI' && row.values.interpretation && (
                      <span className="block text-[11px] text-fg-muted">{display(row.values.interpretation)}</span>
                    )}
                  </button>
                ))}
            </div>
          )}
          <div ref={grid.root} onKeyDown={grid.onKeyDown} className={'relative flex min-h-0 flex-1 gap-3 ' + (selected ? 'yj-has-inspector' : '')}>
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
              <div className="variant-results-table min-h-0 flex-1 overflow-auto">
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
                          {tab === 'fusion' && /^(region|expectedExon)[53]$/.test(key)
                            ? <span title={t('oncologyResults.fusionExonHint')}>{label(key)}</span>
                            : <button
                            type="button"
                            onClick={() => {
                              setSort({ key, direction: sort?.key === key && sort.direction === 1 ? -1 : 1 });
                              resetPage();
                            }}
                          >
                            {label(key)} {sort?.key === key && (sort.direction === 1 ? '↑' : '↓')}
                          </button>}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {pageRows.map(row => (
                      <tr
                        key={row.id}
                        data-row-id={row.id}
                        aria-selected={selection === row.id}
                        onClick={event => {
                          if (event.target instanceof Element && !event.target.closest('button, a, input, select'))
                            select(row);
                        }}
                        className={
                          'cursor-pointer border-t border-border-default ' +
                          (selection === row.id ? 'bg-accent-subtle' : 'hover:bg-canvas-subtle')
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
                          const text = cellText(row, key);
                          if (tab === 'fusion' && (key === 'breakpoint5' || key === 'breakpoint3')) {
                            const point = breakpoint(text);
                            if (point) {
                              const other = breakpoint(oncologyColumnValue(row, key === 'breakpoint5' ? 'breakpoint3' : 'breakpoint5'));
                              return <td key={key} className={cellPadding + ' whitespace-nowrap tabular-nums'}>
                                <PositionLink {...point} onClick={() => setIgv(key === 'breakpoint3' && other
                                  ? { ...other, partner: point } : { ...point, partner: other })} />
                              </td>;
                            }
                          }
                          if (index === 0)
                            return (
                              <th scope="row" key={key} className={cellPadding + ' whitespace-nowrap font-medium'}>
                                <button
                                  type="button"
                                  aria-expanded={selected?.id === row.id}
                                  onClick={() => select(row)}
                                  className="inline-flex items-center gap-1 whitespace-nowrap text-left text-accent-fg hover:underline"
                                >
                                  {text}
                                  <ChevronRight size={13} aria-hidden="true" />
                                </button>
                                {cnv && cnvInterval(row) && <button type="button"
                                  className="ml-1 inline-flex rounded p-1 align-middle text-fg-muted hover:bg-canvas-inset hover:text-accent-fg"
                                  title={t('cnvPlot.expand')} aria-label={t('cnvPlot.title') + ' · ' + text}
                                  onClick={() => { select(row); setPlotOpen(true); }}>
                                  <BarChart3 size={15} />
                                </button>}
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
                parquetTables={isParquetBacked ? parquetTables : undefined}
                plotOpen={plotOpen}
                onPlotChange={setPlotOpen}
                navigation={grid.navigation}
                missingTarget={missing}
                taskId={taskId}
                tab={tab}
                row={selected}
                referenceGenome={referenceGenome}
                related={linked(selected)}
                onNavigate={openRelated}
                onJumpReciprocal={tab === 'fusion' ? handleJumpReciprocal : undefined}
                onClose={grid.returnToRow}
                historyRevision={historyRevision}
              />
            )}
          </div>
        </>
      )}
      {cnv && somaticMode === 'tumor_only' && state === 'ready' && (
        <p className="shrink-0 pt-2 text-xs text-fg-muted">{t('cnvPlot.' + cnvReference)}</p>
      )}
    </section>
  );
}

type Breakpoint = { chromosome: string; position: number };

function breakpoint(value: OncologyValue | undefined): Breakpoint | undefined {
  const match = /^([^:\s]+):([1-9]\d*)$/.exec(String(value));
  if (!match || !Number.isSafeInteger(Number(match[2]))) return undefined;
  return { chromosome: match[1], position: Number(match[2]) };
}
