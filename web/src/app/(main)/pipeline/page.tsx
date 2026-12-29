'use client';
import {GenomeTag} from '@/components/shared/GenomeTag';
import { isFamilyAnalysisUnavailable } from '@/lib/analysis-availability';
import { errorText } from '@/i18n/errors';

import { useText } from '@/i18n/useText';
import { translateUI, localizeDisplay, type TextTranslator } from '@/i18n/text';

import { TableActions, TableAction } from '@/components/shared/TableActions';
import { ActionButton as Button, ActionButton } from '@/components/shared/ActionButton';

import {useAuth} from '@/components/providers/AuthProvider';

import * as React from 'react';
import { PageContent } from '@/components/layout';
import { IdCell, AppModal, ConfirmDialog, EmptyState, ModalSectionHeading } from '@/components/shared';
import { DataTable, Input, Select, type Column } from '@schema/ui-kit';
import { Tag } from '@/components/shared/Tag';
import { Loader2, Pause, Play, Search, Workflow } from 'lucide-react';
import { api } from '@/lib/api';
import {readResourcePages} from '@/lib/resource-pages';
import {ResourcePager} from '@/components/shared/ResourcePager';
import { pipelineDisplayName } from '@/lib/builtin-resources';
import { normalizePipeline, type Pipeline, type PipelineBaseType } from '@/lib/pipelines';
import { oncologyPipelineLabel, withOncologyPipelineCatalog } from '@/lib/oncology-pipelines';

type PipelineStatus = 'active' | 'inactive';
interface PipelineFormData {
  name: string;
  basePipelineId: string;
  description: string;
}

const EMPTY_FORM: PipelineFormData = { name: '', basePipelineId: '', description: '' };

function baseTypeLabel(baseType: PipelineBaseType, t: TextTranslator) {
  if (baseType === 'wes_single') return t('pipeline.wesSingleSampleAnalysis400a61');
  if (baseType === 'wes_family') return t('pipeline.wesFamilyAnalysise07024');
  return oncologyPipelineLabel(baseType, t);
}

function payload(data: PipelineFormData, status?: PipelineStatus, version = 'v1.0.0') {
  return {
    name: data.name.trim(), base_pipeline_id: data.basePipelineId, version,
    description: data.description.trim(),
    ...(status ? { status } : {}),
  };
}

type BaseOption = { value: string; label: string; disabled?: boolean };

function PipelineFields({ form, setForm, baseOptions }: {
  form: PipelineFormData;
  setForm: React.Dispatch<React.SetStateAction<PipelineFormData>>;
  baseOptions: BaseOption[];
}) {
  const t = useText();
  const change = (field: keyof PipelineFormData, value: string) => {
    setForm((current) => ({ ...current, [field]: value }));
  };

  return <div className="space-y-6">
    <section>
      <ModalSectionHeading icon={<Workflow className="h-4 w-4" />} title={t("pipeline.pipelineInformation7661d4")} />
      <div className="space-y-4">
        <div>
          <label className="mb-1.5 block text-xs font-medium text-fg-muted">{t("pipeline.basePipelined9745b")}</label>
          <Select value={form.basePipelineId} options={baseOptions} onChange={(value) => {
            const basePipelineId = Array.isArray(value) ? value[0] : value;
            change('basePipelineId', basePipelineId);
          }} />
        </div>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div><label className="mb-1.5 block text-xs font-medium text-fg-muted">{t("pipeline.pipelineNameb80393")}</label><Input value={form.name} onChange={(event) => change('name', event.target.value)} placeholder={t("pipeline.enterPipelineNamee9399a")} /></div>
          <div><label className="mb-1.5 block text-xs font-medium text-fg-muted">{t("pipeline.pipelineDescriptiond34441")}</label><Input value={form.description} onChange={(event) => change('description', event.target.value)} placeholder={t("pipeline.describeWhenToUseThisPipeline1444ff")} /></div>
        </div>
      </div>
    </section>
  </div>;
}

function PipelineModal({ open, title, initial, baseOptions, onClose, onSubmit }: {
  open: boolean; title: string; initial: PipelineFormData; baseOptions: BaseOption[];
  onClose: () => void; onSubmit: (data: PipelineFormData) => Promise<void>;
}) {
  const t = useText();
  const [form, setForm] = React.useState(initial);
  const [submitting, setSubmitting] = React.useState(false);
  const [error, setError] = React.useState('');
  React.useEffect(() => { if (open) { setForm(initial); setError(''); } }, [open, initial]);
  const selectableBase = baseOptions.some(option => option.value === form.basePipelineId && !option.disabled);
  const submit = async () => {
    if (!form.name.trim() || !selectableBase || submitting) return;
    setSubmitting(true); setError('');
    try { await onSubmit(form); onClose(); } catch (err) { setError(err instanceof Error ? errorText(err, t) : t("pipeline.unableToSavePipeline972970")); } finally { setSubmitting(false); }
  };
  return <AppModal open={open} onOpenChange={(next) => !next && !submitting && onClose()} title={translateUI(title, t)} size="large" footer={<><Button variant="secondary" onClick={onClose} disabled={submitting}>{t("admin.cancel4d0b46")}</Button><Button loading={submitting} loadingLabel={t("admin.savingd70d42")} action="save" variant="primary" onClick={submit} disabled={!form.name.trim() || !selectableBase || submitting} >{t("pipeline.savePipeline082fa6")}</Button></>}>
    {error && <div className="mb-4 rounded-md border border-danger-muted bg-danger-subtle px-3 py-2 text-sm text-danger-fg">{error}</div>}
    <PipelineFields form={form} setForm={setForm} baseOptions={baseOptions} />
  </AppModal>;
}

function PipelineListPageContent() {
  const t = useText();
  const [search, setSearch] = React.useState('');
 const [page,setPage]=React.useState(1);React.useEffect(()=>setPage(1),[search]);
 const loadController=React.useRef<AbortController|null>(null);
  const [pipelines, setPipelines] = React.useState<Pipeline[]>([]);
  const [error, setError] = React.useState('');
  const [loading, setLoading] = React.useState(true);
  const [creating, setCreating] = React.useState(false);
  const [editing, setEditing] = React.useState<Pipeline | null>(null);
  const [deleting, setDeleting] = React.useState<Pipeline | null>(null);

  const load = React.useCallback(async () => {
 loadController.current?.abort();const controller=new AbortController();loadController.current=controller;
 setLoading(true); setError('');
 try {
      const rows = await readResourcePages<unknown>('/v1/pipelines', {}, controller.signal);
      if (controller.signal.aborted) return;
      setPipelines(withOncologyPipelineCatalog(rows).map(normalizePipeline).filter(item => item.id));
    } catch (err) { if(!controller.signal.aborted)setError(err instanceof Error ? errorText(err, t) : t("pipeline.unableToLoadPipelinesAndAnalysisResources4b9f6c")); }
    finally { if(!controller.signal.aborted)setLoading(false); }
  }, [t]);
  React.useEffect(() => { void load();return()=>loadController.current?.abort(); }, [load]);

  const initialEdit = React.useMemo<PipelineFormData>(() => editing ? {
    name: editing.name, basePipelineId: editing.basePipelineId, description: editing.description,
  } : EMPTY_FORM, [editing]);

  const baseOptions = React.useMemo(() => pipelines.filter(item => item.isBuiltin).map(item => ({
    value: item.id,
    label: pipelineDisplayName(item.id, item.name, t) + (item.planned ? ` · ${t('oncologyWorkflow.planned')}` : ''),
    disabled: item.planned || item.status !== 'active' || !item.resourceAvailable,
  })), [pipelines, t]);
  const initialCreate = React.useMemo(() => ({ ...EMPTY_FORM, basePipelineId: baseOptions.find(item => !item.disabled)?.value ?? '' }), [baseOptions]);
  const editOptions = initialEdit.basePipelineId && !baseOptions.some(item => item.value === initialEdit.basePipelineId)
    ? [...baseOptions, { value: initialEdit.basePipelineId, label: pipelineDisplayName(initialEdit.basePipelineId, initialEdit.basePipelineId, t), disabled: false }]
    : baseOptions;

  const create = async (form: PipelineFormData) => {
    const created = normalizePipeline(await api.post<unknown>('/v1/pipelines', payload(form)));
    setSearch(''); setPage(1);
    setPipelines((items) => [...items.filter((item) => item.isBuiltin), created, ...items.filter((item) => !item.isBuiltin)]);
  };
  const update = async (form: PipelineFormData, pipeline = editing) => {
    if (!pipeline) return;
    const updated = normalizePipeline(await api.put<unknown>(`/v1/pipelines/${encodeURIComponent(pipeline.id)}`, payload(form, pipeline.status, pipeline.version)));
    setPipelines((items) => items.map((item) => item.id === pipeline.id ? updated : item));
  };
  const toggle = async (pipeline: Pipeline) => {
    const form: PipelineFormData = { name: pipeline.name, basePipelineId: pipeline.basePipelineId, description: pipeline.description };
    const status = pipeline.status === 'active' ? 'inactive' : 'active';
    const updated = normalizePipeline(await api.put<unknown>(`/v1/pipelines/${encodeURIComponent(pipeline.id)}`, payload(form, status, pipeline.version)));
    setPipelines((items) => items.map((item) => item.id === pipeline.id ? updated : item));
  };
  const remove = async () => {
    if (!deleting) return;
    await api.delete(`/v1/pipelines/${encodeURIComponent(deleting.id)}`);
    if (filtered.length === (page - 1) * 20 + 1 && page > 1) setPage(page - 1);
    setPipelines((items) => items.filter((item) => item.id !== deleting.id)); setDeleting(null);
  };

  const filtered = pipelines.filter((item) => `${item.id} ${pipelineDisplayName(item.id, item.name, t)} ${item.name} ${item.description}`.toLowerCase().includes(search.trim().toLowerCase()));
  const columns: Column<Pipeline>[] = [
    { id: 'name', header: t("history.pipelineName323a83"), accessor: (row) => <div className="text-left"><div className={`font-medium ${isFamilyAnalysisUnavailable(row) ? "text-fg-muted opacity-50" : "text-fg-default"}`}>{pipelineDisplayName(row.id, row.name, t)}</div>{row.isBuiltin && <div className="mt-0.5 text-xs text-fg-muted">{t("pipeline.systemBuiltInae8da0")}</div>}</div>, width: 210, align: 'left' },
    { id: 'base', header: t("pipeline.basePipeline41689b"), accessor: (row) => <Tag variant="neutral">{baseTypeLabel(row.baseType, t)}</Tag>, width: 150, align: 'center' },
    { id: 'genome', header: t("pipeline.referenceGenome903ba5"), accessor: (row) => <GenomeTag genome={row.referenceGenome}/>, width: 110, align: 'center' },
    { id: 'status', header: t("admin.status62e951"), accessor: (row) => <Tag variant={row.planned || !row.resourceAvailable ? 'warning' : row.status === 'active' && row.resourceAvailable ? 'success' : 'neutral'}>{row.planned ? t("oncologyWorkflow.planned") : !row.resourceAvailable ? t('pipeline.missingResources') : row.status === 'active' ? t("admin.enabledd4e9ca") : t("admin.disabledd989e5")}</Tag>, width: 90, align: 'center' },
    { id: 'id', header: t("pipeline.pipelineId"), accessor: (row) => <IdCell id={row.id} full />, width: 310, align: 'left' },
    { id: 'workflow', header: 'WDL', accessor: row => <span className="font-mono text-xs">{row.wdl || '—'}</span>, width: 180, align: 'left' },
    { id: 'details', header: t('pipeline.resourceDetails'), accessor: row =>
      <span className="block whitespace-normal break-words text-xs text-fg-muted">
        {row.resourceError || (!row.isBuiltin && row.description) || '—'}
      </span>, width: 260, align: 'left' },
    { id: 'actions', header: t("admin.actionsf3ea6d"), accessor: (row) => row.isBuiltin ? <span className="text-xs text-fg-muted">{t("pipeline.readOnlyffc1d0")}</span> : <TableActions>
      <TableAction action="edit" label={t("admin.edita7f814")} disabled={isFamilyAnalysisUnavailable(row)} onClick={() => setEditing(row)} />
      <TableAction permission="pipelines.manage" label={row.status === 'active' ? t("admin.disabledd989e5") : t("admin.enabledd4e9ca")} disabled={isFamilyAnalysisUnavailable(row)} leftIcon={row.status === 'active' ? <Pause /> : <Play />} onClick={() => void toggle(row).catch(err => setError(errorText(err, t)))} />
      <TableAction action="delete" label={t("data.delete3755f5")} tone="danger" disabled={isFamilyAnalysisUnavailable(row)} onClick={() => setDeleting(row)} />
    </TableActions>, width: 224, minWidth: 224, align: 'center', pinned: 'right' },
  ];

  return <PageContent className="yj-page-shell">
    <div className="yj-page-header"><h2 className="yj-page-title">{t("pipeline.pipelineList8414de")}</h2></div>
    <div className="yj-toolbar-panel"><div className="w-full sm:w-64"><Input value={search} onChange={(event) => setSearch(event.target.value)} placeholder={t("pipeline.searchPipelinesa96425")} leftElement={<Search className="h-4 w-4" />} /></div><Button action="add" variant="primary" disabled={loading || !initialCreate.basePipelineId} onClick={() => setCreating(true)}>{t("pipeline.newPipelineeb4246")}</Button></div>
    {error && <div role="alert" className="rounded-md border border-danger-muted bg-danger-subtle px-4 py-3 text-sm text-danger-fg">{error}<ActionButton permission={null} action="retry" variant="ghost" type="button" className="yj-tool-button ml-3" onClick={()=>void load()}>{t("pipeline.retrye2d53a")}</ActionButton></div>}
    {loading ? <div role="status" className="yj-panel flex items-center justify-center gap-2 py-12 text-sm text-fg-muted"><Loader2 className="h-4 w-4 animate-spin" />{t("pipeline.loadingPipelines010e7f")}</div> : filtered.length ? <DataTable data={filtered.slice((page-1)*20,page*20)} columns={localizeDisplay(columns, t)} rowKey="id" density="default" className="yj-data-table right-pinned-actions-table pipeline-center-table" /> : !error && <EmptyState className="yj-panel" icon={<Workflow />} title={search.trim()?t("pipeline.noMatchingPipelinesff529c"):t("pipeline.noAnalysisPipelines7092a3")} description={search.trim()?t("pipeline.adjustYourSearchAndRetryf591c7"):t("pipeline.createOrganizationSpecificPipelinesFromBuiltIn5a5a74")} />}
    <ResourcePager page={page} total={filtered.length} onChange={setPage}/><PipelineModal open={creating} title={t("pipeline.newAnalysisPipeline3debde")} initial={initialCreate} baseOptions={baseOptions} onClose={() => setCreating(false)} onSubmit={create} />
    <PipelineModal open={editing !== null} title={t("pipeline.editAnalysisPipeline7f991e")} initial={initialEdit} baseOptions={editOptions} onClose={() => setEditing(null)} onSubmit={update} />
    <ConfirmDialog open={deleting !== null} onOpenChange={(open) => !open && setDeleting(null)} title={t("data.confirmDeletion3c06ab")} message={t("pipeline.deletePipelineThisCannotBeUndone6191b0", {p0: String(deleting?.name ?? '')})} variant="danger" onConfirm={remove} />
  </PageContent>;
}

export default function PipelineListPage(){const {user,currentOrg}=useAuth();return <PipelineListPageContent key={`${user?.id??""}:${currentOrg?.id??""}`} />;}
