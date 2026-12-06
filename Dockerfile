# syntax=docker/dockerfile:1.7
# nrcc — multi-stage build. Stage `builder` builds the React frontend
# (pnpm); stage `go-builder` builds the Go binary; stage `runtime` is the
# node-red minimal base image with nrcc + entrypoint layered on top.
#
# One compose service / one container owns one nrcc + one node-red
# process — see ADR 0003.
#
# ponytail: cache mounts (BuildKit `--mount=type=cache`) keep pnpm and
# Go module caches across builds. They do NOT bloat the final image;
# they only accelerate repeated builds. Bump them to a tiny
# /tmp/pnpm-store and /tmp/go-build inside the stage.
#
# Both builder stages run on the build host ($BUILDPLATFORM): the
# frontend bundle is architecture independent and Go cross-compiles via
# GOARCH, so a multi-arch build never emulates them under QEMU (#1010).
#
# ref: node:26-slim — pinned to digest for supply-chain integrity.
# Dependabot (docker ecosystem, weekly) bumps the digest when upstream
# changes. See issue #593 and auditoria/devops-security.md §2.1.
FROM --platform=$BUILDPLATFORM node:26-slim@sha256:0266f6c9d930c7e62881a56f737231ea23fc02b0e96703da0784a09032f71389 AS builder

RUN npm install -g pnpm@11.12.0 --no-audit --no-fund

WORKDIR /build/frontend
COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
COPY frontend/patches/ ./patches/
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --ignore-scripts
COPY frontend/ ./
RUN pnpm build

# ref: golang:1.27.4-alpine — pinned to digest for supply-chain integrity.
# Dependabot (docker ecosystem, weekly) bumps the digest when upstream
# changes. See issue #593 and auditoria/devops-security.md §2.1.
FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS go-builder
# VERSION is embedded in the binary (main.Version) and mirrored by the
# OCI org.opencontainers.image.version label in the runtime stage. The
# default keeps local builds on the "dev" version.
ARG VERSION=dev
# Set by BuildKit from the requested --platform.
ARG TARGETOS TARGETARCH
WORKDIR /build
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY --from=builder /build/frontend/dist ./frontend/dist
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -ldflags="-s -w -X main.Version=${VERSION}" -o nrcc .

# Download the matching official Restic release asset and verify its
# upstream SHA256SUMS digest before it can enter the runtime image.
RUN apk add --no-cache bzip2 && \
    case "${TARGETARCH}" in \
      amd64) restic_sha256=0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7 ;; \
      arm64) restic_sha256=1188daded239bccb5952a01d2ad33e77a0d3dc34f9d9fc1e7fdda618d44938ef ;; \
      *) echo "unsupported Restic target architecture: ${TARGETARCH}" >&2; exit 1 ;; \
    esac && \
    restic_asset="restic_0.20.0_linux_${TARGETARCH}.bz2" && \
    wget -O "/tmp/${restic_asset}" "https://github.com/restic/restic/releases/download/v0.20.0/${restic_asset}" && \
    printf '%s  %s\n' "${restic_sha256}" "/tmp/${restic_asset}" | sha256sum -c - && \
    bunzip2 -c "/tmp/${restic_asset}" > /build/restic && \
    chmod 755 /build/restic

# ref: nodered/node-red:5.0.4-24-minimal — community image, pinned to
# digest. Dependabot (docker ecosystem, weekly) bumps the digest when
# upstream changes. See issue #593 and auditoria/devops-security.md §2.1.
FROM nodered/node-red:5.0.10-24-minimal@sha256:a708670129c72ea50d48a6f31bee2f7f8fc61bd0502807e68e861db878e3d111 AS runtime
# Same build argument as the go-builder stage: the label must agree with
# the version embedded in the binary.
ARG VERSION=dev
LABEL org.opencontainers.image.title="nrcc" \
      org.opencontainers.image.description="Node-RED Control Center — all-in-one" \
      org.opencontainers.image.source="https://github.com/fgjcarlos/nrcc" \
      org.opencontainers.image.version="${VERSION}"
# Run the entrypoint as root so it can chown the runtime volume, then
# drop to `node-red` inside the entrypoint script before exec'ing nrcc.
# The nrcc binary itself does not perform privilege drop; see
# docker/entrypoint.sh for the su invocation.
USER root
COPY --chmod=755 --from=go-builder /build/nrcc /usr/local/bin/nrcc
COPY --chmod=755 --from=go-builder /build/restic /usr/local/bin/restic
COPY --chmod=755 docker/entrypoint.sh /usr/local/bin/nrcc-entrypoint.sh

VOLUME ["/data"]
# Keep NRCC's settings writer and its managed Node-RED process on the same
# Docker-persisted runtime contract. NODE_RED_SETTINGS must remain explicit:
# the base image also ships node-red under $HOME, which is not the managed
# user directory.
ENV DATA_DIR=/data \
    NODE_RED_CMD=node-red \
    NODE_RED_USER_DIR=/data \
    NODE_RED_SETTINGS=/data/settings.js \
    PORT=3001
EXPOSE 3001 1880

# ponytail: wget is present in the nodered/node-red:5.0.4-24-minimal
# base image (same major.minor as the runtime FROM above), so we
# reuse it instead of pulling curl. Bump start-period if the runtime
# ever grows heavier initialization.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://localhost:3001/healthz || exit 1

# Test-only FlowFuse image. It is selected exclusively by docker-compose.e2e.yml
# and seeds an isolated user directory before the standard NRCC entrypoint runs.
FROM runtime AS flowfuse-e2e
ARG FLOWFUSE_DASHBOARD_VERSION=1.31.0
RUN npm install --prefix /opt/nrcc-flowfuse-e2e --omit=dev --ignore-scripts --no-audit --no-fund \
    "@flowfuse/node-red-dashboard@${FLOWFUSE_DASHBOARD_VERSION}"
COPY frontend/e2e/fixtures/flowfuse/flows.json /opt/nrcc-flowfuse-e2e/flows.json
COPY frontend/e2e/fixtures/flowfuse/settings.js /opt/nrcc-flowfuse-e2e/settings.js
COPY --chmod=755 frontend/e2e/fixtures/flowfuse/entrypoint.sh /usr/local/bin/nrcc-flowfuse-e2e-entrypoint.sh
ENTRYPOINT ["/usr/local/bin/nrcc-flowfuse-e2e-entrypoint.sh"]

FROM runtime
ENTRYPOINT ["/usr/local/bin/nrcc-entrypoint.sh"]
