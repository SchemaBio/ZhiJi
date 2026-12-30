import { cnvSignal, contig, type CNVTrack } from './utils/somatic-cnv';
import type { CNVInterval, OncologyCNVSegment, OncologyResultRow, OncologyResultTab, OncologyResultTable } from './oncology-results';
import { readSNVSample } from '@/lib/snv-sample-metrics';
import { LocalizedError } from '@/i18n/errors';
import {listGeneLists} from '@/lib/gene-lists';
import { api, ApiError } from '@/lib/api';
import {igvAPIURL, igvReferenceURL} from '@/lib/igv-api-url';
import {assessmentStatus} from '@/lib/assessment/client';
import { queryBrowserParquet, updateBrowserOverlay, updateBrowserContext } from '@/lib/parquet-browser';
import { clinvarReviewStars, optionalAnnotationNumber } from './utils/snv-annotations';
import { resultFilterValue } from './utils/filter-values';
import type {
  ACMGClassification,
  ACMGEvidenceEntry,
  CNVAssessment,
  CNVExon,
  CNVSegment,
  MEIVariant,
  MEIType,
  MitochondrialPathogenicity,
  MitochondrialVariant,
  PaginatedResult,
  IGVSession,
  IGVTrackURL,
  QCResult,
	ResultContext,
  ROHRegion,
  SNVIndel,
  STR,
  STRStatus,
  TableFilterState,
  UPDRegion,
  VariantReviewStatus,
} from './types';

export const ACMG_CONFIG: Record<ACMGClassification, { label: string; variant: 'danger' | 'warning' | 'neutral' | 'info' | 'success' }> = {
  Pathogenic: { label: 'Pathogenic', variant: 'danger' },
  Likely_Pathogenic: { label: 'Likely_Pathogenic', variant: 'warning' },
  VUS: { label: 'VUS', variant: 'neutral' },
  Likely_Benign: { label: 'Likely_Benign', variant: 'info' },
  Benign: { label: 'Benign', variant: 'success' },
};

const ACMG_ALIASES: Record<string, ACMGClassification> = {
  pathogenic: 'Pathogenic',
  likely_pathogenic: 'Likely_Pathogenic',
  likelypathogenic: 'Likely_Pathogenic',
  lp: 'Likely_Pathogenic',
  vus: 'VUS',
  uncertain_significance: 'VUS',
  variant_of_uncertain_significance: 'VUS',
  likely_benign: 'Likely_Benign',
  likelybenign: 'Likely_Benign',
  lb: 'Likely_Benign',
  benign: 'Benign',
};

export interface GeneListOption {
 revision:number;
  id: string;
  name: string;
  geneCount: number;
  genes: string[];
}

type BackendReviewStatus = Partial<VariantReviewStatus> & {
  reviewed_by?: string;
  reviewed_at?: string;
  focused_by?: string;
  focused_at?: string;
};

type BackendRow = Record<string, unknown> & {
  id?: string;
  reviewStatus?: BackendReviewStatus;
  review_status?: BackendReviewStatus;
};

interface BackendPage<T> {
  items?: T[];
  data?: T[];
  total?: number;
  unfilteredTotal?: number;
  page?: number;
  page_size?: number;
  pageSize?: number;
  columns?: string[];
  columnTypes?: PaginatedResult<unknown>['columnTypes'];
  columnAliases?: Record<string, string[]>;
  fieldProfileVersion?: string;
  version?: string;
  attemptId?: string;
  rowCount?: number;
}

function n(value: unknown, fallback = 0): number {
  if (typeof value === 'bigint') return Number(value);
  if (typeof value === 'number' && Number.isFinite(value)) return value;
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value);
    if (Number.isFinite(parsed)) return parsed;
    const firstNumber = value.match(/-?\d+(?:\.\d+)?/);
    if (firstNumber) {
      const parsedTextNumber = Number(firstNumber[0]);
      if (Number.isFinite(parsedTextNumber)) return parsedTextNumber;
    }
  }
  return fallback;
}

function nullableNumber(value: unknown): number | null {
	if (typeof value === 'bigint') return Number(value);
	if (typeof value === 'number' && Number.isFinite(value)) return value;
	if (typeof value === 'string' && value.trim() !== '') {
		const parsed = Number(value);
		if (Number.isFinite(parsed)) return parsed;
	}
	return null;
}

function s(value: unknown, fallback = ''): string {
  return typeof value === 'string' && value.length > 0 ? value : fallback;
}

function arr(value: unknown): string[] {
  if (Array.isArray(value)) return value.map(String).filter(Boolean);
  if (typeof value === 'string') {
    const trimmed = value.trim();
    if (!trimmed) return [];
    if (trimmed.startsWith('[')) {
      try {
        const parsed = JSON.parse(trimmed);
        if (Array.isArray(parsed)) return parsed.map(String).filter(Boolean);
      } catch {
        return [];
      }
    }
    return trimmed.split(/[,;|]/).map(item => item.trim()).filter(Boolean);
  }
  return [];
}

function nums(value: unknown): number[] {
  if (typeof value === 'number' && Number.isFinite(value)) return [value];
  if (Array.isArray(value)) return value.flatMap(nums);
  if (typeof value !== 'string') return [];
  return Array.from(value.matchAll(/-?\d+(?:\.\d+)?/g))
    .map(match => Number(match[0]))
    .filter(Number.isFinite);
}

function normalizeReview(row: BackendRow): VariantReviewStatus {
  const review = row.reviewStatus ?? row.review_status ?? {};
  return {
    rowOrdinal: typeof row.rowOrdinal === 'number' && Number.isSafeInteger(row.rowOrdinal) && row.rowOrdinal >= 0 ? row.rowOrdinal : undefined,
    attemptId: typeof row.attemptId === 'string' ? row.attemptId : undefined,
    datasetVersion: typeof row.datasetVersion === 'string' ? row.datasetVersion : undefined,
    pinned: row.pinned === true || review.pinned === true,
    automaticAssessment: row.automaticAssessment as VariantReviewStatus['automaticAssessment'],
    pinReasons: Array.isArray(row.pinReasons) ? row.pinReasons.filter((x):x is string=>typeof x==='string') : undefined,
    pinSource: row.pinSource === 'automatic' ? 'automatic' : row.pinSource === 'manual' ? 'manual' : undefined,
    reviewed: Boolean(review.reviewed ?? row.reviewed),
    focused: Boolean(review.focused ?? row.focused),
    reviewedBy: s(review.reviewedBy ?? review.reviewed_by ?? row.reviewedBy ?? row.reviewed_by, undefined as unknown as string),
    reviewedAt: s(review.reviewedAt ?? review.reviewed_at ?? row.reviewedAt ?? row.reviewed_at, undefined as unknown as string),
    focusedBy: s(review.focusedBy ?? review.focused_by ?? row.focusedBy ?? row.focused_by, undefined as unknown as string),
    focusedAt: s(review.focusedAt ?? review.focused_at ?? row.focusedAt ?? row.focused_at, undefined as unknown as string),
    adjustmentVersion: n(row.adjustmentVersion ?? row.adjustment_version),
  };
}

function normalizePage<T, U>(
  response: BackendPage<T> | T[],
  filterState: TableFilterState,
  mapper: (row: T) => U
): PaginatedResult<U> {
  if (Array.isArray(response)) {
    return {
      data: response.map(mapper),
      total: response.length,
      page: filterState.page,
      pageSize: filterState.pageSize,
    };
  }

  const items = response.items ?? response.data ?? [];
  return {
    data: items.map(mapper),
    total: n(response.total, items.length),
    unfilteredTotal: response.unfilteredTotal ?? response.rowCount,
    page: n(response.page, filterState.page),
    pageSize: n(response.pageSize ?? response.page_size, filterState.pageSize),
    columns: response.columns,
    columnTypes: response.columnTypes,
    columnAliases: response.columnAliases,
    fieldProfileVersion: response.fieldProfileVersion,
    version: response.version,
  };
}

type ResultQueryType = 'snv-indel' | 'cnv-segment' | 'cnv-exon' | 'str' | 'mei' | 'mt' | 'upd' | 'roh';

function params(type: ResultQueryType, filterState: TableFilterState): Record<string, string> {
  const result: Record<string, string> = {
    page: String(filterState.page),
    page_size: String(filterState.pageSize),
  };
  if (filterState.searchQuery) result.search = filterState.searchQuery;
	if (filterState.sortColumn) result.sort = filterState.sortColumn;
	if (filterState.sortDirection) result.direction = filterState.sortDirection;

  const filters = filterState.filters;
  switch (type) {
    case 'snv-indel':
      if (filterState.geneListId) result.geneListId = filterState.geneListId;
      if (typeof filters.acmgClassification === 'string') result.classification = filters.acmgClassification;
      break;
    case 'cnv-segment':
      if (typeof filters.type === 'string') result.type = toBackendCnvType(filters.type);
      break;
    case 'str':
      if (typeof filters.status === 'string') result.status = filters.status;
      break;
    case 'mei':
      if (typeof filters.type === 'string') result.teType = toBackendMEIType(filters.type);
      break;
    case 'mt':
		if (typeof filters.pathogenicity === 'string') result.pathogenicity = filters.pathogenicity;
		break;
    case 'cnv-exon':
    case 'upd':
    case 'roh':
      break;
  }
  return result;
}

function toBackendCnvType(type: string): string {
  if (type === 'Amplification') return 'DUP';
  if (type === 'Deletion') return 'DEL';
  if (type === 'Normal') return 'Normal';
  return type;
}

function toBackendMEIType(type: string): string {
  if (type === 'LINE1') return 'L1';
  return type;
}

function cnvType(type: unknown): CNVSegment['type'] {
  const value = s(type).toUpperCase();
  if (value === 'DUP' || value === 'AMPLIFICATION' || value === 'GAIN') return 'Amplification';
  if (value === 'DEL' || value === 'DELETION' || value === 'LOSS') return 'Deletion';
  if (value === 'NORMAL' || value === 'NEUTRAL') return 'Normal';
  return 'Unknown';
}

function variantType(type: unknown): SNVIndel['variantType'] {
  const value = s(type).toUpperCase();
  if (value === 'INS' || value === 'INSERTION') return 'Insertion';
  if (value === 'DEL' || value === 'DELETION') return 'Deletion';
  if (value === 'DELINS' || value === 'MNP' || value === 'COMPLEX') return 'Complex';
  return 'SNV';
}

function zygosity(value: unknown): MEIVariant['zygosity'] {
  const normalized = s(value).toLowerCase();
  if (normalized.includes('hom') || normalized === '1/1') return 'Homozygous';
  if (normalized.includes('hemi')) return 'Hemizygous';
  if (normalized.includes('het') || normalized === '0/1' || normalized === '1/0') return 'Heterozygous';
  return 'Unknown';
}

function acmg(value: unknown): ACMGClassification | undefined {
  const normalized = s(value)
    .trim()
    .replace(/[-\s]+/g, '_')
    .replace(/__+/g, '_')
    .toLowerCase();
  return ACMG_ALIASES[normalized];
}

function strStatus(value: unknown): STRStatus {
  const normalized = s(value).replace(/[-\s]+/g, '').toLowerCase();
  if (normalized === 'normal') return 'Normal';
  if (normalized === 'premutation') return 'Premutation';
  if (normalized === 'fullmutation') return 'FullMutation';
  return 'Unknown';
}

function meiType(value: unknown): MEIType {
  const normalized = s(value).toUpperCase();
  if (normalized === 'ALU') return 'Alu';
  if (normalized === 'SVA') return 'SVA';
  if (normalized === 'L1' || normalized === 'LINE1' || normalized === 'LINE-1') return 'LINE1';
  return 'Unknown';
}

function meiInsertionType(value: unknown): MEIVariant['insertionType'] {
  const normalized = s(value).trim().toLowerCase();
  if (normalized === 'insertion' || normalized === 'insert') return 'insertion';
  if (normalized === 'deletion' || normalized === 'delete') return 'deletion';
  if (normalized === 'complex') return 'complex';
  return 'Unknown';
}

function meiStrand(value: unknown): MEIVariant['strand'] {
  const normalized = s(value).trim().toLowerCase();
  if (normalized === '+' || normalized === 'plus' || normalized.startsWith('5')) return '+';
  if (normalized === '-' || normalized === 'minus' || normalized.startsWith('3')) return '-';
  return 'Unknown';
}

function pathogenicity(row: BackendRow): MitochondrialPathogenicity {
  const source = row.pathogenicity ?? row.clinvarSig ?? row.clinvarSignificance;
  const value = s(source).toLowerCase();
  if (value.includes('pathogenic') && value.includes('likely')) return 'Likely_Pathogenic';
  if (value.includes('pathogenic')) return 'Pathogenic';
  if (value.includes('benign') && value.includes('likely')) return 'Likely_Benign';
  if (value.includes('benign')) return 'Benign';
  return 'Unknown';
}

function repeatCount(row: BackendRow): number {
  const direct = n(row.repeatCount, NaN);
  if (Number.isFinite(direct)) return direct;
  const alleles = [
    ...nums(row.allele1Repeats),
    ...nums(row.allele2Repeats),
    ...nums(row.repeatDisplay),
  ];
  return alleles.length > 0 ? Math.max(...alleles) : n(row.refRepeats);
}

function predictedGender(value: unknown): QCResult['predictedGender'] {
  const normalized = s(value, 'Unknown').trim().toLowerCase();
  if (normalized === 'male' || normalized === 'm' || normalized === 'xy') return 'Male';
  if (normalized === 'female' || normalized === 'f' || normalized === 'xx') return 'Female';
  return 'Unknown';
}

function updType(value: unknown): UPDRegion['type'] {
  const normalized = s(value).replace(/[-\s]+/g, '').toLowerCase();
  if (normalized === 'heterodisomy') return 'Heterodisomy';
  if (normalized === 'isodisomy') return 'Isodisomy';
  return 'Unknown';
}

function parentOfOrigin(value: unknown): UPDRegion['parentOfOrigin'] {
  const normalized = s(value).trim().toLowerCase();
  if (normalized === 'maternal' || normalized === 'mother') return 'Maternal';
  if (normalized === 'paternal' || normalized === 'father') return 'Paternal';
  return 'Unknown';
}

function mapSNV(row: BackendRow): SNVIndel {
  const annotations = row.annotationValues && typeof row.annotationValues === 'object' ? row.annotationValues as Record<string, string> : undefined;
  const reviewStatus = annotations?.ClinVar_RevStat ?? s(row.clinvarRevStat);
  const source = {...row, ...annotations};
  const proband = readSNVSample(source);
  const hasRole = (role: string) => Object.keys(source).some(key => /^(Genotype|Zygosity|VAF|AD)_/.test(key) && key.endsWith('_'+role));
  const automaticAcmg = row.automaticAcmg && typeof row.automaticAcmg === 'object'
    ? row.automaticAcmg as SNVIndel['automaticAcmg']
    : undefined;
  const adjustments = row.adjustments && typeof row.adjustments === 'object' ? row.adjustments as BackendRow : {};
  const adoptedACMG = adjustments.adoptedACMG as SNVIndel['adoptedACMG'];
  return {
    id: s(row.id),
    gene: s(row.gene, '-'),
    chromosome: s(row.chromosome),
    position: n(row.position),
    ref: s(row.ref, '-'),
    alt: s(row.alt, '-'),
    variantType: variantType(row.variantType),
    zygosity: proband.zygosity,
    alleleFrequency: proband.alleleFrequency,
    proband,
    father: hasRole('father') ? readSNVSample(source, 'father') : undefined,
    mother: hasRole('mother') ? readSNVSample(source, 'mother') : undefined,
    depth: n(row.depth),
    acmgClassification: adoptedACMG && !adoptedACMG.automatic
      ? acmg(adoptedACMG.classification)
      : acmg(row.acmgClassification ?? row.acmgClassificationComputed),
    automaticAcmg,
    acmgEvidence: Array.isArray(adjustments.acmgEvidence) ? adjustments.acmgEvidence as ACMGEvidenceEntry[] : automaticAcmg?.criteria,
    acmgOverride: acmg(adjustments.acmgOverride),
    acmgOverrideReason: s(adjustments.acmgOverrideReason),
    activeAcmgVersion: adoptedACMG?.version ?? (adjustments.activeAcmgVersion === 'svcv4' ? 'svcv4' : 'legacy'),
    svcv4Assessment: adjustments.svcv4Assessment as SNVIndel['svcv4Assessment'],
    acmgSavedAt: adjustments.acmgSavedAt as string | undefined, acmgSavedBy: adjustments.acmgSavedBy as string | undefined, svcv4SavedAt: adjustments.svcv4SavedAt as string | undefined, svcv4SavedBy: adjustments.svcv4SavedBy as string | undefined,
    adoptedACMG,
    acmgAIResult: adjustments.acmgAIResult as SNVIndel['acmgAIResult'],
    svcv4AIResult: adjustments.svcv4AIResult as SNVIndel['svcv4AIResult'],
    legacyAcmgClassification: acmg(adjustments.acmgOverride) ?? ('acmgEvidence' in adjustments ? acmg(adjustments.acmgClassification) : automaticAcmg?.classification),
    acmgVusSubclass: s(row.acmgVusSubclass),
    acmgState: s(adjustments.acmgState ?? automaticAcmg?.state),
    acmgAssessmentSource: row.acmgAssessmentSource === 'manual_override' || row.acmgAssessmentSource === 'manual_evidence' ? row.acmgAssessmentSource : 'automatic',
    interpretation: s(adjustments.interpretation),
    acmgCriteria: Array.isArray(adjustments.acmgEvidence) ? adjustments.acmgEvidence.map(item => typeof item === 'object' && item !== null ? String((item as Record<string, unknown>).code ?? '') : String(item)) : automaticAcmg?.criteria.map(item => item.code),
    transcript: s(row.transcript, '-'),
    hgvsc: s(row.hgvsc, '-'),
    hgvsp: s(row.hgvsp, '-'),
    consequence: s(row.consequence, '-'),
    rsId: s(row.rsId),
    clinvarSignificance: s(row.clinvarSignificance),
    clinvarReviewStatus: reviewStatus,
    clinvarDisease: s(row.clinvarDn),
    clinvarStars: clinvarReviewStars(reviewStatus),
    annotationValues: row.annotationValues && typeof row.annotationValues === 'object' ? row.annotationValues as Record<string, string> : undefined,
    gnomadAF: optionalAnnotationNumber(row.gnomadAF),
    gnomadEasAF: optionalAnnotationNumber(row.gnomadEasAF),
    maxAF: optionalAnnotationNumber(row.maxAF),
    gnomadNhomaltXX: optionalAnnotationNumber(row.gnomadNhomaltXX),
    gnomadNhomaltXY: optionalAnnotationNumber(row.gnomadNhomaltXY),
    pangolinGain: optionalAnnotationNumber(row.pangolinGain),
    pangolinLoss: optionalAnnotationNumber(row.pangolinLoss),
    pangolinAnnotation: s(row.pangolinAN),
    evoScore: optionalAnnotationNumber(row.evoScore),
    evoAnnotation: s(row.evoScoreAN),
    alphaMissenseScore: optionalAnnotationNumber(row.alphaMissenseAM),
    alphaMissenseClass: s(row.alphaMissenseAMC),
    diseaseAssociation: s(row.diseaseAssociation ?? row.genccDiseaseTitle),
    inheritanceMode: s(row.inheritanceMode ?? row.genccMoi),
    // Somatic metrics from schema-somatic Parquet
    filter: s(source.Filter ?? row.filter),
    tlod: optionalAnnotationNumber(source.TLOD ?? row.tlod),
    nlod: optionalAnnotationNumber(source.NLOD ?? row.nlod),
    nalod: optionalAnnotationNumber(source.NALOD ?? row.nalod),
    popaf: optionalAnnotationNumber(source.POPAF ?? row.popaf),
    ecnth: optionalAnnotationNumber(source.ECNTH ?? row.ecnth),
    pon: source.PON === true || source.PON === 'true',
    isHotspot: source.is_hotspot === true || source.is_hotspot === 'true',
    isMultiallelic: source.is_multiallelic === true || source.is_multiallelic === 'true',
    isPrimaryAlt: source.is_primary_alt === true || source.is_primary_alt === 'true',
    tumorAf: optionalAnnotationNumber(source.Tumor_AF ?? row.tumorAf) ?? proband.alleleFrequency,
    tumorAltAd: optionalAnnotationNumber(source.Tumor_Alt_AD ?? row.tumorAltAd),
    tumorRefAd: optionalAnnotationNumber(source.Tumor_Ref_AD ?? row.tumorRefAd),
    tumorDp: optionalAnnotationNumber(source.Tumor_DP ?? row.tumorDp) ?? optionalAnnotationNumber(row.depth),
    normalAf: optionalAnnotationNumber(source.Normal_AF ?? row.normalAf),
    normalAltAd: optionalAnnotationNumber(source.Normal_Alt_AD ?? row.normalAltAd),
    normalRefAd: optionalAnnotationNumber(source.Normal_Ref_AD ?? row.normalRefAd),
    normalDp: optionalAnnotationNumber(source.Normal_DP ?? row.normalDp),
    normalArtifactRatio: optionalAnnotationNumber(source.Normal_Artifact_Ratio ?? row.normalArtifactRatio),
    strandBiasP: optionalAnnotationNumber(source.Strand_Bias_P ?? row.strandBiasP),
    impact: s(source.Impact ?? row.impact),
    cytoband: s(source.Cytoband ?? row.cytoband),
    exon: s(source.Exon ?? row.exon),
    intron: s(source.Intron ?? row.intron),
    ...normalizeReview(row),
  };
}

function mapCNVSegment(row: BackendRow): CNVSegment {
  const adjustments = row.adjustments && typeof row.adjustments === 'object' ? row.adjustments as Record<string, unknown> : {};
  const start = n(row.startPosition);
  const end = n(row.endPosition);
  return {
    id: s(row.id),
    attemptId: s(row.attemptId),
    annotationValues: row.annotationValues as Record<string, string> | undefined,
    iscnCandidate: s(row.iscnCandidate ?? row.ISCN_Candidate),
    chromosome: s(row.chromosome),
    startPosition: start,
    coordinateSystem: row.coordinateSystem === '0-based-half-open' || row.coordinateSystem === '1-based-inclusive' ? row.coordinateSystem : undefined,
    endPosition: end,
    interpretation: s(adjustments.interpretation),
    length: Math.max(0, end - start),
    type: cnvType(row.type),
    copyNumber: nullableNumber(row.copyNumber ?? row.CN ?? row.Col8),
    copyRatio: nullableNumber(row.Copy_Ratio ?? row.copyRatio),
    log2Ratio: nullableNumber(row.log2Ratio),
    genes: arr(row.dosageGenes ?? row.genccADGenes),
    confidence: nullableNumber(row.weight ?? row.quality),
    assessment: row.cnvAssessment && typeof row.cnvAssessment === "object"
      ? { ...(row.cnvAssessment as CNVAssessment), adjustmentVersion: n(row.adjustmentVersion) }
      : automaticCNVAssessment(row),
    adoptedCNV: (adjustments.adoptedCNV ?? row.adoptedCNV) as CNVSegment['adoptedCNV'],
    cnvAIResult: (adjustments.cnvAIResult ?? row.cnvAIResult) as CNVSegment['cnvAIResult'],
    ...normalizeReview(row),
  };
}

function automaticCNVAssessment(row:BackendRow):CNVAssessment|undefined{
 const auto=row.automaticAssessment as VariantReviewStatus['automaticAssessment'];
 if(!auto?.cnvCriteria)return undefined;
 return {id:'automatic-'+s(row.id),cnvId:s(row.id),cnvType:cnvType(row.type),criteria:auto.cnvCriteria as unknown as CNVAssessment['criteria'],sectionScores:auto.sectionScores as unknown as CNVAssessment['sectionScores'],totalScore:auto.cnvScore??0,classification:auto.cnvClassification??'VUS',assessmentState:auto.cnvClassification?'evaluated':'insufficient_evidence',assessmentVersion:auto.contextVersion,autoEvidenceNotes:auto.pending,isAutoCalculated:true,isUserModified:false,createdAt:'',updatedAt:''};
}

function mapCNVExon(row: BackendRow): CNVExon {
  return {
    ...mapCNVSegment(row),
    gene: s(row.gene, '-'),
    transcript: s(row.transcript, '-'),
    exon: s(row.exon ?? row.exonCount, '-'),
    copyNumber: nullableNumber(row.copyNumber),
    ratio: nullableNumber(row.copyRatio),
    confidenceLabel: s(row.confidenceLabel),
  };
}

function mapSTR(row: BackendRow): STR {
  const max = n(row.normalRangeMax);
  return {
    id: s(row.id),
    gene: s(row.gene, '-'),
    transcript: s(row.transcript, '-'),
    locus: s(row.chromosome) ? `${s(row.chromosome)}:${n(row.position)}` : s(row.locus, '-'),
    repeatUnit: s(row.repeatUnit, '-'),
    repeatCount: repeatCount(row),
    normalRangeMin: n(row.normalRangeMin),
    normalRangeMax: max,
    status: strStatus(row.status),
    ...normalizeReview(row),
  };
}

function mapMEI(row: BackendRow): MEIVariant {
  return {
    id: s(row.id),
    chromosome: s(row.chromosome),
    position: n(row.position),
    meiType: meiType(row.teType ?? row.teFamily),
    insertionType: meiInsertionType(row.insertionType ?? row.eventType),
    strand: meiStrand(row.direction ?? row.strand),
    length: n(row.avgSoftClipLength),
    gene: s(row.gene, '-'),
    transcript: s(row.transcript),
    impact: s(row.impact ?? row.location ?? row.consequence),
    zygosity: zygosity(row.zygosity ?? row.genotype),
    supportingReads: n(row.supportingReads),
    totalReads: n(row.depth ?? row.supportingReads),
    frequency: optionalAnnotationNumber(row.gnomadAF),
    acmgClassification: undefined,
    clinvarId: s(row.clinvarId),
    diseaseAssociation: s(row.clinvarDn ?? row.clinvarDN),
    notes: s(row.confidence),
    ...normalizeReview(row),
  };
}

function mapMT(row: BackendRow): MitochondrialVariant {
  const readCount = (value: unknown) => {
    const count = typeof value === 'bigint' ? Number(value) : nullableNumber(value);
    return count !== null && Number.isSafeInteger(count) && count >= 0 ? count : null;
  };
  // AD is ordered REF, ALT1, ALT2, ... in the mitochondrial report.
  const alleleDepth = row.ad ?? row.aD;
  const alleleCounts = Array.isArray(alleleDepth) ? alleleDepth : s(alleleDepth).split(',');
  const annotationValues = row.annotationValues as MitochondrialVariant['annotationValues'];
  const position = n(row.position);
  const ref = s(row.ref, '-');
  const alt = s(row.alt, '-');
  const hgvs = s(row.mtHgvs ?? annotationValues?.MT_HGVS).trim();
  const isSubstitution = position > 0 && /^[ACGT]$/i.test(ref) && /^[ACGT]$/i.test(alt) && ref !== alt;
  return {
    id: s(row.id),
    position,
    ref,
    alt,
    gene: s(row.mtGene ?? row.gene, '-'),
    heteroplasmy: n(row.heteroplasmy),
    depth: readCount(row.depth),
    altReadCounts: alleleCounts.slice(1).map(readCount),
    hgvs: hgvs && !['.', '-'].includes(hgvs) ? hgvs : isSubstitution ? `m.${position}${ref}>${alt}` : undefined,
    annotationValues,
    mtAssessment: row.mtAssessment as MitochondrialVariant['mtAssessment'],
    pathogenicity: pathogenicity(row),
    associatedDisease: s(row.associatedDisease ?? row.mitophenPhenotypes ?? row.clinvarDn ?? row.clinvarDN, '-'),
    haplogroup: s(row.haplogroup),
    ...normalizeReview(row),
  };
}

function mapUPD(row: BackendRow): UPDRegion {
  const start = n(row.startPosition);
  const end = n(row.endPosition);
  return {
    id: s(row.id),
    chromosome: s(row.chromosome),
    startPosition: start,
    endPosition: end,
    length: n(row.length, Math.max(0, end - start + 1)),
    type: updType(row.type),
    genes: arr(row.genes),
    parentOfOrigin: parentOfOrigin(row.parentOfOrigin),
    ...normalizeReview(row),
  };
}

function mapROH(row: BackendRow): ROHRegion {
  const start = n(row.begin ?? row.startPosition);
  const end = n(row.end ?? row.endPosition);
  const sizeMb = n(row.sizeMb, Math.max(0, end - start + 1) / 1_000_000);
  return {
    id: s(row.id),
    chromosome: s(row.chr ?? row.chromosome),
    startPosition: start,
    endPosition: end,
    length: Math.round(sizeMb * 1_000_000),
    sizeMb,
    variantCount: n(row.nbVariants),
    homozygosity: n(row.percentageHomozygosity),
    genes: arr(row.recessiveGenes),
    ...normalizeReview(row),
  };
}

export async function getQCResult(taskId: string): Promise<QCResult | null> {
  const row = await api.get<BackendRow>(`/v1/tasks/${encodeURIComponent(taskId)}/results/qc`);
  return {
    totalReads: nullableNumber(row.totalReads),
    mappedReads: nullableNumber(row.mappedReads),
    mappingRate: nullableNumber(row.mappedReadsFraction),
    averageDepth: nullableNumber(row.averageDepth),
    dedupDepth: nullableNumber(row.dedupDepth),
    targetCoverage: nullableNumber(row.coverageGte30x),
    duplicateRate: nullableNumber(row.duplicateRate),
    q30Rate: nullableNumber(row.q30Rate),
    insertSize: nullableNumber(row.insertSizeMedian ?? row.insertSizeAverage),
    gcRatio: nullableNumber(row.gcContent),
    captureEfficiency: nullableNumber(row.targetDataFraction),
    predictedGender: predictedGender(row.predictedGender),
		mtCoverage: nullableNumber(row.mtCoverageGt0x),
		mtDepth: nullableNumber(row.mtAverageDepth),
  };
}

export async function getResultContext(taskId: string, signal?: AbortSignal): Promise<ResultContext> {
	const context=await api.get<ResultContext>(`/v1/tasks/${encodeURIComponent(taskId)}/results/context`, { signal });
  if(!signal?.aborted)await updateBrowserContext(taskId,context.executionAttemptId,context.version);
  return context;
}

export async function getIGVSession(taskId: string, signal?: AbortSignal): Promise<IGVSession> {
	const session = await api.get<IGVSession>(`/v1/tasks/${encodeURIComponent(taskId)}/results/igv`, { signal });
	for (const key of ['fastaURL', 'indexURL'] as const) {
        const value = session.reference[key];
        if (value) session.reference[key] = session.transport === 'api' ? igvAPIURL(taskId, value) : igvReferenceURL(taskId, value);
    }
	return session;
}

export interface IGVSnapshot {
	transport?: 'api';
  available: boolean;
  url?: string;
  locus?: string;
  reference?: string;
  createdAt?: string;
}

function resolveIGVSnapshot(taskId: string, value: IGVSnapshot): IGVSnapshot {
  return value.transport === 'api' && value.url ? {...value, url: igvAPIURL(taskId, value.url)} : value;
}

export async function getIGVSnapshot(taskId: string, locus: string, signal?: AbortSignal): Promise<IGVSnapshot> {
  return resolveIGVSnapshot(taskId, await api.get<IGVSnapshot>(`/v1/tasks/${encodeURIComponent(taskId)}/results/igv/snapshot`, { params: { locus }, signal, cache: 'no-store' }));
}

export async function saveIGVSnapshot(taskId: string, locus: string, version: string, image: Blob, signal?: AbortSignal): Promise<IGVSnapshot> {
  const form = new FormData();
  form.append('locus', locus);
  form.append('version', version);
  form.append('image', image, 'igv.png');
  return resolveIGVSnapshot(taskId, await api.postForm<IGVSnapshot>(`/v1/tasks/${encodeURIComponent(taskId)}/results/igv/snapshot`, form, { signal }));
}

export async function getIGVTrackURLs(taskId: string, version: string, trackIds: string[], signal?: AbortSignal): Promise<{ tracks: IGVTrackURL[]; expiresAt: string; transport?: 'api' }> {
	const response = await api.post<{ tracks: IGVTrackURL[]; expiresAt: string; transport?: 'api' }>(`/v1/tasks/${encodeURIComponent(taskId)}/results/igv/urls`, { version, trackIds }, { signal });
	if (response.transport === 'api') response.tracks = response.tracks.map(track => ({...track, url: igvAPIURL(taskId, track.url), ...(track.indexURL ? {indexURL: igvAPIURL(taskId, track.indexURL)} : {})}));
	return response;
}

function parquetColumn(type: ResultQueryType, column: string): string {
  const aliases: Record<string, string> = {
    chromosome: 'Chromosome', chr: 'Chr', position: 'Position', startPosition: 'Start', begin: 'Begin',
    endPosition: 'End', variantType: 'Type', type: type === 'cnv-segment' || type === 'cnv-exon' ? 'Col4' : 'Type',
    zygosity: 'Zygosity', genotype: 'Genotype', alleleFrequency: 'Sample_VAF', fatherAlleleFrequency: 'Sample_VAF_father', motherAlleleFrequency: 'Sample_VAF_mother', fatherZygosity:'Zygosity_father', motherZygosity:'Zygosity_mother', depth: 'Depth',
    gnomadAF: 'GnomAD_AF', gnomadEasAF: 'GnomAD_AF_EAS', clinvarSignificance: 'ClinVar_Sig',
    pathogenicity: 'ClinVar_Sig', status: 'Status', teType: 'TE_Family', acmgClassification: 'acmgClassification',
    gene: 'Gene', pinned: 'pinned', reviewed: 'reviewed', focused: 'focused',
    iscnCandidate: 'ISCN_Candidate',
    repeatUnit: 'Repeat_Unit', normalRangeMax: 'Normal_Max',
    filter: 'Filter', tlod: 'TLOD', nlod: 'NLOD', nalod: 'NALOD', popaf: 'POPAF',
    tumorAf: 'Tumor_AF', tumorAltAd: 'Tumor_Alt_AD', tumorDp: 'Tumor_DP', normalAf: 'Normal_AF', impact: 'Impact', consequence: 'Consequence',
    alphaMissenseScore: 'AlphaMissense_AM',
  };
  if (type === 'str' && column === 'status') return 'STR_Status';
  if (type === 'cnv-segment' && column === 'log2Ratio') return 'Col5';
  if (type === 'cnv-exon' && column === 'log2Ratio') return 'Col9';
  if (type === 'cnv-exon' && column === 'gene') return 'Col5';
  if (type === 'cnv-exon' && column === 'confidence') return 'Col18';
  if (type === 'cnv-segment' && column === 'confidence') return 'Col7';
  if (type === 'mei' && column === 'teType') return 'TE_Type';
  return aliases[column] ?? column;
}

const rowSnapshots = new Map<string, { attemptId: string; datasetVersion: string; version: number; rowOrdinal?:number; adjustments?:Record<string,unknown>; automatic?:BackendRow; cnvBaseline?:CNVAssessment }>();
const tableSnapshots = new Map<string, { datasetVersion: string; attemptId: string }>();
function snapshotKey(taskId: string, type: string, rowId: string) { return `${taskId}/${type}/${rowId}`; }

async function buildTableQuery(type: ResultQueryType, filterState: TableFilterState) {
  const queryFilters: Array<{ column: string; operator: string; value?: string | string[] }> = [];
  for (const [column, value] of Object.entries(filterState.filters)) {
    if (value === '' || (Array.isArray(value) && value.length === 0)) continue;
    queryFilters.push({
      column: parquetColumn(type, column),
      operator: Array.isArray(value) ? 'in' : (column === 'acmgClassification' || column === 'status' || column === 'type' || column === 'pathogenicity' ? 'equals' : 'contains'),
      value: column === "type" && type.startsWith("cnv-") ? (Array.isArray(value) ? value.map(toBackendCnvType) : toBackendCnvType(value)) : value,
    });
  }
  for (const filter of filterState.columnFilters ?? []) {
    if (filter.operator === 'is_missing' || filter.operator === 'is_not_missing') {
      queryFilters.push({ column: filter.column, operator: filter.operator });
    } else if (filter.value !== undefined && filter.value !== '') {
      queryFilters.push({ column: filter.column, operator: filter.operator, value: filter.value });
    }
  }
  if (filterState.geneListId) {
    const lists = await getGeneLists();
    const genes = lists.find(list => list.id === filterState.geneListId)?.genes;
    const current=lists.find(list=>list.id===filterState.geneListId);if(filterState.geneListRevision!==undefined&&current?.revision!==filterState.geneListRevision)throw new LocalizedError("display.geneListChangedRefreshItAndConfirm38f6ac");
 if (!genes?.length) throw new LocalizedError("display.selectedGeneListUnavailableRefreshTheList5f7305");
    queryFilters.push({ column: 'Gene', operator: 'in', value: genes });
  }
  for (const filter of queryFilters) {
    if (filter.value !== undefined && ['contains', 'not_contains', 'equals', 'in'].includes(filter.operator)) {
      filter.value = resultFilterValue(type, filter.column, filter.value, filter.operator);
    }
  }
  const sort = filterState.sortColumn ? parquetColumn(type, filterState.sortColumn) : '';
  return { offset: (filterState.page - 1) * filterState.pageSize, limit: filterState.pageSize,
    search: filterState.searchQuery, sort, direction: filterState.sortDirection, filters: queryFilters,
    whereExpr: filterState.somaticWhere };
}

async function getPage<T>(taskId: string, type: ResultQueryType, filterState: TableFilterState, mapper: (row: BackendRow) => T, signal?: AbortSignal, locateRowId?: string): Promise<PaginatedResult<T>> {
  const query = await buildTableQuery(type, filterState);
  const response = await queryBrowserParquet(taskId, type, locateRowId ? { ...query, locate: { rowId: locateRowId } } : query, signal);
  if (!signal?.aborted) {
    tableSnapshots.set(`${taskId}/${type}`, { datasetVersion: response.version ?? '', attemptId: String(response.attemptId ?? response.items?.[0]?.attemptId ?? '') });
    for (const row of response.items ?? []) {
      rowSnapshots.set(snapshotKey(taskId, type, String(row.id)), {
        attemptId: String(row.attemptId ?? ''), datasetVersion: String(row.datasetVersion ?? ''), version: Number(row.adjustmentVersion ?? 0),
        rowOrdinal:typeof row.rowOrdinal==='number'&&Number.isSafeInteger(row.rowOrdinal)?row.rowOrdinal:undefined,
        adjustments:row.adjustments as Record<string,unknown>|undefined,
        automatic:row.automaticAssessment as BackendRow|undefined,
        cnvBaseline:type==='cnv-segment'||type==='cnv-exon'?automaticCNVAssessment(row):undefined,
      });
    }
  }
  const page = normalizePage<BackendRow, T>(response, filterState, mapper);
  if (locateRowId && response.offset != null) page.page = Math.floor(response.offset / filterState.pageSize) + 1;
  return page;
}

export const getSNVIndels = (taskId: string, filterState: TableFilterState, signal?: AbortSignal, locateRowId?: string) => getPage(taskId, 'snv-indel', filterState, mapSNV, signal, locateRowId);
export const getCNVSegments = (taskId: string, filterState: TableFilterState, signal?: AbortSignal) => getPage(taskId, 'cnv-segment', filterState, mapCNVSegment, signal);
export const getCNVExons = (taskId: string, filterState: TableFilterState, signal?: AbortSignal) => getPage(taskId, 'cnv-exon', filterState, mapCNVExon, signal);
export const getSTRs = (taskId: string, filterState: TableFilterState, signal?: AbortSignal) => getPage(taskId, 'str', filterState, mapSTR, signal);
export const getMEIs = (taskId: string, filterState: TableFilterState, signal?: AbortSignal) => getPage(taskId, 'mei', filterState, mapMEI, signal);
export const getMitochondrialVariants = (taskId: string, filterState: TableFilterState, signal?: AbortSignal) => getPage(taskId, 'mt', filterState, mapMT, signal);
export const getUPDRegions = (taskId: string, filterState: TableFilterState, signal?: AbortSignal) => getPage(taskId, 'upd', filterState, mapUPD, signal);
export const getROHRegions = (taskId: string, filterState: TableFilterState, signal?: AbortSignal) => getPage(taskId, 'roh', filterState, mapROH, signal);

type CNVAssessmentType = 'cnv-segment' | 'cnv-exon';

interface BackendCNVAssessment {
  variant_id?: string;
  variantId?: string;
  assessment?: CNVAssessment;
  version?: number;
  adjustments?: Record<string, unknown>;
}

export async function listCNVAssessments(
  taskId: string,
  type: CNVAssessmentType,
  variantIds: string[] = []
): Promise<Record<string, CNVAssessment>> {
  const items = await Promise.all(variantIds.map(async id => {
    const response = await api.get<BackendCNVAssessment>(`/v1/tasks/${encodeURIComponent(taskId)}/results/rows/${encodeURIComponent(type)}/${encodeURIComponent(id)}`);
    const raw = response.adjustments?.cnvAssessment;
    if (!raw || typeof raw !== 'object') return null;
    return { id, assessment: { ...(raw as CNVAssessment), adjustmentVersion: response.version } };
  }));
  return items.reduce<Record<string, CNVAssessment>>((acc, item) => {
    if (item?.id && item.assessment) acc[item.id] = item.assessment;
    return acc;
  }, {});
}

export async function saveCNVAssessment(
  taskId: string,
  type: CNVAssessmentType,
  variantId: string,
  assessment: CNVAssessment,
  expectedVersion = 0,
): Promise<CNVAssessment> {
  const response = await saveResultRowAdjustment(taskId, type, variantId, expectedVersion, {
    cnvAssessment: { ...assessment, cnvId: variantId },
  }, 'CNV evidence assessment updated');
  return { ...assessment, cnvId: variantId, isUserModified: true, updatedAt: new Date().toISOString(), adjustmentVersion: response.adjustment.version };
}

export async function getGeneLists():Promise<GeneListOption[]>{return (await listGeneLists()).map(x=>({id:x.id,name:x.name,geneCount:x.genes.length,genes:x.genes,revision:x.revision}));}

export async function pinVariant(taskId: string, type: string, variantId: string, pinned: boolean): Promise<{ pinned: boolean }> {
  const snapshot = rowSnapshots.get(snapshotKey(taskId, type, variantId));
  if (!snapshot) throw new LocalizedError("display.unknownResultVersionRefreshFindingsBeforeContinuing571c3a");
  await saveResultRowAdjustment(taskId, type, variantId, snapshot.version, { pinned }, pinned ? '手动置顶' : '取消置顶');
  return { pinned };
}

export async function reviewVariant(taskId: string, type: string, variantId: string, reviewed: boolean): Promise<{ reviewed: boolean }> {
  const snapshot = rowSnapshots.get(snapshotKey(taskId, type, variantId));
  if (!snapshot) throw new LocalizedError("display.refreshResultsBeforeSaving87b6ee");
  await saveResultRowAdjustment(taskId, type, variantId, snapshot.version, { reviewed }, '更新复核状态');
  return { reviewed };
}

export async function focusVariant(taskId: string, type: string, variantId: string, focused: boolean): Promise<{ focused: boolean }> {
  const snapshot = rowSnapshots.get(snapshotKey(taskId, type, variantId));
  if (!snapshot) throw new LocalizedError("display.refreshResultsBeforeSaving87b6ee");
  await saveResultRowAdjustment(taskId, type, variantId, snapshot.version, { focused }, focused ? '关注变异' : '取消关注');
  return { focused };
}

export async function saveResultRowAdjustment(
  taskId: string,
  type: string,
  rowId: string,
  expectedVersion: number,
  adjustments: Record<string, unknown>,
  reason = '',
): Promise<{ adjustment: { version: number; adjustments: Record<string, unknown> } }> {
  const snapshot = rowSnapshots.get(snapshotKey(taskId, type, rowId));
  if (!snapshot?.attemptId || !snapshot.datasetVersion) throw new LocalizedError("display.unknownResultVersionRefreshBeforeSavinge77429");
  const changesEvidence=['acmgEvidence','acmgOverride','resetAcmg','cnvAssessment'].some(key=>key in adjustments);
  const existingVersion=snapshot.adjustments?.assessmentVersion;
  const existingEvidence='acmgEvidence' in (snapshot.adjustments??{})||'cnvAssessment' in (snapshot.adjustments??{})||!!snapshot.adjustments?.acmgOverride;
  const currentVersion=assessmentStatus(taskId)?.state==='ready'?assessmentStatus(taskId)?.version:undefined;
  const evidenceVersion=changesEvidence?(currentVersion??existingVersion):undefined;
  const payload = {
    clientMutationId: crypto.randomUUID(),
    expectedVersion,
    attemptId: snapshot.attemptId,
    datasetVersion: snapshot.datasetVersion,
    rowOrdinal:snapshot.rowOrdinal,
    adjustments: {...(evidenceVersion?{assessmentVersion:evidenceVersion}:{}),...adjustments},
    reason,
  };
  const focusOnly=Object.keys(adjustments).length===1 && "focused" in adjustments;
 const endpoint=`/v1/tasks/${encodeURIComponent(taskId)}/results/rows/${encodeURIComponent(type)}/${encodeURIComponent(rowId)}${focusOnly?"/focus":""}`;
  const write=()=>api.put<{ adjustment: { version: number; adjustments: Record<string, unknown> } }>(endpoint,payload);
  let response;
  try {response=await write();} catch(cause) {
    if(cause instanceof TypeError || (cause instanceof ApiError && cause.status>=500))response=await write();else throw cause;
  }
  rowSnapshots.set(snapshotKey(taskId, type, rowId), { ...snapshot, adjustments:response.adjustment.adjustments,version: Math.max(rowSnapshots.get(snapshotKey(taskId,type,rowId))?.version??0,response.adjustment.version) });
  await updateBrowserOverlay(taskId,type,{rowId,version:response.adjustment.version,adjustments:response.adjustment.adjustments}).catch(()=>undefined);
  if (typeof window !== 'undefined') window.dispatchEvent(new Event('zhiji:result-adjustment-saved'));
  if (typeof window !== 'undefined') window.dispatchEvent(new CustomEvent('zhiji:result-overlays-synced',{detail:{taskId,table:type}}));
  return response;
}

export interface ResultRowAdjustmentEvent {
  id: string;
  before: Record<string, unknown>;
  after: Record<string, unknown>;
  reason: string;
  actor: string;
  createdAt: string;
}

export function getResultRowAdjustmentHistory(taskId: string, type: string, rowId: string, signal?: AbortSignal): Promise<ResultRowAdjustmentEvent[]> {
  return api.get(`/v1/tasks/${encodeURIComponent(taskId)}/results/rows/${encodeURIComponent(type)}/${encodeURIComponent(rowId)}/history`, { signal });
}

export function clearTaskRowSnapshots(taskId:string) {
 for(const key of rowSnapshots.keys()) if(key.startsWith(taskId+'/'))rowSnapshots.delete(key);
}

export async function getOncologyResultTable(taskId: string, tab: OncologyResultTab, signal?: AbortSignal) {
  const table = await api.get<OncologyResultTable>(
    '/v1/tasks/' + encodeURIComponent(taskId) + '/results/oncology/' + encodeURIComponent(tab),
    { signal },
  );
  if (tab === 'hotspot') {
    table.rows = table.rows.map(row => {
      const variant = row.variant;
      if (!variant || variant.hotspotTargetOnly) return row;
      // Preserve saved hotspot interpretations, while decoding raw annotations like the SNV table.
      const mapped = mapSNV({ ...variant, filter: variant.filter ?? row.details?.filter });
      return { ...row, variant: { ...mapped, ...variant, variantType: mapped.variantType } };
    });
  }
  // The server's Parquet fallback returns the original column names in values.
  if (tab === 'cnv-gene' || tab === 'cnv-exon' || tab === 'cnv-chrom') {
    table.rows = table.rows.map(row => Object.hasOwn(row.values, 'Chromosome') && Object.hasOwn(row.values, 'Start')
      ? { ...row, ...mapParquetRowToOncologyRow(tab, { ...row, annotationValues: row.values }) }
      : row);
  }
  if (!signal?.aborted && table.attemptId && table.datasetVersion) {
    for (const row of table.rows) {
      const key = snapshotKey(taskId, tab, row.id);
      const previous = rowSnapshots.get(key);
      const version = row.adjustmentVersion ?? 0;
      if (previous?.attemptId === table.attemptId && previous.datasetVersion === table.datasetVersion && previous.version > version) continue;
      rowSnapshots.set(key, { attemptId: table.attemptId, datasetVersion: table.datasetVersion, version });
    }
  }
  return table;
}

const ONCOLOGY_PARQUET_SORT_MAP: Record<string, Record<string, string>> = {
  'cnv-gene': {
    gene: 'Gene', event: 'Raw_Call', scope: 'Scope', exonRange: 'Exon_Range',
    affectedExons: 'Affected_Exons', copies: 'CN_Exact', logRatio: 'Log2_Mean',
    deltaVsGeneLog2: 'Delta_Vs_Gene_Log2', zScore: 'Z_Score', meanDepth: 'Mean_Depth',
    qc: 'Soft_Filter', affectedFraction: 'Affected_Fraction',
  },
  'cnv-exon': {
    gene: 'Gene', event: 'Raw_Call', scope: 'Scope', exonRange: 'Exon_Range',
    affectedExons: 'Affected_Exons', copies: 'CN_Exact', logRatio: 'Log2_Mean',
    deltaVsGeneLog2: 'Delta_Vs_Gene_Log2', zScore: 'Z_Score', meanDepth: 'Mean_Depth',
    qc: 'Soft_Filter', affectedFraction: 'Affected_Fraction',
  },
  'cnv-chrom': {
    chromosome: 'Chromosome', event: 'Event', length: 'Length', copies: 'Copies',
    cnExact: 'CN_Exact', logRatio: 'Log2_Ratio', probes: 'Probes', depth: 'Depth',
    qc: 'Soft_Filter', loh: 'LOH_State',
  },
  fusion: {
    fusionName: 'Fusion_Name', svClass: 'SV_Class', eventType: 'Event_Type',
    filter: 'Filter', frame: 'Reading_Frame', isReciprocal: 'Is_Reciprocal',
    af: 'AF', uniqFrag: 'Uniq_Frag', dp: 'DP', meanMapq: 'Mean_MAPQ',
    spanBp: 'Span_BP', gene5: 'Gene_A', gene3: 'Gene_B',
    transcript5: 'Transcript_A', transcript3: 'Transcript_B', breakpoint5: 'Pos_A', breakpoint3: 'Pos_B',
  },
};

function mapParquetRowToOncologyRow(tab: 'cnv-gene' | 'cnv-exon' | 'cnv-chrom' | 'fusion', raw: BackendRow): import('./oncology-results').OncologyResultRow {
  const ann = (raw.annotationValues && typeof raw.annotationValues === 'object' ? raw.annotationValues : raw) as Record<string, unknown>;
  const id = s(raw.id);
  const focused = Boolean(raw.focused);
  const pinned = Boolean(raw.pinned);
  const adjustmentVersion = n(raw.adjustmentVersion);
  const chrom = s(ann.Chromosome);
  const start = nullableNumber(ann.Start);
  const end = nullableNumber(ann.End);
  const cnvInterval = chrom && start !== null && end !== null ? { chromosome: chrom, start, end } : undefined;

  if (tab === 'cnv-gene' || tab === 'cnv-exon') {
    const aff = nullableNumber(ann.Affected_Exons);
    const tot = nullableNumber(ann.Total_Exons);
    const frac = nullableNumber(ann.Affected_Fraction);
    return {
      id,
      cnvInterval,
      focused,
      pinned,
      adjustmentVersion,
      values: {
        gene: s(ann.Gene, '—'),
        event: s(ann.Raw_Call, '—'),
        scope: s(ann.Scope, '—'),
        exonRange: s(ann.Exon_Range, '—'),
        affectedExons: aff !== null && tot !== null ? `${aff}/${tot}` : (aff ?? null),
        copies: nullableNumber(ann.CN_Exact),
        logRatio: nullableNumber(ann.Log2_Mean),
        deltaVsGeneLog2: nullableNumber(ann.Delta_Vs_Gene_Log2),
        zScore: nullableNumber(ann.Z_Score),
        meanDepth: nullableNumber(ann.Mean_Depth),
        qc: s(ann.Soft_Filter, '—'),
      },
      details: {
        transcript: s(ann.Transcript, '—'),
        cytoband: s(ann.Cytoband, '—'),
        position: chrom && start !== null && end !== null ? `${chrom}:${start.toLocaleString()}-${end.toLocaleString()}` : '—',
        affectedFraction: frac !== null ? `${(frac * 100).toFixed(1)}%` : null,
        expectedCn: nullableNumber(ann.Expected_CN),
        weightSum: nullableNumber(ann.Weight_Sum),
        sampleSex: s(ann.Sample_Sex),
        isPrimaryChrom: ann.Is_Primary_Chrom === true || ann.Is_Primary_Chrom === 'true' ? 'Yes' : 'No',
        totalExons: tot,
        affectedExonsCount: aff,
      },
    };
  }

  if (tab === 'cnv-chrom') {
    const lengthBp = nullableNumber(ann.Length);
    return {
      id,
      cnvInterval,
      focused,
      pinned,
      adjustmentVersion,
      values: {
        chromosome: chrom || '—',
        event: s(ann.Event, '—'),
        interval: start !== null && end !== null ? `${start.toLocaleString()}–${end.toLocaleString()}` : '—',
        length: lengthBp === null ? null : lengthBp / 1_000_000,
        copies: nullableNumber(ann.Copies),
        cnExact: nullableNumber(ann.CN_Exact),
        logRatio: nullableNumber(ann.Log2_Ratio),
        probes: nullableNumber(ann.Probes),
        depth: nullableNumber(ann.Depth),
        loh: s(ann.LOH_State) || null,
        qc: s(ann.Soft_Filter, '—'),
      },
      details: {
        level: s(ann.Level, 'SEGMENT'),
        arm: s(ann.Arm) || null,
        fraction: nullableNumber(ann.Fraction),
        minorCopies: nullableNumber(ann.Minor_Copies),
        expectedCn: nullableNumber(ann.Expected_CN),
        weight: nullableNumber(ann.Weight),
      },
    };
  }

  // fusion (DNA SV / Fusion unified view)
  const geneA = s(ann.Gene_A);
  const geneB = s(ann.Gene_B);
  const fusionName = s(ann.Fusion_Name) || (geneA && geneB ? `${geneA}--${geneB}` : s(ann.id, '—'));
  const chromA = s(ann.Chrom_A);
  const posA = nullableNumber(ann.Pos_A);
  const chromB = s(ann.Chrom_B);
  const posB = nullableNumber(ann.Pos_B);
  const sr = n(ann.SR, 0);
  const pe = n(ann.PE, 0);
  const sc = n(ann.SC, 0);
  const isRecip = ann.Is_Reciprocal === true || ann.Is_Reciprocal === 'true';
  const isIgh = ann.Is_IGH_Rearrangement === true || ann.Is_IGH_Rearrangement === 'true';
  const recipId = s(ann.Reciprocal_Event_Id);
  return {
    id,
    focused,
    pinned,
    adjustmentVersion,
    values: {
      fusionName,
      svClass: s(ann.SV_Class, 'SV'),
      eventType: s(ann.Event_Type, '—'),
      filter: s(ann.Filter, 'PASS'),
      frame: s(ann.Reading_Frame) || null,
      isReciprocal: isRecip ? (recipId ? `Yes (${recipId})` : 'Yes') : 'No',
      af: nullableNumber(ann.AF),
      uniqFrag: nullableNumber(ann.Uniq_Frag),
      dp: nullableNumber(ann.DP),
      srPeSc: `${sr} / ${pe} / ${sc}`,
      meanMapq: nullableNumber(ann.Mean_MAPQ),
      breakpoint5: chromA && posA !== null ? `${chromA}:${posA}` : '—',
      breakpoint3: chromB && posB !== null ? `${chromB}:${posB}` : '—',
    },
    details: {
      eventId: s(ann.id),
      gene5: geneA || '—',
      gene3: geneB || '—',
      exon5: s(ann.Exon_A) || null,
      exon3: s(ann.Exon_B) || null,
      intron5: s(ann.Intron_A) || null,
      intron3: s(ann.Intron_B) || null,
      imprecise: ann.Imprecise === true || ann.Imprecise === 'true',
      cytoband5: s(ann.Cytoband_A) || null,
      cytoband3: s(ann.Cytoband_B) || null,
      transcript5: s(ann.Transcript_A) || null,
      transcript3: s(ann.Transcript_B) || null,
      strand5: s(ann.Strand_A) || null,
      strand3: s(ann.Strand_B) || null,
      consequence5: s(ann.Consequence_A) || null,
      consequence3: s(ann.Consequence_B) || null,
      role5: s(ann.Role_A) || null,
      role3: s(ann.Role_B) || null,
      orientationStatus: s(ann.Orientation_Status) || null,
      frameDetail: s(ann.Frame_Detail) || null,
      isReciprocalFlag: isRecip ? 'true' : 'false',
      reciprocalEventId: recipId || null,
      isIghRearrangement: isIgh ? 'true' : 'false',
      ighMechanism: s(ann.IGH_Mechanism) || null,
      ighRegion: s(ann.IGH_Region) || null,
      spanBp: nullableNumber(ann.Span_BP),
      splitReads: sr,
      spanningPairs: pe,
      softClips: sc,
      dupFrag: nullableNumber(ann.Dup_Frag),
      ambigFrag: nullableNumber(ann.Ambig_Frag),
      depthA: nullableNumber(ann.Depth_A),
      depthB: nullableNumber(ann.Depth_B),
      methods: s(ann.Methods) || null,
      techFlags: s(ann.Tech_Flags) || null,
    },
  };
}

// Plot the source intervals, including neutral and QC-flagged neighbours hidden
// by the results preset. Do not touch review snapshots or the user's page.
export async function getSomaticCNVTrack(
  taskId: string, table: CNVTrack, locus: CNVInterval, source: NonNullable<OncologyResultRow['cnvSource']>,
  gene: string, transcript: string, signal: AbortSignal,
) {
  const chrom = contig(locus.chromosome);
  const filters: import('@/lib/parquet-browser-sql').LocalFilter[] = [
    { column: 'Chromosome', operator: 'in', value: [...new Set([locus.chromosome, chrom, 'chr' + chrom])] },
    { column: 'Start', operator: 'lt', value: locus.end + 5_000_000 },
    { column: 'End', operator: 'gt', value: Math.max(0, locus.start - 5_000_000) },
  ];
  if (table === 'cnv-exon') {
    if (!gene || gene === '—') return [];
    filters.push({ column: 'Gene', operator: 'equals', value: gene });
    if (transcript && !['.', '—'].includes(transcript)) filters.push({ column: 'Transcript', operator: 'equals', value: transcript });
  }
  const points: OncologyCNVSegment[] = [];
  let offset = 0;
  while (true) {
    const page = await queryBrowserParquet(taskId, table, { filters, sort: 'Start', direction: 'asc', offset, limit: 200 }, signal);
    signal.throwIfAborted();
    if (page.attemptId !== source.attemptId || page.version !== source.datasetVersion)
      throw new LocalizedError('display.executionVersionChangedReloadResultscb30d5');
    for (const item of page.items) {
      const row = mapParquetRowToOncologyRow(table, item);
      if (table === 'cnv-chrom' && row.details?.level !== 'SEGMENT') continue;
      const point = cnvSignal(row, table === 'cnv-chrom');
      if (point) points.push(point);
    }
    offset += page.items.length;
    if (offset >= page.total || !page.items.length) break;
  }
  return points;
}

export async function queryOncologyParquetTable(
  taskId: string,
  tab: 'cnv-gene' | 'cnv-exon' | 'cnv-chrom' | 'fusion',
  opts: {
    page: number;
    pageSize: number;
    search?: string;
    sortKey?: string;
    sortDirection?: 'asc' | 'desc';
    locate?: import('@/lib/parquet-browser-sql').ResultTarget;
    whereExpr?: import('@/lib/somatic-filters/types').SomaticWhereNode;
  },
  signal?: AbortSignal,
): Promise<OncologyResultTable> {
  const sortCol = opts.sortKey ? (ONCOLOGY_PARQUET_SORT_MAP[tab]?.[opts.sortKey] ?? opts.sortKey) : '';
  const response = await queryBrowserParquet(
    taskId,
    tab,
    {
      offset: Math.max(0, opts.page) * opts.pageSize,
      limit: opts.pageSize,
      search: opts.search,
      sort: sortCol,
      direction: opts.sortDirection,
      whereExpr: opts.whereExpr,
      locate: opts.locate,
    },
    signal,
  );
  const rows = (response.items ?? []).map(item => {
    const mapped = mapParquetRowToOncologyRow(tab, item);
    if (mapped.cnvInterval) mapped.cnvSource = { attemptId: response.attemptId, datasetVersion: response.version };
    if (!signal?.aborted) {
      rowSnapshots.set(snapshotKey(taskId, tab, mapped.id), {
        attemptId: response.attemptId,
        datasetVersion: response.version,
        version: mapped.adjustmentVersion ?? 0,
        rowOrdinal: typeof item.rowOrdinal === 'number' ? item.rowOrdinal : undefined,
      });
    }
    return mapped;
  });
  return {
    rows,
    offset: response.offset,
    total: response.total,
    unfilteredTotal: response.unfilteredTotal ?? response.rowCount,
    attemptId: response.attemptId,
    datasetVersion: response.version,
  };
}
