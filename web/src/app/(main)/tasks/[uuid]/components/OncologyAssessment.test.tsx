import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { preAssess, profiles } from '../assessment';
import { api } from '@/lib/api';
import { AssessmentContext, OncologyAssessment } from './OncologyAssessment';

vi.mock('@/lib/api', () => ({api:{post:vi.fn()}}));
vi.mock('./InterpretationLock', () => ({useInterpretationReadOnly:()=>false}));

it('checks all module profiles without treating missing values as negative results', () => {
  for (const table of Object.keys(profiles) as (keyof typeof profiles)[]) {
    const empty = preAssess(table,{sampleId:'private', gene:'.'});
    expect(empty.facts).toEqual({});
    expect(empty.missing.length).toBeGreaterThan(0);
    for (const key of empty.missing) expect(profiles[table].fields.split(' ')).toContain(key);
  }
  expect(preAssess('fusion',{splitReads:0,spanningPairs:0}).notes.join()).toContain('均为零');
  expect(preAssess('snv-indel',{pon:false,tumorDp:0}).facts).toEqual({pon:'false',tumorDp:'0'});
  expect(preAssess('cnv-exon',{copies:1,expectedCn:2}).notes.join()).toContain('偏低');
  expect(preAssess('chemotherapy',{sampleSource:'tumor'}).notes.join()).toContain('胚系验证');
});

it('only requests generation on click and isolates saved drafts by row', async () => {
  const post = vi.mocked(api.post);
  const saved = {enabled:true,createdAt:'2026-01-01',draft:{model:'test',result:{summary:'测试草稿',evidence:['支持读段'],limitations:['缺少断点']}}};
  post.mockResolvedValueOnce({enabled:true}).mockResolvedValueOnce(saved).mockResolvedValueOnce({enabled:false}).mockResolvedValueOnce(saved);
  const panel = (rowId:string,ai=true) => <AssessmentContext.Provider value={{attemptId:'a',version:'v'}}>
    <OncologyAssessment taskId="task" table="fusion" rowId={rowId} values={{sampleId:'private',gene5:'example'}} ai={ai}/>
  </AssessmentContext.Provider>;
  const {rerender} = render(panel('one',false));
  expect(post).not.toHaveBeenCalled();
  rerender(panel('one'));
  fireEvent.click(await screen.findByText('生成 AI 评估'));
  expect(await screen.findByText('测试草稿')).toBeInTheDocument();
  expect(post.mock.calls[1][1]).toMatchObject({generate:true,rowId:'one',attemptId:'a'});
  expect(JSON.stringify(post.mock.calls)).not.toContain('private');
  rerender(panel('two'));
  expect(screen.queryByText('测试草稿')).toBeNull();
  expect(await screen.findByText(/未启用/)).toBeInTheDocument();
  rerender(panel('one'));
  expect(await screen.findByText('测试草稿')).toBeInTheDocument();
});

it('uses reported MSI cutoffs only when the result is evaluable', () => {
  const msi = {metric:'MSI', threshold:'≥25% MSI-H, ≥10% & <25% MSI-L', result:'25.00%',
    status:'oncologyResults.ready', interpretation:'MSI-H'};
  expect(preAssess('biomarkers',msi).notes.join()).toContain('MSI-H，与报告一致');
  expect(preAssess('biomarkers',{...msi,analyzableSites:0}).notes.join()).toContain('暂不核算');
  expect(preAssess('biomarkers',{...msi,threshold:null}).notes.join()).toContain('未提供阈值');
});

it('flags discordant germline annotations for review', () => {
  expect(preAssess('germline',{gnomadAF:0.1,clinvarSignificance:'Pathogenic'}).notes.join()).toContain('冲突');
});

it('uses tumor depth instead of a default generic zero for somatic coverage', () => {
  const missing = preAssess('snv-indel', {depth:0});
  expect(missing.missing).toContain('tumorDp');
  expect(missing.facts).not.toHaveProperty('depth');
  expect(preAssess('snv-indel', {depth:0, tumorDp:120}).notes.join()).not.toContain('覆盖深度为零');
  expect(preAssess('snv-indel', {tumorDp:0}).notes.join()).toContain('覆盖深度为零');
});
