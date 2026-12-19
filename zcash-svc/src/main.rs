//! zcash-svc: кошельки фондов QOR в сети Zcash. Единственный, кто говорит с сетью.
//! Хранит только ключи просмотра фондов, тратить без подписей FROST не может. Исключение:
//! операционные кошельки для лимитов, их ключи выводятся из ZCASH_OPERATIONAL_SEED.

use std::sync::Arc;

use axum::Router;
use axum::http::StatusCode;
use axum::routing::get;
use tonic::transport::{Identity, Server, ServerTlsConfig};
use tracing_subscriber::EnvFilter;

use zcash_svc::pb::zcash_service_server::ZcashServiceServer;
use zcash_svc::{chain, config, metrics, service, store, wallet, worker};

type BoxError = Box<dyn std::error::Error + Send + Sync>;

#[tokio::main]
async fn main() {
    tracing_subscriber::fmt()
        .json()
        .with_env_filter(
            // Миграции и синк библиотеки кошелька пишут много строк info.
            EnvFilter::try_from_default_env()
                .unwrap_or_else(|_| EnvFilter::new("info,schemerz=warn,zcash_client_backend=warn")),
        )
        .init();
    if let Err(e) = run().await {
        tracing::error!(error = %e, "zcash-svc остановлен с ошибкой");
        std::process::exit(1);
    }
}

async fn run() -> Result<(), BoxError> {
    let cfg = config::Config::from_env()?;
    std::fs::create_dir_all(&cfg.data_dir)?;
    let store = Arc::new(store::Store::open(&cfg.data_dir.join("svc.sqlite"))?);
    let wallet = Arc::new(wallet::Wallet::open(&cfg.data_dir.join("wallet.sqlite"))?);
    let metrics = Arc::new(metrics::Metrics::new()?);
    let channel = chain::channel(&cfg.lightwalletd_url)?;
    let shared = Arc::new(worker::Shared::new(cfg.clone(), store, metrics.clone()));
    worker::spawn(shared.clone(), wallet.path().to_path_buf(), channel.clone())?;

    let http = {
        let shared = shared.clone();
        let metrics = metrics.clone();
        Router::new()
            .route("/metrics", get(move || async move { metrics.render() }))
            .route("/healthz", get(|| async { "ok" }))
            .route(
                "/readyz",
                get(move || async move {
                    if shared.ready() {
                        (StatusCode::OK, "ok")
                    } else {
                        (StatusCode::SERVICE_UNAVAILABLE, "syncing")
                    }
                }),
            )
    };
    let listener = tokio::net::TcpListener::bind(cfg.http_addr).await?;
    tracing::info!(addr = %cfg.http_addr, "HTTP: /metrics, /healthz, /readyz");
    tokio::spawn(async move {
        if let Err(e) = axum::serve(listener, http).await {
            tracing::error!(error = %e, "HTTP-сервер остановлен");
        }
    });

    let (health, health_service) = tonic_health::server::health_reporter();
    health
        .set_serving::<ZcashServiceServer<service::Svc>>()
        .await;
    let svc = ZcashServiceServer::new(service::Svc::new(shared, wallet, channel));

    let mut server = Server::builder();
    if let Some(tls) = &cfg.tls {
        let identity = Identity::from_pem(std::fs::read(&tls.cert)?, std::fs::read(&tls.key)?);
        server = server.tls_config(ServerTlsConfig::new().identity(identity))?;
    }
    tracing::info!(addr = %cfg.grpc_addr, tls = cfg.tls.is_some(), lightwalletd = %cfg.lightwalletd_url, "gRPC");
    server
        .add_service(health_service)
        .add_service(svc)
        .serve_with_shutdown(cfg.grpc_addr, async {
            let _ = tokio::signal::ctrl_c().await;
            tracing::info!("остановка");
        })
        .await?;
    Ok(())
}
