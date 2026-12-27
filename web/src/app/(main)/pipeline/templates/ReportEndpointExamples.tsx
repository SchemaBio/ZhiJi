'use client';

import { useText } from '@/i18n/useText';

const snapshotExample = `POST /reports/generate
Authorization: Bearer <service-key>
Idempotency-Key: <report-generation-uuid>
Content-Type: application/json

{
  "contract_version": "report-snapshot-v2",
  "request_id": "<report-generation-uuid>",
  "report_name": "Somatic",
  "task_uuid": "<task>",
  "report_snapshot_sha256": "<sha256>",
  "report_snapshot": {
    "contract": "report-snapshot-v2",
    "task_uuid": "<task>", "attempt_id": "<attempt>",
    "pipeline": "PairCancer", "template": "tumor_paired",
    "reference": "GRCh38", "tumor": "T01", "normal": "N01",
    "cancer_type": "", "sample_type": "",
    "datasets": [{"id":"<dataset>","table":"snv-indel","version":"<version>"}],
    "members": [{"role":"tumor","internalId":"T01"},{"role":"normal","internalId":"N01"}],
    "qc": [{"memberId":"T01","memberRole":"tumor","metrics":[{"key":"totalReads","value":500,"unit":"reads"}]}],
    "focused_variants": [{
      "table":"snv-indel", "row_id":"<stable-row>", "dataset_version":"<version>", "adjustment_version":2,
      "original": {"gene":"DEMO"},
      "interpretation": {"focused":true,"interpretation":""}
    }]
  }
}

HEAD /reports/generate → 2xx / 405
POST /reports/generate → 2xx · PDF / XLSX ≤ 12 MiB`;

const examples = [
  { language: 'HTTPS · report-snapshot-v2', code: snapshotExample },
  { language: 'Python', code: `def render(body, idempotency_key):
    assert body["contract_version"] == "report-snapshot-v2"
    snapshot = body["report_snapshot"]
    return render_once(idempotency_key, snapshot["focused_variants"], snapshot["qc"])` },
  { language: 'Go', code: `func render(body Request, key string) ([]byte, error) {
    if body.ContractVersion != "report-snapshot-v2" {
        return nil, errors.New("unsupported contract")
    }
    s := body.ReportSnapshot
    return renderOnce(key, s.FocusedVariants, s.QC)
}` },
  { language: 'JavaScript', code: `async function render(body, key) {
  if (body.contract_version !== 'report-snapshot-v2') throw Error('Unsupported contract');
  const { focused_variants, qc } = body.report_snapshot;
  return renderOnce(key, focused_variants, qc);
}` },
];

export function ReportEndpointExamples() {
  const t = useText();
  return (
    <details className="group rounded-md border border-border-default bg-canvas-default">
      <summary className="cursor-pointer select-none px-3 py-2 text-sm font-medium text-fg-default marker:text-fg-muted">
        {t("pipeline.viewPythonGoAndJavascriptExamples828970")}</summary>
      <div className="space-y-4 border-t border-border-default px-3 py-3">
        <p className="text-xs text-fg-muted">
          {t("pipeline.newServicesUseReportSnapshotVThe7b91bd")}</p>
        <p className="text-xs text-fg-muted">{t('reportCenter.contract')}</p>
        {examples.map((example) => (
          <section key={example.language} className="space-y-1.5">
            <h4 className="text-xs font-semibold text-fg-default">{example.language}</h4>
            <pre className="max-h-72 overflow-auto rounded-md bg-canvas-subtle p-3 text-xs leading-5 text-fg-default">
              <code>{example.code}</code>
            </pre>
          </section>
        ))}
      </div>
    </details>
  );
}
