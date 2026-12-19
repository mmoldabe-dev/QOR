//! Кошелёк группы на zcash_client_sqlite: синк, баланс, отправка с FROST.
//! Это та часть, которую потом получит zcash-svc.

use std::collections::BTreeMap;
use std::path::Path;

use anyhow::{Context, Result, anyhow, bail};
use rand_core10::UnwrapErr;
use rand10::rngs::SysRng;
use reddsa::frost::redpallas as frost;
use tonic::transport::{Channel, ClientTlsConfig};
use zcash_client_backend::data_api::wallet::{
    ConfirmationsPolicy, create_pczt_from_proposal, extract_and_store_transaction_from_pczt,
    propose_standard_transfer_to_address,
};
use zcash_client_backend::data_api::{AccountBirthday, AccountPurpose, WalletRead, WalletWrite};
use zcash_client_backend::fees::StandardFeeRule;
use zcash_client_backend::proposal::MaxTransactionSize;
use zcash_client_backend::proto::service::{self, compact_tx_streamer_client::CompactTxStreamerClient};
use zcash_client_backend::util::SystemClock;
use zcash_client_backend::wallet::OvkPolicy;
use zcash_client_sqlite::WalletDb;
use zcash_keys::address::Address;
use zcash_keys::keys::UnifiedFullViewingKey;
use zcash_primitives::transaction::builder::BundlePadding;
use zcash_protocol::ShieldedPool;
use zcash_protocol::consensus::{Network, Parameters as _};
use zcash_protocol::value::Zatoshis;

use crate::{cache::MemCache, dkg, sign};

pub const NETWORK: Network = Network::TestNetwork;
type Db = WalletDb<rusqlite::Connection, Network, SystemClock, UnwrapErr<SysRng>>;

pub async fn connect(url: &str) -> Result<CompactTxStreamerClient<Channel>> {
    let channel = Channel::from_shared(url.to_string())?
        .tls_config(ClientTlsConfig::new().with_webpki_roots())?
        .connect()
        .await
        .with_context(|| format!("нет связи с lightwalletd {url}"))?;
    Ok(CompactTxStreamerClient::new(channel))
}

fn open(path: &Path) -> Result<Db> {
    WalletDb::for_path(path, NETWORK, SystemClock, UnwrapErr(SysRng)).context("открыть кошелёк")
}

/// Создать БД кошелька и завести счёт группы только с ключом просмотра.
pub async fn init(path: &Path, client: &mut CompactTxStreamerClient<Channel>, ufvk: &UnifiedFullViewingKey) -> Result<u32> {
    let mut db = open(path)?;
    zcash_client_sqlite::wallet::init::init_wallet_db(&mut db, None).map_err(|e| anyhow!("init_wallet_db: {e}"))?;
    let tip = client.get_latest_block(service::ChainSpec {}).await?.into_inner().height;
    // День рождения чуть раньше вершины: средства придут только после DKG.
    let birthday_height = tip.saturating_sub(10);
    let ts = client
        .get_tree_state(service::BlockId { height: birthday_height, hash: vec![] })
        .await?
        .into_inner();
    let birthday = AccountBirthday::from_treestate(ts, None).map_err(|e| anyhow!("birthday: {e:?}"))?;
    db.import_account_ufvk("fund", ufvk, &birthday, AccountPurpose::Spending { derivation: None }, None)
        .map_err(|e| anyhow!("import_account_ufvk: {e}"))?;
    Ok(birthday_height as u32 + 1)
}

pub async fn sync(path: &Path, client: &mut CompactTxStreamerClient<Channel>) -> Result<()> {
    let mut db = open(path)?;
    let cache = MemCache::default();
    zcash_client_backend::sync::run(client, &NETWORK, &cache, &mut db, 1000)
        .await
        .map_err(|e| anyhow!("sync: {e}"))
}

pub struct Balance {
    pub spendable: u64,
    pub total: u64,
    pub pending_change: u64,
    pub pending: u64,
    pub scanned: u32,
    pub tip: u32,
}

pub fn balance(path: &Path) -> Result<Balance> {
    let db = open(path)?;
    let summary = db
        .get_wallet_summary(ConfirmationsPolicy::default())
        .map_err(|e| anyhow!("summary: {e}"))?
        .context("кошелёк ещё не синхронизирован")?;
    let b = summary.account_balances().values().next().context("нет счёта")?;
    Ok(Balance {
        spendable: b.spendable_value().into_u64(),
        total: b.total().into_u64(),
        pending_change: b.change_pending_confirmation().into_u64(),
        pending: b.value_pending_spendability().into_u64(),
        scanned: summary.fully_scanned_height().into(),
        tip: summary.chain_tip_height().into(),
    })
}

/// Отправка: предложение → PCZT → доказательство → FROST по каждой трате → в сеть.
pub async fn send(
    path: &Path,
    client: &mut CompactTxStreamerClient<Channel>,
    shares: &[dkg::Share],
    signers: &[usize],
    to: &str,
    amount: u64,
) -> Result<String> {
    let mut db = open(path)?;
    let account = *db.get_account_ids().map_err(|e| anyhow!("{e}"))?.first().context("нет счёта")?;
    let to = Address::decode(&NETWORK, to).context("адрес получателя не разобран")?;

    let proposal = propose_standard_transfer_to_address::<_, _, std::convert::Infallible>(
        &mut db,
        &NETWORK,
        StandardFeeRule::Zip317,
        account,
        ConfirmationsPolicy::default(),
        &to,
        Zatoshis::from_u64(amount).map_err(|_| anyhow!("сумма вне диапазона"))?,
        None,
        None,
        ShieldedPool::Ironwood,
        MaxTransactionSize::ZIP_273_DEFAULT,
        None,
        None,
    )
    .map_err(|e| anyhow!("proposal: {e}"))?;
    let step = proposal.steps().first();
    println!("комиссия: {} zat", step.balance().fee_required().into_u64());

    let pczt = create_pczt_from_proposal::<_, _, std::convert::Infallible, _, std::convert::Infallible, _>(
        &mut db,
        &NETWORK,
        &SystemClock,
        &mut UnwrapErr(SysRng),
        account,
        OvkPolicy::Sender,
        &proposal,
        None,
        BundlePadding::DEFAULT,
    )
    .map_err(|e| anyhow!("create_pczt: {e}"))?;
    let expiry = *pczt.global().expiry_height();
    println!("PCZT: {} байт, expiry_height {expiry}", pczt.clone().serialize().map(|b| b.len()).unwrap_or(0));

    // Доказательство. Ключ одинаков для Orchard и Ironwood после NU6.3.
    let branch = zcash_protocol::consensus::BranchId::try_from(*pczt.global().consensus_branch_id())
        .map_err(|e| anyhow!("branch: {e}"))?;
    let cv = zcash_primitives::transaction::components::orchard::bundle_version_for_branch(branch, orchard::ValuePool::Orchard)
        .context("нет версии бандла")?
        .circuit_version();
    let pk = zcash_primitives::transaction::builder::cached_orchard_proving_key(cv);
    let t = std::time::Instant::now();
    let proven = pczt::roles::prover::Prover::new(pczt)
        .map_err(|e| anyhow!("prover: {e:?}"))?
        .create_orchard_proof(UnwrapErr(SysRng), pk)
        .map_err(|e| anyhow!("orchard proof: {e:?}"))?
        .create_ironwood_proof(UnwrapErr(SysRng), pk)
        .map_err(|e| anyhow!("ironwood proof: {e:?}"))?
        .finish();
    println!("доказательство: {:.1} с", t.elapsed().as_secs_f32());

    // Какие траты ждут подписи и с каким alpha (фиктивные уже подписаны IO Finalizer).
    let mut todo: Vec<(usize, [u8; 32])> = Vec::new();
    let proven = pczt::roles::low_level_signer::Signer::new(proven)
        .map_err(|e| anyhow!("low-level signer: {e:?}"))?
        .sign_ironwood_with::<anyhow::Error, _>(|_, bundle, _| {
            for (i, a) in bundle.actions_mut().iter().enumerate() {
                if a.spend().spend_auth_sig().is_none() {
                    let alpha = a.spend().alpha().context("нет alpha")?;
                    todo.push((i, ff::PrimeField::to_repr(&alpha)));
                }
            }
            Ok(())
        })
        .map_err(|e| anyhow!("чтение alpha: {e:?}"))?
        .finish();
    println!("трат Ironwood к подписи: {}", todo.len());

    let mut signer = pczt::roles::signer::Signer::new(proven, NETWORK.network_type()).map_err(|e| anyhow!("signer: {e:?}"))?;
    let mut rng = rand::rngs::OsRng;
    for (index, alpha) in &todo {
        let sighash = signer.ironwood_sighash(*index).map_err(|e| anyhow!("sighash: {e:?}"))?;
        // Раунд 1: commitments выбранных участников.
        let mut nonces = BTreeMap::new();
        let mut commitments = BTreeMap::new();
        for &i in signers {
            let kp = &shares[i].key_package;
            let (n, c) = sign::commit(kp, &mut rng);
            nonces.insert(*kp.identifier(), n);
            commitments.insert(*kp.identifier(), c);
        }
        let package = frost::SigningPackage::new(commitments, &sighash);
        // Раунд 2: доли подписи, затем агрегация координатором.
        let mut parts = BTreeMap::new();
        for &i in signers {
            let kp = &shares[i].key_package;
            let n = nonces.remove(kp.identifier()).context("nonces")?;
            parts.insert(*kp.identifier(), sign::share(&package, n, kp, alpha)?);
        }
        let sig = sign::aggregate(&package, &parts, &shares[0].public, alpha)?;
        signer
            .apply_ironwood_signature(*index, orchard::primitives::redpallas::Signature::from(sig))
            .map_err(|e| anyhow!("apply signature #{index}: {e:?}"))?;
    }
    let authorized = signer.finish();

    let vk = orchard::circuit::VerifyingKey::build(cv);
    let txid = extract_and_store_transaction_from_pczt::<_, std::convert::Infallible>(
        &mut db,
        &SystemClock,
        &mut UnwrapErr(SysRng),
        authorized,
        None,
        Some(&vk),
    )
    .map_err(|e| anyhow!("extract: {e}"))?;

    let tx = db.get_transaction(txid).map_err(|e| anyhow!("{e}"))?.context("tx не сохранена")?;
    let mut raw = Vec::new();
    tx.write(&mut raw)?;
    let resp = client
        .send_transaction(service::RawTransaction { data: raw, height: 0 })
        .await?
        .into_inner();
    if resp.error_code != 0 {
        bail!("lightwalletd отверг транзакцию: {} {}", resp.error_code, resp.error_message);
    }
    Ok(txid.to_string())
}
