# ZhiJi

[English](./README.md) | **中文**

开源的**体细胞（肿瘤）**生物信息分析与变异解读全栈平台。`ZhiJi` 已对齐 `YiJian` 的统一单仓库、单镜像、单端口架构，但在产品标识、数据库、卷、镜像、JWT issuer 与默认端口上与胚系项目 `YiJian` 完全隔离。

采用 [Apache License 2.0](./LICENSE)。

## 仓库目录结构

- `web/` — Next.js 16 体细胞肿瘤前端（完整保留现有 `Oncology*`、`Chemotherapy*`、`QCResultTab`、DuckDB-WASM/IGV 等业务页面与组件）
- `server/` — Go 体细胞后端（`cmd/zhiji-server`），基于领域无关的 [Octopus](https://github.com/SchemaBio/Octopus) Go 核心框架通过 `internal/somatic` 插件装配（`SCHEMABIO_PRODUCT=somatic`）
- `deploy/` — 单镜像、单端口自部署 Docker Compose 配置（`schemabio-zhiji`，库名 `zhiji`，卷 `zhiji-postgres18-data`）

## 与 YiJian（胚系）的明确隔离

| 配置项 | ZhiJi（体细胞） | YiJian（胚系） |
| --- | --- | --- |
| 产品标识 (`SCHEMABIO_PRODUCT`) | `somatic` | `germline` |
| Go 服务二进制 | `zhiji-server` | `yijian-server` |
| 数据库名 / 用户 | `zhiji` | `octopus` |
| Compose 项目 / 卷 | `schemabio-zhiji` / `zhiji-postgres18-data` | `schemabio-yijian` / `postgres18-data` |
| 统一镜像与端口 | `schemabio/zhiji` / `:3002` | `schemabio/yijian` / `:3000` |
| 本地 Go 开发端口 | `:8082` | `:8080` |
| PostgreSQL / Sepiida 宿主机端口 | `:54322` / `:9092` | `:54320` / `:9090` |
| SaaS 网关 (`Cuttlefish`) 代理前缀 | `/api/v1/zhiji/*` | `/api/v1/octopus/*` |
| JWT issuer / 语言 Cookie | `zhiji` / `zhiji-locale` | `octopus` / `yijian-locale` |
| 默认工作流目录 | `schema-somatic` | `schema-germline` |

## 配置与运行模式

- `ZHIJI_BACKEND`：`octopus`（默认，自部署单镜像直连 `zhiji-server`）或 `cuttlefish`（SaaS 网关模式，核心 API 前缀 `/v1/zhiji`）
- `ZHIJI_RUN_MODE`：`all`（默认，Go 监听 `:3002` 直出 `/api/*` 与 `/health`，其余流量反代至容器内回环 `127.0.0.1:3001` 的 Next.js）、`web` 或 `server`（默认 `:8082`）
- `ZHIJI_API_URL`：容器内默认 `/api`，本地开发使用 `NEXT_PUBLIC_API_URL=http://localhost:8082/api`
- `ZHIJI_DEFAULT_LOCALE`：`zh-CN` | `zh-Hant` | `en` | `es-419`

## 本地开发

```sh
# 1. 启动体细胞 Go 后端（server/）
cd server
go test -count=1 ./...
go run ./cmd/zhiji-server   # 默认监听 :8082

# 2. 启动 Next.js 前端（web/）
cd web
cp .env.example .env.local
pnpm install
pnpm dev                    # 默认监听 :3002
```

## 结果解读与自部署

- 已导入的任务支持 Parquet 查询、体细胞筛选预设、逐行复核、历史关注记录和解读锁定。完成解读后，必须先重新开放才能修改任务、变异或重新导入。查看结果、下载和保存筛选条件仍可用。
- 历史检出按当前执行批次汇总曾经关注过的记录，支持 SNV/InDel、基因 CNV、融合、热点、染色体 CNV 及胚系页签。缺少完整定位信息时单独显示。历史检出不代表全部样本的检出率。
- 在容器内设置 `IGV_HG19_FASTA_PATH` 或 `IGV_HG38_FASTA_PATH`，并确保同目录有对应的 `.fai` 文件。参考文件及导入时记录的轨道文件需在服务进程中可读。浏览器可以回看当前结果版本下已保存的位点截图。
- 自部署的 `ARCHIVE_DIR` 应持久化并限制访问权限。`igv-snapshots` 保存截图，`result-packages` 缓存 ZIP。BAM 及其索引单独下载。当前未自动清理这些缓存，部署时应纳入数据留存管理。
- `preview` 只监听本机，默认允许前端来源 `http://localhost:3002`。可用 `--cors-origin` 指定其他开发地址。预览的关注记录、锁定和筛选预设随进程结束清空，截图与 ZIP 保留在 `--data-dir` 下。
- 任务页面支持读取数据库状态、Sepiida 运行信息和日志。自部署服务可在测序文件到齐后自动执行任务并导入结果。已完成流程的结果可用 `zhiji-server import-somatic` 导入。

## 自部署流程中心

- **流程列表**（`/pipeline`）显示内置流程的 WDL 和资源检查结果。有流程管理权限的用户可基于可用流程建立实例内共享的命名预设，或编辑、停用和删除预设。预设沿用基础流程的执行配置。单个和批量任务均可使用预设 ID，提交时保存预设快照，重试时仍使用原基础流程。
- **基因列表**（`/pipeline/gene-list`）按登录账号隔离，保存到 PostgreSQL。输入支持换行、空格、中英文逗号和分号，保存时统一转为大写并去重。编辑遇到版本冲突时，重新加载列表后再修改。
- **基线管理**（`/pipeline/baseline`）只读检查参考目录中的 CNVkit 文件。分目录部署时，hg19 检查 `hg19/schema_bundle/hg19_reference.cnvkit.cnn` 和同目录下的 `Gencode.GRCh37.cnvkit.target.bed`，hg38 对应 `hg38` 和 `GRCh38`。平铺部署时检查参考目录下的 `schema_bundle/`。悬停在“资源缺失”上可查看文件名。文件可读不代表已校正或被任务使用，自部署版暂不提供基线校正任务。

## 自部署任务与数据

1. 在 `deploy/.env` 设置 `WORKFLOW_HOST_DIR` 和 `WORKFLOW_REFERENCE_DIR`。单样本流程使用 `main_tumor_only.wdl`，配对流程使用 `main_pair.wdl`。服务会检查执行器配置、运行参数、FASTA 和索引、`vep/` 与 `schema_bundle/`。资源不全的流程无法提交。RNA 融合仍在规划中，VCF 注释需要对应的 WDL。
2. 在数据中心上传 FASTQ 文件，或先创建任务等待文件到齐。仅当同一样本编号下有唯一、校验通过的 R1 与 R2 时自动配对。多组文件需在样本页指定配对。任务提交后绑定的文件在重试时保持不变。批量创建请使用任务页下载的 XLSX 模板，每次最多 100 行、2 MiB。任一行预检失败时整批跳过。运行时长按文件大小粗估，缺少数据时每个样本暂按 60 分钟计算。
3. 可选设置 `DATA_SCAN_LOCAL_DIR` 为专用的主机收件目录。Compose 以只读方式挂载到 `/mnt/zhiji-inbox`。导入时填写容器内路径，服务会校验并复制到上传目录。留空时关闭本地路径导入。不要把密钥、数据库或其他用户数据放入收件目录。
4. `ZHIJI_RUNTIME_PROFILE` 默认为 `16C`，也可使用 `local` 或 `32C`，对应 `conf/runtime.<配置>.json`。`ZHIJI_MAX_CONCURRENT` 在 Compose 中默认为 1，可设为 1 到 128。仅新建的自部署任务交由调度器执行。每次重跑使用独立输出目录。若工作流成功但入库失败，可修复结果后单独重试导入，成功后进入待解读状态。
5. 工作流执行需要 MiniWDL、容器运行环境和相应的参考资源。部署时确保宿主机与容器内工作流、数据和参考目录的绝对路径一致，并符合执行器配置中的读写范围。Slurm 或 LSF 需另行提供相应的执行器程序和集群配置。

可将 `ZHIJI_TEST_POSTGRES_DSN` 指向独立测试库，再执行 `go test -count=1 ./internal/somatic -run TestPostgresWorkbench` 验证数据库接口。测试会创建独立的临时 schema，模拟执行器进程并检查上传、任务状态和导入，结束后清理临时 schema。

## 报告、公开 Demo 与数据留存

登录页和 Dashboard 均可进入 [只读 Demo](web/src/app/demo/DemoBrowser.tsx)。直接访问 `/demo` 或 `/demo?lang=en` 即可使用。浏览器校验三个合成 Parquet 文件的 SHA-256 后，使用同源 DuckDB WASM 完成搜索、染色体筛选、排序与分页。公开资源位于 `web/public/demo/somatic-v1/`，任何人都能下载，禁止放入真实样本或业务文件。部署时请使用 HTTPS，开发环境可用 localhost。

自部署版在任务的文件页提供报告预览与归档。先选择关注位点，再用内置 `ZhiJi · Somatic XLSX` 导出样本概览、关注位点和 QC，也可上传最多 12 MiB 的 PDF 或 XLSX。生成和上传会创建草稿，内容保存在 PostgreSQL 中，备份时请计入这部分空间。提交审核后需先完成解读，再由另一位有解读权限的用户审核。发布前系统重新核对当前执行批次和解读快照。上传文件的内容需人工核对，系统只检查格式、大小与关联快照。

外部渲染默认关闭。如需使用，在 `ZHIJI_REPORT_ENDPOINTS` 配置经授权的完整 HTTPS 地址，多个地址用逗号分隔。然后在报告服务设置中创建个人模板。服务须支持 `report-snapshot-v2`，按 `Idempotency-Key` 去重并返回 PDF 或 XLSX。调用时会向该地址发送样本编号、肿瘤类型、质控指标、关注位点及人工解读。密钥加密依赖部署的 JWT 密钥，轮换后需要重新填写报告服务密钥。

### 自部署留存策略

| 配置 | 默认值 | 作用 |
| --- | --- | --- |
| `DATA_RETENTION_DAYS` | `0` | 新上传和本地导入副本从完成时起保留的天数。0 表示不设截止日期。 |
| `BAM_RETENTION_DAYS` | `0` | 可选 0 或 7。选择 7 后，以结果导入时间为准，缺失时使用任务结束时间。到期后下载和 IGV 均隐藏 BAM 及索引，包括已有任务。 |
| `ZHIJI_LOCAL_UPLOAD_CLEANUP_ENABLED` | `false` | 清理已到期且没有任务或样本引用的托管副本。保留扫描目录、导入源文件和仍被引用的文件。 |
| `ZHIJI_LOCAL_BAM_CLEANUP_ENABLED` | `false` | 仅在 7 天策略下，清理本机调度、成功入库且属于当前执行目录的已登记 BAM 与对应索引。 |
| `RETENTION_BACKUP_POLICY_VERIFIED` | `false` | 核对备份和恢复策略后才可设为 true 并启用上述清理开关。 |

到期拦截与物理删除相互独立。开启清理后，服务启动时立即执行一次，之后每小时执行。两个清理开关只适用于本地存储。启用前请核对现有任务的导入日期和数据目录。Dashboard 显示可用文件数量、总大小、7 天内即将到期的文件及待审核报告数量。

SaaS 版继续通过 Cuttlefish 获取 `somatic-v1` 生效费率、账单和受保护下载链接。登录页支持首次激活和重发激活码，邮件链接可使用 `/login?email=…&code=…`。不要将包含激活码的请求参数写入代理日志。

## Docker

```sh
docker build -t schemabio/zhiji:latest .
# 联调未发布的本地 Octopus 分支时：
docker build --build-context octopus=../Octopus -t schemabio/zhiji:latest .

docker run -p 3002:3002 \
  -e ZHIJI_RUN_MODE=all \
  -e DB_DSN="..." \
  -e JWT_SECRET="..." \
  schemabio/zhiji:latest
```

## 验证

```sh
cd server && go vet ./... && go test -count=1 ./...
cd web && pnpm typecheck && pnpm test && pnpm build
bash deploy/tests/deploy_test.sh
```
