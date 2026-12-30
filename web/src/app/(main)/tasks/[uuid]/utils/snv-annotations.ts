import type { SNVIndel } from '../types';
import { chineseText, type TextTranslator } from '@/i18n/text';

export function displayProteinHgvs(variant: Pick<SNVIndel, 'hgvsp' | 'annotationValues'>): string {
  for (const raw of [variant.hgvsp, variant.annotationValues?.HGVS_p]) {
    const value = raw?.trim();
    if (value && !/^(?:[.?#—–-]+|n\/?a|unknown|null|未提供|未知|p\.\(\?\)|p\.\?)$/i.test(value)) return value;
  }
  return 'p.?';
}

export function formatPredictionLabel(value?: string): string | undefined {
  return value?.replace(/(^|[&|;,])(\s*)([a-z])/g, (_, separator, space, letter) => separator + space + letter.toUpperCase());
}

/** Derive review stars from status; missing or unrecognized status stays missing. */
export function clinvarReviewStars(value: unknown): string | undefined {
  if (typeof value !== 'string') return undefined;
  const status = value.trim().toLowerCase().replace(/\s+/g, '_');
  // Explicit priority keeps combined statuses deterministic.
  const ratings = [
    ['guideline', '4'],
    ['reviewed_by_expert_panel', '3'],
    ['_multiple_submitters', '2'],
    ['_single_submitter', '1'],
    ['conflicting', '1'],
  ] as const;
  return ratings.find(([key]) => status.includes(key))?.[1];
}

export function optionalAnnotationNumber(value: unknown): number | undefined {
  if (value === null || value === undefined || value === '' || value === '.') return undefined;
  if (typeof value !== 'number' && typeof value !== 'string') return undefined;
  if (typeof value === 'string' && !value.trim()) return undefined;
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

export function sourceAnnotation(variant: SNVIndel, column: string, fallback?: string | number): string | undefined {
  const value = variant.annotationValues?.[column] ?? fallback;
  if (value === null || value === undefined || value === '' || value === '.') return undefined;
  return String(value);
}

/** Report Location is from the selected VEP transcript, e.g. Exon 2/20. */
export function transcriptLocation(variant: SNVIndel) {
  const location = sourceAnnotation(variant, 'Location') ?? '';
  const parse = (kind: 'Exon' | 'Intron', column: string) => {
    const value = location.match(new RegExp(`\\b${kind}\\s*(\\d+(?:-\\d+)?)(?:\\s*/\\s*(\\d+))?`, 'i'));
    const raw = sourceAnnotation(variant, column) ?? sourceAnnotation(variant, kind)
      ?? (kind === 'Exon' ? variant.exon : variant.intron);
    const match = value ?? raw?.trim().match(/^(\d+(?:-\d+)?)(?:\s*\/\s*(\d+))?$/);
    return { number: match?.[1], total: match?.[2] };
  };
  const exon = parse('Exon', 'EXON'), intron = parse('Intron', 'INTRON');
  const rank = (part: typeof exon) => part.number ? part.number + (part.total ? '/' + part.total : '') : '—';
  return {
    exonRank: rank(exon),
    intronRank: rank(intron),
    label: exon.number ? `Exon${exon.number}` : intron.number ? `Intron${intron.number}` : '—',
    location: location || undefined,
    exonNumber: exon.number,
    intronNumber: intron.number,
    exonTotal: exon.total ?? (intron.total ? String(Number(intron.total) + 1) : undefined),
    intronTotal: intron.total ?? (exon.total && Number(exon.total) > 0 ? String(Number(exon.total) - 1) : undefined),
    exonTotalDerived: !exon.total && Boolean(intron.total),
    intronTotalDerived: !intron.total && Boolean(exon.total),
  };
}

// Population AF is a fraction; sample VAF is a separate sequencing metric.
export function formatPopulationFrequency(value?: string | number, t: TextTranslator = chineseText): string {
  if (value === null || value === undefined || value === '' || value === '.') return t('history.notProvided071fb2');
  return String(value).split('&').map(part => {
    const number = optionalAnnotationNumber(part.trim());
    return number !== undefined && number >= 0 && number <= 1 ? String(number) : t('history.notProvided071fb2');
  }).join(' & ');
}

// Presentation only. The original VCF allele remains the key for evidence and review.
export function displayAllele({ position, ref, alt }: Pick<SNVIndel, 'position' | 'ref' | 'alt'>) {
  if (!(position > 0) || !/^[ACGTN]+$/i.test(ref) || !/^[ACGTN]+$/i.test(alt) || ref === alt) {
    return { start: position > 0 ? position : null, end: null, ref: ref || '—', alt: alt || '—' };
  }
  let prefix = 0;
  while (prefix < Math.min(ref.length, alt.length) && ref[prefix] === alt[prefix]) prefix++;
  let r = ref.length, a = alt.length;
  while (r > prefix && a > prefix && ref[r - 1] === alt[a - 1]) { r--; a--; }
  const deleted = ref.slice(prefix, r);
  const inserted = alt.slice(prefix, a);
  const start = position + prefix;
  return deleted
    ? { start, end: start + deleted.length - 1, ref: deleted, alt: inserted || '-' }
    : { start: start > 1 ? start - 1 : null, end: '-', ref: '-', alt: inserted };
}
