//! Связь с сетью через lightwalletd.

use tonic::transport::{Channel, ClientTlsConfig, Endpoint};
use zcash_client_backend::data_api::AccountBirthday;
use zcash_client_backend::proto::service::{
    self, compact_tx_streamer_client::CompactTxStreamerClient,
};

use crate::error::{SvcError, SvcResult};
use crate::pb::ErrorReason;

pub type Client = CompactTxStreamerClient<Channel>;

/// Ленивое соединение: недоступность lightwalletd проявится на первом вызове.
pub fn channel(url: &str) -> Result<Channel, tonic::transport::Error> {
    let mut endpoint = Endpoint::from_shared(url.to_string())?
        .connect_timeout(std::time::Duration::from_secs(10))
        .timeout(std::time::Duration::from_secs(60));
    if url.starts_with("https://") {
        endpoint = endpoint.tls_config(ClientTlsConfig::new().with_webpki_roots())?;
    }
    Ok(endpoint.connect_lazy())
}

fn unavailable(e: tonic::Status) -> SvcError {
    tracing::warn!(error = %e, "lightwalletd недоступен");
    SvcError::new(ErrorReason::NetworkUnavailable, "lightwalletd недоступен")
}

pub async fn tip(client: &mut Client) -> SvcResult<u32> {
    let block = client
        .get_latest_block(service::ChainSpec {})
        .await
        .map_err(unavailable)?
        .into_inner();
    u32::try_from(block.height).map_err(|_| SvcError::internal("высота вне u32"))
}

/// День рождения счёта: с этой высоты кошелёк ищет его ноты.
pub async fn birthday(client: &mut Client, height: u32) -> SvcResult<AccountBirthday> {
    // Состояние деревьев берётся на блок раньше дня рождения.
    let prior = u64::from(height.saturating_sub(1));
    let ts = client
        .get_tree_state(service::BlockId {
            height: prior,
            hash: vec![],
        })
        .await
        .map_err(unavailable)?
        .into_inner();
    AccountBirthday::from_treestate(ts, None)
        .map_err(|e| SvcError::internal(format!("birthday: {e:?}")))
}

/// Ошибка отправки: сеть ответила, но транзакцию не приняла.
#[derive(Debug)]
pub struct Rejected {
    pub code: i32,
    pub message: String,
}

pub async fn send(client: &mut Client, raw: &[u8]) -> Result<Result<(), Rejected>, SvcError> {
    let resp = client
        .send_transaction(service::RawTransaction {
            data: raw.to_vec(),
            height: 0,
        })
        .await
        .map_err(unavailable)?
        .into_inner();
    if resp.error_code == 0 {
        Ok(Ok(()))
    } else {
        Ok(Err(Rejected {
            code: resp.error_code,
            message: resp.error_message,
        }))
    }
}
