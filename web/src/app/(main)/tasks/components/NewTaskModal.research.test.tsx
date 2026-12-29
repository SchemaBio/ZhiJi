import * as React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { NewTaskModal } from './NewTaskModal';
import { getRuntimeBackendFlavor } from '@/lib/runtime-config';
import { pipelinesApi } from '@/lib/task-resources';
import { listDataAssets, type DataAsset } from '@/lib/data-assets';
import { tasksApi } from '@/lib/tasks';

vi.mock('@/lib/data-assets', () => ({ listDataAssets: vi.fn() }));
vi.mock('@schema/ui-kit', async importOriginal => ({
  ...await importOriginal<typeof import('@schema/ui-kit')>(),
  Select: ({ options, value, onChange, placeholder, disabled }: {
    options: { value: string; label: string }[]; value: string; onChange: (value: string) => void;
    placeholder: string; disabled: boolean;
  }) => (
    <select value={value} aria-label={placeholder} disabled={disabled} onChange={event => onChange(event.target.value)}>
      <option value="">{placeholder}</option>
      {options.map(item => <option key={item.value} value={item.value}>{item.label}</option>)}
    </select>
  ),
}));

vi.mock('@/lib/runtime-config', () => ({ getRuntimeBackendFlavor: vi.fn(() => 'cuttlefish') }));
vi.mock('@/lib/task-resources', async importOriginal => ({...await importOriginal<typeof import('@/lib/task-resources')>(),
  samplesApi: { list: vi.fn(async () => [{ id: 'sample-1', internalId: 'research-001' }]) },
  pipelinesApi: { list: vi.fn(async () => [{ id: 'pipeline-1', name: 'Research pipeline', template: 'single' }]) },
  templatesApi: { list: vi.fn(async () => []) },
}));
vi.mock('@/lib/resource-pages',()=>({readResourcePage:vi.fn(async()=>({items:[{id:'sample-1',internal_id:'research-001'}],total:1}))}));
vi.mock('@/lib/billing', () => ({
  getBillingBalance: vi.fn(async () => null),
  getBillingConfig: vi.fn(async () => null),
  calculateEstimatedCredits: vi.fn(() => null),
}));
vi.mock('@/lib/tasks', () => ({ tasksApi: { estimate: vi.fn(async () => ({ estimated_minutes: 60 })) } }));

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(getRuntimeBackendFlavor).mockReturnValue('cuttlefish');
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
});

const bed: DataAsset = {
  id: 'target', file_name: 'target.bed', read_type: 'bed', reference_genome: 'GRCh37',
  status: 'completed', validation_status: 'valid', source: 'upload', provider: 'local',
  created_at: '', updated_at: '', file_size: 128,
};

it('requires a matching validated BED for local tumor estimation and submission', async () => {
  vi.mocked(getRuntimeBackendFlavor).mockReturnValue('octopus');
  vi.mocked(pipelinesApi.list).mockResolvedValueOnce([
    { id: 'preset', name: 'Panel', version: 'v1', template: 'tumor_single', referenceGenome: 'hg19' },
  ]);
  const page = { total: 3, page_size: 2, total_pages: 2 };
  vi.mocked(listDataAssets)
    .mockResolvedValueOnce({ ...page, page: 1, items: [
      { ...bed, id: 'other', file_name: 'other.bed', reference_genome: 'GRCh38' },
      { ...bed, id: 'unchecked', file_name: 'unchecked.bed', validation_status: 'pending' },
    ] })
    .mockResolvedValueOnce({ ...page, page: 2, items: [bed] });
  const submit = vi.fn();
  render(<NewTaskModal isOpen onClose={vi.fn()} onSubmit={submit} />);
  fireEvent.click(await screen.findByText('research-001', { exact: false }));
  const create = screen.getByRole('button', { name: '创建任务' });
  const picker = await screen.findByRole('combobox', { name: '选择 BED 文件' });
  expect(create).toBeDisabled();
  expect(tasksApi.estimate).not.toHaveBeenCalled();
  expect(listDataAssets).toHaveBeenLastCalledWith('', expect.objectContaining({
    readType: 'bed', referenceGenome: 'GRCh37', status: 'completed', page: 2,
  }));
  expect(screen.getByRole('option', { name: 'target.bed' })).toHaveValue('target');
  expect(screen.queryByRole('option', { name: /other.bed|unchecked.bed/ })).toBeNull();
  fireEvent.change(picker, { target: { value: 'target' } });
  await waitFor(() => expect(tasksApi.estimate).toHaveBeenCalledWith(expect.objectContaining({ bed_asset_id: 'target' })));
  fireEvent.click(create);
  await waitFor(() => expect(submit).toHaveBeenCalledWith(expect.objectContaining({ bed_asset_id: 'target' })));
});

it('guides paired users to upload a matching BED when no files are available', async () => {
  vi.mocked(getRuntimeBackendFlavor).mockReturnValue('octopus');
  vi.mocked(pipelinesApi.list).mockResolvedValueOnce([
    { id: 'paired', name: 'Pair', version: 'v1', baseType: 'tumor_paired', referenceGenome: 'hg38' },
  ]);
  vi.mocked(listDataAssets).mockResolvedValueOnce({ page: 1, page_size: 100, total: 0, total_pages: 0, items: [] });
  render(<NewTaskModal isOpen onClose={vi.fn()} onSubmit={vi.fn()} />);
  expect(await screen.findByRole('link', { name: /上传.*BED/ })).toHaveAttribute('href', '/pipeline/bed');
  expect(await screen.findByText('暂无 GRCh38 BED 文件')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: '创建任务' })).toBeDisabled();
});
afterEach(() => vi.unstubAllGlobals());

it('requires retention acknowledgment before creating a SaaS task and resets on reopen', async () => {
  const submit = vi.fn().mockResolvedValue(undefined);
  const props = { onClose: vi.fn(), onSubmit: submit };
  const { rerender } = render(<NewTaskModal isOpen {...props} />);
  fireEvent.click(await screen.findByText('research-001', { exact: false }));
  const create = screen.getByRole('button', { name: '创建任务' });
  await waitFor(() => expect(screen.queryByText('正在加载样本和流水线...')).not.toBeInTheDocument());
  expect(create).toBeDisabled();
  fireEvent.click(create);
  expect(submit).not.toHaveBeenCalled();
  const checkbox = screen.getByRole('checkbox', { name: '我已阅读并了解上述保留期限。' });
  expect(checkbox).not.toBeChecked();
  fireEvent.click(checkbox);
  await waitFor(() => expect(create).toBeEnabled());
  fireEvent.click(create);
  await waitFor(() => expect(submit).toHaveBeenCalledWith(expect.objectContaining({ sampleId: 'sample-1' })));
  rerender(<NewTaskModal isOpen={false} {...props} />);
  rerender(<NewTaskModal isOpen {...props} />);
  expect(screen.getByRole('checkbox')).not.toBeChecked();
});

it('keeps self-hosted task creation available without the SaaS acknowledgment', async () => {
  vi.mocked(getRuntimeBackendFlavor).mockReturnValue('octopus');
  render(<NewTaskModal isOpen onClose={vi.fn()} onSubmit={vi.fn()} />);
  fireEvent.click(await screen.findByText('research-001', { exact: false }));
  expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
  await waitFor(() => expect(screen.getByRole('button', { name: '创建任务' })).toBeEnabled());
});
