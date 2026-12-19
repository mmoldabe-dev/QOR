//! Настройки из переменных окружения. Значения по умолчанию подходят для локального запуска.

use std::net::SocketAddr;
use std::path::PathBuf;
use std::time::Duration;

#[derive(Debug, thiserror::Error)]
#[error("{name}: {problem}")]
pub struct ConfigError {
    name: &'static str,
    problem: String,
}

#[derive(Debug, Clone)]
pub struct Config {
    pub grpc_addr: SocketAddr,
    /// /metrics, /healthz, /readyz.
    pub http_addr: SocketAddr,
    pub data_dir: PathBuf,
    pub lightwalletd_url: String,
    pub tls: Option<Tls>,
    pub sync_interval: Duration,
    /// Сколько подтверждений нужно пополнению. По ZIP 315 чужие ноты тратятся после 10.
    pub deposit_confirmations: u32,
    /// Сколько подтверждений нужно исходящей транзакции. Своя сдача тратится после 3.
    pub outgoing_confirmations: u32,
    /// Сид операционных кошельков. Без него операционные кошельки выключены.
    pub operational_seed: Option<Seed>,
}

/// Секрет из окружения. В Debug и логи не попадает, при освобождении затирается.
#[derive(Clone)]
pub struct Seed(zeroize::Zeroizing<Vec<u8>>);

impl Seed {
    pub fn expose(&self) -> &[u8] {
        &self.0
    }
}

impl std::fmt::Debug for Seed {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("Seed(***)")
    }
}

fn seed(name: &'static str) -> Result<Option<Seed>, ConfigError> {
    let Some(v) = var(name).map(zeroize::Zeroizing::new) else {
        return Ok(None);
    };
    let bytes = hex::decode(v.as_str())
        .map(zeroize::Zeroizing::new)
        .map_err(|_| ConfigError {
            name,
            problem: "ожидается hex".into(),
        })?;
    // ZIP 32: сид от 32 до 252 байт.
    if !(32..=252).contains(&bytes.len()) {
        return Err(ConfigError {
            name,
            problem: "нужно от 32 до 252 байт (64..504 hex-символа)".into(),
        });
    }
    Ok(Some(Seed(bytes)))
}

#[derive(Debug, Clone)]
pub struct Tls {
    pub cert: PathBuf,
    pub key: PathBuf,
}

fn var(name: &'static str) -> Option<String> {
    std::env::var(name)
        .ok()
        .map(|v| v.trim().to_string())
        .filter(|v| !v.is_empty())
}

fn parse<T: std::str::FromStr>(name: &'static str, default: T) -> Result<T, ConfigError>
where
    T::Err: std::fmt::Display,
{
    match var(name) {
        None => Ok(default),
        Some(v) => v.parse().map_err(|e: T::Err| ConfigError {
            name,
            problem: e.to_string(),
        }),
    }
}

impl Config {
    pub fn from_env() -> Result<Self, ConfigError> {
        let network = var("ZCASH_NETWORK").unwrap_or_else(|| "testnet".into());
        if network != "testnet" {
            return Err(ConfigError {
                name: "ZCASH_NETWORK",
                problem: "поддерживается только testnet".into(),
            });
        }
        let tls = match (var("ZCASH_SVC_TLS_CERT"), var("ZCASH_SVC_TLS_KEY")) {
            (None, None) => None,
            (Some(cert), Some(key)) => Some(Tls {
                cert: cert.into(),
                key: key.into(),
            }),
            _ => {
                return Err(ConfigError {
                    name: "ZCASH_SVC_TLS_CERT",
                    problem: "сертификат и ключ задаются вместе".into(),
                });
            }
        };
        let sync_secs: u64 = parse("ZCASH_SYNC_INTERVAL_SECONDS", 10)?;
        Ok(Self {
            grpc_addr: parse(
                "ZCASH_SVC_GRPC_ADDR",
                SocketAddr::from(([0, 0, 0, 0], 50051)),
            )?,
            http_addr: parse(
                "ZCASH_SVC_HTTP_ADDR",
                SocketAddr::from(([0, 0, 0, 0], 9102)),
            )?,
            data_dir: var("ZCASH_SVC_DATA_DIR")
                .unwrap_or_else(|| "data".into())
                .into(),
            lightwalletd_url: var("ZCASH_LIGHTWALLETD_URL")
                .unwrap_or_else(|| "https://testnet.zec.rocks:443".into()),
            tls,
            sync_interval: Duration::from_secs(sync_secs.max(1)),
            deposit_confirmations: parse("ZCASH_DEPOSIT_CONFIRMATIONS", 10)?,
            outgoing_confirmations: parse("ZCASH_OUTGOING_CONFIRMATIONS", 3)?,
            operational_seed: seed("ZCASH_OPERATIONAL_SEED")?,
        })
    }
}
