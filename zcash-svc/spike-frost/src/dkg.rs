//! DKG t-из-n с согласованием общего секрета `sk` для ZIP 2005.
//!
//! Здесь все участники в одном процессе: так спайк проверяет криптографию.
//! В продукте каждый шаг выполняет signer-wasm в браузере участника,
//! а пакеты идут через api.

use std::collections::BTreeMap;

use anyhow::{Context, Result, bail};
use orchard::keys::{FullViewingKey, SpendingKey};
use rand::{CryptoRng, RngCore};
use reddsa::frost::redpallas as frost;
use reddsa::frost::redpallas::keys::EvenY;
use serde::{Deserialize, Serialize};

use crate::keys;

/// Результат DKG у одного участника. Всё, кроме `public`, секретно.
#[derive(Serialize, Deserialize)]
pub struct Share {
    pub key_package: frost::keys::KeyPackage,
    pub public: frost::keys::PublicKeyPackage,
    /// Общий `sk` (из него выводятся nk, qsk, rivk). Хранится с долей и в бэкапе.
    pub sk: [u8; 32],
}

/// Вклад участника в `sk`. В продукте едет внутри зашифрованного пакета раунда 2.
pub fn sk_contribution<R: RngCore + CryptoRng>(rng: &mut R) -> [u8; 32] {
    let mut c = [0u8; 32];
    rng.fill_bytes(&mut c);
    c
}

/// `sk = BLAKE2b-256("QOR_FundSk_v1", c_1 || ... || c_n)` в порядке идентификаторов.
/// Все вклады входят в хеш, поэтому ни один участник не выбирает `sk` сам.
pub fn combine_sk(contributions: &BTreeMap<frost::Identifier, [u8; 32]>) -> Result<SpendingKey> {
    let mut h = blake2b_simd::Params::new()
        .hash_length(32)
        .personal(b"QOR_FundSk_v1\0\0\0")
        .to_state();
    for c in contributions.values() {
        h.update(c);
    }
    let mut bytes = [0u8; 32];
    bytes.copy_from_slice(h.finalize().as_bytes());
    // Невалиден с вероятностью ~2^-250 (ask = 0): тогда DKG повторяют.
    Option::from(SpendingKey::from_bytes(bytes)).context("общий sk невалиден, повторите DKG")
}

/// `ak` группы: ключ проверки FROST в 32 байтах (чётный y).
pub fn group_ak(public: &frost::keys::PublicKeyPackage) -> Result<[u8; 32]> {
    let bytes = public.verifying_key().serialize()?;
    let ak: [u8; 32] = bytes.as_slice().try_into().context("ak не 32 байта")?;
    if ak[31] & 0x80 != 0 {
        bail!("ak с нечётным y: пропущен into_even_y");
    }
    Ok(ak)
}

pub fn fvk(share: &Share) -> Result<FullViewingKey> {
    let sk = Option::from(SpendingKey::from_bytes(share.sk)).context("sk невалиден")?;
    keys::group_fvk(&sk, &group_ak(&share.public)?)
}

/// Полный DKG t-из-n в одном процессе.
pub fn run<R: RngCore + CryptoRng>(n: u16, t: u16, rng: &mut R) -> Result<Vec<Share>> {
    let ids: Vec<frost::Identifier> = (1..=n)
        .map(frost::Identifier::try_from)
        .collect::<Result<_, _>>()?;

    let mut r1_secret = BTreeMap::new();
    let mut r1_public = BTreeMap::new();
    let mut contributions = BTreeMap::new();
    for id in &ids {
        let (secret, package) = frost::keys::dkg::part1(*id, n, t, &mut *rng)?;
        r1_secret.insert(*id, secret);
        r1_public.insert(*id, package);
        contributions.insert(*id, sk_contribution(rng));
    }

    // Пакеты раунда 2 адресные: от отправителя к получателю.
    let mut r2_secret = BTreeMap::new();
    let mut r2_inbox: BTreeMap<frost::Identifier, BTreeMap<frost::Identifier, _>> = BTreeMap::new();
    for id in &ids {
        let others: BTreeMap<_, _> = r1_public.iter().filter(|(k, _)| *k != id).map(|(k, v)| (*k, v.clone())).collect();
        let secret = r1_secret.remove(id).context("нет секрета раунда 1")?;
        let (secret2, packages) = frost::keys::dkg::part2(secret, &others)?;
        r2_secret.insert(*id, secret2);
        for (to, p) in packages {
            r2_inbox.entry(to).or_default().insert(*id, p);
        }
    }

    let sk = combine_sk(&contributions)?;
    let mut shares = Vec::new();
    let mut group_key = None;
    for id in &ids {
        let others: BTreeMap<_, _> = r1_public.iter().filter(|(k, _)| *k != id).map(|(k, v)| (*k, v.clone())).collect();
        let inbox = r2_inbox.get(id).context("нет пакетов раунда 2")?;
        let (kp, public) = frost::keys::dkg::part3(&r2_secret[id], &others, inbox)?;
        // Orchard требует ak с чётным y: у всех одинаково отрицаем ключ и доли.
        let even = public.has_even_y();
        let (kp, public) = (kp.into_even_y(Some(even)), public.into_even_y(Some(even)));
        let vk = public.verifying_key().serialize()?;
        match &group_key {
            None => group_key = Some(vk),
            Some(g) if *g != vk => bail!("участники получили разные групповые ключи"),
            _ => {}
        }
        shares.push(Share { key_package: kp, public, sk: *sk.to_bytes() });
    }
    Ok(shares)
}
