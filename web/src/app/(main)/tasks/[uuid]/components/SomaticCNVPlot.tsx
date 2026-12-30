'use client';

import { useEffect, useState } from 'react';
import { BarChart3, Maximize2, Minimize2 } from 'lucide-react';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { useText } from '@/i18n/useText';
import { retainBrowserTable } from '@/lib/parquet-browser';
import { getSomaticCNVTrack } from '../result-api';
import { oncologyColumnValue, type OncologyCNVSegment, type OncologyResultRow } from '../oncology-results';
import { cnvExtent, cnvSignal, measurement, numeric, type CNVMetric, type CNVTrack } from '../utils/somatic-cnv';
import { exonSignals, loadCNR } from '../utils/cnv-signal';
import { CNVPlotWindow } from './CNVPlotWindow';
import { SomaticCNVChart, signalKind } from './SomaticCNVChart';

type Props = {
  taskId: string;
  tab: 'cnv-gene' | 'cnv-exon' | 'cnv-chrom';
  row: OncologyResultRow;
  parquetTables?: string[];
  expanded: boolean;
  onExpand: (value: boolean) => void;
};

export function SomaticCNVPlot(props: Props) {
  const { row, tab } = props;
  const signal = cnvSignal(row, tab === 'cnv-chrom');
  if (!signal) return null;
  return <SignalView key={row.id} {...props} selected={signal} />;
}

function SignalView({ taskId, tab, row, parquetTables, selected, expanded, onExpand }: Props & { selected: OncologyCNVSegment }) {
  const t = useText();
  const narrow = useMediaQuery('(max-width: 640px)');
  const gene = String(row.values.gene ?? '');
  const transcript = String(oncologyColumnValue(row, 'transcript') ?? '');
  const { chromosome, start, end } = selected;
  const source = row.cnvSource;
  const hasExons = !!source && tab !== 'cnv-chrom' && !!gene && gene !== '—';
  const hasSegments = !!source && parquetTables?.includes('cnv-chrom');
  const [track, setTrack] = useState<CNVTrack>(hasExons ? 'cnv-exon' : 'cnv-chrom');
  const exonMode = track === 'cnv-exon';
  const [metric, setMetric] = useState<CNVMetric>(!hasExons && numeric(selected.logRatio) ? 'logRatio' : 'copies');
  const [flank, setFlank] = useState(tab === 'cnv-chrom' ? 5_000_000 : 100_000);
  const [remote, setRemote] = useState<OncologyCNVSegment[]>();
  const [failed, setFailed] = useState(false);
  const [retry, setRetry] = useState(0);
  const [active, inspect] = useState<OncologyCNVSegment>();
  const load = track === 'cnv-chrom' ? hasSegments : hasExons;
  useEffect(() => {
    if (!source || !load) return;
    const controller = new AbortController();
    const release = exonMode ? undefined : retainBrowserTable(taskId, track);
    setRemote(undefined);
    setFailed(false);
    const request = exonMode
      ? loadCNR(taskId, source.attemptId, controller.signal).then(bins => {
          const groups = exonSignals(bins, gene, chromosome);
          const rows = transcript && !['.', '—', '-'].includes(transcript)
            ? groups.get(transcript) : groups.size === 1 ? [...groups.values()][0] : undefined;
          return (rows ?? []).map(p => ({
            id: p.exon, chromosome, start: p.start, end: p.end, exonRange: 'Exon ' + p.exon,
            logRatio: p.log2, copies: p.cn,
          }));
        })
      : getSomaticCNVTrack(taskId, track, { chromosome, start, end }, source, gene, transcript, controller.signal);
    request
      .then(points => { if (!controller.signal.aborted) setRemote(points); })
      .catch(() => { if (!controller.signal.aborted) setFailed(true); });
    return () => { controller.abort(); release?.(); };
  }, [taskId, track, exonMode, load, chromosome, start, end, source, gene, transcript, retry]);

  const context = load ? remote ?? [] : row.cnvSegments ?? [];
  const extent = cnvExtent(selected, flank, context);
  const points = exonMode ? context : extent.visible.filter(p => !(track === tab && p.id === row.id));
  const current = active ?? selected;
  const colors = new Set((exonMode ? points : [selected, ...points]).map(point => signalKind(point.event)));
  const label = (key: string) => t('cnvPlot.' + key);
  const format = (value: number | null | undefined) => numeric(value) ? value.toLocaleString(t.locale, { maximumFractionDigits: 4 }) : '—';
  const text = (value?: string) => value?.startsWith('oncologyResults.') ? t(value) : value;
  const locus = (p: OncologyCNVSegment) => p.chromosome + ':' + format(p.start) + '–' + format(p.end);
  const selectedName = [gene, locus(selected)].filter(Boolean).join(' · ');
  const actual = measurement(current, 'copies');
  const reference = metric === 'logRatio' ? 0 : selected.expectedCn;
  const toggle = 'rounded px-2 py-1 font-medium text-fg-muted aria-pressed:bg-canvas-default aria-pressed:text-accent-fg aria-pressed:shadow-sm';
  function controls(large: boolean) {
    return <div className="space-y-2 text-xs">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="inline-flex rounded-md bg-canvas-inset p-0.5">
          {(['logRatio', 'copies'] as const).map(key => <button key={key} type="button" className={toggle}
            aria-pressed={metric === key} onClick={() => { setMetric(key); inspect(undefined); }}>
            {key === 'logRatio' ? 'Log₂' : 'CN'}
          </button>)}
        </div>
        {hasSegments && hasExons && <select aria-label={label('track')} value={track}
          className="min-w-0 rounded border border-border-default bg-canvas-default px-1 py-1 text-xs"
          onChange={e => { setTrack(e.target.value as CNVTrack); inspect(undefined); setRemote(undefined); }}>
          <option value="cnv-chrom">{label('segments')}</option>
          <option value="cnv-exon">{label('exons')}</option>
        </select>}
        {!exonMode && <select aria-label={label('flank')} value={flank}
          className="rounded border border-border-default bg-canvas-default px-1 py-1 text-xs"
          onChange={e => { setFlank(Number(e.target.value)); inspect(undefined); }}>
          <option value={100_000}>±100 kb</option>
          <option value={1_000_000}>±1 Mb</option>
          <option value={5_000_000}>±5 Mb</option>
        </select>}
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-fg-muted">
        {exonMode ? <span>{label('exons')} · {transcript} · {points.length}</span> : <span className="inline-flex items-center gap-1"><span className="h-2.5 w-3 rounded-sm bg-accent-emphasis opacity-25" />{label('selected')}</span>}
        {colors.has('gain') && <span className="inline-flex items-center gap-1"><span className="h-0.5 w-3 bg-danger-fg" />{label('gain')}</span>}
        {colors.has('loss') && <span className="inline-flex items-center gap-1"><span className="h-0.5 w-3 bg-accent-fg" />{label('loss')}</span>}
        {numeric(reference) && <span className="inline-flex items-center gap-1"><span className="w-4 border-t border-dashed border-current" />
          {metric === 'logRatio' ? 'Log₂ = 0' : label('expected') + ' ' + format(reference)}</span>}
      </div>
      {(!exonMode || points.length > 0) && <SomaticCNVChart exonMode={exonMode} selected={selected} points={points} start={extent.start} end={extent.end}
        metric={metric} large={large && !narrow} active={active} inspect={inspect} />}
      <div className="space-y-1 rounded-md bg-canvas-subtle px-2.5 py-2 tabular-nums">
        <div className="flex flex-wrap items-center justify-between gap-1">
          <span className="font-medium text-fg-default">{locus(current)}</span>
          <strong className="text-fg-default">{[current.exonRange, text(current.event)].filter(Boolean).join(' · ')}</strong>
        </div>
        <div className="flex flex-wrap gap-x-3 gap-y-1 text-fg-muted">
          <span>Log₂ <b className="text-fg-default">{format(current.logRatio)}</b></span>
          <span>{numeric(current.cnExact) ? label('exact') : 'CN'} <b className="text-fg-default">{format(actual)}</b></span>
          {numeric(current.expectedCn) && <span>{label('expected')} {format(current.expectedCn)}</span>}
          {numeric(current.deltaVsGeneLog2) && <span>{t('oncologyResults.deltaVsGeneLog2')} {format(current.deltaVsGeneLog2)}</span>}
          {numeric(current.minorCopies) && <span>{t('oncologyResults.minorCopies')} {format(current.minorCopies)}</span>}
          {current.loh && <span>LOH · {text(current.loh)}</span>}
          {current.qc && <span>QC · {text(current.qc)}</span>}
        </div>
      </div>
      {failed ? <p role="status" className="text-warning-fg">{label('failed')}{' '}
        <button type="button" className="text-accent-fg hover:underline" onClick={() => setRetry(v => v + 1)}>{t('oncologyResults.retry')}</button>
      </p> : load && !remote ? <p role="status">{t('oncologyResults.loading')}</p> :
        exonMode ? (points.length ? null : <p role="status" className="text-fg-muted">{label('noExons')}</p>) : <p className="text-fg-muted">{points.length ? t('cnvPlot.context', {
          count: String(points.length), type: label('segments'),
        }) : label('single')}</p>}
      {large && points.length > 0 && <div className="max-h-48 overflow-auto rounded-md border border-border-default">
        <table className="w-full whitespace-nowrap text-left text-xs tabular-nums">
          <thead className="sticky top-0 bg-canvas-subtle text-fg-muted"><tr>
            {[t('oncologyResults.interval'), t('oncologyResults.event'), 'Log₂', 'CN', label('expected'), 'QC'].map(title =>
              <th key={title} scope="col" className="px-2 py-1.5 font-medium">{title}</th>)}
          </tr></thead>
          <tbody>{points.map((p, i) => <tr key={p.id ?? i} tabIndex={0} onFocus={() => inspect(p)} onBlur={() => inspect(undefined)}
            onPointerEnter={() => inspect(p)} onPointerLeave={() => inspect(undefined)}
            className={'border-t border-border-subtle ' + (active === p ? 'bg-accent-subtle' : '')}>
            {[locus(p), [p.exonRange, text(p.event)].filter(Boolean).join(' · ') || '—', format(p.logRatio), format(measurement(p, 'copies')), format(p.expectedCn), text(p.qc) || '—']
              .map((v, index) => <td key={index} className="px-2 py-1.5">{v}</td>)}
          </tr>)}</tbody>
        </table>
      </div>}
    </div>;
  }

  return <section aria-label={label('title')} className="space-y-2 rounded-lg border border-border-default p-3">
    <div className="flex items-center justify-between gap-2">
      <h4 className="inline-flex items-center gap-1.5 text-sm font-semibold"><BarChart3 size={16} className="text-accent-fg" />{label('title')}</h4>
      <button type="button" className="inline-flex items-center gap-1 rounded text-xs font-medium text-accent-fg hover:underline"
        onClick={() => { inspect(undefined); onExpand(!expanded); }}>
        {expanded ? <><Minimize2 size={13} />{t('tasks.closePlotWindow563fdd')}</> : <><Maximize2 size={13} />{label('expand')}</>}
      </button>
    </div>
    {!expanded && controls(false)}
    <CNVPlotWindow open={expanded} title={label('title') + ' · ' + selectedName}
      onClose={() => { inspect(undefined); onExpand(false); }} keyboardDismiss>
      {expanded && controls(true)}
    </CNVPlotWindow>
  </section>;
}
