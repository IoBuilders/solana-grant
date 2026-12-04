# syntax=docker/dockerfile:1

# Builds the naryo-go microservice binary. Build context MUST be the repo root, not server/ —
# this is a go.work workspace where server/go.mod `replace`s its sibling modules with local paths
# (../core, etc.), so the build needs every module listed in go.work on disk together (go.work
# resolution fails if any `use`d module directory is missing, even one server doesn't import yet —
# e.g. broadcaster-kafka):
#
#   docker build -f server/Dockerfile -t naryo-server .

FROM golang:1.26.1-alpine AS builder

WORKDIR /workspace

COPY go.work go.work.sum ./
COPY core/ core/
COPY broadcaster-http/ broadcaster-http/
COPY broadcaster-kafka/ broadcaster-kafka/
COPY broadcaster-rabbitmq/ broadcaster-rabbitmq/
COPY persistence-gorm/ persistence-gorm/
COPY interactor-helius-sdk/ interactor-helius-sdk/
COPY cache-go-cache/ cache-go-cache/
COPY server/ server/

RUN go build -o /out/naryo-server ./server/cmd/server

# The atlas CLI: atlasexec (used by persistencegormsetup.Migrate to apply DB migrations at
# startup) shells out to it. Pinned to a release and checked against its published sha256. To
# bump it, change ATLAS_VERSION and both sums, taken from
# https://release.ariga.io/atlas/atlas-linux-<amd64|arm64>-<version>.sha256
FROM alpine:3.21 AS atlas

ARG TARGETARCH
ARG ATLAS_VERSION=v1.4.0
ARG ATLAS_SHA256_AMD64=cc1ee303923d27044316b0ecb7d506ffc564f52dd8f969c71646357dbad3837b
ARG ATLAS_SHA256_ARM64=1ca47384b3107f2fe6460be6b07216a6fbd1438b87625af6cdfe24cd8b34fd3b

RUN apk add --no-cache curl && \
    case "${TARGETARCH}" in \
      amd64) sha256="${ATLAS_SHA256_AMD64}" ;; \
      arm64) sha256="${ATLAS_SHA256_ARM64}" ;; \
      *) echo "unsupported architecture for atlas: ${TARGETARCH}" >&2; exit 1 ;; \
    esac && \
    curl -sSfL -o /usr/local/bin/atlas \
      "https://release.ariga.io/atlas/atlas-linux-${TARGETARCH}-${ATLAS_VERSION}" && \
    echo "${sha256}  /usr/local/bin/atlas" | sha256sum -c - && \
    chmod +x /usr/local/bin/atlas && \
    atlas version

FROM alpine:3.21

RUN apk add --no-cache ca-certificates && \
    adduser -D -u 10001 naryo
USER naryo

COPY --from=atlas /usr/local/bin/atlas /usr/local/bin/atlas
COPY --from=builder /out/naryo-server /usr/local/bin/naryo-server
# Baked in only so CONFIG_PATH (e.g. `make example-quickstart`) can point at an example config
# by its repo-relative path; the container's default WORKDIR (/) keeps that path valid.
COPY --chown=naryo:naryo examples/ examples/

EXPOSE 8060

ENTRYPOINT ["naryo-server"]
