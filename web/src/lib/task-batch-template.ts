import { downloadImportWorkbook } from './import-workbook';

export async function downloadTaskBatchTemplate(): Promise<void> {
  const rows = [
    '样本ID,对照样本ID,流程ID,任务备注,BED文件ID,VCF文件ID,VCF样本名',
    'TUMOR-001,NORMAL-001,builtin-tumor-paired-hg19,,,,',
    'TUMOR-002,,builtin-tumor-single-hg38,,,,',
  ];
  await downloadImportWorkbook(rows.join('\n'), 'task-batch-import-template.xlsx', '批量任务');
}
