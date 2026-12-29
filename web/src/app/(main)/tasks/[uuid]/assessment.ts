import { chineseText, type TextTranslator } from '@/i18n/text';
import { screenSNV } from '@/lib/assessment/snv-screen';
import type { AutomaticAssessment } from '@/lib/assessment/types';
import type { OncologyTab } from './oncology-results';

type Profile = { fields: string; required: string; review: string };
const cnv = 'event copies expectedCn logRatio zScore qc meanDepth';
export const profiles: Record<OncologyTab, Profile> = {
  'snv-indel': {
    fields: 'gene chromosome position ref alt transcript hgvsc hgvsp consequence filter tumorAf tumorDp tumorAltAd normalAf normalDp normalAltAd depth tlod pon isHotspot',
    required: 'chromosome position ref alt tumorAf tumorDp filter',
    review: '核对肿瘤与对照读段、测序伪影及癌种相关证据。仅凭检出信息无法确定临床分层。',
  },
  germline: {
    fields: 'gene chromosome position ref alt transcript hgvsc hgvsp consequence genotype normalVaf normalDepth normalAf normalDp gnomadAF gnomadEasAF clinvarSignificance clinvarReviewStatus filter',
    required: 'gene ref alt genotype',
    review: '核实胚系来源、疾病机制、遗传方式和人群频率。数据库结论不能单独作为 ACMG 证据。',
  },
  hotspot: {
    fields: 'gene locus status depth tumorVaf chromosome position ref alt filter tumorAf tumorDp',
    required: 'status depth', review: '核查覆盖与检出限。热点靶位点不等同于已检出变异。',
  },
  'cnv-gene': { fields: 'gene exonRange '+cnv, required: 'gene event copies expectedCn', review: '核对基因覆盖范围、肿瘤纯度与倍性。' },
  'cnv-exon': { fields: 'gene exonRange deltaVsGeneLog2 '+cnv, required: 'gene exonRange copies deltaVsGeneLog2', review: '比较同基因其他外显子，排查局部捕获偏差。' },
  'cnv-chrom': { fields: 'chromosome interval probes loh '+cnv, required: 'chromosome interval copies probes', review: '核查分段边界和探针覆盖，区分拷贝数变化与 LOH。' },
  fusion: {
    fields: 'gene5 gene3 breakpoint5 breakpoint3 frame splitReads spanningPairs qc',
    required: 'gene5 gene3 frame splitReads spanningPairs', review: '复核断点、方向、读框及保留结构域。',
  },
  chemotherapy: {
    fields: 'gene locus genotype drug phenotype sampleSource guideline guidelineVersion evidence depth qc',
    required: 'gene genotype drug sampleSource guideline', review: 'oncologyAssessment.chemoReview',
  },
  biomarkers: {
    fields: 'metric result status interpretation analyzableSites unstableSites method threshold confidence qc',
    required: 'metric result method', review: '核查检测方法、单位与该平台验证的判定阈值。',
  },
  neoantigen: {
    fields: 'variant peptide wildPeptide hla affinity wildAffinity rank expression tumorVaf',
    required: 'peptide hla affinity wildAffinity expression', review: '预测结合能力需结合表达与呈递证据复核。',
  },
};

export function preAssess(tab: OncologyTab, values: Record<string, unknown>, t: TextTranslator = chineseText) {
  const profile = profiles[tab];
  const facts: Record<string,string> = {};
  for (const key of profile.fields.split(' ')) {
    const raw = values[key];
    if (typeof raw !== 'string' && typeof raw !== 'boolean' && !Number.isFinite(raw)) continue;
    const value = String(raw).trim();
    if (value.length <= 128 && !/^(?:|[-.—]|N\/?A|null|unknown)$/i.test(value)) facts[key] = value;
  }
  const missing = profile.required.split(' ').filter(k => !facts[k]);
  const notes: string[] = [];
  const {filter, qc, copies, expectedCn, splitReads, spanningPairs, affinity, wildAffinity} = facts;
  if (filter && !/^pass$/i.test(filter)) notes.push('存在过滤标记：'+filter);
  if (qc && !/^(pass|ok|通过|[0-9]+×)$/i.test(qc)) notes.push(t('oncologyAssessment.qc', {value: qc}));
  if (facts.pon === 'true') notes.push('正常样本面板中存在该位点，需排查系统性伪影。');
  if (tab === 'snv-indel' && !facts.normalDp) notes.push('未提供配对对照深度，不能确认体细胞来源。');
  if (+facts.normalAltAd > 0) notes.push('对照存在变异支持读段，需复核来源。');
  if (+facts.tumorAltAd > +facts.tumorDp) notes.push('变异支持数超过肿瘤总深度。');
  if (+facts.depth === 0 || +facts.tumorDp === 0) notes.push(t('oncologyAssessment.zero'));
  if (tab === 'germline') {
    const screen: AutomaticAssessment = {
      profile:'germline-screen', contextVersion:'1', state:'insufficient_evidence', score:0,
      criteria:[], pending:[], pinned:false, pinReasons:[], phenotypeScore:0, familySupport:0,
    };
    screenSNV(facts, screen);
    notes.push(...(screen.screeningNotes ?? []));
    if (!facts.gnomadAF && !facts.gnomadEasAF) notes.push('缺少人群频率，不能据此认定罕见。');
  }
  if (tab === 'hotspot' && facts.status === 'oncologyResults.lowCoverage')
    notes.push('热点覆盖不足，不宜据此判定阴性。');
  if (tab === 'hotspot' && facts.status === 'oncologyResults.detected')
    notes.push('流程标记为检出，需确认具体等位基因、过滤状态及变异支持比例。');
  if (tab === 'snv-indel' && +facts.tumorDp > 0 && +facts.tumorAltAd >= 0 && +facts.tumorAltAd <= +facts.tumorDp)
    notes.push('按支持读段与总深度估算变异比例：'+(100 * +facts.tumorAltAd / +facts.tumorDp).toFixed(2)+'%。');
  if (tab === 'fusion' && (+splitReads > 0 || +spanningPairs > 0))
    notes.push(+splitReads > 0 && +spanningPairs > 0 ? '两类融合支持读段均有检出，需排除比对伪影。' : '仅见一类阳性读段支持，需核对另一类证据。');
  if (Number.isFinite(+copies) && Number.isFinite(+expectedCn))
    notes.push('拷贝数相对预期值'+ (+copies > +expectedCn ? '偏高' : +copies < +expectedCn ? '偏低' : '一致')+'，需结合平台阈值。');
  if (+splitReads === 0 && +spanningPairs === 0) notes.push('两类融合支持读段均为零。');
  if (tab === 'chemotherapy' && facts.sampleSource?.toLowerCase() !== 'normal') notes.push(t('oncologyAssessment.sourceWarning'));
  if (tab === 'biomarkers') {
    if (!facts.threshold) notes.push('未提供阈值，不能独立验证指标判定。');
    if (facts.metric === 'MSI') {
      // Only compare the importer's explicit percent thresholds. Never infer a cutoff.
      const bounds = /^≥([\d.]+)% MSI-H, ≥([\d.]+)% & <([\d.]+)% MSI-L$/.exec(facts.threshold);
      const pct = /^([\d.]+)%$/.exec(facts.result);
      if (facts.status !== 'oncologyResults.ready' || +facts.analyzableSites === 0 ||
          +facts.unstableSites > +facts.analyzableSites) {
        notes.push('MSI 状态或有效位点数需复核，暂不核算分层。');
      } else if (bounds && pct && +bounds[1] === +bounds[3] && +bounds[1] <= 100 &&
          +bounds[2] < +bounds[1] && +pct[1] <= 100) {
        const expected = +pct[1] >= +bounds[1] ? 'MSI-H' : +pct[1] >= +bounds[2] ? 'MSI-L' : 'MSS';
        notes.push('按显示值及报告阈值核算为 '+expected+
          (facts.interpretation === expected ? '，与报告一致。' : '，请核查报告状态和原始精度。'));
      }
    }
  }
  if (Number.isFinite(+affinity) && Number.isFinite(+wildAffinity))
    notes.push('突变型亲和力数值'+ (+affinity < +wildAffinity ? '低于' : +affinity > +wildAffinity ? '高于' : '等于')+'野生型，请核对预测量纲。');
  return {facts, missing, notes, review:tab === 'chemotherapy' ? t(profile.review) : profile.review};
}
