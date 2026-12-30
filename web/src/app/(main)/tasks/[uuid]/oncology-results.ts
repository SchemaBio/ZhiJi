import type { AnalysisTaskDetail, ResultContext, SNVIndel, TabConfig } from './types';

export const SNV_INDEL_LABEL = 'SNV/InDel';

const modules = {
  'cnv-gene': {
    label: 'cnvGene',
    columns: ['gene', 'event', 'scope', 'exonRange', 'affectedExons', 'copies', 'logRatio', 'deltaVsGeneLog2', 'zScore', 'meanDepth', 'qc'],
    optionalColumns: ['transcript', 'cytoband', 'position', 'affectedFraction', 'expectedCn', 'weightSum', 'minorCopies', 'loh', 'tier'],
    filters: ['event', 'scope', 'qc'],
  },
  'cnv-exon': {
    label: 'cnvExon',
    columns: ['gene', 'event', 'scope', 'exonRange', 'affectedExons', 'copies', 'logRatio', 'deltaVsGeneLog2', 'zScore', 'meanDepth', 'qc'],
    optionalColumns: ['transcript', 'cytoband', 'position', 'affectedFraction', 'expectedCn', 'weightSum'],
    filters: ['event', 'scope', 'qc'],
  },
  'cnv-chrom': {
    label: 'cnvChrom',
    columns: ['chromosome', 'event', 'interval', 'length', 'copies', 'cnExact', 'logRatio', 'probes', 'depth', 'loh', 'qc'],
    optionalColumns: ['level', 'arm', 'fraction', 'minorCopies', 'expectedCn', 'weight'],
    filters: ['event', 'loh', 'qc'],
  },
  fusion: {
    label: 'fusion',
    columns: ['fusionName', 'eventType', 'af', 'frame',
      'transcript5', 'breakpoint5', 'region5', 'expectedExon5',
      'transcript3', 'breakpoint3', 'region3', 'expectedExon3',
      'svClass', 'filter', 'isReciprocal', 'uniqFrag', 'dp', 'srPeSc', 'meanMapq'],
    optionalColumns: ['gene5', 'gene3', 'cytoband5', 'cytoband3', 'ighRegion', 'spanBp', 'orientationStatus', 'strand5', 'strand3', 'methods', 'techFlags', 'source', 'confidence', 'review'],
    filters: ['svClass', 'eventType', 'frame', 'filter'],
  },
  chemotherapy: {
    label: 'chemotherapy',
    columns: ['gene', 'locus', 'genotype', 'activityScore', 'phenotype', 'drug', 'sampleSource', 'evidence'],
    optionalColumns: ['hgvs', 'alleleFunction', 'guidelineVersion', 'assaySample', 'qc'],
    filters: ['sampleSource', 'phenotype', 'drug'],
  },
  hotspot: {
    label: 'hotspot',
    columns: ['gene', 'locus', 'status', 'depth', 'tumorVaf', 'related'],
    filters: ['status'],
  },
  biomarkers: {
    label: 'biomarkers',
    columns: ['metric', 'result', 'interpretation', 'status', 'method'],
    optionalColumns: ['threshold', 'unstableSites', 'analyzableSites', 'usedBaseline', 'analyzableMb', 'variantCount', 'confidence'],
    filters: ['status'],
  },
  neoantigen: {
    label: 'neoantigen',
    columns: ['variant', 'peptide', 'hla', 'affinity', 'rank', 'wildAffinity', 'wildRank', 'expression'],
    optionalColumns: ['wildPeptide', 'peptideLength', 'tumorVaf', 'rnaVaf', 'rnaDepth', 'method'],
    filters: ['hla'],
  },
  germline: {
    label: 'germline',
    columns: ['gene', 'variant', 'genotype', 'normalVaf', 'normalDepth', 'classification', 'review'],
    filters: ['classification', 'review'],
  },
} as const;

export type OncologyResultTab = keyof typeof modules;
export const oncologyReviewTables: ReadonlySet<OncologyResultTab> = new Set(['fusion', 'hotspot', 'cnv-gene', 'cnv-exon', 'cnv-chrom', 'germline']);
export const oncologyParquetTables: ReadonlySet<OncologyResultTab> = new Set(['cnv-gene', 'cnv-exon', 'cnv-chrom', 'fusion']);
export type OncologyTab = 'snv-indel' | OncologyResultTab;
export interface SNVResultLocus { chromosome: string; position: number }
export const oncologyResultModules = modules;
const oncologyTabs = ['snv-indel', ...Object.keys(modules)] as OncologyTab[];

export function isOncologyResultTab(value: string | null): value is OncologyResultTab {
  return value !== null && Object.hasOwn(modules, value);
}

export type OncologyModuleState = 'ready' | 'pending' | 'notRun' | 'unavailable';
export interface OncologyResultSummary {
  state: OncologyModuleState;
  sampleSex?: string;
  total?: number;
  filteredTotal?: number;
}

export type OncologyValue = string | number | boolean | null;
export interface CNVInterval {
  chromosome: string;
  start: number;
  end: number;
}

export interface OncologyCNVSegment extends CNVInterval {
  id?: string;
  cnExact?: number | null;
  deltaVsGeneLog2?: number | null;
  expectedCn?: number | null;
  event?: string;
  exonRange?: string;
  qc?: string;
  loh?: string;
  logRatio?: number | null;
  copies?: number | null;
  minorCopies?: number | null;
}

export interface OncologyResultRow {
  id: string;
  values: Record<string, OncologyValue>;
  variant?: SNVIndel;
  guidelineMarkerId?: string;
  pgxForwardGenotype?: string;
  pgxPhenotypeCode?: 'normal' | 'intermediate' | 'poor';
  pgxPhenotypeScope?: 'DPYD' | 'UGT1A1' | 'TPMT+NUDT15';
  focused?: boolean;
  pinned?: boolean;
  adjustmentVersion?: number;
  details?: Record<string, OncologyValue>;
  cnvInterval?: CNVInterval;
  cnvSource?: { attemptId: string; datasetVersion: string };
  cnvSegments?: OncologyCNVSegment[];
  related?: Array<{ tab: OncologyResultTab; id: string; label: string } | { tab: 'snv-indel'; id: string; label: string; locus: SNVResultLocus }>;
}

const fusionPairFields: Record<string, [key: string, side: 0 | 1]> = {
  gene5: ['partners', 0], gene3: ['partners', 1],
  exon5: ['exons', 0], exon3: ['exons', 1],
  transcript5: ['transcript', 0], transcript3: ['transcript', 1],
};

export function formatFusionVaf(value: OncologyValue | undefined): string {
  if (value == null || typeof value === 'boolean' || String(value).trim() === '') return '—';
  const af = Number(value);
  return Number.isFinite(af) ? (af * 100).toFixed(2) + '%' : '—';
}

// VEP ranks follow transcript order on both strands. Only infer the
// adjacent retained exon for an oriented, precise intronic junction.
function fusionLocation(row: OncologyResultRow, side: '5' | '3') {
  const field = (key: string) => String(oncologyColumnValue(row, key + side) ?? '').trim();
  const rank = (key: string) => {
    const value = field(key);
    return /^(?:[1-9]\d*)(?:-\d+)?(?:\/[1-9]\d*)?$/.test(value) ? value : '';
  };
  const exon = rank('exon'), intron = rank('intron');
  const region = [exon && 'Exon ' + exon, intron && 'Intron ' + intron].filter(Boolean).join(' / ');
  const oriented = row.details?.role5 === '5p' && row.details?.role3 === '3p';
  if (!oriented || row.details?.imprecise || !field('transcript') || (exon && intron))
    return { region, expected: null };
  if (exon) return { region, expected: exon };
  const match = /^([1-9]\d*)\/([1-9]\d*)$/.exec(intron);
  if (!match || Number(match[1]) > Number(match[2])) return { region, expected: null };
  const adjacent = Number(match[1]) + (side === '3' ? 1 : 0);
  return { region, expected: '≈ ' + adjacent + '/' + (Number(match[2]) + 1) };
}

export function oncologyColumnValue(row: OncologyResultRow, key: string): OncologyValue | undefined {
  if (key === 'region5' || key === 'region3' || key === 'expectedExon5' || key === 'expectedExon3') {
    const location = fusionLocation(row, key.endsWith('5') ? '5' : '3');
    return key.startsWith('region') ? location.region || null : location.expected;
  }
  if (key === 'breakpoint5' || key === 'breakpoint3' || key === 'strand5' || key === 'strand3') {
    const direct = Object.hasOwn(row.values, key) ? row.values[key] : row.details?.[key];
    if (key.startsWith('breakpoint')) return typeof direct === 'string' ? direct.replace(/\s+\([+−-]\)$/, '') : direct;
    if (direct !== undefined) return direct;
    const breakpoint = key === 'strand5' ? 'breakpoint5' : 'breakpoint3';
    const value = row.values[breakpoint] ?? row.details?.[breakpoint];
    return typeof value === 'string' ? value.match(/\s+\(([+−-])\)$/)?.[1] : undefined;
  }
  if (Object.hasOwn(row.values, key)) return row.values[key];
  if (Object.hasOwn(row.details ?? {}, key)) return row.details?.[key];
  if (key === 'sampleSource') return row.values.source ?? row.details?.source;
  const field = Object.hasOwn(fusionPairFields, key) ? fusionPairFields[key] : undefined;
  if (!field) return undefined;
  const combined = row.values[field[0]] ?? row.details?.[field[0]];
  if (typeof combined !== 'string') return undefined;
  const parts = combined.split(/\s*(?:→|->)\s*/);
  return parts.length === 2 ? parts[field[1]].trim() : undefined;
}

export interface OncologyResultTable {
  offset?: number;
  rows: OncologyResultRow[];
  total?: number;
  unfilteredTotal?: number;
  attemptId?: string;
  datasetVersion?: string;
}

export function isSingleOncologyTask(task: Pick<AnalysisTaskDetail, 'template' | 'pipelineId'>) {
  return task.template === 'tumor_single' || /^builtin-tumor-single-hg(?:19|38)$/.test(task.pipelineId ?? '');
}

export function isPairedOncologyTask(task: Pick<AnalysisTaskDetail, 'template' | 'pipelineId' | 'normalSampleId' | 'normalSampleInternalId'>, context?: ResultContext | null) {
  if (isSingleOncologyTask(task)) return false;
  return Boolean(task.normalSampleId || task.normalSampleInternalId || context?.members?.some(member => member.role === 'normal')) || task.template === 'tumor_paired' || /^builtin-tumor-paired-hg(?:19|38)$/.test(task.pipelineId ?? '');
}

export function isRnaFusionTask(task: Pick<AnalysisTaskDetail, 'template' | 'pipelineId'>) {
  return task.template === 'rna_fusion' || /^builtin-rna-fusion-hg(?:19|38)$/.test(task.pipelineId ?? '');
}

export function getOncologyTabs(task: AnalysisTaskDetail, context: ResultContext | null): TabConfig[] | undefined {
  const paired = isPairedOncologyTask(task, context);
  const rna = isRnaFusionTask(task);
  const single = isSingleOncologyTask(task);
  const vcf = task.template === 'vcf2anno';
  if (!paired && !rna && !single && !vcf && !context?.oncology) return undefined;
  return oncologyTabs.filter(tab => {
    if (tab === 'hotspot' || tab === 'cnv-exon') return false;
    if (tab === 'germline') return paired;
    if (tab === 'chemotherapy' && (paired || single)) return true;
    if (tab === 'snv-indel') return vcf || Boolean(context?.types?.[tab] || context?.parquet?.tables.includes(tab));
    return Boolean(context?.oncology?.[tab] || context?.parquet?.tables.includes(tab));
  }).map(id => ({
    id,
    label: id === 'snv-indel' ? SNV_INDEL_LABEL : 'oncologyResults.' + modules[id].label,
  }));
}
