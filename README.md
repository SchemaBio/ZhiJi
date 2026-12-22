# ZhiJi

**English** | [中文](./README.zh-CN.md)

Open-source **somatic oncology** bioinformatics analysis and variant interpretation platform. ZhiJi follows the unified SchemaBio monorepo architecture (matching `YiJian`), while staying completely isolated from `YiJian` (germline) in product key, database, container image, JWT issuer, and default ports.

Licensed under the [Apache License 2.0](./LICENSE).

## Repository Structure

- `web/` — Next.js 16 somatic oncology web frontend (preserving existing `Oncology*`, `Chemotherapy*`, `QCResultTab`, and DuckDB-WASM/IGV views)
- `server/` — Go somatic backend (`cmd/zhiji-server`), built on the domain-agnostic [Octopus](https://github.com/SchemaBio/Octopus) core framework via `internal/somatic` plugin (`SCHEMABIO_PRODUCT=somatic`)
- `deploy/` — Single-image, single-port self-hosted Docker Compose configuration (`schemabio-zhiji`, database `zhiji`, volume `zhiji-postgres18-data`)

## Clear Isolation from YiJian (Germline)

| Setting | ZhiJi (Somatic) | YiJian (Germline) |
| --- | --- | --- |
| Product (`SCHEMABIO_PRODUCT`) | `somatic` | `germline` |
| Backend binary | `zhiji-server` | `yijian-server` |
| Database / user | `zhiji` | `octopus` |
| Compose project / volume | `schemabio-zhiji` / `zhiji-postgres18-data` | `schemabio-yijian` / `postgres18-data` |
| Unified image & port | `schemabio/zhiji` on `:3002` | `schemabio/yijian` on `:3000` |
| Local Go dev port | `:8082` | `:8080` |
| PostgreSQL / Sepiida host ports | `:54322` / `:9092` | `:54320` / `:9090` |
| SaaS gateway (`Cuttlefish`) prefix | `/api/v1/zhiji/*` | `/api/v1/octopus/*` |
| JWT issuer & locale cookie | `zhiji` / `zhiji-locale` | `octopus` / `yijian-locale` |
| WDL workflow repository | `schema-somatic` | `schema-germline` |

## Runtime Configuration

- `ZHIJI_BACKEND`: `octopus` (default, self-hosted `zhiji-server`) or `cuttlefish` (SaaS gateway routing core routes through `/v1/zhiji`)
- `ZHIJI_RUN_MODE`: `all` (default, single-port unified mode on `:3002`), `web`, or `server` (`:8082`)
- `ZHIJI_API_URL`: `/api` (container) or `http://localhost:8082/api` (local dev via `NEXT_PUBLIC_API_URL`)
- `ZHIJI_DEFAULT_LOCALE`: `zh-CN` | `zh-Hant` | `en` | `es-419`

## Local Development

```sh
# 1. Go somatic backend (server/)
cd server
go test -count=1 ./...
go run ./cmd/zhiji-server   # listens on :8082

# 2. Next.js frontend (web/)
cd web
cp .env.example .env.local
pnpm install
pnpm dev                    # listens on :3002
```

## Docker

```sh
docker build -t schemabio/zhiji:latest .
# Or build against a local unreleased Octopus checkout:
docker build --build-context octopus=../Octopus -t schemabio/zhiji:latest .

docker run -p 3002:3002 \
  -e ZHIJI_RUN_MODE=all \
  -e DB_DSN="..." \
  -e JWT_SECRET="..." \
  schemabio/zhiji:latest
```

## Verification

```sh
cd server && go vet ./... && go test -count=1 ./...
cd web && pnpm typecheck && pnpm test && pnpm build
bash deploy/tests/deploy_test.sh
```
