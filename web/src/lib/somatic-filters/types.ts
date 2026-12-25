export type SomaticFilterTable = 'snv-indel' | 'cnv-gene' | 'cnv-exon' | 'cnv-chrom' | 'fusion';

export type SomaticAnalysisMode = 'pair' | 'tumor_only';

export type SomaticPresetId = 'strict_default' | 'sensitive' | 'raw_all' | 'custom';

export type SomaticExecutionMode = 'dynamic' | 'tag';

export interface SNVFilterRules {
  useTagOnly: boolean;
  minTlodEnabled: boolean;
  minTlod: number;
  minTumorAfEnabled: boolean;
  minTumorAf: number;
  minTumorDpEnabled: boolean;
  minTumorDp: number;
  minTumorAltAdEnabled: boolean;
  minTumorAltAd: number;
  germlineFilterEnabled: boolean;
  minNlod: number;
  minPopaf: number;
  maxGnomadAf: number;
  normalArtifactGuardEnabled: boolean;
  maxNalod: number;
  maxNormalAltAd: number;
  maxNormalArtifactRatio: number;
  excludeArtifactTags: boolean;
  codingImpactOnly: boolean;
  exemptHotspot: boolean;
  exemptMarked: boolean;
}

export interface CNVGeneFilterRules {
  useTagOnly: boolean;
  primaryChromOnly: boolean;
  excludeNeutral: boolean;
  homDelCn: number;
  hetDelCn: number;
  gainCn: number;
  ampCn: number;
  minAffectedExons: number;
  minAbsZScore: number;
  minAffectedFraction: number;
  exemptMarked: boolean;
}

export interface CNVExonFilterRules {
  useTagOnly: boolean;
  primaryChromOnly: boolean;
  excludeNeutral: boolean;
  homDelCn: number;
  hetDelCn: number;
  gainCn: number;
  ampCn: number;
  minAbsZScore: number;
  subgenic2ExonHetDelCn: number;
  subgenic2ExonGainCn: number;
  singleExonHomDelCn: number;
  singleExonAmpCn: number;
  singleExonMinZ: number;
  exemptMarked: boolean;
}

export interface CNVChromFilterRules {
  useTagOnly: boolean;
  primaryChromOnly: boolean;
  excludeAntitarget: boolean;
  minProbes: number;
  delCnMax: number;
  ampCnMin: number;
  exemptMarked: boolean;
}

export interface FusionFilterRules {
  useTagOnly: boolean;
  excludeGermlinePon: boolean;
  excludeShortAmbiguous: boolean;
  minUniqFragEnabled: boolean;
  minUniqFrag: number;
  minAfEnabled: boolean;
  minAf: number;
  minDpEnabled: boolean;
  minDp: number;
  minMeanMapqEnabled: boolean;
  minMeanMapq: number;
  fusionsOnly: boolean;
  inFrameOnly: boolean;
  reciprocalOnly: boolean;
  ighOnly: boolean;
  exemptMarked: boolean;
}

export type SomaticFilterState =
  | { table: 'snv-indel'; mode: SomaticAnalysisMode; preset: SomaticPresetId; executionMode: SomaticExecutionMode; rules: SNVFilterRules }
  | { table: 'cnv-gene'; mode: SomaticAnalysisMode; preset: SomaticPresetId; executionMode: SomaticExecutionMode; rules: CNVGeneFilterRules }
  | { table: 'cnv-exon'; mode: SomaticAnalysisMode; preset: SomaticPresetId; executionMode: SomaticExecutionMode; rules: CNVExonFilterRules }
  | { table: 'cnv-chrom'; mode: SomaticAnalysisMode; preset: SomaticPresetId; executionMode: SomaticExecutionMode; rules: CNVChromFilterRules }
  | { table: 'fusion'; mode: SomaticAnalysisMode; preset: SomaticPresetId; executionMode: SomaticExecutionMode; rules: FusionFilterRules };

export interface FilterEvaluationSummary {
  filteredTotal: number;
  unfilteredTotal: number;
  excludedCount: number;
  preset: SomaticPresetId;
}

// Structured whitelist AST compiled safely by parquet-browser-sql.ts into DuckDB SQL.
export type SomaticWhereNode =
  | { kind: 'and'; children: SomaticWhereNode[] }
  | { kind: 'or'; children: SomaticWhereNode[] }
  | { kind: 'not'; child: SomaticWhereNode }
  | { kind: 'cmp'; column: string; op: '=' | '!=' | '>' | '>=' | '<' | '<='; value: string | number | boolean }
  | { kind: 'in'; column: string; values: Array<string | number> }
  | { kind: 'is_null'; column: string }
  | { kind: 'is_not_null'; column: string }
  | { kind: 'abs_gte'; column: string; value: number }
  | { kind: 'tag_has'; column: string; tag: string; delimiter?: string }
  | { kind: 'tag_excludes'; column: string; tags: string[]; delimiter?: string }
  | { kind: 'scaled_cn_cmp'; cnColumn: string; expectedColumn: string; op: '<=' | '>='; diploidThreshold: number; haploidFloor?: number; haploidScale?: number };
