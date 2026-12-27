// @vitest-environment node
import { createRequire } from 'node:module';
import { expect, it } from 'vitest';
import { buildLocalSelection, buildRowLocationSQL } from './parquet-browser-sql';

it('locates row and fusion identities in a filtered, marked and sorted DuckDB view', async () => {
  const require = createRequire(import.meta.url);
  const bindings = require('@duckdb/duckdb-wasm/blocking');
  const engine = await bindings.createDuckDB(
    { mvp: { mainModule: require.resolve('@duckdb/duckdb-wasm/dist/duckdb-mvp.wasm') } },
    new bindings.VoidLogger(), bindings.NODE_RUNTIME,
  );
  await engine.instantiate();
  const db = engine.connect();
  try {
    db.query(`CREATE TABLE source AS SELECT i AS file_row_number, 'row-' || i AS __row_id,
      'evt-' || i AS id, i AS Position, IF(i % 2 = 0, 'even', 'odd') AS Gene FROM range(120) t(i)`);
    db.query("CREATE TABLE overlays AS SELECT 'row-2' AS row_id, '{\"focused\":true}' AS payload");
    db.query("CREATE TABLE automatic AS SELECT '' AS row_id, '{}' AS baseline");
    const joined = 'FROM source t LEFT JOIN overlays o ON o.row_id=t.__row_id LEFT JOIN automatic a ON a.row_id=t.__row_id';
    const raw = ['id', 'Position', 'Gene'];
    const selection = buildLocalSelection({ offset: 0, limit: 20, sort: 'Position', direction: 'desc', search: 'even' }, raw, 'fusion');
    const rank = (target: Parameters<typeof buildRowLocationSQL>[0]) =>
      db.query(buildRowLocationSQL(target, selection, joined, raw, 'fusion')).toArray()[0]?.idx;
    expect(Number(rank({ rowId: 'row-2' }))).toBe(0);
    expect(Number(rank({ rowId: 'row-40' }))).toBe(40);
    expect(Number(rank({ eventId: 'evt-40' }))).toBe(40);
    expect(rank({ eventId: 'evt-41' })).toBeUndefined();
    expect(rank({ rowId: "row-' OR true --" })).toBeUndefined();
  } finally {
    db.close();
    engine.reset();
  }
}, 30000);
