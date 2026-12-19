//! Подпись трат Ironwood порогом FROST с рандомизатором `alpha`.
//!
//! `alpha` выбирает сборщик PCZT (zcash-svc): он уже вшит в `rk` и в доказательство,
//! поэтому используется вариант rerandomized FROST с готовым рандомизатором, а не
//! выведенным из commitments, как в ZIP 312. Нечестный координатор может так связать
//! транзакции между собой, но подделать подпись не может.

use std::collections::BTreeMap;

use orchard::primitives::redpallas::{self, SpendAuth};
use reddsa::frost::redpallas::rerandomized::{RandomizedParams, Randomizer};

use crate::wire::{Nonces, SignatureShares, SignerId, SigningPackage, identifier};
use crate::{Error, dkg, frost};

/// Сообщение и рандомизатор одной траты.
#[derive(Clone, Copy, Debug)]
pub struct Spend {
    pub sighash: [u8; 32],
    pub alpha: [u8; 32],
}

fn randomizer(alpha: &[u8; 32]) -> Result<Randomizer, Error> {
    Randomizer::deserialize(alpha).map_err(|_| Error::Malformed("alpha не скаляр Pallas"))
}

/// Участник: доли подписи по всем тратам пакета. `spends` идут в порядке `package.actions`.
///
/// Nonces одноразовые: вызывающий удаляет их до вызова (см. signer.d.ts).
pub fn sign(
    key_package: &frost::keys::KeyPackage,
    my_id: SignerId,
    nonces: &Nonces,
    package: &SigningPackage,
    spends: &[Spend],
) -> Result<SignatureShares, Error> {
    let ak = key_package.verifying_key().serialize()?;
    if ak.as_slice() != package.ak {
        return Err(Error::PackageMismatch("пакет другого фонда"));
    }
    if *key_package.identifier() != identifier(my_id)? {
        return Err(Error::PackageMismatch("чужая доля ключа"));
    }
    let mine = package
        .signers
        .get(&my_id)
        .ok_or(Error::PackageMismatch("участника нет в пакете"))?;
    let own = nonces.commitments();
    if mine.len() > own.0.len() || own.0.iter().zip(mine).any(|(a, b)| a != b) {
        return Err(Error::PackageMismatch(
            "пакет собран для других commitments",
        ));
    }
    if spends.len() != package.actions.len() {
        return Err(Error::PackageMismatch("число трат не совпадает с пакетом"));
    }

    let mut shares = Vec::with_capacity(spends.len());
    for (k, spend) in spends.iter().enumerate() {
        let fp = package.frost_package(k, &spend.sighash)?;
        let n = nonces.0.get(k).ok_or(Error::Malformed("nonces"))?;
        #[allow(deprecated)]
        let share = frost_rerandomized::sign(&fp, n, key_package, randomizer(&spend.alpha)?)?;
        shares.push(share);
    }
    Ok(SignatureShares(shares))
}

/// Координатор: подписи всех трат. Неверные доли дают `InvalidShares` со списком виновных.
pub fn aggregate(
    public: &frost::keys::PublicKeyPackage,
    package: &SigningPackage,
    shares: &BTreeMap<SignerId, SignatureShares>,
    spends: &[Spend],
) -> Result<Vec<[u8; 64]>, Error> {
    if shares.keys().ne(package.signers.keys()) {
        return Err(Error::Malformed("доли не от подписантов пакета"));
    }
    if spends.len() != package.actions.len() {
        return Err(Error::Malformed("число трат не совпадает с пакетом"));
    }
    let bad_len: Vec<SignerId> = shares
        .iter()
        .filter(|(_, s)| s.0.len() != spends.len())
        .map(|(id, _)| *id)
        .collect();
    if !bad_len.is_empty() {
        return Err(Error::InvalidShares(bad_len));
    }
    let ak = dkg::group_ak(public)?;
    if ak != package.ak {
        return Err(Error::PackageMismatch("пакет другого фонда"));
    }
    let ids: BTreeMap<frost::Identifier, SignerId> = shares
        .keys()
        .map(|id| identifier(*id).map(|i| (i, *id)))
        .collect::<Result<_, _>>()?;

    let mut culprits = Vec::new();
    let mut signatures = Vec::with_capacity(spends.len());
    for (k, spend) in spends.iter().enumerate() {
        let fp = package.frost_package(k, &spend.sighash)?;
        let mut map = BTreeMap::new();
        for (id, s) in shares {
            let share = s.0.get(k).ok_or(Error::Malformed("нет доли"))?;
            map.insert(identifier(*id)?, *share);
        }
        let params =
            RandomizedParams::from_randomizer(public.verifying_key(), randomizer(&spend.alpha)?);
        match reddsa::frost::redpallas::rerandomized::aggregate(&fp, &map, public, &params) {
            Ok(sig) => {
                let bytes: [u8; 64] = sig
                    .serialize()?
                    .as_slice()
                    .try_into()
                    .map_err(|_| Error::Malformed("подпись не 64 байта"))?;
                verify(&ak, spend, &bytes)?;
                signatures.push(bytes);
            }
            Err(frost::Error::InvalidSignatureShare { culprits: c }) => {
                culprits.extend(c.iter().filter_map(|i| ids.get(i).copied()));
            }
            Err(e) => return Err(e.into()),
        }
    }
    if !culprits.is_empty() {
        culprits.sort_unstable();
        culprits.dedup();
        return Err(Error::InvalidShares(culprits));
    }
    Ok(signatures)
}

/// Независимая проверка средствами orchard: так подпись проверит сеть.
fn verify(ak: &[u8; 32], spend: &Spend, sig: &[u8; 64]) -> Result<(), Error> {
    let ak = redpallas::VerificationKey::<SpendAuth>::try_from(*ak)
        .map_err(|_| Error::InvalidKey("ak"))?;
    let alpha =
        Option::<pasta_curves::pallas::Scalar>::from(ff::PrimeField::from_repr(spend.alpha))
            .ok_or(Error::Malformed("alpha"))?;
    ak.randomize(&alpha)
        .verify(
            &spend.sighash,
            &redpallas::Signature::<SpendAuth>::from(*sig),
        )
        .map_err(|_| Error::InvalidKey("подпись не проходит проверку orchard"))
}

#[cfg(test)]
#[allow(clippy::unwrap_used, clippy::panic)]
mod tests {
    use super::*;
    use crate::wire::{Commitments, GroupPublicPackage};
    use ff::{FromUniformBytes, PrimeField};
    use rand_core::{OsRng, RngCore};

    fn random_spend() -> Spend {
        let mut wide = [0u8; 64];
        OsRng.fill_bytes(&mut wide);
        let mut sighash = [0u8; 32];
        OsRng.fill_bytes(&mut sighash);
        Spend {
            sighash,
            alpha: pasta_curves::pallas::Scalar::from_uniform_bytes(&wide).to_repr(),
        }
    }

    struct Round {
        package: SigningPackage,
        nonces: BTreeMap<SignerId, Nonces>,
    }

    /// Раунд 1 через байты, как в продукте: commitments и пакет кодируются и разбираются.
    fn round1(shares: &[dkg::Share], who: &[usize], actions: Vec<u16>) -> Round {
        let mut nonces = BTreeMap::new();
        let mut commitments = BTreeMap::new();
        for &i in who {
            let s = &shares[i];
            let (n, c) = Nonces::generate(s.key_package.signing_share(), &mut OsRng);
            let n = Nonces::decode(&n.encode()).unwrap();
            commitments.insert(s.id, Commitments::decode(&c.encode().unwrap()).unwrap());
            nonces.insert(s.id, n);
        }
        let ak = dkg::group_ak(&shares[0].public).unwrap();
        let package = SigningPackage::new(ak, actions, &commitments).unwrap();
        let package = SigningPackage::decode(&package.encode().unwrap()).unwrap();
        Round { package, nonces }
    }

    fn sign_all(
        shares: &[dkg::Share],
        who: &[usize],
        round: &Round,
        spends: &[Spend],
    ) -> Result<BTreeMap<SignerId, SignatureShares>, Error> {
        who.iter()
            .map(|&i| {
                let s = &shares[i];
                let out = sign(
                    &s.key_package,
                    s.id,
                    &round.nonces[&s.id],
                    &round.package,
                    spends,
                )?;
                Ok((s.id, SignatureShares::decode(&out.encode()?)?))
            })
            .collect()
    }

    fn sign_with(
        shares: &[dkg::Share],
        who: &[usize],
        n_spends: usize,
    ) -> Result<Vec<[u8; 64]>, Error> {
        let spends: Vec<Spend> = (0..n_spends).map(|_| random_spend()).collect();
        let round = round1(shares, who, (0..n_spends as u16).map(|a| a * 2).collect());
        let parts = sign_all(shares, who, &round, &spends)?;
        aggregate(&shares[0].public, &round.package, &parts, &spends)
    }

    #[test]
    fn two_of_three_any_pair_signs() {
        let shares = dkg::run_local(3, 2, &mut OsRng).unwrap();
        for pair in [[0, 1], [0, 2], [1, 2]] {
            sign_with(&shares, &pair, 1).unwrap();
        }
    }

    #[test]
    fn three_of_five_signs_several_spends() {
        let shares = dkg::run_local(5, 3, &mut OsRng).unwrap();
        assert_eq!(sign_with(&shares, &[0, 2, 4], 3).unwrap().len(), 3);
        assert_eq!(sign_with(&shares, &[1, 2, 3], 16).unwrap().len(), 16);
    }

    #[test]
    fn below_threshold_fails() {
        let shares = dkg::run_local(3, 2, &mut OsRng).unwrap();
        assert!(sign_with(&shares, &[1], 1).is_err());
    }

    #[test]
    fn wrong_share_is_rejected_with_culprit() {
        let shares = dkg::run_local(3, 2, &mut OsRng).unwrap();
        let spends = vec![random_spend(), random_spend()];
        let round = round1(&shares, &[0, 2], vec![0, 1]);
        let mut parts = sign_all(&shares, &[0, 2], &round, &spends).unwrap();
        // Участник 3 подписал другое сообщение во второй трате.
        let mut other = spends.clone();
        other[1] = random_spend();
        let s = &shares[2];
        let bad = sign(&s.key_package, 3, &round.nonces[&3], &round.package, &other).unwrap();
        parts.insert(3, bad);
        match aggregate(&shares[0].public, &round.package, &parts, &spends) {
            Err(Error::InvalidShares(ids)) => assert_eq!(ids, vec![3]),
            other => panic!("ожидалась InvalidShares, получено {other:?}"),
        }
    }

    #[test]
    fn signer_rejects_foreign_commitments() {
        let shares = dkg::run_local(3, 2, &mut OsRng).unwrap();
        let round = round1(&shares, &[0, 1], vec![0]);
        // Координатор подменил nonces участника 1 чужими: commitments в пакете не его.
        let (fresh, _) = Nonces::generate(shares[0].key_package.signing_share(), &mut OsRng);
        let err = sign(
            &shares[0].key_package,
            1,
            &fresh,
            &round.package,
            &[random_spend()],
        );
        assert!(matches!(err, Err(Error::PackageMismatch(_))));
    }

    #[test]
    fn signer_rejects_other_fund() {
        let a = dkg::run_local(3, 2, &mut OsRng).unwrap();
        let b = dkg::run_local(3, 2, &mut OsRng).unwrap();
        let round = round1(&a, &[0, 1], vec![0]);
        let err = sign(
            &b[0].key_package,
            1,
            &round.nonces[&1],
            &round.package,
            &[random_spend()],
        );
        assert!(matches!(err, Err(Error::PackageMismatch(_))));
    }

    #[test]
    fn group_package_roundtrip_gives_same_fvk() {
        let shares = dkg::run_local(3, 2, &mut OsRng).unwrap();
        let encoded: Vec<Vec<u8>> = shares
            .iter()
            .map(|s| {
                GroupPublicPackage::new(s.public.clone(), &s.sk)
                    .unwrap()
                    .encode()
                    .unwrap()
            })
            .collect();
        assert!(
            encoded.windows(2).all(|w| w[0] == w[1]),
            "у всех участников одинаковый пакет"
        );
        let decoded = GroupPublicPackage::decode(&encoded[0]).unwrap();
        assert_eq!(decoded.signer_ids().unwrap(), vec![1, 2, 3]);
        assert_eq!(decoded.threshold(), Some(2));
        let expected = crate::keys::group_fvk(&shares[0].sk, &decoded.ak).unwrap();
        assert_eq!(decoded.fvk().unwrap().to_bytes(), expected.to_bytes());
    }

    #[test]
    fn group_package_with_foreign_ak_is_rejected() {
        let a = dkg::run_local(3, 2, &mut OsRng).unwrap();
        let b = dkg::run_local(3, 2, &mut OsRng).unwrap();
        let mut bytes = GroupPublicPackage::new(a[0].public.clone(), &a[0].sk)
            .unwrap()
            .encode()
            .unwrap();
        let ak_b = dkg::group_ak(&b[0].public).unwrap();
        bytes[1..33].copy_from_slice(&ak_b);
        assert!(GroupPublicPackage::decode(&bytes).is_err());
    }
}
