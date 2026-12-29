import { useText } from '@/i18n/useText';
import type { ResultContext } from '../types';

export function CNVSexWarning({ context }: { context: Pick<ResultContext, 'qc' | 'oncology'> }) {
  const t = useText();
  const cnv = context.oncology?.['cnv-gene']?.sampleSex?.toLowerCase();
  const tumor = context.qc.find(row => row.memberRole === 'tumor' || row.memberRole === 'single');
  const sry = tumor?.predictedGender?.toLowerCase();
  const reads = tumor?.metrics.find(metric => metric.key === 'sryCount')?.value;
  if ((cnv !== 'male' && cnv !== 'female') || (sry !== 'male' && sry !== 'female') ||
      cnv === sry || typeof reads !== 'number' || !Number.isSafeInteger(reads) || reads < 0) return null;
  const sexLabel = (sex: string) => t(sex === 'male' ? 'samples.male51625d' : 'samples.female26bc84');
  return (
    <p role="alert" className="mb-2 rounded-md border border-warning-emphasis bg-warning-subtle px-3 py-1.5 text-xs text-warning-fg">
      {t('oncologyQc.cnvSexConflict', { reads: reads.toLocaleString(t.locale), sry: sexLabel(sry), cnv: sexLabel(cnv) })}
    </p>
  );
}
