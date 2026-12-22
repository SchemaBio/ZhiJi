# SchemaBio ZhiJi single-image self-hosted deployment

ZhiJi is the somatic oncology analysis platform, completely isolated from YiJian
(germline) in Compose project name, PostgreSQL database/volume, JWT issuer,
container user, and default ports.

In unified `all` mode, Go `zhiji-server` listens on `:3002`, serves `/api/*` and
`/health` directly, and reverse-proxies UI requests to Next.js bound privately
on `127.0.0.1:3001`.

## Defaults (isolated from YiJian)

| Setting | ZhiJi | YiJian |
| --- | --- | --- |
| Product key (`SCHEMABIO_PRODUCT`) | `somatic` | `germline` |
| Compose project | `schemabio-zhiji` | `schemabio-yijian` |
| PostgreSQL database / user | `zhiji` | `octopus` |
| PostgreSQL volume | `zhiji-postgres18-data` | `postgres18-data` |
| PostgreSQL host port | `54322` | `54320` |
| Sepiida host port | `9092` | `9090` |
| Unified web + API port | `3002` | `3000` |
| Standalone Go dev port | `8082` | `8080` |
| Workflows | `schema-somatic` | `schema-germline` |

## Build

```sh
# Using published SchemaBio/Octopus pinned in server/go.mod
docker build -t schemabio/zhiji:latest .

# Using a local unreleased SchemaBio/Octopus checkout
docker build --build-context octopus=../Octopus -t schemabio/zhiji:latest .
```

## Deploy

```sh
cd deploy
bash ./deploy.sh init
# Edit .env to point WORKFLOW_HOST_DIR to your schema-somatic checkout
bash ./deploy.sh check
bash ./deploy.sh install
bash ./deploy.sh credentials
```
