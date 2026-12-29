import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { CNVSexWarning } from './CNVSexWarning';

it('compares tumor SRY including zero reads against the CNV assumption, never the normal sample', () => {
  const tumor = { memberId: 'a', memberRole: 'tumor', predictedGender: 'female', metrics: [{ key: 'sryCount', value: 0 }] };
  const normal = { ...tumor, memberId: 'b', memberRole: 'normal', predictedGender: 'male' };
  const oncology = { 'cnv-gene': { state: 'ready' as const, sampleSex: 'male' } };
  const { rerender } = render(<CNVSexWarning context={{ qc: [normal, tumor], oncology }} />);
  expect(screen.getByRole('alert')).toHaveTextContent(/SRY（0 reads）推断为女.*X\/Y 信号推断为男/);
  for (const sampleSex of ['female', 'unknown']) {
    rerender(<CNVSexWarning context={{ qc: [normal, tumor], oncology: { 'cnv-gene': { state: 'ready', sampleSex } } }} />);
    expect(screen.queryByRole('alert')).toBeNull();
  }
  rerender(<CNVSexWarning context={{ qc: [{ ...tumor, metrics: [] }], oncology }} />);
  expect(screen.queryByRole('alert')).toBeNull();
});
