import { afterEach, describe, expect, it, vi } from 'vitest';
import { billingTransactionTaskId, summarizeTaskBilling, getBillingConfig, calculateEstimatedCredits, type BillingTransaction } from './billing';

it('does not turn an approval credit grant user reference into a task link', () => {
  const grant = { ...row(1, 'adjust', 500, 'approval'), reference_id: '7', billing_basis: 'registration_grant' };
  expect(billingTransactionTaskId(grant)).toBeNull();
  expect(grant.reference_id).toBe('7');
  expect(billingTransactionTaskId({ ...grant, related_task_id: '7' })).toBeNull();
});

it('preserves computation and explicit AI task references', () => {
  expect(billingTransactionTaskId(row(1, 'pre_deduction', -5, 'attempt', 'task_estimate'))).toBe('task');
  const ai = { ...row(2, 'pre_deduction', -1, 'attempt'), reference_id: 'ai:request', billing_basis: 'ai_assistance' };
  expect(billingTransactionTaskId(ai)).toBeNull();
  expect(billingTransactionTaskId({ ...ai, related_task_id: 'task-uuid' })).toBe('task-uuid');
});

function row(id: number, type: string, amount: number, attempt: string, billing_basis?: string): BillingTransaction {
  return { id, type, amount, reference_id: `task:${attempt}`, org_id: 'org', balance_after: 0,
    created_by: 1, created_at: `2026-10-09T00:00:0${id}Z`, billing_basis };
}

describe('task reservations across retries', () => {
  it('shows only the current retry while leaving the input ledger intact', () => {
    const summary = summarizeTaskBilling('task', [row(3, 'pre_deduction', -77, 'new'),
      row(2, 'failure_refund', 77, 'old'), row(1, 'pre_deduction', -77, 'old')]);
    expect(summary).toMatchObject({ preDeducted: 77, deducted: 77, refunded: 0, netCost: 77, transactionCount: 1 });
  });
  it('does not show a reservation after a full failure refund', () => {
    expect(summarizeTaskBilling('task', [row(1, 'pre_deduction', -77, 'old'),
      row(2, 'failure_refund', 77, 'old')])).toMatchObject({ preDeducted: 0, netCost: 0 });
  });
  it('does not confuse an old delayed refund with the current attempt', () => {
    expect(summarizeTaskBilling('task', [row(1, 'pre_deduction', -77, 'old'),
      row(2, 'pre_deduction', -77, 'new'), row(3, 'failure_refund', 77, 'old')]).preDeducted).toBe(77);
  });
  it('shows the settled retry refund of 16, excluding the previous failure refund of 112', () => {
    const ledger = [row(1, 'pre_deduction', -112, 'old', 'task_estimate'), row(2, 'failure_refund', 112, 'old', 'task_refund'),
      row(3, 'deduction', -112, 'new', 'task_estimate'), row(4, 'refund', 16, 'new', 'task_settlement')];
    expect(summarizeTaskBilling('task', [...ledger].reverse())).toMatchObject({preDeducted: 0, deducted: 112, refunded: 16, netCost: 96, transactionCount: 2});
    expect(ledger).toHaveLength(4);
  });
  it('does not select a late additional settlement of an old attempt', () => {
    expect(summarizeTaskBilling('task', [row(1, 'pre_deduction', -112, 'old'), row(2, 'pre_deduction', -112, 'new'),
      row(3, 'deduction', -10, 'old', 'task_settlement'), row(4, 'failure_refund', 112, 'old')]))
      .toMatchObject({preDeducted: 112, deducted: 112, refunded: 0, netCost: 112});
  });
  it.each([
    [row(2, 'refund', 37, 'old'), 40],
    [row(2, 'settlement', 0, 'old'), 77],
    [row(2, 'deduction', -23, 'old', 'task_settlement'), 100],
  ])('clears the reservation on terminal settlement', (settlement, netCost) => {
    expect(summarizeTaskBilling('task', [row(1, 'pre_deduction', -77, 'old'), settlement]))
      .toMatchObject({ preDeducted: 0, netCost });
  });
});

afterEach(() => vi.unstubAllGlobals());

it('requests uncached organization rates for the somatic-v1 workflow', async () => {
  const config = { credits_per_minute: 1, credit_rate_multiplier: 2, download_credits: 1, min_balance: -20 };
  const fetcher = vi.fn().mockResolvedValue(Response.json({ data: config }));
  vi.stubGlobal('fetch', fetcher);
  expect(await getBillingConfig()).toEqual(config);
  expect(fetcher).toHaveBeenCalledWith(
    '/api/v1/billing/effective-config?workflow_contract_version=somatic-v1',
    expect.objectContaining({ method: 'GET', cache: 'no-store' }),
  );
  expect(calculateEstimatedCredits(60, config)).toBe(138);
});

it('reserves 115% with exact rounding and applies the VCF floor', () => {
  const config = { credits_per_minute: 1, credit_rate_multiplier: 1, download_credits: 1, min_balance: -20 };
  expect(calculateEstimatedCredits(25, null, 'vcf2anno')).toBeNull();
  expect(calculateEstimatedCredits(999, config, 'vcf2anno')).toBe(29);
  expect(calculateEstimatedCredits(25, { ...config, workflow_multiplier: 0.5 }, 'vcf2anno')).toBe(20);
  expect(calculateEstimatedCredits(70, config, 'tumor_single')).toBe(81);
  expect(calculateEstimatedCredits(100, config, 'tumor_single')).toBe(115);
  expect(calculateEstimatedCredits(70, { ...config, credit_rate_multiplier: 1.2, workflow_multiplier: 1.25 }, 'tumor_single')).toBe(121);
});

it.each([['tumor_single', 23], ['tumor_paired', 23]] as const)(
  'uses the %s workflow rate without a family minimum',
  (template, minimum) => {
    const config = { credits_per_minute: 1, credit_rate_multiplier: 2 } as never;
    expect(calculateEstimatedCredits(10, config, template)).toBe(minimum);
    expect(calculateEstimatedCredits(60, config, template)).toBe(138);
  },
);

it('does not turn Stripe payment order references into task links', () => {
 for (const billing_basis of ['stripe_payment', 'stripe_test_payment']) {
  expect(billingTransactionTaskId({ ...row(9, 'recharge', 10, 'order-uuid', billing_basis), reference_id: 'order-uuid' })).toBeNull();
 }
});
