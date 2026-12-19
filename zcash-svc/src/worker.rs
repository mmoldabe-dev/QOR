//! Фоновый цикл: синк кошелька, события для WatchTransactions, судьба отправленных
//! транзакций и повторная отправка.
//!
//! Работает в своём потоке с однопоточным runtime: синк держит `&mut` кошелька через
//! await, а у RPC своё соединение с той же БД.

use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicU32, AtomicU64, Ordering};
use std::time::{SystemTime, UNIX_EPOCH};

use rusqlite::{OpenFlags, OptionalExtension};
use tokio::sync::Notify;
use tonic::transport::Channel;
use zcash_client_backend::data_api::WalletRead;
use zcash_client_backend::data_api::wallet::ConfirmationsPolicy;
use zcash_primitives::transaction::TxId;

use crate::cache::MemCache;
use crate::chain::{self, Client};
use crate::config::Config;
use crate::error::{SvcError, SvcResult};
use crate::metrics::Metrics;
use crate::pb::{TransactionEvent, TransactionEventKind, TransactionFailureReason};
use crate::store::{PackageState, Store};
use crate::wallet::{self, NETWORK};

/// Повторная отправка неподтверждённой транзакции не чаще этого.
const RESEND_AFTER_SECS: i64 = 60;

pub struct Shared {
    pub cfg: Config,
    pub store: Arc<Store>,
    pub metrics: Arc<Metrics>,
    /// Появились новые события: будит потоки WatchTransactions.
    pub events: Notify,
    /// Заведён новый фонд: синк начинается сразу, не дожидаясь интервала.
    pub wake: Notify,
    pub tip: AtomicU32,
    pub last_sync_ok: AtomicU64,
}

impl Shared {
    pub fn new(cfg: Config, store: Arc<Store>, metrics: Arc<Metrics>) -> Self {
        Self {
            cfg,
            store,
            metrics,
            events: Notify::new(),
            wake: Notify::new(),
            tip: AtomicU32::new(0),
            last_sync_ok: AtomicU64::new(0),
        }
    }

    /// Синк недавно прошёл успешно.
    pub fn ready(&self) -> bool {
        let last = self.last_sync_ok.load(Ordering::Relaxed);
        last > 0
            && now().saturating_sub(last as i64)
                < (self.cfg.sync_interval.as_secs() as i64) * 3 + 60
    }

    fn emit(&self, e: TransactionEvent) -> SvcResult<()> {
        if self.store.insert_event(&e)? {
            let kind = TransactionEventKind::try_from(e.kind)
                .map(|k| k.as_str_name())
                .unwrap_or("unknown");
            self.metrics.events.with_label_values(&[kind]).inc();
            tracing::info!(fund_id = %e.fund_id, txid = %e.txid, kind, confirmations = e.confirmations, "событие");
            self.events.notify_waiters();
        }
        Ok(())
    }
}

pub fn now() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs() as i64)
        .unwrap_or(0)
}

/// txid в обозревателе записан в обратном порядке байт.
pub fn txid_bytes(display: &str) -> Option<[u8; 32]> {
    let mut bytes: [u8; 32] = hex::decode(display).ok()?.try_into().ok()?;
    bytes.reverse();
    Some(bytes)
}

pub fn spawn(
    shared: Arc<Shared>,
    wallet_path: PathBuf,
    channel: Channel,
) -> std::io::Result<std::thread::JoinHandle<()>> {
    std::thread::Builder::new()
        .name("sync".into())
        .spawn(move || {
            let rt = match tokio::runtime::Builder::new_current_thread()
                .enable_all()
                .build()
            {
                Ok(rt) => rt,
                Err(e) => {
                    tracing::error!(error = %e, "runtime синка не создан");
                    return;
                }
            };
            rt.block_on(run(shared, wallet_path, channel));
        })
}

async fn run(shared: Arc<Shared>, wallet_path: PathBuf, channel: Channel) {
    let mut worker = match Worker::open(shared.clone(), &wallet_path, channel) {
        Ok(w) => w,
        Err(e) => {
            tracing::error!(error = %e, "синк не запущен");
            return;
        }
    };
    loop {
        match worker.cycle().await {
            Ok(()) => shared.last_sync_ok.store(now() as u64, Ordering::Relaxed),
            Err(e) => {
                shared.metrics.sync_errors.inc();
                tracing::warn!(error = %e, "цикл синка не удался");
            }
        }
        tokio::select! {
            _ = tokio::time::sleep(shared.cfg.sync_interval) => {}
            _ = shared.wake.notified() => {}
        }
    }
}

struct Worker {
    shared: Arc<Shared>,
    db: wallet::Db,
    read: rusqlite::Connection,
    cache: MemCache,
    client: Client,
}

impl Worker {
    fn open(shared: Arc<Shared>, path: &std::path::Path, channel: Channel) -> SvcResult<Self> {
        let db = wallet::open_db(path)?;
        let read = rusqlite::Connection::open_with_flags(path, OpenFlags::SQLITE_OPEN_READ_ONLY)?;
        read.busy_timeout(std::time::Duration::from_secs(30))?;
        Ok(Self {
            shared,
            db,
            read,
            cache: MemCache::default(),
            client: Client::new(channel),
        })
    }

    async fn cycle(&mut self) -> SvcResult<()> {
        let tip = chain::tip(&mut self.client).await?;
        self.shared.tip.store(tip, Ordering::Relaxed);
        self.shared.metrics.chain_tip_height.set(i64::from(tip));

        let funds = self.shared.store.funds()?;
        let operational = self.shared.store.operational_wallets()?;
        if !funds.is_empty() {
            zcash_client_backend::sync::run(
                &mut self.client,
                &NETWORK,
                &self.cache,
                &mut self.db,
                1000,
            )
            .await
            .map_err(|e| SvcError::internal(format!("sync: {e}")))?;
            if let Some(s) = self
                .db
                .get_wallet_summary(ConfirmationsPolicy::default())
                .map_err(|e| SvcError::internal(format!("summary: {e}")))?
            {
                self.shared
                    .metrics
                    .sync_height
                    .set(i64::from(u32::from(s.fully_scanned_height())));
            }
        }

        let accounts = funds
            .into_iter()
            .map(|f| (f.account_uuid, (f.fund_id, false)))
            .chain(
                operational
                    .into_iter()
                    .map(|w| (w.account_uuid, (w.fund_id, true))),
            )
            .collect();
        self.deposits(&accounts, tip)?;
        self.packages(tip).await
    }

    /// Пополнения: выходы на счёт фонда, которые не сдача и не перевод фонда самому себе.
    /// Значение в `accounts`: фонд и признак операционного кошелька.
    fn deposits(
        &self,
        accounts: &std::collections::HashMap<[u8; 16], (String, bool)>,
        tip: u32,
    ) -> SvcResult<()> {
        let mut st = self.read.prepare_cached(
            "SELECT txid, output_index, to_account_uuid, IFNULL(to_address, ''), value, tx_mined_height
             FROM v_tx_outputs
             WHERE to_account_uuid IS NOT NULL AND is_change = 0 AND tx_mined_height IS NOT NULL
               AND (from_account_uuid IS NULL OR from_account_uuid != to_account_uuid)",
        )?;
        let rows = st
            .query_map([], |r| {
                Ok((
                    r.get::<_, Vec<u8>>(0)?,
                    r.get::<_, u32>(1)?,
                    r.get::<_, Vec<u8>>(2)?,
                    r.get::<_, String>(3)?,
                    r.get::<_, i64>(4)?,
                    r.get::<_, u32>(5)?,
                ))
            })?
            .collect::<rusqlite::Result<Vec<_>>>()?;
        for (txid, output_index, account, address, value, height) in rows {
            let Ok(account) = <[u8; 16]>::try_from(account) else {
                continue;
            };
            let Some((fund_id, operational)) = accounts.get(&account) else {
                continue;
            };
            let Ok(txid) = <[u8; 32]>::try_from(txid) else {
                continue;
            };
            let confirmations = (tip + 1).saturating_sub(height);
            let event = TransactionEvent {
                kind: TransactionEventKind::DepositDetected as i32,
                fund_id: fund_id.clone(),
                txid: TxId::from_bytes(txid).to_string(),
                output_index,
                address,
                amount_zat: value,
                confirmations,
                operational: *operational,
                ..Default::default()
            };
            self.shared.emit(event.clone())?;
            if confirmations >= self.shared.cfg.deposit_confirmations {
                self.shared.emit(TransactionEvent {
                    kind: TransactionEventKind::DepositConfirmed as i32,
                    ..event
                })?;
            }
        }
        Ok(())
    }

    fn mined_height(&self, txid: &str) -> SvcResult<Option<u32>> {
        let Some(bytes) = txid_bytes(txid) else {
            return Ok(None);
        };
        let h: Option<Option<u32>> = self
            .read
            .query_row(
                "SELECT mined_height FROM transactions WHERE txid = ?1",
                [bytes.as_slice()],
                |r| r.get(0),
            )
            .optional()?;
        Ok(h.flatten())
    }

    async fn packages(&mut self, tip: u32) -> SvcResult<()> {
        let store = self.shared.store.clone();
        for p in store.open_packages()? {
            match p.state {
                // Не подписан до конца срока: транзакция уже не попадёт в блок. Ноты
                // освобождаются сами, когда истекает их блокировка.
                PackageState::Built if tip >= p.expiry_height => {
                    if store.transition(
                        &p.package_id,
                        PackageState::Built,
                        PackageState::Expired,
                    )? {
                        tracing::info!(fund_id = %p.fund_id, package_id = %p.package_id, "пакет истёк без подписи");
                    }
                }
                PackageState::Signed | PackageState::Broadcast => {
                    let Some(txid) = p.txid.clone() else { continue };
                    let mined = self.mined_height(&txid)?;
                    if mined != p.mined_height {
                        store.set_mined_height(&p.package_id, mined)?;
                    }
                    let event = TransactionEvent {
                        fund_id: p.fund_id.clone(),
                        txid: txid.clone(),
                        amount_zat: p.amount_zat,
                        fee_zat: p.fee_zat,
                        operational: p.operational,
                        ..Default::default()
                    };
                    if let Some(h) = mined {
                        let confirmations = (tip + 1).saturating_sub(h);
                        if confirmations >= self.shared.cfg.outgoing_confirmations
                            && store.transition(&p.package_id, p.state, PackageState::Confirmed)?
                        {
                            self.shared.emit(TransactionEvent {
                                kind: TransactionEventKind::TxConfirmed as i32,
                                confirmations,
                                ..event
                            })?;
                        }
                    } else if tip >= p.expiry_height {
                        if store.transition(&p.package_id, p.state, PackageState::Failed)? {
                            self.shared.emit(TransactionEvent {
                                kind: TransactionEventKind::TxFailed as i32,
                                failure_reason: TransactionFailureReason::Expired as i32,
                                ..event
                            })?;
                        }
                    } else if p
                        .last_sent_at
                        .is_none_or(|t| now() - t >= RESEND_AFTER_SECS)
                        && let Some(raw) = &p.raw_tx
                    {
                        self.resend(&p.package_id, &p.fund_id, &txid, raw).await?;
                    }
                }
                _ => {}
            }
        }
        Ok(())
    }

    async fn resend(
        &mut self,
        package_id: &str,
        fund_id: &str,
        txid: &str,
        raw: &[u8],
    ) -> SvcResult<()> {
        match chain::send(&mut self.client, raw).await? {
            Ok(()) => {
                self.shared
                    .metrics
                    .broadcasts
                    .with_label_values(&["ok"])
                    .inc();
                self.shared.store.mark_sent(package_id, now(), true)
            }
            Err(r) => {
                // Например, уже в mempool. Повторяем до конца срока транзакции.
                self.shared
                    .metrics
                    .broadcasts
                    .with_label_values(&["rejected"])
                    .inc();
                tracing::warn!(fund_id, txid, code = r.code, message = %r.message, "повторная отправка отклонена");
                self.shared.store.mark_sent(package_id, now(), false)
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn txid_display_is_reversed() {
        let display = "249c30ab2929f0451bd264ab7dadf8501a39ba1543a715bf30d15bca925e727e";
        let bytes = txid_bytes(display).unwrap_or_default();
        assert_eq!(TxId::from_bytes(bytes).to_string(), display);
        assert!(txid_bytes("zz").is_none());
    }
}
