import type {
  CNVChromFilterRules,
  CNVExonFilterRules,
  CNVGeneFilterRules,
  FusionFilterRules,
  SNVFilterRules,
  SomaticAnalysisMode,
  SomaticFilterState,
  SomaticWhereNode,
} from './types';

const SNV_ARTIFACT_TAGS = [
  'panel_of_normals',
  'strand_bias',
  'strict_strand',
  'multiallelic',
  'clustered_events',
  'slippage',
  'weak_evidence',
];

const SV_GERMLINE_PON_TAGS = ['germline', 'pon', 'panel_of_normals'];
const SV_SHORT_AMBIG_TAGS = ['short_event', 'ambiguous_mapping'];

function andAll(nodes: SomaticWhereNode[]): SomaticWhereNode | undefined {
  if (nodes.length === 0) return undefined;
  if (nodes.length === 1) return nodes[0];
  return { kind: 'and', children: nodes };
}

function wrapExemptions(core: SomaticWhereNode | undefined, exemptMarked: boolean, snv?: SNVFilterRules): SomaticWhereNode | undefined {
  if (!core) return undefined;
  const branches: SomaticWhereNode[] = [core];
  if (snv?.exemptHotspot) {
    // Force-genotyped catalog alleles include sites with no tumor evidence.
    const supported: SomaticWhereNode[] = [
      { kind: 'cmp', column: 'is_hotspot', op: '=', value: true },
      { kind: 'cmp', column: 'Tumor_Alt_AD', op: '>=', value: snv.minTumorAltAdEnabled ? Math.max(1, snv.minTumorAltAd) : 1 },
    ];
    if (snv.minTlodEnabled) {
      supported.push({ kind: 'cmp', column: 'TLOD', op: '>=', value: snv.minTlod });
    }
    branches.push({ kind: 'and', children: supported });
  }
  if (exemptMarked) {
    branches.push({ kind: 'cmp', column: 'focused', op: '=', value: true });
    branches.push({ kind: 'cmp', column: 'pinned', op: '=', value: true });
  }
  return branches.length === 1 ? core : { kind: 'or', children: branches };
}

function compileSNV(rules: SNVFilterRules, mode: SomaticAnalysisMode, executionMode: 'dynamic' | 'tag'): SomaticWhereNode | undefined {
  const preds: SomaticWhereNode[] = [];
  if (executionMode === 'tag' || rules.useTagOnly) {
    preds.push({ kind: 'cmp', column: 'Filter', op: '=', value: 'PASS' });
    if (rules.codingImpactOnly) {
      preds.push({ kind: 'in', column: 'Impact', values: ['HIGH', 'MODERATE'] });
    }
    return wrapExemptions(andAll(preds), rules.exemptMarked, rules);
  }

  if (rules.excludeArtifactTags) {
    preds.push({ kind: 'cmp', column: 'PON', op: '!=', value: true });
    preds.push({ kind: 'tag_excludes', column: 'Filter', tags: SNV_ARTIFACT_TAGS, delimiter: ';' });
  }
  if (rules.minTlodEnabled) {
    preds.push({ kind: 'cmp', column: 'TLOD', op: '>=', value: rules.minTlod });
  }
  if (rules.minTumorAfEnabled) {
    preds.push({ kind: 'cmp', column: 'Tumor_AF', op: '>=', value: rules.minTumorAf });
  }
  if (rules.minTumorDpEnabled) {
    preds.push({ kind: 'cmp', column: 'Tumor_DP', op: '>=', value: rules.minTumorDp });
  }
  if (rules.minTumorAltAdEnabled) {
    preds.push({ kind: 'cmp', column: 'Tumor_Alt_AD', op: '>=', value: rules.minTumorAltAd });
  }

  if (rules.germlineFilterEnabled) {
    const popLow: SomaticWhereNode = {
      kind: 'and',
      children: [
        { kind: 'tag_excludes', column: 'Filter', tags: ['germline'], delimiter: ';' },
        {
          kind: 'or',
          children: [
            { kind: 'is_null', column: 'POPAF' },
            { kind: 'cmp', column: 'POPAF', op: '>=', value: rules.minPopaf },
          ],
        },
        {
          kind: 'or',
          children: [
            { kind: 'is_null', column: 'GnomAD_AF' },
            { kind: 'cmp', column: 'GnomAD_AF', op: '<=', value: rules.maxGnomadAf },
          ],
        },
      ],
    };
    if (mode === 'pair') {
      // Pair mode: NLOD >= minNlod proves somatic origin even when POPAF is moderate (e.g. BRCA2 NLOD=607)
      preds.push({
        kind: 'or',
        children: [{ kind: 'cmp', column: 'NLOD', op: '>=', value: rules.minNlod }, popLow],
      });
    } else {
      preds.push(popLow);
    }
  }

  if (mode === 'pair' && rules.normalArtifactGuardEnabled) {
    preds.push({
      kind: 'or',
      children: [
        { kind: 'is_null', column: 'NALOD' },
        { kind: 'cmp', column: 'NALOD', op: '<=', value: rules.maxNalod },
      ],
    });
    preds.push({
      kind: 'or',
      children: [
        { kind: 'is_null', column: 'Normal_Alt_AD' },
        { kind: 'cmp', column: 'Normal_Alt_AD', op: '<', value: rules.maxNormalAltAd },
        { kind: 'cmp', column: 'Normal_Artifact_Ratio', op: '<', value: rules.maxNormalArtifactRatio },
      ],
    });
  }

  if (rules.codingImpactOnly) {
    preds.push({ kind: 'in', column: 'Impact', values: ['HIGH', 'MODERATE'] });
  }

  return wrapExemptions(andAll(preds), rules.exemptMarked, rules);
}

function compileCNVGene(rules: CNVGeneFilterRules, executionMode: 'dynamic' | 'tag'): SomaticWhereNode | undefined {
  if (executionMode === 'tag' || rules.useTagOnly) {
    return wrapExemptions({ kind: 'cmp', column: 'Soft_Filter', op: '=', value: 'PASS' }, rules.exemptMarked);
  }
  const preds: SomaticWhereNode[] = [];
  if (rules.primaryChromOnly) {
    preds.push({ kind: 'cmp', column: 'Is_Primary_Chrom', op: '=', value: true });
  }
  if (rules.minAffectedExons > 0) {
    preds.push({ kind: 'cmp', column: 'Total_Exons', op: '>=', value: rules.minAffectedExons });
  }
  if (rules.minAbsZScore > 0) {
    preds.push({ kind: 'abs_gte', column: 'Z_Score', value: rules.minAbsZScore });
  }
  if (rules.excludeNeutral) {
    const delCond: SomaticWhereNode = {
      kind: 'scaled_cn_cmp',
      cnColumn: 'CN_Exact',
      expectedColumn: 'Expected_CN',
      op: '<=',
      diploidThreshold: rules.hetDelCn,
    };
    const ampCond: SomaticWhereNode = {
      kind: 'scaled_cn_cmp',
      cnColumn: 'CN_Exact',
      expectedColumn: 'Expected_CN',
      op: '>=',
      diploidThreshold: rules.gainCn,
      haploidFloor: 1.8,
    };
    preds.push({ kind: 'or', children: [delCond, ampCond] });
  }
  if (rules.minAffectedFraction > 0) {
    const extremeDel: SomaticWhereNode = {
      kind: 'scaled_cn_cmp',
      cnColumn: 'CN_Exact',
      expectedColumn: 'Expected_CN',
      op: '<=',
      diploidThreshold: rules.homDelCn,
    };
    const extremeAmp: SomaticWhereNode = {
      kind: 'scaled_cn_cmp',
      cnColumn: 'CN_Exact',
      expectedColumn: 'Expected_CN',
      op: '>=',
      diploidThreshold: rules.ampCn,
      haploidFloor: 2.5,
    };
    preds.push({
      kind: 'or',
      children: [
        { kind: 'cmp', column: 'Affected_Fraction', op: '>=', value: rules.minAffectedFraction },
        extremeDel,
        extremeAmp,
      ],
    });
  }
  return wrapExemptions(andAll(preds), rules.exemptMarked);
}

function compileCNVExon(rules: CNVExonFilterRules, executionMode: 'dynamic' | 'tag'): SomaticWhereNode | undefined {
  if (executionMode === 'tag' || rules.useTagOnly) {
    return wrapExemptions({ kind: 'cmp', column: 'Soft_Filter', op: '=', value: 'PASS' }, rules.exemptMarked);
  }
  const preds: SomaticWhereNode[] = [];
  if (rules.primaryChromOnly) {
    preds.push({ kind: 'cmp', column: 'Is_Primary_Chrom', op: '=', value: true });
  }
  if (rules.excludeNeutral) {
    const delCond: SomaticWhereNode = {
      kind: 'scaled_cn_cmp',
      cnColumn: 'CN_Exact',
      expectedColumn: 'Expected_CN',
      op: '<=',
      diploidThreshold: rules.hetDelCn,
    };
    const ampCond: SomaticWhereNode = {
      kind: 'scaled_cn_cmp',
      cnColumn: 'CN_Exact',
      expectedColumn: 'Expected_CN',
      op: '>=',
      diploidThreshold: rules.gainCn,
      haploidFloor: 1.8,
    };
    preds.push({ kind: 'or', children: [delCond, ampCond] });

    // Tiered exon-run gating (k >= 3, k == 2, k == 1) matching Section 4.2B
    const kGe3: SomaticWhereNode = {
      kind: 'and',
      children: [
        { kind: 'cmp', column: 'Affected_Exons', op: '>=', value: 3 },
        { kind: 'abs_gte', column: 'Z_Score', value: rules.minAbsZScore },
      ],
    };
    const kEq2: SomaticWhereNode = {
      kind: 'and',
      children: [
        { kind: 'cmp', column: 'Affected_Exons', op: '=', value: 2 },
        { kind: 'abs_gte', column: 'Z_Score', value: rules.minAbsZScore },
        {
          kind: 'or',
          children: [
            { kind: 'cmp', column: 'Scope', op: '=', value: 'FULL_GENE' },
            { kind: 'scaled_cn_cmp', cnColumn: 'CN_Exact', expectedColumn: 'Expected_CN', op: '<=', diploidThreshold: rules.subgenic2ExonHetDelCn },
            { kind: 'scaled_cn_cmp', cnColumn: 'CN_Exact', expectedColumn: 'Expected_CN', op: '>=', diploidThreshold: rules.subgenic2ExonGainCn, haploidFloor: 1.8 },
          ],
        },
      ],
    };
    const kEq1: SomaticWhereNode = {
      kind: 'and',
      children: [
        { kind: 'cmp', column: 'Affected_Exons', op: '=', value: 1 },
        { kind: 'abs_gte', column: 'Z_Score', value: rules.singleExonMinZ },
        {
          kind: 'or',
          children: [
            { kind: 'scaled_cn_cmp', cnColumn: 'CN_Exact', expectedColumn: 'Expected_CN', op: '<=', diploidThreshold: rules.singleExonHomDelCn },
            { kind: 'scaled_cn_cmp', cnColumn: 'CN_Exact', expectedColumn: 'Expected_CN', op: '>=', diploidThreshold: rules.singleExonAmpCn, haploidFloor: 2.5 },
          ],
        },
      ],
    };
    preds.push({ kind: 'or', children: [kGe3, kEq2, kEq1] });
  }
  return wrapExemptions(andAll(preds), rules.exemptMarked);
}

function compileCNVChrom(rules: CNVChromFilterRules, executionMode: 'dynamic' | 'tag'): SomaticWhereNode | undefined {
  if (executionMode === 'tag' || rules.useTagOnly) {
    return wrapExemptions({ kind: 'cmp', column: 'Soft_Filter', op: '=', value: 'PASS' }, rules.exemptMarked);
  }
  const preds: SomaticWhereNode[] = [];
  if (rules.primaryChromOnly) {
    preds.push({ kind: 'cmp', column: 'Is_Primary_Chrom', op: '=', value: true });
  }
  if (rules.excludeAntitarget) {
    preds.push({ kind: 'cmp', column: 'Is_Antitarget', op: '!=', value: true });
  }
  if (rules.minProbes > 0) {
    preds.push({ kind: 'cmp', column: 'Probes', op: '>=', value: rules.minProbes });
  }
  if (rules.delCnMax < 2.0 || rules.ampCnMin > 2.0) {
    preds.push({
      kind: 'or',
      children: [
        { kind: 'scaled_cn_cmp', cnColumn: 'CN_Exact', expectedColumn: 'Expected_CN', op: '<=', diploidThreshold: rules.delCnMax },
        { kind: 'scaled_cn_cmp', cnColumn: 'CN_Exact', expectedColumn: 'Expected_CN', op: '>=', diploidThreshold: rules.ampCnMin, haploidFloor: 1.8 },
      ],
    });
  }
  return wrapExemptions(andAll(preds), rules.exemptMarked);
}

function compileFusion(rules: FusionFilterRules, executionMode: 'dynamic' | 'tag'): SomaticWhereNode | undefined {
  const preds: SomaticWhereNode[] = [];
  if (executionMode === 'tag' || rules.useTagOnly) {
    preds.push({ kind: 'cmp', column: 'Filter', op: '=', value: 'PASS' });
  } else {
    if (rules.excludeGermlinePon) {
      preds.push({ kind: 'tag_excludes', column: 'Filter', tags: SV_GERMLINE_PON_TAGS, delimiter: ';' });
    }
    if (rules.excludeShortAmbiguous) {
      preds.push({ kind: 'tag_excludes', column: 'Filter', tags: SV_SHORT_AMBIG_TAGS, delimiter: ';' });
    }
    if (rules.minUniqFragEnabled) {
      preds.push({ kind: 'cmp', column: 'Uniq_Frag', op: '>=', value: rules.minUniqFrag });
    }
    if (rules.minAfEnabled) {
      preds.push({ kind: 'cmp', column: 'AF', op: '>=', value: rules.minAf });
    }
    if (rules.minDpEnabled) {
      preds.push({ kind: 'cmp', column: 'DP', op: '>=', value: rules.minDp });
    }
    if (rules.minMeanMapqEnabled) {
      preds.push({ kind: 'cmp', column: 'Mean_MAPQ', op: '>=', value: rules.minMeanMapq });
    }
  }
  // Quick business slices apply in both tag and dynamic modes
  if (rules.fusionsOnly) {
    preds.push({ kind: 'in', column: 'SV_Class', values: ['FUSION', 'IGH_HIJACK'] });
  }
  if (rules.inFrameOnly) {
    preds.push({ kind: 'cmp', column: 'Reading_Frame', op: '=', value: 'IN_FRAME' });
  }
  if (rules.reciprocalOnly) {
    preds.push({ kind: 'cmp', column: 'Is_Reciprocal', op: '=', value: true });
  }
  if (rules.ighOnly) {
    preds.push({ kind: 'cmp', column: 'Is_IGH_Rearrangement', op: '=', value: true });
  }
  return wrapExemptions(andAll(preds), rules.exemptMarked);
}

/**
 * Compiles a SomaticFilterState into a safe structured AST (`SomaticWhereNode`)
 * for DuckDB-Wasm SQL compilation. Returns `undefined` when no filtering is active (`raw_all`).
 */
export function compileSomaticFilter(state: SomaticFilterState): SomaticWhereNode | undefined {
  // The imported overview counts only PASS rows, even when additional rows are marked.
  if (state.preset === 'strict_default' && state.executionMode === 'tag' &&
      (state.table === 'cnv-gene' || state.table === 'cnv-exon' || state.table === 'cnv-chrom')) {
    return { kind: 'cmp', column: 'Soft_Filter', op: '=', value: 'PASS' };
  }
  if (state.preset === 'raw_all' && state.executionMode !== 'tag') {
    // Still allow quick slices if toggled on in raw_all
    if (state.table === 'fusion') {
      const hasSlice = state.rules.fusionsOnly || state.rules.inFrameOnly || state.rules.reciprocalOnly || state.rules.ighOnly;
      if (!hasSlice) return undefined;
    } else if (state.table === 'snv-indel') {
      if (!state.rules.codingImpactOnly) return undefined;
    } else {
      return undefined;
    }
  }
  switch (state.table) {
    case 'snv-indel':
      return compileSNV(state.rules, state.mode, state.executionMode);
    case 'cnv-gene':
      return compileCNVGene(state.rules, state.executionMode);
    case 'cnv-exon':
      return compileCNVExon(state.rules, state.executionMode);
    case 'cnv-chrom':
      return compileCNVChrom(state.rules, state.executionMode);
    case 'fusion':
      return compileFusion(state.rules, state.executionMode);
  }
}

const FILTER_TAG_LABELS: Record<string, string> = {
  PASS: 'PASS',
  weak_evidence: '肿瘤支持度不足 (TLOD/VAF)',
  germline: '疑似胚系变异',
  normal_artifact: '对照样本假象',
  panel_of_normals: 'PoN 背景黑名单',
  strand_bias: '链偏倚',
  strict_strand: '单链支持不足',
  multiallelic: '多等位复杂位点',
  clustered_events: '单倍型聚集事件',
  slippage: '短串联重复滑移',
  neutral_cn: '拷贝数中性',
  low_exon_count: '覆盖外显子数不足',
  low_z_score: 'Z-Score 未达显著阈值',
  low_affected_fraction: '受累外显子比例不足',
  subgenic_2exon_cn_threshold: '亚基因 2 外显子拷贝数偏移不足',
  single_exon_cn_threshold: '单外显子拷贝数未达极端阈值',
  single_exon_non_extreme: '单外显子非纯合缺失/高扩增',
  relaxed_seed: '宽松种子候选（未通过严格门控）',
  non_primary_chrom: '非主核染色体',
  antitarget: 'Antitarget 背景区间',
  low_probes: '探针数不足',
  pon: 'SV PoN 背景',
  low_support: '支持片段不足',
  short_event: '短片段伪事件',
  ambiguous_mapping: '比对模糊',
};

export function splitFilterTags(raw: string | undefined | null): string[] {
  if (!raw) return [];
  return String(raw)
    .split(';')
    .map(s => s.trim())
    .filter(Boolean);
}

export function describeFilterTag(tag: string): string {
  return FILTER_TAG_LABELS[tag] ?? tag;
}
