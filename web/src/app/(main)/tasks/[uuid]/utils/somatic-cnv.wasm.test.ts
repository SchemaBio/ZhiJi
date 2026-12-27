// @vitest-environment node
import { createRequire } from 'node:module';
import { expect, it, vi } from 'vitest';
import { buildLocalSelection } from '@/lib/parquet-browser-sql';
import { queryBrowserParquet } from '@/lib/parquet-browser';
import { getSomaticCNVTrack } from '../result-api';

vi.mock('@/lib/parquet-browser', () => ({ queryBrowserParquet: vi.fn() }));

it('queries only overlapping exon intervals for the selected gene and transcript in DuckDB-Wasm', async () => {
  const require = createRequire(import.meta.url);
  const bindings = require('@duckdb/duckdb-wasm/blocking');
  const engine = await bindings.createDuckDB(
    { mvp: { mainModule: require.resolve('@duckdb/duckdb-wasm/dist/duckdb-mvp.wasm') } },
    new bindings.VoidLogger(), bindings.NODE_RUNTIME,
  );
  await engine.instantiate();
  const db = engine.connect();
  try {
    const raw = ['Gene', 'Transcript', 'Chromosome', 'Start', 'End', 'Exon_Range', 'Log2_Mean'];
    db.query(`CREATE TABLE source AS SELECT * REPLACE (CAST(Log2_Mean AS DOUBLE) AS Log2_Mean) FROM (VALUES
      (0,'ABC','TX','X',500,600,'2-3',-0.2),
      (1,'ABC','TX','chrX',50,250,'1',0.0),
      (2,'ABC','OTHER','X',300,400,'3',0.7),
      (3,'ABC','TX','Y',300,400,'4',0.6),
      (4,'DEF','TX','X',300,400,'5',0.3),
      (5,'ABC','TX','X',5000600,5000700,'6',0.1)
    ) AS t(file_row_number, Gene, Transcript, Chromosome, "Start", "End", Exon_Range, Log2_Mean)`);
    vi.mocked(queryBrowserParquet).mockImplementation(async (_task, table, query) => {
      const { where, order } = buildLocalSelection(query, raw, table);
      const result = db.query(`SELECT t.* FROM source t CROSS JOIN (SELECT '{}' AS payload) o
        CROSS JOIN (SELECT '{}' AS baseline) a ${where} ORDER BY ${order}`);
      const items = result.toArray().map((r: { toJSON: () => Record<string, unknown> }) => r.toJSON());
      return { items, total: items.length, rowCount: 6, columns: raw, columnTypes: {}, fieldProfileVersion: 'parquet-fields-v2',
        version: 'v1', attemptId: 'attempt', offset: 0, limit: 200 };
    });
    const track = await getSomaticCNVTrack('task', 'cnv-exon', { chromosome: 'chrX', start: 100, end: 600 },
      { attemptId: 'attempt', datasetVersion: 'v1' }, 'ABC', 'TX', new AbortController().signal);
    expect(track.map(point => [point.exonRange, point.logRatio])).toEqual([['1', 0], ['2-3', -0.2]]);
  } finally {
    db.close();
    engine.reset();
  }
}, 30000);
