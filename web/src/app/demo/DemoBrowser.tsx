'use client';

import { useEffect, useState } from 'react';
import { ArrowDown, ArrowUp, ArrowUpDown, ChevronLeft, ChevronRight, FlaskConical, Search } from 'lucide-react';
import { locales, localeNames } from '@/i18n/locales';
import { useText } from '@/i18n/useText';
import { DemoSource, loadDemoManifest, type DemoManifest, type DemoPage } from '@/lib/demo/source';

const copy = {
  'zh-CN': ['肿瘤解读工作台', '只读演示 · 所有样本和变异均为合成数据，仅用于展示操作。', '肿瘤与对照配对', '拷贝数', '融合', '搜索基因或位点', '正在加载示例…', '加载失败，点击重试', '登录', '上一页', '下一页', '清空筛选', '全部染色体'],
  'zh-Hant': ['腫瘤解讀工作台', '唯讀示範 · 所有樣本和變異均為合成資料，僅用於展示操作。', '腫瘤與對照配對', '拷貝數', '融合', '搜尋基因或位點', '載入中…', '載入失敗，點擊重試', '登入', '上一頁', '下一頁', '清除篩選', '所有染色體'],
  en: ['Somatic workspace', 'Read-only demo · All samples and variants are synthetic and for demonstration only.', 'Tumor–normal pair', 'Copy number', 'Fusions', 'Search genes or loci', 'Loading demo…', 'Failed to load. Retry', 'Sign in', 'Previous', 'Next', 'Reset filters', 'All chromosomes'],
  'es-419': ['Análisis somático', 'Demo de solo lectura · Todas las muestras y variantes son sintéticas y solo sirven de ejemplo.', 'Par tumor y normal', 'Copias', 'Fusiones', 'Buscar genes o loci', 'Cargando…', 'Error al cargar. Reintentar', 'Ingresar', 'Anterior', 'Siguiente', 'Restablecer', 'Todos los cromosomas'],
};

export function DemoBrowser() {
  const { locale } = useText();
  const t = copy[locale];
  const [ready, setReady] = useState<{ source: DemoSource; manifest: DemoManifest }>();
  const [retry, setRetry] = useState(0);
  const [error, setError] = useState(false);
  const [tab, setTab] = useState(0);
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState('');
  const [chr, setChr] = useState('');
  const [sort, setSort] = useState('');
  const [desc, setDesc] = useState(false);
  const [data, setData] = useState<DemoPage>();
  const file = ready?.manifest.files[tab];

  useEffect(() => {
    const source = new DemoSource();
    const ctrl = new AbortController();
    setReady(undefined);
    setError(false);
    loadDemoManifest(ctrl.signal).then(async manifest => {
      await source.open(manifest);
      if (!ctrl.signal.aborted) setReady({ source, manifest });
    }).catch(() => { if (!ctrl.signal.aborted) setError(true); });
    return () => { ctrl.abort(); void source.close(); };
  }, [retry]);

  useEffect(() => {
    if (!file || !ready) return;
    let active = true;
    setData(undefined);
    ready.source.query(file.id, { page, pageSize: 10, search, chromosome: chr, sort, descending: desc })
      .then(result => { if (active) setData(result); })
      .catch(() => { if (active) setError(true); });
    return () => { active = false; };
  }, [ready, file, page, search, chr, sort, desc]);

  const reset = () => { setSearch(''); setChr(''); setPage(1); setSort(''); setDesc(false); };
  const pages = Math.max(1, Math.ceil((data?.total ?? 0) / 10));
  return <main className="h-dvh overflow-auto bg-canvas-subtle text-fg-default">
    <header className="flex items-center gap-3 border-b border-border-default bg-canvas-default px-4 py-3 md:px-8">
      <FlaskConical className="text-accent-fg" aria-hidden /><strong className="mr-auto text-lg">ZhiJi <span className="text-sm font-normal text-fg-muted">/ Demo</span></strong>
      <select aria-label="Language" className="rounded-md border border-border-default bg-canvas-default px-2 py-1" value={locale} onChange={e => window.location.assign('/demo?lang=' + e.target.value)}>
        {locales.map(l => <option key={l} value={l}>{localeNames[l]}</option>)}
      </select>
      <a className="rounded-md bg-accent-emphasis px-4 py-1.5 text-sm text-fg-on-emphasis" href="/login">{t[8]}</a>
    </header>
    <div className="mx-auto max-w-7xl space-y-5 px-4 py-6 md:px-8">
      <aside role="note" className="rounded-md border border-warning-muted bg-warning-subtle px-4 py-2 text-sm text-warning-fg">{t[1]}</aside>
      <h1 className="text-2xl font-semibold">{t[0]}</h1>
      {error ? <button role="alert" className="yj-tool-button" onClick={() => setRetry(x => x + 1)}>{t[7]}</button> : !ready || !file ? <p role="status">{t[6]}</p> : <>
        <p className="text-sm text-fg-muted">{t[2]} · {ready.manifest.sample.name} / {ready.manifest.sample.normal} · {ready.manifest.source.reference}</p>
        <section className="yj-panel overflow-hidden">
          <div className="flex flex-wrap gap-4 border-b border-border-default px-4">
            {ready.manifest.files.map((f, i) => <button key={f.id} aria-pressed={tab === i} onClick={() => { reset(); setTab(i); }} className={'border-b-2 py-3 text-sm font-semibold ' + (tab === i ? 'border-accent-emphasis text-accent-fg' : 'border-transparent text-fg-muted')}>{['SNV / InDel', t[3], t[4]][i]} · {f.rows}</button>)}
          </div>
          <div className="flex flex-wrap items-center gap-3 p-4 text-sm">
            <label className="flex items-center gap-2 rounded-md border border-border-default px-3 py-2"><Search size={15}/><input type="search" className="bg-transparent" aria-label={t[5]} placeholder={t[5]} value={search} onChange={e => {setSearch(e.target.value); setPage(1);}}/></label>
            <select aria-label={t[12]} className="rounded-md border border-border-default bg-canvas-default px-3 py-2" value={chr} onChange={e => {setChr(e.target.value); setPage(1);}}>
              <option value="">{t[12]}</option>{Array.from({ length: Math.min(file.rows, 22) }, (_, i) => <option key={i} value={i + 1}>chr{i + 1}</option>)}
            </select>
            <button className="text-accent-fg" onClick={reset}>{t[11]}</button>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full whitespace-nowrap text-left text-sm">
              <thead className="bg-canvas-subtle text-fg-muted"><tr>{file.columns.map(col => {
                const Icon = col !== sort ? ArrowUpDown : desc ? ArrowDown : ArrowUp;
                return <th key={col} aria-sort={sort !== col ? 'none' : desc ? 'descending' : 'ascending'}><button className="flex w-full items-center gap-2 px-4 py-3" onClick={() => {setPage(1); setSort(col); setDesc(col === sort && !desc);}}>{col}<Icon size={13}/></button></th>;
              })}</tr></thead>
              <tbody>{data?.rows.map(row => <tr className="border-t border-border-muted hover:bg-canvas-subtle" key={String(row.__demo_ordinal)}>
                {file.columns.map(col => <td key={col} className="px-4 py-3 font-mono tabular-nums first:font-semibold first:text-accent-fg">{col === 'VAF' ? (Number(row[col])*100).toFixed(1)+'%' : String(row[col] ?? '—')}</td>)}
              </tr>)}</tbody>
            </table>
          </div>
          <div className="flex items-center justify-end gap-4 border-t border-border-default px-4 py-3 text-sm">
            <span role="status" className="mr-auto">{data ? data.total+' / '+file.rows : t[6]}</span>
            <button className="yj-tool-button" aria-label={t[9]} disabled={page === 1} onClick={() => setPage(page - 1)}><ChevronLeft size={16}/></button>
            {page} / {pages}
            <button className="yj-tool-button" aria-label={t[10]} disabled={page >= pages} onClick={() => setPage(page + 1)}><ChevronRight size={16}/></button>
          </div>
        </section>
      </>}
    </div>
  </main>;
}
