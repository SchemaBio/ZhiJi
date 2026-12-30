import { SNV_INDEL_LABEL, type OncologyResultTab, type OncologyResultSummary, type OncologyResultRow } from './oncology-results';
import type { SNVSampleMetrics, SNVZygosity } from '@/lib/snv-sample-metrics';
/**
 * 分析结果详情页类型定义
 */

// ============ 任务状态 ============
export type AnalysisStatus =
  | 'waiting_for_data'
  | 'queued'
  | 'running'
  | 'completed'
  | 'failed'
  | 'cancelled'
  | 'pending_interpretation';

// ============ 分析任务详情 ============
export interface AnalysisTaskDetail {
 trioMembers?:import('@/lib/sample-parents').TrioMember[];
  template?: string;
 resultCapabilities?: string[];
  id: string;                    // UUID
  name: string;                  // 任务名称
  sampleId: string;              // 样本ID (UUID)
  normalSampleId?: string;
  normalSampleInternalId?: string;
  internalId: string;            // 内部编号
  pipeline: string;              // 分析流程名称
  pipelineId?: string;
  pipelineVersion: string;       // 流程版本
  status: AnalysisStatus;        // 任务状态
  vmStatus?: string;
  resultImportStatus?: string;
  executionPhase?: string;
  executionReasonCode?: string;
  attemptId?: string;
  phaseUpdatedAt?: string;
  bootstrapPhase?: string;
  bootstrapLastHeartbeatAt?: string;
  diagnosticHoldUntil?: string;
  diagnosticSummary?: string;
  dispatchNextRetryAt?: string;
  dispatchRetryDeadlineAt?: string;
  dispatchRetryCount?: number;
  expiresAt?: string;
  createdAt: string;             // 创建时间
  createdBy: string;             // 创建者
  retryStartedAt?: string;
  interpretationCompletedAt?: string;
  interpretationCompletedBy?: string;
  completedAt?: string;          // 完成时间
}

// ============ 质控结果 ============
export interface QCResult {
  totalReads: number | null;     // 总读数
  mappedReads: number | null;    // 比对读数
  mappingRate: number | null;    // 比对率 (0-1)
  averageDepth: number | null;   // 平均覆盖深度
  dedupDepth: number | null;     // 去重深度
  targetCoverage: number | null; // 目标区域覆盖率 (0-1)
  duplicateRate: number | null;  // 重复率 (0-1)
  q30Rate: number | null;        // Q30比例 (0-1)
  insertSize: number | null;     // 插入片段大小
  gcRatio: number | null;        // GC比例 (0-1)
  captureEfficiency: number | null;
  predictedGender: 'Male' | 'Female' | 'Unknown';  // 性别预测
  mtCoverage: number | null;     // 线粒体覆盖度 (0-1)
  mtDepth: number | null;        // 线粒体深度
}

export type QCMetricKey = keyof QCResult;

export interface QCThreshold {
  metric: QCMetricKey;
  warningMin?: number;
  warningMax?: number;
  errorMin?: number;
  errorMax?: number;
}

export type QCStatus = 'success' | 'warning' | 'danger';

// ============ 结果工作台上下文 ============
export interface QCMetric {
  key: string;
  value: number | null;
  unit?: string;
  source?: string;
  threshold?: string;
}

export interface QCMemberSummary {
  declaredGender?: string;
  predictedGender?: string;
  genderComparison?: string;
  sexMethod?: string;
  contaminationStatus?: 'pass' | 'warning' | 'indeterminate' | 'notRun';
  fingerprintHash?: string;
  sryCutoff?: number;
  memberId: string;
  memberRole: string;
  sampleId?: string;
  metrics: QCMetric[];
}

export interface ResultMember {
  id: string;
  internalId?: string;
  role: string;
  sampleId?: string;
}

export interface ResultCount {
  total: number;
  filteredTotal?: number;
  reviewed: number;
  focused: number;
}

export interface QCPairConcordance {
  status: 'match' | 'mismatch' | 'indeterminate' | 'notRun';
  concordance?: { value: number | null; unit: 'percent' | '%' | 'fraction' };
  sitesCompared?: number;
  method?: string;
}

export interface ResultContext {
  cnvReference?: 'flat' | 'external' | 'unknown';
  mode?: 'tumor_paired' | 'tumor_single' | string;
  qcPairConcordance?: QCPairConcordance;
  oncology?: Partial<Record<OncologyResultTab, OncologyResultSummary>>;
 kinship?: {status: 'ready'|'pending'|'empty'|'unavailable'|'invalid';source: string;pairs: Array<{sampleA:string;sampleB:string;relatedness:number;pedigreeRelatedness:number;ibs0:number;ibs2:number;sites:number;pedigreeParents:boolean;predictedParents:boolean;parentError:boolean;sampleDuplicationError:boolean}>};
 capabilities?: string[];
 vcfAnnotation?: {preprocessing?: Record<string,unknown>; sex_inference?: {x_sum:number;ratio:number|null;sex:string;x_hom?:number;x_haploid_alt?:number;minimum_sites?:number;female_max_ratio?:number;male_min_ratio?:number;warning?:string;reason?:string};summary?: Record<string,unknown>};
  taskUuid: string;
  executionAttemptId: string;
  importBatchId?: number;
  importStatus: 'pending' | 'running' | 'success' | 'failed' | string;
  state: 'ready' | 'importing' | 'import_failed' | 'workflow_running' | 'not_imported' | string;
  version: string;
  reference: {
    declaredId?: string;
    available: boolean;
    reason?: string;
  };
  members: ResultMember[];
  types: Record<string, ResultCount>;
  qc: QCMemberSummary[];
  permissions: { canReview: boolean; canFocus: boolean };
  parquet?: {
    available: boolean;
    tables: string[];
    preparedTables: string[];
    manifestVersion?: string;
    fieldProfileVersion?: string;
    automaticAssessmentProfile?: string;
    reason?: string;
  };
}

export interface IGVReference {
  id?: string;
  available: boolean;
  reason?: string;
  fastaURL?: string;
  indexURL?: string;
  aliasURL?: string;
  cytobandURL?: string;
  geneTrackURL?: string;
  geneTrackIndexURL?: string;
}

export interface IGVTrackDescriptor {
  id: string;
  name: string;
  type: 'alignment' | 'variant' | 'annotation' | 'wig' | string;
  format: 'bam' | 'vcf' | 'bed' | 'cram' | 'gff3' | 'bigwig' | string;
  memberId?: string;
  memberRole?: string;
  hasIndex: boolean;
  available: boolean;
  reason?: string;
}

export interface IGVSession {
	transport?: 'api';
  taskUuid: string;
  executionAttemptId: string;
  version: string;
  available: boolean;
  reason?: string;
  reference: IGVReference;
  tracks: IGVTrackDescriptor[];
}

export interface IGVTrackURL {
  id: string;
  url: string;
  indexURL?: string;
}

// ============ ACMG分类 ============
export type ACMGClassification = 
  | 'Pathogenic' 
  | 'Likely_Pathogenic' 
  | 'VUS' 
  | 'Likely_Benign' 
  | 'Benign';

// ============ SNP/InDel变异 ============
// ============ 变异审核状态 ============
export interface VariantReviewStatus {
  // Immutable result identity must survive mapping into detail/AI forms.
  rowOrdinal?: number;
  attemptId?: string;
  datasetVersion?: string;
  automaticAssessment?: import('@/lib/assessment/types').AutomaticAssessment;
  pinReasons?: string[];
  pinned: boolean;              // 重要位点：独立于历史复核
  pinSource?: 'automatic' | 'manual';
  reviewed: boolean;             // 是否已审核
  focused: boolean;             // 是否已关注
  reviewedBy?: string;           // 审核人
  reviewedAt?: string;           // 审核时间
  focusedBy?: string;           // 关注人
  focusedAt?: string;           // 关注时间
  adjustmentVersion?: number;
}

export interface ACMGEvidenceEntry {
  code: string;
  strength: 'supporting' | 'moderate' | 'strong' | 'very_strong' | 'standalone';
  source?: string;
  note?: string;
  value?: number;
}

export interface AutomaticACMGAssessment {
  priorityScore?:number;
  phenotypeCandidate?:boolean;
  annotationDetails?:{field:string;value:string}[];
  phenotypeMatch?:import('@/lib/assessment/types').PhenotypeMatch;
  phenotypePriority?:boolean;
  phenotypeResource?:string;
  referenceVersion?:string;
  classificationBasis?: import('@/lib/assessment/types').AutomaticAssessment['classificationBasis'];
  screeningNotes?: string[];
  profile: string;
  state: string;
  score: number;
  classification?: ACMGClassification;
  criteria: ACMGEvidenceEntry[];
  pending: string[];
}

export interface SNVIndel extends VariantReviewStatus {
  oncologyDetails?: Pick<OncologyResultRow, 'values' | 'details' | 'related'>;
  hotspotTargetOnly?: boolean;
  adoptedACMG?: { version: 'legacy'|'svcv4'; classification?: ACMGClassification; score?: number; state?: string; profile?: string; vusSubclass?: string; source?: string; savedAt?: string; savedBy?: string; automatic?: boolean };
  acmgSavedAt?: string; acmgSavedBy?: string; svcv4SavedAt?: string; svcv4SavedBy?: string;
  acmgAIResult?: import('@/lib/ai-assistance').AIAssistanceResult;
  activeAcmgVersion?: 'legacy' | 'svcv4';
  svcv4Assessment?: import('@/lib/svcv4').SVCv4Assessment;
  svcv4AIResult?: import('@/lib/ai-assistance').AIAssistanceResult;
  legacyAcmgClassification?: ACMGClassification;
  acmgVusSubclass?: string;
  id: string;
  gene: string;                  // 基因名
  chromosome: string;            // 染色体
  position: number;              // 位置
  ref: string;                   // 参考碱基
  alt: string;                   // 变异碱基
  variantType: 'SNV' | 'Insertion' | 'Deletion' | 'Complex';
  zygosity: SNVZygosity;
  proband?: SNVSampleMetrics;
  father?: SNVSampleMetrics;
  mother?: SNVSampleMetrics;
  alleleFrequency?: number;       // 等位基因频率
  depth: number;                 // 覆盖深度
  acmgClassification?: ACMGClassification;
  automaticAcmg?: AutomaticACMGAssessment;
  acmgEvidence?: ACMGEvidenceEntry[];
  acmgOverride?: ACMGClassification;
  acmgOverrideReason?: string;
  acmgState?: string;
  acmgAssessmentSource?: 'automatic' | 'manual_evidence' | 'manual_override';
  interpretation?: string;
  transcript: string;            // 转录本
  hgvsc: string;                 // cDNA变化
  hgvsp: string;                 // 蛋白质变化
  consequence: string;           // 变异后果
  // 扩展注释信息
  rsId?: string;                 // dbSNP ID
  clinvarId?: string;            // ClinVar ID
  clinvarSignificance?: string;  // ClinVar 临床意义
  clinvarReviewStatus?: string;
  clinvarDisease?: string;
  clinvarStars?: string;
  annotationValues?: Record<string, string>;
  gnomadAF?: number;             // gnomAD 人群频率
  gnomadEasAF?: number;          // gnomAD 东亚人群频率
  maxAF?: number;
  gnomadNhomaltXX?: number;
  gnomadNhomaltXY?: number;
  pangolinGain?: number;
  pangolinLoss?: number;
  pangolinAnnotation?: string;
  evoScore?: number;
  evoAnnotation?: string;
  alphaMissenseScore?: number;
  alphaMissenseClass?: string;
  acmgCriteria?: string[];       // ACMG 证据项
  pubmedIds?: string[];          // PubMed 文献 ID
  omimId?: string;               // OMIM ID
  diseaseAssociation?: string;   // 疾病关联
  inheritanceMode?: string;      // 遗传模式
  // 体细胞扩展指标 (schema-somatic)
  filter?: string;
  tlod?: number;
  nlod?: number;
  nalod?: number;
  popaf?: number;
  ecnth?: number;
  pon?: boolean;
  isHotspot?: boolean;
  isMultiallelic?: boolean;
  isPrimaryAlt?: boolean;
  tumorAf?: number;
  tumorAltAd?: number;
  tumorRefAd?: number;
  tumorDp?: number;
  normalAf?: number;
  normalAltAd?: number;
  normalRefAd?: number;
  normalDp?: number;
  normalArtifactRatio?: number;
  strandBiasP?: number;
  impact?: string;
  cytoband?: string;
  exon?: string;
  intron?: string;
}

// ============ CNV变异(片段级别) ============
export type CNVType = 'Amplification' | 'Deletion' | 'Normal' | 'Unknown';

export type CNVAdoptedSource = 'database' | 'quick' | 'ai' | 'clingen';

export interface CNVAdoptedAssessment {
  source: CNVAdoptedSource;
  classification?: ClinGenClassification | '缺失' | string;
  score?: number;
  criteria?: string[];
  savedAt?: string;
  savedBy?: string;
  automatic?: boolean;
}

export interface CNVSegment extends VariantReviewStatus {
  coordinateSystem?: '0-based-half-open'|'1-based-inclusive';
  interpretation?: string;
  attemptId?: string;
  annotationValues?: Record<string, string>;
  iscnCandidate?: string;
  assessment?: CNVAssessment;
  adoptedCNV?: CNVAdoptedAssessment;
  cnvAIResult?: import('@/lib/ai-assistance').AIAssistanceResult;
  id: string;
  chromosome: string;
  startPosition: number;
  endPosition: number;
  length: number;
  type: CNVType;
  copyNumber: number | null;
  copyRatio: number | null;
  log2Ratio: number | null;
  genes: string[];
  /** Raw signal weight; CNV Region segment weights are not probabilities. */
  confidence: number | null;
}

// ============ CNV变异(外显子级别) ============
export interface CNVExon extends VariantReviewStatus {
  coordinateSystem?: '0-based-half-open'|'1-based-inclusive';
  interpretation?: string;
  attemptId?: string;
  confidenceLabel?: string;
  annotationValues?: Record<string, string>;
  iscnCandidate?: string;
  assessment?: CNVAssessment;
  adoptedCNV?: CNVAdoptedAssessment;
  cnvAIResult?: import('@/lib/ai-assistance').AIAssistanceResult;
  id: string;
  gene: string;
  transcript: string;            // 转录本
  exon: string;
  chromosome: string;
  startPosition: number;
  endPosition: number;
  type: CNVType;
  copyNumber: number | null;
  copyRatio: number | null;
  log2Ratio: number | null;
  ratio: number | null;
  confidence: number | null;
}

// ============ 动态突变（STR） ============
export type STRStatus = 'Normal' | 'Premutation' | 'FullMutation' | 'Unknown';

export interface STR extends VariantReviewStatus {
  id: string;
  gene: string;
  transcript: string;            // 转录本
  locus: string;                 // 位点名称
  repeatUnit: string;            // 重复单元
  repeatCount: number;           // 重复次数
  normalRangeMin: number;        // 正常范围下限
  normalRangeMax: number;        // 正常范围上限
  status: STRStatus;
}

// ============ MEI (移动元件插入) ============
export type MEIType = 'LINE1' | 'Alu' | 'SVA' | 'Unknown';
export type MEIInsertionType = 'insertion' | 'deletion' | 'complex' | 'Unknown';

export interface MEIVariant extends VariantReviewStatus {
  id: string;
  chromosome: string;            // 染色体
  position: number;              // 插入位置
  meiType: MEIType;              // MEI类型
  insertionType: MEIInsertionType; // 插入类型
  strand: '+' | '-' | 'Unknown'; // 链方向
  length: number;                // 插入长度
  gene: string;                  // 所在基因
  transcript?: string;           // 转录本
  impact?: string;               // 影响 (如 exonic, intronic, UTR5, UTR3, intergenic)
  zygosity: 'Heterozygous' | 'Homozygous' | 'Hemizygous' | 'Unknown';
  supportingReads: number;       // 支持读数
  totalReads: number;            // 总读数
  frequency?: number;            // 人群频率
  acmgClassification?: ACMGClassification;
  clinvarId?: string;            // ClinVar ID
  diseaseAssociation?: string;   // 疾病关联
  notes?: string;                // 备注
}

// ============ 线粒体变异 ============
export type MitochondrialPathogenicity = 
  | 'Pathogenic' 
  | 'Likely_Pathogenic' 
  | 'VUS' 
  | 'Likely_Benign' 
  | 'Benign'
  | 'Unknown';

export interface MitochondrialVariant extends VariantReviewStatus {
  id: string;
  position: number;
  ref: string;
  alt: string;
  gene: string;
  heteroplasmy: number;          // 异质性比例 (0-1)
  depth: number | null;
  altReadCounts: (number | null)[];
  hgvs?: string;
  annotationValues?: Record<string, unknown>;
  mtAssessment?: { profile: string; classification: ACMGClassification; basis?: 'combination' | 'insufficient' | 'conflicting'; evidence: { code: string; strength: string; note?: string }[] };
  pathogenicity: MitochondrialPathogenicity;
  associatedDisease: string;     // 关联疾病
  haplogroup?: string;           // 单倍群
}

// ============ UPD区域 ============
export type UPDType = 'Isodisomy' | 'Heterodisomy' | 'Unknown';
export type ParentOfOrigin = 'Maternal' | 'Paternal' | 'Unknown';

export interface UPDRegion extends VariantReviewStatus {
  id: string;
  chromosome: string;
  startPosition: number;
  endPosition: number;
  length: number;
  type: UPDType;
  genes: string[];               // 涉及基因
  parentOfOrigin?: ParentOfOrigin;
}

// ============ ROH区域 ============
export interface ROHRegion extends VariantReviewStatus {
  id: string;
  chromosome: string;
  startPosition: number;
  endPosition: number;
  length: number;
  sizeMb: number;
  variantCount: number;
  homozygosity: number;
  genes: string[];
}

// ============ 标签页类型 ============
export type TabType = 'overview' | 'snv-indel' | 'cnv-segment' | 'cnv-exon' | 'str' | 'mei' | 'mt' | 'upd' | 'roh' | 'files' | OncologyResultTab;

export interface TabConfig {
  id: TabType;
  label: string;
}

export const TAB_CONFIGS: TabConfig[] = [
  { id: 'overview', label: '总览' },
  { id: 'snv-indel', label: '变异解读' },
  { id: 'files', label: '文件' },
];

export const VARIANT_TAB_CONFIGS: TabConfig[] = [
  { id: 'snv-indel', label: SNV_INDEL_LABEL },
  { id: 'cnv-segment', label: 'CNV(Region)' },
  { id: 'cnv-exon', label: 'CNV(Exon)' },
  { id: 'str', label: '动态突变' },
  { id: 'mei', label: 'MEI' },
  { id: 'mt', label: '线粒体' },
  { id: 'upd', label: 'UPD' },
  { id: 'roh', label: 'ROH' },
];

// ============ 表格筛选状态 ============
export interface TableFilterState {
  searchQuery: string;
  filters: Record<string, string | string[]>;
  columnFilters?: Array<{ column: string; operator: 'contains' | 'not_contains' | 'equals' | 'in' | 'gt' | 'gte' | 'lt' | 'lte' | 'between' | 'is_missing' | 'is_not_missing'; value?: string | string[] }>;
  somaticWhere?: import('@/lib/somatic-filters/types').SomaticWhereNode;
  sortColumn?: string;
  sortDirection?: 'asc' | 'desc';
  page: number;
  pageSize: number;
  geneListRevision?:number;
  geneListId?: string;  // 基因列表过滤
}

export const DEFAULT_FILTER_STATE: TableFilterState = {
  searchQuery: '',
  filters: {},
  page: 1,
  pageSize: 20,
  geneListId: undefined,
};

// ============ 分页结果 ============
export interface PaginatedResult<T> {
  data: T[];
  total: number;
  unfilteredTotal?: number;
  page: number;
  pageSize: number;
  columns?: string[];
  columnTypes?: Record<string, 'text' | 'number' | 'enum' | 'boolean'>;
  columnAliases?: Record<string, string[]>;
  fieldProfileVersion?: string;
  version?: string;
}


// ============ ClinGen CNV 致病性评估 ============

/**
 * ClinGen CNV 致病性分类
 * 基于 ACMG/ClinGen CNV 解读技术标准
 */
export type ClinGenClassification = 
  | 'Pathogenic'        // ≥ 0.99
  | 'Likely_Pathogenic' // 0.90 ~ 0.98
  | 'VUS'               // -0.89 ~ 0.89
  | 'Likely_Benign'     // -0.90 ~ -0.98
  | 'Benign';           // ≤ -0.99

/**
 * ClinGen 分类阈值常量
 */
export const CLINGEN_THRESHOLDS = {
  PATHOGENIC: 0.99,
  LIKELY_PATHOGENIC: 0.90,
  LIKELY_BENIGN: -0.90,
  BENIGN: -0.99,
} as const;

// ============ Section 1: 基因组内容初始评估 ============

/**
 * Section 1 Loss 证据标准
 */
export type Section1LossOption = '1A' | '1B';

export interface Section1LossCriteria {
  selected: Section1LossOption | null;
}

/**
 * Section 1 Gain 证据标准 (与Loss相同)
 */
export type Section1GainOption = '1A' | '1B';

export interface Section1GainCriteria {
  selected: Section1GainOption | null;
}

// ============ Section 2: HI/TS 基因/区域重叠 ============

/**
 * Section 2 Loss HI重叠选项
 */
export type Section2LossHIOption = 
  | '2A'    // 完全重叠已建立HI基因/区域 (1.0)
  | '2B'    // 部分重叠已建立HI区域 (0)
  | '2C-1'  // 部分重叠HI基因5'端，涉及编码序列 (0.90, range: 0.45-1.00)
  | '2C-2'  // 部分重叠HI基因5'端，仅涉及5'UTR (0, range: 0-0.45)
  | '2D-1'  // 部分重叠HI基因3'端，仅涉及3'UTR (0)
  | '2D-2'  // 部分重叠HI基因3'端，仅涉及最后外显子，有已知致病变异 (0.90, range: 0.45-0.90)
  | '2D-3'  // 部分重叠HI基因3'端，仅涉及最后外显子，无已知致病变异 (0.30, range: 0-0.45)
  | '2D-4'  // 部分重叠HI基因3'端，涉及其他外显子 (0.90, range: 0.45-1.00)
  | '2E';   // 两个断点在同一基因内 (参考PVS1)

/**
 * Section 2 Loss 良性区域重叠选项
 */
export type Section2LossBenignOption = 
  | '2F'    // 完全包含在已建立良性CNV区域内 (-1.0)
  | '2G';   // 重叠良性CNV但包含额外基因组物质 (0)

/**
 * Section 2 Loss HI预测器选项
 */
export type Section2LossHIPredictorOption = '2H'; // 多个HI预测器建议至少一个基因是HI (0.15)

export interface Section2LossCriteria {
  hiOverlap: {
    selected: Section2LossHIOption | null;
    score: number;
  };
  benignOverlap: {
    selected: Section2LossBenignOption | null;
    score: number;
  };
  hiPredictor: {
    selected: Section2LossHIPredictorOption | null;
  };
}

/**
 * Section 2 Gain TS重叠选项
 */
export type Section2GainTSOption = 
  | '2A'    // 完全重叠已建立TS基因/区域 (1.0)
  | '2B';   // 部分重叠已建立TS区域 (0)

/**
 * Section 2 Gain 良性区域重叠选项
 */
export type Section2GainBenignOption = 
  | '2C'    // 与已建立良性CNV基因内容相同 (-1.0)
  | '2D'    // 小于已建立良性CNV，断点不中断蛋白编码基因 (-1.0)
  | '2E'    // 小于已建立良性CNV，断点可能中断蛋白编码基因 (0)
  | '2F'    // 大于已建立良性CNV，不包含额外蛋白编码基因 (-0.90, range: 0 to -1.00)
  | '2G';   // 重叠良性CNV但包含额外基因组物质 (0)

/**
 * Section 2 Gain HI基因重叠选项
 */
export type Section2GainHIOption = 
  | '2H'    // HI基因完全包含在CNV内 (0)
  | '2I'    // 两个断点在同一基因内 (参考PVS1)
  | '2J'    // 一个断点在已建立HI基因内，表型不一致或未知 (0)
  | '2K'    // 一个断点在已建立HI基因内，表型高度特异且一致 (0.45)
  | '2L';   // 断点在无临床意义基因内 (0)

export interface Section2GainCriteria {
  tsOverlap: {
    selected: Section2GainTSOption | null;
    score: number;
  };
  benignOverlap: {
    selected: Section2GainBenignOption | null;
    score: number;
  };
  hiOverlap: {
    selected: Section2GainHIOption | null;
    score: number;
  };
}

// ============ Section 3: 基因数量评估 ============

export interface Section3Criteria {
  defaulted?: boolean;
  confirmed?: boolean;
  geneCount: number;
}

// ============ Section 4: 文献和数据库证据 ============

/**
 * Section 4 De Novo 证据
 */
export interface Section4DeNovoCriteria {
  // 4A: 高度特异且独特的表型
  '4A': { confirmedCount: number; assumedCount: number };
  // 4B: 高度特异但不独特的表型
  '4B': { confirmedCount: number; assumedCount: number };
  // 4C: 一致但不高度特异的表型
  '4C': { confirmedCount: number; assumedCount: number };
  // 4D: 不一致的表型
  '4D': { count: number; score: number };
}

/**
 * Section 4 未知遗传证据
 */
export interface Section4UnknownInheritanceCriteria {
  // 4E: 高度特异表型，遗传未知
  '4E': { count: number };
}

/**
 * Section 4 分离证据
 */
export interface Section4SegregationCriteria {
  // 4F: 每个独立家系观察到 3–4 次分离，+0.15
  '4F': number;
  // 4G: 每个独立家系观察到 5–6 次分离，+0.30
  '4G': number;
  // 4H: 每个独立家系观察到至少 7 次分离，+0.45
  '4H': number;
}

/**
 * Section 4 非分离证据
 */
export interface Section4NonSegregationCriteria {
  // 4I: 未在受累家属中发现
  '4I': { familyCount: number; score: number };
  // 4J: 在未受累家属中发现（特异表型）
  '4J': { familyCount: number; score: number };
  // 4K: 在未受累家属中发现（非特异表型）
  '4K': { familyCount: number; score: number };
}

/**
 * Section 4 病例对照证据
 */
export interface Section4CaseControlCriteria {
  // 4L: 病例中显著增加（特异表型）
  '4L': { studyCount: number; score: number };
  // 4M: 病例中显著增加（非特异表型）
  '4M': { studyCount: number; score: number };
  // 4N: 病例与对照无显著差异
  '4N': { studyCount: number; score: number };
  // 4O: 与常见人群变异重叠
  '4O': { score: number };
}

export interface Section4Criteria {
  aiReviewed?: Array<{code:string;scoreHundredths:number;sourceIds:string[];reason:string}>;
  deNovo: Section4DeNovoCriteria;
  unknownInheritance: Section4UnknownInheritanceCriteria;
  segregation: Section4SegregationCriteria;
  nonSegregation: Section4NonSegregationCriteria;
  caseControl: Section4CaseControlCriteria;
}

// ============ Section 5: 遗传模式/家族史 ============

/**
 * Section 5 De Novo 选项
 */
export type Section5DeNovoOption = '5A'; // 使用Section 4的de novo评分

/**
 * Section 5 遗传选项
 */
export type Section5InheritedOption = 
  | '5B'    // 特异表型，无家族史，遗传自未受累父母 (-0.30, range: 0 to -0.45)
  | '5C'    // 非特异表型，无家族史，遗传自未受累父母 (-0.15, range: 0 to -0.30)
  | '5D';   // CNV与家族中一致表型分离 (使用Section 4分离评分)

/**
 * Section 5 非分离选项
 */
export type Section5NonSegregationOption = '5E'; // 使用Section 4的非分离评分

/**
 * Section 5 其他选项
 */
export type Section5OtherOption = 
  | '5F'    // 遗传信息不可用或无信息 (0)
  | '5G'    // 遗传信息不可用，非特异表型与类似病例一致 (0.10, range: 0 to 0.15)
  | '5H';   // 遗传信息不可用，高度特异表型与类似病例一致 (0.30, range: 0 to 0.30)

export interface Section5Criteria {
  deNovo: {
    selected: Section5DeNovoOption | null;
    score: number;
  };
  inherited: {
    selected: Section5InheritedOption | null;
    score: number;
  };
  nonSegregation: {
    selected: Section5NonSegregationOption | null;
    score: number;
  };
  other: {
    selected: Section5OtherOption | null;
    score: number;
  };
}

// ============ 完整评估数据模型 ============

/**
 * Loss 评估标准
 */
export interface LossAssessmentCriteria {
  aiReview?: {result: import('@/lib/ai-assistance').AIAssistanceResult; appliedCodes:string[]; autoFilled?:boolean; defaultedFields?:string[]; skippedCodes?:string[]; clinicalContext?:{diseaseId:string;inheritance:string}; reviewedAt:string};
  section1: Section1LossCriteria;
  section2: Section2LossCriteria;
  section3: Section3Criteria;
  section4: Section4Criteria;
  section5: Section5Criteria;
}

/**
 * Gain 评估标准
 */
export interface GainAssessmentCriteria {
  aiReview?: LossAssessmentCriteria['aiReview'];
  section1: Section1GainCriteria;
  section2: Section2GainCriteria;
  section3: Section3Criteria;
  section4: Section4Criteria;
  section5: Section5Criteria;
}

/**
 * 各部分评分结果
 */
export interface SectionScores {
  section1: number;
  section2: number;
  section3: number;
  section4: number;
  section5: number;
}

/**
 * CNV 致病性评估完整数据模型
 */
export interface CNVAssessment {
  assessmentState?: 'evaluated' | 'insufficient_evidence';
  assessmentVersion?: string;
  id: string;
  cnvId: string;
  cnvType: CNVType;
  
  // 各部分证据选择
  criteria: LossAssessmentCriteria | GainAssessmentCriteria;
  
  // 计算结果
  sectionScores: SectionScores;
  totalScore: number;
  classification: ClinGenClassification;
  
  // 元数据
  autoEvidenceNotes?: string[];
  isAutoCalculated: boolean;
  isUserModified: boolean;
  createdAt: string;
  updatedAt: string;
  createdBy?: string;
  updatedBy?: string;
  adjustmentVersion?: number;
}

/**
 * 评分结果
 */
export interface ScoreResult {
  sectionScores: SectionScores;
  totalScore: number;
  classification: ClinGenClassification;
}

// ============ 默认值工厂函数 ============

/**
 * 创建默认的 Section 4 标准
 */
export function createDefaultSection4Criteria(): Section4Criteria {
  return {
    deNovo: {
      '4A': { confirmedCount: 0, assumedCount: 0 },
      '4B': { confirmedCount: 0, assumedCount: 0 },
      '4C': { confirmedCount: 0, assumedCount: 0 },
      '4D': { count: 0, score: 0 },
    },
    unknownInheritance: {
      '4E': { count: 0 },
    },
    segregation: {
      '4F': 0,
      '4G': 0,
      '4H': 0,
    },
    nonSegregation: {
      '4I': { familyCount: 0, score: 0 },
      '4J': { familyCount: 0, score: 0 },
      '4K': { familyCount: 0, score: 0 },
    },
    caseControl: {
      '4L': { studyCount: 0, score: 0 },
      '4M': { studyCount: 0, score: 0 },
      '4N': { studyCount: 0, score: 0 },
      '4O': { score: 0 },
    },
  };
}

/**
 * 创建默认的 Section 5 标准
 */
export function createDefaultSection5Criteria(): Section5Criteria {
  return {
    deNovo: { selected: null, score: 0 },
    inherited: { selected: null, score: 0 },
    nonSegregation: { selected: null, score: 0 },
    other: { selected: null, score: 0 },
  };
}

/**
 * 创建默认的 Loss 评估标准
 */
export function createDefaultLossAssessmentCriteria(): LossAssessmentCriteria {
  return {
    section1: { selected: null },
    section2: {
      hiOverlap: { selected: null, score: 0 },
      benignOverlap: { selected: null, score: 0 },
      hiPredictor: { selected: null },
    },
    section3: { geneCount: 0 },
    section4: createDefaultSection4Criteria(),
    section5: createDefaultSection5Criteria(),
  };
}

/**
 * 创建默认的 Gain 评估标准
 */
export function createDefaultGainAssessmentCriteria(): GainAssessmentCriteria {
  return {
    section1: { selected: null },
    section2: {
      tsOverlap: { selected: null, score: 0 },
      benignOverlap: { selected: null, score: 0 },
      hiOverlap: { selected: null, score: 0 },
    },
    section3: { geneCount: 0 },
    section4: createDefaultSection4Criteria(),
    section5: createDefaultSection5Criteria(),
  };
}

/**
 * 创建默认的评分结果
 */
export function createDefaultSectionScores(): SectionScores {
  return {
    section1: 0,
    section2: 0,
    section3: 0,
    section4: 0,
    section5: 0,
  };
}
