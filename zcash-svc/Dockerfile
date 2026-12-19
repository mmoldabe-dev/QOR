# syntax=docker/dockerfile:1.7
# Образ zcash-svc. Контекст сборки — корень репозитория:
#   docker build -f zcash-svc/Dockerfile -t qor/zcash-svc .
# Лишнее из контекста отсекает zcash-svc/Dockerfile.dockerignore (нужен BuildKit).

FROM rust:1.100.1-bookworm AS build
WORKDIR /src
# Весь workspace: Cargo проверяет всех его участников, даже если собирается один.
COPY Cargo.toml Cargo.lock ./
COPY crates crates
COPY signer-wasm signer-wasm
COPY zcash-svc zcash-svc
# build.rs берёт контракт из ../api/proto.
COPY api/proto api/proto
RUN --mount=type=cache,target=/usr/local/cargo/registry \
    --mount=type=cache,target=/src/target \
    cargo build --release --locked -p zcash-svc --bin zcash-svc \
    && cp target/release/zcash-svc /usr/local/bin/zcash-svc

FROM debian:bookworm-slim
# Корневые сертификаты встроены в бинарник (webpki-roots). Здесь сертификаты и wget для
# healthcheck в compose.
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates wget \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10001 --home-dir /data zcash \
    && mkdir -p /data && chown zcash /data
COPY --from=build /usr/local/bin/zcash-svc /usr/local/bin/zcash-svc
USER zcash
WORKDIR /data
ENV ZCASH_SVC_DATA_DIR=/data \
    ZCASH_SVC_GRPC_ADDR=0.0.0.0:50051 \
    ZCASH_SVC_HTTP_ADDR=0.0.0.0:9102
# wallet.sqlite и svc.sqlite: без тома после перезапуска фонды придётся заводить заново.
VOLUME ["/data"]
# 50051 — gRPC для api, 9102 — /metrics, /healthz, /readyz.
EXPOSE 50051 9102
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:9102/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/zcash-svc"]
