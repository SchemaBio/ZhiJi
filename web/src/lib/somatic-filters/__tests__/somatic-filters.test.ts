import { describe, expect, it } from 'vitest';
import {
  compileSomaticFilter,
  createSomaticFilterPreset,
  describeFilterTag,
  splitFilterTags,
} from '../index';
import { buildLocalSelection, compileWhereNode, fieldType } from '../../parquet-browser-sql';

const SNV_COLS = [
  'id', 'Chromosome', 'Position', 'Ref', 'Alt', 'Type', 'Filter',
  'TLOD', 'NLOD', 'NALOD', 'POPAF', 'ECNTH', 'PON', 'STR', 'is_hotspot',
  'Tumor_AF', 'Tumor_Alt_AD', 'Tumor_Ref_AD', 'Tumor_DP',
  'Normal_AF', 'Normal_Alt_AD', 'Normal_DP', 'Normal_Artifact_Ratio',
  'Gene', 'Impact', 'GnomAD_AF',
];

const CNV_GENE_COLS = [
  'id', 'Chromosome', 'Start', 'End', 'Gene', 'Transcript', 'Cytoband',
  'Is_Primary_Chrom', 'Raw_Call', 'Scope', 'Exon_Range', 'Affected_Exons',
  'Total_Exons', 'Affected_Fraction', 'Log2_Mean', 'Delta_Vs_Gene_Log2',
  'CN_Exact', 'Expected_CN', 'Z_Score', 'Mean_Depth', 'Soft_Filter',
];

const FUSION_COLS = [
  'id', 'SV_Class', 'Event_Type', 'Filter', 'Fusion_Name', 'Reading_Frame',
  'Is_Reciprocal', 'Reciprocal_Event_Id', 'Is_IGH_Rearrangement', 'IGH_Region',
  'Span_BP', 'AF', 'Uniq_Frag', 'DP', 'SR', 'PE', 'SC', 'Mean_MAPQ',
];

describe('somatic-filters compiler & SQL integration', () => {
  it('recognizes somatic numeric and boolean field types', () => {
    for (const col of ['TLOD', 'NLOD', 'NALOD', 'POPAF', 'Tumor_AF', 'CN_Exact', 'Z_Score', 'Delta_Vs_Gene_Log2', 'Uniq_Frag', 'Mean_MAPQ', 'Span_BP']) {
      expect(fieldType(col)).toBe('number');
    }
    for (const col of ['PON', 'is_hotspot', 'Is_Primary_Chrom', 'Is_Reciprocal', 'Is_IGH_Rearrangement']) {
      expect(fieldType(col)).toBe('boolean');
    }
  });

  it('keeps strict Pair guards for catalog hits and exempts marked rows', () => {
    const state = createSomaticFilterPreset('snv-indel', 'pair', 'strict_default');
    const ast = compileSomaticFilter(state);
    expect(ast).toBeDefined();
    const sql = compileWhereNode(ast!, SNV_COLS);
    expect(sql).toContain('t."TLOD"');
    expect(sql).toContain('>= 6.3');
    expect(sql).toContain('t."NLOD"');
    expect(sql).toContain('>= 2.2');
    expect(sql).toContain('t."Normal_Artifact_Ratio"');
    expect(sql).toContain("string_split(COALESCE(CAST(t.\"Filter\" AS VARCHAR), ''), ';')");
    expect(sql).toContain("'panel_of_normals'");
    expect(sql).not.toContain('t."is_hotspot"');
    expect(sql).toContain('o.payload');
  });

  it('requires ALT support and enabled TLOD even for hotspot exemptions', () => {
    const state = createSomaticFilterPreset('snv-indel', 'pair', 'sensitive');
    const sql = compileWhereNode(compileSomaticFilter(state)!, SNV_COLS);
    const rescue = sql.slice(sql.indexOf('t."is_hotspot"'));
    expect(rescue).toContain('t."is_hotspot"');
    expect(rescue).toContain('t."Tumor_Alt_AD"');
    expect(rescue).toContain('>= 2');
    expect(rescue).toContain('t."TLOD"');
    expect(rescue).toContain('>= 4');
  });

  it('compiles Tumor-Only SNV preset without normal artifact ratio guard', () => {
    const state = createSomaticFilterPreset('snv-indel', 'tumor_only', 'strict_default');
    const ast = compileSomaticFilter(state);
    const sql = compileWhereNode(ast!, SNV_COLS);
    expect(sql).not.toContain('Normal_Artifact_Ratio');
    expect(sql).toContain('t."POPAF"');
    expect(sql).toContain('t."GnomAD_AF"');
  });

  it('returns undefined WHERE for raw_all preset so zero rows are filtered', () => {
    for (const table of ['snv-indel', 'cnv-gene', 'cnv-exon', 'cnv-chrom', 'fusion'] as const) {
      const state = createSomaticFilterPreset(table, 'pair', 'raw_all');
      expect(compileSomaticFilter(state)).toBeUndefined();
    }
  });

  it('matches imported PASS counts on initial CNV views without adding marked records', () => {
    for (const table of ['cnv-gene', 'cnv-exon', 'cnv-chrom'] as const) {
      for (const mode of ['tumor_only', 'pair'] as const) {
        const state = createSomaticFilterPreset(table, mode, 'strict_default');
        expect(state.executionMode).toBe('tag');
        expect(compileSomaticFilter(state)).toEqual({ kind: 'cmp', column: 'Soft_Filter', op: '=', value: 'PASS' });
        const dynamic = compileSomaticFilter({ ...state, executionMode: 'dynamic' });
        expect(JSON.stringify(dynamic)).toContain('"focused"');
        expect(JSON.stringify(dynamic)).toContain('"pinned"');
      }
    }
  });

  it('compiles CNV gene & exon presets with Expected_CN diploid/haploid scaling and tiered exon gating', () => {
    const geneAst = compileSomaticFilter({ ...createSomaticFilterPreset('cnv-gene', 'pair', 'strict_default'), executionMode: 'dynamic' });
    const geneSql = compileWhereNode(geneAst!, CNV_GENE_COLS);
    expect(geneSql).toContain('CASE WHEN');
    expect(geneSql).toContain('ABS(TRY_CAST');
    expect(geneSql).toContain('>= 3');

    const exonAst = compileSomaticFilter({ ...createSomaticFilterPreset('cnv-exon', 'pair', 'strict_default'), executionMode: 'dynamic' });
    const exonSql = compileWhereNode(exonAst!, CNV_GENE_COLS);
    expect(exonSql).toContain('t."Affected_Exons"');
    expect(exonSql).toContain('>= 3.5');
    expect(exonSql).toContain('>= 5');
  });

  it('compiles Fusion preset with quick business slices (FUSION/IGH_HIJACK, IN_FRAME, reciprocal, IGH)', () => {
    const base = createSomaticFilterPreset('fusion', 'pair', 'strict_default');
    const next = {
      ...base,
      executionMode: 'dynamic' as const,
      rules: { ...base.rules, useTagOnly: false, fusionsOnly: true, inFrameOnly: true, reciprocalOnly: true, ighOnly: true },
    };
    const ast = compileSomaticFilter(next);
    const sel = buildLocalSelection({ offset: 0, limit: 50, whereExpr: ast }, FUSION_COLS, 'fusion');
    expect(sel.where).toContain("'FUSION','IGH_HIJACK'");
    expect(sel.where).toContain("'IN_FRAME'");
    expect(sel.where).toContain('t."Is_Reciprocal"');
    expect(sel.where).toContain('t."Is_IGH_Rearrangement"');
    expect(sel.where).toContain('t."Uniq_Frag"');
  });

  it('splits and explains multi-tag Filter strings', () => {
    expect(splitFilterTags('germline;normal_artifact')).toEqual(['germline', 'normal_artifact']);
    expect(describeFilterTag('germline')).toContain('胚系');
    expect(describeFilterTag('PASS')).toBe('PASS');
  });
});
