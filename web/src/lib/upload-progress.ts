import type { TextTranslator } from '@/i18n/text';

export type Processing = { stage: 'assembling' | 'validating'; percent: number };

export function processingLabel(t: TextTranslator, state?: Processing) {
  return state ? t(`uploadExperience.${state.stage}`, { p0: state.percent }) : t('uploadExperience.processing');
}
