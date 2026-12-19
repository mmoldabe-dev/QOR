//! Кошелёк фондов на zcash_client_sqlite. Один файл wallet.sqlite, у каждого фонда
//! свой счёт, импортированный только с ключом просмотра: тратить сервис не может.
//! Исключение: операционные кошельки для лимитов, их ключ выводится из сида сервиса.

use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::{Mutex, OnceLock};
use std::time::Duration;

use orchard::circuit::VerifyingKey;
use rand::rngs::SysRng;
use rand_core::UnwrapErr;
use zcash_address::ZcashAddress;
use zcash_client_backend::data_api::locking::{LockOwner, LockRequest};
use zcash_client_backend::data_api::wallet::input_selection::{GreedyInputSelector, SpendPolicy};
use zcash_client_backend::data_api::wallet::{
    ConfirmationsPolicy, create_pczt_from_proposal, extract_and_store_transaction_from_pczt,
    propose_transfer, unlock_proposal_inputs,
};
use zcash_client_backend::data_api::{
    Account as _, AccountBirthday, AccountPurpose, WalletRead, WalletWrite,
};
use zcash_client_backend::fees::standard::SingleOutputChangeStrategy;
use zcash_client_backend::fees::{DustOutputPolicy, StandardFeeRule};
use zcash_client_backend::proposal::{MaxTransactionSize, Proposal};
use zcash_client_backend::util::SystemClock;
use zcash_client_backend::wallet::OvkPolicy;
use zcash_client_backend::zip321::{Payment, TransactionRequest};
use zcash_client_sqlite::{AccountUuid, ReceivedNoteId, WalletDb};
use zcash_keys::address::Address;
use zcash_keys::keys::{UnifiedAddressRequest, UnifiedFullViewingKey};
use zcash_primitives::transaction::TxId;
use zcash_primitives::transaction::builder::BundlePadding;
use zcash_protocol::ShieldedPool;
use zcash_protocol::consensus::{BranchId, Network, NetworkConstants as _, Parameters as _};
use zcash_protocol::value::Zatoshis;
use zip32::DiversifierIndex;

use crate::error::{SvcError, SvcResult};
use crate::pb::{AddressStatus, ErrorReason};

pub const NETWORK: Network = Network::TestNetwork;
/// Срок жизни транзакции по ZIP 218: высота сборки + 40. Библиотека ставит +120 (~50 мин).
/// Ноты держим чуть дольше срока, чтобы их не выбрал другой пакет, пока этот ещё может уйти.
const LOCK_BLOCKS: u32 = 125;

pub type Db = WalletDb<rusqlite::Connection, Network, SystemClock, UnwrapErr<SysRng>>;

pub fn open_db(path: &Path) -> SvcResult<Db> {
    let conn = rusqlite::Connection::open(path)?;
    conn.busy_timeout(Duration::from_secs(60))?;
    conn.pragma_update(None, "journal_mode", "WAL")?;
    // Библиотека ждёт модуль массивов SQLite (так делает и WalletDb::for_path).
    rusqlite::vtab::array::load_module(&conn)?;
    Ok(WalletDb::from_connection(
        conn,
        NETWORK,
        SystemClock,
        UnwrapErr(SysRng),
    ))
}

fn lib_err(what: &str, e: impl std::fmt::Display) -> SvcError {
    SvcError::internal(format!("{what}: {e}"))
}

/// Баланс фонда, см. GetBalanceResponse.
#[derive(Debug, Clone, Copy, Default)]
pub struct Balance {
    pub confirmed: u64,
    pub pending_incoming: u64,
    pub pending_change: u64,
    pub synced_height: u32,
}

/// Собранная, но не подписанная транзакция.
pub struct Built {
    pub pczt: pczt::Pczt,
    pub proposal: Vec<u8>,
    pub fee: u64,
    pub notes: usize,
    pub expiry_height: u32,
}

pub enum BuildError {
    InsufficientFunds,
    /// Ноты успел заблокировать другой пакет: стоит повторить.
    Busy,
    Syncing,
    Other(SvcError),
}

impl From<SvcError> for BuildError {
    fn from(e: SvcError) -> Self {
        Self::Other(e)
    }
}

pub struct Wallet {
    path: PathBuf,
    db: Mutex<Db>,
}

impl Wallet {
    pub fn open(path: &Path) -> SvcResult<Self> {
        let mut db = open_db(path)?;
        zcash_client_sqlite::wallet::init::init_wallet_db(&mut db, None)
            .map_err(|e| lib_err("init_wallet_db", e))?;
        Ok(Self {
            path: path.to_path_buf(),
            db: Mutex::new(db),
        })
    }

    pub fn path(&self) -> &Path {
        &self.path
    }

    fn db(&self) -> SvcResult<std::sync::MutexGuard<'_, Db>> {
        self.db
            .lock()
            .map_err(|_| SvcError::internal("wallet mutex poisoned"))
    }

    /// Заводит счёт или возвращает существующий с тем же ключом (восстановление).
    pub fn import(
        &self,
        name: &str,
        ufvk: &UnifiedFullViewingKey,
        birthday: &AccountBirthday,
    ) -> SvcResult<AccountUuid> {
        let mut db = self.db()?;
        if let Some(acc) = db
            .get_account_for_ufvk(ufvk)
            .map_err(|e| lib_err("get_account_for_ufvk", e))?
        {
            return Ok(acc.id());
        }
        let acc = db
            .import_account_ufvk(
                name,
                ufvk,
                birthday,
                AccountPurpose::Spending { derivation: None },
                None,
            )
            .map_err(|e| lib_err("import_account_ufvk", e))?;
        Ok(acc.id())
    }

    /// Адрес фонда с заданным индексом. Кошелёк запоминает его, чтобы знать, куда пришли ноты.
    pub fn address(&self, account: AccountUuid, index: DiversifierIndex) -> SvcResult<String> {
        let mut db = self.db()?;
        let ua = db
            .get_address_for_index(account, index, UnifiedAddressRequest::ORCHARD)
            .map_err(|e| lib_err("get_address_for_index", e))?
            .ok_or_else(|| SvcError::internal("адрес для индекса не получен"))?;
        Ok(ua.encode(&NETWORK))
    }

    /// `None`, пока кошелёк ни разу не синхронизирован.
    pub fn balance(&self, account: AccountUuid) -> SvcResult<Option<Balance>> {
        let db = self.db()?;
        let Some(summary) = db
            .get_wallet_summary(ConfirmationsPolicy::default())
            .map_err(|e| lib_err("get_wallet_summary", e))?
        else {
            return Ok(None);
        };
        let synced_height = u32::from(summary.fully_scanned_height());
        let Some(b) = summary.account_balances().get(&account) else {
            return Ok(Some(Balance {
                synced_height,
                ..Default::default()
            }));
        };
        Ok(Some(Balance {
            // Заблокированные пакетом ноты ещё не потрачены, они остаются в подтверждённом балансе.
            confirmed: (b.spendable_value() + b.locked_value())
                .map(Zatoshis::into_u64)
                .unwrap_or(u64::MAX),
            pending_incoming: b.value_pending_spendability().into_u64(),
            pending_change: b.change_pending_confirmation().into_u64(),
            synced_height,
        }))
    }

    /// Высота, до которой кошелёк просканировал цепочку, и известная ему вершина.
    pub fn heights(&self) -> SvcResult<Option<(u32, u32)>> {
        let db = self.db()?;
        let summary = db
            .get_wallet_summary(ConfirmationsPolicy::default())
            .map_err(|e| lib_err("get_wallet_summary", e))?;
        Ok(summary.map(|s| {
            (
                u32::from(s.fully_scanned_height()),
                u32::from(s.chain_tip_height()),
            )
        }))
    }

    /// Выбирает ноты, блокирует их за `owner` и собирает PCZT. Доказательство не строит.
    pub fn build(
        &self,
        account: AccountUuid,
        outputs: &[(ZcashAddress, Zatoshis)],
        owner: [u8; 32],
    ) -> Result<Built, BuildError> {
        let payments = outputs
            .iter()
            .map(|(addr, amount)| {
                Payment::new(addr.clone(), Some(*amount), None, None, None, vec![])
                    .map_err(|e| SvcError::invalid(format!("получатель: {e}")))
            })
            .collect::<SvcResult<Vec<_>>>()?;
        let request = TransactionRequest::new(payments)
            .map_err(|e| SvcError::invalid(format!("получатели: {e}")))?;

        let mut db = self.db()?;
        let input_selector = GreedyInputSelector::<Db>::new();
        // Сдача в Ironwood: Orchard после NU8 не принимает новых средств.
        let change = SingleOutputChangeStrategy::<Db>::new(
            StandardFeeRule::Zip317,
            None,
            ShieldedPool::Ironwood,
            DustOutputPolicy::default(),
        );
        let proposal = propose_transfer::<_, _, _, _, std::convert::Infallible>(
            &mut *db,
            &NETWORK,
            account,
            &input_selector,
            &change,
            request,
            ConfirmationsPolicy::default(),
            &SpendPolicy::default(),
            MaxTransactionSize::ZIP_273_DEFAULT,
            Some(LockRequest::new(LockOwner::new(owner), LOCK_BLOCKS)),
            None,
        )
        .map_err(classify_propose_error)?;

        let built = (|| -> Result<Built, BuildError> {
            if proposal.steps().len() != 1 {
                return Err(SvcError::internal("предложение из нескольких транзакций").into());
            }
            let step = proposal.steps().first();
            let notes = step.shielded_inputs().map(|i| i.notes().len()).unwrap_or(0);
            if !step.transparent_inputs().is_empty() {
                return Err(SvcError::internal("прозрачные входы не поддерживаются").into());
            }
            let fee = step.balance().fee_required().into_u64();
            let proto =
                zcash_client_backend::proto::proposal::Proposal::from_standard_proposal(&proposal);
            let pczt = create_pczt_from_proposal::<
                _,
                _,
                std::convert::Infallible,
                _,
                std::convert::Infallible,
                _,
            >(
                &mut *db,
                &NETWORK,
                &SystemClock,
                &mut UnwrapErr(SysRng),
                account,
                OvkPolicy::Sender,
                &proposal,
                None,
                BundlePadding::DEFAULT,
            )
            .map_err(|e| lib_err("create_pczt_from_proposal", e))?;
            let expiry_height = *pczt.global().expiry_height();
            Ok(Built {
                pczt,
                proposal: prost::Message::encode_to_vec(&proto),
                fee,
                notes,
                expiry_height,
            })
        })();
        if built.is_err() {
            let _ = unlock_proposal_inputs(&mut *db, &proposal, LockOwner::new(owner));
        }
        built
    }

    /// Снимает блокировку с нот пакета.
    pub fn unlock(&self, proposal: &[u8], owner: [u8; 32]) -> SvcResult<()> {
        let mut db = self.db()?;
        let proto: zcash_client_backend::proto::proposal::Proposal =
            prost::Message::decode(proposal).map_err(|e| lib_err("proposal decode", e))?;
        let proposal: Proposal<StandardFeeRule, ReceivedNoteId> = proto
            .try_into_standard_proposal(&NETWORK, &*db)
            .map_err(|e| lib_err("proposal", e))?;
        unlock_proposal_inputs(&mut *db, &proposal, LockOwner::new(owner))
            .map_err(|e| lib_err("unlock", e))
    }

    /// Проверяет подписанную транзакцию и сохраняет её: ноты считаются потраченными.
    pub fn store_signed(&self, pczt: pczt::Pczt) -> SvcResult<(TxId, Vec<u8>)> {
        let vk = verifying_key(&pczt)?;
        let mut db = self.db()?;
        let txid = extract_and_store_transaction_from_pczt::<_, std::convert::Infallible>(
            &mut *db,
            &SystemClock,
            &mut UnwrapErr(SysRng),
            pczt,
            None,
            Some(vk),
        )
        .map_err(|e| lib_err("extract_and_store_transaction_from_pczt", e))?;
        let tx = db
            .get_transaction(txid)
            .map_err(|e| lib_err("get_transaction", e))?
            .ok_or_else(|| SvcError::internal("транзакция не сохранилась"))?;
        let mut raw = Vec::new();
        tx.write(&mut raw).map_err(|e| lib_err("tx write", e))?;
        Ok((txid, raw))
    }
}

fn classify_propose_error<E: std::fmt::Display + std::fmt::Debug>(e: E) -> BuildError {
    // Типы ошибок propose_transfer громоздкие, разбираем по Debug-представлению варианта.
    let debug = format!("{e:?}");
    if debug.starts_with("InsufficientFunds") {
        BuildError::InsufficientFunds
    } else if debug.contains("InputsLocked") {
        BuildError::Busy
    } else if debug.contains("SyncRequired") || debug.contains("ScanRequired") {
        BuildError::Syncing
    } else {
        BuildError::Other(lib_err("propose_transfer", e))
    }
}

fn circuit_version(pczt: &pczt::Pczt) -> SvcResult<orchard::circuit::OrchardCircuitVersion> {
    let branch = BranchId::try_from(*pczt.global().consensus_branch_id())
        .map_err(|e| lib_err("branch id", e))?;
    Ok(
        zcash_primitives::transaction::components::orchard::bundle_version_for_branch(
            branch,
            orchard::ValuePool::Orchard,
        )
        .ok_or_else(|| SvcError::internal("нет версии бандла для ветки"))?
        .circuit_version(),
    )
}

/// Ключ проверки строится секунды, поэтому один на процесс для каждой версии схемы.
fn verifying_key(pczt: &pczt::Pczt) -> SvcResult<&'static VerifyingKey> {
    static KEYS: OnceLock<Mutex<HashMap<String, &'static VerifyingKey>>> = OnceLock::new();
    let cv = circuit_version(pczt)?;
    let mut keys = KEYS
        .get_or_init(Default::default)
        .lock()
        .map_err(|_| SvcError::internal("vk mutex"))?;
    let key = format!("{cv:?}");
    if let Some(vk) = keys.get(&key) {
        return Ok(vk);
    }
    let vk: &'static VerifyingKey = Box::leak(Box::new(VerifyingKey::build(cv)));
    keys.insert(key, vk);
    Ok(vk)
}

/// Доказательства Orchard и Ironwood. Ключ после NU6.3 общий для обоих пулов.
pub fn prove(pczt: pczt::Pczt) -> SvcResult<pczt::Pczt> {
    let pk =
        zcash_primitives::transaction::builder::cached_orchard_proving_key(circuit_version(&pczt)?);
    Ok(pczt::roles::prover::Prover::new(pczt)
        .map_err(|e| lib_err("prover", format!("{e:?}")))?
        .create_orchard_proof(UnwrapErr(SysRng), pk)
        .map_err(|e| lib_err("orchard proof", format!("{e:?}")))?
        .create_ironwood_proof(UnwrapErr(SysRng), pk)
        .map_err(|e| lib_err("ironwood proof", format!("{e:?}")))?
        .finish())
}

/// Траты, которые ждут подписи группы: номер действия Ironwood, sighash и alpha.
/// Фиктивные траты уже подписал IO Finalizer внутри create_pczt_from_proposal.
pub fn spends_to_sign(
    pczt: pczt::Pczt,
) -> SvcResult<(pczt::Pczt, Vec<(u16, qor_frost::sign::Spend)>)> {
    if pczt
        .orchard()
        .actions()
        .iter()
        .any(|a| a.spend().spend_auth_sig().is_none())
    {
        return Err(SvcError::internal("траты Orchard не поддерживаются"));
    }
    let mut todo: Vec<(usize, [u8; 32])> = Vec::new();
    let pczt = pczt::roles::low_level_signer::Signer::new(pczt)
        .map_err(|e| lib_err("low-level signer", format!("{e:?}")))?
        .sign_ironwood_with::<SvcError, _>(|_, bundle, _| {
            for (i, a) in bundle.actions_mut().iter().enumerate() {
                if a.spend().spend_auth_sig().is_none() {
                    let alpha = a
                        .spend()
                        .alpha()
                        .ok_or_else(|| SvcError::internal("у траты нет alpha"))?;
                    todo.push((i, ff::PrimeField::to_repr(&alpha)));
                }
            }
            Ok(())
        })
        .map_err(|e| lib_err("чтение alpha", format!("{e:?}")))?
        .finish();
    let signer = pczt::roles::signer::Signer::new(pczt.clone(), NETWORK.network_type())
        .map_err(|e| lib_err("signer", format!("{e:?}")))?;
    let mut out = Vec::with_capacity(todo.len());
    for (i, alpha) in todo {
        let sighash = signer
            .ironwood_sighash(i)
            .map_err(|e| lib_err("sighash", format!("{e:?}")))?;
        let index =
            u16::try_from(i).map_err(|_| SvcError::internal("номер действия больше u16"))?;
        out.push((index, qor_frost::sign::Spend { sighash, alpha }));
    }
    Ok((pczt, out))
}

/// Вставляет подписи группы в траты.
pub fn apply_signatures(pczt: pczt::Pczt, sigs: &[(u16, [u8; 64])]) -> SvcResult<pczt::Pczt> {
    let mut signer = pczt::roles::signer::Signer::new(pczt, NETWORK.network_type())
        .map_err(|e| lib_err("signer", format!("{e:?}")))?;
    for (index, sig) in sigs {
        signer
            .apply_ironwood_signature(
                usize::from(*index),
                orchard::primitives::redpallas::Signature::from(*sig),
            )
            .map_err(|e| lib_err("apply signature", format!("{e:?}")))?;
    }
    Ok(signer.finish())
}

/// Номер счёта ZIP 32 операционного кошелька: из fund_id, поэтому одинаков после
/// восстановления. Совпадение у двух фондов ловит уникальный индекс в svc.sqlite.
pub fn operational_account(fund_id: &str) -> SvcResult<zip32::AccountId> {
    let h = blake2b_simd::Params::new()
        .hash_length(32)
        .personal(b"QOR_OpWalletAcc1")
        .hash(fund_id.as_bytes());
    let mut bytes = [0u8; 4];
    bytes.copy_from_slice(&h.as_bytes()[..4]);
    // Номер счёта ZIP 32 меньше 2^31.
    zip32::AccountId::try_from(u32::from_be_bytes(bytes) & 0x7fff_ffff)
        .map_err(|_| SvcError::internal("номер счёта вне ZIP 32"))
}

/// Ключ траты операционного кошелька. Нигде не сохраняется, выводится на каждую подпись.
pub fn operational_key(
    seed: &[u8],
    account: zip32::AccountId,
) -> SvcResult<orchard::keys::SpendingKey> {
    if seed.len() < 32 {
        return Err(SvcError::internal("сид короче 32 байт"));
    }
    orchard::keys::SpendingKey::from_zip32_seed(seed, NETWORK.coin_type(), account)
        .map_err(|e| lib_err("ключ ZIP 32", format!("{e:?}")))
}

/// Ключ просмотра операционного кошелька: только Orchard, как у фонда.
pub fn operational_ufvk(sk: &orchard::keys::SpendingKey) -> SvcResult<UnifiedFullViewingKey> {
    UnifiedFullViewingKey::from_orchard_fvk(orchard::keys::FullViewingKey::from(sk))
        .map_err(|e| SvcError::internal(format!("ufvk: {e:?}")))
}

/// Подписывает траты операционного кошелька ключом сервиса.
pub fn sign_with_key(pczt: pczt::Pczt, sk: &orchard::keys::SpendingKey) -> SvcResult<pczt::Pczt> {
    let ask = orchard::keys::SpendAuthorizingKey::from(sk);
    let (pczt, spends) = spends_to_sign(pczt)?;
    let mut signer = pczt::roles::signer::Signer::new(pczt, NETWORK.network_type())
        .map_err(|e| lib_err("signer", format!("{e:?}")))?;
    for (index, _) in spends {
        signer
            .sign_ironwood(UnwrapErr(SysRng), usize::from(index), &ask)
            .map_err(|e| lib_err("sign ironwood", format!("{e:?}")))?;
    }
    Ok(signer.finish())
}

/// Индекс адреса участника: из fund_id и member_id, поэтому он одинаков после восстановления.
/// Индекс 0 занят основным адресом фонда.
pub fn member_index(fund_id: &str, member_id: &str) -> DiversifierIndex {
    let h = blake2b_simd::Params::new()
        .hash_length(32)
        .personal(b"QOR_MemberAddrV1")
        .to_state()
        .update(fund_id.as_bytes())
        .update(&[0])
        .update(member_id.as_bytes())
        .finalize();
    let mut bytes = [0u8; 11];
    bytes.copy_from_slice(&h.as_bytes()[..11]);
    if bytes == [0; 11] {
        bytes[0] = 1;
    }
    DiversifierIndex::from(bytes)
}

pub fn validate_address(s: &str) -> AddressStatus {
    let Ok(za) = ZcashAddress::try_from_encoded(s) else {
        return AddressStatus::Malformed;
    };
    let addr = match Address::try_from_zcash_address(&NETWORK, za) {
        Ok(a) => a,
        Err(e) => {
            return if format!("{e:?}").contains("Network") {
                AddressStatus::WrongNetwork
            } else {
                AddressStatus::Malformed
            };
        }
    };
    match addr {
        Address::Sapling(_) => AddressStatus::UnsupportedReceiver,
        Address::Unified(ua) if ua.orchard().is_none() && ua.transparent().is_none() => {
            AddressStatus::UnsupportedReceiver
        }
        _ => AddressStatus::Valid,
    }
}

pub fn parse_address(s: &str) -> SvcResult<ZcashAddress> {
    match validate_address(s) {
        AddressStatus::Valid => ZcashAddress::try_from_encoded(s)
            .map_err(|_| SvcError::new(ErrorReason::InvalidAddress, "адрес")),
        status => Err(SvcError::new(
            ErrorReason::InvalidAddress,
            format!("адрес не подходит: {}", status.as_str_name()),
        )),
    }
}

#[cfg(test)]
#[allow(clippy::unwrap_used)]
mod tests {
    use super::*;
    use zcash_address::ToAddress as _;

    #[test]
    fn member_index_is_stable_and_distinct() {
        assert_eq!(member_index("f", "m1"), member_index("f", "m1"));
        assert_ne!(member_index("f", "m1"), member_index("f", "m2"));
        assert_ne!(member_index("f1", "m"), member_index("f", "1m"));
        assert_ne!(member_index("f", "m1"), DiversifierIndex::new());
    }

    #[test]
    fn operational_keys_are_stable_and_distinct() {
        let seed = [9u8; 32];
        let a = operational_account("f1").unwrap();
        assert_eq!(a, operational_account("f1").unwrap());
        assert_ne!(a, operational_account("f2").unwrap());
        let k1 = operational_key(&seed, a).unwrap();
        let k1_again = operational_key(&seed, a).unwrap();
        assert_eq!(k1.to_bytes(), k1_again.to_bytes());
        let k2 = operational_key(&seed, operational_account("f2").unwrap()).unwrap();
        assert_ne!(k1.to_bytes(), k2.to_bytes());
        assert!(operational_key(&[1u8; 31], a).is_err());
        let ufvk = operational_ufvk(&k1).unwrap();
        assert!(ufvk.orchard().is_some() && ufvk.sapling().is_none());
    }

    #[test]
    fn address_validation() {
        // Адрес группы из спайка (testnet).
        let testnet = "utest135n2l63yusee69s9p9rwmd3f8fnhhea00xtwy8ak4rad3qgzgr4mdqph7456g9ljq7yp5050shl8l8rqg2lttwxfna5daar5ygey6cy0";
        assert_eq!(validate_address(testnet), AddressStatus::Valid);
        let mainnet = ZcashAddress::from_transparent_p2pkh(
            zcash_protocol::consensus::NetworkType::Main,
            [7; 20],
        )
        .encode();
        assert_eq!(validate_address(&mainnet), AddressStatus::WrongNetwork);
        let testnet_t = ZcashAddress::from_transparent_p2pkh(
            zcash_protocol::consensus::NetworkType::Test,
            [7; 20],
        )
        .encode();
        assert_eq!(validate_address(&testnet_t), AddressStatus::Valid);
        assert_eq!(validate_address("utest1nonsense"), AddressStatus::Malformed);
        assert_eq!(validate_address(""), AddressStatus::Malformed);
    }
}
