import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { tasksApi } from '@/lib/tasks';
import { formatDateTime } from '@/lib/date-time';
import type { TaskProgressResponse } from '@/types/task';
import { TaskRuntimeTab } from './TaskRuntimeTab';

vi.mock('@/lib/tasks', () => ({
  tasksApi: {
    getProgress: vi.fn(),
    getLogs: vi.fn(),
    retryResultImport: vi.fn(),
  },
}));

const getProgress = vi.mocked(tasksApi.getProgress);
const getLogs = vi.mocked(tasksApi.getLogs);
const retryResultImport = vi.mocked(tasksApi.retryResultImport);

function progressResponse(overrides: Partial<TaskProgressResponse> = {}): TaskProgressResponse {
  return {
    id: 'task-1',
    uuid: 'task-1',
    name: 'SingleWES',
    template: 'SingleWES',
    status: 'running',
    progress: 42,
    created_at: '2026-09-29T00:00:00Z',
    ...overrides,
  };
}

describe('TaskRuntimeTab', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    getLogs.mockResolvedValue('');
  });

  it('clears the Sepiida warning when queries recover without changing task status', async () => {
    getProgress
      .mockResolvedValueOnce(progressResponse({ sepiida_query_unavailable: true }))
      .mockResolvedValueOnce(progressResponse());

    render(<TaskRuntimeTab taskId="task-1" initialStatus="running" />);

    const warning = await screen.findByText(/暂时无法查询工作流状态/);
    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    await waitFor(() => expect(warning).not.toBeInTheDocument());
  });

  it('shows the full attempt and keeps workflow steps and logs independently keyboard accessible', async () => {
    const attempt = '9f1c2e3a-4b5d-6789-abcd-ef0123456789';
    const start = '2026-12-18T14:43:16+08:00';
    getProgress.mockResolvedValue(progressResponse({
      attempt_id: attempt, execution_phase: 'running',
      tasks: [{ id: 'step', workflow_id: 'wf', name: 'Somatic QC', job_name: 'qc', status: 'running', start_time: start }],
    }));
    getLogs.mockResolvedValue('QC started');
    render(<TaskRuntimeTab taskId="task-1" initialStatus="running" />);
    expect(await screen.findByText(attempt)).toBeVisible();
    const steps = screen.getByLabelText('工作流步骤');
    expect(steps).toHaveAttribute('tabindex', '0');
    expect(steps).toHaveTextContent('Somatic QC');
    expect(steps).toHaveTextContent(formatDateTime(start));
    expect(screen.getByLabelText('执行日志')).toHaveAttribute('tabindex', '0');
    expect(screen.queryByText('实例')).toBeNull();
  });

  it('shows a waiting instance without assuming spot pricing', async () => {
    getProgress.mockResolvedValue(progressResponse({
      status: 'queued', progress: 0, vm_status: 'WAITING_CAPACITY', execution_phase: 'waiting_capacity',
    }));
    render(<TaskRuntimeTab taskId="task-1" initialStatus="queued" />);
    expect(await screen.findByText('等待实例')).toBeVisible();
    expect(screen.getByText('实例')).toBeVisible();
    expect(screen.queryByText(/竞价/)).toBeNull();
  });

  it('resumes following from the latest logs button', async () => {
    getProgress.mockResolvedValue(progressResponse());
    getLogs.mockResolvedValue('line-1');
    render(<TaskRuntimeTab taskId="task-1" initialStatus="running" />);
    const logs = await screen.findByLabelText('执行日志');
    Object.defineProperty(logs, 'scrollHeight', { value: 500 });
    fireEvent.scroll(logs);
    fireEvent.click(screen.getByRole('button', { name: '回到最新日志' }));
    expect(logs.scrollTop).toBe(500);
    expect(screen.queryByRole('button', { name: '回到最新日志' })).toBeNull();
  });

  it('shows analysis, node and Agent liveness as independent states and refreshes them', async () => {
    getProgress
      .mockResolvedValueOnce(progressResponse({
        analysis_progress: {
          percent: 42,
          profile_version: 'germline-v2-progress-1',
          active_stages: ['alignment'],
          stages: [{ code: 'alignment', label: '预处理与比对', weight: 30, percent: 50, status: 'running' }],
        },
        node_liveness: { state: 'delayed', last_seen_at: '2026-09-29T00:00:00Z' },
        agent_liveness: {
          state: 'online',
          last_collected_at: '2026-09-29T00:00:01Z',
          last_progress_push_at: '2026-09-29T00:00:02Z',
          collection_status: 'ok',
        },
      }))
      .mockResolvedValueOnce(progressResponse({
        analysis_progress: {
          percent: 43,
          profile_version: 'germline-v2-progress-1',
          active_stages: ['alignment'],
          stages: [{ code: 'alignment', label: '预处理与比对', weight: 30, percent: 55, status: 'running' }],
        },
        node_liveness: { state: 'delayed', last_seen_at: '2026-09-29T00:00:00Z' },
        agent_liveness: {
          state: 'offline',
          last_collected_at: '2026-09-29T00:00:01Z',
          last_progress_push_at: '2026-09-29T00:00:02Z',
          collection_status: 'error',
          error_code: 'collection_failed',
        },
      }));

    render(<TaskRuntimeTab taskId="task-1" initialStatus="running" />);

    const analysisHeading = await screen.findByRole('heading', { name: '分析进度' });
    expect(analysisHeading).toBeInTheDocument();
    expect(screen.getByText('正在进行：预处理与比对')).toBeInTheDocument();

    const nodePanel = screen.getByRole('heading', { name: '计算节点' }).closest('.yj-panel');
    const agentPanel = screen.getByRole('heading', { name: 'Sepiida Agent' }).closest('.yj-panel');
    expect(nodePanel).not.toBeNull();
    expect(agentPanel).not.toBeNull();
    expect(within(nodePanel as HTMLElement).getByText('延迟')).toBeInTheDocument();
    expect(within(agentPanel as HTMLElement).getByText('在线')).toBeInTheDocument();
    expect(within(agentPanel as HTMLElement).getByText(/最近采集：/)).toBeInTheDocument();
    expect(within(agentPanel as HTMLElement).getByText(/最近进度上报：/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    await waitFor(() => {
      expect(within(agentPanel as HTMLElement).getByText('离线')).toBeInTheDocument();
      expect(within(agentPanel as HTMLElement).getByText(/最近一次采集异常/)).toBeInTheDocument();
    });
    expect(getProgress).toHaveBeenCalledTimes(2);
  });

  it('renders legacy progress responses without liveness fields', async () => {
    getProgress.mockResolvedValue(progressResponse({
      status: 'failed',
      progress: 0,
      execution_phase: 'terminal',
    }));

    render(<TaskRuntimeTab taskId="task-1" initialStatus="failed" />);

    expect(await screen.findByText(/工作流：SingleWES/)).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: '计算节点' })).not.toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Sepiida Agent' })).not.toBeInTheDocument();
    expect(screen.getByRole('progressbar', { name: '任务总进度' })).toHaveAttribute('aria-valuenow', '0');
  });

  it('shows initialization before the workflow starts and updates on reported milestones', async () => {
    getProgress.mockResolvedValueOnce(progressResponse({
      status: 'queued', progress: 0, execution_phase: 'bootstrapping', bootstrap_phase: 'references', result_import_status: 'pending',
    })).mockResolvedValueOnce(progressResponse({
      status: 'queued', progress: 0, execution_phase: 'bootstrapping', bootstrap_phase: 'downloading', result_import_status: 'pending',
    }));
    render(<TaskRuntimeTab taskId="task-1" initialStatus="queued" />);
    const bar = await screen.findByRole('progressbar', { name: '任务总进度' });
    expect(bar).toHaveAttribute('aria-valuenow', '14');
    expect(screen.getByText('正在准备参考数据')).toBeVisible();
    expect(screen.queryByRole('heading', { name: '分析进度' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    await waitFor(() => expect(bar).toHaveAttribute('aria-valuenow', '16'));
    expect(screen.getByText('正在下载分析输入文件')).toBeVisible();
  });

  it('recovers a failed structured import from the archived attempt', async () => {
    getProgress
      .mockResolvedValueOnce(progressResponse({ status: 'completed', result_import_status: 'failed', result_import_attempts: 1 }))
      .mockResolvedValueOnce(progressResponse({ status: 'completed', result_import_status: 'success', result_import_attempts: 2 }));
    retryResultImport.mockResolvedValue(progressResponse({ status: 'completed', result_import_status: 'success', result_import_attempts: 2 }));
    const onResultImportChange = vi.fn().mockResolvedValue(undefined);

    render(<TaskRuntimeTab taskId="task-1" initialStatus="completed" onResultImportChange={onResultImportChange} />);

    fireEvent.click(await screen.findByRole('button', { name: '重新导入结果' }));
    await waitFor(() => expect(retryResultImport).toHaveBeenCalledWith('task-1'));
    await waitFor(() => expect(onResultImportChange).toHaveBeenCalledTimes(1));
  });

  it('offers recovery when an old completed task is still marked importing', async () => {
    getProgress.mockResolvedValue(progressResponse({ status: 'completed', result_import_status: 'running', result_import_attempts: 1 }));

    render(<TaskRuntimeTab taskId="task-1" initialStatus="completed" />);

    expect(await screen.findByRole('button', { name: '恢复导入' })).toBeInTheDocument();
  });
  it('auto-scrolls execution logs to bottom unless the user scrolls up, and resumes at bottom', async () => {
    getProgress.mockResolvedValue(progressResponse({ status: 'running' }));
    getLogs
      .mockResolvedValueOnce('line-1')
      .mockResolvedValueOnce('line-1\nline-2')
      .mockResolvedValueOnce('line-1\nline-2\nline-3')
      .mockResolvedValueOnce('line-1\nline-2\nline-3\nline-4');

    render(<TaskRuntimeTab taskId="task-1" initialStatus="running" />);
    const pre = await screen.findByLabelText('执行日志');

    let scrollHeight = 400;
    Object.defineProperty(pre, 'clientHeight', { configurable: true, value: 100 });
    Object.defineProperty(pre, 'scrollHeight', { configurable: true, get: () => scrollHeight });

    // Trigger refresh #1 while pinned at bottom -> jumps to new scrollHeight.
    scrollHeight = 500;
    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    await waitFor(() => expect(pre).toHaveTextContent('line-2'));
    expect(pre.scrollTop).toBe(500);

    // User scrolls up away from bottom -> next refresh must preserve scrollTop.
    pre.scrollTop = 120;
    fireEvent.scroll(pre);
    scrollHeight = 700;
    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    await waitFor(() => expect(pre).toHaveTextContent('line-3'));
    expect(pre.scrollTop).toBe(120);

    // User scrolls back to bottom -> next refresh resumes auto-scrolling.
    pre.scrollTop = 598; // 700 - 598 - 100 = 2 <= 8
    fireEvent.scroll(pre);
    scrollHeight = 900;
    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    await waitFor(() => expect(pre).toHaveTextContent('line-4'));
    expect(pre.scrollTop).toBe(900);
  });
});
