'use client';

import * as React from 'react';
import { SlidersHorizontal, Save, RotateCcw, ShieldCheck, Layers, Filter } from 'lucide-react';
import { api } from '@/lib/api';
import { useText } from '@/i18n/useText';
import {
  createSomaticFilterPreset,
  type SomaticAnalysisMode,
  type SomaticExecutionMode,
  type SomaticFilterState,
  type SomaticPresetId,
} from '@/lib/somatic-filters';

interface SavedViewRecord {
  id: string;
  name: string;
  scope?: string;
  version: number;
  stateJson?: string;
  state_json?: string;
}

export interface SomaticFilterToolbarProps {
  taskId: string;
  state: SomaticFilterState;
  onChange: (next: SomaticFilterState) => void;
  filteredTotal?: number;
  unfilteredTotal?: number;
  loading?: boolean;
}

const PRESETS: Array<{ id: Exclude<SomaticPresetId, 'custom'>; labelKey: string }> = [
  { id: 'strict_default', labelKey: 'somaticFilter.presetStrict' },
  { id: 'sensitive', labelKey: 'somaticFilter.presetSensitive' },
  { id: 'raw_all', labelKey: 'somaticFilter.presetRawAll' },
];

export function SomaticFilterToolbar({
  taskId,
  state,
  onChange,
  filteredTotal,
  unfilteredTotal,
  loading,
}: SomaticFilterToolbarProps) {
  const t = useText();
  const [drawerOpen, setDrawerOpen] = React.useState(false);
  const [savedViews, setSavedViews] = React.useState<SavedViewRecord[]>([]);
  const [saveOpen, setSaveOpen] = React.useState(false);
  const [viewName, setViewName] = React.useState('');
  const [viewScope, setViewScope] = React.useState<'personal' | 'org'>('personal');
  const [saving, setSaving] = React.useState(false);
  const [saveMessage, setSaveMessage] = React.useState<string | null>(null);

  const loadViews = React.useCallback(async () => {
    try {
      const list = await api.get<SavedViewRecord[]>(
        `/v1/tasks/${encodeURIComponent(taskId)}/results/tables/${encodeURIComponent(state.table)}/views`,
      );
      setSavedViews(Array.isArray(list) ? list.filter(view => {
        try { return JSON.parse(view.stateJson ?? view.state_json ?? '{}').somaticFilter?.table === state.table; }
        catch { return false; }
      }) : []);
    } catch {
      // Ignore when views endpoint is unavailable
    }
  }, [taskId, state.table]);

  React.useEffect(() => {
    void loadViews();
  }, [loadViews]);

  const applyPreset = (preset: Exclude<SomaticPresetId, 'custom'>) => {
    onChange(createSomaticFilterPreset(state.table, state.mode, preset));
  };

  const setExecutionMode = (executionMode: SomaticExecutionMode) => {
    onChange({
      ...state,
      preset: state.preset === 'raw_all' ? 'custom' : state.preset,
      executionMode,
      rules: { ...state.rules, useTagOnly: executionMode === 'tag' },
    } as SomaticFilterState);
  };

  const patchRules = (patch: Record<string, unknown>) => {
    onChange({
      ...state,
      preset: 'custom',
      executionMode: 'dynamic',
      rules: { ...state.rules, ...patch, useTagOnly: false },
    } as SomaticFilterState);
  };

  const handleSaveView = async () => {
    const trimmed = viewName.trim();
    if (!trimmed || saving) return;
    setSaving(true);
    setSaveMessage(null);
    try {
      const existing = savedViews.find(v => v.name === trimmed);
      await api.post(
        `/v1/tasks/${encodeURIComponent(taskId)}/results/tables/${encodeURIComponent(state.table)}/views`,
        {
          name: trimmed,
          scope: viewScope,
          expectedVersion: existing?.version ?? 0,
          state: { somaticFilter: state },
        },
      );
      setViewName('');
      setSaveOpen(false);
      setSaveMessage(t('somaticFilter.viewSaved'));
      await loadViews();
    } catch {
      setSaveMessage(t('somaticFilter.viewSaveFailed'));
      await loadViews();
    } finally {
      setSaving(false);
    }
  };

  const handleSelectSavedView = (viewId: string) => {
    const found = savedViews.find(v => v.id === viewId);
    if (!found) return;
    const raw = found.stateJson ?? found.state_json;
    if (!raw) return;
    try {
      const parsed = JSON.parse(raw) as { somaticFilter?: SomaticFilterState };
      if (parsed.somaticFilter && parsed.somaticFilter.table === state.table) {
        onChange(parsed.somaticFilter);
      }
    } catch {
      // Ignore malformed state
    }
  };

  const excluded =
    typeof unfilteredTotal === 'number' && typeof filteredTotal === 'number'
      ? Math.max(0, unfilteredTotal - filteredTotal)
      : undefined;

  return (
    <div className="rounded-lg border border-border-default bg-canvas-subtle/60 px-3 py-2 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        {/* Preset segmented switcher */}
        <div
          role="group"
          aria-label={t('somaticFilter.presetGroup')}
          className="inline-flex rounded-md border border-border-default bg-canvas-default p-0.5"
        >
          {PRESETS.map(p => {
            const active = state.preset === p.id;
            return (
              <button
                key={p.id}
                type="button"
                aria-pressed={active}
                onClick={() => applyPreset(p.id)}
                className={
                  'rounded px-2.5 py-1 text-xs font-medium transition-colors ' +
                  (active
                    ? 'bg-accent-emphasis text-fg-on-emphasis'
                    : 'text-fg-muted hover:bg-canvas-subtle hover:text-fg-default')
                }
              >
                {t(p.labelKey)}
              </button>
            );
          })}
          {state.preset === 'custom' && (
            <span className="rounded bg-attention-subtle px-2 py-1 text-xs font-medium text-attention-fg">
              {t('somaticFilter.presetCustom')}
            </span>
          )}
        </div>

        {/* Dynamic metric vs fast soft-tag toggle */}
        {state.preset !== 'raw_all' && (
          <div className="inline-flex items-center gap-1 rounded-md border border-border-default bg-canvas-default px-1.5 py-0.5">
            <button
              type="button"
              onClick={() => setExecutionMode('dynamic')}
              aria-pressed={state.executionMode === 'dynamic'}
              className={
                'rounded px-2 py-0.5 text-[11px] font-medium ' +
                (state.executionMode === 'dynamic'
                  ? 'bg-accent-subtle text-accent-fg'
                  : 'text-fg-muted hover:text-fg-default')
              }
            >
              {t('somaticFilter.modeDynamic')}
            </button>
            <button
              type="button"
              onClick={() => setExecutionMode('tag')}
              aria-pressed={state.executionMode === 'tag'}
              className={
                'rounded px-2 py-0.5 text-[11px] font-medium ' +
                (state.executionMode === 'tag'
                  ? 'bg-accent-subtle text-accent-fg'
                  : 'text-fg-muted hover:text-fg-default')
              }
            >
              {t('somaticFilter.modeTag')}
            </button>
          </div>
        )}

        {/* Quick business slices */}
        {state.table === 'snv-indel' && (
          <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-border-default bg-canvas-default px-2 py-1 text-fg-default">
            <input
              type="checkbox"
              checked={state.rules.codingImpactOnly}
              onChange={e => patchRules({ codingImpactOnly: e.target.checked })}
            />
            <span>{t('somaticFilter.codingOnly')}</span>
          </label>
        )}
        {state.table === 'fusion' && (
          <div className="flex flex-wrap items-center gap-1.5">
            {(
              [
                ['fusionsOnly', 'somaticFilter.fusionsOnly'],
                ['inFrameOnly', 'somaticFilter.inFrameOnly'],
                ['reciprocalOnly', 'somaticFilter.reciprocalOnly'],
                ['ighOnly', 'somaticFilter.ighOnly'],
              ] as const
            ).map(([key, labelKey]) => (
              <label
                key={key}
                className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-border-default bg-canvas-default px-2 py-1 text-fg-default"
              >
                <input
                  type="checkbox"
                  checked={state.rules[key]}
                  onChange={e =>
                    onChange({
                      ...state,
                      rules: { ...state.rules, [key]: e.target.checked },
                    })
                  }
                />
                <span>{t(labelKey)}</span>
              </label>
            ))}
          </div>
        )}

        {/* Drawer toggle */}
        <button
          type="button"
          aria-expanded={drawerOpen}
          onClick={() => setDrawerOpen(v => !v)}
          className="inline-flex items-center gap-1 rounded-md border border-border-default bg-canvas-default px-2.5 py-1 font-medium text-fg-default hover:bg-canvas-subtle"
        >
          <SlidersHorizontal className="h-3.5 w-3.5" />
          <span>{t('somaticFilter.tuneRules')}</span>
        </button>

        {/* Saved presets selector */}
        {savedViews.length > 0 && (
          <select
            aria-label={t('somaticFilter.savedViews')}
            defaultValue=""
            onChange={e => {
              if (e.target.value) handleSelectSavedView(e.target.value);
            }}
            className="rounded-md border border-border-default bg-canvas-default px-2 py-1 text-xs text-fg-default"
          >
            <option value="">{t('somaticFilter.savedViews')}</option>
            {savedViews.map(v => (
              <option key={v.id} value={v.id}>
                {v.name} {v.scope === 'org' ? '(机构)' : ''}
              </option>
            ))}
          </select>
        )}

        {/* Save view button */}
        <button
          type="button"
          onClick={() => setSaveOpen(v => !v)}
          className="inline-flex items-center gap-1 rounded-md border border-border-default bg-canvas-default px-2 py-1 text-fg-muted hover:text-fg-default"
          title={t('somaticFilter.savePreset')}
        >
          <Save className="h-3.5 w-3.5" />
          <span>{t('somaticFilter.savePreset')}</span>
        </button>

        {state.preset !== 'strict_default' && (
          <button
            type="button"
            onClick={() => applyPreset('strict_default')}
            className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-fg-muted hover:bg-canvas-default hover:text-fg-default"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            <span>{t('somaticFilter.resetDefault')}</span>
          </button>
        )}

        {/* Live filtered vs unfiltered count badge */}
        <div
          data-testid="somatic-filter-count"
          className="ml-auto inline-flex items-center gap-1.5 rounded-full border border-border-default bg-canvas-default px-2.5 py-0.5 tabular-nums text-fg-default"
        >
          <Filter className="h-3 w-3 text-accent-fg" />
          {loading ? (
            <span className="text-fg-muted">{t('oncologyResults.loading')}</span>
          ) : typeof filteredTotal === 'number' && typeof unfilteredTotal === 'number' ? (
            <span>
              {t('somaticFilter.countSummary', {
                filtered: filteredTotal.toLocaleString(t.locale),
                unfiltered: unfilteredTotal.toLocaleString(t.locale),
                excluded: (excluded ?? 0).toLocaleString(t.locale),
              })}
            </span>
          ) : (
            <span>—</span>
          )}
        </div>
      </div>

      {/* Save preset inline bar */}
      {saveOpen && (
        <div className="mt-2 flex flex-wrap items-center gap-2 border-t border-border-subtle pt-2">
          <input
            type="text"
            value={viewName}
            onChange={e => setViewName(e.target.value)}
            placeholder={t('somaticFilter.presetNamePlaceholder')}
            className="w-48 rounded-md border border-border-default bg-canvas-default px-2 py-1 text-xs"
          />
          <select
            value={viewScope}
            onChange={e => setViewScope(e.target.value as 'personal' | 'org')}
            className="rounded-md border border-border-default bg-canvas-default px-2 py-1 text-xs"
          >
            <option value="personal">{t('somaticFilter.scopePersonal')}</option>
            <option value="org">{t('somaticFilter.scopeOrg')}</option>
          </select>
          <button
            type="button"
            disabled={saving || !viewName.trim()}
            onClick={() => void handleSaveView()}
            className="rounded-md bg-accent-emphasis px-2.5 py-1 font-medium text-fg-on-emphasis disabled:opacity-50"
          >
            {t('somaticFilter.confirmSave')}
          </button>
          {saveMessage && <span className="text-fg-muted">{saveMessage}</span>}
        </div>
      )}

      {/* Collapsible rule & threshold fine-tuning drawer */}
      {drawerOpen && (
        <div className="mt-2 space-y-2 border-t border-border-subtle pt-2.5">
          {state.table.startsWith('cnv-') && state.executionMode === 'tag' && (
            <p className="text-xs text-fg-muted">{t('somaticFilter.modeDynamic')}</p>
          )}
          {state.table === 'snv-indel' && (
            <SNVRulesEditor
              rules={state.rules}
              mode={state.mode}
              onPatch={patchRules}
            />
          )}
          {state.table === 'cnv-gene' && (
            <CNVGeneRulesEditor rules={state.rules} onPatch={patchRules} />
          )}
          {state.table === 'cnv-exon' && (
            <CNVExonRulesEditor rules={state.rules} onPatch={patchRules} />
          )}
          {state.table === 'cnv-chrom' && (
            <CNVChromRulesEditor rules={state.rules} onPatch={patchRules} />
          )}
          {state.table === 'fusion' && (
            <FusionRulesEditor rules={state.rules} onPatch={patchRules} />
          )}
        </div>
      )}
    </div>
  );
}

function NumericField({
  label,
  value,
  step = 0.01,
  min,
  max,
  enabled,
  onToggle,
  onValue,
}: {
  label: string;
  value: number;
  step?: number;
  min?: number;
  max?: number;
  enabled?: boolean;
  onToggle?: (checked: boolean) => void;
  onValue: (n: number) => void;
}) {
  return (
    <label className="flex items-center gap-1.5 rounded border border-border-default bg-canvas-default px-2 py-1">
      {onToggle && (
        <input
          type="checkbox"
          checked={enabled}
          onChange={e => onToggle(e.target.checked)}
        />
      )}
      <span className="whitespace-nowrap text-fg-muted">{label}</span>
      <input
        type="number"
        step={step}
        min={min}
        max={max}
        disabled={enabled === false}
        value={Number.isFinite(value) ? value : 0}
        onChange={e => {
          const n = Number(e.target.value);
          if (Number.isFinite(n)) onValue(n);
        }}
        className="w-20 rounded border border-border-subtle bg-canvas-subtle px-1.5 py-0.5 text-right font-mono text-xs text-fg-default disabled:opacity-40"
      />
    </label>
  );
}

function SNVRulesEditor({
  rules,
  mode,
  onPatch,
}: {
  rules: Extract<SomaticFilterState, { table: 'snv-indel' }>['rules'];
  mode: SomaticAnalysisMode;
  onPatch: (patch: Record<string, unknown>) => void;
}) {
  const t = useText();
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <NumericField
          label="TLOD ≥"
          value={rules.minTlod}
          step={0.5}
          min={0}
          enabled={rules.minTlodEnabled}
          onToggle={v => onPatch({ minTlodEnabled: v })}
          onValue={v => onPatch({ minTlod: v })}
        />
        <NumericField
          label="Tumor VAF ≥"
          value={rules.minTumorAf}
          step={0.01}
          min={0}
          max={1}
          enabled={rules.minTumorAfEnabled}
          onToggle={v => onPatch({ minTumorAfEnabled: v })}
          onValue={v => onPatch({ minTumorAf: v })}
        />
        <NumericField
          label="Tumor DP ≥"
          value={rules.minTumorDp}
          step={5}
          min={0}
          enabled={rules.minTumorDpEnabled}
          onToggle={v => onPatch({ minTumorDpEnabled: v })}
          onValue={v => onPatch({ minTumorDp: v })}
        />
        <NumericField
          label="Tumor Alt AD ≥"
          value={rules.minTumorAltAd}
          step={1}
          min={0}
          enabled={rules.minTumorAltAdEnabled}
          onToggle={v => onPatch({ minTumorAltAdEnabled: v })}
          onValue={v => onPatch({ minTumorAltAd: v })}
        />
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <NumericField
          label={mode === 'pair' ? 'Pair NLOD ≥' : 'POPAF ≥'}
          value={mode === 'pair' ? rules.minNlod : rules.minPopaf}
          step={0.1}
          min={0}
          enabled={rules.germlineFilterEnabled}
          onToggle={v => onPatch({ germlineFilterEnabled: v })}
          onValue={v => onPatch(mode === 'pair' ? { minNlod: v } : { minPopaf: v })}
        />
        <NumericField
          label="gnomAD AF ≤"
          value={rules.maxGnomadAf}
          step={0.005}
          min={0}
          max={1}
          enabled={rules.germlineFilterEnabled}
          onValue={v => onPatch({ maxGnomadAf: v })}
        />
        {mode === 'pair' && (
          <>
            <NumericField
              label="NALOD ≤"
              value={rules.maxNalod}
              step={0.2}
              enabled={rules.normalArtifactGuardEnabled}
              onToggle={v => onPatch({ normalArtifactGuardEnabled: v })}
              onValue={v => onPatch({ maxNalod: v })}
            />
            <NumericField
              label="Normal/Tumor AF <"
              value={rules.maxNormalArtifactRatio}
              step={0.05}
              min={0}
              max={1}
              enabled={rules.normalArtifactGuardEnabled}
              onValue={v => onPatch({ maxNormalArtifactRatio: v })}
            />
          </>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-3 text-fg-default">
        <label className="inline-flex cursor-pointer items-center gap-1.5">
          <input
            type="checkbox"
            checked={rules.excludeArtifactTags}
            onChange={e => onPatch({ excludeArtifactTags: e.target.checked })}
          />
          <span>{t('somaticFilter.excludeArtifactTags')}</span>
        </label>
        <label className="inline-flex cursor-pointer items-center gap-1.5">
          <input
            type="checkbox"
            checked={rules.exemptHotspot}
            onChange={e => onPatch({ exemptHotspot: e.target.checked })}
          />
          <ShieldCheck className="h-3.5 w-3.5 text-accent-fg" />
          <span>{t('somaticFilter.exemptHotspot')}</span>
        </label>
        <label className="inline-flex cursor-pointer items-center gap-1.5">
          <input
            type="checkbox"
            checked={rules.exemptMarked}
            onChange={e => onPatch({ exemptMarked: e.target.checked })}
          />
          <Layers className="h-3.5 w-3.5 text-accent-fg" />
          <span>{t('somaticFilter.exemptMarked')}</span>
        </label>
      </div>
    </div>
  );
}

function CNVGeneRulesEditor({
  rules,
  onPatch,
}: {
  rules: Extract<SomaticFilterState, { table: 'cnv-gene' }>['rules'];
  onPatch: (patch: Record<string, unknown>) => void;
}) {
  const t = useText();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <NumericField label="HOM_DEL CN ≤" value={rules.homDelCn} step={0.05} min={0} max={2} onValue={v => onPatch({ homDelCn: v })} />
      <NumericField label="HET_DEL CN ≤" value={rules.hetDelCn} step={0.05} min={0} max={2} onValue={v => onPatch({ hetDelCn: v })} />
      <NumericField label="GAIN CN ≥" value={rules.gainCn} step={0.1} min={2} onValue={v => onPatch({ gainCn: v })} />
      <NumericField label="AMP CN ≥" value={rules.ampCn} step={0.2} min={2} onValue={v => onPatch({ ampCn: v })} />
      <NumericField label="|Z-Score| ≥" value={rules.minAbsZScore} step={0.5} min={0} onValue={v => onPatch({ minAbsZScore: v })} />
      <NumericField label="Exons ≥" value={rules.minAffectedExons} step={1} min={0} onValue={v => onPatch({ minAffectedExons: v })} />
      <NumericField label={t('somaticFilter.affectedFractionMin')} value={rules.minAffectedFraction} step={0.05} min={0} max={1} onValue={v => onPatch({ minAffectedFraction: v })} />
      <label className="inline-flex cursor-pointer items-center gap-1.5 pl-1">
        <input type="checkbox" checked={rules.exemptMarked} onChange={e => onPatch({ exemptMarked: e.target.checked })} />
        <span>{t('somaticFilter.exemptMarked')}</span>
      </label>
    </div>
  );
}

function CNVExonRulesEditor({
  rules,
  onPatch,
}: {
  rules: Extract<SomaticFilterState, { table: 'cnv-exon' }>['rules'];
  onPatch: (patch: Record<string, unknown>) => void;
}) {
  const t = useText();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <NumericField label="HET_DEL CN ≤" value={rules.hetDelCn} step={0.05} min={0} max={2} onValue={v => onPatch({ hetDelCn: v })} />
      <NumericField label="GAIN CN ≥" value={rules.gainCn} step={0.1} min={2} onValue={v => onPatch({ gainCn: v })} />
      <NumericField label="|Z-Score| ≥" value={rules.minAbsZScore} step={0.5} min={0} onValue={v => onPatch({ minAbsZScore: v })} />
      <NumericField label={t('somaticFilter.twoExonDeletionMax')} value={rules.subgenic2ExonHetDelCn} step={0.05} min={0} max={2} onValue={v => onPatch({ subgenic2ExonHetDelCn: v })} />
      <NumericField label={t('somaticFilter.twoExonGainMin')} value={rules.subgenic2ExonGainCn} step={0.1} min={2} onValue={v => onPatch({ subgenic2ExonGainCn: v })} />
      <NumericField label="1-Exon |Z| ≥" value={rules.singleExonMinZ} step={0.5} min={0} onValue={v => onPatch({ singleExonMinZ: v })} />
      <label className="inline-flex cursor-pointer items-center gap-1.5 pl-1">
        <input type="checkbox" checked={rules.exemptMarked} onChange={e => onPatch({ exemptMarked: e.target.checked })} />
        <span>{t('somaticFilter.exemptMarked')}</span>
      </label>
    </div>
  );
}

function CNVChromRulesEditor({
  rules,
  onPatch,
}: {
  rules: Extract<SomaticFilterState, { table: 'cnv-chrom' }>['rules'];
  onPatch: (patch: Record<string, unknown>) => void;
}) {
  const t = useText();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <NumericField label="Probes ≥" value={rules.minProbes} step={1} min={0} onValue={v => onPatch({ minProbes: v })} />
      <NumericField label={t('somaticFilter.deletionMax')} value={rules.delCnMax} step={0.1} min={0} max={2} onValue={v => onPatch({ delCnMax: v })} />
      <NumericField label={t('somaticFilter.amplificationMin')} value={rules.ampCnMin} step={0.1} min={2} onValue={v => onPatch({ ampCnMin: v })} />
      <label className="inline-flex cursor-pointer items-center gap-1.5 pl-1">
        <input type="checkbox" checked={rules.excludeAntitarget} onChange={e => onPatch({ excludeAntitarget: e.target.checked })} />
        <span>{t('somaticFilter.excludeAntitarget')}</span>
      </label>
      <label className="inline-flex cursor-pointer items-center gap-1.5 pl-1">
        <input type="checkbox" checked={rules.exemptMarked} onChange={e => onPatch({ exemptMarked: e.target.checked })} />
        <span>{t('somaticFilter.exemptMarked')}</span>
      </label>
    </div>
  );
}

function FusionRulesEditor({
  rules,
  onPatch,
}: {
  rules: Extract<SomaticFilterState, { table: 'fusion' }>['rules'];
  onPatch: (patch: Record<string, unknown>) => void;
}) {
  const t = useText();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <NumericField
        label="Uniq_Frag ≥"
        value={rules.minUniqFrag}
        step={1}
        min={0}
        enabled={rules.minUniqFragEnabled}
        onToggle={v => onPatch({ minUniqFragEnabled: v })}
        onValue={v => onPatch({ minUniqFrag: v })}
      />
      <NumericField
        label="AF ≥"
        value={rules.minAf}
        step={0.005}
        min={0}
        max={1}
        enabled={rules.minAfEnabled}
        onToggle={v => onPatch({ minAfEnabled: v })}
        onValue={v => onPatch({ minAf: v })}
      />
      <NumericField
        label="DP ≥"
        value={rules.minDp}
        step={5}
        min={0}
        enabled={rules.minDpEnabled}
        onToggle={v => onPatch({ minDpEnabled: v })}
        onValue={v => onPatch({ minDp: v })}
      />
      <NumericField
        label="Mean_MAPQ ≥"
        value={rules.minMeanMapq}
        step={1}
        min={0}
        max={60}
        enabled={rules.minMeanMapqEnabled}
        onToggle={v => onPatch({ minMeanMapqEnabled: v })}
        onValue={v => onPatch({ minMeanMapq: v })}
      />
      <label className="inline-flex cursor-pointer items-center gap-1.5 pl-1">
        <input type="checkbox" checked={rules.excludeGermlinePon} onChange={e => onPatch({ excludeGermlinePon: e.target.checked })} />
        <span>{t('somaticFilter.excludeGermlinePon')}</span>
      </label>
      <label className="inline-flex cursor-pointer items-center gap-1.5 pl-1">
        <input type="checkbox" checked={rules.excludeShortAmbiguous} onChange={e => onPatch({ excludeShortAmbiguous: e.target.checked })} />
        <span>{t('somaticFilter.excludeShortAmbiguous')}</span>
      </label>
      <label className="inline-flex cursor-pointer items-center gap-1.5 pl-1">
        <input type="checkbox" checked={rules.exemptMarked} onChange={e => onPatch({ exemptMarked: e.target.checked })} />
        <span>{t('somaticFilter.exemptMarked')}</span>
      </label>
    </div>
  );
}
