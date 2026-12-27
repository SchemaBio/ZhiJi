'use client';

import { useEffect, useState } from 'react';
import { ActionButton as Button } from '@/components/shared/ActionButton';
import { useBusinessPermissions } from '@/components/providers/BusinessPermissionProvider';
import { useText } from '@/i18n/useText';
import { errorText } from '@/i18n/errors';
import { api } from '@/lib/api';
import { saveDownload } from '@/lib/reports';

type State = 'DRAFT' | 'PENDING_REVIEW' | 'APPROVED' | 'RELEASED';
interface Report { id: string; fileName: string; createdAt: string; status: State }
interface Snapshot {
  tumor: string; normal: string; cancerType: string; reference: string;
  qc: { memberRole: string; memberId: string; metrics: { key: string; value: number; unit: string }[] }[];
  variants: Record<string, string>[];
}

export function ReportArchive({ taskId, revision }: { taskId: string; revision: number }) {
  const t = useText();
  const { hasPermission } = useBusinessPermissions();
  const root = '/v1/tasks/' + encodeURIComponent(taskId);
  const reports = root + '/reports';
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [error, setError] = useState('');
  const [preview, setPreview] = useState<Snapshot>();
  const [rows, setRows] = useState<Report[]>([]);
  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    const signal = controller.signal;
    setError('');
    Promise.all([api.get<Snapshot>(root + '/report-preview', { signal }), api.get<Report[]>(reports, { signal })])
      .then(([snapshot, files]) => {
        if (!signal.aborted) { setPreview(snapshot); setRows(files); }
      })
      .catch(err => { if (!signal.aborted) setError(errorText(err, t)); });
    return () => controller.abort();
  }, [root, reports, revision, refresh, open, t]);

  async function run(action: () => Promise<unknown>, reload = true) {
    setError('');
    setBusy(true);
    try {
      await action();
      if (reload) setRefresh(v => v + 1);
    } catch (err) {
      setError(errorText(err, t));
    } finally {
      setBusy(false);
    }
  }

  function upload(file?: File) {
    if (!file) return;
    const data = new FormData();
    data.append('file', file);
    void run(() => api.postForm(reports + '/upload', data));
  }

  const labels = {
    DRAFT: t('reportCenter.DRAFT'), PENDING_REVIEW: t('reportCenter.PENDING_REVIEW'),
    APPROVED: t('reportCenter.APPROVED'), RELEASED: t('reportCenter.RELEASED'),
  };
  return (
    <details onToggle={e => setOpen(e.currentTarget.open)} className="col-span-full min-w-0 rounded-xl border border-border-default bg-canvas-default p-5 text-sm">
      <summary className="cursor-pointer font-medium">{t('reportCenter.archive')}</summary>
      <div className="mt-4 flex flex-wrap items-center gap-4">
        <Button permission={null} disabled={busy} onClick={() => setRefresh(v => v + 1)}>{t('reportCenter.retry')}</Button>
        <label className="flex flex-wrap items-center gap-2 text-xs text-fg-muted">
          {t('reportCenter.upload')}
          <input type="file" disabled={busy || !hasPermission('interpretation_reports.manage')} accept=".pdf,.xlsx" onChange={e => { upload(e.target.files?.[0]); e.target.value = ''; }} />
        </label>
      </div>
      {error && <p role="alert" className="mt-3 text-danger-fg">{error}</p>}
      {preview && <>
        <p className="my-3 font-medium">{[preview.tumor, preview.normal, preview.cancerType, preview.reference].filter(Boolean).join(' · ')} · {t('reportCenter.focused')} ({preview.variants.length})</p>
        {preview.qc?.map(member => <details key={member.memberRole} className="mb-2">
          <summary className="cursor-pointer text-xs text-fg-muted">QC · {member.memberId} ({member.memberRole})</summary>
          <dl className="max-h-48 overflow-auto">{member.metrics.map(metric => <div key={metric.key} className="flex justify-between gap-3 py-1 text-xs">
            <dt>{metric.key}</dt><dd>{metric.value.toLocaleString(t.locale, { maximumSignificantDigits: 10 })} {metric.unit}</dd>
          </div>)}</dl>
        </details>)}
        <ol className="max-h-64 divide-y divide-border-default overflow-auto">
          {preview.variants.map(v => <li key={v.table + '/' + v.id} className="py-2">
            <strong>{[v.table, v.gene, v.gene5, v.gene3, v.HGVS_p, v.HGVS_c, v.event, v.locus, v.chromosome, v.position, v.ref, v.alt].filter(Boolean).join(' · ')}</strong>
            <p className="whitespace-pre-wrap break-words text-fg-muted">{v.interpretation}</p>
            <details><summary className="cursor-pointer text-xs text-fg-muted">{v.id}</summary>
              {Object.entries(v).map(([key, value]) => <div key={key} className="break-words text-xs">{key} · {value}</div>)}
            </details>
          </li>)}
        </ol>
      </>}
      <p className="my-3 text-xs text-fg-muted">{t('reportCenter.reviewHint')}</p>
      {rows.map(row => {
        const url = reports + '/' + encodeURIComponent(row.id);
        const change = (status: State) => run(() => api.patch(url + '/status', { status }));
        const permission = 'interpretation_reports.manage' as const;
        return <div key={row.id} className="flex flex-wrap items-center gap-2 border-t border-border-default py-3">
          <div className="mr-auto min-w-0 break-all"><div>{row.fileName}</div>
            <span className="text-xs text-fg-muted">{new Date(row.createdAt).toLocaleString(t.locale)} · {labels[row.status]}</span>
          </div>
          <Button permission={null} disabled={busy} onClick={() => run(async () => saveDownload(await api.download(url + '/download', undefined, { method: 'GET', fallbackFilename: row.fileName })), false)}>{t('reportCenter.download')}</Button>
          {row.status === 'DRAFT' && <>
            <Button disabled={busy} permission={permission} onClick={() => change('PENDING_REVIEW')}>{t('reportCenter.submit')}</Button>
            <Button disabled={busy} permission={permission} onClick={() => { if (window.confirm(t('reportCenter.remove') + ' · ' + row.fileName)) void run(() => api.delete(url)); }}>{t('reportCenter.remove')}</Button>
          </>}
          {row.status === 'PENDING_REVIEW' && <>
            <Button disabled={busy} permission={permission} onClick={() => change('APPROVED')}>{t('reportCenter.approve')}</Button>
            <Button disabled={busy} permission={permission} onClick={() => change('DRAFT')}>{t('reportCenter.reject')}</Button>
          </>}
          {row.status === 'APPROVED' && <Button disabled={busy} permission={permission} onClick={() => change('RELEASED')}>{t('reportCenter.release')}</Button>}
        </div>;
      })}
    </details>
  );
}
