import { chineseText, type TextTranslator } from '@/i18n/text';
import type { BillingTransaction } from './billing';

export function billingDisplayType(row: BillingTransaction): string {
  if (row.billing_basis === 'ai_assistance' && row.type === 'failure_refund') return 'ai_refund';
  if (row.billing_basis === 'ai_assistance' && row.type === 'pre_deduction') {
    if (row.billing_state === 'settled') return 'deduction';
    if (row.billing_state === 'refunded') return 'reservation_refunded';
  }
  return row.type;
}

const TASK_ESTIMATE_PATTERN = /^Pre-deduct for task .+ \(estimated (\d+) min\)$/;
const TASK_SETTLEMENT_CHARGED_PATTERN = /\(actual \d+ min, charged (\d+)\)$/;
const TASK_FULL_REFUND_PATTERN = /^Full refund for task /;

export function billingTransactionLabel(row: BillingTransaction, t: TextTranslator = chineseText): string {
  if (row.billing_basis === 'task_estimate' && row.type === 'deduction') {
    return t('billing.taskPreDeductionSettled');
  }
  if (row.billing_basis === 'task_settlement' && row.type === 'deduction') {
    return t('billing.settlementAdditionalCharge');
  }
  const type = billingDisplayType(row);
  const keys: Record<string, string> = {
    recharge: 'billing.addCreditsfa03c4', pre_deduction: 'settings.reservedCharge813760',
    deduction: 'settings.chargeb04d6f', refund: 'settings.refundb82ef8',
    failure_refund: 'settings.failureRefund390d28', adjust: 'settings.adjustment0a4d26',
    ai_refund: 'settings.aiCreditReturned',
    download: 'settings.downloadChargef8580c', settlement: 'settings.settlementConfirmation',
    reservation_refunded: 'settings.reservationRefunded',
    payment_refund: 'stripePayments.refundLedger', payment_dispute: 'stripePayments.disputeLedger', payment_restore: 'stripePayments.restoreLedger',
  };
  return keys[type] ? t(keys[type]) : type || '-';
}

export function billingTransactionDescription(row: BillingTransaction, t: TextTranslator = chineseText): string {
  if (['stripe_payment', 'stripe_test_payment'].includes(row.billing_basis || '')) return t('stripePayments.paymentLedgerDescription');
  if (row.billing_basis === 'task_settlement' && row.billing_unit === 'vCPU' && row.billing_quantity
      && row.billed_minutes && row.credits_per_minute && row.credit_rate_multiplier) {
    const rate = row.credits_per_minute * row.credit_rate_multiplier * Math.max(1, row.billing_quantity / 16);
    const rateText = rate.toLocaleString(t.locale, { maximumFractionDigits: 10 });
    const chargedMatch = TASK_SETTLEMENT_CHARGED_PATTERN.exec(row.description ?? '');
    if (chargedMatch) {
      const preCharged = Number(chargedMatch[1]);
      const actualTotal = Math.max(0, preCharged - row.amount);
      return t('billing.coreTimeLedgerWithBreakdown', {
        p0: String(row.billing_quantity),
        p1: String(row.billed_minutes),
        p2: rateText,
        p3: actualTotal.toLocaleString(t.locale, { maximumFractionDigits: 10 }),
        p4: preCharged.toLocaleString(t.locale, { maximumFractionDigits: 10 }),
      });
    }
    return t('billing.coreTimeLedger', {
      p0: String(row.billing_quantity), p1: String(row.billed_minutes),
      p2: rateText,
    });
  }
  const estimateMatch = row.billing_basis === 'task_estimate'
    ? TASK_ESTIMATE_PATTERN.exec(row.description ?? '')
    : null;
  if (estimateMatch) {
    const minutes = row.billed_minutes && row.billed_minutes > 0 ? row.billed_minutes : Number(estimateMatch[1]);
    if (row.credits_per_minute && row.credit_rate_multiplier) {
      const rate16C = row.credits_per_minute * row.credit_rate_multiplier;
      return t('billing.taskEstimateLedgerWithRate', {
        p0: String(minutes),
        p1: rate16C.toLocaleString(t.locale, { maximumFractionDigits: 10 }),
      });
    }
    return t('billing.taskEstimateLedger', { p0: String(minutes) });
  }
  if (row.billing_basis === 'task_refund' && TASK_FULL_REFUND_PATTERN.test(row.description ?? '')) {
    return t('billing.taskFullRefundLedger');
  }
  const generated = /^AI (hpo|acmg|svcv4|cnv_gain|cnv_loss) \u00b7 (reserve|settle|refund)$/.exec(row.description ?? '');
  if (row.billing_basis !== 'ai_assistance' || !generated) return row.description || '-';
  const feature = generated[1].toUpperCase().replace('_', ' ');
  const type = billingDisplayType(row);
  const keys: Record<string, string> = {
    deduction: 'settings.aiChargeDescription', pre_deduction: 'settings.aiReservationDescription',
    settlement: 'settings.aiSettlementDescription', ai_refund: 'settings.aiRefundDescription',
    reservation_refunded: 'settings.aiRefundedReservationDescription',
  };
  return keys[type] ? t(keys[type], {p0: feature}) : row.description || '-';
}
