import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { queryBrowserParquet, type BrowserPage } from '@/lib/parquet-browser';
import { api } from '@/lib/api';
import { getOncologyResultTable, getSomaticCNVTrack, queryOncologyParquetTable } from '../result-api';
import { cnvExtent, cnvInterval, cnvSignal, measurement } from '../utils/somatic-cnv';
import { OncologyResultView } from './OncologyResultView';
import { loadCNR } from '../utils/cnv-signal';
vi.mock('../utils/cnv-signal', async importOriginal => ({
  ...await importOriginal<typeof import('../utils/cnv-signal')>(), loadCNR: vi.fn(),
}));
import { SomaticCNVPlot } from './SomaticCNVPlot';

vi.mock('@/lib/parquet-browser', () => ({ queryBrowserParquet: vi.fn(), retainBrowserTable: () => () => {} }));
vi.mock('@/lib/api', () => ({ api: { get: vi.fn() }, ApiError: class extends Error {} }));
vi.mock('@/hooks/useMediaQuery', () => ({ useMediaQuery: () => false }));
const query = vi.mocked(queryBrowserParquet);
const source = { attemptId: 'attempt', datasetVersion: 'version' };
const locus = { chromosome: 'chrX', start: 1000000, end: 1100000 };
const selected = {
  id: 'gene', cnvInterval: locus, values: { gene: 'ABC', logRatio: -0.8, copies: 1.15, event: 'NEUTRAL' },
  details: { expectedCn: 1, minorCopies: 0, transcript: 'NM_TEST', loh: 'LOH' },
};
const segment = {
  Chromosome: 'X', Start: 950000, End: 1050000, Length: 100000, Level: 'SEGMENT', Event: 'GAIN',
  Log2_Ratio: 0.2, CN_Exact: 2.3, Copies: 2, Expected_CN: 1, Minor_Copies: 0, Soft_Filter: 'low_probes',
};
const page = (items: BrowserPage['items'], total = items.length): BrowserPage => ({
  items, total, rowCount: total, columns: [], columnTypes: {}, fieldProfileVersion: 'parquet-fields-v2',
  offset: 0, limit: 200, version: source.datasetVersion, attemptId: source.attemptId,
});

beforeEach(() => { vi.resetAllMocks(); });

it('uses raw coordinates, exact CN and reported expected CN, preserving zero allele counts', async () => {
  query.mockResolvedValueOnce(page([{ id: 'x', annotationValues: segment }]));
  const table = await queryOncologyParquetTable('task', 'cnv-chrom', { page: 0, pageSize: 50 });
  const row = table.rows[0];
  expect(row.cnvSource).toEqual(source);
  expect(row.values.length).toBe(0.1);
  const point = cnvSignal(row, true)!;
  expect(point).toMatchObject({ start: 950000, end: 1050000, copies: 2, expectedCn: 1, minorCopies: 0 });
  expect(measurement(point, 'copies')).toBe(2.3);
  expect(measurement(point, 'logRatio')).toBe(0.2);
});

it('reads overlapping source segments across pages, retaining flagged calls and excluding arm summaries', async () => {
  query.mockResolvedValueOnce(page([{ id: 'seg', annotationValues: segment }], 2))
    .mockResolvedValueOnce(page([{ id: 'arm', annotationValues: { ...segment, Level: 'ARM' } }], 2));
  const points = await getSomaticCNVTrack('task', 'cnv-chrom', locus, source, '', '', new AbortController().signal);
  expect(points).toHaveLength(1);
  expect(points[0]).toMatchObject({ qc: 'low_probes', id: 'seg' });
  expect(query.mock.calls[1][2].offset).toBe(1);
  expect(query.mock.calls[0][2].whereExpr).toBeUndefined();
  expect(query.mock.calls[0][2].filters).toContainEqual({ column: 'Chromosome', operator: 'in', value: ['chrX', 'X'] });
});

it('limits exon comparisons to the same gene and transcript and rejects mismatched versions', async () => {
  query.mockResolvedValueOnce({ ...page([]), version: 'changed' });
  await expect(getSomaticCNVTrack('task', 'cnv-exon', locus, source, 'ABC', 'NM_TEST', new AbortController().signal)).rejects.toThrow();
  expect(query.mock.calls[0][2].filters).toEqual(expect.arrayContaining([
    { column: 'Gene', operator: 'equals', value: 'ABC' },
    { column: 'Transcript', operator: 'equals', value: 'NM_TEST' },
  ]));
});

it('filters invalid and unrelated intervals without creating measurements for missing fields', () => {
  const { visible } = cnvExtent(locus, 100000, [
    { chromosome: 'chrX', start: 6, end: 5 }, { ...locus, chromosome: '1' },
    { chromosome: 'X', start: 5, end: 900000 }, { ...locus, chromosome: 'X' },
  ]);
  expect(visible).toHaveLength(1);
  expect(measurement(visible[0], 'copies')).toBeNull();
  expect(cnvInterval({ id: 'old', values: { position: 'chrX:1,000,000–1,100,000' } })).toEqual(locus);
  expect(cnvInterval({ id: 'invalid', values: { position: 'chr1:33-12' } })).toBeUndefined();
});

it('maps raw JSON fallback columns without inventing neutral, PASS or a diploid baseline', async () => {
  vi.mocked(api.get).mockResolvedValueOnce({ rows: [{ id: 'fallback', values: { Chromosome: 'X', Start: 10, End: 40, Gene: 'ABC', CN_Exact: 0 } }] });
  const table = await getOncologyResultTable('task', 'cnv-exon');
  const point = cnvSignal(table.rows[0], false)!;
  expect(point).toMatchObject({ start: 10, end: 40, cnExact: 0, expectedCn: null, qc: undefined, event: undefined });
});

it('opens from the results grid, switches metrics and closes only the plot with Escape', async () => {
  vi.mocked(api.get).mockResolvedValueOnce({ rows: [{ ...selected, cnvSegments: [
    { ...locus, start: 910000, end: 950000, logRatio: -1, copies: 0, event: 'HOM_DEL' },
    { ...locus, start: 1500000, end: 1600000, logRatio: 0.5, copies: 3, event: 'GAIN' },
  ] }] });
  render(<OncologyResultView taskId="task" tab="cnv-gene" summary={{ state: 'ready' }} tabs={[]} activeRow={null} onNavigate={vi.fn()} />);
  fireEvent.click(await screen.findByRole('button', { name: 'CNV 信号图 · ABC' }));
  const dialog = screen.getByRole('dialog', { name: /CNV 信号图 · ABC/ });
  const plot = within(dialog);
  expect(plot.getByRole('img', { name: /Log₂/ })).toBeVisible();
  expect(plot.getByText(/1 个对照区间/)).toBeVisible();
  fireEvent.change(plot.getByLabelText('两侧范围'), { target: { value: '1000000' } });
  expect(plot.getByText(/2 个对照区间/)).toBeVisible();
  fireEvent.click(plot.getByRole('button', { name: 'CN' }));
  expect(plot.getByText('预期 CN 1', { selector: 'span.inline-flex' })).toBeVisible();
  expect(plot.getByText(/次要等位基因拷贝数 0/)).toBeVisible();
  fireEvent.keyDown(dialog, { key: 'Escape' });
  expect(dialog).not.toBeInTheDocument();
  expect(screen.getByRole('img', { name: /chrX · CN/ })).toBeVisible();
  expect(document.querySelector('tr[aria-selected="true"]')).toHaveAttribute('data-row-id', 'gene');
});

it('plots one point per covered exon in transcript order and switches back to segments', async () => {
  const bin = { chromosome: 'X', start: 1000100, end: 1000200, gene: 'ABC|NM_TEST|ENST|2|-', log2: 1, weight: 1 };
  vi.mocked(loadCNR).mockResolvedValueOnce([
    bin, { ...bin, start: 1000200, end: 1000300, log2: -1 },
    { ...bin, start: 1050000, end: 1050100, gene: 'ABC|NM_TEST|ENST|1|-' },
    { ...bin, gene: 'ABC|NM_OTHER|ENST|3|-' },
  ]);
  query.mockResolvedValueOnce(page([{ id: 'seg', annotationValues: segment }]));
  render(<SomaticCNVPlot taskId="task" tab="cnv-gene" parquetTables={['cnv-chrom', 'cnv-exon']}
    row={{ ...selected, cnvSource: source }} expanded onExpand={vi.fn()} />);
  const svg = await screen.findByRole('img', { name: /chrX · CN/ });
  expect([...svg.querySelectorAll('circle')].map(p => p.getAttribute('aria-label'))).toEqual(['Exon 1 · 4.000', 'Exon 2 · 2.000']);
  expect(screen.queryByLabelText('两侧范围')).toBeNull();
  fireEvent.change(screen.getByLabelText('对照数据'), { target: { value: 'cnv-chrom' } });
  expect(await screen.findByText('low_probes')).toBeVisible();
});

it('keeps the selected signal when the comparison fails and supports a retry', async () => {
  query.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(page([]));
  render(<SomaticCNVPlot taskId="task" tab="cnv-chrom" parquetTables={['cnv-chrom']}
    row={{ ...selected, cnvSource: source }} expanded={false} onExpand={vi.fn()} />);
  expect(await screen.findByText(/周边数据加载失败/)).toBeVisible();
  expect(screen.getByRole('img')).toBeVisible();
  fireEvent.click(screen.getByRole('button', { name: '重试' }));
  expect(await screen.findByText(/仅显示当前记录，暂无其他区间数据/)).toBeVisible();
});

it('shows the recorded reference only for tumor-only CNV results', async () => {
  vi.mocked(api.get).mockResolvedValue({ rows: [selected] });
  const props = {taskId: 'task', tab: 'cnv-gene', summary: { state: 'ready' }, activeRow: null, onNavigate: vi.fn()} as const;
  const view = render(<OncologyResultView {...props} tabs={[]} somaticMode="tumor_only" cnvReference="flat" />);
  expect(await screen.findByText(/Flat Reference/)).toBeVisible();
  view.rerender(<OncologyResultView {...props} tabs={[]} somaticMode="tumor_only" cnvReference="external" />);
  expect(screen.getByText(/预先构建的 CNVkit/)).toBeVisible();
  view.rerender(<OncologyResultView {...props} tabs={[]} somaticMode="pair" cnvReference="flat" />);
  expect(screen.queryByText(/Flat Reference/)).toBeNull();
});
