import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { api } from '@/lib/api';
import { ReportArchive } from './ReportArchive';

vi.mock('@/lib/api', () => ({ api: { get: vi.fn(), postForm: vi.fn(), patch: vi.fn() } }));

it('loads a focused preview on demand and submits the selected draft for review', async () => {
  vi.mocked(api.get).mockImplementation(async url => url.endsWith('/report-preview')
    ? { tumor: 'S01', reference: 'GRCh38', variants: [{ id: 'V01', table: 'fusion', interpretation: 'Fixture' }] }
    : [{ id: 'r1', status: 'DRAFT', fileName: 'result.xlsx', createdAt: '2026-01-01' }]);
  render(<ReportArchive taskId="task" revision={1} />);
  expect(api.get).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText('报告预览与归档'));
  expect(await screen.findByText('Fixture')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: '提交审核' }));
  await waitFor(() => expect(api.patch).toHaveBeenCalledWith('/v1/tasks/task/reports/r1/status', { status: 'PENDING_REVIEW' }));
  const file = new File(['synthetic'], 'report.pdf', { type: 'application/pdf' });
  const input = screen.getByLabelText(/上传 PDF/);
  await waitFor(() => expect(input).toBeEnabled());
  fireEvent.change(input, { target: { files: [file] } });
  await waitFor(() => expect(api.postForm).toHaveBeenCalledWith('/v1/tasks/task/reports/upload', expect.any(FormData)));
  expect(vi.mocked(api.postForm).mock.calls[0][1].get('file')).toBe(file);
});
