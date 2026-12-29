import type {
  CNVChromFilterRules,
  CNVExonFilterRules,
  CNVGeneFilterRules,
  FusionFilterRules,
  SNVFilterRules,
  SomaticAnalysisMode,
  SomaticFilterState,
  SomaticFilterTable,
  SomaticPresetId,
} from './types';

export function defaultSNVRules(mode: SomaticAnalysisMode, preset: Exclude<SomaticPresetId, 'custom'>): SNVFilterRules {
  if (preset === 'raw_all') {
    return {
      useTagOnly: false,
      minTlodEnabled: false,
      minTlod: 6.3,
      minTumorAfEnabled: false,
      minTumorAf: 0.01,
      minTumorDpEnabled: false,
      minTumorDp: 20,
      minTumorAltAdEnabled: false,
      minTumorAltAd: 3,
      germlineFilterEnabled: false,
      minNlod: 2.2,
      minPopaf: 2.0,
      maxGnomadAf: 0.01,
      normalArtifactGuardEnabled: false,
      maxNalod: 2.3,
      maxNormalAltAd: 2,
      maxNormalArtifactRatio: 0.2,
      excludeArtifactTags: false,
      codingImpactOnly: false,
      exemptHotspot: true,
      exemptMarked: true,
    };
  }
  if (preset === 'sensitive') {
    return {
      useTagOnly: false,
      minTlodEnabled: true,
      minTlod: 4.0,
      minTumorAfEnabled: true,
      minTumorAf: 0.005,
      minTumorDpEnabled: true,
      minTumorDp: 10,
      minTumorAltAdEnabled: true,
      minTumorAltAd: 2,
      germlineFilterEnabled: true,
      minNlod: 1.5,
      minPopaf: 1.5,
      maxGnomadAf: 0.02,
      normalArtifactGuardEnabled: mode === 'pair',
      maxNalod: 3.0,
      maxNormalAltAd: 3,
      maxNormalArtifactRatio: 0.3,
      excludeArtifactTags: false,
      codingImpactOnly: false,
      exemptHotspot: true,
      exemptMarked: true,
    };
  }
  // strict_default: aligned 1:1 with Section 4.2A (29/29, 0 FP on 202411 golden benchmark)
  return {
    useTagOnly: false,
    minTlodEnabled: true,
    minTlod: 6.3,
    minTumorAfEnabled: true,
    minTumorAf: 0.01,
    minTumorDpEnabled: true,
    minTumorDp: 20,
    minTumorAltAdEnabled: true,
    minTumorAltAd: 3,
    germlineFilterEnabled: true,
    minNlod: 2.2,
    minPopaf: 2.0,
    maxGnomadAf: 0.01,
    normalArtifactGuardEnabled: mode === 'pair',
    maxNalod: 2.3,
    maxNormalAltAd: 2,
    maxNormalArtifactRatio: 0.2,
    excludeArtifactTags: true,
    codingImpactOnly: false,
    // Catalog membership alone is not evidence for a forced allele.
    exemptHotspot: false,
    exemptMarked: true,
  };
}

export function defaultCNVGeneRules(preset: Exclude<SomaticPresetId, 'custom'>): CNVGeneFilterRules {
  if (preset === 'raw_all') {
    return {
      useTagOnly: false,
      primaryChromOnly: false,
      excludeNeutral: false,
      homDelCn: 0.7,
      hetDelCn: 1.35,
      gainCn: 2.8,
      ampCn: 4.0,
      minAffectedExons: 0,
      minAbsZScore: 0,
      minAffectedFraction: 0,
      exemptMarked: true,
    };
  }
  if (preset === 'sensitive') {
    return {
      useTagOnly: false,
      primaryChromOnly: true,
      excludeNeutral: true,
      homDelCn: 0.8,
      hetDelCn: 1.5,
      gainCn: 2.5,
      ampCn: 3.5,
      minAffectedExons: 1,
      minAbsZScore: 2.0,
      minAffectedFraction: 0.4,
      exemptMarked: true,
    };
  }
  return {
    useTagOnly: false,
    primaryChromOnly: true,
    excludeNeutral: true,
    homDelCn: 0.7,
    hetDelCn: 1.35,
    gainCn: 2.8,
    ampCn: 4.0,
    minAffectedExons: 2,
    minAbsZScore: 3.0,
    minAffectedFraction: 0.6,
    exemptMarked: true,
  };
}

export function defaultCNVExonRules(preset: Exclude<SomaticPresetId, 'custom'>): CNVExonFilterRules {
  if (preset === 'raw_all') {
    return {
      useTagOnly: false,
      primaryChromOnly: false,
      excludeNeutral: false,
      homDelCn: 0.7,
      hetDelCn: 1.35,
      gainCn: 2.8,
      ampCn: 4.0,
      minAbsZScore: 0,
      subgenic2ExonHetDelCn: 1.5,
      subgenic2ExonGainCn: 2.5,
      singleExonHomDelCn: 0.7,
      singleExonAmpCn: 4.0,
      singleExonMinZ: 0,
      exemptMarked: true,
    };
  }
  if (preset === 'sensitive') {
    return {
      useTagOnly: false,
      primaryChromOnly: true,
      excludeNeutral: true,
      homDelCn: 0.8,
      hetDelCn: 1.45,
      gainCn: 2.6,
      ampCn: 3.5,
      minAbsZScore: 2.5,
      subgenic2ExonHetDelCn: 1.35,
      subgenic2ExonGainCn: 2.8,
      singleExonHomDelCn: 0.6,
      singleExonAmpCn: 4.5,
      singleExonMinZ: 3.5,
      exemptMarked: true,
    };
  }
  return {
    useTagOnly: false,
    primaryChromOnly: true,
    excludeNeutral: true,
    homDelCn: 0.7,
    hetDelCn: 1.35,
    gainCn: 2.8,
    ampCn: 4.0,
    minAbsZScore: 3.5,
    subgenic2ExonHetDelCn: 1.2,
    subgenic2ExonGainCn: 3.2,
    singleExonHomDelCn: 0.45,
    singleExonAmpCn: 6.0,
    singleExonMinZ: 5.0,
    exemptMarked: true,
  };
}

export function defaultCNVChromRules(preset: Exclude<SomaticPresetId, 'custom'>): CNVChromFilterRules {
  if (preset === 'raw_all') {
    return {
      useTagOnly: false,
      primaryChromOnly: false,
      excludeAntitarget: false,
      minProbes: 0,
      delCnMax: 2.0,
      ampCnMin: 2.0,
      exemptMarked: true,
    };
  }
  if (preset === 'sensitive') {
    return {
      useTagOnly: false,
      primaryChromOnly: true,
      excludeAntitarget: true,
      minProbes: 2,
      delCnMax: 1.4,
      ampCnMin: 2.6,
      exemptMarked: true,
    };
  }
  return {
    useTagOnly: false,
    primaryChromOnly: true,
    excludeAntitarget: true,
    minProbes: 3,
    delCnMax: 1.2,
    ampCnMin: 3.0,
    exemptMarked: true,
  };
}

export function defaultFusionRules(preset: Exclude<SomaticPresetId, 'custom'>): FusionFilterRules {
  if (preset === 'raw_all') {
    return {
      useTagOnly: false,
      excludeGermlinePon: false,
      excludeShortAmbiguous: false,
      minUniqFragEnabled: false,
      minUniqFrag: 5,
      minAfEnabled: false,
      minAf: 0.01,
      minDpEnabled: false,
      minDp: 20,
      minMeanMapqEnabled: false,
      minMeanMapq: 20,
      fusionsOnly: false,
      inFrameOnly: false,
      reciprocalOnly: false,
      ighOnly: false,
      exemptMarked: true,
    };
  }
  if (preset === 'sensitive') {
    return {
      useTagOnly: false,
      excludeGermlinePon: true,
      excludeShortAmbiguous: false,
      minUniqFragEnabled: true,
      minUniqFrag: 3,
      minAfEnabled: true,
      minAf: 0.005,
      minDpEnabled: true,
      minDp: 10,
      minMeanMapqEnabled: true,
      minMeanMapq: 15,
      fusionsOnly: false,
      inFrameOnly: false,
      reciprocalOnly: false,
      ighOnly: false,
      exemptMarked: true,
    };
  }
  return {
    useTagOnly: true,
    excludeGermlinePon: true,
    excludeShortAmbiguous: true,
    minUniqFragEnabled: true,
    minUniqFrag: 5,
    minAfEnabled: true,
    minAf: 0.01,
    minDpEnabled: true,
    minDp: 20,
    minMeanMapqEnabled: true,
    minMeanMapq: 20,
    fusionsOnly: false,
    inFrameOnly: false,
    reciprocalOnly: false,
    ighOnly: false,
    exemptMarked: true,
  };
}

export function createSomaticFilterPreset<T extends SomaticFilterTable>(
  table: T,
  mode: SomaticAnalysisMode,
  preset?: Exclude<SomaticPresetId, 'custom'>,
): Extract<SomaticFilterState, { table: T }>;
export function createSomaticFilterPreset(
  table: SomaticFilterTable,
  mode: SomaticAnalysisMode,
  preset: Exclude<SomaticPresetId, 'custom'> = 'strict_default',
): SomaticFilterState {
  switch (table) {
    case 'snv-indel':
      return { table, mode, preset, executionMode: 'dynamic', rules: defaultSNVRules(mode, preset) };
    case 'cnv-gene':
      return { table, mode, preset, executionMode: preset === 'strict_default' ? 'tag' : 'dynamic', rules: defaultCNVGeneRules(preset) };
    case 'cnv-exon':
      return { table, mode, preset, executionMode: preset === 'strict_default' ? 'tag' : 'dynamic', rules: defaultCNVExonRules(preset) };
    case 'cnv-chrom':
      return { table, mode, preset, executionMode: preset === 'strict_default' ? 'tag' : 'dynamic', rules: defaultCNVChromRules(preset) };
    case 'fusion':
      return {
        table,
        mode,
        preset,
        executionMode: preset === 'strict_default' ? 'tag' : 'dynamic',
        rules: defaultFusionRules(preset),
      };
  }
}
