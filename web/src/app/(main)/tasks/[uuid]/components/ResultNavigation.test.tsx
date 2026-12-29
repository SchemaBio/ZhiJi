import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { SNVIndelTab } from './SNVIndelTab';
import { OncologyResultView } from './OncologyResultView';
import { getOncologyResultTable, queryOncologyParquetTable } from '../result-api';
import { DEFAULT_FILTER_STATE, type SNVIndel } from '../types';
import { pageOncologyVariants } from '../oncology-variant-page';

vi.mock('../result-api', async original => ({
  ...await original<typeof import('../result-api')>(),
  getOncologyResultTable: vi.fn(),
  queryOncologyParquetTable: vi.fn(),
  getGeneLists: vi.fn().mockResolvedValue([]),
  getResultRowAdjustmentHistory: vi.fn().mockResolvedValue([]),
}));
vi.mock('@/lib/parquet-browser', () => ({ retainBrowserTable: () => () => {} }));
vi.mock('@/hooks/useMediaQuery', () => ({ useMediaQuery: () => false }));

const rows = Array.from({ length: 52 }, (_, i) => ({
  id: 'row-' + i,
  values: { metric: 'metric-' + i, fusionName: 'fusion-' + i },
  variant: {
    id: 'row-' + i, gene: 'TEST' + i, chromosome: '1', position: i + 1,
    ref: 'A', alt: 'T', zygosity: 'Heterozygous', variantType: 'SNV', transcript: 'NM_001000',
    hgvsc: 'c.1A>T', hgvsp: 'p.(Lys1Arg)', consequence: 'missense_variant', depth: 10, alleleFrequency: 0.5,
    pinned: false, focused: false, reviewed: false, acmgCriteria: [], annotationValues: {},
  } satisfies SNVIndel,
}));
const props = { taskId: 'task', tabs: [], summary: { state: 'ready' as const }, onNavigate: vi.fn() };
const selected = () => document.querySelector('tr[aria-selected="true"]');
const next = () => screen.getByRole('button', { name: '下一条结果' });
const previous = () => screen.getByRole('button', { name: '上一条结果' });

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(getOncologyResultTable).mockResolvedValue({ rows });
});

it('locates a linked variant after applying the current sort and filters', () => {
  const state = { ...DEFAULT_FILTER_STATE, pageSize: 5, sortColumn: 'position', sortDirection: 'desc' as const };
  const page = pageOncologyVariants({ rows }, state, undefined, 'row-40');
  expect(page.page).toBe(3);
  expect(page.data[1].id).toBe('row-40');
  const filtered = pageOncologyVariants({ rows }, state, ['TEST1'], 'row-40');
  expect(filtered.page).toBe(1);
  expect(filtered.data.map(row => row.id)).toEqual(['row-1']);
});

it('steps across both page boundaries and returns focus to the last inspected variant', async () => {
  render(<SNVIndelTab taskId="task" table="hotspot" linkedVariantId="row-39" />);
  await screen.findByText('第 40 / 52 条');
  expect(selected()).toHaveAttribute('data-row-id', 'row-39');
  fireEvent.click(next());
  await screen.findByText('第 41 / 52 条');
  expect(selected()).toHaveAttribute('data-row-id', 'row-40');
  fireEvent.click(previous());
  await screen.findByText('第 40 / 52 条');
  fireEvent.click(screen.getByRole('button', { name: '定位选中行' }));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(selected()).toHaveFocus();
  expect(selected()).toHaveAttribute('data-row-id', 'row-39');
  fireEvent.keyDown(selected()!, { key: 'ArrowUp' });
  expect(document.activeElement).toHaveAttribute('data-row-id', 'row-38');
  fireEvent.keyDown(document.activeElement!, { key: 'Enter' });
  await screen.findByText('第 39 / 52 条');
  fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
  expect(selected()).toHaveFocus();
});

it('keeps a local table on the selected page after close and clears stale selection on search', async () => {
  const clear = vi.fn();
  render(<OncologyResultView {...props} tab="biomarkers" activeRow="row-50" clearActiveRow={clear} />);
  await screen.findByText('第 51 / 52 条');
  fireEvent.click(previous());
  expect(selected()).toHaveAttribute('data-row-id', 'row-49');
  fireEvent.click(next());
  fireEvent.click(next());
  expect(next()).toHaveAttribute('aria-disabled', 'true');
  fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
  expect(clear).toHaveBeenCalledOnce();
  expect(selected()).toHaveAttribute('data-row-id', 'row-51');
  expect(selected()).toHaveFocus();
  fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'metric-10' } });
  expect(selected()).toBeNull();
  expect(screen.getByText('metric-10')).toBeVisible();
  expect(getOncologyResultTable).toHaveBeenCalledOnce();
});

it('uses the returned Parquet offset for a deep link, then steps back to the previous page', async () => {
  vi.mocked(queryOncologyParquetTable).mockImplementation(async (_task, _tab, opts) => {
    const offset = opts.locate ? 50 : opts.page * opts.pageSize;
    return { rows: rows.slice(offset, offset + opts.pageSize), total: rows.length, offset };
  });
  render(<OncologyResultView {...props} tab="fusion" parquetTables={['fusion']} activeRow="row-50" />);
  await screen.findByText('第 51 / 52 条');
  expect(selected()).toHaveAttribute('data-row-id', 'row-50');
  fireEvent.click(previous());
  await waitFor(() => expect(selected()).toHaveAttribute('data-row-id', 'row-49'));
  expect(screen.getByText('第 50 / 52 条')).toBeVisible();
});

it('reports a missing link without opening a different record', async () => {
  render(<OncologyResultView {...props} tab="biomarkers" activeRow="absent" />);
  await screen.findByText(/当前结果中找不到目标记录/);
  expect(selected()).toBeNull();
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

it('finds the reciprocal fusion by its event ID across pages without rewriting the search', async () => {
  vi.mocked(getOncologyResultTable).mockResolvedValue({ rows: rows.map((row, index) => ({
    ...row,
    values: { ...row.values, isReciprocal: index === 0 ? 'Yes (other)' : null },
    details: { eventId: index === 51 ? 'other' : row.id,
      isReciprocalFlag: index === 0 ? 'true' : 'false', reciprocalEventId: index === 0 ? 'other' : null },
  })) });
  render(<OncologyResultView {...props} tab="fusion" activeRow={null} />);
  fireEvent.click(await screen.findByText('Yes (other)'));
  expect(selected()).toHaveAttribute('data-row-id', 'row-51');
  expect(screen.getByRole('searchbox')).toHaveValue('');
  expect(screen.getByText('第 52 / 52 条')).toBeVisible();
});

it('shows the MSI score, interpretation, site counts and threshold together', async () => {
  vi.mocked(getOncologyResultTable).mockResolvedValueOnce({ rows: [{
    id: 'MSI', values: { metric: 'MSI', result: '6.35%', interpretation: 'MSS' },
    details: { unstableSites: 31, analyzableSites: 488, threshold: '≥20% MSI-H', usedBaseline: false },
  }] });
  render(<OncologyResultView {...props} tab="biomarkers" activeRow={null} />);
  expect(await screen.findByRole('button', { name: /6.35%.*MSS.*31 \/ 488.*≥20% MSI-H.*否/ })).toBeInTheDocument();
});

it('shows hotspot FILTER and tumor support in the list', async () => {
  vi.mocked(getOncologyResultTable).mockResolvedValueOnce({ rows: [{
    ...rows[0], variant: { ...rows[0].variant, filter: 'strand_bias', tumorAltAd: 22, tumorDp: 1871 },
  }] });
  render(<SNVIndelTab taskId="task" table="hotspot" />);
  expect(await screen.findByText('strand_bias')).toBeInTheDocument();
  expect(screen.getByText('22/1871')).toBeInTheDocument();
});
