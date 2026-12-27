import { describe, expect, it } from 'vitest';
import { billingDisplayType, billingTransactionLabel, billingTransactionDescription } from './billing-presentation';
import { createTextTranslator } from '@/i18n/text';
import { locales } from '@/i18n/locales';
import type { BillingTransaction } from './billing';

const reservation: BillingTransaction = {id: 23, org_id: 'org', amount: -1, balance_after: 9,
 type: 'pre_deduction', reference_id: 'ai:request', billing_basis: 'ai_assistance',
 description: 'AI hpo · reserve', created_by: 1, created_at: '2026-10-25T09:18:02Z'};

describe('AI credit ledger presentation', () => {
 it('shows a settled reservation as a charge even when the settlement is on another page', () => {
  const row = {...reservation, billing_state: 'settled' as const};
  expect(billingDisplayType(row)).toBe('deduction');
  expect(billingTransactionLabel(row)).toBe('扣费');
  expect(billingTransactionDescription(row)).toBe('HPO AI 辅助生成扣费');
  expect(row.type).toBe('pre_deduction');
  expect(row.amount).toBe(-1);
 });
 it('keeps pending reservations and refunded reservations distinct', () => {
  expect(billingDisplayType({...reservation, billing_state: 'reserved'})).toBe('pre_deduction');
  const refunded = {...reservation, billing_state: 'refunded' as const};
  expect(billingDisplayType(refunded)).toBe('reservation_refunded');
  expect(billingTransactionLabel(refunded)).toBe('预扣已退回');
  expect(billingDisplayType(reservation)).toBe('pre_deduction');
 });
 it.each(locales)('labels AI refunds without claiming the generation failed in %s', locale => {
  const t = createTextTranslator(locale);
  const refunded = {...reservation, type: 'failure_refund' as const, amount: 1, description: 'AI acmg · refund', billing_state: 'refunded' as const};
  expect(billingDisplayType(refunded)).toBe('ai_refund');
  expect(billingTransactionLabel(refunded, t)).toBe(t('settings.aiCreditReturned'));
  expect(billingTransactionDescription(refunded, t)).toBe(t('settings.aiRefundDescription', {p0: 'ACMG'}));
 });
 it('labels the zero-value settlement as confirmation without a second charge', () => {
  const row = {...reservation, type: 'settlement', amount: 0, description: 'AI hpo · settle', billing_state: 'settled' as const};
  expect(billingTransactionLabel(row)).toBe('结算确认');
  expect(billingTransactionDescription(row)).toBe('HPO AI 辅助生成已结算，无额外扣费');
  expect(reservation.amount + row.amount).toBe(-1);
 });
 it('preserves unrelated entries and custom descriptions', () => {
  const task = {...reservation, billing_basis: 'task_estimate', billing_state: 'settled' as const, description: 'User description'};
  expect(billingDisplayType(task)).toBe('pre_deduction');
  expect(billingTransactionDescription(task)).toBe('User description');
 });
 it.each(locales)('localizes settlement and AI charge descriptions in %s', locale => {
  const t = createTextTranslator(locale);
  expect(billingTransactionLabel({...reservation, type:'settlement'}, t)).not.toBe('settlement');
  expect(billingTransactionDescription({...reservation, billing_state:'settled'}, t)).not.toContain('reserve');
 });
});

it.each(locales)('presents isolated development Stripe entries like live entries in %s', locale => {
 const t = createTextTranslator(locale);
 for (const type of ['recharge', 'payment_refund', 'payment_dispute', 'payment_restore']) {
  const row = {...reservation, type, amount: type === 'recharge' || type === 'payment_restore' ? 10 : -10, billing_basis: 'stripe_test_payment'};
  const live = {...row, billing_basis: 'stripe_payment'};
  expect(billingTransactionLabel(row, t)).toBe(billingTransactionLabel(live, t));
  expect(billingTransactionDescription(row, t)).toBe(t('stripePayments.paymentLedgerDescription'));
  expect(billingTransactionDescription(row, t)).toBe(billingTransactionDescription(live, t));
 }
});

it('uses the original settlement snapshot to explain the core-time charge', () => {
  expect(billingTransactionDescription({
    ...reservation, billing_basis: 'task_settlement', billing_quantity: 32, billing_unit: 'vCPU',
    billed_minutes: 40, credits_per_minute: 1, credit_rate_multiplier: 1.5,
  })).toBe('32C · 40 分钟 · 每分钟 3 积分');
});

it('explains task pre-deductions and settlement top-ups clearly across locales', () => {
  const preDeduct: BillingTransaction = {
    ...reservation,
    type: 'deduction',
    amount: -129,
    billing_basis: 'task_estimate',
    billed_minutes: 56,
    credits_per_minute: 1,
    credit_rate_multiplier: 2,
    description: 'Pre-deduct for task d47974fc-8202-4f55-9933-644fc0542c1b:45f2113d-eaa7-4f7a-9a2f-4082d33c3470 (estimated 56 min)',
  };
  expect(billingTransactionLabel(preDeduct)).toBe('任务预扣');
  expect(billingTransactionDescription(preDeduct)).toBe('任务预扣 · 按 16C 预估 56 分钟 · 每分钟 2 积分（含 15% 缓冲/保底）');

  const topUp: BillingTransaction = {
    ...reservation,
    type: 'deduction',
    amount: -43,
    billing_basis: 'task_settlement',
    billing_quantity: 32,
    billing_unit: 'vCPU',
    billed_minutes: 43,
    credits_per_minute: 1,
    credit_rate_multiplier: 2,
    description: 'Additional deduction for task d47974fc:45f2113d (actual 43 min, charged 129)',
  };
  expect(billingTransactionLabel(topUp)).toBe('结算补扣');
  expect(billingTransactionDescription(topUp)).toBe('32C · 43 分钟 · 每分钟 4 积分（实耗 172，已预扣 129）');

  const refund: BillingTransaction = {
    ...reservation,
    type: 'failure_refund',
    amount: 129,
    billing_basis: 'task_refund',
    description: 'Full refund for task d47974fc:45f2113d',
  };
  expect(billingTransactionDescription(refund)).toBe('任务预扣全额退回');

  for (const locale of locales) {
    const t = createTextTranslator(locale);
    expect(billingTransactionDescription(preDeduct, t)).not.toContain('Pre-deduct for task');
    expect(billingTransactionDescription(topUp, t)).toContain('172');
  }
});
