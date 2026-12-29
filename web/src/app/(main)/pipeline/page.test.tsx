import * as React from 'react';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { createTextTranslator } from '@/i18n/text';
import PipelinePage from './page';
import { readResourcePages } from '@/lib/resource-pages';
import { listCNVBaselines } from '@/lib/cnv-baselines';
import { listAllBEDAssets } from '@/lib/data-assets';
const mode = vi.hoisted(() => ({ backend: 'octopus' }));
vi.mock('@/lib/runtime-config', () => ({ getRuntimeBackendFlavor: () => mode.backend }));
let translator = createTextTranslator('zh-CN');
vi.mock('@/i18n/useText', () => ({ useText: () => translator }));
beforeEach(() => { vi.clearAllMocks(); translator = createTextTranslator('zh-CN'); });

vi.mock('@/components/providers/AuthProvider', () => ({ useAuth: () => ({ user: { id: 'user' }, currentOrg: { id: 'org' } }) }));
vi.mock('@/lib/resource-pages', () => ({ readResourcePages: vi.fn() }));
vi.mock('@/lib/data-assets', () => ({ listAllBEDAssets: vi.fn(async () => []) }));
vi.mock('@/lib/cnv-baselines', () => ({ listCNVBaselines: vi.fn(async () => []) }));

it('renders the resource check without requesting BED assets or calibration jobs', async () => {
  vi.mocked(readResourcePages).mockResolvedValueOnce([{
    id: 'builtin-tumor-single-hg38', is_builtin: true, reference_genome: 'hg38', status: 'active',
    wdl_file: 'main_tumor_only.wdl', resource_available: false, resource_error: 'Missing schema_bundle',
  }]);
  render(<PipelinePage />);
  const row = (await screen.findByText('main_tumor_only.wdl')).closest('tr')!;
  expect(within(row).getByText('资源缺失')).toBeInTheDocument();
  expect(within(row).getByText('Missing schema_bundle')).toBeInTheDocument();
  expect(listAllBEDAssets).not.toHaveBeenCalled();
  expect(listCNVBaselines).not.toHaveBeenCalled();
});

it('retries failed reads and marks the eight catalog entries awaiting integration when absent', async () => {
  vi.mocked(readResourcePages).mockRejectedValueOnce(new Error('资源读取失败')).mockResolvedValueOnce([]);
  render(<PipelinePage />);
  expect(await screen.findByRole('alert')).toHaveTextContent('资源读取失败');
  expect(screen.queryByText('暂无分析流程')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: '重试' }));
  expect(await screen.findAllByText('待接入')).toHaveLength(8);
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(readResourcePages).toHaveBeenCalledTimes(2);
});

it('uses registered workflows and localizes the oncology catalog and its search', async () => {
  vi.mocked(readResourcePages).mockResolvedValue([
    { id: 'builtin-vcf2anno-hg38', name: 'VCF SNP/InDel', is_builtin: true, reference_genome: 'hg38', status: 'active' },
    { id: 'builtin-wes-single-hg38', name: 'WES单样本分析（hg38）', is_builtin: true, reference_genome: 'hg38' },
  ]);
  const { rerender } = render(<PipelinePage />);
  await screen.findByText('配对样本分析 (hg38)');
  const registered = screen.getByText('VCF 注释流程 (hg38)').closest('tr')!;
  expect(within(registered).getByText('启用')).toBeInTheDocument();
  expect(screen.queryByText('builtin-wes-single-hg38')).not.toBeInTheDocument();
  translator = createTextTranslator('en');
  rerender(<PipelinePage />);
  await screen.findByText('RNA fusion analysis (hg38)');
  fireEvent.change(screen.getByPlaceholderText(translator('pipeline.searchPipelinesa96425')), { target: { value: 'RNA fusion' } });
  expect(screen.getByText('RNA fusion analysis (hg19)')).toBeInTheDocument();
  expect(screen.queryByText('Paired-sample analysis (hg38)')).not.toBeInTheDocument();
});

it.each(['octopus', 'cuttlefish'])('shows and copies the actual full pipeline ID in %s', async backend => {
  mode.backend = backend;
  const id = 'd3189181-2398-4a45-938a-437fa699790f';
  vi.mocked(readResourcePages).mockResolvedValue([{ id, name: 'Custom pipeline', reference_genome: 'hg38' }]);
  const writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: {writeText} });
  render(<PipelinePage />);
  const cell = await screen.findByText(id);
  expect(screen.getByRole('columnheader', {name: '流程 ID'})).toBeInTheDocument();
  await act(async () => { fireEvent.click(cell); });
  expect(writeText).toHaveBeenCalledWith(id);
  fireEvent.change(screen.getByPlaceholderText(translator('pipeline.searchPipelinesa96425')), {target: {value: id}});
  expect(screen.getByText('Custom pipeline')).toBeInTheDocument();
});
