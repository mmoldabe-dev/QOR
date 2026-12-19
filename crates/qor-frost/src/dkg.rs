//! Общий секрет `sk` фонда для ZIP 2005 и групповой `ak`.
//!
//! `ak` даёт DKG FROST. `nk` и `rivk` выводятся из `sk`, который участники
//! согласуют в той же церемонии: каждый кладёт свой вклад в зашифрованный
//! пакет раунда 2, и все получают одинаковый `sk`.

use std::collections::BTreeMap;

use orchard::keys::SpendingKey;
use rand_core::{CryptoRng, RngCore};

use crate::frost::keys::EvenY;
use crate::{Error, frost};

/// Вклад участника в `sk`.
pub fn sk_contribution<R: RngCore + CryptoRng>(rng: &mut R) -> [u8; 32] {
    let mut c = [0u8; 32];
    rng.fill_bytes(&mut c);
    c
}

/// `sk = BLAKE2b-256("QOR_FundSk_v1", c_1 || ... || c_n)` в порядке идентификаторов.
/// Все вклады входят в хеш, поэтому ни один участник не выбирает `sk` сам.
pub fn combine_sk(
    contributions: &BTreeMap<frost::Identifier, [u8; 32]>,
) -> Result<SpendingKey, Error> {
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
    Option::from(SpendingKey::from_bytes(bytes))
        .ok_or(Error::InvalidKey("общий sk невалиден, повторите DKG"))
}

/// `ak` группы: ключ проверки FROST в 32 байтах. Orchard требует чётный y,
/// поэтому после DKG ключ и доли приводят к нему через `into_even_y`.
pub fn group_ak(public: &frost::keys::PublicKeyPackage) -> Result<[u8; 32], Error> {
    let bytes = public.verifying_key().serialize()?;
    let ak: [u8; 32] = bytes
        .as_slice()
        .try_into()
        .map_err(|_| Error::Malformed("ak не 32 байта"))?;
    if ak[31] & 0x80 != 0 {
        return Err(Error::InvalidKey("ak с нечётным y"));
    }
    Ok(ak)
}

/// Результат DKG у одного участника. Всё, кроме `public`, секретно.
pub struct Share {
    pub id: u8,
    pub key_package: frost::keys::KeyPackage,
    pub public: frost::keys::PublicKeyPackage,
    pub sk: SpendingKey,
}

/// Полный DKG t-из-n в одном процессе, для тестов. В продукте шаги выполняет signer-wasm.
#[doc(hidden)]
pub fn run_local<R: RngCore + CryptoRng>(n: u8, t: u8, rng: &mut R) -> Result<Vec<Share>, Error> {
    let ids: Vec<(u8, frost::Identifier)> = (1..=n)
        .map(|i| crate::wire::identifier(i).map(|id| (i, id)))
        .collect::<Result<_, _>>()?;

    let mut r1_secret = BTreeMap::new();
    let mut r1_public = BTreeMap::new();
    let mut contributions = BTreeMap::new();
    for (_, id) in &ids {
        let (secret, package) =
            frost::keys::dkg::part1(*id, u16::from(n), u16::from(t), &mut *rng)?;
        r1_secret.insert(*id, secret);
        r1_public.insert(*id, package);
        contributions.insert(*id, sk_contribution(rng));
    }

    let others = |me: &frost::Identifier| -> BTreeMap<_, _> {
        r1_public
            .iter()
            .filter(|(k, _)| *k != me)
            .map(|(k, v)| (*k, v.clone()))
            .collect()
    };
    let mut r2_secret = BTreeMap::new();
    let mut r2_inbox: BTreeMap<frost::Identifier, BTreeMap<frost::Identifier, _>> = BTreeMap::new();
    for (_, id) in &ids {
        let secret = r1_secret
            .remove(id)
            .ok_or(Error::Malformed("нет секрета раунда 1"))?;
        let (secret2, packages) = frost::keys::dkg::part2(secret, &others(id))?;
        r2_secret.insert(*id, secret2);
        for (to, p) in packages {
            r2_inbox.entry(to).or_default().insert(*id, p);
        }
    }

    let sk = combine_sk(&contributions)?;
    let mut shares = Vec::new();
    for (i, id) in &ids {
        let inbox = r2_inbox
            .get(id)
            .ok_or(Error::Malformed("нет пакетов раунда 2"))?;
        let secret = r2_secret
            .get(id)
            .ok_or(Error::Malformed("нет секрета раунда 2"))?;
        let (kp, public) = frost::keys::dkg::part3(secret, &others(id), inbox)?;
        let even = public.has_even_y();
        shares.push(Share {
            id: *i,
            key_package: kp.into_even_y(Some(even)),
            public: public.into_even_y(Some(even)),
            sk: sk.clone(),
        });
    }
    Ok(shares)
}
