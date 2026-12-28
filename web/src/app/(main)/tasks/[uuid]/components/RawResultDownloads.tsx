'use client';
import { errorText } from '@/i18n/errors';
import { useText } from '@/i18n/useText';
import type { TextTranslator } from '@/i18n/text';
import { ActionButton as Button } from '@/components/shared/ActionButton';
import * as React from 'react';
import { AppModal } from '@/components/shared';
import { Download, FileArchive, HardDrive, Coins, Clock3, AlertTriangle } from 'lucide-react';
import { getRuntimeBackendFlavor } from '@/lib/runtime-config';
import { api } from '@/lib/api';
import { OmittedOutputs } from './OmittedOutputs';
import { SelfHostedResultDownloads } from './SelfHostedResultDownloads';
import { DownloadProtectionStatus, type ProtectedDownloadGrant } from './DownloadProtectionStatus';

interface DownloadFile { id: string; filename: string; size_bytes: number; credits: number; role?: string }
interface Catalog { download_protection_enabled?: boolean; bam_expires_at?: string; bam_retention_days?: number; bam_status?: string; attempt_id: string; zip_status: string; zip_error?: string; zip?: DownloadFile; bams: DownloadFile[]; missing: string[] }
interface Quote extends ProtectedDownloadGrant { protection_planned?: boolean; id: string; kind: string; filename: string; file_id?: string; size_bytes: number; credits: number; charged_at?: string; expires_at?: string }
interface Issued { file_id?: string; kind?: string; id: string; url: string; filename: string; credits_charged: number; expires_at: string; grant_expires_at: string; refresh_after: string; remaining_issues: number; traffic_limit_bps: number; ip_bound: boolean }

function formatSize(bytes: number, t: TextTranslator) {
  const unit = bytes >= 1e9 ? 3 : bytes >= 1e6 ? 2 : bytes >= 1e3 ? 1 : 0;
  const value = (bytes / 1000 ** unit).toLocaleString(t.locale, { maximumFractionDigits: 3 });
  return value + ' ' + ['B', 'KB', 'MB', 'GB'][unit];
}

function waitForPoll(signal: AbortSignal) {
  return new Promise<void>(resolve => {
    const finish = () => {
      window.clearTimeout(timer);
      signal.removeEventListener('abort', finish);
      resolve();
    };
    const timer = window.setTimeout(finish, 5000);
    signal.addEventListener('abort', finish, { once: true });
  });
}

export function RawResultDownloads({ taskId, template }: { taskId: string; template?: string }) {
  return getRuntimeBackendFlavor() === 'cuttlefish'
    ? <ChargedResultDownloads key={taskId} taskId={taskId} template={template} />
    : <SelfHostedResultDownloads taskId={taskId} />;
}

type Confirmation = { type: 'zip'; attempt: string; credits: number; quote?: Quote }
  | { type: 'existing' | 'bam'; quote: Quote };

function ChargedResultDownloads({ taskId, template }: { taskId: string; template?: string }) {
  const t = useText();
  const isVCF = template === 'vcf2anno';
  const base = `/v1/tasks/${encodeURIComponent(taskId)}/downloads`;
  const [catalog, setCatalog] = React.useState<Catalog | null>(null);
  const [catalogError, setCatalogError] = React.useState('');
  const [activeError, setActiveError] = React.useState('');
  const [error, setError] = React.useState('');
  const [confirmation, setConfirmation] = React.useState<Confirmation | null>(null);
  const [retryIssue, setRetryIssue] = React.useState(false);
  const [phase, setPhase] = React.useState<'preparing' | 'issuing' | 'requesting' | null>(null);
  const operation = React.useRef<AbortController | null>(null);
  const busy = phase !== null;
  const preparing = phase === 'preparing';
  const quote = confirmation?.quote;
  const [issued, setIssued] = React.useState<Issued | null>(null);
  const [linkOpen, setLinkOpen] = React.useState(false);
  const [copied, setCopied] = React.useState(false);
  const [active, setActive] = React.useState<Quote[]>([]);
  const [now, setNow] = React.useState(Date.now);
  const [retry, setRetry] = React.useState(0);
  const catalogVersion = React.useRef(0);

  const reloadActive = React.useCallback(async () => {
    try {
      const rows = await api.get<Quote[]>(`${base}/active`);
      setActive(rows.filter(item => !isVCF || item.kind === 'zip'));
      setActiveError('');
    } catch (cause) { setActiveError(errorText(cause, t)); }
  }, [base, isVCF, t]);

  React.useEffect(() => {
    void reloadActive();
    const timer = window.setInterval(reloadActive, 15000);
    return () => window.clearInterval(timer);
  }, [reloadActive]);

  React.useEffect(() => () => operation.current?.abort(), []);
  React.useEffect(() => {
    if (!issued && !catalog?.bam_expires_at) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [issued, catalog?.bam_expires_at]);

  const bamExpired = !!catalog && (['expired', 'cleanup_pending', 'deleted'].includes(catalog.bam_status || '')
    || (!!catalog.bam_expires_at && Date.parse(catalog.bam_expires_at) <= now));
  const hasCatalog = !!catalog;
  const poll = catalog?.zip_status === 'building' || (bamExpired && catalog?.bam_status !== 'deleted');
  React.useEffect(() => {
    // During a confirmed ZIP request the preparation loop owns the catalog.
    if (preparing) return;
    const version = catalogVersion.current;
    let disposed = false;
    let pending = false;
    const load = async () => {
      if (pending || disposed || version !== catalogVersion.current) return;
      pending = true;
      try {
        const next = await api.get<Catalog>(base);
        if (!disposed && version === catalogVersion.current) {
          setCatalog(next);
          setCatalogError('');
        }
      } catch (cause) {
        if (!disposed && version === catalogVersion.current) setCatalogError(errorText(cause, t));
      } finally { pending = false; }
    };
    if (!hasCatalog) void load();
    const timer = poll ? window.setInterval(load, 5000) : undefined;
    return () => { disposed = true; window.clearInterval(timer); };
  }, [base, hasCatalog, poll, preparing, retry, t]);

  const issuedProtection = active.find(item => item.id === issued?.id);
  const issuanceBlocked = !!issuedProtection?.protection_version && issuedProtection.issuance_state !== 'active';
  const zipCredits = catalog?.zip?.credits ?? 1;
  const zipTitle = isVCF ? t('vcfDownloads.title') : t('tasks.rawResultsZip7e2a74');
  const showBam = !isVCF && catalog && catalog.bam_status !== 'not_provided';
  const bams = showBam && !bamExpired ? catalog.bams : [];

  const finish = (controller: AbortController) => {
    if (operation.current === controller) {
      operation.current = null;
      setPhase(null);
    }
  };
  const request = async (kind: 'zip' | 'bam', file?: DownloadFile) => {
    if (operation.current || !catalog || (kind === 'bam' && !file)) return;
    setError('');
    setCopied(false);
    if (issued && !issuanceBlocked && issued.kind === kind && Date.parse(issued.grant_expires_at) > Date.now()
      && (kind === 'zip' || (issued.file_id ? issued.file_id === file?.id : issued.filename === file?.filename))) {
      setLinkOpen(true);
      return;
    }
    if (kind === 'zip') {
      setConfirmation({ type: 'zip', attempt: catalog.attempt_id, credits: zipCredits });
      return;
    }
    const controller = operation.current = new AbortController();
    setPhase('requesting');
    try {
      const next = await api.post<Quote>(`${base}/quote`, { kind, file_id: file?.id });
      if (!controller.signal.aborted) setConfirmation({ type: 'bam', quote: next });
    } catch (cause) {
      if (!controller.signal.aborted) setError(errorText(cause, t));
    } finally { finish(controller); }
  };

  const closeConfirmation = () => {
    if (operation.current) {
      if (!preparing) return;
      operation.current.abort();
      finish(operation.current);
    }
    setConfirmation(null);
    setRetryIssue(false);
    setError('');
  };

  const confirm = async () => {
    if (!confirmation || operation.current) return;
    const controller = operation.current = new AbortController();
    const { signal } = controller;
    let approved = confirmation.quote;
    setError('');
    try {
      if (confirmation.type === 'zip' && !approved) {
        ++catalogVersion.current;
        setPhase('preparing');
        setCatalogError('');
        const deadline = Date.now() + 16 * 60_000;
        let next = await api.post<Catalog>(`${base}/prepare`, {});
        while (!signal.aborted) {
          setCatalog(next);
          if (next.attempt_id !== confirmation.attempt) {
            setConfirmation(null);
            setError(t('saasDownloads.changed'));
            return;
          }
          if (next.zip_status !== 'building' || Date.now() >= deadline) break;
          await waitForPoll(signal);
          if (signal.aborted) return;
          next = await api.get<Catalog>(base);
        }
        if (signal.aborted) return;
        if (next.zip_status !== 'ready') {
          setError(next.zip_error ? errorText(next.zip_error, t) : t('saasDownloads.incomplete'));
          return;
        }
        const offer = await api.post<Quote>(`${base}/quote`, { kind: 'zip' });
        if (signal.aborted) return;
        setConfirmation({ ...confirmation, quote: offer });
        if (offer.credits !== confirmation.credits) {
          setError(t('saasDownloads.priceChanged'));
          return;
        }
        approved = offer;
      }
      if (!approved) return;
      setPhase('issuing');
      const next = await api.post<Issued>(`${base}/issue`, { quote_id: approved.id });
      if (signal.aborted) return;
      setIssued({ ...next, kind: approved.kind, file_id: approved.file_id });
      setConfirmation(null);
      setRetryIssue(false);
      setNow(Date.now());
      setLinkOpen(true);
      void reloadActive();
      if (confirmation.type === 'zip' && Date.parse(next.expires_at) > Date.now()) {
        const link = document.createElement('a');
        link.href = next.url;
        link.download = next.filename;
        link.rel = 'noreferrer noopener';
        link.click();
      }
    } catch (cause) {
      // Retry issuance with the same quote ID, even if the first response was lost.
      const message = errorText(cause, t);
      if (!signal.aborted && approved) setRetryIssue(true);
      if (!signal.aborted) setError(approved ? t('tasks.retryTheSameRequestWithoutPayingAgain7889a5', { p0: message }) : message);
    } finally { finish(controller); }
  };

  const refreshIssued = async () => {
    if (!issued || operation.current || issuanceBlocked) return;
    const controller = operation.current = new AbortController();
    setPhase('requesting');
    setError('');
    try {
      const next = await api.post<Issued>(`${base}/issue`, { quote_id: issued.id });
      if (!controller.signal.aborted) {
        setIssued({ ...next, kind: issued.kind, file_id: issued.file_id });
        setCopied(false);
        setNow(Date.now());
      }
    } catch (cause) { setError(errorText(cause, t)); }
    finally { finish(controller); }
  };

  const zip = catalog?.zip_status === 'ready' ? catalog.zip : undefined;
  const zipStatus = catalog?.zip_status === 'ready' ? 'ready' : catalog?.zip_status === 'building' ? 'building'
    : catalog?.zip_status === 'failed' || catalog?.zip_error ? 'failed' : 'idle';
  const cost = quote?.credits ?? (confirmation?.type === 'zip' ? confirmation.credits : zipCredits);
  const selected = quote ?? zip;
  const roleLabel = (role: string) => role.toLowerCase() === 'tumor' ? t('oncologyResults.tumorSample')
    : role.toLowerCase() === 'normal' ? t('oncologyResults.normalSample') : role;
  const linkExpired = !!issued && Date.parse(issued.expires_at) <= now;
  const grantExpired = !!issued && Date.parse(issued.grant_expires_at) <= now;
  const refreshSeconds = issued ? Math.max(0, Math.ceil((Date.parse(issued.refresh_after) - now) / 1000)) : 0;
  return <section className="space-y-4" aria-label={t("tasks.archivedFileDownloadse08d1b")}>
    <div className="flex flex-wrap items-start justify-between gap-2">
      <div><h3 className="text-base font-semibold text-fg-default">{t("tasks.downloadArchivedFiles21d22a")}</h3><p className="mt-1 text-xs text-fg-muted">{t("tasks.reviewTheCostBeforeConfirmingALinkc7e48c")}</p></div>
      <span className="inline-flex items-center gap-1 rounded-full bg-accent-subtle px-3 py-1 text-xs text-accent-fg"><Clock3 className="h-3 w-3"/>{t("tasks.requestValidUpToHoursFreeLink08bdf4")}</span>
    </div>
    {activeError && <p role="alert" className="rounded-lg bg-danger-subtle p-3 text-sm text-danger-fg">{activeError}</p>}
    {catalogError && <div role="alert" className="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-danger-subtle p-3 text-sm text-danger-fg">
      {catalogError}
      <Button action="retry" permission={null} size="small" onClick={() => { setCatalog(null); setCatalogError(''); setRetry(value => value + 1); }}>{t('oncologyResults.retry')}</Button>
    </div>}
    {error && !confirmation && !linkOpen && <p role="alert" className="rounded-lg bg-danger-subtle p-3 text-sm text-danger-fg">{error}</p>}
    {!!active.length && <details open className="yj-panel p-4 text-sm">
      <summary className="cursor-pointer font-medium">{t('tasks.existingRequestRetrievingAPaidLinkIncurs83fe7c')}</summary>
      <div className="mt-3 space-y-2">{active.map(item => {
        const bam = bams.find(file => file.id === item.file_id);
        const blocked = !!item.protection_version && !['active', 'rebind_wait'].includes(item.issuance_state || '');
        return <div key={item.id} className="rounded-lg bg-canvas-subtle p-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="min-w-0">
              <p className="break-all font-medium">{item.filename}</p>
              {item.expires_at && <p className="mt-1 text-xs text-fg-muted">{t('tasks.requestDeadline3d4137')}{new Date(item.expires_at).toLocaleString(t.locale)}</p>}
            </div>
            <Button size="small" variant="secondary" disabled={busy || blocked}
              onClick={() => { setError(''); setCopied(false); setConfirmation({ type: 'existing', quote: item }); }}>
              {item.charged_at ? t('tasks.retrievePaidLink2b6fc5') : t('tasks.continueOriginalRequest6993b2')}
            </Button>
          </div>
          <DownloadProtectionStatus taskId={taskId} grant={item} onUpdated={reloadActive}
            onRepurchase={item.kind === 'zip' || bam ? () => void request(item.kind as 'bam' | 'zip', bam) : undefined} />
        </div>;
      })}</div>
    </details>}
    <div className={`grid gap-4 ${showBam ? 'lg:grid-cols-2' : ''}`}>
      <article className="yj-panel flex min-w-0 flex-col p-4 sm:p-5">
        <div className="mb-4 flex items-start justify-between gap-3">
          <div className="flex items-start gap-3">
            <div className="rounded-lg bg-accent-subtle p-2.5 text-accent-fg"><FileArchive className="h-5 w-5" /></div>
            <div><h4 className="font-semibold">{zipTitle}</h4>
              <p className="mt-0.5 text-xs text-fg-muted">{isVCF ? t('vcfDownloads.subtitle') : t('tasks.vcfAndOriginalAnalysisReports6bb2b7')}</p>
            </div>
          </div>
          <div className="text-right">
            <p className="text-xl font-semibold text-accent-fg">{zipCredits} <span className="text-xs font-normal">{t('pipeline.creditsb3e265')}</span></p>
            <p className="text-[11px] text-fg-muted">{t('tasks.perNewRequestf7fbd7')}</p>
          </div>
        </div>
        {catalog && <div aria-live="polite" className="mb-4 flex flex-wrap items-center gap-2 rounded-lg bg-canvas-subtle p-3 text-xs">
          <span className={`inline-flex items-center gap-1.5 rounded-full px-2 py-1 font-medium ${zipStatus === 'ready'
            ? 'bg-success-subtle text-success-fg' : zipStatus === 'failed' ? 'bg-danger-subtle text-danger-fg' : 'bg-accent-subtle text-accent-fg'}`}>
            {zipStatus === 'building' && <Clock3 className="h-3 w-3" />}{t(`saasDownloads.${zipStatus}`)}
          </span>
          {zip && <><span className="min-w-0 flex-1 break-all font-medium">{zip.filename}</span>
            <span className="tabular-nums text-fg-muted">{formatSize(zip.size_bytes, t)}</span></>}
        </div>}
        <div className="text-sm leading-6 text-fg-muted">
          {isVCF ? <ul className="grid list-disc gap-x-6 gap-y-1 pl-5 sm:grid-cols-2">
            {['normalized', 'annotated', 'report', 'statistics', 'sex', 'summary'].map(key => <li key={key}>{t(`vcfDownloads.${key}`)}</li>)}
          </ul> : <p>{t('tasks.somaticZipContents')}</p>}
          <p className="mt-2 text-xs">{t('tasks.onlyArchivedFilesFromThisExecutionExcludesb58697')}</p>
          <OmittedOutputs missing={catalog?.missing} />
        </div>
        {!confirmation && catalog?.zip_error && <p role="alert" className="mt-3 text-xs text-danger-fg">{errorText(catalog.zip_error, t)}</p>}
        <div className="mt-5 border-t border-border-subtle pt-4">
          <Button action="download" variant="primary" className="w-full" disabled={busy || !catalog} onClick={() => void request('zip')}>
            {!catalog ? t('tasks.readingDownloadInformationb590b7') : preparing ? t('tasks.preparingZipeca113')
              : zipCredits === 1 ? t('tasks.downloadOriginalZipCredit11f74e') : t('saasDownloads.download', { p0: String(zipCredits) })}
          </Button>
          <p className="mt-2 text-center text-xs leading-5 text-fg-muted">{t('saasDownloads.zipHint')}</p>
        </div>
      </article>
      {showBam && <article className="yj-panel flex min-w-0 flex-col p-4 sm:p-5">
        <div className="mb-4 flex items-start justify-between gap-3">
          <div className="flex items-start gap-3">
            <div className="rounded-lg bg-canvas-subtle p-2.5 text-accent-fg"><HardDrive className="h-5 w-5" /></div>
            <div><h4 className="font-semibold">{t('tasks.deduplicatedBambf8124')}</h4>
              <p className="mt-0.5 text-xs text-fg-muted">{t('tasks.requestObjectStorageDownloadLink3c0ebb')}</p>
            </div>
          </div>
          <div className="shrink-0 text-right">
            <p className="text-xl font-semibold text-accent-fg">1 <span className="text-xs font-normal">{t('tasks.creditsGba435e1')}</span></p>
            <p className="text-[11px] text-fg-muted">{t('tasks.roundedUp7a59c9')}</p>
          </div>
        </div>
        <div className="flex-1 space-y-3">
          {bams.map(file => <div key={file.id} className="rounded-lg border border-border-default p-3">
            <p className="break-all text-sm font-medium">
              {file.role && <span className="mr-2 inline-block rounded bg-accent-subtle px-1.5 py-0.5 text-xs text-accent-fg">{roleLabel(file.role)}</span>}
              {file.filename}
            </p>
            <div className="mt-2 flex flex-wrap items-center justify-between gap-2">
              <div className="text-sm tabular-nums" title={file.size_bytes.toLocaleString(t.locale) + t('tasks.bytes4641f3')}>
                {formatSize(file.size_bytes, t)} <span className="ml-2 font-semibold text-accent-fg">{t('pipeline.credits0193ac', { p0: String(file.credits) })}</span>
              </div>
              <Button action="download" variant="primary" size="small" disabled={busy} onClick={() => void request('bam', file)}>{t('tasks.requestBamLink382f61')}</Button>
            </div>
          </div>)}
          {!bams.length && <p className="rounded-lg bg-canvas-subtle p-4 text-sm text-fg-muted">
            {catalog.bam_status === 'deleted' ? t('tasks.expiredBamAndIndexFilesHaveBeen23c958') : bamExpired
              ? t('tasks.bamRetentionExpiredDownloadingAndReadReview397612') : t('tasks.noDownloadableBamArchivedForThisExecution0a8b70')}
          </p>}
        </div>
        {!!bams.length && <>
          <div role="note" className="mt-3 flex items-start gap-2 rounded-lg bg-amber-50 p-3 text-xs leading-5 text-amber-950 dark:bg-amber-950/30 dark:text-amber-100">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <div><p className="font-medium">{catalog.bam_expires_at
              ? t('tasks.bamRetentionEnds10438f') + new Date(catalog.bam_expires_at).toLocaleString(t.locale)
              : t('saasDownloads.retention', { p0: String(catalog.bam_retention_days ?? 7) })}</p>{t('saasDownloads.backup')}</div>
          </div>
          <details className="mt-3 text-xs leading-5 text-fg-muted">
            <summary className="cursor-pointer font-medium text-fg-default">{t('tasks.costFileBytesRoundedUp72498f')}</summary>
            <p>{t('tasks.forExampleGbCostsCreditsTheServer5c5898')}</p>
            <p>{catalog.download_protection_enabled ? t('downloadProtection.policy') : t('tasks.downloadDirectlyFromObjectStorageWithoutIpae48b2')}</p>
          </details>
        </>}
      </article>}
    </div>
    <div className="flex items-start gap-2 rounded-lg bg-canvas-subtle px-4 py-3 text-xs leading-5 text-fg-muted"><Coins className="mt-0.5 h-4 w-4 shrink-0"/><p><strong className="text-fg-default">{t("tasks.chargeTiming232cba")}</strong>{t("tasks.confirmationChargesAndIssuesTheLinkCanceling9df320")}</p></div>
    {issued && !grantExpired && <Button className="max-w-full whitespace-normal break-all" variant="secondary" onClick={() => setLinkOpen(true)}>{t("uploadExperience.showDownload", { p0: issued.filename })}</Button>}
    {issued&&<AppModal open={linkOpen} onOpenChange={open => { setLinkOpen(open); setError(''); }} title={t("uploadExperience.downloadReady")} size="large"><div role="status" aria-live="polite" className="rounded-xl border border-success-muted bg-success-subtle p-4">
      <p className="break-all text-sm font-medium">{t("tasks.downloadLinkReady4c818d")}{issued.filename}</p>
      <div className="mt-2 flex flex-wrap gap-x-6 gap-y-1 text-xs text-fg-muted"><span>{t("tasks.requestCost396221")}{issued.credits_charged} {t("billing.creditse6d317")}</span><span>{t("tasks.linkExpiresf23884")}{new Date(issued.expires_at).toLocaleString(t.locale)}</span><span>{t("tasks.requestDeadline3d4137")}{new Date(issued.grant_expires_at).toLocaleString(t.locale)}</span><span>{t("tasks.perRequestRateLimit41dbdf")}{issued.traffic_limit_bps / 8 / 1024 / 1024} {t("tasks.mibSRemainingLinkIssuances846a23")}{issued.remaining_issues} {t("tasks.label793578")}</span></div>
      <div className="mt-3 flex flex-wrap items-center gap-2">
        {!issuanceBlocked && !linkExpired && !grantExpired ? <a href={issued.url} download={issued.filename} rel="noreferrer noopener" className="inline-flex h-8 items-center gap-1.5 whitespace-nowrap rounded-md bg-accent-emphasis px-3 text-sm text-fg-on-emphasis"><Download className="h-4 w-4"/>{t("tasks.downloadResume94a53a")}</a> : <span className="text-sm">{grantExpired ? t("tasks.requestExpired7b97fe") : t("tasks.linkExpiredRefreshFree826119")}</span>}
        <Button action="copy" size="small" variant="secondary" disabled={issuanceBlocked || linkExpired || grantExpired} className="whitespace-nowrap"  onClick={async () => {
          try { await navigator.clipboard.writeText(issued.url); setCopied(true); setError(''); }
          catch { setError(t('tasks.copyFailedAllowClipboardAccesscdac42')); }
        }}>{copied?t("tasks.linkCopiedc66304"):t("tasks.copyDownloadLink79a65e")}</Button>
        <Button size="small" variant="secondary" disabled={busy || issuanceBlocked || grantExpired || refreshSeconds > 0 || issued.remaining_issues <= 0} onClick={()=>void refreshIssued()}>{refreshSeconds > 0 ? t("tasks.refreshAvailableInSecondscffaf7", {p0: String(refreshSeconds)}) : t("tasks.refreshLinkFree0912d2")}</Button>
        <span className="text-xs text-fg-muted">{t("tasks.refreshDoesNotExtendRequestValidityResume92d40a")}</span>
      </div>
      {error && <p role="alert" className="mt-2 text-sm text-danger-fg">{error}</p>}
    </div></AppModal>}
    <AppModal open={!!confirmation} onOpenChange={open => { if (!open) closeConfirmation(); }}
      title={quote?.charged_at ? t('tasks.retrieveExistingDownloadLink7e9525') : t('tasks.confirmDownloadCost458ee4')}
      size="small" closeOnEscape={!busy || preparing} closeOnOverlayClick={!busy}
      footer={<>
        <Button variant="secondary" disabled={busy && !preparing} onClick={closeConfirmation}>
          {preparing ? t('saasDownloads.stop') : t('admin.cancel4d0b46')}
        </Button>
        <Button permission={null} variant="primary" loading={busy} onClick={() => void confirm()}>
          {retryIssue ? t('tasks.continueOriginalRequest6993b2') : preparing ? t('tasks.preparingZipeca113') : quote?.charged_at ? t('tasks.retrieveDownloadLinked0404')
            : confirmation?.type === 'zip' ? t('saasDownloads.pay', { p0: String(cost) })
            : t('tasks.payCreditsAndGetLink7efa0c', { p0: String(cost) })}
        </Button>
      </>}>
      <div className="space-y-4 text-sm">
        <p className="break-all font-medium">{selected?.filename || zipTitle}</p>
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-canvas-subtle p-4">
          <span>{selected ? formatSize(selected.size_bytes, t) : t('saasDownloads.' + zipStatus)}</span>
          <strong className="text-xl text-accent-fg">{quote?.charged_at ? t('tasks.noDuplicateCharge10d341') : t('pipeline.credits0193ac', { p0: String(cost) })}</strong>
        </div>
        {quote?.kind === 'bam' && <p className="text-xs text-fg-muted">{t('tasks.actualSize937f87')}{quote.size_bytes.toLocaleString(t.locale)} {t('tasks.bytesCreditPerGbRoundedUpb20477')}</p>}
        {confirmation?.type === 'zip' && <p aria-live="polite" className="text-sm text-accent-fg">
          {preparing ? t('saasDownloads.wait') : t('saasDownloads.zipHint')}
        </p>}
        <div className="space-y-1 text-xs leading-5 text-fg-muted">
          <p>{quote?.charged_at ? t('tasks.originalRequestAlreadyPaidRetrievalKeepsIts88513c') : t('tasks.chargeAndLinkIssuanceFollowConfirmationCanceling5ac9ae')}</p>
          <p>{quote ? (quote.protection_planned || quote.protection_version ? t('downloadProtection.policy') : t('tasks.noIpBindingLinksCanBeRefreshedc75142'))
            : catalog?.download_protection_enabled && t('downloadProtection.policy')}</p>
        </div>
        {error && <p role="alert" className="text-danger-fg">{error}</p>}
      </div>
    </AppModal>
  </section>;
}
