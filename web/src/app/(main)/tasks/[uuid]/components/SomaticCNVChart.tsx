'use client';

import { useText } from '@/i18n/useText';
import type { OncologyCNVSegment } from '../oncology-results';
import { measurement, numeric, type CNVMetric } from '../utils/somatic-cnv';

interface Props {
  exonMode?: boolean;
  selected: OncologyCNVSegment;
  points: OncologyCNVSegment[];
  start: number;
  end: number;
  metric: CNVMetric;
  large: boolean;
  active?: OncologyCNVSegment;
  inspect: (point?: OncologyCNVSegment) => void;
}

// Colours follow the imported call. A log ratio alone is not an event call.
export function signalKind(event?: string) {
  switch (event?.toUpperCase()) {
    case 'GAIN': case 'AMP': case 'AMPLIFICATION': return 'gain';
    case 'LOSS': case 'HET_DEL': case 'HOM_DEL': case 'DEL': return 'loss';
    default: return 'other';
  }
}

export function SomaticCNVChart({ exonMode, selected, points, start, end, metric, large, active, inspect }: Props) {
  const t = useText();
  const w = large ? 800 : 360, h = large ? 260 : 166;
  const left = large ? 50 : 36, right = w - 14, top = 14, bottom = h - 28;
  const x = (bp: number) => left + (right - left) * (Math.min(end, Math.max(start, bp)) - start) / (end - start);
  const reference = metric === 'logRatio' ? 0 : selected.expectedCn;
  const values = (exonMode ? points : [selected, ...points]).map(point => measurement(point, metric)).filter(numeric);
  if (!values.length) return <p role="status" className="py-6 text-center text-xs text-fg-muted">{t('cnvPlot.noMetric')}</p>;
  if (numeric(reference)) values.push(reference);
  const low = Math.min(...values), high = Math.max(...values);
  const span = Math.max(metric === 'logRatio' ? 0.5 : 1, high - low);
  const scale = Math.pow(10, Math.floor(Math.log10(span / 4)));
  const step = [1, 2, 2.5, 5, 10].map(v => v * scale).find(v => v >= span / 4) ?? span;
  const min = Math.max(metric === 'copies' ? 0 : -Infinity, Math.floor(low / step - 0.2) * step);
  const max = Math.ceil(high / step + 0.2) * step;
  const ticks = Array.from({ length: Math.round((max - min) / step) + 1 }, (_, i) => min + step * i);
  const y = (v: number) => bottom - (bottom - top) * (v - min) / (max - min);
  const mb = (bp: number) => (bp / 1e6).toLocaleString(t.locale, { maximumFractionDigits: 3 });
  const spacing = (right - left) / Math.max(1, points.length);
  const labelStep = Math.max(1, Math.ceil(34 / spacing));
  const line = (point: OncologyCNVSegment, selectedRow: boolean, index = 0) => {
    const value = measurement(point, metric);
    if (!numeric(value)) return null;
    const x1 = x(point.start), x2 = x(point.end);
    const kind = signalKind(point.event);
    const color = kind === 'gain' ? 'var(--color-danger-fg)' : kind === 'loss' ? 'var(--color-accent-fg)' : 'var(--color-fg-muted)';
    const isActive = active === point;
    if (exonMode) {
      const cx = left + (index + 0.5) * spacing;
      return <g key={point.id} onPointerEnter={() => inspect(point)} onClick={() => inspect(point)}>
        <circle cx={cx} cy={y(value)} r={isActive ? 5 : Math.min(4, Math.max(1.5, spacing * .36))}
          fill="var(--color-accent-fg)" tabIndex={0} onFocus={() => inspect(point)} onBlur={() => inspect()}
          aria-label={point.exonRange + ' · ' + value.toFixed(3)} />
        <rect x={cx-spacing/2} y={top} width={spacing} height={bottom-top} fill="transparent" className="cursor-crosshair" />
        {index % labelStep === 0 && <text x={cx} y={h-7} fill="currentColor" textAnchor="middle">{point.id}</text>}
      </g>;
    }
    return <g key={selectedRow ? 'current' : point.id ?? index}
      onPointerEnter={() => inspect(point)} onClick={() => inspect(point)}>
      <line x1={x1} x2={x2} y1={y(value)} y2={y(value)} stroke={color} strokeLinecap="round"
        strokeWidth={selectedRow || isActive ? 4 : 2.5} />
      <circle cx={(x1 + x2) / 2} cy={y(value)} r={isActive ? 5 : selectedRow ? 4 : 2.4}
        fill={color} stroke="var(--color-canvas-default)" strokeWidth="1" />
      <rect x={(x1 + x2) / 2 - Math.max(8, x2 - x1) / 2} y={y(value) - 8} width={Math.max(8, x2 - x1)}
        height={16} fill="transparent" className="cursor-crosshair" />
    </g>;
  };
  return <svg viewBox={`0 0 ${w} ${h}`} role="img" aria-label={t('cnvPlot.title') + ' · ' + selected.chromosome + ' · ' + (metric === 'copies' ? 'CN' : 'Log₂')}
    className="block w-full text-fg-muted" fontSize={large ? 12 : 11} onPointerLeave={() => inspect()}>
    <rect x={left} y={top} width={right-left} height={bottom-top} fill="var(--color-canvas-subtle)" rx="4" />
    {!exonMode && <rect x={x(selected.start)} y={top} width={Math.max(2, x(selected.end)-x(selected.start))}
      height={bottom-top} fill="var(--color-accent-emphasis)" opacity="0.12" />}
    {ticks.map(v => {
      if (numeric(reference) && Math.abs(y(reference) - y(v)) < 14) return null;
      return <g key={v}>
        <line x1={left} x2={right} y1={y(v)} y2={y(v)} stroke="currentColor" opacity=".16" />
        <text x={left-6} y={y(v)+4} textAnchor="end" fill="currentColor">{Number(v.toFixed(2))}</text>
      </g>;
    })}
    {numeric(reference) && <g>
      <line x1={left} x2={right} y1={y(reference)} y2={y(reference)} stroke="currentColor" strokeDasharray="4 4" />
      <text x={left-6} y={y(reference)+4} textAnchor="end" fill="currentColor" fontWeight="600">{reference}</text>
    </g>}
    {!exonMode && (large ? [0, .25, .5, .75, 1] : [0, .5, 1]).map(fraction => {
      const bp = start + fraction * (end - start);
      return <text key={fraction} x={x(bp)} y={h-7} textAnchor={fraction === 0 ? 'start' : fraction === 1 ? 'end' : 'middle'}
        fill="currentColor">{mb(bp)}{fraction === 1 ? ' Mb' : ''}</text>;
    })}
    {points.map((point, index) => line(point, false, index))}
    {!exonMode && line(selected, true)}
  </svg>;
}
