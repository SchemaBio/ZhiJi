'use client';

import * as Popover from '@radix-ui/react-popover';
import { ArrowRight, ArrowUp, CheckCircle2, Clock3, Info, RefreshCw, UploadCloud, X } from 'lucide-react';
import Link from 'next/link';
import { useUpload } from '@/components/providers/UploadProvider';
import { useText } from '@/i18n/useText';
import { processingLabel } from '@/lib/upload-progress';
import type { UploadFileProgress } from '@/lib/data-assets';

function FileProgress({ fileId, fileName, progress, status }: Pick<UploadFileProgress, 'fileId' | 'fileName' | 'progress' | 'status'>) {
  const t = useText();
  const { processing } = useUpload();
  const finalizing = progress >= 100 && (!status || status === 'uploading');
  const stage = processing?.[fileId];
  const percent = finalizing ? stage?.percent : progress;
  const transferring = !status || status === 'uploading';
  const label = status === 'completed' ? t('admin.completede99b48')
    : status === 'failed' ? t('data.uploadFaileda6f805')
    : status === 'canceling' ? t('data.canceling733d8c')
    : finalizing ? processingLabel(t, stage)
    : transferring ? `${progress}%` : t('admin.canceleda5ffdc');

  return (
    <li className="space-y-2">
      <div className="flex items-start justify-between gap-3">
        <span className="min-w-0 [overflow-wrap:anywhere]">{fileName}</span>
        <span className={`inline-flex shrink-0 items-center gap-1 text-xs font-medium tabular-nums ${status === 'failed' ? 'text-danger-fg' : status === 'completed' ? 'text-success-fg' : 'text-fg-muted'}`}>
          {status === 'completed' && <CheckCircle2 size={14} aria-hidden="true" />}
          {label}
        </span>
      </div>
      {transferring && percent !== undefined && (
        <div role="progressbar" aria-label={fileName} aria-valuenow={percent} className="h-1.5 overflow-hidden rounded-full bg-canvas-inset">
          <div className="h-full rounded-full bg-accent-emphasis motion-safe:transition-[width]" style={{ width: `${percent}%` }} />
        </div>
      )}
    </li>
  );
}

export function UploadProgressMenu() {
  const t = useText();
  const { batch, queuedUploads, retrying } = useUploadProgress();
  if (!batch && !queuedUploads.length && !retrying.length) return null;

  // The provider reports a byte-weighted percentage for the current batch.
  // Independent retries and waiting batches have their own progress.
  const progress = batch ? batch.progress : retrying.length === 1 ? retrying[0][1].progress : undefined;
  const finalizing = progress === 100;
  const title = t('data.uploadProgress211354');
  const summary = batch?.status === 'canceling' ? t('data.canceling733d8c')
    : finalizing ? t('uploadExperience.processing')
    : progress !== undefined ? t('data.uploading2c0454', { p0: progress })
    : retrying.length ? t('uploadExperience.retrying') : t('admin.queued4dcbbc');

  return (
    <Popover.Root>
      <Popover.Trigger asChild>
        <button type="button" aria-label={`${title} · ${summary}`} title={summary}
          className="inline-flex h-9 min-w-9 shrink-0 items-center justify-center gap-1.5 rounded-md text-sm font-semibold tabular-nums text-accent-fg transition-colors hover:bg-accent-subtle focus-visible:ring-2 focus-visible:ring-accent-emphasis data-[state=open]:bg-accent-subtle md:border md:border-[var(--yj-border-subtle)] md:px-2.5">
          {progress === undefined || finalizing ? <UploadCloud size={20} aria-hidden="true" /> : (
            <span className="relative grid h-5 w-5 place-items-center" aria-hidden="true">
              <svg viewBox="0 0 24 24" className="absolute inset-0 -rotate-90 fill-none stroke-current" strokeWidth="2">
                <circle cx="12" cy="12" r="10" opacity=".18" />
                <circle cx="12" cy="12" r="10" pathLength="100" strokeDasharray={`${progress} 100`} strokeLinecap="round" />
              </svg>
              <ArrowUp size={12} strokeWidth={2.5} />
            </span>
          )}
          {progress !== undefined && <span className="hidden md:inline">{finalizing ? summary : progress + "%"}</span>}
        </button>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content aria-label={title} align="end" sideOffset={16} collisionPadding={12}
          className="z-[100] flex max-h-[min(640px,var(--radix-popover-content-available-height))] w-[min(392px,calc(100vw-24px))] flex-col overflow-hidden rounded-xl border border-[var(--yj-border-subtle)] bg-[var(--yj-panel-bg)] text-[13px] leading-5 text-[var(--yj-text-strong)] [box-shadow:var(--yj-shadow-raised)]">
          <div className="flex shrink-0 items-center justify-between border-b border-[var(--yj-border-subtle)] py-2.5 pl-5 pr-3">
            <h2 className="text-[16px] font-semibold">{title}</h2>
            <Popover.Close className="grid h-9 w-9 place-items-center rounded-md text-fg-muted hover:bg-canvas-inset focus-visible:ring-2 focus-visible:ring-accent-emphasis" aria-label={t('common.closea1f5fe', { p0: title })}>
              <X size={18} aria-hidden="true" />
            </Popover.Close>
          </div>
          <UploadProgressDetails />
          <div className="shrink-0 border-t border-[var(--yj-border-subtle)] px-5 py-4 [@media(max-height:600px)]:py-3">
            <p className="mb-3 flex items-start gap-2 text-xs leading-5 text-fg-muted [@media(max-height:440px)]:hidden">
              <Info size={14} className="mt-[3px] shrink-0" aria-hidden="true" />
              {t('uploadExperience.navigationHint')}
            </p>
            <Popover.Close asChild>
              <Link href="/data" className="flex h-10 items-center justify-center gap-2 rounded-md bg-accent-subtle text-[14px] font-semibold text-accent-fg hover:underline focus-visible:ring-2 focus-visible:ring-accent-emphasis">
                {t('uploadExperience.openDataCenter')} <ArrowRight size={14} aria-hidden="true" />
              </Link>
            </Popover.Close>
          </div>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}

function useUploadProgress() {
  const { activeUpload, queuedUploads = [], retries = {} } = useUpload();
  const batch = activeUpload?.status === 'uploading' || activeUpload?.status === 'canceling' ? activeUpload : null;
  const retrying = Object.entries(retries).filter(([, file]) => file.status === 'uploading');
  return { batch, queuedUploads, retrying };
}

export function UploadProgressDetails() {
  const t = useText();
  const { batch, queuedUploads, retrying } = useUploadProgress();
  return (
    <div className="min-h-0 divide-y divide-[var(--yj-border-subtle)] overflow-y-auto overscroll-contain px-5 [&>section]:py-4 [@media(max-height:600px)]:[&>section]:py-3">
      {batch && <section>
        <div className="mb-3 flex items-center justify-between gap-2">
          <h3 className="flex items-center gap-2 text-[14px] font-semibold">
            <UploadCloud size={17} className="text-accent-fg" aria-hidden="true" />
            {batch.status === 'canceling' ? t('data.canceling733d8c') : t('data.uploadingf8d6e4')}
          </h3>
          <span className="text-[18px] font-semibold tabular-nums text-accent-fg">{batch.progress === 100 ? t('uploadExperience.processing') : batch.progress + '%'}</span>
        </div>
        <ul className="space-y-2.5">
          {batch.files.length ? batch.files.map(file => <FileProgress key={file.fileId} {...file} />)
            : [batch.read1Name, batch.read2Name].map((name, index) => name && <li key={index} className="[overflow-wrap:anywhere]">{name}</li>)}
        </ul>
      </section>}
      {retrying.length > 0 && <section>
        <h3 className="mb-3 flex items-center gap-2 text-[14px] font-semibold">
          <RefreshCw size={16} className="text-accent-fg" aria-hidden="true" />
          {t('uploadExperience.retrying')}
        </h3>
        <ul className="space-y-3">{retrying.map(([id, file]) => <FileProgress key={id} fileId={id} {...file} />)}</ul>
      </section>}
      {batch?.progress === 100 && queuedUploads.length > 0 && <p className="py-2 text-xs text-fg-muted">{t('uploadExperience.afterProcessing')}</p>}
      {queuedUploads.length > 0 && <section>
        <h3 className="mb-3 flex items-center gap-2 text-[14px] font-semibold">
          <Clock3 size={16} className="text-fg-muted" aria-hidden="true" />
          {t('uploadExperience.waiting')}
          <span className="ml-auto text-xs font-medium tabular-nums text-fg-muted">{t('uploadExperience.batchCount', { count: queuedUploads.length })}</span>
        </h3>
        <ol className="space-y-2">
          {queuedUploads.map((item, index) => (
            <li key={item.id} className="flex items-start gap-3 rounded-lg bg-[var(--yj-panel-subtle)] px-3 py-2.5">
              <span className="text-xs font-medium tabular-nums text-fg-muted">{index + 1}.</span>
              <div className="min-w-0 space-y-1 [overflow-wrap:anywhere]">
                {item.fileNames.map((name, i) => <p key={i}>{name}</p>)}
              </div>
            </li>
          ))}
        </ol>
      </section>}
    </div>
  );
}
