import * as React from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { RawResultDownloads } from './RawResultDownloads';
import { api } from '@/lib/api';

vi.mock('@/lib/api', () => ({ api: { get: vi.fn(), post: vi.fn(), download: vi.fn() } }));
vi.mock('@/lib/runtime-config', () => ({ getRuntimeBackendFlavor: () => 'cuttlefish' }));
vi.mock('@schema/ui-kit', () => ({ Button: ({ children, onClick, disabled }: { children: React.ReactNode; onClick?: () => void; disabled?: boolean }) => <button onClick={onClick} disabled={disabled}>{children}</button> }));
vi.mock('@/components/shared', () => ({ AppModal: ({ open, children, footer }: { open: boolean; children: React.ReactNode; footer: React.ReactNode }) => open ? <div role="dialog">{children}{footer}</div> : null }));

const quote = (kind: string) => ({ id: 'paid-grant', kind, filename: `sample.${kind}`, size_bytes: 100, credits: 1, charged_at: new Date().toISOString(), expires_at: new Date(Date.now() + 3 * 3600_000).toISOString() });
const issued = (filename: string, expired = false) => ({ id: 'paid-grant', filename, url: `https://bucket.cos.ap-guangzhou.myqcloud.com/${filename}?signed=true`, credits_charged: 1, expires_at: new Date(Date.now() + (expired ? -60_000 : 1800_000)).toISOString(), grant_expires_at: new Date(Date.now() + 3 * 3600_000).toISOString(), refresh_after: new Date(Date.now() - 60_000).toISOString(), remaining_issues: 11, traffic_limit_bps: 83886080, ip_bound: false });

beforeEach(() => {
  vi.clearAllMocks();
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
});
afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });

it('describes somatic outputs and preserves filenames when reporting missing archives', async () => {
  vi.mocked(api.get).mockImplementation(async path => path.endsWith('/active') ? [] : {
    attempt_id: 'attempt', zip_status: 'idle', bams: [], missing: ['mt.vcf.gz'], zip_error: 'custom archive error',
  });
  render(<RawResultDownloads taskId="task" />);
  fireEvent.click(await screen.findByText('查看未包含的输出（1 项）'));
  expect(screen.getByText('mt.vcf.gz')).toBeVisible();
  expect(screen.getByText(/体细胞分析结果/)).toBeVisible();
  expect(screen.queryByText(/线粒体/)).toBeNull();
  expect(screen.getByRole('alert')).toHaveTextContent('custom archive error');
});

for (const kind of ['bam', 'zip']) {
  it(`recovers a paid ${kind} grant as a direct COS link without proxying file data`, async () => {
    vi.mocked(api.get).mockImplementation(async path => path.endsWith('/active') ? [quote(kind)] : { attempt_id: 'attempt', zip_status: 'ready', zip: { id: 'zip', filename: 'sample.zip', credits: 1, size_bytes: 100 }, bams: [], missing: [] });
    vi.mocked(api.post).mockResolvedValue(issued(`sample.${kind}`));
    render(<RawResultDownloads taskId="task" />);
    fireEvent.click(await screen.findByRole('button', { name: '取回已付费链接' }));
    fireEvent.click(screen.getByRole('button', { name: '取回下载链接' }));
    const link = await screen.findByRole('link', { name: '开始下载 / 续传' });
    expect(link).toHaveAttribute('href', `https://bucket.cos.ap-guangzhou.myqcloud.com/sample.${kind}?signed=true`);
    expect(api.download).not.toHaveBeenCalled();
    expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled();
    expect(api.post).toHaveBeenCalledWith('/v1/tasks/task/downloads/issue', { quote_id: 'paid-grant' });
    expect(screen.queryByText(/绑定申请 IP/)).not.toBeInTheDocument();
    expect(screen.getByRole('dialog')).toHaveTextContent('申请截止');
  });
}

it('keeps an expired link available for free refresh of the same paid grant', async () => {
  vi.mocked(api.get).mockImplementation(async path => path.endsWith('/active') ? [quote('bam')] : { attempt_id: 'attempt', zip_status: 'ready', bams: [], missing: [] });
  vi.mocked(api.post).mockResolvedValueOnce(issued('sample.bam', true)).mockResolvedValueOnce(issued('sample.bam'));
  render(<RawResultDownloads taskId="task" />);
  fireEvent.click(await screen.findByRole('button', { name: '取回已付费链接' }));
  fireEvent.click(screen.getByRole('button', { name: '取回下载链接' }));
  await screen.findByText('链接已到期，请免费刷新');
  expect(screen.queryByRole('link', { name: '开始下载 / 续传' })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: '免费刷新链接' }));
  await screen.findByRole('link', { name: '开始下载 / 续传' });
  await waitFor(() => expect(api.post).toHaveBeenCalledTimes(2));
  expect(api.post).toHaveBeenLastCalledWith('/v1/tasks/task/downloads/issue', { quote_id: 'paid-grant' });
});

it('shows VCF workflow outputs and hides BAM and WES content even while loading',async()=>{
 let finish!:(catalog:unknown)=>void;
 vi.mocked(api.get).mockImplementation(async path=>path.endsWith('/active')?[]:new Promise(resolve=>{finish=resolve;}));
 render(<RawResultDownloads taskId="task" template="vcf2anno"/>);
 expect(screen.queryByText('去重 BAM')).not.toBeInTheDocument();
 expect(screen.getByText('VCF 注释结果 ZIP')).toBeInTheDocument();
 expect(screen.getByText('规范化 VCF 及 TBI 索引')).toBeInTheDocument();
 expect(screen.getByText('VEP 注释 VCF 及 TBI 索引')).toBeInTheDocument();
 expect(screen.getByText('VCF 预处理统计')).toBeInTheDocument();
 expect(screen.getByText('性别推算结果及说明')).toBeInTheDocument();
 expect(screen.getByText('流程摘要')).toBeInTheDocument();
 finish({attempt_id:'attempt',zip_status:'ready',bams:[],missing:[],bam_status:'available'});
 await screen.findByRole('button',{name:'下载原始 ZIP · 1 积分'});
 expect(screen.queryByText('去重 BAM')).not.toBeInTheDocument();
 expect(screen.queryByText(/线粒体 VCF/)).not.toBeInTheDocument();
});

it('opens the latest ZIP link immediately and reopens it without another quote or charge', async () => {
 const catalog = {attempt_id:'attempt',zip_status:'ready',zip:{id:'zip',filename:'sample.zip',credits:1,size_bytes:100},bams:[],missing:[]};
 vi.mocked(api.get).mockImplementation(async path => path.endsWith('/active') ? [] : catalog);
 vi.mocked(api.post).mockImplementation(async path => path.endsWith('/prepare') ? catalog : path.endsWith('/quote') ? {...quote('zip'),charged_at:undefined} : issued('sample.zip'));
 render(<RawResultDownloads taskId="task"/>);
 fireEvent.click(await screen.findByRole('button',{name:'下载原始 ZIP · 1 积分'}));
 const pay=await screen.findByRole('button',{name:/支付.*ZIP/});
 fireEvent.click(pay);fireEvent.click(pay);
 await screen.findByRole('link',{name:'开始下载 / 续传'});
 expect(screen.getByRole('status')).toHaveTextContent('sample.zip');
 expect(api.post).toHaveBeenCalledTimes(3);
 expect(HTMLAnchorElement.prototype.click).toHaveBeenCalledTimes(1);
 fireEvent.click(screen.getByRole('button',{name:'下载原始 ZIP · 1 积分'}));
 expect(api.post).toHaveBeenCalledTimes(3);
});

it('does not quote or charge for a ZIP that fails to build', async () => {
 const catalog = {attempt_id:'attempt',zip_status:'missing',bams:[],missing:[]};
 vi.mocked(api.get).mockImplementation(async path => path.endsWith('/active') ? [] : catalog);
 vi.mocked(api.post).mockResolvedValue({...catalog,zip_status:'failed',zip_error:'ZIP build failed'});
 render(<RawResultDownloads taskId="task"/>);
 fireEvent.click(await screen.findByRole('button',{name:'下载原始 ZIP · 1 积分'}));
 fireEvent.click(screen.getByRole('button',{name:/支付.*ZIP/}));
 await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('ZIP build failed'));
 expect(api.post).toHaveBeenCalledTimes(1);
 expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled();
});


const ready = { attempt_id: 'attempt', zip_status: 'ready', zip: { id: 'zip', filename: 'sample.zip', credits: 1, size_bytes: 2500000 }, bams: [], missing: [] };
const unpaid = { ...quote('zip'), charged_at: undefined };
const payZip = () => fireEvent.click(screen.getByRole('button', { name: /支付.*ZIP/ }));
async function startZip() {
  fireEvent.click(await screen.findByRole('button', { name: '下载原始 ZIP · 1 积分' }));
  expect(api.post).not.toHaveBeenCalled();
  await act(async () => { payZip(); });
}

it('polls only once per interval and downloads a new archive automatically', async () => {
  const idle = { attempt_id: 'attempt', zip_status: 'idle', bams: [], missing: [], bam_status: 'not_provided' };
  vi.mocked(api.get).mockImplementation(async path => path.endsWith('/active') ? [] : vi.mocked(api.post).mock.calls.length ? ready : idle);
  vi.mocked(api.post).mockResolvedValueOnce({ ...idle, zip_status: 'building' }).mockResolvedValueOnce(unpaid).mockResolvedValueOnce(issued('sample.zip'));
  render(<RawResultDownloads taskId="task" />);
  await screen.findByText('按需打包');
  expect(screen.queryByText(/BAM 保留/)).toBeNull();
  vi.useFakeTimers();
  fireEvent.click(screen.getByRole('button', { name: '下载原始 ZIP · 1 积分' }));
  expect(api.post).not.toHaveBeenCalled();
  await act(async () => { payZip(); });
  expect(screen.getByRole('dialog')).toHaveTextContent('打包中');
  expect(api.post).toHaveBeenCalledTimes(1);
  await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
  expect(vi.mocked(api.get).mock.calls.filter(([path]) => path.endsWith('/downloads'))).toHaveLength(2);
  expect(api.post).toHaveBeenNthCalledWith(2, '/v1/tasks/task/downloads/quote', { kind: 'zip' });
  expect(api.post).toHaveBeenNthCalledWith(3, '/v1/tasks/task/downloads/issue', { quote_id: unpaid.id });
  expect(HTMLAnchorElement.prototype.click).toHaveBeenCalledOnce();
  expect(screen.getByText('2.5 MB')).toBeVisible();
});

it.each(['cancel', 'switch', 'new attempt'])('stops before billing when the download is interrupted by %s', async reason => {
  let finish!:(value: unknown) => void;
  vi.mocked(api.get).mockImplementation(async path => path.endsWith('/active') ? [] : ready);
  vi.mocked(api.post).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  const view = render(<RawResultDownloads taskId="task" />);
  await startZip();
  if (reason === 'cancel') fireEvent.click(screen.getByRole('button', { name: '停止等待' }));
  if (reason === 'switch') view.rerender(<RawResultDownloads taskId="other" />);
  await act(async () => { finish(reason === 'new attempt' ? { ...ready, attempt_id: 'new' } : ready); });
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(api.post).toHaveBeenCalledTimes(1);
  expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled();
});

it('confirms a changed price and retries a lost issue response with the same quote', async () => {
  vi.mocked(api.get).mockImplementation(async path => path.endsWith('/active') ? [] : ready);
  vi.mocked(api.post).mockResolvedValueOnce(ready).mockResolvedValueOnce({ ...unpaid, credits: 2 })
    .mockRejectedValueOnce(new Error('timeout')).mockResolvedValueOnce(issued('sample.zip'));
  render(<RawResultDownloads taskId="task" />);
  await startZip();
  await screen.findByText(/费用已变更/);
  expect(api.post).toHaveBeenCalledTimes(2);
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: /支付 2 积分/ })); });
  await screen.findByText(/timeout/);
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '继续原申请' })); });
  await screen.findByRole('link', { name: '开始下载 / 续传' });
  expect(api.post).toHaveBeenCalledTimes(4);
  for (const n of [3, 4]) expect(api.post).toHaveBeenNthCalledWith(n, '/v1/tasks/task/downloads/issue', { quote_id: unpaid.id });
  expect(HTMLAnchorElement.prototype.click).toHaveBeenCalledOnce();
});

it('quotes only the selected BAM for a paired sample without starting a download', async () => {
  const bams = ['tumor', 'normal'].map(role => ({ role, id: role, filename: role + '.bam', size_bytes: 2100000000, credits: 3 }));
  vi.mocked(api.get).mockImplementation(async path => path.endsWith('/active') ? [] : { ...ready, bams, bam_retention_days: 4 });
  vi.mocked(api.post).mockResolvedValueOnce({ ...quote('bam'), ...bams[1], charged_at: undefined, id: 'normal-quote', file_id: 'normal' })
    .mockResolvedValueOnce(issued('normal.bam'));
  render(<RawResultDownloads taskId="task" template="tumor_paired" />);
  await screen.findByText('肿瘤样本');
  expect(screen.getByText('配对正常样本')).toBeVisible();
  expect(screen.getByText(/保留 BAM 4 天/)).toBeVisible();
  fireEvent.click(screen.getAllByRole('button', { name: '申请 BAM 链接' })[1]);
  fireEvent.click(await screen.findByRole('button', { name: /支付 3 积分/ }));
  await screen.findByRole('link', { name: '开始下载 / 续传' });
  expect(api.post).toHaveBeenNthCalledWith(1, '/v1/tasks/task/downloads/quote', { kind: 'bam', file_id: 'normal' });
  expect(api.post).toHaveBeenNthCalledWith(2, '/v1/tasks/task/downloads/issue', { quote_id: 'normal-quote' });
  expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled();
});

it('retries an unavailable catalog and never offers expired BAM files', async () => {
  let fail = true;
  vi.mocked(api.get).mockImplementation(async path => {
    if (path.endsWith('/active')) return [];
    if (fail) throw new Error('download catalog unavailable');
    return { ...ready, bam_status: 'expired', bams: [{ id: 'old', filename: 'old.bam', credits: 1, size_bytes: 123 }] };
  });
  render(<RawResultDownloads taskId="task" />);
  const retry = await screen.findByRole('button', { name: '重试' });
  fail = false;
  fireEvent.click(retry);
  await screen.findByText(/BAM 保留期已到/);
  expect(screen.queryByRole('button', { name: '申请 BAM 链接' })).toBeNull();
  expect(screen.queryByRole('alert')).toBeNull();
  expect(api.post).not.toHaveBeenCalled();
});
