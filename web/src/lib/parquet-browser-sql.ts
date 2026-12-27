import { LocalizedError } from '@/i18n/errors';
import type { SomaticWhereNode } from './somatic-filters/types';

// The worker queries one immutable dataset and its versioned server overlays.
// Only registered fields/operators may become SQL; values are escaped literals.
export const OVERLAY_FIELDS = [
  'adoptedACMG', 'adoptedCNV', 'priorityScore', 'pinned', 'reviewed', 'focused',
  'interpretation', 'tier', 'acmgClassification', 'acmgEvidence', 'acmgScore',
  'acmgProfile', 'acmgState', 'acmgOverride', 'acmgOverrideReason', 'cnvAssessment',
  'cnvClassification', 'cnvScore', 'activeAcmgVersion', 'svcv4Assessment',
  'svcv4AIResult', 'acmgAIResult', 'cnvAIResult', 'acmgSavedAt', 'acmgSavedBy',
  'svcv4SavedAt', 'svcv4SavedBy', 'acmgVusSubclass', 'acmgTrial',
];

const NUMERIC_FIELDS = new Set([
  'adoptedACMG', 'adoptedCNV', 'priorityScore', 'acmgScore', 'cnvScore',
  'Position', 'Start', 'End', 'Quality', 'Depth', 'VAF',
  'GnomAD_AF', 'GnomAD_AF_EAS', 'GnomAD_nhomalt_XX', 'GnomAD_nhomalt_XY',
  'Pangolin_Gain', 'Pangolin_Loss', 'EVOScore', 'AlphaMissense_AM',
  'copy_number', 'score', 'size', 'Repeat_Count', 'RepeatCount',
  'Heteroplasmy', 'Heteroplasmy_Level', 'NbVariants', 'Percentage_Homozygosity',
  'Average_Depth', 'Log2_Ratio', 'Copy_Ratio', 'Start_Position', 'End_Position',
  // Somatic SNV/InDel metrics
  'TLOD', 'NLOD', 'NALOD', 'POPAF', 'ECNTH',
  'Tumor_AF', 'Tumor_Alt_AD', 'Tumor_Ref_AD', 'Tumor_DP', 'Tumor_F1R2_Alt', 'Tumor_F2R1_Alt',
  'Normal_AF', 'Normal_Alt_AD', 'Normal_Ref_AD', 'Normal_DP', 'Normal_Artifact_Ratio', 'Strand_Bias_P',
  // Somatic CNV metrics
  'CN_Exact', 'Expected_CN', 'Log2_Mean', 'Delta_Vs_Gene_Log2', 'Z_Score',
  'Affected_Exons', 'Total_Exons', 'Affected_Fraction', 'Mean_Depth', 'Weight_Sum',
  'Probes', 'Weight', 'Copies', 'Minor_Copies', 'Length', 'Fraction',
  // Somatic SV / Fusion metrics
  'AF', 'Uniq_Frag', 'DP', 'SR', 'PE', 'SC', 'Dup_Frag', 'Ambig_Frag',
  'Mean_MAPQ', 'Depth_A', 'Depth_B', 'Span_BP', 'Pos_A', 'Pos_B',
]);

const BOOLEAN_FIELDS = new Set([
  'pinned', 'reviewed', 'focused', 'PON', 'STR', 'is_hotspot',
  'is_multiallelic', 'is_primary_alt', 'Is_Primary_Chrom', 'Is_Antitarget',
  'Is_Reciprocal', 'Is_IGH_Rearrangement', 'Imprecise',
]);

export interface LocalFilter {
  column: string;
  operator: string;
  value?: unknown;
}

export type ResultTarget = { rowId: string } | { eventId: string };

export interface LocalQuery {
  locate?: ResultTarget;
  offset: number;
  limit: number;
  search?: string;
  sort?: string;
  direction?: string;
  filters?: LocalFilter[];
  whereExpr?: SomaticWhereNode;
}

export const ident = (s: string) => '"' + s.replaceAll('"', '""') + '"';
export const literal = (s: unknown) => "'" + String(s).replaceAll("'", "''") + "'";

export function fieldType(s: string): 'text' | 'number' | 'enum' | 'boolean' {
  if (BOOLEAN_FIELDS.has(s)) return 'boolean';
  if (s === 'acmgClassification' || s === 'cnvClassification') return 'enum';
  if (
    NUMERIC_FIELDS.has(s) ||
    /(^|_)(af|vaf|depth|score|count|size|start|end|position|ratio|length|fraction|percent|heteroplasmy|tlod|nlod|nalod|popaf|probes|mapq|frag|dp|ad)(_|$)/i.test(s)
  ) {
    return 'number';
  }
  return 'text';
}

export function effectiveField(s: string, raw: string[]): string {
  const overlay = `json_extract_string(o.payload, ${literal('$.' + s)})`;
  const activeVersion = `COALESCE(json_extract_string(o.payload,'$.adoptedACMG.version'),json_extract_string(o.payload,'$.activeAcmgVersion'),'legacy')`;
  const active = `${activeVersion}='svcv4'`;
  const snapshot = `json_exists(o.payload,'$.adoptedACMG')`;
  if (s === 'activeAcmgVersion') return activeVersion;
  if (s === 'acmgTrial') return `CASE WHEN ${active} THEN 'true' ELSE 'false' END`;
  if (s === 'acmgVusSubclass') return `CASE WHEN ${snapshot} THEN json_extract_string(o.payload,'$.adoptedACMG.vusSubclass') WHEN ${active} THEN json_extract_string(o.payload,'$.svcv4Assessment.result.vusSubclass') END`;
  if (s === 'pinned')
    return `COALESCE(${overlay}, CASE WHEN ${active} OR json_exists(o.payload,'$.acmgEvidence') OR json_exists(o.payload,'$.acmgOverride') OR json_exists(o.payload,'$.cnvAssessment') THEN CASE WHEN (CASE WHEN json_exists(o.payload,'$.cnvAssessment') THEN ${effectiveField('cnvClassification', raw)} ELSE ${effectiveField('acmgClassification', raw)} END) IN ('Pathogenic','Likely_Pathogenic') THEN 'true' ELSE 'false' END ELSE COALESCE(json_extract_string(a.baseline,'$.pinned'),'false') END)`;
  if (s === 'reviewed' || s === 'focused') return `COALESCE(${overlay}, 'false')`;
  if (s === 'cnvAssessment' || s === 'cnvAIResult') return overlay;
  if (s === 'cnvClassification' || s === 'cnvScore')
    return `CASE WHEN json_exists(o.payload,'$.adoptedCNV') THEN CASE WHEN json_extract_string(o.payload,'$.adoptedCNV.automatic')='true' THEN json_extract_string(a.baseline, ${literal('$.' + s)}) ELSE json_extract_string(o.payload, ${literal('$.adoptedCNV.' + (s === 'cnvScore' ? 'score' : 'classification'))}) END WHEN json_exists(o.payload,'$.cnvAssessment') THEN json_extract_string(o.payload, ${literal('$.cnvAssessment.' + (s === 'cnvScore' ? 'totalScore' : 'classification'))}) ELSE json_extract_string(a.baseline, ${literal('$.' + s)}) END`;
  if (s === 'priorityScore') return `json_extract_string(a.baseline,'$.priorityScore')`;
  const names: Record<string, string> = {
    acmgClassification: 'classification',
    acmgScore: 'score',
    acmgProfile: 'profile',
    acmgState: 'state',
    acmgEvidence: 'criteria',
  };
  if (s in names) {
    const baseline = `json_extract_string(a.baseline, ${literal('$.' + names[s])})`;
    const legacy =
      s === 'acmgClassification'
        ? `COALESCE(NULLIF(json_extract_string(o.payload, '$.acmgOverride'), ''), CASE WHEN json_exists(o.payload, '$.acmgEvidence') THEN NULLIF(${overlay}, '') ELSE ${baseline} END)`
        : `CASE WHEN json_exists(o.payload, '$.acmgEvidence') THEN ${overlay} ELSE ${baseline} END`;
    if (s === 'acmgEvidence') return legacy;
    const current = s === 'acmgProfile' ? "'svcv4-draft-reference'" : `json_extract_string(o.payload, ${literal('$.svcv4Assessment.result.' + names[s])})`;
    return `CASE WHEN ${snapshot} THEN CASE WHEN json_extract_string(o.payload,'$.adoptedACMG.automatic')='true' THEN ${baseline} ELSE json_extract_string(o.payload, ${literal('$.adoptedACMG.' + names[s])}) END WHEN ${active} THEN ${current} ELSE ${legacy} END`;
  }
  if (OVERLAY_FIELDS.includes(s)) return overlay;
  if (!raw.includes(s)) throw new LocalizedError('未知筛选字段：{p0}', { p0: s });
  return `t.${ident(s)}`;
}

const VALID_CMP_OPS = new Set(['=', '!=', '>', '>=', '<', '<=']);

function hasField(col: string, raw: string[]): boolean {
  return raw.includes(col) || OVERLAY_FIELDS.includes(col);
}

/**
 * Compiles a structured whitelist SomaticWhereNode AST into DuckDB SQL.
 * Strict validation guarantees zero SQL injection surface.
 */
export function compileWhereNode(node: SomaticWhereNode, raw: string[], depth = 0): string {
  if (depth > 12) throw new LocalizedError('display.filterCriteriaExceedTheLimitcf4a4a');
  switch (node.kind) {
    case 'and': {
      if (!node.children.length) return 'TRUE';
      return '(' + node.children.map(child => compileWhereNode(child, raw, depth + 1)).join(' AND ') + ')';
    }
    case 'or': {
      if (!node.children.length) return 'FALSE';
      return '(' + node.children.map(child => compileWhereNode(child, raw, depth + 1)).join(' OR ') + ')';
    }
    case 'not':
      return `(NOT (${compileWhereNode(node.child, raw, depth + 1)}))`;
    case 'is_null': {
      if (!hasField(node.column, raw)) return 'TRUE';
      const x = effectiveField(node.column, raw);
      return `(${x} IS NULL OR CAST(${x} AS VARCHAR) IN ('', '.'))`;
    }
    case 'is_not_null': {
      if (!hasField(node.column, raw)) return 'FALSE';
      const x = effectiveField(node.column, raw);
      return `(${x} IS NOT NULL AND CAST(${x} AS VARCHAR) NOT IN ('', '.'))`;
    }
    case 'cmp': {
      if (!VALID_CMP_OPS.has(node.op)) throw new LocalizedError('display.invalidFilterValuead2830');
      if (!hasField(node.column, raw)) {
        // Optional boolean flag absent in older dataset evaluates to false
        if (typeof node.value === 'boolean') return node.op === '!=' ? 'TRUE' : 'FALSE';
        throw new LocalizedError('未知筛选字段：{p0}', { p0: node.column });
      }
      const x = effectiveField(node.column, raw);
      if (typeof node.value === 'boolean') {
        const b = `COALESCE(TRY_CAST(${x} AS BOOLEAN), FALSE)`;
        if (node.op === '=') return node.value ? b : `(NOT ${b})`;
        if (node.op === '!=') return node.value ? `(NOT ${b})` : b;
        throw new LocalizedError('display.invalidFilterValuead2830');
      }
      if (typeof node.value === 'number') {
        if (!Number.isFinite(node.value)) throw new LocalizedError('display.invalidNumericFilter0a58b3');
        return `(TRY_CAST(NULLIF(CAST(${x} AS VARCHAR), '.') AS DOUBLE) ${node.op} ${node.value})`;
      }
      return `(CAST(${x} AS VARCHAR) ${node.op} ${literal(node.value)})`;
    }
    case 'in': {
      if (!node.values.length || node.values.length > 1000) throw new LocalizedError('display.invalidFilterValuead2830');
      if (!hasField(node.column, raw)) return 'FALSE';
      const x = effectiveField(node.column, raw);
      const list = node.values.map(v => (typeof v === 'number' && Number.isFinite(v) ? String(v) : literal(v))).join(',');
      if (node.values.every(v => typeof v === 'number')) {
        return `(TRY_CAST(NULLIF(CAST(${x} AS VARCHAR), '.') AS DOUBLE) IN (${list}))`;
      }
      return `(CAST(${x} AS VARCHAR) IN (${list}))`;
    }
    case 'abs_gte': {
      if (!Number.isFinite(node.value)) throw new LocalizedError('display.invalidNumericFilter0a58b3');
      const x = effectiveField(node.column, raw);
      return `(ABS(TRY_CAST(NULLIF(CAST(${x} AS VARCHAR), '.') AS DOUBLE)) >= ${node.value})`;
    }
    case 'tag_has': {
      const delim = node.delimiter === ',' || node.delimiter === '&' ? node.delimiter : ';';
      if (!hasField(node.column, raw)) return 'FALSE';
      const x = effectiveField(node.column, raw);
      return `EXISTS (SELECT 1 FROM UNNEST(string_split(COALESCE(CAST(${x} AS VARCHAR), ''), ${literal(delim)})) AS u(v) WHERE trim(u.v) = ${literal(node.tag)})`;
    }
    case 'tag_excludes': {
      if (!node.tags.length || node.tags.length > 100) throw new LocalizedError('display.invalidFilterValuead2830');
      const delim = node.delimiter === ',' || node.delimiter === '&' ? node.delimiter : ';';
      if (!hasField(node.column, raw)) return 'TRUE';
      const x = effectiveField(node.column, raw);
      const list = node.tags.map(literal).join(',');
      return `NOT EXISTS (SELECT 1 FROM UNNEST(string_split(COALESCE(CAST(${x} AS VARCHAR), ''), ${literal(delim)})) AS u(v) WHERE trim(u.v) IN (${list}))`;
    }
    case 'scaled_cn_cmp': {
      if ((node.op !== '<=' && node.op !== '>=') || !Number.isFinite(node.diploidThreshold)) {
        throw new LocalizedError('display.invalidNumericFilter0a58b3');
      }
      const cn = `TRY_CAST(NULLIF(CAST(${effectiveField(node.cnColumn, raw)} AS VARCHAR), '.') AS DOUBLE)`;
      const exp = hasField(node.expectedColumn, raw)
        ? `COALESCE(TRY_CAST(NULLIF(CAST(${effectiveField(node.expectedColumn, raw)} AS VARCHAR), '.') AS DOUBLE), 2.0)`
        : '2.0';
      const haploidVal =
        node.haploidFloor !== undefined && Number.isFinite(node.haploidFloor)
          ? Math.max(node.diploidThreshold * (node.haploidScale ?? 0.5), node.haploidFloor)
          : node.diploidThreshold * (node.haploidScale ?? 0.5);
      const threshold = `CASE WHEN ${exp} <= 1.5 THEN ${haploidVal} ELSE ${node.diploidThreshold} END`;
      return `(${cn} ${node.op} ${threshold})`;
    }
  }
}

export function localPredicate(f: LocalFilter, raw: string[]): string {
  const x = effectiveField(f.column, raw),
    text = `CAST(${x} AS VARCHAR)`;
  if (f.operator === 'is_missing') return `(${x} IS NULL OR ${text} IN ('', '.'))`;
  if (f.operator === 'is_not_missing') return `(${x} IS NOT NULL AND ${text} NOT IN ('', '.'))`;
  const values = Array.isArray(f.value) ? f.value : [f.value];
  if (!values.length || values.length > 1000 || values.some(v => v === undefined || typeof v === 'object'))
    throw new LocalizedError('display.invalidFilterValuead2830');
  if (f.operator === 'contains' || f.operator === 'not_contains') {
    const target = f.operator === 'not_contains' ? `COALESCE(${text}, '')` : text;
    const matches = values.map(value => `contains(lower(${target}), lower(${literal(value)}))`);
    const predicate = matches.length === 1 ? matches[0] : `(${matches.join(' OR ')})`;
    return f.operator === 'not_contains' ? `NOT ${predicate}` : predicate;
  }
  if (f.operator === 'equals' || f.operator === 'in')
    return `EXISTS (SELECT 1 FROM UNNEST(string_split(${text}, '&')) AS u(v) WHERE v IN (${values.map(literal).join(',')}))`;
  if (fieldType(f.column) !== 'number') throw new LocalizedError('display.thisColumnDoesNotSupportNumericFiltersb80572');
  if (f.operator === 'between') {
    if (values.length !== 2 || values.some(v => !Number.isFinite(Number(v))) || Number(values[0]) > Number(values[1]))
      throw new LocalizedError('display.invalidRange073cf8');
    return `EXISTS (SELECT 1 FROM UNNEST(string_split(${text}, '&')) AS u(v) WHERE TRY_CAST(NULLIF(v,'.') AS DOUBLE) BETWEEN ${Number(values[0])} AND ${Number(values[1])})`;
  }
  const ops: Record<string, string> = { gt: '>', gte: '>=', lt: '<', lte: '<=' };
  if (!(f.operator in ops) || !Number.isFinite(Number(values[0]))) throw new LocalizedError('display.invalidNumericFilter0a58b3');
  return `EXISTS (SELECT 1 FROM UNNEST(string_split(${text}, '&')) AS u(v) WHERE TRY_CAST(NULLIF(v,'.') AS DOUBLE) ${ops[f.operator]} ${Number(values[0])})`;
}

export function buildLocalSelection(q: LocalQuery, raw: string[], table?: string) {
  if ((q.filters?.length ?? 0) > 40 || (q.search?.length ?? 0) > 256)
    throw new LocalizedError('display.filterCriteriaExceedTheLimitcf4a4a');
  const where: string[] = [];
  if (q.whereExpr) {
    where.push(compileWhereNode(q.whereExpr, raw));
  }
  for (const f of q.filters ?? []) {
    where.push(localPredicate(f, raw));
  }
  const search = q.search?.trim();
  if (search) {
    const fields = table && ['cnv-gene', 'cnv-exon', 'cnv-chrom', 'fusion'].includes(table) ? raw : [...raw, 'acmgClassification'];
    where.push(
      '(' +
        fields
          .map(s => `contains(lower(CAST(${effectiveField(s, raw)} AS VARCHAR)), lower(${literal(search)}))`)
          .join(' OR ') +
        ')',
    );
  }
  let order = `COALESCE(TRY_CAST(json_extract_string(a.baseline,'$.priorityScore') AS DOUBLE),0) DESC, t.file_row_number ASC`;
  if (q.sort) {
    let x = effectiveField(q.sort, raw);
    if (/^(chromosome|chr|chrom|chrom_a|chrom_b)$/i.test(q.sort)) {
      const v = `regexp_replace(upper(trim(CAST(${x} AS VARCHAR))), '^CHR', '')`;
      x = `CASE WHEN TRY_CAST(${v} AS INTEGER) IS NOT NULL THEN TRY_CAST(${v} AS INTEGER) WHEN ${v}='X' THEN 23 WHEN ${v}='Y' THEN 24 WHEN ${v} IN ('M','MT') THEN 25 ELSE 1000 END`;
    } else if (fieldType(q.sort) === 'number') {
      x = `list_min(list_transform(string_split(CAST(${x} AS VARCHAR),'&'), v -> TRY_CAST(NULLIF(v,'.') AS DOUBLE)))`;
    }
    order = `CASE WHEN ${x} IS NULL OR CAST(${x} AS VARCHAR) IN ('','.') THEN 1 ELSE 0 END ASC, ${x} ${q.direction === 'desc' ? 'DESC' : 'ASC'}, t.file_row_number ASC`;
  }
  const pinned = `COALESCE(TRY_CAST(${effectiveField('pinned', raw)} AS BOOLEAN), FALSE)`;
  const focused = `COALESCE(TRY_CAST(${effectiveField('focused', raw)} AS BOOLEAN), FALSE)`;
  const classification =
    table === 'cnv-segment'
      ? effectiveField('cnvClassification', raw)
      : `CASE WHEN json_exists(o.payload,'$.cnvAssessment') THEN ${effectiveField('cnvClassification', raw)} ELSE ${effectiveField('acmgClassification', raw)} END`;
  const priority = `CASE ${classification} WHEN 'Pathogenic' THEN 0 WHEN 'Likely_Pathogenic' THEN 1 WHEN 'VUS' THEN 2 WHEN 'Likely_Benign' THEN 3 WHEN 'Benign' THEN 4 ELSE 5 END`;
  const manualPinned = `COALESCE(TRY_CAST(json_extract_string(o.payload,'$.pinned') AS BOOLEAN),FALSE)`;
  const phenotypePriority = `COALESCE(TRY_CAST(json_extract_string(a.baseline,'$.phenotypePriority') AS BOOLEAN),FALSE) AND ${classification} IN ('Pathogenic','Likely_Pathogenic')`;
  order = `CASE WHEN ${focused} THEN 0 WHEN ${pinned} THEN 1 ELSE 2 END ASC, CASE WHEN ${pinned} AND ${manualPinned} THEN 0 WHEN ${pinned} AND ${phenotypePriority} THEN 1 ELSE 2 END ASC, CASE WHEN ${pinned} THEN ${priority} ELSE 0 END ASC, CASE WHEN ${pinned} THEN COALESCE(TRY_CAST(json_extract_string(a.baseline,'$.phenotypeMatch.score') AS DOUBLE),TRY_CAST(json_extract_string(a.baseline,'$.phenotypeScore') AS DOUBLE),0) ELSE 0 END DESC, CASE WHEN ${pinned} THEN COALESCE(TRY_CAST(json_extract_string(a.baseline,'$.familySupport') AS INTEGER),0) ELSE 0 END DESC, ${order}`;
  if (table === 'cnv-segment') {
    const score = `TRY_CAST(${effectiveField('cnvScore', raw)} AS DOUBLE)`;
    order = `CASE WHEN ${focused} THEN 0 WHEN ${pinned} THEN 1 ELSE 2 END ASC, CASE WHEN ${pinned} AND ${manualPinned} THEN 0 ELSE 1 END ASC, CASE WHEN ${pinned} AND ${classification} IN ('Pathogenic','Likely_Pathogenic') THEN ${score} END DESC NULLS LAST, CASE WHEN ${pinned} THEN COALESCE(TRY_CAST(json_extract_string(a.baseline,'$.phenotypeMatch.score') AS DOUBLE),0) ELSE 0 END DESC, ${order}`;
  }
  return { where: where.length ? ' WHERE ' + where.join(' AND ') : '', order };
}

/** Use the exact same filters, review priority and ordinal tie-break as the grid. */
export function buildRowLocationSQL(
  target: ResultTarget,
  selection: ReturnType<typeof buildLocalSelection>,
  joined: string,
  raw: string[],
  table: string,
) {
  // Reciprocal fusions link to source event IDs rather than internal row IDs.
  const event = 'eventId' in target && table === 'fusion' && raw.includes('id');
  const field = event ? 'CAST(t."id" AS VARCHAR)' : 't.__row_id';
  const value = 'rowId' in target ? target.rowId : target.eventId;
  return `SELECT idx FROM (
    SELECT ${field} AS target_id, row_number() OVER (ORDER BY ${selection.order}) - 1 AS idx
    ${joined}${selection.where}
  ) ranked WHERE target_id = ${literal(value)} ORDER BY idx LIMIT 1`;
}
