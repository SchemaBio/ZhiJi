// @vitest-environment node
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { createRequire } from 'node:module';
import { existsSync, readFileSync } from 'node:fs';
import path from 'node:path';
import type { DuckDBConnection } from '@duckdb/duckdb-wasm/blocking';
import { compileSomaticFilter, createSomaticFilterPreset } from '../index';
import { buildLocalSelection } from '../../parquet-browser-sql';

const require = createRequire(import.meta.url);
const previewDir = path.join(process.env.TEMP || '/tmp', 'zhiji-preview', '20241100-0000-4000-8000-000000000001');
const hasPreviewParquets = existsSync(path.join(previewDir, 'snv-indel.parquet'));

describe.skipIf(!hasPreviewParquets)('somatic-filters real DuckDB-Wasm query on 202411 golden Parquets', () => {
  let connection: DuckDBConnection;
  let engine: { reset: () => void; registerFileBuffer: (name: string, data: Uint8Array) => void };

  beforeAll(async () => {
    const bindings = require('@duckdb/duckdb-wasm/blocking');
    const db = await bindings.createDuckDB(
      { mvp: { mainModule: require.resolve('@duckdb/duckdb-wasm/dist/duckdb-mvp.wasm') } },
      new bindings.VoidLogger(),
      bindings.NODE_RUNTIME,
    );
    await db.instantiate();
    engine = db;
    connection = db.connect();
    connection.query('CREATE TABLE overlays(row_id VARCHAR PRIMARY KEY, payload JSON, version BIGINT); CREATE TABLE automatic(row_id VARCHAR PRIMARY KEY, baseline JSON)');
  }, 30000);

  afterAll(() => {
    connection?.close();
    engine?.reset();
  });

  const cases = [
    { table: 'snv-indel' as const, expectedStrict: 29 },
    { table: 'cnv-gene' as const, expectedStrict: 2 },
    { table: 'cnv-exon' as const, expectedStrict: 3 },
    { table: 'cnv-chrom' as const, expectedStrict: 2 },
    { table: 'fusion' as const, expectedStrict: 4 },
  ];

  for (const c of cases) {
    it(`executes strict_default and raw_all SQL on ${c.table}.parquet`, () => {
      const pqPath = path.join(previewDir, `${c.table}.parquet`);
      engine.registerFileBuffer(`${c.table}.parquet`, new Uint8Array(readFileSync(pqPath)));
      connection.query('DROP TABLE IF EXISTS source');
      connection.query(`CREATE TABLE source AS SELECT *, sha256('id/sha/' || CAST(file_row_number AS VARCHAR)) AS __row_id FROM read_parquet('${c.table}.parquet', file_row_number=true)`);
      const raw = connection
        .query('DESCRIBE source')
        .toArray()
        .map(r => String(r.column_name))
        .filter(s => s !== 'file_row_number' && s !== '__row_id');

      const state = createSomaticFilterPreset(c.table, 'pair', 'strict_default');
      const whereExpr = compileSomaticFilter(state);
      const sel = buildLocalSelection({ offset: 0, limit: 50, whereExpr }, raw, c.table);
      const joined = 'FROM source t LEFT JOIN overlays o ON o.row_id=t.__row_id LEFT JOIN automatic a ON a.row_id=t.__row_id';
      const cnt = Number(connection.query(`SELECT count(*) AS n ${joined}${sel.where}`).toArray()[0].n);
      const keys = connection.query(`SELECT t.file_row_number ${joined}${sel.where} ORDER BY ${sel.order} LIMIT 50 OFFSET 0`).toArray();
      expect(cnt).toBe(c.expectedStrict);
      expect(keys.length).toBe(c.expectedStrict);
    });
  }
});
