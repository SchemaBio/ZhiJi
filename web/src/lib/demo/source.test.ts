// @vitest-environment node
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { demoContentSecurityPolicy, isDemoPath } from './policy';
import { demoSelection, staticDemoURL, validateManifest } from './source';

it('only loads checked synthetic assets within the public directory', () => {
  const root = 'public/demo/somatic-v1/';
  const manifest = validateManifest(JSON.parse(readFileSync(root + 'manifest.json', 'utf8')));
  expect(manifest.files.map(f => f.id)).toEqual(['snv-indel', 'cnv-gene', 'fusion']);
  for (const f of manifest.files) {
    const bytes = readFileSync(root + f.file);
    expect(bytes.byteLength).toBe(f.bytes);
    expect(createHash('sha256').update(bytes).digest('hex')).toBe(f.sha256);
  }
  for (const path of ['../test.parquet', '/api/data.json', 'https://example.invalid/a.json', 'a%2fb.json']) {
    expect(() => staticDemoURL(path)).toThrow();
  }
  expect(() => validateManifest({ ...manifest, files: [...manifest.files, manifest.files[0]] })).toThrow();
});

it('keeps business endpoints out of the demo and validates queries', () => {
  expect(isDemoPath('/demo')).toBe(true);
  expect(isDemoPath('/demo-admin')).toBe(false);
  const connect = demoContentSecurityPolicy('nonce', 'https://example.invalid')
    .split('; ').find(d => d.startsWith('connect-src'));
  expect(connect).toContain('/demo/somatic-v1/');
  expect(connect).not.toMatch(/'self'|\/api/);
  const q = { page: 2, pageSize: 10, search: "A'B", chromosome: '1', sort: 'Gene', descending: true };
  const plan = demoSelection(['Gene', 'Chromosome'], q);
  expect(plan.where).toContain("A''B");
  expect(plan.order).toContain('DESC');
  expect(plan.page).toContain('OFFSET 10');
  expect(() => demoSelection(['Gene'], { ...q, sort: 'other' })).toThrow();
  expect(() => demoSelection(['Gene'], { ...q, page: -1 })).toThrow();
});
