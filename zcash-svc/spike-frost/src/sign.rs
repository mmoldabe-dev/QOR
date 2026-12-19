//! Подпись одной траты (Ironwood action) порогом FROST с рандомизатором `alpha`.
//!
//! Роли разделены так же, как в продукте: участник делает commitment и долю
//! подписи (signer-wasm), координатор собирает подпись (zcash-svc).

use std::collections::BTreeMap;

use anyhow::{Context, Result, bail};
use orchard::primitives::redpallas::{self, SpendAuth};
use rand::{CryptoRng, RngCore};
use reddsa::frost::redpallas as frost;
use reddsa::frost::redpallas::rerandomized::{RandomizedParams, Randomizer};

/// Раунд 1 у участника. Nonces одноразовые: `share` забирает их по значению.
pub fn commit<R: RngCore + CryptoRng>(
    key_package: &frost::keys::KeyPackage,
    rng: &mut R,
) -> (frost::round1::SigningNonces, frost::round1::SigningCommitments) {
    frost::round1::commit(key_package.signing_share(), rng)
}

fn params(public: &frost::keys::PublicKeyPackage, alpha: &[u8; 32]) -> Result<RandomizedParams> {
    let randomizer = Randomizer::deserialize(alpha).context("alpha не скаляр Pallas")?;
    Ok(RandomizedParams::from_randomizer(public.verifying_key(), randomizer))
}

/// Раунд 2 у участника: доля подписи sighash с рандомизатором alpha.
pub fn share(
    package: &frost::SigningPackage,
    nonces: frost::round1::SigningNonces,
    key_package: &frost::keys::KeyPackage,
    alpha: &[u8; 32],
) -> Result<frost::round2::SignatureShare> {
    let randomizer = Randomizer::deserialize(alpha).context("alpha не скаляр Pallas")?;
    // alpha выбран сборщиком PCZT (zcash-svc) и уже вшит в rk и в доказательство,
    // поэтому нужен вариант с готовым рандомизатором, а не с seed из commitments.
    #[allow(deprecated)]
    let s = frost_rerandomized::sign(package, &nonces, key_package, randomizer)?;
    Ok(s)
}

/// Координатор: собирает подпись и проверяет её против `rk = ak + [alpha]G`.
/// Неверная доля даёт ошибку с идентификатором виновного.
pub fn aggregate(
    package: &frost::SigningPackage,
    shares: &BTreeMap<frost::Identifier, frost::round2::SignatureShare>,
    public: &frost::keys::PublicKeyPackage,
    alpha: &[u8; 32],
) -> Result<[u8; 64]> {
    let p = params(public, alpha)?;
    let sig = reddsa::frost::redpallas::rerandomized::aggregate(package, shares, public, &p)?;
    let bytes: [u8; 64] = sig.serialize()?.as_slice().try_into().context("подпись не 64 байта")?;

    // Независимая проверка средствами orchard: так её проверит и сеть.
    let ak: [u8; 32] = public.verifying_key().serialize()?.as_slice().try_into()?;
    let ak = redpallas::VerificationKey::<SpendAuth>::try_from(ak).map_err(|_| anyhow::anyhow!("ak невалиден"))?;
    let alpha_scalar = Option::<pasta_curves::pallas::Scalar>::from(ff::PrimeField::from_repr(*alpha)).context("alpha")?;
    let rk = ak.randomize(&alpha_scalar);
    let msg = package.message();
    if rk.verify(msg, &redpallas::Signature::<SpendAuth>::from(bytes)).is_err() {
        bail!("подпись не проходит проверку orchard");
    }
    Ok(bytes)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::dkg;
    use ff::{FromUniformBytes, PrimeField};
    use rand::RngCore;
    use rand::rngs::OsRng;

    fn random_alpha() -> [u8; 32] {
        let mut wide = [0u8; 64];
        OsRng.fill_bytes(&mut wide);
        pasta_curves::pallas::Scalar::from_uniform_bytes(&wide).to_repr()
    }

    /// Подписать sighash выбранными участниками (индексы в `shares`).
    fn sign_with(shares: &[dkg::Share], who: &[usize], sighash: &[u8; 32], alpha: &[u8; 32]) -> Result<[u8; 64]> {
        let mut nonces = BTreeMap::new();
        let mut commitments = BTreeMap::new();
        for &i in who {
            let kp = &shares[i].key_package;
            let (n, c) = commit(kp, &mut OsRng);
            nonces.insert(*kp.identifier(), n);
            commitments.insert(*kp.identifier(), c);
        }
        let package = frost::SigningPackage::new(commitments, sighash);
        let mut sig_shares = BTreeMap::new();
        for &i in who {
            let kp = &shares[i].key_package;
            let n = nonces.remove(kp.identifier()).context("nonces")?;
            sig_shares.insert(*kp.identifier(), share(&package, n, kp, alpha)?);
        }
        aggregate(&package, &sig_shares, &shares[0].public, alpha)
    }

    #[test]
    fn two_of_three_any_pair_signs() {
        let shares = dkg::run(3, 2, &mut OsRng).unwrap();
        for pair in [[0, 1], [0, 2], [1, 2]] {
            sign_with(&shares, &pair, &[7u8; 32], &random_alpha()).unwrap();
        }
    }

    #[test]
    fn three_of_five_signs() {
        let shares = dkg::run(5, 3, &mut OsRng).unwrap();
        sign_with(&shares, &[0, 2, 4], &[9u8; 32], &random_alpha()).unwrap();
        sign_with(&shares, &[1, 2, 3], &[9u8; 32], &random_alpha()).unwrap();
    }

    #[test]
    fn below_threshold_fails() {
        let shares = dkg::run(3, 2, &mut OsRng).unwrap();
        assert!(sign_with(&shares, &[1], &[1u8; 32], &random_alpha()).is_err());
    }

    #[test]
    fn wrong_share_is_rejected_with_culprit() {
        let shares = dkg::run(3, 2, &mut OsRng).unwrap();
        let alpha = random_alpha();
        let (kp1, kp2) = (&shares[0].key_package, &shares[1].key_package);
        let (n1, c1) = commit(kp1, &mut OsRng);
        let (n2, c2) = commit(kp2, &mut OsRng);
        let package = frost::SigningPackage::new(
            BTreeMap::from([(*kp1.identifier(), c1), (*kp2.identifier(), c2)]),
            &[3u8; 32],
        );
        let good = share(&package, n1, kp1, &alpha).unwrap();
        // Второй участник подписал с другим alpha: доля неверна.
        let bad = share(&package, n2, kp2, &random_alpha()).unwrap();
        let err = aggregate(
            &package,
            &BTreeMap::from([(*kp1.identifier(), good), (*kp2.identifier(), bad)]),
            &shares[0].public,
            &alpha,
        )
        .unwrap_err();
        match err.downcast_ref::<frost::Error>() {
            Some(frost::Error::InvalidSignatureShare { culprits }) => assert_eq!(culprits, &vec![*kp2.identifier()]),
            other => panic!("ожидалась InvalidSignatureShare, получено {other:?}"),
        }
    }

    #[test]
    fn dkg_gives_valid_fvk_and_address() {
        let shares = dkg::run(3, 2, &mut OsRng).unwrap();
        let a = dkg::fvk(&shares[0]).unwrap();
        let b = dkg::fvk(&shares[2]).unwrap();
        assert_eq!(a.to_bytes(), b.to_bytes());
        let _ = a.address_at(0u32, orchard::keys::Scope::External);
    }
}
