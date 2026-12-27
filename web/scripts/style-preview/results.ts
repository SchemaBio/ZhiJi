export * from '../../src/app/(main)/tasks/[uuid]/result-api';
import type { ResultRowAdjustmentEvent } from '../../src/app/(main)/tasks/[uuid]/result-api';
import type { ResultContext, SNVIndel } from '../../src/app/(main)/tasks/[uuid]/types';
import { previewOncologyResults, previewSNVRows } from './oncology-results';
import { isOncologyResultTab, oncologyReviewTables, type OncologyResultTab } from '../../src/app/(main)/tasks/[uuid]/oncology-results';
import { findPreviewTaskFixture } from './oncology-fixtures';
let regionReadFailure = new URLSearchParams(location.search).get('previewFailure') === 'region';
const genes = ['BRCA1', 'EGFR', 'TP53', 'KRAS', 'PIK3CA', 'BRAF', 'ERBB2', 'ALK'];
const rows = Array.from({ length: 55393 }, (_, i) => ({ id: `demo-snv-${i}`, gene: genes[i % genes.length], chromosome: String(i % 22 + 1), position: 100000 + i * 37, ref: 'A', alt: 'G', variantType: 'SNV', zygosity: 'Heterozygous', transcript: `NM_${String(1000 + i % 50).padStart(6, '0')}`, hgvsc: `c.${i % 600 + 1}A>G`, hgvsp: `p.(Lys${i % 200 + 1}Arg)`, consequence: 'missense_variant', acmgClassification: i % 6 === 0 ? 'Likely_Pathogenic' : 'VUS', acmgCriteria: i % 6 === 0 ? ['PM2', 'PP3'] : [], gnomadAF: 0.0001, clinvarSignificance: i === 0 ? 'Pathogenic/Likely_pathogenic' : 'Uncertain_significance', pinned: i < 3, reported: false, interpretation: '', alleleFrequency: 0.48, depth: 132, annotationValues: { Gene: genes[i % genes.length], Position: String(100000 + i * 37), VAF: '0.48', Depth: '132', GnomAD_AF: '0.0001', ClinVar_Sig: i === 0 ? 'Pathogenic/Likely_pathogenic' : 'Uncertain_significance', GenCC_disease_title: '示例疾病关联 A；示例疾病关联 B', GenCC_moi_title: '常染色体显性', GenCC_moi_curie: 'HP:0000006', GenCC_disease_original_curie: '示例疾病标识 A；示例疾病标识 B' }, automaticAcmg: { score: i % 6 === 0 ? 6 : 2, classification: i % 6 === 0 ? 'Likely_Pathogenic' : 'VUS', criteria: [{ code: 'PM2', strength: 'supporting', source: 'gnomAD' }], pending: ['缺少家系证据'], profile: 'acmg-snv-points-v2' } }));
const columns = ['Gene', 'Chromosome', 'Position', 'VAF', 'Depth', 'GnomAD_AF', 'ClinVar_Sig'];
const oncologySNVRows = new Map<string, SNVIndel[]>();
export function getPreviewSNVRows(taskId: string) {
  const fixture = findPreviewTaskFixture(taskId);
  if (!fixture || new URLSearchParams(location.search).get('previewRows') === 'large') return rows;
  if (!oncologySNVRows.has(taskId)) oncologySNVRows.set(taskId, previewSNVRows(fixture));
  const variants = oncologySNVRows.get(taskId)!;
  for (const variant of variants) variant.focused = readPreviewMark(taskId, 'snv-indel', variant.id, 'focused');
  return variants;
}
export const getSNVIndels = async (taskId: string, state: any, _signal?: AbortSignal, locateRowId?: string) => {
  let filtered = getPreviewSNVRows(taskId).filter(row => !state.searchQuery ||
    [row.gene, row.chromosome + ':' + row.position, row.hgvsc, row.hgvsp].some(value => value.toLowerCase().includes(state.searchQuery.toLowerCase())));
  if (state.filters.acmgClassification) filtered = filtered.filter(row => row.acmgClassification === state.filters.acmgClassification);
  for (const filter of state.columnFilters || []) filtered = filtered.filter(row => { const value = row.annotationValues?.[filter.column] ?? row[filter.column]; return filter.operator === 'equals' ? String(value).replace(/^chr/i, '') === String(filter.value).replace(/^chr/i, '') : filter.operator === 'contains' ? String(value).includes(filter.value) : filter.operator === 'lte' ? Number(value) <= Number(filter.value) : true; });
  if (state.sortColumn) filtered.sort((a, b) => String(a[state.sortColumn] ?? '').localeCompare(String(b[state.sortColumn] ?? ''), undefined, { numeric: true }) * (state.sortDirection === 'desc' ? -1 : 1));
  const index = locateRowId ? filtered.findIndex(row => row.id === locateRowId) : -1;
  const page = index < 0 ? state.page : Math.floor(index / state.pageSize) + 1;
  return { data: filtered.slice((page - 1) * state.pageSize, page * state.pageSize), total: filtered.length, page, pageSize: state.pageSize, columns, columnTypes: { Gene: 'text', Position: 'number', VAF: 'number', Depth: 'number', GnomAD_AF: 'number' } };
};
export const getGeneLists = async () => [];
type PreviewReviewTable = OncologyResultTab | 'snv-indel';

function reviewHistoryKey(taskId: string, tab: string, rowId: string) {
  return 'zhiji-preview:oncology-review-history:' + JSON.stringify([taskId, tab, rowId]);
}
function readReviewHistory(key: string): ResultRowAdjustmentEvent[] {
  try {
    const stored = JSON.parse(localStorage.getItem(key) ?? '[]');
    return Array.isArray(stored) ? stored : [];
  } catch {
    return [];
  }
}
export const getPreviewReviewEvents = (taskId: string, tab: string, rowId: string) =>
  readReviewHistory(reviewHistoryKey(taskId, tab, rowId));
export const getResultRowAdjustmentHistory = async (taskId: string, tab: string, rowId: string) =>
  getPreviewReviewEvents(taskId, tab, rowId);

const seededFocus: Record<string, Partial<Record<PreviewReviewTable, readonly string[]>>> = {
  'preview-task': {
    'snv-indel': ['kr-g12d'], 'cnv-gene': ['cnv-erbb2'], fusion: ['fusion-01'],
    hotspot: ['hot-kr-g12d'], 'cnv-chrom': ['cnv-17q'], germline: ['germline-01'],
  },
  'preview-task-7': { fusion: ['fusion-01'] },
  'preview-task-12': { 'snv-indel': ['pik-h1047r'], 'cnv-gene': ['cnv-erbb2'], hotspot: ['hot-pik-h1047r'] },
};
export function isSeededPreviewFocus(taskId: string, tab: PreviewReviewTable, rowId: string) {
  return seededFocus[taskId]?.[tab]?.includes(rowId) ?? false;
}
function reviewKey(taskId: string, tab: PreviewReviewTable, rowId: string, mark: 'focused' | 'pinned') {
  return 'zhiji-preview:oncology-review:' + JSON.stringify([taskId, tab, rowId, mark]);
}
export function readPreviewMark(taskId: string, tab: PreviewReviewTable, rowId: string, mark: 'focused' | 'pinned') {
  const stored = localStorage.getItem(reviewKey(taskId, tab, rowId, mark));
  return stored === null ? mark === 'focused' && isSeededPreviewFocus(taskId, tab, rowId) : stored === 'true';
}
function saveOncologyMark(taskId: string, tab: string, rowId: string, mark: 'focused' | 'pinned', value: boolean) {
  if (tab !== 'snv-indel' && (!isOncologyResultTab(tab) || !oncologyReviewTables.has(tab))) return;
  const fixture = findPreviewTaskFixture(taskId);
  const available = fixture && (tab === 'snv-indel' ? getPreviewSNVRows(taskId) : previewOncologyResults(fixture)[tab]?.rows);
  if (!available?.some(row => row.id === rowId)) {
    throw new Error('Synthetic result unavailable');
  }
  const key = reviewKey(taskId, tab, rowId, mark);
  const before = readPreviewMark(taskId, tab, rowId, mark);
  if (before === value) return;
  const historyKey = reviewHistoryKey(taskId, tab, rowId);
  const event: ResultRowAdjustmentEvent = {
    id: crypto.randomUUID(), before: { [mark]: before }, after: { [mark]: value },
    reason: mark === 'focused' ? (value ? '关注变异' : '取消关注') : (value ? '手动置顶' : '取消置顶'),
    actor: 'Mock analyst', createdAt: new Date().toISOString(),
  };
  localStorage.setItem(historyKey, JSON.stringify([event, ...readReviewHistory(historyKey)].slice(0, 50)));
  localStorage.setItem(key, String(value));
  window.dispatchEvent(new Event('zhiji:result-adjustment-saved'));
}
export async function getOncologyResultTable(taskUuid: string, tab: OncologyResultTab) {
  const fixture = findPreviewTaskFixture(taskUuid);
  const entry = fixture && previewOncologyResults(fixture)[tab];
  if (entry?.state !== 'ready') throw new Error('Synthetic result unavailable');
  return { rows: oncologyReviewTables.has(tab) ? entry.rows.map(row => ({
    ...row, focused: readPreviewMark(taskUuid, tab, row.id, 'focused'), pinned: readPreviewMark(taskUuid, tab, row.id, 'pinned'),
  })) : entry.rows };
}
export async function getResultContext(taskUuid: string): Promise<ResultContext> {
  const fixture = findPreviewTaskFixture(taskUuid);
  if (!fixture) throw new Error('找不到合成任务');
  const { sample, normalSample, task, genome } = fixture;
  const annotationOnly = task.template === 'vcf2anno';
  const hasDNAQC = !annotationOnly && task.template !== 'rna_fusion';
  const qcMismatch = task.id === 'preview-task-18';
  const depths = [200, 500, 1000, 3000, 10000];
  const coverage = [[0.972, 0.918, 0.786, 0.352, 0.011], [0.903, 0.674, 0.326, 0.038, 0]];
  const members = [{ id: sample.id, role: normalSample ? 'tumor' : 'single', sampleId: sample.id, internalId: sample.internal_id }];
  if (normalSample) members.push({ id: normalSample.id, role: 'normal', sampleId: normalSample.id, internalId: normalSample.internal_id });
  const modules = Object.entries(previewOncologyResults(fixture));
  const oncology = Object.fromEntries(modules.map(([tab, { state, total }]) => [tab, { state, total }]));
  const types: ResultContext['types'] = Object.fromEntries(modules.flatMap(([tab, entry]) => entry.state === 'ready'
    ? [[tab, { total: entry.rows.length, reviewed: entry.rows.filter(row => row.values.review === 'oncologyResults.reviewed').length, focused: isOncologyResultTab(tab) && oncologyReviewTables.has(tab)
      ? entry.rows.filter(row => readPreviewMark(taskUuid, tab, row.id, 'focused')).length : 0 }]]
    : []));
  const variants = getPreviewSNVRows(taskUuid);
  if (task.template !== 'rna_fusion') types['snv-indel'] = {
    total: variants.length, reviewed: variants.filter(row => row.reviewed).length, focused: variants.filter(row => row.focused).length,
  };
  return {
    taskUuid, executionAttemptId: task.attemptId, importStatus: 'success', state: 'ready', version: 'preview-v1',
    reference: { declaredId: genome, available: true }, members, types, oncology,
    ...(normalSample ? { qcPairConcordance: {
      status: qcMismatch ? 'mismatch' : 'match',
      concordance: { value: qcMismatch ? 0.731 : 0.9982, unit: 'fraction' },
      sitesCompared: 1624, method: 'Mock SNP fingerprint',
    } } : {}),
    ...(annotationOnly ? { vcfAnnotation: { preprocessing: {
      input_records: variants.length, normalized_variants: variants.length, excluded_reference_gt: 0,
      excluded_missing_or_partial_gt: 0, excluded_unsupported_type: 0,
    } } } : {}),
    capabilities: [...(task.template === 'rna_fusion' ? [] : ['snv_indel']), ...modules.map(([id]) => id.replaceAll('-', '_')), ...(annotationOnly ? [] : ['qc'])],
    qc: annotationOnly ? [] : members.map((member, index) => ({
      memberId: member.id, memberRole: member.role, sampleId: member.sampleId,
      declaredGender: sample.gender,
      ...(hasDNAQC ? {
        predictedGender: qcMismatch && index === 1 ? (sample.gender === 'male' ? 'female' : 'male') : sample.gender,
        genderComparison: qcMismatch && index === 1 ? 'mismatch' : 'match', sryCutoff: 5,
        contaminationStatus: qcMismatch && index === 1 ? 'warning' : 'pass',
      } : {}),
      metrics: [
        { key: 'totalReads', value: 85000000, source: 'synthetic' },
        ...(hasDNAQC ? [
          { key: 'sryCount', value: (sample.gender === 'male') !== (qcMismatch && index === 1) ? (index === 0 ? 202 : 126) : 0, unit: 'reads', source: 'synthetic' },
          { key: 'averageDepth', value: index === 0 ? 2800 : 1120, unit: 'depth', source: 'synthetic' },
          { key: 'dedupDepth', value: index === 0 ? 2250 : 850, unit: 'depth', source: 'synthetic' },
          { key: 'contaminationRate', value: index === 0 ? 0.0068 : qcMismatch ? 0.071 : 0.0021, unit: 'fraction', source: 'Mock contamination estimate' },
          ...depths.map((depth, depthIndex) => ({ key: 'coverageGte' + depth + 'x', value: coverage[index][depthIndex], unit: 'fraction', source: 'synthetic deduplicated coverage' })),
        ] : []),
        { key: 'mappedReadsFraction', value: 0.98, unit: 'fraction', source: 'synthetic' },
        { key: 'q30Rate', value: 0.9, unit: 'fraction', source: 'synthetic' },
        { key: 'duplicateRate', value: 0.15, unit: 'fraction', source: 'synthetic' },
      ],
    })),
    permissions: { canReview: true, canFocus: true },
  };
}
export const pinVariant = async (taskId: string, table: string, id: string, value: boolean) => {
  const variant = table === 'snv-indel' && getPreviewSNVRows(taskId).find(row => row.id === id);
  if (variant) variant.pinned = value;
  else saveOncologyMark(taskId, table, id, 'pinned', value);
};
export const focusVariant = async (taskId: string, table: string, id: string, value: boolean) => {
  const variant = table === 'snv-indel' && getPreviewSNVRows(taskId).find(row => row.id === id);
  if (variant && !findPreviewTaskFixture(taskId)) variant.focused = value;
  else saveOncologyMark(taskId, table, id, 'focused', value);
};
export const reportVariant = async () => {};
export const saveResultRowAdjustment = async (_task: string, _table: string, id: string, version: number, adjustments: any) => { const row = getPreviewSNVRows(_task).find(row => row.id === id); if (row) Object.assign(row, adjustments, { acmgClassification: adjustments.acmgOverride || row.acmgClassification }); return { adjustment: { version: version + 1, adjustments } }; };
export const exportEffectiveTable = async (_task: string, _table: string, state: any) => ({ blob: new Blob(['Gene,Position\nBRCA1,100000']), filename: 'preview.csv' });

const cnvs = Array.from({ length: 64732 }, (_, i) => ({ id: `demo-cnv-${i}`, chromosome: String(i % 22 + 1), startPosition: 100000 + i * 1000, endPosition: 150000 + i * 1000, length: 50000, type: i % 2 ? 'Amplification' : 'Deletion', copyNumber: i % 2 ? 3 : 1, copyRatio: i % 2 ? 1.5 : 0.5, log2Ratio: i % 2 ? 0.585 : -1, genes: [genes[i % 8]], gene: genes[i % 8], transcript: 'NM_001000', exon: '3–5', ratio: 0.5, confidence: 0.96, confidenceLabel: 'HIGH', pinned: false, reported: false, reviewed: false, annotationValues: {} }));
function cnvPage(total: number, state: any) {
  let filtered = cnvs.slice(0, total);
  for (const filter of state.columnFilters ?? []) {
    if (filter.column === 'Col4') {
      filtered = filtered.filter(row => {
        const value = row.type === 'Amplification' ? 'DUP' : 'DEL';
        const contains = value.toLowerCase().includes(String(filter.value).toLowerCase());
        return filter.operator === 'not_contains' ? !contains : filter.operator === 'contains' ? contains : value === filter.value;
      });
      continue;
    }
    const key = { Chromosome: 'chromosome', Start: 'startPosition', End: 'endPosition' }[filter.column];
    if (key) filtered = filtered.filter(row => filter.operator === 'equals' ? String(row[key]) === filter.value : filter.operator === 'lt' ? Number(row[key]) < Number(filter.value) : filter.operator === 'gt' ? Number(row[key]) > Number(filter.value) : true);
  }
  return { data: filtered.slice((state.page - 1) * state.pageSize, state.page * state.pageSize), total: filtered.length, page: state.page, pageSize: state.pageSize, version: 'preview-v1', columns: ['Chromosome', 'Start', 'End', 'Col4', 'Copy_Ratio'], columnAliases: { Chromosome: ['chromosome'], Start: ['startPosition'], End: ['endPosition'], Col4: ['type'], Copy_Ratio: ['copyRatio'] }, columnTypes: { Col4: 'enum', Copy_Ratio: 'number' } };
}
export const getCNVSegments = async (_task: string, state: any) => {
  if (state.columnFilters?.some((filter: any) => filter.column === 'Start') && new URLSearchParams(location.search).get('previewFailure') === 'region') {
    if (regionReadFailure) { regionReadFailure = false; throw new Error('合成预览：区域查询失败'); }
    return { data: [], total: 0, page: state.page, pageSize: state.pageSize, version: 'preview-v1' };
  }
  const page = cnvPage(64732, state); return { ...page, data: page.data.map(({ gene, transcript, exon, ratio, ...segment }) => segment) }; };
export const getCNVExons = async (_task: string, state: any) => cnvPage(18414, state);

export const saveCNVAssessment = async (_task: string, _type: string, id: string, assessment: any, version = 0) => { const saved = { ...assessment, cnvId: id, isUserModified: true, updatedAt: new Date().toISOString(), adjustmentVersion: version + 1 }; const row = cnvs.find(row => row.id === id); if (row) Object.assign(row, { assessment: saved }); return saved; };

const mitochondrialRows = [0.15, 0.55, 0.9].map((heteroplasmy, i) => ({ id: `demo-mt-${i}`, position: 3243 + i * 100, ref: 'A', alt: 'G', gene: 'MT-TL1', heteroplasmy, pathogenicity: i === 0 ? 'VUS' : 'Likely_Pathogenic', associatedDisease: '合成示例疾病关联，用于布局检查', haplogroup: '示例单倍群', pinned: false, reported: false, annotationValues: {} }));
export const getMitochondrialVariants = async (_task: string, state: any) => syntheticPage(mitochondrialRows, state);

const reviewStatus = { pinned: false, reported: false, annotationValues: {} };
const strRows = ['Normal', 'Premutation', 'FullMutation'].map((status, i) => ({ ...reviewStatus, id: `demo-str-${i}`, gene: ['HTT', 'FMR1', 'DMPK'][i], transcript: 'NM_000000', locus: `合成位点 ${i + 1}`, repeatUnit: 'CAG', repeatCount: [20, 60, 100][i], normalRangeMin: 5, normalRangeMax: 35, status }));
const meiRows = ['LINE1', 'Alu', 'SVA'].map((meiType, i) => ({ ...reviewStatus, id: `demo-mei-${i}`, chromosome: String(i + 1), position: 200000 + i * 10000, meiType, insertionType: 'insertion', strand: '+', length: 300, gene: genes[i], transcript: 'NM_000000', impact: 'intronic', zygosity: 'Heterozygous', supportingReads: 25, totalReads: 100, frequency: 0.0001, acmgClassification: 'VUS', diseaseAssociation: '合成示例疾病关联' }));
const updRows = ['Isodisomy', 'Heterodisomy', 'Unknown'].map((type, i) => ({ ...reviewStatus, id: `demo-upd-${i}`, chromosome: String(i + 1), startPosition: 100000, endPosition: 5100000, length: 5000000, type, genes: genes.slice(0, i + 1), parentOfOrigin: ['Maternal', 'Paternal', 'Unknown'][i] }));
const rohRows = [80, 95, 100].map((homozygosity, i) => ({ ...reviewStatus, id: `demo-roh-${i}`, chromosome: String(i + 1), startPosition: 100000, endPosition: 5100000, length: 5000000, sizeMb: 5, variantCount: 100 + i, homozygosity, genes: genes.slice(0, i + 1) }));
function syntheticPage(rows: any[], state: any) {
  let filtered = rows.filter(row => !state.searchQuery || Object.values(row).join(' ').toLowerCase().includes(state.searchQuery.toLowerCase()));
  for (const [key, value] of Object.entries(state.filters ?? {})) if (value) filtered = filtered.filter(row => row[key] === value);
  return { data: filtered.slice((state.page - 1) * state.pageSize, state.page * state.pageSize), total: filtered.length, page: state.page, pageSize: state.pageSize, columns: [] };
}
export const getSTRs = async (_task: string, state: any) => syntheticPage(strRows, state);
export const getMEIs = async (_task: string, state: any) => syntheticPage(meiRows, state);
export const getUPDRegions = async (_task: string, state: any) => syntheticPage(updRows, state);
export const getROHRegions = async (_task: string, state: any) => syntheticPage(rohRows, state);

let evidenceMode: 'ready' | 'unavailable' | 'failed' = 'ready';
export function previewEvidence(mode: typeof evidenceMode) { evidenceMode = mode; }
const evidenceURL = (filename: string) => new URL(`../../.gotmp/style-preview-evidence/${filename}`, import.meta.url).href;
export const getIGVSession = async (taskUuid: string) => {
  if (evidenceMode === 'failed') { evidenceMode = 'ready'; throw new Error('合成预览：测序证据读取失败，可刷新重试'); }
  return { taskUuid, executionAttemptId: 'preview-attempt', version: 'preview-v1', available: evidenceMode === 'ready', reason: evidenceMode === 'unavailable' ? '合成预览：当前执行未提供测序证据' : undefined,
    reference: { id: 'synthetic-preview', available: true, fastaURL: evidenceURL('reference.fa'), indexURL: evidenceURL('reference.fa.fai'), geneTrackURL: evidenceURL('genes.gff3') },
    tracks: evidenceMode === 'ready' ? [{ id: 'synthetic-cnr', name: '合成 CNR 信号', type: 'annotation', format: 'cnr', hasIndex: false, available: true }] : [] };
};
export const getIGVTrackURLs = async (_task: string, _version: string, ids: string[]) => ({ expiresAt: new Date(Date.now() + 600000).toISOString(), tracks: ids.map(id => ({ id, url: evidenceURL('signals.cnr') })) });
