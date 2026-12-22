# syntax=docker/dockerfile:1
# AgentInk hub image: `agentink-service` + `agentink-cli` + the pinned Typst renderer (ADR 0006, ADR 0027).
# Build from the repository root:
#   docker build -f deploy/container/Dockerfile -t agentink:dev .
# Not in the image: the Python worker (not yet wired into agentink-service), Scout Lab, Rex, Obsidian.

ARG GO_VERSION=1.27.5
ARG DEBIAN_RELEASE=bookworm

# --- Build: DuckDB needs cgo and a C++ toolchain (ADR 0012). -----------------
FROM golang:${GO_VERSION}-${DEBIAN_RELEASE} AS build
ARG VERSION=dev
ENV CGO_ENABLED=1 GOFLAGS=-trimpath
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -ldflags "-s -w -X main.Version=${VERSION}" -o /out/agentink-service ./cmd/agentink-service \
 && go build -ldflags "-s -w -X main.Version=${VERSION}" -o /out/agentink-cli ./cmd/agentink-cli

# --- Typst: pinned release, verified by sha256 (ADR 0006 pins 0.15.x). --------
FROM debian:${DEBIAN_RELEASE}-slim AS typst
ARG TARGETARCH
ARG TYPST_VERSION=0.15.1
ARG TYPST_SHA256_AMD64=a6d077d0a95eed5a2eba715b2dae06be954f624ccbf85758a03f389ded33118c
ARG TYPST_SHA256_ARM64=5aa8d74a3d906e60ea12a66ac2f37f8eef1b14cbad7182a745e393a10c23dcee
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl xz-utils \
 && rm -rf /var/lib/apt/lists/*
RUN set -eu; \
    case "${TARGETARCH:-amd64}" in \
      amd64) arch=x86_64; sha="${TYPST_SHA256_AMD64}" ;; \
      arm64) arch=aarch64; sha="${TYPST_SHA256_ARM64}" ;; \
      *) echo "unsupported arch ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /tmp/typst.tar.xz \
      "https://github.com/typst/typst/releases/download/v${TYPST_VERSION}/typst-${arch}-unknown-linux-musl.tar.xz"; \
    echo "${sha}  /tmp/typst.tar.xz" | sha256sum -c -; \
    mkdir /tmp/typst && tar -xJf /tmp/typst.tar.xz -C /tmp/typst --strip-components=1; \
    install -m 0755 /tmp/typst/typst /usr/local/bin/typst; \
    /usr/local/bin/typst --version

# --- Runtime: small glibc image, non-root, no shell tools beyond git/ps. ------
FROM debian:${DEBIAN_RELEASE}-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates git procps libstdc++6 \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd --gid 10001 agentink \
 && useradd --uid 10001 --gid 10001 --home-dir /data --no-create-home --shell /usr/sbin/nologin agentink \
 && mkdir -p /data /run/agentink && chown 10001:10001 /data /run/agentink
COPY --from=build /out/agentink-service /out/agentink-cli /usr/local/bin/
COPY --from=typst /usr/local/bin/typst /usr/local/bin/typst
ENV HOME=/data AGENTINK_DATA=/data AGENTINK_SOCKET=/run/agentink/agentink-service.sock AGENTINK_TYPST=/usr/local/bin/typst
USER 10001:10001
WORKDIR /data
EXPOSE 8090
ENTRYPOINT ["/usr/local/bin/agentink-service"]
CMD ["--http-listen", "0.0.0.0:8090", "--http-allow-any", "--webdav-listen", "off", "--obsidian-backup", "off", "--rex-bin", "off", "--enable-agent-launch=false", "--log-format", "json"]
