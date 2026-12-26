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
- 任务页面支持读取数据库状态、Sepiida 运行信息和日志。自部署服务尚未接通上传存储和任务自动调度。已完成流程的结果可用 `zhiji-server import-somatic` 导入。

可将 `ZHIJI_TEST_POSTGRES_DSN` 指向独立测试库，再执行 `go test -count=1 ./internal/somatic -run TestPostgresWorkbench` 验证数据库接口。测试在临时 schema 中运行，结束后回滚。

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
