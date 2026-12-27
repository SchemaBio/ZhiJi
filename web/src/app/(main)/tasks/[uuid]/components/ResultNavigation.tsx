'use client';

import { useEffect, useLayoutEffect, useRef, type KeyboardEvent } from 'react';
import { ChevronLeft, ChevronRight, LocateFixed } from 'lucide-react';
import { useText } from '@/i18n/useText';

export interface ResultNavigationProps {
  index: number;
  total: number;
  busy: boolean;
  step: (direction: -1 | 1) => void;
  locate: () => void;
}

export function ResultNavigation({ index, total, busy, step, locate }: ResultNavigationProps) {
  const t = useText();
  const button = 'inline-flex h-7 min-w-7 items-center justify-center gap-1 rounded px-1 text-fg-default hover:bg-canvas-inset aria-disabled:opacity-40 aria-disabled:cursor-default';
  return (
    <div className="flex shrink-0 items-center gap-1 border-b border-border-default px-3 py-1 text-xs">
      <button type="button" className={button} aria-disabled={busy || index <= 0} onClick={() => { if (!busy && index > 0) step(-1); }}
        aria-label={t('resultNavigation.previous')} title={t('resultNavigation.previous')}>
        <ChevronLeft size={16} />
      </button>
      <span aria-live="polite" aria-atomic="true" className="text-center tabular-nums text-fg-muted">
        {t('resultNavigation.position', { current: (index + 1).toLocaleString(t.locale), total: total.toLocaleString(t.locale) })}
      </span>
      <button type="button" className={button} aria-disabled={busy || index + 1 >= total} onClick={() => { if (!busy && index + 1 < total) step(1); }}
        aria-label={t('resultNavigation.next')} title={t('resultNavigation.next')}>
        <ChevronRight size={16} />
      </button>
      <button type="button" className={button + ' ml-auto'} onClick={locate}>
        <LocateFixed size={14} /> {t('resultNavigation.locate')}
      </button>
    </div>
  );
}

// Only move the vertical grid viewport. Page scrolling would also move the
// toolbar and horizontal scrolling would lose the columns being compared.
function reveal(row: HTMLTableRowElement) {
  const viewport = row.closest<HTMLElement>('.variant-results-table');
  if (!viewport) return;
  const bounds = viewport.getBoundingClientRect();
  const top = Math.max(bounds.top, viewport.querySelector('thead')?.getBoundingClientRect().bottom ?? bounds.top);
  const bottom = bounds.top + viewport.clientHeight;
  const rect = row.getBoundingClientRect();
  if (bottom > top && (rect.top < top || rect.bottom > bottom)) {
    viewport.scrollTop += rect.top - top - Math.max(0, (bottom - top - rect.height) / 2);
  }
}

export function useResultNavigation<T extends { id: string }>({
  rows, offset, total, selectedId, open, busy, select, close, goToIndex,
}: {
  rows: T[];
  offset: number;
  total: number;
  selectedId?: string;
  open: boolean;
  busy: boolean;
  select: (row: T) => void;
  close: () => void;
  goToIndex: (index: number) => void;
}) {
  const root = useRef<HTMLDivElement>(null);
  const activeRow = useRef<HTMLTableRowElement | null>(null);
  const restoreFocus = useRef(false);
  const index = rows.findIndex(row => row.id === selectedId);

  // The UI kit exposes data-row-id but only sets aria-selected in checkbox mode.
  useLayoutEffect(() => {
    const elements = root.current?.querySelectorAll<HTMLTableRowElement>('.variant-results-table tbody tr[data-row-id]');
    activeRow.current = null;
    elements?.forEach((row, i) => {
      const selected = row.dataset.rowId === selectedId;
      row.setAttribute('aria-selected', String(selected));
      row.tabIndex = selected || (index < 0 && i === 0) ? 0 : -1;
      if (selected) activeRow.current = row;
    });
  }, [rows, index, selectedId]);
  useLayoutEffect(() => {
    if (activeRow.current) reveal(activeRow.current);
  }, [selectedId, index, offset, open]);

  function returnToRow() {
    restoreFocus.current = true;
    close();
  }
  useEffect(() => {
    if (open || !restoreFocus.current) return;
    restoreFocus.current = false;
    activeRow.current?.focus({ preventScroll: true });
  }, [open]);

  function step(direction: -1 | 1) {
    const next = index + direction;
    if (busy || index < 0 || offset + next < 0 || offset + next >= total) return;
    if (rows[next]) select(rows[next]);
    else goToIndex(offset + next);
  }

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    const row = event.target;
    if (!(row instanceof HTMLTableRowElement) || !row.matches('.variant-results-table tbody tr[data-row-id]')) return;
    const i = rows.findIndex(item => item.id === row.dataset.rowId);
    if (i < 0) return;
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      select(rows[i]);
    } else if (event.key === 'Escape' && open) {
      event.preventDefault();
      returnToRow();
    } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const next = event.key === 'ArrowDown' ? row.nextElementSibling : row.previousElementSibling;
      if (next instanceof HTMLTableRowElement && next.dataset.rowId) {
        next.focus({ preventScroll: true });
        reveal(next);
      }
    }
  }

  const navigation = index < 0 ? undefined : {
    index: offset + index, total, busy, step,
    locate() {
      if (root.current?.querySelector('.yj-inspector[aria-modal="true"]')) returnToRow();
      else if (activeRow.current) {
        reveal(activeRow.current);
        activeRow.current.focus({ preventScroll: true });
      }
    },
  };
  return { root, onKeyDown, navigation, returnToRow };
}
