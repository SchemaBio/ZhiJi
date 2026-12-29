'use client';

import { createContext, useContext, useEffect, useState } from 'react';
import { getMessages } from '@/i18n/messages';
import { useText } from '@/i18n/useText';
import { api } from '@/lib/api';
import { chemotherapySource } from '../chemotherapy-display';
import { preAssess } from '../assessment';
import type { OncologyTab } from '../oncology-results';
import { useInterpretationReadOnly } from './InterpretationLock';

export const AssessmentContext = createContext<{attemptId:string; version:string; reference?:string} | null>(null);

type View = {
  enabled: boolean;
  createdAt?: string;
  draft?: { model:string; result:{summary:string; evidence:string[]; limitations:string[]} };
};

export function OncologyAssessment({taskId, table, rowId, values, ai = false}: {
  taskId:string; table:OncologyTab; rowId:string; values:Record<string,unknown>; ai?:boolean;
}) {
  const context = useContext(AssessmentContext);
  const t = useText();
  const { oncologyResults: labels, chemotherapyCatalog: catalog } = getMessages(t.locale);
  const label = (key:string) => typeof labels === 'object' && Object.hasOwn(labels,key)
    ? t('oncologyResults.'+key) : typeof catalog === 'object' && Object.hasOwn(catalog,key) ? t('chemotherapyCatalog.'+key) : key;
  const {facts, missing, notes, review} = preAssess(table, values, t);
  const input = JSON.stringify({table, rowId, locale:t.locale, attemptId:context?.attemptId, version:context?.version,
    facts:{...facts, reference:context?.reference || undefined}});
  return <div className="space-y-3 break-words text-sm">
    <section className="space-y-2 rounded-lg border border-border-default bg-canvas-subtle p-3">
      <h4 className="font-semibold">{t('oncologyAssessment.local')} · {missing.length ? t('oncologyAssessment.incomplete') : notes.length ? t('oncologyAssessment.priority') : t('oncologyAssessment.pending')}</h4>
      {notes.map(note => <p key={note}>{note}</p>)}
      {missing.length > 0 && <p className="text-fg-muted">{t('oncologyAssessment.missing')} · {missing.map(label).join(t.locale.startsWith('zh') ? '、' : ', ')}</p>}
      <p>{review}</p>
      <details>
        <summary className="cursor-pointer text-accent-fg">{t('oncologyAssessment.facts', {count:Object.keys(facts).length})}</summary>
        {Object.entries(facts).map(([k,v]) => <div className="mt-1 flex justify-between gap-2 text-xs" key={k}>
          <span className="text-fg-muted">{label(k)}</span><span className="min-w-0">{k === 'sampleSource' ? chemotherapySource(v,t) : v.startsWith('chemotherapyCatalog.') || v.startsWith('oncologyResults.') ? t(v) : v}</span>
        </div>)}
        {context?.reference && <p>{t('oncologyAssessment.reference')} · {context.reference}</p>}
      </details>
    </section>
    {ai && (context?.attemptId && Object.keys(facts).length
      ? <Draft key={taskId+input} taskId={taskId} input={input} />
      : <p>{t('oncologyAssessment.noInput')}</p>)}
  </div>;
}

function Draft({taskId,input}:{taskId:string; input:string}) {
  const t = useText();
  const readOnly = useInterpretationReadOnly();
  const [view,setView] = useState<View>();
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState('');
  const url = '/v1/tasks/'+encodeURIComponent(taskId)+'/results/assessment';
  useEffect(() => {
    const controller = new AbortController();
    api.post<View>(url, JSON.parse(input), {signal:controller.signal})
      .then(data => { if (!controller.signal.aborted) setView(data); })
      .catch(() => { if (!controller.signal.aborted) setError('oncologyAssessment.loadError'); });
    return () => controller.abort();
  }, [url,input]);

  async function generate() {
    setBusy(true);
    setError('');
    try {
      setView(await api.post<View>(url,{...JSON.parse(input),generate:true}));
    } catch {
      setError('oncologyAssessment.generateError');
    } finally { setBusy(false); }
  }
  const draft = view?.draft;
  return <section className="space-y-3 rounded-lg border border-border-default p-3">
    <h4 className="font-semibold">{t('oncologyAssessment.ai')}</h4>
    {error && <p role="alert">{t(error)}</p>}
    {!view && !error && <p role="status">{t('oncologyAssessment.loading')}</p>}
    {draft ? <>
      <p>{draft.result.summary}</p>
      <h5 className="font-medium">{t('oncologyAssessment.evidence')}</h5>
      {draft.result.evidence.map((s,i) => <p key={i}>{s}</p>)}
      <h5 className="font-medium">{t('oncologyAssessment.limitations')}</h5>
      {draft.result.limitations.map((s,i) => <p key={i}>{s}</p>)}
      <p className="text-xs text-fg-muted">{draft.model} · {new Date(view.createdAt!).toLocaleString(t.locale)} · {t('oncologyAssessment.saved')}</p>
    </> : view && (readOnly ? <p>{t('oncologyAssessment.readonly')}</p> : !view.enabled ? <p>{t('oncologyAssessment.disabled')}</p> : <>
      <p className="text-xs text-fg-muted">{t('oncologyAssessment.notice')}</p>
      <button type="button" disabled={busy} className="rounded-md border border-border-default px-3 py-2 text-accent-fg disabled:opacity-50" onClick={generate}>
        {busy ? t('oncologyAssessment.busy') : t('oncologyAssessment.generate')}
      </button>
    </>)}
  </section>;
}
