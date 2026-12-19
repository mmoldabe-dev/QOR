//! Реализация ZcashService (api/proto/zcash/v1/zcash.proto).
//!
//! В логи не попадают group_public_package, ufvk, commitments и доли подписи.

use std::collections::{BTreeMap, BTreeSet};
use std::pin::Pin;
use std::sync::Arc;
use std::sync::atomic::Ordering;
use std::time::Duration;

use prost::Message;
use qor_frost::wire::{
    Commitments, GroupPublicPackage, SignatureShares, SigningPackage, encode_payload,
};
use tokio::sync::{Mutex, mpsc};
use tokio_stream::Stream;
use tokio_stream::wrappers::ReceiverStream;
use tonic::transport::Channel;
use tonic::{Code, Request, Response, Status};
use zcash_client_sqlite::AccountUuid;
use zcash_keys::keys::UnifiedFullViewingKey;
use zcash_protocol::value::Zatoshis;
use zip32::DiversifierIndex;

use crate::chain::{self, Client};
use crate::error::{SvcError, SvcResult};
use crate::pb::zcash_service_server::ZcashService;
use crate::pb::*;
use crate::store::{Fund, OperationalWallet, Package, PackageState, Signer};
use crate::wallet::{self, BuildError, NETWORK, Wallet};
use crate::worker::{Shared, now};

/// Не больше стольких получателей в одной транзакции.
const MAX_OUTPUTS: usize = 50;

pub struct Svc {
    shared: Arc<Shared>,
    wallet: Arc<Wallet>,
    channel: Channel,
    register_lock: Mutex<()>,
    /// Сборка пакетов по очереди: так повтор запроса не соберёт второй пакет.
    build_lock: Mutex<()>,
    /// Отмена и подпись по очереди: отменённый пакет нельзя отправить и наоборот.
    sign_lock: Mutex<()>,
}

fn fingerprint(msg: &impl Message) -> Vec<u8> {
    blake2b_simd::Params::new()
        .hash_length(32)
        .hash(&msg.encode_to_vec())
        .as_bytes()
        .to_vec()
}

fn digest(data: &[u8]) -> [u8; 32] {
    let mut out = [0u8; 32];
    out.copy_from_slice(
        blake2b_simd::Params::new()
            .hash_length(32)
            .personal(b"QOR_Commitment01")
            .hash(data)
            .as_bytes(),
    );
    out
}

fn require(value: &str, name: &str) -> SvcResult<()> {
    if value.trim().is_empty() {
        return Err(SvcError::invalid(format!("{name} не задан")));
    }
    Ok(())
}

fn decode<M: Message + Default>(bytes: &[u8]) -> SvcResult<M> {
    M::decode(bytes).map_err(SvcError::internal)
}

async fn blocking<T: Send + 'static>(
    f: impl FnOnce() -> SvcResult<T> + Send + 'static,
) -> SvcResult<T> {
    tokio::task::spawn_blocking(f)
        .await
        .map_err(SvcError::internal)?
}

fn account(fund: &Fund) -> AccountUuid {
    AccountUuid::from_uuid(uuid::Uuid::from_bytes(fund.account_uuid))
}

fn op_account(w: &OperationalWallet) -> AccountUuid {
    AccountUuid::from_uuid(uuid::Uuid::from_bytes(w.account_uuid))
}

type Outputs = Vec<(zcash_address::ZcashAddress, Zatoshis)>;

/// Получатели платежа и их общая сумма.
fn parse_outputs(outputs: &[Output]) -> SvcResult<(Outputs, u64)> {
    if outputs.is_empty() || outputs.len() > MAX_OUTPUTS {
        return Err(SvcError::invalid(format!(
            "получателей должно быть от 1 до {MAX_OUTPUTS}"
        )));
    }
    let mut parsed = Vec::with_capacity(outputs.len());
    let mut amount: u64 = 0;
    for o in outputs {
        let addr = wallet::parse_address(&o.address)?;
        let value = u64::try_from(o.amount_zat)
            .ok()
            .filter(|v| *v > 0)
            .and_then(|v| Zatoshis::from_u64(v).ok())
            .ok_or_else(|| SvcError::invalid("amount_zat должен быть положительным"))?;
        amount = amount
            .checked_add(value.into_u64())
            .ok_or_else(|| SvcError::invalid("сумма переполнена"))?;
        parsed.push((addr, value));
    }
    Ok((parsed, amount))
}

fn build_error(e: BuildError) -> SvcError {
    match e {
        BuildError::InsufficientFunds => SvcError::new(
            ErrorReason::InsufficientFunds,
            "не хватает подтверждённых средств",
        ),
        BuildError::Busy => busy(),
        BuildError::Syncing => SvcError::new(ErrorReason::WalletSyncing, "кошелёк догоняет сеть"),
        BuildError::Other(e) => e,
    }
}

fn lock_owner(package_id: &str) -> [u8; 32] {
    let mut out = [0u8; 32];
    out.copy_from_slice(
        blake2b_simd::Params::new()
            .hash_length(32)
            .personal(b"QOR_PackageLock1")
            .hash(package_id.as_bytes())
            .as_bytes(),
    );
    out
}

fn busy() -> SvcError {
    SvcError::Reason {
        code: Code::Unavailable,
        reason: ErrorReason::Unspecified,
        message: "ноты заняты другим пакетом, повторите".into(),
        member_ids: Vec::new(),
    }
}

impl Svc {
    pub fn new(shared: Arc<Shared>, wallet: Arc<Wallet>, channel: Channel) -> Self {
        Self {
            shared,
            wallet,
            channel,
            register_lock: Mutex::new(()),
            build_lock: Mutex::new(()),
            sign_lock: Mutex::new(()),
        }
    }

    fn finish<T>(&self, method: &'static str, r: SvcResult<T>) -> Result<Response<T>, Status> {
        let code = match &r {
            Ok(_) => Code::Ok,
            Err(e) => e.code(),
        };
        self.shared
            .metrics
            .grpc_requests
            .with_label_values(&[method, &format!("{code:?}")])
            .inc();
        match &r {
            Err(SvcError::Internal(msg)) => {
                tracing::error!(method, error = %msg, "внутренняя ошибка")
            }
            Err(e) => tracing::info!(method, code = ?code, error = %e, "запрос отклонён"),
            Ok(_) => {}
        }
        r.map(Response::new).map_err(Into::into)
    }

    fn client(&self) -> Client {
        Client::new(self.channel.clone())
    }

    fn tip(&self) -> u32 {
        self.shared.tip.load(Ordering::Relaxed)
    }

    /// Выбирать ноты можно только в кошельке, догнавшем сеть.
    async fn require_synced(&self) -> SvcResult<()> {
        let wallet = self.wallet.clone();
        let synced = blocking(move || wallet.heights()).await?;
        match synced {
            Some((scanned, _)) if scanned + 1 >= self.tip() && self.tip() > 0 => Ok(()),
            _ => Err(SvcError::new(
                ErrorReason::WalletSyncing,
                "кошелёк догоняет сеть",
            )),
        }
    }

    fn operational_seed(&self) -> SvcResult<crate::config::Seed> {
        self.shared.cfg.operational_seed.clone().ok_or_else(|| {
            SvcError::new(
                ErrorReason::OperationalWalletDisabled,
                "операционные кошельки выключены",
            )
        })
    }

    fn require_operational(&self, fund_id: &str) -> SvcResult<OperationalWallet> {
        self.shared
            .store
            .operational_wallet(fund_id)?
            .ok_or_else(|| {
                SvcError::new(
                    ErrorReason::OperationalWalletNotFound,
                    "операционный кошелёк не заведён",
                )
            })
    }

    async fn unlock(&self, proposal: Vec<u8>, owner: [u8; 32]) {
        let wallet = self.wallet.clone();
        if let Err(e) = blocking(move || wallet.unlock(&proposal, owner)).await {
            tracing::warn!(error = %e, "ноты не разблокированы, освободятся по сроку");
        }
    }

    async fn register(
        &self,
        req: RegisterFundWalletRequest,
    ) -> SvcResult<RegisterFundWalletResponse> {
        const M: &str = "RegisterFundWallet";
        require(&req.request_id, "request_id")?;
        require(&req.fund_id, "fund_id")?;
        let store = &self.shared.store;
        let fp = fingerprint(&req);
        let _guard = self.register_lock.lock().await;
        if let Some(resp) = store.stored_response(M, &req.request_id, &fp)? {
            return decode(&resp);
        }

        let gpp = GroupPublicPackage::decode(&req.group_public_package)
            .map_err(|e| SvcError::invalid(format!("group_public_package: {e}")))?;
        let mut signers = Vec::with_capacity(req.signers.len());
        let mut members = BTreeSet::new();
        for s in &req.signers {
            require(&s.member_id, "member_id")?;
            let id = u8::try_from(s.frost_identifier)
                .ok()
                .filter(|id| *id > 0)
                .ok_or_else(|| SvcError::invalid("frost_identifier вне 1..255"))?;
            if !members.insert(s.member_id.clone()) {
                return Err(SvcError::invalid("member_id повторяется"));
            }
            signers.push(Signer {
                member_id: s.member_id.clone(),
                frost_identifier: id,
            });
        }
        signers.sort_by_key(|s| s.frost_identifier);
        let ids: Vec<u8> = signers.iter().map(|s| s.frost_identifier).collect();
        if ids
            != gpp
                .signer_ids()
                .map_err(|e| SvcError::invalid(e.to_string()))?
        {
            return Err(SvcError::invalid(
                "подписанты не совпадают с участниками DKG",
            ));
        }
        if req.threshold == 0 || req.threshold as usize > signers.len() {
            return Err(SvcError::invalid("threshold вне 1..числа подписантов"));
        }
        if gpp
            .threshold()
            .is_some_and(|t| u32::from(t) != req.threshold)
        {
            return Err(SvcError::invalid("threshold не совпадает с DKG"));
        }

        if let Some(f) = store.fund(&req.fund_id)? {
            let same = f.group_package == req.group_public_package
                && f.threshold == req.threshold
                && store.signers(&f.fund_id)? == signers
                && req.birthday_height.is_none_or(|h| h == f.birthday_height);
            if !same {
                return Err(SvcError::new(
                    ErrorReason::RequestConflict,
                    "фонд уже заведён с другими данными",
                ));
            }
            let resp = RegisterFundWalletResponse {
                address: f.address,
                ufvk: f.ufvk,
                birthday_height: f.birthday_height,
            };
            store.save_response(M, &req.request_id, &fp, &resp.encode_to_vec())?;
            return Ok(resp);
        }

        let fvk = gpp.fvk().map_err(|e| SvcError::invalid(e.to_string()))?;
        let ufvk = UnifiedFullViewingKey::from_orchard_fvk(fvk)
            .map_err(|e| SvcError::internal(format!("ufvk: {e:?}")))?;
        let ufvk_str = ufvk
            .encode(&NETWORK)
            .map_err(|e| SvcError::internal(format!("ufvk encode: {e:?}")))?;
        let mut client = self.client();
        let birthday_height = match req.birthday_height {
            Some(h) => h,
            // Средства придут только после регистрации, поэтому сканировать с недавней высоты.
            None => chain::tip(&mut client).await?.saturating_sub(9),
        };
        let birthday = chain::birthday(&mut client, birthday_height).await?;
        let wallet = self.wallet.clone();
        let fund_id = req.fund_id.clone();
        let (account, address) = blocking(move || {
            let acc = wallet.import(&fund_id, &ufvk, &birthday)?;
            let addr = wallet.address(acc, DiversifierIndex::new())?;
            Ok((acc, addr))
        })
        .await?;
        let fund = Fund {
            fund_id: req.fund_id.clone(),
            account_uuid: *account.expose_uuid().as_bytes(),
            group_package: req.group_public_package.clone(),
            threshold: req.threshold,
            birthday_height,
            address: address.clone(),
            ufvk: ufvk_str.clone(),
        };
        store.insert_fund(&fund, &signers)?;
        tracing::info!(fund_id = %req.fund_id, birthday_height, signers = signers.len(), threshold = req.threshold, "фонд заведён");
        self.shared.wake.notify_one();
        let resp = RegisterFundWalletResponse {
            address,
            ufvk: ufvk_str,
            birthday_height,
        };
        store.save_response(M, &req.request_id, &fp, &resp.encode_to_vec())?;
        Ok(resp)
    }

    async fn member_address(
        &self,
        req: GetMemberAddressRequest,
    ) -> SvcResult<GetMemberAddressResponse> {
        require(&req.fund_id, "fund_id")?;
        require(&req.member_id, "member_id")?;
        let store = &self.shared.store;
        let fund = store.require_fund(&req.fund_id)?;
        if let Some(address) = store.member_address(&req.fund_id, &req.member_id)? {
            return Ok(GetMemberAddressResponse { address });
        }
        let wallet = self.wallet.clone();
        let index = wallet::member_index(&req.fund_id, &req.member_id);
        let acc = account(&fund);
        let address = blocking(move || wallet.address(acc, index)).await?;
        store.save_member_address(&req.fund_id, &req.member_id, &address)?;
        Ok(GetMemberAddressResponse { address })
    }

    async fn balance(&self, req: GetBalanceRequest) -> SvcResult<GetBalanceResponse> {
        require(&req.fund_id, "fund_id")?;
        let fund = self.shared.store.require_fund(&req.fund_id)?;
        let acc = if req.operational {
            op_account(&self.require_operational(&req.fund_id)?)
        } else {
            account(&fund)
        };
        let wallet = self.wallet.clone();
        let b = blocking(move || wallet.balance(acc))
            .await?
            .ok_or_else(|| {
                SvcError::new(ErrorReason::WalletSyncing, "кошелёк ещё не синхронизирован")
            })?;
        let zat = |v: u64| i64::try_from(v).map_err(|_| SvcError::internal("сумма вне i64"));
        Ok(GetBalanceResponse {
            confirmed_zat: zat(b.confirmed)?,
            pending_incoming_zat: zat(b.pending_incoming)?,
            pending_change_zat: zat(b.pending_change)?,
            synced_height: b.synced_height,
        })
    }

    async fn build_package(
        &self,
        req: BuildSigningPackageRequest,
    ) -> SvcResult<BuildSigningPackageResponse> {
        const M: &str = "BuildSigningPackage";
        require(&req.request_id, "request_id")?;
        require(&req.fund_id, "fund_id")?;
        let store = self.shared.store.clone();
        let fp = fingerprint(&req);
        let _guard = self.build_lock.lock().await;
        if let Some(resp) = store.stored_response(M, &req.request_id, &fp)? {
            return decode(&resp);
        }
        let fund = store.require_fund(&req.fund_id)?;
        let gpp = GroupPublicPackage::decode(&fund.group_package).map_err(SvcError::internal)?;

        let (outputs, amount) = parse_outputs(&req.outputs)?;
        if req.max_fee_zat < 0 {
            return Err(SvcError::invalid("max_fee_zat отрицательный"));
        }

        // Commitments: ровно threshold разных подписантов фонда.
        if req.commitments.len() != fund.threshold as usize {
            return Err(SvcError::invalid("нужно ровно threshold commitments"));
        }
        let fund_signers: BTreeMap<String, u8> = store
            .signers(&fund.fund_id)?
            .into_iter()
            .map(|s| (s.member_id, s.frost_identifier))
            .collect();
        let mut by_id = BTreeMap::new();
        let mut package_signers = Vec::new();
        let mut digests = Vec::new();
        for c in &req.commitments {
            let id = *fund_signers.get(&c.member_id).ok_or_else(|| {
                SvcError::invalid("commitment не от подписанта фонда")
                    .with_members(vec![c.member_id.clone()])
            })?;
            let parsed = Commitments::decode(&c.data).map_err(|_| {
                SvcError::new(ErrorReason::InvalidCommitment, "commitment не разобран")
                    .with_members(vec![c.member_id.clone()])
            })?;
            if by_id.insert(id, parsed).is_some() {
                return Err(SvcError::invalid("подписант повторяется")
                    .with_members(vec![c.member_id.clone()]));
            }
            package_signers.push(Signer {
                member_id: c.member_id.clone(),
                frost_identifier: id,
            });
            digests.push(digest(&c.data));
        }
        let reused = store.used_commitments(&digests)?;
        if !reused.is_empty() {
            let ids = reused
                .iter()
                .filter_map(|i| req.commitments.get(*i).map(|c| c.member_id.clone()))
                .collect();
            return Err(
                SvcError::new(ErrorReason::CommitmentReused, "commitment уже использован")
                    .with_members(ids),
            );
        }

        self.require_synced().await?;

        let package_id = uuid::Uuid::new_v4().to_string();
        let owner = lock_owner(&package_id);
        let wallet = self.wallet.clone();
        let acc = account(&fund);
        let built =
            blocking(move || Ok(wallet.build(acc, &outputs, owner).map_err(build_error))).await??;
        let proposal = built.proposal.clone();
        if built.fee > req.max_fee_zat as u64 {
            self.unlock(proposal, owner).await;
            return Err(SvcError::new(
                ErrorReason::FeeLimitExceeded,
                format!("комиссия {} больше предела", built.fee),
            ));
        }
        if built.notes > qor_frost::MAX_SPENDS {
            self.unlock(proposal, owner).await;
            return Err(SvcError::new(
                ErrorReason::TooManyNotes,
                format!("нужно {} нот, предел 16", built.notes),
            ));
        }

        let started = std::time::Instant::now();
        let proven = blocking(move || {
            let pczt = wallet::prove(built.pczt)?;
            let (pczt, spends) = wallet::spends_to_sign(pczt)?;
            let bytes = pczt
                .serialize()
                .map_err(|e| SvcError::internal(format!("pczt serialize: {e:?}")))?;
            Ok((bytes, spends, built.fee, built.expiry_height))
        })
        .await;
        let (pczt_bytes, spends, fee, expiry_height) = match proven {
            Ok(v) => v,
            Err(e) => {
                self.unlock(proposal, owner).await;
                return Err(e);
            }
        };
        tracing::info!(fund_id = %fund.fund_id, package_id, spends = spends.len(), fee, ms = started.elapsed().as_millis() as u64, "транзакция собрана");

        let actions: Vec<u16> = spends.iter().map(|(i, _)| *i).collect();
        let package = match SigningPackage::new(gpp.ak, actions, &by_id).and_then(|p| p.encode()) {
            Ok(p) => p,
            Err(e) => {
                self.unlock(proposal, owner).await;
                return Err(SvcError::internal(e));
            }
        };
        let fee_zat = i64::try_from(fee).map_err(SvcError::internal)?;
        let record = Package {
            package_id: package_id.clone(),
            fund_id: fund.fund_id.clone(),
            state: PackageState::Built,
            pczt: pczt_bytes.clone(),
            proposal: proposal.clone(),
            lock_owner: owner,
            package: package.clone(),
            fee_zat,
            amount_zat: i64::try_from(amount).map_err(SvcError::internal)?,
            expiry_height,
            txid: None,
            raw_tx: None,
            mined_height: None,
            last_sent_at: None,
            signers: package_signers,
            operational: false,
        };
        if !store.insert_package(&record, &digests)? {
            self.unlock(proposal, owner).await;
            return Err(SvcError::new(
                ErrorReason::CommitmentReused,
                "commitment уже использован",
            ));
        }
        let resp = BuildSigningPackageResponse {
            package_id,
            package,
            verification_payload: encode_payload(&pczt_bytes),
            fee_zat,
            expiry_height,
        };
        store.save_response(M, &req.request_id, &fp, &resp.encode_to_vec())?;
        Ok(resp)
    }

    fn fund_package(&self, fund_id: &str, package_id: &str) -> SvcResult<Package> {
        require(fund_id, "fund_id")?;
        require(package_id, "package_id")?;
        self.shared
            .store
            .package(package_id)?
            .filter(|p| p.fund_id == fund_id)
            .ok_or_else(|| SvcError::new(ErrorReason::PackageNotFound, "пакет не найден"))
    }

    async fn cancel(
        &self,
        req: CancelSigningPackageRequest,
    ) -> SvcResult<CancelSigningPackageResponse> {
        let _guard = self.sign_lock.lock().await;
        let p = self.fund_package(&req.fund_id, &req.package_id)?;
        match p.state {
            PackageState::Built => {
                if self.shared.store.transition(
                    &p.package_id,
                    PackageState::Built,
                    PackageState::Cancelled,
                )? {
                    self.unlock(p.proposal, p.lock_owner).await;
                    tracing::info!(fund_id = %p.fund_id, package_id = %p.package_id, "пакет отменён");
                }
                Ok(CancelSigningPackageResponse {})
            }
            PackageState::Cancelled | PackageState::Expired => Ok(CancelSigningPackageResponse {}),
            _ => Err(SvcError::new(
                ErrorReason::PackageAlreadySubmitted,
                "транзакция пакета уже подписана",
            )),
        }
    }

    async fn send(&self, p: &Package, txid: &str, raw: &[u8]) {
        let mut client = self.client();
        let (label, accepted) = match chain::send(&mut client, raw).await {
            Ok(Ok(())) => ("ok", true),
            Ok(Err(r)) => {
                tracing::warn!(fund_id = %p.fund_id, txid, code = r.code, message = %r.message, "сеть не приняла транзакцию, повторим");
                ("rejected", false)
            }
            Err(_) => ("unavailable", false),
        };
        self.shared
            .metrics
            .broadcasts
            .with_label_values(&[label])
            .inc();
        if let Err(e) = self.shared.store.mark_sent(&p.package_id, now(), accepted) {
            tracing::warn!(error = %e, "попытка отправки не записана");
        }
    }

    async fn aggregate(
        &self,
        req: AggregateAndBroadcastRequest,
    ) -> SvcResult<AggregateAndBroadcastResponse> {
        const M: &str = "AggregateAndBroadcast";
        require(&req.request_id, "request_id")?;
        let store = self.shared.store.clone();
        let fp = fingerprint(&req);
        let _guard = self.sign_lock.lock().await;
        if let Some(resp) = store.stored_response(M, &req.request_id, &fp)? {
            return decode(&resp);
        }
        let p = self.fund_package(&req.fund_id, &req.package_id)?;
        let done = |txid: String| -> SvcResult<AggregateAndBroadcastResponse> {
            let resp = AggregateAndBroadcastResponse { txid };
            store.save_response(M, &req.request_id, &fp, &resp.encode_to_vec())?;
            Ok(resp)
        };
        match p.state {
            PackageState::Built => {}
            // Подписана раньше: отправляем ту же транзакцию, а не новую.
            PackageState::Signed => {
                if let (Some(txid), Some(raw)) = (&p.txid, &p.raw_tx) {
                    self.send(&p, txid, raw).await;
                    return done(txid.clone());
                }
                return Err(SvcError::internal("подписанный пакет без транзакции"));
            }
            PackageState::Broadcast | PackageState::Confirmed | PackageState::Failed => {
                return done(
                    p.txid
                        .clone()
                        .ok_or_else(|| SvcError::internal("пакет без txid"))?,
                );
            }
            PackageState::Cancelled | PackageState::Expired => {
                return Err(SvcError::new(ErrorReason::PackageClosed, "пакет закрыт"));
            }
        }
        if self.tip() >= p.expiry_height {
            store.transition(&p.package_id, PackageState::Built, PackageState::Expired)?;
            return Err(SvcError::new(
                ErrorReason::PackageClosed,
                "срок транзакции истёк",
            ));
        }

        let expected: BTreeMap<&str, u8> = p
            .signers
            .iter()
            .map(|s| (s.member_id.as_str(), s.frost_identifier))
            .collect();
        let mut shares = BTreeMap::new();
        for s in &req.shares {
            let id = *expected.get(s.member_id.as_str()).ok_or_else(|| {
                SvcError::invalid("доля не от подписанта пакета")
                    .with_members(vec![s.member_id.clone()])
            })?;
            let parsed = SignatureShares::decode(&s.data).map_err(|_| {
                SvcError::new(ErrorReason::InvalidSignatureShare, "доля не разобрана")
                    .with_members(vec![s.member_id.clone()])
            })?;
            if shares.insert(id, parsed).is_some() {
                return Err(SvcError::invalid("подписант повторяется")
                    .with_members(vec![s.member_id.clone()]));
            }
        }
        if shares.len() != expected.len() {
            let missing = p
                .signers
                .iter()
                .filter(|s| !shares.contains_key(&s.frost_identifier))
                .map(|s| s.member_id.clone())
                .collect();
            return Err(
                SvcError::invalid("нужны доли всех подписантов пакета").with_members(missing)
            );
        }

        let fund = store.require_fund(&p.fund_id)?;
        let gpp = GroupPublicPackage::decode(&fund.group_package).map_err(SvcError::internal)?;
        let package = SigningPackage::decode(&p.package).map_err(SvcError::internal)?;
        let pczt =
            pczt::Pczt::parse(&p.pczt).map_err(|e| SvcError::internal(format!("pczt: {e:?}")))?;
        let (pczt, spends) = blocking(move || wallet::spends_to_sign(pczt)).await?;
        if spends
            .iter()
            .map(|(i, _)| *i)
            .ne(package.actions.iter().copied())
        {
            return Err(SvcError::internal("траты PCZT не совпадают с пакетом"));
        }
        let spend_list: Vec<_> = spends.iter().map(|(_, s)| *s).collect();
        let sigs = qor_frost::sign::aggregate(&gpp.public, &package, &shares, &spend_list)
            .map_err(|e| match e {
                qor_frost::Error::InvalidShares(ids) => {
                    let members = p
                        .signers
                        .iter()
                        .filter(|s| ids.contains(&s.frost_identifier))
                        .map(|s| s.member_id.clone())
                        .collect();
                    SvcError::new(
                        ErrorReason::InvalidSignatureShare,
                        "доли подписи не прошли проверку",
                    )
                    .with_members(members)
                }
                other => SvcError::internal(other),
            })?;
        let signed: Vec<(u16, [u8; 64])> = package.actions.iter().copied().zip(sigs).collect();

        let wallet = self.wallet.clone();
        let (txid, raw) = blocking(move || {
            let pczt = wallet::apply_signatures(pczt, &signed)?;
            wallet.store_signed(pczt)
        })
        .await?;
        let txid = txid.to_string();
        store.mark_signed(&p.package_id, &txid, &raw)?;
        tracing::info!(fund_id = %p.fund_id, package_id = %p.package_id, txid, "транзакция подписана");
        // Дальше доставку берёт на себя сервис: при сбое фоновый цикл повторит отправку,
        // а итог придёт событием tx.confirmed или tx.failed.
        self.send(&p, &txid, &raw).await;
        done(txid)
    }

    async fn register_operational(
        &self,
        req: RegisterOperationalWalletRequest,
    ) -> SvcResult<RegisterOperationalWalletResponse> {
        require(&req.fund_id, "fund_id")?;
        let seed = self.operational_seed()?;
        let store = &self.shared.store;
        store.require_fund(&req.fund_id)?;
        let _guard = self.register_lock.lock().await;
        if let Some(w) = store.operational_wallet(&req.fund_id)? {
            if req.birthday_height.is_some_and(|h| h != w.birthday_height) {
                return Err(SvcError::new(
                    ErrorReason::RequestConflict,
                    "кошелёк уже заведён с другой высотой",
                ));
            }
            return Ok(RegisterOperationalWalletResponse {
                address: w.address,
                birthday_height: w.birthday_height,
            });
        }

        let index = wallet::operational_account(&req.fund_id)?;
        let sk = wallet::operational_key(seed.expose(), index)?;
        let ufvk = wallet::operational_ufvk(&sk)?;
        drop(sk);
        let mut client = self.client();
        let birthday_height = match req.birthday_height {
            Some(h) => h,
            None => chain::tip(&mut client).await?.saturating_sub(9),
        };
        let birthday = chain::birthday(&mut client, birthday_height).await?;
        let wallet = self.wallet.clone();
        let name = format!("{}/operational", req.fund_id);
        let (account, address) = blocking(move || {
            let acc = wallet.import(&name, &ufvk, &birthday)?;
            let addr = wallet.address(acc, DiversifierIndex::new())?;
            Ok((acc, addr))
        })
        .await?;
        let w = OperationalWallet {
            fund_id: req.fund_id.clone(),
            account_uuid: *account.expose_uuid().as_bytes(),
            account_index: u32::from(index),
            birthday_height,
            address: address.clone(),
        };
        store.insert_operational_wallet(&w)?;
        tracing::info!(fund_id = %req.fund_id, birthday_height, "операционный кошелёк заведён");
        self.shared.wake.notify_one();
        Ok(RegisterOperationalWalletResponse {
            address,
            birthday_height,
        })
    }

    async fn send_operational(
        &self,
        req: SendFromOperationalWalletRequest,
    ) -> SvcResult<SendFromOperationalWalletResponse> {
        const M: &str = "SendFromOperationalWallet";
        require(&req.request_id, "request_id")?;
        require(&req.fund_id, "fund_id")?;
        let seed = self.operational_seed()?;
        let store = self.shared.store.clone();
        let fp = fingerprint(&req);
        let _guard = self.build_lock.lock().await;
        if let Some(resp) = store.stored_response(M, &req.request_id, &fp)? {
            return decode(&resp);
        }
        let w = self.require_operational(&req.fund_id)?;
        let (outputs, amount) = parse_outputs(&req.outputs)?;
        if req.max_fee_zat < 0 {
            return Err(SvcError::invalid("max_fee_zat отрицательный"));
        }
        self.require_synced().await?;

        let package_id = uuid::Uuid::new_v4().to_string();
        let owner = lock_owner(&package_id);
        let wallet = self.wallet.clone();
        let acc = op_account(&w);
        let built =
            blocking(move || Ok(wallet.build(acc, &outputs, owner).map_err(build_error))).await??;
        let proposal = built.proposal.clone();
        if built.fee > req.max_fee_zat as u64 {
            self.unlock(proposal, owner).await;
            return Err(SvcError::new(
                ErrorReason::FeeLimitExceeded,
                format!("комиссия {} больше предела", built.fee),
            ));
        }

        let fee_zat = i64::try_from(built.fee).map_err(SvcError::internal)?;
        let expiry_height = built.expiry_height;
        let index = zip32::AccountId::try_from(w.account_index)
            .map_err(|_| SvcError::internal("номер счёта вне ZIP 32"))?;
        let started = std::time::Instant::now();
        let signed = blocking(move || {
            let pczt = wallet::prove(built.pczt)?;
            let sk = wallet::operational_key(seed.expose(), index)?;
            let pczt = wallet::sign_with_key(pczt, &sk)?;
            drop(sk);
            let bytes = pczt
                .clone()
                .serialize()
                .map_err(|e| SvcError::internal(format!("pczt serialize: {e:?}")))?;
            Ok((pczt, bytes))
        })
        .await;
        let (pczt, pczt_bytes) = match signed {
            Ok(v) => v,
            Err(e) => {
                self.unlock(proposal, owner).await;
                return Err(e);
            }
        };
        let record = Package {
            package_id: package_id.clone(),
            fund_id: w.fund_id.clone(),
            state: PackageState::Built,
            pczt: pczt_bytes,
            proposal: proposal.clone(),
            lock_owner: owner,
            package: Vec::new(),
            fee_zat,
            amount_zat: i64::try_from(amount).map_err(SvcError::internal)?,
            expiry_height,
            txid: None,
            raw_tx: None,
            mined_height: None,
            last_sent_at: None,
            signers: Vec::new(),
            operational: true,
        };
        if let Err(e) = store.insert_package(&record, &[]) {
            self.unlock(proposal, owner).await;
            return Err(e);
        }
        let wallet = self.wallet.clone();
        let (txid, raw) = match blocking(move || wallet.store_signed(pczt)).await {
            Ok(v) => v,
            Err(e) => {
                // Транзакция не сохранилась и не уйдёт: ноты сразу свободны для повтора.
                if store.transition(&package_id, PackageState::Built, PackageState::Cancelled)? {
                    self.unlock(proposal, owner).await;
                }
                return Err(e);
            }
        };
        let txid = txid.to_string();
        store.mark_signed(&package_id, &txid, &raw)?;
        tracing::info!(fund_id = %w.fund_id, package_id, txid, fee = fee_zat, ms = started.elapsed().as_millis() as u64, "платёж операционного кошелька подписан");
        let resp = SendFromOperationalWalletResponse { txid, fee_zat };
        store.save_response(M, &req.request_id, &fp, &resp.encode_to_vec())?;
        self.send(&record, &resp.txid, &raw).await;
        Ok(resp)
    }

    async fn status(
        &self,
        req: GetTransactionStatusRequest,
    ) -> SvcResult<GetTransactionStatusResponse> {
        require(&req.txid, "txid")?;
        let p = self
            .shared
            .store
            .package_by_txid(&req.txid.to_lowercase())?
            .ok_or_else(|| {
                SvcError::new(ErrorReason::TransactionNotFound, "транзакция не найдена")
            })?;
        let confirmations = p
            .mined_height
            .map(|h| (self.tip() + 1).saturating_sub(h))
            .unwrap_or(0);
        let (state, failure_reason) = match p.state {
            PackageState::Confirmed => (
                TransactionState::Confirmed,
                TransactionFailureReason::Unspecified,
            ),
            PackageState::Failed => (TransactionState::Failed, TransactionFailureReason::Expired),
            _ => (
                TransactionState::Broadcast,
                TransactionFailureReason::Unspecified,
            ),
        };
        Ok(GetTransactionStatusResponse {
            state: state as i32,
            confirmations,
            failure_reason: failure_reason as i32,
        })
    }
}

type EventStream = Pin<Box<dyn Stream<Item = Result<WatchTransactionsResponse, Status>> + Send>>;

#[tonic::async_trait]
impl ZcashService for Svc {
    async fn register_fund_wallet(
        &self,
        request: Request<RegisterFundWalletRequest>,
    ) -> Result<Response<RegisterFundWalletResponse>, Status> {
        let r = self.register(request.into_inner()).await;
        self.finish("RegisterFundWallet", r)
    }

    async fn get_member_address(
        &self,
        request: Request<GetMemberAddressRequest>,
    ) -> Result<Response<GetMemberAddressResponse>, Status> {
        let r = self.member_address(request.into_inner()).await;
        self.finish("GetMemberAddress", r)
    }

    async fn get_balance(
        &self,
        request: Request<GetBalanceRequest>,
    ) -> Result<Response<GetBalanceResponse>, Status> {
        let r = self.balance(request.into_inner()).await;
        self.finish("GetBalance", r)
    }

    type WatchTransactionsStream = EventStream;

    async fn watch_transactions(
        &self,
        request: Request<WatchTransactionsRequest>,
    ) -> Result<Response<Self::WatchTransactionsStream>, Status> {
        let req = request.into_inner();
        let after = if req.after_cursor.is_empty() {
            Ok(0)
        } else {
            req.after_cursor
                .parse::<i64>()
                .map_err(|_| SvcError::invalid("cursor не разобран"))
        };
        let after = match after {
            Ok(a) => a,
            Err(e) => return self.finish("WatchTransactions", Err(e)),
        };
        let (tx, rx) = mpsc::channel(64);
        let shared = self.shared.clone();
        tokio::spawn(async move {
            let mut cursor = after;
            loop {
                // Подписка до чтения: событие между чтением и ожиданием не потеряется.
                let notified = shared.events.notified();
                tokio::pin!(notified);
                notified.as_mut().enable();
                match shared.store.events_after(cursor, 500) {
                    Ok(events) if !events.is_empty() => {
                        for e in events {
                            cursor = e.cursor.parse().unwrap_or(cursor);
                            if tx
                                .send(Ok(WatchTransactionsResponse { event: Some(e) }))
                                .await
                                .is_err()
                            {
                                return;
                            }
                        }
                        continue;
                    }
                    Ok(_) => {}
                    Err(e) => {
                        let _ = tx.send(Err(e.into())).await;
                        return;
                    }
                }
                tokio::select! {
                    _ = &mut notified => {}
                    _ = tokio::time::sleep(Duration::from_secs(30)) => {}
                    _ = tx.closed() => return,
                }
            }
        });
        let stream: EventStream = Box::pin(ReceiverStream::new(rx));
        self.finish("WatchTransactions", Ok(stream))
    }

    async fn validate_address(
        &self,
        request: Request<ValidateAddressRequest>,
    ) -> Result<Response<ValidateAddressResponse>, Status> {
        let status = wallet::validate_address(&request.into_inner().address);
        self.finish(
            "ValidateAddress",
            Ok(ValidateAddressResponse {
                status: status as i32,
            }),
        )
    }

    async fn build_signing_package(
        &self,
        request: Request<BuildSigningPackageRequest>,
    ) -> Result<Response<BuildSigningPackageResponse>, Status> {
        let r = self.build_package(request.into_inner()).await;
        self.finish("BuildSigningPackage", r)
    }

    async fn cancel_signing_package(
        &self,
        request: Request<CancelSigningPackageRequest>,
    ) -> Result<Response<CancelSigningPackageResponse>, Status> {
        let r = self.cancel(request.into_inner()).await;
        self.finish("CancelSigningPackage", r)
    }

    async fn aggregate_and_broadcast(
        &self,
        request: Request<AggregateAndBroadcastRequest>,
    ) -> Result<Response<AggregateAndBroadcastResponse>, Status> {
        let r = self.aggregate(request.into_inner()).await;
        self.finish("AggregateAndBroadcast", r)
    }

    async fn get_transaction_status(
        &self,
        request: Request<GetTransactionStatusRequest>,
    ) -> Result<Response<GetTransactionStatusResponse>, Status> {
        let r = self.status(request.into_inner()).await;
        self.finish("GetTransactionStatus", r)
    }

    async fn register_operational_wallet(
        &self,
        request: Request<RegisterOperationalWalletRequest>,
    ) -> Result<Response<RegisterOperationalWalletResponse>, Status> {
        let r = self.register_operational(request.into_inner()).await;
        self.finish("RegisterOperationalWallet", r)
    }

    async fn send_from_operational_wallet(
        &self,
        request: Request<SendFromOperationalWalletRequest>,
    ) -> Result<Response<SendFromOperationalWalletResponse>, Status> {
        let r = self.send_operational(request.into_inner()).await;
        self.finish("SendFromOperationalWallet", r)
    }
}
