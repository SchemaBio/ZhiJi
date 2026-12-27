import { oncologyColumnValue, type CNVInterval, type OncologyCNVSegment, type OncologyResultRow } from '../oncology-results';

export type CNVTrack = 'cnv-chrom' | 'cnv-exon';
export type CNVMetric = 'logRatio' | 'copies';

export function validInterval(value?: CNVInterval): value is CNVInterval {
  return !!value?.chromosome?.trim() && !['.', '—'].includes(value.chromosome) &&
    Number.isSafeInteger(value.start) && value.start >= 0 && Number.isSafeInteger(value.end) && value.end > value.start;
}

export function contig(name: string) {
  return name.replace(/^chr/i, '').toUpperCase();
}

export function cnvInterval(row: OncologyResultRow) {
  if (row.cnvInterval) return validInterval(row.cnvInterval) ? row.cnvInterval : undefined;
  // Older JSON responses only have an explicit coordinate string.
  const position = oncologyColumnValue(row, 'position') ??
    String(row.values.chromosome ?? '') + ':' + String(row.values.interval ?? '');
  const match = /^([^:\s]+):([\d,]+)\s*[-–]\s*([\d,]+)$/.exec(String(position));
  if (match) {
    const interval = { chromosome: match[1], start: Number(match[2].replaceAll(',', '')), end: Number(match[3].replaceAll(',', '')) };
    if (validInterval(interval)) return interval;
  }
  const segments = row.cnvSegments?.filter(validInterval);
  if (!segments?.length || !segments.every(s => contig(s.chromosome) === contig(segments[0].chromosome))) return;
  return { chromosome: segments[0].chromosome, start: Math.min(...segments.map(s => s.start)), end: Math.max(...segments.map(s => s.end)) };
}

export const numeric = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);

export function cnvSignal(row: OncologyResultRow, chrom: boolean): OncologyCNVSegment | undefined {
  const interval = cnvInterval(row);
  if (!interval) return;
  const number = (key: string) => {
    const value = oncologyColumnValue(row, key);
    return numeric(value) ? value : null;
  };
  const count = (key: string) => {
    const value = number(key);
    return value != null && value >= 0 ? value : null;
  };
  const text = (key: string) => {
    const value = oncologyColumnValue(row, key);
    return typeof value === 'string' && !['—', '.', ''].includes(value) ? value : undefined;
  };
  return {
    ...interval, id: row.id, event: text('event'), qc: text('qc'), loh: text('loh'), exonRange: text('exonRange'),
    deltaVsGeneLog2: number('deltaVsGeneLog2'), logRatio: number('logRatio'), copies: count('copies'), expectedCn: count('expectedCn'),
    cnExact: count(chrom ? 'cnExact' : 'copies'), minorCopies: count('minorCopies'),
  };
}

export function measurement(item: OncologyCNVSegment, metric: CNVMetric) {
  if (metric === 'logRatio') return item.logRatio;
  const cn = numeric(item.cnExact) ? item.cnExact : item.copies;
  return numeric(cn) && cn >= 0 ? cn : null;
}

export function cnvExtent(locus: CNVInterval, flank: number, points: OncologyCNVSegment[]) {
  const start = Math.max(0, locus.start - flank);
  const end = locus.end + flank;
  const visible = points.filter(p => validInterval(p) && contig(p.chromosome) === contig(locus.chromosome)
    && p.start < end && p.end > start);
  return { start, end, visible: visible.sort((a, b) => a.start - b.start || a.end - b.end) };
}
