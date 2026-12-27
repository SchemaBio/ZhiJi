import { useText } from '@/i18n/useText';
import type { BillingConfig } from '@/lib/billing';

export function TaskBillingNotice({ config }: { config: BillingConfig | null }) {
  const t = useText();
  const rate = config && config.credits_per_minute * config.credit_rate_multiplier * (config.workflow_multiplier ?? 1);
  const format = (value: number) => value.toLocaleString(t.locale, { maximumFractionDigits: 10 });

  return (
    <section className="space-y-1 rounded-md border border-border-default bg-canvas-subtle px-3 py-2.5 text-xs leading-5 text-fg-muted">
      <h3 className="text-sm font-medium text-fg-default">{t('billing.coreTimeTitle')}</h3>
      <p>{t('billing.coreTimeRule')}</p>
      {rate !== null && <p className="font-medium tabular-nums text-fg-default">
        {t('billing.coreTimeRates', { p0: format(rate), p1: format(rate * 2) })}
      </p>}
      <p>{t('billing.coreTimeReservation')}</p>
      <p>{t('billing.coreTimeMinimum')}</p>
      <details>
        <summary className="cursor-pointer text-accent-fg">{t('billing.coreTimeDetails')}</summary>
        <p>{t('billing.coreTimeExceptions')}</p>
      </details>
    </section>
  );
}
