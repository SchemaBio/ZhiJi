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

> 说明：当前 `server/` 是基于 `Octopus` 插件框架的干净体细胞开发骨架，已包含认证、用户管理、项目、肿瘤样本、任务（含 `schema-somatic` 目录校验并拒绝执行 `planned` 流程）、模板/流程查询与健康检查。结果导入、Parquet 引擎挂载、Sepiida 进度同步及体细胞 AI 解读引擎将在后续迭代中按体细胞业务需求逐项接入。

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
