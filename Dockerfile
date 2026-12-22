# syntax=docker/dockerfile:1.7

# Optional named build context for building against an unreleased local or
# branch checkout of SchemaBio/Octopus:
#   docker build --build-context octopus=../Octopus -t schemabio/zhiji:latest .
# When omitted, the build pulls the pinned github.com/SchemaBio/Octopus version in server/go.mod.
FROM scratch AS octopus

# ---- Stage 1: Build Next.js Frontend (web/) ----
FROM node:22-alpine3.22 AS web-builder

RUN corepack enable && corepack prepare pnpm@9.15.9 --activate

WORKDIR /src/web

ARG NEXT_PUBLIC_PASSWORD_HASH_ENABLED=false
ARG NEXT_PUBLIC_PRIVACY_CONSENT_REQUIRED=true
ARG NEXT_PUBLIC_ASSESSMENT_OPTIMIZED=false
ARG NEXT_PUBLIC_DEV_MOCK_AUTH=false
ENV NEXT_PUBLIC_PASSWORD_HASH_ENABLED=$NEXT_PUBLIC_PASSWORD_HASH_ENABLED
ENV NEXT_PUBLIC_PRIVACY_CONSENT_REQUIRED=$NEXT_PUBLIC_PRIVACY_CONSENT_REQUIRED
ENV NEXT_PUBLIC_ASSESSMENT_OPTIMIZED=$NEXT_PUBLIC_ASSESSMENT_OPTIMIZED
ENV NEXT_PUBLIC_DEV_MOCK_AUTH=$NEXT_PUBLIC_DEV_MOCK_AUTH
ENV NEXT_TELEMETRY_DISABLED=1

RUN if [ "$NEXT_PUBLIC_DEV_MOCK_AUTH" = "true" ]; then \
      echo "NEXT_PUBLIC_DEV_MOCK_AUTH=true is not allowed in ZhiJi images" >&2; \
      exit 1; \
    fi

COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
COPY web/patches ./patches

RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile

COPY web/ ./

RUN pnpm typecheck && pnpm build

# ---- Stage 2: Build Go Backend (server/ on Octopus core framework) ----
FROM golang:1.25-alpine3.22 AS server-builder

RUN --mount=type=bind,source=server/scripts/apk-install.sh,target=/tmp/apk-install.sh \
    sh /tmp/apk-install.sh ca-certificates git

WORKDIR /src/server

COPY --from=octopus / /octopus/
COPY server/go.mod server/go.sum* ./

ARG GOPROXY="https://proxy.golang.org|https://mirrors.tencent.com/go/|direct"
RUN --mount=type=cache,target=/go/pkg/mod \
    if [ -f /octopus/go.mod ]; then \
      go mod edit -replace github.com/SchemaBio/Octopus=/octopus && \
      go mod download; \
    else \
      go mod download; \
    fi

COPY server/cmd ./cmd
COPY server/internal ./internal

ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    MOD_FLAG="-mod=readonly"; \
    if [ -f /octopus/go.mod ]; then MOD_FLAG="-mod=mod"; fi; \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build ${MOD_FLAG} -trimpath -ldflags="-s -w -buildid=" -o /out/zhiji-server ./cmd/zhiji-server

# ---- Stage 3: Build Lean MiniWDL Venv ----
FROM alpine:3.22 AS miniwdl-builder

RUN --mount=type=bind,source=server/scripts/apk-install.sh,target=/tmp/apk-install.sh \
    sh /tmp/apk-install.sh python3 py3-pip binutils

ARG MINIWDL_VERSION=1.16.0
ARG PIP_INDEX_URL="https://pypi.org/simple"

RUN --mount=type=bind,source=server/scripts/apk-install.sh,target=/tmp/apk-install.sh \
    --mount=type=cache,target=/root/.cache/pip \
    python3 -m venv --without-pip /opt/miniwdl \
    && ( pip3 --python /opt/miniwdl/bin/python3 install \
           --no-compile --only-binary=:all: \
           --index-url "${PIP_INDEX_URL}" \
           "miniwdl==${MINIWDL_VERSION}" \
         || ( sh /tmp/apk-install.sh python3-dev build-base linux-headers \
              && pip3 --python /opt/miniwdl/bin/python3 install \
                   --no-compile \
                   --index-url "${PIP_INDEX_URL}" \
                   "miniwdl==${MINIWDL_VERSION}" ) ) \
    && find /opt/miniwdl -type f -name '*.so*' -exec strip --strip-unneeded {} + \
    && find /opt/miniwdl -type d -name '__pycache__' -exec rm -rf {} + \
    && rm -rf /opt/miniwdl/include

# ---- Stage 4: Unified Runtime (Alpine + Node 22 + Python 3 + MiniWDL + Go Server) ----
FROM alpine:3.22 AS runner

ARG NEXT_PUBLIC_PASSWORD_HASH_ENABLED=false
ARG NEXT_PUBLIC_PRIVACY_CONSENT_REQUIRED=true

RUN --mount=type=bind,source=server/scripts/apk-install.sh,target=/tmp/apk-install.sh \
    sh /tmp/apk-install.sh ca-certificates tzdata nodejs icu-data-full python3 '!pyc'

ENV TZ=Asia/Shanghai \
    NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    ZHIJI_RUN_MODE=all \
    PORT=3002 \
    WEB_INTERNAL_PORT=3001 \
    HOSTNAME=0.0.0.0 \
    GIN_MODE=release \
    SCHEMABIO_PRODUCT=somatic \
    JWT_ISSUER=zhiji \
    ZHIJI_API_URL=/api \
    ZHIJI_BACKEND=octopus \
    ZHIJI_DEFAULT_LOCALE=zh-CN \
    NEXT_PUBLIC_PASSWORD_HASH_ENABLED=$NEXT_PUBLIC_PASSWORD_HASH_ENABLED \
    NEXT_PUBLIC_PRIVACY_CONSENT_REQUIRED=$NEXT_PUBLIC_PRIVACY_CONSENT_REQUIRED \
    MINIWDL_PATH=/opt/miniwdl/bin/miniwdl \
    OUTPUT_DIR=/data/output \
    ARCHIVE_DIR=/data/archive \
    STORAGE_LOCAL_DIR=/data/uploads \
    TEMPLATE_DIR=/data/templates/somatic \
    STORAGE_PROVIDER=local

# Create UID/GID 1000 user so mounted host directories match standard Linux/WSL UID 1000.
RUN addgroup -g 1000 zhiji \
    && adduser -D -u 1000 -G zhiji zhiji \
    && mkdir -p /usr/local/bin /app/web /data/output /data/archive /data/uploads /data/templates/somatic \
    && chown -R 1000:1000 /app /data

WORKDIR /app

COPY --from=miniwdl-builder /opt/miniwdl /opt/miniwdl
RUN ln -s /opt/miniwdl/bin/miniwdl /usr/local/bin/miniwdl

COPY --from=server-builder --chown=1000:1000 /out/zhiji-server /app/zhiji-server

COPY --from=web-builder --chown=1000:1000 /src/web/.next/standalone /app/web/
COPY --from=web-builder --chown=1000:1000 /src/web/.next/static /app/web/.next/static
COPY --from=web-builder --chown=1000:1000 /src/web/public /app/web/public
COPY --from=web-builder --chown=1000:1000 /src/web/scripts/phenotype /app/web/scripts/phenotype

COPY --chown=1000:1000 docker-entrypoint.sh /app/docker-entrypoint.sh
RUN sed -i 's/\r$//' /app/docker-entrypoint.sh && chmod +x /app/docker-entrypoint.sh

USER 1000:1000

EXPOSE 3002

LABEL org.opencontainers.image.title="ZhiJi" \
      org.opencontainers.image.description="SchemaBio unified somatic oncology analysis platform (single-port Go server on Octopus framework + Next.js Web UI + MiniWDL)" \
      org.opencontainers.image.source="https://github.com/SchemaBio/ZhiJi"

HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD sh -c 'case "${ZHIJI_RUN_MODE:-all}" in \
    web) wget -q -T 3 -O /dev/null "http://127.0.0.1:${PORT:-3002}/" ;; \
    server) wget -q -T 3 -O /dev/null "http://127.0.0.1:${SERVER_PORT:-8082}/health" ;; \
    *) wget -q -T 3 -O /dev/null "http://127.0.0.1:${PORT:-3002}/health" && wget -q -T 3 -O /dev/null "http://127.0.0.1:${PORT:-3002}/" ;; \
  esac'

STOPSIGNAL SIGTERM
ENTRYPOINT ["/app/docker-entrypoint.sh"]
