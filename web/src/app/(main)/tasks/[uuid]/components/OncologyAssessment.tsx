'use client';

import { createContext, useContext, useEffect, useState } from 'react';
import { getMessages } from '@/i18n/messages';
import { useText } from '@/i18n/useText';
import { api } from '@/lib/api';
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
  const labels = getMessages(t.locale).oncologyResults;
  const label = (key:string) => typeof labels === 'object' && Object.hasOwn(labels,key)
    ? t('oncologyResults.'+key) : key;
  const {facts, missing, notes, review} = preAssess(table, values);
  const input = JSON.stringify({table, rowId, attemptId:context?.attemptId, version:context?.version,
    facts:{...facts, reference:context?.reference || undefined}});
  return <div className="space-y-3 break-words text-sm">
    <section className="space-y-2 rounded-lg border border-border-default bg-canvas-subtle p-3">
      <h4 className="font-semibold">本地预评估 · {missing.length ? '证据待补充' : notes.length ? '需重点复核' : '待人工复核'}</h4>
      {notes.map(note => <p key={note}>{note}</p>)}
      {missing.length > 0 && <p className="text-fg-muted">缺少字段 · {missing.map(label).join('、')}</p>}
      <p>{review}</p>
      <details>
        <summary className="cursor-pointer text-accent-fg">查看评估依据（{Object.keys(facts).length}）</summary>
        {Object.entries(facts).map(([k,v]) => <div className="mt-1 flex justify-between gap-2 text-xs" key={k}>
          <span className="text-fg-muted">{label(k)}</span><span className="min-w-0">{v}</span>
        </div>)}
        {context?.reference && <p>参考基因组 · {context.reference}</p>}
      </details>
    </section>
    {ai && (context?.attemptId && Object.keys(facts).length
      ? <Draft key={taskId+input} taskId={taskId} input={input} />
      : <p>缺少结果批次或评估依据，无法进行 AI 评估。</p>)}
  </div>;
}

function Draft({taskId,input}:{taskId:string; input:string}) {
  const readOnly = useInterpretationReadOnly();
  const [view,setView] = useState<View>();
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState('');
  const url = '/v1/tasks/'+encodeURIComponent(taskId)+'/results/assessment';
  useEffect(() => {
    const controller = new AbortController();
    api.post<View>(url, JSON.parse(input), {signal:controller.signal})
      .then(data => { if (!controller.signal.aborted) setView(data); })
      .catch(() => { if (!controller.signal.aborted) setError('无法读取评估记录，请刷新后重试。'); });
    return () => controller.abort();
  }, [url,input]);

  async function generate() {
    setBusy(true);
    setError('');
    try {
      setView(await api.post<View>(url,{...JSON.parse(input),generate:true}));
    } catch {
      setError('未能确认评估结果，请重新打开此页核对记录、权限和模型配置。');
    } finally { setBusy(false); }
  }
  const draft = view?.draft;
  return <section className="space-y-3 rounded-lg border border-border-default p-3">
    <h4 className="font-semibold">AI 评估 · 供人工复核</h4>
    {error && <p role="alert">{error}</p>}
    {!view && !error && <p role="status">正在读取评估记录…</p>}
    {draft ? <>
      <p>{draft.result.summary}</p>
      <h5 className="font-medium">证据分析</h5>
      {draft.result.evidence.map((s,i) => <p key={i}>{s}</p>)}
      <h5 className="font-medium">局限与待核查项</h5>
      {draft.result.limitations.map((s,i) => <p key={i}>{s}</p>)}
      <p className="text-xs text-fg-muted">{draft.model} · {new Date(view.createdAt!).toLocaleString()} · 草稿已保存，未写入人工结论</p>
    </> : view && (readOnly ? <p>只读状态，暂无评估记录。</p> : !view.enabled ? <p>当前服务未启用 AI 评估。</p> : <>
      <p className="text-xs text-fg-muted">点击后将上述评估依据发送至机构配置的模型，结果自动保存为草稿。</p>
      <button type="button" disabled={busy} className="rounded-md border border-border-default px-3 py-2 text-accent-fg disabled:opacity-50" onClick={generate}>
        {busy ? '评估中…' : '生成 AI 评估'}
      </button>
    </>)}
  </section>;
}
