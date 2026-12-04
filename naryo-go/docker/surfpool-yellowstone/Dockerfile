# syntax=docker/dockerfile:1
#
# Local Solana node for development and the quickstart: the official surfpool image
# (https://github.com/solana-foundation/surfpool) plus the Yellowstone gRPC Geyser plugin
# (https://github.com/rpcpool/yellowstone-grpc), so it serves JSON-RPC on 8899 and Yellowstone gRPC
# on 10000. Copied from asseto-dlt-gateway (docker-compose/containers/data/surfpool/, commit
# 1a1fe7a), with two changes: protoc is downloaded for the build platform's architecture, and
# yellowstone.json is baked into the image instead of mounted as a volume.
#
# The plugin is compiled from source, so the first build takes a while. Every version below is
# pinned because the plugin must match the Agave version surfpool embeds.
#
# Official surfpool image details (from diagnostics):
#   - Debian 11 bullseye, glibc 2.31
#   - rustc 1.95.0
#   - Agave 4.1.2
#
# Run it with: start --host 0.0.0.0 --no-tui -g /etc/surfpool/yellowstone.json
# (see the surfpool service in the repo root's docker-compose.yml).

ARG SURFPOOL_IMAGE=surfpool/surfpool:1.5.0

# --------------------------------------------------------------------------
# Build on the same distro (bullseye) to avoid glibc symbols newer than 2.31
FROM debian:bullseye AS plugin-builder

ARG TARGETARCH
ARG RUST_TOOLCHAIN=1.95.0
ARG YELLOWSTONE_REF=v14.2.4+solana.4.1.0
ARG AGAVE_VERSION=4.1.2
ARG PROTOC_VERSION=25.3

# Debian 11 LTS ended on 2026-08-31: bullseye-security packages were moved to
# archive.debian.org (deb.debian.org still serves the index but returns 404 for
# the files). Point the security suite at the archive and skip the Valid-Until check.
RUN sed -i 's|http://deb.debian.org/debian-security|http://archive.debian.org/debian-security|g' /etc/apt/sources.list \
 && echo 'Acquire::Check-Valid-Until "false";' > /etc/apt/apt.conf.d/99no-check-valid-until

RUN apt-get update && apt-get install -y --no-install-recommends \
        ca-certificates curl git unzip build-essential pkg-config \
        libssl-dev libudev-dev clang libclang-dev cmake \
    && rm -rf /var/lib/apt/lists/*

# Recent protoc (the one shipped with bullseye is too old), for the build platform's architecture
RUN case "${TARGETARCH}" in \
      amd64) protoc_arch=x86_64 ;; \
      arm64) protoc_arch=aarch_64 ;; \
      *) echo "unsupported architecture for protoc: ${TARGETARCH}" >&2; exit 1 ;; \
    esac \
 && curl -sSfL -o /tmp/protoc.zip \
      "https://github.com/protocolbuffers/protobuf/releases/download/v${PROTOC_VERSION}/protoc-${PROTOC_VERSION}-linux-${protoc_arch}.zip" \
 && unzip -q /tmp/protoc.zip -d /usr/local \
 && rm /tmp/protoc.zip \
 && protoc --version

# Same rustc version as the Surfpool binary
ENV RUSTUP_HOME=/usr/local/rustup CARGO_HOME=/usr/local/cargo PATH=/usr/local/cargo/bin:$PATH
RUN curl -sSf https://sh.rustup.rs | sh -s -- -y --profile minimal --default-toolchain ${RUST_TOOLCHAIN}
ENV RUSTUP_TOOLCHAIN=${RUST_TOOLCHAIN}

WORKDIR /build
RUN git clone --depth 1 --branch "${YELLOWSTONE_REF}" https://github.com/rpcpool/yellowstone-grpc.git

WORKDIR /build/yellowstone-grpc

# Try to align the Geyser interface with Surfpool's exact version (4.1.2)
RUN echo "Before:" && grep -A1 'name = "agave-geyser-plugin-interface"' Cargo.lock; \
    cargo update -p agave-geyser-plugin-interface --precise ${AGAVE_VERSION} \
      || echo "WARNING: could not pin agave-geyser-plugin-interface=${AGAVE_VERSION}, using the version from Cargo.lock"; \
    echo "After:" && grep -A1 'name = "agave-geyser-plugin-interface"' Cargo.lock; \
    rustc --version

RUN cargo build --release -p yellowstone-grpc-geyser

# --------------------------------------------------------------------------
FROM ${SURFPOOL_IMAGE}

COPY --from=plugin-builder /build/yellowstone-grpc/target/release/libyellowstone_grpc_geyser.so \
     /opt/geyser/libyellowstone_grpc_geyser.so
COPY yellowstone.json /etc/surfpool/yellowstone.json

EXPOSE 10000
# Keep the official image's ENTRYPOINT (surfpool) and HEALTHCHECK
