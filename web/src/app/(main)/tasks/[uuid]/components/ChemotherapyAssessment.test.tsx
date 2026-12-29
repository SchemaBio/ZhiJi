import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { api } from '@/lib/api';
import { useAppLocale } from '@/components/providers/LocaleProvider';
import { AssessmentContext, OncologyAssessment } from './OncologyAssessment';

vi.mock('@/lib/api', () => ({api:{post:vi.fn()}}));
vi.mock('@/components/providers/LocaleProvider', () => ({useAppLocale:vi.fn()}));
vi.mock('./InterpretationLock', () => ({useInterpretationReadOnly:()=>false}));

it('changes the chemotherapy assessment language without changing the source or reusing another language’s draft', async () => {
  const post = vi.mocked(api.post);
  post.mockResolvedValue({enabled:true});
  const panel = () => <AssessmentContext.Provider value={{attemptId:'run', version:'1'}}>
    <OncologyAssessment taskId="task" table="chemotherapy" rowId="drug" ai
      values={{sampleSource:'tumor (待胚系确认)', phenotype:'normal', depth:0, qc:'WARN', gene:'DPYD'}} />
  </AssessmentContext.Provider>;
  const {rerender} = render(<></>);
  for (const [locale, action, source, warning] of [
    ['zh-CN','生成 AI 评估','肿瘤样本（待胚系确认）','需胚系验证'],
    ['zh-Hant','產生 AI 評估','腫瘤檢體（待生殖系確認）','需進行生殖系驗證'],
    ['en','Generate AI assessment','Tumor sample (germline confirmation pending)','Germline confirmation is required'],
    ['es-419','Generar evaluación con IA','Muestra tumoral (pendiente de confirmación en línea germinal)','Se requiere confirmación'],
  ] as const) {
    vi.mocked(useAppLocale).mockReturnValue(locale);
    rerender(panel());
    const button = await screen.findByText(action);
    expect(screen.getByText(source)).toBeInTheDocument();
    expect(screen.getByText('normal')).toBeInTheDocument();
    expect(screen.getByText(warning,{exact:false})).toBeInTheDocument();
    expect(post.mock.calls.at(-1)?.[1]).toMatchObject({locale, facts:{sampleSource:'tumor (待胚系确认)'}});
    if (locale === 'en') {
      post.mockResolvedValueOnce({enabled:true, createdAt:'2026-01-01', draft:{model:'mock',result:{summary:'English draft',evidence:[],limitations:[]}}});
      fireEvent.click(button);
      expect(await screen.findByText('English draft')).toBeInTheDocument();
      expect(post.mock.calls.at(-1)?.[1]).toMatchObject({locale,generate:true});
    } else expect(screen.queryByText('English draft')).toBeNull();
  }
});
