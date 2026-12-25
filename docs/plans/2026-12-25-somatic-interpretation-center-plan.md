# ZhiJi 肿瘤解读中心适配 `schema-somatic` 与平台侧过滤引擎开发方案

- **日期**：2026-12-25
- **适用仓库**：`ZhiJi`（主开发）、`Octopus`（如需扩展 `resultengine` 操作符）、`schema-somatic`（Phase 0 极小补齐）
- **核心原则**：**未过滤/软标记全量入库，过滤规则下沉至 ZhiJi 平台实时执行、可调参、可追溯。**

---

## 1. 背景与架构原则

### 1.1 职责边界重构

| 层次 | 负责内容 | 不再/不建议负责的内容 |
| --- | --- | --- |
| **分析流程 (`schema-somatic`)** | 原始变异检出、基础注释（VEP / Gencode / IGH / ClinPGx）、保留全部原始指标与软过滤参考标签（不丢弃记录） | 面向解读人员的硬过滤裁切（避免漏检后必须重跑流程） |
| **数据入库 (`ZhiJi/server`)** | 读取 WDL `summary.json`，将未过滤/软标记产物标准化为不可变 Parquet 数据集与上下文元数据 | 在入库阶段硬删除非 `PASS` 记录 |
| **解读与过滤 (`ZhiJi/web` + `Octopus/resultengine`)** | 统一体细胞过滤引擎（内置临床默认预设 + 宽松/未过滤一键切换 + 自定义阈值调参 + 个人/机构预设保存 + 过滤原因可解释） | 仅靠单列下拉等值筛选或写死过滤结果 |

### 1.2 端到端数据流

```mermaid
flowchart LR
    A["schema-somatic<br/>Pair / TumorOnly<br/>summary.json"] --> B["ZhiJi Result Importer<br/>(未过滤全量转 Parquet)"]
    B --> C1["snv-indel.parquet<br/>(全量 140K+ 条 + 软标签 + 原始指标)"]
    B --> C2["cnv-gene / cnv-exon / cnv-chrom.parquet<br/>(全量覆盖基因/外显子/片段指标)"]
    B --> C3["fusion.parquet<br/>(全量 Loligo + VEP + IGH 71列)"]
    B --> C4["qc / biomarkers / chemotherapy JSON<br/>(QC + 指纹 + 一致性 + 污染 + MSI + 化疗)"]

    C1 --> D["浏览器 DuckDB-Wasm /<br/>Octopus resultengine"]
    C2 --> D
    C3 --> D
    C4 --> E["Overview / QC / Biomarkers /<br/>Chemotherapy 视图"]

    D --> F["ZhiJi 统一体细胞过滤引擎<br/>(默认严格 / 宽松复核 / 全部未过滤 / 自定义预设)"]
    F --> G["解读工作台<br/>(关注 / 置顶 / 分级 / IGV / 报告导出)"]
```

---

## 2. 现状盘点与核心差距

基于对 `ZhiJi`、`Octopus`、`schema-somatic` 代码的核查，当前存在以下 6 类关键差距：

1. **后端结果入库与查询路由尚未落地**
   - `ZhiJi/server/internal/somatic/plugin.go` 目前仅注册了 auth/users/templates/pipelines/projects/samples/tasks CRUD，尚未挂载 `/api/v1/tasks/:id/results/context`、`/results/parquet/*`、`/results/oncology/:tab`、`/results/tables/:table/views`、`/results/rows/:table/:rowId`、`/results/igv*`（可参考同构仓库 `YiJian/server/internal/handler/result_*.go` 与 `service/importer*.go` 模式，复用 `Octopus/pkg/resultengine`）。
2. **工作流目录与 `schema-somatic` 不一致**
   - `ZhiJi/server/internal/workflow/catalog.go` 仍指向 `pair.wdl` / `single.wdl` / `SingleCancer`、`Status: inactive`、`Planned: true`，输入参数名为 `msi_sites`（实为 `msi_list`），且 DNA 流程 `Capabilities` 缺少 `fusion`（DNA SV/融合）与 `cnv-exon`。
3. **前端 `OncologyResultView` 过滤能力严重不足**
   - `web/src/app/(main)/tasks/[uuid]/components/OncologyResultView.tsx` 当前全量拉取 JSON 数组并在内存中做**单列下拉等值筛选**（`filter: { key, value } | null`）和整行文本搜索，**无法承载未过滤全量数据**，也不支持数值阈值、多条件组合、预设视图或「未过滤 / 过滤后」切换。
4. **`SNVIndelTab` 偏向遗传病，缺少体细胞指标与过滤预设**
   - `web/src/app/(main)/tasks/[uuid]/components/SNVIndelTab.tsx` 默认展示 `ACMG`、家系三联体列，缺少体细胞核心列（`FILTER` 标签、`Tumor_AF/AD/DP`、`Normal_AF/AD/DP`、`TLOD`、`NLOD`、`NALOD`、`POPAF`、`Hotspot`、`Consequence`/`Impact`）及多等位基因主 ALT 拆分；`parquet-browser-sql.ts` 也需要补充体细胞数值列类型识别与预设过滤下推。
5. **CNV 与 SV/Fusion 字段模型未对齐 `schema-somatic` 新产物**
   - `oncology-results.ts` 中 `cnv-gene` 缺少 `exonRange`、`affectedExons`、`totalExons`、`zScore`、`deltaVsGeneLog2`、`meanDepth` 及 `HOM_DEL`/`HET_DEL`/`GAIN`/`AMP` 细分。
   - `fusion` 偏向 RNA 融合（`gene5`/`gene3`/`splitReads`/`spanningPairs`），缺少 DNA SV 关键列：`svClass`（`FUSION`/`IGH_HIJACK`/`SV`）、`eventType`（`Translocation`/`Inversion`/`Deletion`/`Duplication`）、`filter`（软标签）、`isReciprocal`、`isIghRearrangement`、`ighRegion`、`af`、`uniqFrag`、`dp`、`meanMapq`、`spanBp`。
6. **`schema-somatic` CNV 端需补充全量未过滤基因/外显子表**
   - `SubSNV`（`snv_annotated` VCF）与 `SubSV`（`sv_report` TSV）**已实现 100% 软过滤、不丢弃任何记录**；但 `SubCNV` 的 `CallGeneExonCnv` 目前只输出过阈值的异常基因/外显子，需要极小改动以支持同时输出全量指标（或由 ZhiJi 导入器直接从 `.cnvkit.cnr` + `.call.cns` 生成全量基因/外显子/片段 Parquet）。

---

## 3. 产物契约与全量 Parquet 数据模型

### 3.1 `schema-somatic` `summary.json` 产物映射总表

| `summary.json` 字段 | 模式 | ZhiJi 目标表 / 模块 | 是否未过滤全量 |
| --- | --- | --- | --- |
| `snv_annotated` | Pair / TumorOnly | `snv-indel.parquet` (+ `hotspot` / `germline` 视图) | **是**（140K+ 条全部保留，含 `FILTER` 软标签） |
| `sv_report` | Pair / TumorOnly | `fusion.parquet` | **是**（Loligo + VEP + IGH 全部保留，含 `filter` 软标签） |
| `cnv_raw` (`.cnvkit.cnr`) | Pair / TumorOnly | 用于生成/回溯全量基因、外显子指标与 IGV/CNV 绘图 | **是** |
| `cnv_segment_calls` (`.call.cns`) | Pair / TumorOnly | `cnv-chrom.parquet`（全量 CBS 片段） | **是**（需在 `summary.json` 暴露） |
| `cnv_gene_all` / `cnv_exon_all` | Pair / TumorOnly | `cnv-gene.parquet`、`cnv-exon.parquet` | **是**（Phase 0 新增 `--emit-all` 产出） |
| `chemotherapy_report` | Pair / TumorOnly | `chemotherapy` 模块 | **是**（全量位点分型） |
| `msi_report` | Pair / TumorOnly | `biomarkers`（`MSI` 行与顶部卡片） | 单值汇总 |
| `pair_concordance` | Pair | `context.qcPairConcordance`（Overview 质控卡） | 单值汇总 |
| `contamination_report` | Pair / TumorOnly | `context.qc[].contaminationStatus` + 污染明细 | 单值汇总 |
| `tumor_qc` / `normal_qc` | Pair / TumorOnly | `context.qc[]`（成员测序 QC 表 + 性别核验） | 成员汇总 |
| `tumor_fingerprint` / `normal_fingerprint` | Pair / TumorOnly | `context.qc[]` 指纹摘要（24 SNP hash） | 成员汇总 |
| *(预留 `SubOther2`)* `arm_cnv` / `loh` / `hrd_json` / `hla_json` / `lymphgen_json` | 可选 | `cnv-chrom`（臂水平与 LOH）、`biomarkers`（HRD/DLBCL/HLA 卡片） | 预留扩展 |

### 3.2 各核心 Parquet 表 Schema 规范

#### (1) `snv-indel.parquet`（未过滤全量 + 多等位拆分）
- **入库规则**：
  - 将 `snv_annotated` VCF 中多等位基因位点按 ALT 拆分为独立行（或标记 `is_primary_alt`），每行准确提取对应 ALT 索引的 `Tumor_Alt_AD`、`Tumor_AF`、`Normal_Alt_AD`、`Normal_AF`、`TLOD`、`NLOD`、`NALOD`，并严格按 VEP `Allele` 匹配对应的优选 RefSeq（`NM_*`）`CSQ` 注释，彻底避免多等位注释错配。
  - **禁止在入库时丢弃非 `PASS` 行**。
- **核心列**：
  - 坐标与分型：`id`, `Chromosome`, `Position`, `Ref`, `Alt`, `Type` (`SNV`/`INS`/`DEL`/`DELINS`), `is_multiallelic`, `is_primary_alt`
  - 软过滤与原始质量指标：`Filter`（原始分号分隔标签，如 `PASS` / `germline;normal_artifact`）, `TLOD`, `NLOD`, `NALOD`, `POPAF`, `ECNTH`, `PON` (bool), `STR` (bool), `RU`, `RPA`, `is_hotspot` (bool)
  - 样本计数：`Tumor_AF`, `Tumor_Alt_AD`, `Tumor_Ref_AD`, `Tumor_DP`, `Tumor_F1R2_Alt`, `Tumor_F2R1_Alt`, `Normal_AF`, `Normal_Alt_AD`, `Normal_Ref_AD`, `Normal_DP`, `Normal_Artifact_Ratio` (`Normal_AF / Tumor_AF`), `Strand_Bias_P`
  - 临床与功能注释：`Gene`, `Transcript`, `Exon`, `Intron`, `HGVS_c`, `HGVS_p`, `Consequence`, `Impact` (`HIGH`/`MODERATE`/`LOW`/`MODIFIER`), `Cytoband`, `ClinVar_Sig`, `ClinVar_RevStat`, `ClinVar_DN`, `GnomAD_AF`, `GnomAD_AF_EAS`, `AlphaMissense_AM`, `AlphaMissense_AMC`, `Existing_Variation`, `Domains`

#### (2) `cnv-gene.parquet` 与 `cnv-exon.parquet`（全量基因与外显子候选表）
- **入库规则**：
  - `cnv-gene.parquet`：包含面板覆盖的全部基因（含 `NEUTRAL`、低纯度边缘值、单外显子基因），不预裁剪。
  - `cnv-exon.parquet`：包含全部候选异常外显子游程（宽松种子如 `CN <= 1.50` 或 `CN >= 2.50` 即产出候选）及高置信度基因全区段，保留原始统计量供 ZhiJi 动态重判分类。
- **核心列**：
  - `id`, `Chromosome`, `Start`, `End`, `Gene`, `Transcript`, `Cytoband`, `Is_Primary_Chrom` (bool), `Sample_Sex`
  - `Raw_Call` (`HOM_DEL`/`HET_DEL`/`GAIN`/`AMP`/`NEUTRAL`), `Scope` (`FULL_GENE`/`PARTIAL_GENE`/`SUBGENIC_EXON`)
  - `Exon_Range`（如 `Exon1-3`、`Exon25-27`）, `Affected_Exons`, `Total_Exons`, `Affected_Fraction`
  - `Log2_Mean`, `Delta_Vs_Gene_Log2`, `CN_Exact`, `Expected_CN`, `Z_Score`, `Mean_Depth`, `Weight_Sum`, `Soft_Filter`

#### (3) `cnv-chrom.parquet`（全量片段级 + 预留臂级/LOH）
- **来源**：`CNVKitCall` 的全量 `.call.cns`（未过滤 80 条左右片段）+ 可选 `SubOther2` 的 `arm_cnv.tsv` / `loh.tsv`。
- **核心列**：`id`, `Level` (`SEGMENT`/`ARM`/`LOH`), `Chromosome`, `Arm`, `Start`, `End`, `Length`, `Fraction`, `Is_Primary_Chrom`, `Is_Antitarget`, `Log2_Ratio`, `CN_Exact`, `Expected_CN`, `Copies`, `Minor_Copies`, `Probes`, `Depth`, `Weight`, `LOH_State`, `Event`, `Soft_Filter`。

#### (4) `fusion.parquet`（DNA SV / 融合全量表）
- **来源**：`FormatSvReport` 输出的完整 `*.sv.anno.tsv`（保留全部 1,180+ 条事件）。
- **核心列**：
  - 标识与软标签：`id` (`event_id`), `SV_Class` (`FUSION`/`IGH_HIJACK`/`SV`), `Event_Type` (`Translocation`/`Inversion`/`Deletion`/`Duplication`), `Filter`（软标签）, `Fusion_Name`
  - 生物学属性：`Orientation_Status`, `Reading_Frame` (`IN_FRAME`/`OUT_OF_FRAME`/空), `Frame_Detail`, `Is_Reciprocal`, `Reciprocal_Event_Id`, `Is_IGH_Rearrangement`, `IGH_Mechanism`, `IGH_Region`, `Span_BP`
  - 支持度指标：`AF`, `Uniq_Frag`, `DP`, `SR`, `PE`, `SC`, `Dup_Frag`, `Ambig_Frag`, `Mean_MAPQ`, `Depth_A`, `Depth_B`, `Imprecise`, `Methods`, `Tech_Flags`
  - 双侧断点：`Chrom_A`, `Pos_A`, `Cytoband_A`, `Gene_A`, `Transcript_A`, `Exon_A`, `Intron_A`, `Consequence_A`, `Role_A` (`5p`/`3p`), `Chrom_B`, `Pos_B`, `Cytoband_B`, `Gene_B`, `Transcript_B`, `Exon_B`, `Intron_B`, `Consequence_B`, `Role_B`

---

## 4. ZhiJi 统一体细胞过滤引擎设计

### 4.1 架构与核心特性

1. **同一份声明式规则（`SomaticFilterProfile`）驱动前后端**：
   - 前端：在 `web/src/lib/somatic-filters/` 将规则编译为 DuckDB-Wasm SQL `WHERE` 子句（扩展 `parquet-browser-sql.ts`），对 14 万行 SNV 可在 **<50ms** 内完成过滤与计数。
   - 后端：同步在 `ZhiJi/server/internal/somatic/profile.go` 扩展 `AllowedTables`（补充 `cnv-exon`）与 `ExtraNumericFields`（补充 `tlod`, `nlod`, `nalod`, `popaf`, `ecnth`, `z_score`, `delta_vs_gene_log2`, `cn_exact`, `affected_exons`, `total_exons`, `mean_depth`, `probes`, `af`, `uniq_frag`, `dp`, `sr`, `pe`, `sc`, `mean_mapq`, `span_bp`），并在导出与服务端查询中保持一致语义。
2. **三档内置系统预设 + 任意微调 + 个人/机构预设持久化**：
   - **默认严格（Recommended）**：打开解读页时自动启用，与已在 `202411` 质评中验证 **0 假阳性、100% 灵敏度** 的基线规则 1:1 对齐。
   - **宽松复核（Sensitive）**：放宽 VAF / TLOD / CN / 支持 reads 阈值，便于排查低纯度、亚克隆或灰区事件。
   - **全部未过滤（Raw / Show All）**：一键关闭全部默认过滤规则，展示完整底层数据集与每条记录未通过的过滤原因。
   - **预设持久化**：直接复用现有的 `/v1/tasks/:id/results/tables/:table/views` 机制，支持用户把自定义阈值存为个人/机构视图。
3. **过滤可解释性与白名单豁免**：
   - 工具栏实时展示：`当前显示 29 / 未过滤共 140,052 条（已过滤 140,023 条）`。
   - 规则支持两种执行模式：
     - **快速标签模式**：直接筛选软标签（如 `Filter = 'PASS'`），零配置、与流程标签严格一致；
     - **动态重算模式（默认开启自定义阈值面板）**：直接基于原始指标列（`TLOD`, `Tumor_AF`, `Normal_Artifact_Ratio`, `CN_Exact`, `Z_Score`, `Uniq_Frag` 等）动态组合 SQL 谓词，拖动或修改任意阈值即可实时看到过滤后结果变化。
   - **豁免开关**：支持「Hotspot 位点强制保留」「已关注（focused）/ 已置顶（pinned）位点强制保留」。

### 4.2 各变异类型默认过滤规则表（对齐已验证基线）

#### A. SNV / InDel（Pair 与 Tumor-Only 自动区分默认预设）

| 规则项 | 默认开关 | Pair 模式默认值 | Tumor-Only 模式默认值 | 作用列 / 表达式 |
| --- | :---: | --- | --- | --- |
| 软标签快速模式 | 可选 | `Filter = 'PASS'` | `Filter = 'PASS'` | `Filter` |
| 肿瘤置信度 | 开 | `TLOD >= 6.3` | `TLOD >= 6.3` | `TLOD` |
| 最低肿瘤 VAF | 开 | `Tumor_AF >= 0.01` (1%) | `Tumor_AF >= 0.01` (1%) | `Tumor_AF` |
| 最低肿瘤深度 / ALT 支持 | 开 | `Tumor_DP >= 20`, `Tumor_Alt_AD >= 3` | `Tumor_DP >= 20`, `Tumor_Alt_AD >= 3` | `Tumor_DP`, `Tumor_Alt_AD` |
| 胚系过滤（Pair） | 开 | `NLOD >= 2.2`（`NLOD < 2.2` 且 `POPAF < 2.0` 过滤） | 关闭（改用人群频率） | `NLOD`, `POPAF` |
| 人群频率过滤 | 开 | `GnomAD_AF <= 0.01`（若 `NLOD < 2.2`） | `GnomAD_AF <= 0.01` 且 `POPAF >= 2.0` | `GnomAD_AF`, `POPAF` |
| 对照假象保护（Pair） | 开 | `NALOD <= 2.3` 且 (`Normal_Alt_AD < 2` 或 `Normal_Artifact_Ratio < 0.20`) | 不适用 | `NALOD`, `Normal_Alt_AD`, `Normal_Artifact_Ratio` |
| PoN / 链偏倚 / 滑移 / 聚集 | 开 | 排除 `panel_of_normals`, `strand_bias`, `strict_strand`, `multiallelic`, `clustered_events`, `slippage` | 同左（无 PoN） | `Filter` 标签位或原始指标 |
| 功能区筛选（可选） | 默认关 | 可一键勾选 `Impact IN ('HIGH', 'MODERATE')` | 同左 | `Impact`, `Consequence` |
| Hotspot 豁免 | 开 | `is_hotspot = true` 豁免部分严格过滤并高亮 | 同左 | `is_hotspot` |

#### B. CNV（基因级 `cnv-gene` / 外显子级 `cnv-exon` / 片段级 `cnv-chrom`）

| 规则项 | 默认开关 | 默认阈值（二倍体，男性 X/Y 自动 0.5×） | 作用列 |
| --- | :---: | --- | --- |
| 仅保留主核染色体 | 开 | `Is_Primary_Chrom = true`（过滤 `GL*`/`KI*`/MT） | `Is_Primary_Chrom` |
| 排除 `Antitarget` | 开 | `Is_Antitarget = false` | `Is_Antitarget` |
| 拷贝数分级阈值 | 开 | `HOM_DEL <= 0.70`、`HET_DEL <= 1.35`、`GAIN >= 2.80`、`AMP >= 4.00` | `CN_Exact`, `Expected_CN` |
| 基因级显著性与覆盖 | 开 | `Affected_Exons >= 2`、`abs(Z_Score) >= 3.0`、(`Affected_Fraction >= 0.60` 或 `HOM_DEL`/`AMP`) | `Affected_Exons`, `Z_Score`, `Affected_Fraction` |
| 亚基因外显子级门控 | 开 | `k >= 3`: `abs(Z_Score) >= 3.5`；`k == 2`（亚基因 `SUBGENIC_EXON`）: `HET_DEL <= 1.20` 或 `GAIN >= 3.20` 或 `HOM_DEL`/`AMP`；`k == 1`: (`HOM_DEL <= 0.45` 或 `AMP >= 6.0`) 且 `abs(Z_Score) >= 5.0` | `Affected_Exons`, `Scope`, `CN_Exact`, `Z_Score` |
| 片段级门控 | 开 | `Probes >= 3` 且 (`CN_Exact >= 3.0` 或 `CN_Exact <= 1.2`) | `Probes`, `CN_Exact` |

#### C. SV / 融合（`fusion`）

| 规则项 | 默认开关 | 默认阈值 | 作用列 |
| --- | :---: | --- | --- |
| 软标签快速模式 | 开 | `Filter = 'PASS'` | `Filter` |
| 排除胚系/PoN | 开 | 不含 `germline` / `pon` 标签 | `Filter` |
| 最低唯一片段支持 | 开 | `Uniq_Frag >= 5`（或按 `SR`/`PE`/`SC` 微调） | `Uniq_Frag`, `SR`, `PE`, `SC` |
| 最低等位频率与深度 | 开 | `AF >= 0.01`, `DP >= 20`, `Mean_MAPQ >= 20` | `AF`, `DP`, `Mean_MAPQ` |
| 过滤短伪事件 | 开 | 不含 `short_event` / `ambiguous_mapping` | `Filter`, `Span_BP` |
| 快捷业务切片 | 可选 | 仅融合（`FUSION`/`IGH_HIJACK`）、仅在框（`IN_FRAME`）、仅互惠（`Is_Reciprocal = true`）、仅 IGH 重排 | `SV_Class`, `Reading_Frame`, `Is_Reciprocal`, `Is_IGH_Rearrangement` |

---

## 5. 分阶段实施计划（供新 Session 逐阶段落地）

### Phase 0：`schema-somatic` 极小补齐（预计 0.5 天）
- **改动文件**：
  - `schema-somatic/scripts/call_gene_exon_cnv.py`：增加 `--emit-all` 参数，额外写出未过滤全量 `*.cnv.gene.all.tsv`（全部覆盖基因，含 `NEUTRAL` 与软标签）与 `*.cnv.exon.all.tsv`（宽松候选外显子游程，含 `Z_Score`/`CN_Exact`/`Soft_Filter`），保持原有 `*.cnv.gene.tsv` / `*.cnv.exon.tsv` 完全向后兼容。
  - `schema-somatic/tasks/somatic.wdl`、`subworkflow/sub_cnv.wdl`、`main_pair.wdl`、`main_tumor_only.wdl`：在 `summary.json` 中补充暴露 `cnv_segment_calls` (`.call.cns`)、`cnv_gene_all`、`cnv_exon_all`。
- **验收**：`miniwdl check` 通过；在 `202411` 上验证 `cnv.gene.all.tsv` 包含全量覆盖基因（含 `CDKN2A`/`CDKN2B`/`EGFR` 等中性基因），默认过滤后精确还原 `RARB`/`SMC3`/`SMAD2`（3/3, 0 FP）。

### Phase 1：`ZhiJi/server` 工作流目录、结果入库与 API（预计 2–3 天）
- **改动/新增文件**：
  1. `ZhiJi/server/internal/workflow/catalog.go`：
     - 对齐 `main_pair.wdl`（`PairCancer`）与 `main_tumor_only.wdl`（`TumorOnlyCancer`）；启用 `Status: "active"`, `Planned: false`。
     - `Capabilities` 补全 `["snv-indel", "cnv-gene", "cnv-exon", "cnv-chrom", "fusion", "chemotherapy", "hotspot", "biomarkers", "germline", "qc"]`（TumorOnly 去除 `germline`）。
     - `InputFields` 对齐 `msi_list`、`msi_baseline`、`cnvkit_reference` 等真实 WDL 输入。
  2. `ZhiJi/server/internal/somatic/profile.go`：
     - `AllowedTables` 补充 `"cnv-exon": true`；
     - `ExtraNumericFields` 补充全部体细胞 SNV/CNV/SV 数值字段。
  3. `ZhiJi/server/internal/service/somatic_importer.go`（新增，参考 `YiJian/server/internal/service/importer*.go`）：
     - 解析 `summary.json` → 生成并校验以下 Parquet 与上下文元数据：
       - `snv_annotated` → `snv-indel.parquet`（全量软标记 + 多等位拆分 + VEP `Allele` 精确映射）
       - `sv_report` → `fusion.parquet`（全量 Loligo + VEP + IGH 71 列）
       - `cnv_gene_all` / `cnv_exon_all` / `cnv_segment_calls` → `cnv-gene.parquet` / `cnv-exon.parquet` / `cnv-chrom.parquet`
       - `tumor_qc` / `normal_qc` / `fingerprint` / `pair_concordance` / `contamination_report` → `ResultContext` JSON
       - `msi_report`（及预留 `SubOther2` `hrd_json` / `lymphgen_json` / `hla_json`）→ `biomarkers` JSON
       - `chemotherapy_report` → `chemotherapy` JSON（兼容 `mergeChemotherapyRows` 的 `gene`/`locus`/`genotype`/`phenotype`/`sampleSource`/`status` 字段）
  4. `ZhiJi/server/internal/handler/results.go` & `somatic/plugin.go`：
     - 挂载 `/api/v1/tasks/:id/results/context`、`/results/parquet/:table`（含本地/浏览器 Parquet 下载与元数据）、`/results/oncology/:tab`、`/results/tables/:table/views`、`/results/rows/:table/:rowId`（含 `/focus` 与 `/history`）、`/results/igv*`。
     - 提供 CLI 子命令 `zhiji-server import-somatic --task <uuid> --summary <path>`，便于本地测试数据一键导入。
- **验收**：Go 单元测试覆盖全部解析器（含多等位 SNV、高 GC CNV、IGH 融合、Pair/TumorOnly 两种模式）；用 `202411`/`2024NC` 实测数据成功导入并在 API 返回正确 `context` 与全量 Parquet。

### Phase 2：ZhiJi 统一体细胞过滤引擎（预计 1.5–2 天）
- **改动/新增文件**：
  1. `ZhiJi/web/src/lib/somatic-filters/types.ts`：定义 `SomaticFilterPreset`、`SomaticRuleSpec`、`SomaticFilterState`、`FilterEvaluationSummary`。
  2. `ZhiJi/web/src/lib/somatic-filters/presets.ts`：内置 SNV/InDel（Pair & TumorOnly）、CNV（Gene / Exon / Segment）、SV/Fusion 的三档系统预设（`strict_default`、`sensitive`、`raw_all`），数值严格对齐第 4.2 节。
  3. `ZhiJi/web/src/lib/somatic-filters/compiler.ts`：将体细胞规则编译为 `LocalFilter[]` 及复合 DuckDB SQL 条件（支持 `NOT CONTAINS` 排除特定软标签、组合条件如 `NLOD >= 2.2 OR POPAF >= 2.0`、以及 `Hotspot / Focused / Pinned` 豁免 `OR` 分支）。
  4. `ZhiJi/web/src/lib/parquet-browser-sql.ts`：
     - 扩充 `NUMERIC_FIELDS` 覆盖体细胞全部数值列（`TLOD`, `NLOD`, `NALOD`, `POPAF`, `ECNTH`, `Tumor_AF`, `Normal_AF`, `Normal_Artifact_Ratio`, `CN_Exact`, `Log2_Mean`, `Delta_Vs_Gene_Log2`, `Z_Score`, `Affected_Exons`, `Total_Exons`, `Mean_Depth`, `Probes`, `AF`, `Uniq_Frag`, `DP`, `SR`, `PE`, `SC`, `Mean_MAPQ`, `Span_BP`）；
     - 扩展 `LocalQuery` 支持结构化 `whereExpr` 白名单复合逻辑（如 `AND`/`OR` 组与软标签分号拆分匹配 `string_split(Filter, ';')`），严格保持 SQL 注入白名单校验；
     - 同时返回 `unfilteredTotal` 与 `filteredTotal` 供 UI 展示「显示 X / 共 Y 条」。
  5. `ZhiJi/web/src/app/(main)/tasks/[uuid]/components/SomaticFilterToolbar.tsx`（新增通用组件）：
     - 预设分段切换器（`默认严格` / `宽松复核` / `全部未过滤`）；
     - 可折叠「规则与阈值微调」抽屉（按当前 Tab 显示对应规则开关与数值输入）；
     - 实时计数徽章（`显示 X / 共 Y 条`）+ 「保存为个人预设」复用 `ParquetColumnFilterBar`。
- **验收**：Vitest 单元测试验证全部预设编译 SQL、多标签拆分匹配、Hotspot/关注豁免、边界数值，以及在 DuckDB-Wasm 中对 14 万行样本表查询耗时 <100ms。

### Phase 3：解读中心核心变异 Tab 改造（预计 2–3 天）
- **改动文件**：
  1. `ZhiJi/web/src/app/(main)/tasks/[uuid]/oncology-results.ts` & `page.tsx`：
     - 肿瘤任务 Tab 完整支持：`snv-indel`、`cnv-gene`、`cnv-exon`、`cnv-chrom`、`fusion`、`chemotherapy`、`biomarkers`、`hotspot`、`germline`。
     - `cnv-gene`、`cnv-exon`、`cnv-chrom`、`fusion` 全部接入浏览器 Parquet / DuckDB 查询通道（取代原先一次拉全量 JSON 的内存表格，兼容旧 JSON 返回回退）。
  2. `ZhiJi/web/src/app/(main)/tasks/[uuid]/components/SNVIndelTab.tsx` + `SNVSampleColumns.tsx` + `result-api.ts`：
     - 体细胞任务自动切换到体细胞列组：`Filter` 软标签徽章（`PASS` 绿标，非 `PASS` 灰标并悬停展示过滤原因）、`Tumor_AF / AD / DP`、`Normal_AF / AD / DP`（Pair 模式）、`TLOD`、`Consequence`、`Impact`、`ClinVar`、`gnomAD_AF`、`AlphaMissense`；隐藏不适用于体细胞的 `Father`/`Mother` 三联体列；
     - 集成 `SomaticFilterToolbar`，默认激活 `strict_default` 预设，支持一键切换「全部未过滤」。
  3. `ZhiJi/web/src/app/(main)/tasks/[uuid]/components/OncologyResultView.tsx` & `OncologyResultInspector.tsx`：
     - 升级为支持 `SomaticFilterToolbar` + 分页 Parquet 查询 + 多列过滤；
     - **`cnv-gene` / `cnv-exon`**：展示 `Gene`、`Transcript`、`Cytoband`、`Event`（`HOM_DEL` 深蓝 / `HET_DEL` 浅蓝 / `GAIN` 橙 / `AMP` 红 / `NEUTRAL` 灰）、`Scope`（`FULL_GENE` / `SUBGENIC_EXON`）、`Exon_Range`（如 `Exon25-27`）、`Affected / Total Exons`、`CN_Exact`、`Log2_Mean`、`Delta_Vs_Gene_Log2`、`Z_Score`、`Mean_Depth`；Inspector 增加基因内各外显子拷贝数分布条/表。
     - **`fusion` (DNA SV / RNA Fusion 统一视图)**：展示 `Fusion_Name` / `5′ → 3′`、`SV_Class`（`FUSION` / `IGH_HIJACK` / `SV`）、`Event_Type`（`Translocation` / `Inversion` / `Deletion` / `Duplication`）、`Filter`、`Reading_Frame`（`IN_FRAME` 高亮）、`Is_Reciprocal`（支持点击跳转到互惠配偶事件 `reciprocal_event_id`）、`AF`、`Uniq_Frag`、`DP`、`SR/PE/SC`、`Mean_MAPQ`、双侧断点与外显子/内含子位置，以及 `IGH` 增强子劫持专有徽章与详情区。
  4. `ZhiJi/web/src/i18n/`：补齐四语文案并通过 `pnpm run check-i18n`。

### Phase 4：总览、质控、Biomarkers 与化疗模块适配（预计 1 天）
- **改动文件**：
  1. `ResultOverview.tsx` & `QCResultTab.tsx`：
     - `OncologyQCCards` 完整展示：`tumor_qc` & `normal_qc`（深度、Q30、比对率、去重率、捕获效率、200x/500x/1000x 覆盖率）、性别核验、`pair_concordance`（一致率 + 位点数 + 状态）、`contamination_report`（估计污染率 + `PASS`/`WARNING`/`HIGH_CONTAMINATION`）、样本指纹 Hash（Tumor vs Normal 24-SNP 指纹一致性比对）。
     - 总览计数表同时呈现「过滤后（默认预设） / 未过滤总数」，避免未过滤入库导致总览显示 `140,052` 误导临床人员。
  2. `OncologyResultView.tsx`（`biomarkers` 视图）：
     - 顶部摘要卡片对接 `MSI`（`msi_report`：`MSI-H`/`MSS`、不稳定位点比例、可用位点数），并为 `SubOther2` 预留 `HRD`（`GIS = LOH + LST + TAI` 及 panel 置信度提示）、`DLBCL`（`LymphgenRS` 亚型）、`HLA`（`OptiTypeRs` HLA-A/B/C 分型）卡片位。
  3. `ChemotherapyResultView.tsx` & `chemotherapy-results.ts`：
     - 对齐 `schema-somatic` `chemotherapy_report` TSV（Pair 模式标注 `sampleSource=normal`，Tumor-Only 模式标注 `sampleSource=tumor (待胚系确认)`）。

### Phase 5：端到端回归与黄金基准验收（预计 1 天）
- **黄金测试数据集**：
  - Pair 实测：`E:\SchemaBio\somatic_test\out_pair\20261225_092155_PairCancer`（样本 `202411` vs `2024NC`，NCCL 2024 室间质评）
  - TumorOnly 实测：`E:\SchemaBio\somatic_test\out_tumor_only\20261224_145744_TumorOnlyCancer`
- **必过验收项**：
  1. **全量入库核验**：`snv-indel.parquet` 完整入库 140,052+ 条，`fusion.parquet` 完整入库 1,180 条，`cnv-gene.parquet` 覆盖全部目标基因（含 `CDKN2A` 3/3、`CDKN2B` 2/2、`EGFR` 28/28）。
  2. **默认严格预设精确复现质评真值**：
     - SNV + InDel：**29/29**（24 SNV + 5 InDel，0 FP，0 FN；`CEBPA` 为 `c.933_934insTTC`，`IKZF1` 为 `c.122C>T`）
     - CNV（Gene/Exon & Segment）：**3/3**（`RARB Exon4-7`、`SMC3 Exon8-25`、`SMAD2 Exon3-11`，0 FP）
     - SV / 融合：**4/4**（2 对互惠融合：`RUNX1--RUNX1T1` / `RUNX1T1--RUNX1`、`PAX5--JAK2` / `JAK2--PAX5`，0 FP）
  3. **平台动态调参验证**：
     - 切换「全部未过滤」后可即时分页浏览全部原始位点并查看每条 `Filter` 拒绝原因；
     - 在 UI 中调高 `Tumor_AF >= 0.15` 时，`BRCA2` (9.03%) 与 `SMAD3` (13.75%) 实时被筛除，调回 `0.01` 立即恢复；
     - 合成 `CDKN2A HOM_DEL` / `CDKN2B HET_DEL` / `EGFR Exon25-27 HET_DEL` 导入后，在 `cnv-gene` / `cnv-exon` 准确检出并可通过滑块调整 `CN_Exact` 阈值动态验证。
  4. **工程质量检查**：
     - 后端：`go test ./...`（`ZhiJi/server` 与 `Octopus`）全部通过；
     - 前端：`pnpm typecheck`、`pnpm test`、`pnpm run check-i18n` 全部通过。

---

## 6. 新 Session 启动指引

切换到新会话进行开发时，建议直接让助手按以下顺序阅读上下文并逐阶段推进：

1. **必读文档**：本方案 `ZhiJi/docs/plans/2026-12-25-somatic-interpretation-center-plan.md`
2. **核心参考代码**：
   - `ZhiJi/server/internal/somatic/{plugin.go,profile.go}`、`ZhiJi/server/internal/workflow/catalog.go`
   - `YiJian/server/internal/handler/result_handler.go`、`YiJian/server/internal/service/importer.go`（结果入库与 Parquet 服务的同构参考）
   - `ZhiJi/web/src/lib/parquet-browser-sql.ts`、`ZhiJi/web/src/app/(main)/tasks/[uuid]/{page.tsx,result-api.ts,oncology-results.ts}`
   - `ZhiJi/web/src/app/(main)/tasks/[uuid]/components/{SNVIndelTab.tsx,OncologyResultView.tsx,OncologyResultInspector.tsx,ParquetColumnFilterBar.tsx,ResultOverview.tsx,QCResultTab.tsx}`
   - `schema-somatic/{main_pair.wdl,main_tumor_only.wdl}`、`schema-somatic/scripts/{filter_somatic_vcf.py,call_gene_exon_cnv.py,format_sv_report.py}`
3. **建议执行节奏**：先完成 **Phase 0 + Phase 1** 并跑通本地 `202411` 导入与 API；再完成 **Phase 2 + Phase 3** 的过滤引擎与核心变异视图；最后完成 **Phase 4 + Phase 5** 并做全量回归验收。
