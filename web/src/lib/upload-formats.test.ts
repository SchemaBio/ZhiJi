import { expect, it } from 'vitest';
import { FASTQ_FILENAME_PATTERN, VCF_FILENAME_PATTERN } from './upload-formats';

it.each(['sample.fq', 'a.FASTQ.GZ', 'r1.fq.gz'])('accepts %s only as FASTQ', name => {
  expect(FASTQ_FILENAME_PATTERN.test(name)).toBe(true);
  expect(VCF_FILENAME_PATTERN.test(name)).toBe(false);
});
it.each(['a.vcf', 'a.vcf.bgz', 'a.VCF.gz'])('accepts %s only as VCF', name => {
  expect(VCF_FILENAME_PATTERN.test(name)).toBe(true);
  expect(FASTQ_FILENAME_PATTERN.test(name)).toBe(false);
});
it.each(['a.vcf.zip', 'a.fastq.gz.txt', 'file.vcf.gz.gz', 'no_extension'])('rejects %s', name => {
  expect(VCF_FILENAME_PATTERN.test(name) || FASTQ_FILENAME_PATTERN.test(name)).toBe(false);
});
