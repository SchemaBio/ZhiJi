import type { TextTranslator } from '@/i18n/text';

// Translate only source codes, leaving genotypes, phenotypes and free text intact.
export function chemotherapySource(value: string, t: TextTranslator): string {
  switch (value) {
    case 'normal': return t('oncologyAssessment.normal');
    case 'tumor': return t('oncologyAssessment.tumor');
    case 'tumor (待胚系确认)': return t('oncologyAssessment.tumorPending');
    default: return value;
  }
}
