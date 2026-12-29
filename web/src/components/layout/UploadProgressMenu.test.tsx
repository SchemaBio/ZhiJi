import * as React from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { UploadProvider, useUpload } from '@/components/providers/UploadProvider';
import { getDataAssetUploadStatus, retryDataAsset, uploadDataFiles } from '@/lib/data-assets';
import { UploadProgressMenu } from './UploadProgressMenu';

// Keep the Radix trigger, portal and close behavior. jsdom has no layout
// engine to position the floating panel against the viewport.
vi.mock('@radix-ui/react-popover', async importOriginal => ({
  ...await importOriginal<typeof import('@radix-ui/react-popover')>(),
  Content: ({ children }: React.PropsWithChildren) => <div role="dialog">{children}</div>,
}));

vi.mock('@/lib/data-assets', () => ({
  uploadDataFiles: vi.fn(),
  getDataAssetUploadStatus: vi.fn(),
  retryDataAsset: vi.fn(),
  getUploadStorageStats: vi.fn(),
}));

function StartButtons() {
  const { startUpload, retryFile } = useUpload();
  return <>
    {['first', 'second'].map(name => (
      <button key={name} onClick={() => void startUpload({
        read1: new File(['x'], name + '_R1.fastq'), read2: new File(['y'], name + '_R2.fastq'),
        uploadPolicyAcknowledged: true, internalId: name,
      })}>{name}</button>
    ))}
    <button onClick={() => void retryFile('retry', new File(['x'], 'retry.vcf'))}>retry</button>
  </>;
}

beforeEach(() => { window.localStorage.clear(); vi.clearAllMocks(); });

it('shows server validation instead of 100% until the active pair settles', async () => {
  vi.mocked(getDataAssetUploadStatus).mockResolvedValue({status:'uploading', processing_stage:'validating', processing_percent:42});
  vi.mocked(uploadDataFiles).mockImplementationOnce(async (read1, _r2, _policy, _id, report, cb) => {
    cb?.onStarted?.([{fileName:read1!.name, fileId:'processing', readType:'read1', status:'uploading', progress:100}]);
    report(100);
    return new Promise(() => {});
  });
  render(<UploadProvider><UploadProgressMenu /><StartButtons /></UploadProvider>);
  fireEvent.click(screen.getByText('first'));
  fireEvent.click(await screen.findByRole('button',{name:/上传进度.*服务端处理中/}));
  fireEvent.click(screen.getByText('second'));
  expect(await screen.findByText('校验文件 42%', {}, {timeout:3000})).toBeInTheDocument();
  expect(screen.getByText(/处理结束后自动上传下一组/)).toBeInTheDocument();
  expect(screen.queryByText('100%')).toBeNull();
  expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '42');
});

it('keeps the current percentage, file progress and waiting pairs available after leaving the data page', async () => {
  let report!: (value: number) => void;
  let finish!: () => void;
  vi.mocked(uploadDataFiles).mockImplementationOnce(async (read1, read2, _policy, _id, onProgress, callbacks) => {
    report = onProgress;
    callbacks?.onStarted?.([
      { fileId: 'a', fileName: read1!.name, readType: 'read1', progress: 20 },
      { fileId: 'b', fileName: read2!.name, readType: 'read2', progress: 40 },
    ]);
    onProgress(30);
    return new Promise(resolve => { finish = () => resolve({ cancelledFileIds: [] }); });
  }).mockResolvedValueOnce({ cancelledFileIds: [] });
  const view = render(<UploadProvider><UploadProgressMenu /><StartButtons /></UploadProvider>);
  expect(screen.queryByRole('button', { name: /上传进度/ })).toBeNull();
  fireEvent.click(screen.getByText('first'));
  await screen.findByText('30%');
  fireEvent.click(screen.getByText('second'));
  view.rerender(<UploadProvider><UploadProgressMenu /><main>tasks</main></UploadProvider>);
  act(() => report(55));
  fireEvent.click(screen.getByRole('button', { name: /上传进度.*55%/ }));
  expect(await screen.findByRole('progressbar', { name: 'first_R2.fastq' })).toHaveAttribute('aria-valuenow', '40');
  expect(screen.getByText('等待上传')).toBeInTheDocument();
  expect(screen.getByText('1 组')).toBeInTheDocument();
  expect(screen.getByText('second_R1.fastq').closest('li')).toBe(screen.getByText('second_R2.fastq').closest('li'));
  expect(screen.getByRole('link', { name: '前往数据中心' })).toHaveAttribute('href', '/data');
  fireEvent.click(screen.getByRole('button', { name: '关闭上传进度' }));
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(uploadDataFiles).toHaveBeenCalledTimes(1);
  await act(async () => finish());
  await waitFor(() => expect(uploadDataFiles).toHaveBeenCalledTimes(2));
  expect(screen.queryByRole('button', { name: /上传进度/ })).toBeNull();
});

it('shows a standalone retry by file name and hides the entry after it finishes', async () => {
  let finish!: () => void;
  vi.mocked(retryDataAsset).mockImplementationOnce((_id, _file, progress) => {
    progress?.(42);
    return new Promise(resolve => { finish = () => resolve({} as Awaited<ReturnType<typeof retryDataAsset>>); });
  });
  render(<UploadProvider><UploadProgressMenu /><StartButtons /></UploadProvider>);
  fireEvent.click(screen.getByText('retry'));
  fireEvent.click(screen.getByRole('button', { name: /上传进度.*42%/ }));
  expect(await screen.findByRole('progressbar', { name: 'retry.vcf' })).toHaveAttribute('aria-valuenow', '42');
  await act(async () => finish());
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(screen.queryByRole('button', { name: /上传进度/ })).toBeNull();
});
