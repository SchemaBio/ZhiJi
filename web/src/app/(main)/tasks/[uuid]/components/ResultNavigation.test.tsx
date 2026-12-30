import { InterpretationReadOnlyContext } from './InterpretationLock';
import { ChemotherapyResultView } from './ChemotherapyResultView';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { SNVIndelTab } from './SNVIndelTab';
import { OncologyResultView } from './OncologyResultView';
import { focusVariant, pinVariant, getSNVIndels, getOncologyResultTable, queryOncologyParquetTable } from '../result-api';
import { DEFAULT_FILTER_STATE, type SNVIndel } from '../types';
import { pageOncologyVariants } from '../oncology-variant-page';

vi.mock('../result-api', async original => ({
  ...await original<typeof import('../result-api')>(),
  getSNVIndels: vi.fn(),
  focusVariant: vi.fn(), pinVariant: vi.fn(),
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

it('hides deletions and duplications and links both fusion breakpoints', async () => {
  vi.mocked(getOncologyResultTable).mockResolvedValueOnce({ rows: ['Deletion', 'Duplication', 'Inversion'].map((eventType, i) => ({
    id: String(i), details: { role5: '5p', role3: '3p', transcript5: 'NM_001198679.3', transcript3: 'NM_001754.5', intron5: '2/11', exon3: '6/9' },
    values: { eventType, af: 0.9149, fusionName: 'pair-' + i, breakpoint5: '8:93029591', breakpoint3: '21:36231770' },
  })) });
  render(<OncologyResultView {...props} tab="fusion" activeRow={null} />);
  await screen.findByRole('button', { name: 'pair-2' });
  expect(screen.getByText('91.49%')).toBeVisible();
  for (const text of ['NM_001198679.3','Intron 2/11','≈ 2/12','NM_001754.5','Exon 6/9','6/9']) {
    expect(screen.getByText(text)).toBeVisible();
  }
  expect(screen.queryByText(/pair-[01]/)).toBeNull();
  for (const name of ['8:93029591', '21:36231770']) {
    expect(screen.getByRole('button', { name })).toBeEnabled();
  }
});

it('shows hotspot FILTER and tumor support in the list', async () => {
  vi.mocked(getOncologyResultTable).mockResolvedValueOnce({ rows: [{
    ...rows[0], variant: { ...rows[0].variant, filter: 'strand_bias', isHotspot: true, tumorAltAd: 22, tumorDp: 1871 },
  }] });
  render(<SNVIndelTab taskId="task" table="hotspot" />);
  const filter = await screen.findByText('strand_bias');
  expect(filter.closest('td')).not.toHaveTextContent('HotSpot');
  expect(filter.closest('td')?.nextElementSibling).toHaveTextContent('HotSpot');
  expect(screen.getByText('22').closest('td')?.nextElementSibling).toHaveTextContent('1871');
});

it('orders somatic reporting fields before evidence and retains the source allele', async () => {
  const variant = { ...rows[0].variant, ref: 'GGA', alt: 'G', position: 120, variantType: 'Deletion' as const };
  vi.mocked(getSNVIndels).mockResolvedValue({ data: [
    { ...variant, annotationValues: { Exon: '11/15' } },
    { ...rows[1].variant, intron: '9/14' },
  ], total: 2, page: 1, pageSize: 20 });
  render(<SNVIndelTab taskId="task" somatic somaticMode="tumor_only" />);
  await screen.findByText('11/15');
  const headers = screen.getAllByRole('columnheader').map(cell => cell.textContent?.trim());
  expect(screen.getAllByRole('link', { name: 'NM_001000' })[0]).toHaveAttribute('href', 'https://www.ncbi.nlm.nih.gov/nuccore/NM_001000');
  expect(headers.slice(2, 16)).toEqual(['Chr','Start','End','Ref','Alt','Gene','Type','Transcript','cHGVS','pHGVS','Tumor AF','Consequence','Affected Exon','Intron']);
  expect(screen.getByText('11/15').closest('td')?.nextElementSibling).toHaveTextContent('—');
  expect(screen.getByText('9/14').closest('td')?.previousElementSibling).toHaveTextContent('—');
  expect(headers).not.toContain('VCF POS');
  expect(headers).not.toContain('VCF Ref > Alt');
  expect(screen.getByText('11/15').closest('tr')?.textContent).toContain('121122GA-');
  fireEvent.click(screen.getByText('11/15'));
  const panel = await screen.findByRole('dialog');
  expect(panel).toHaveTextContent('VCF POS 1:120');
  expect(panel).toHaveTextContent('VCF Ref > Alt GGA>G');
});

it('links chemotherapy genes, rsIDs and assembly-specific positions without selecting a row', async () => {
  vi.mocked(getOncologyResultTable).mockResolvedValueOnce({ rows: [{
    id: 'sample-pgx', values: { gene: 'DPYD', locus: 'rs3918290' },
  }] });
  render(<ChemotherapyResultView {...props} activeRow={null} clearActiveRow={vi.fn()} referenceGenome="hg19" />);
  const snp = await screen.findByRole('link', { name: 'rs3918290' });
  expect(snp).toHaveAttribute('href', 'https://www.ncbi.nlm.nih.gov/snp/rs3918290');
  expect(screen.getAllByRole('link', {name:'DPYD'})[0].getAttribute('href')).toContain('www.ncbi.nlm.nih.gov/gene/');
  expect(screen.getByRole('button', {name:'1:97915614'})).toBeEnabled();
  expect(screen.queryByRole('dialog')).toBeNull();
});

it('shares review controls with the table, rolls back failed saves and copies the original VCF allele', async () => {
  const variant = { ...rows[0].variant, ref: 'GGA', alt: 'G', position: 120, variantType: 'Deletion' as const };
  vi.mocked(getSNVIndels).mockResolvedValue({ data: [variant], total: 1, page: 1, pageSize: 20 });
  vi.mocked(focusVariant).mockResolvedValueOnce({ focused: true });
  vi.mocked(pinVariant).mockRejectedValueOnce(new Error('offline'));
  const panel = (locked: boolean) => (
    <InterpretationReadOnlyContext.Provider value={locked}>
      <SNVIndelTab taskId="task" somatic somaticMode="tumor_only" linkedVariantId="row-0" referenceGenome="GRCh38" />
    </InterpretationReadOnlyContext.Provider>
  );
  const { rerender } = render(panel(false));
  const group = await screen.findByRole('group', {name:'变异复核'});
  const focus = within(group).getByText('关注');
  fireEvent.click(focus);
  expect(focusVariant).toHaveBeenCalledWith('task', 'snv-indel', 'row-0', true);
  await waitFor(() => expect(focus).toBeEnabled());
  expect(selected()?.querySelector('[data-result-mark="focus"]')).toHaveAttribute('aria-pressed','true');
  const pin = within(group).getByText('置顶');
  fireEvent.click(pin);
  await waitFor(() => expect(pin).toHaveAttribute('aria-pressed', 'false'));
  expect(pinVariant).toHaveBeenCalledWith('task', 'snv-indel', 'row-0', true);
  expect(focus).toHaveAttribute('aria-pressed', 'true');
  expect(within(group).getByRole('alert')).toBeVisible();
  vi.mocked(getSNVIndels).mockResolvedValue({ data: [{...variant, pinned:true}], total:1, page:1, pageSize:20 });
  fireEvent(window, new CustomEvent('zhiji:result-overlays-synced', {detail:{taskId:'task', table:'snv-indel'}}));
  await waitFor(() => expect(pin).toHaveAttribute('aria-pressed', 'true'));
  expect(focus).toHaveAttribute('aria-pressed', 'false');
  rerender(panel(true));
  expect(focus).toBeDisabled();
  expect(pin).toBeDisabled();
  expect(within(group).getByText(/IGV/)).toHaveAttribute('title', '1:120');
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal('navigator', Object.create(navigator, { clipboard: { value: {writeText} } }));
  try {
    fireEvent.click(within(group).getByText('复制位点'));
    expect(await within(group).findByText('已复制')).toBeVisible();
    expect(writeText).toHaveBeenCalledWith('GRCh38 1:120 GGA>G TEST0 NM_001000 c.1A>T p.(Lys1Arg)');
  } finally {
    vi.unstubAllGlobals();
  }
});
