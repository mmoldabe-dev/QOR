//! Форматы байтов v1. Первый байт каждого формата это версия.
//!
//! Числа big-endian, ключи и скаляры в кодировке Pallas (32 байта).

use std::collections::BTreeMap;

use orchard::keys::{FullViewingKey, SpendingKey};
use rand_core::{CryptoRng, RngCore};
use zeroize::Zeroizing;

use crate::frost::round1::{NonceCommitment, SigningCommitments, SigningNonces};
use crate::frost::round2::SignatureShare;
use crate::{Error, MAX_SPENDS, dkg, frost, keys};

type Nonce = frost_core::round1::Nonce<frost::PallasBlake2b512>;

pub const VERSION: u8 = 1;

/// `frost_identifier` участника фонда, от 1 до 255.
pub type SignerId = u8;

pub fn identifier(id: SignerId) -> Result<frost::Identifier, Error> {
    if id == 0 {
        return Err(Error::Malformed("frost_identifier 0"));
    }
    frost::Identifier::try_from(u16::from(id)).map_err(Error::from)
}

struct Reader<'a> {
    buf: &'a [u8],
}

impl<'a> Reader<'a> {
    fn new(buf: &'a [u8]) -> Result<Self, Error> {
        let (&v, rest) = buf.split_first().ok_or(Error::Malformed("пусто"))?;
        if v != VERSION {
            return Err(Error::UnknownVersion(v));
        }
        Ok(Self { buf: rest })
    }

    fn take(&mut self, n: usize) -> Result<&'a [u8], Error> {
        if self.buf.len() < n {
            return Err(Error::Malformed("данные обрываются"));
        }
        let (head, rest) = self.buf.split_at(n);
        self.buf = rest;
        Ok(head)
    }

    fn array<const N: usize>(&mut self) -> Result<[u8; N], Error> {
        let mut out = [0u8; N];
        out.copy_from_slice(self.take(N)?);
        Ok(out)
    }

    fn u8(&mut self) -> Result<u8, Error> {
        Ok(self.array::<1>()?[0])
    }

    fn u16(&mut self) -> Result<u16, Error> {
        Ok(u16::from_be_bytes(self.array()?))
    }

    fn rest(self) -> &'a [u8] {
        self.buf
    }

    fn finish(self) -> Result<(), Error> {
        if self.buf.is_empty() {
            Ok(())
        } else {
            Err(Error::Malformed("лишние байты в конце"))
        }
    }
}

fn put32(out: &mut Vec<u8>, bytes: &[u8]) -> Result<(), Error> {
    if bytes.len() != 32 {
        return Err(Error::Malformed("ожидалось 32 байта"));
    }
    out.extend_from_slice(bytes);
    Ok(())
}

fn put_commitment(out: &mut Vec<u8>, c: &SigningCommitments) -> Result<(), Error> {
    put32(out, &c.hiding().serialize()?)?;
    put32(out, &c.binding().serialize()?)
}

fn read_commitment(r: &mut Reader<'_>) -> Result<SigningCommitments, Error> {
    let hiding = NonceCommitment::deserialize(r.take(32)?)?;
    let binding = NonceCommitment::deserialize(r.take(32)?)?;
    Ok(SigningCommitments::new(hiding, binding))
}

/// `group_public_package`: `[1] || ak || nk || rivk || PublicKeyPackage`.
///
/// Содержит ключ просмотра фонда: не логировать.
pub struct GroupPublicPackage {
    pub ak: [u8; 32],
    pub nk: [u8; 32],
    pub rivk: [u8; 32],
    pub public: frost::keys::PublicKeyPackage,
}

impl GroupPublicPackage {
    /// Участник после DKG: `public` уже приведён к чётному y.
    pub fn new(public: frost::keys::PublicKeyPackage, sk: &SpendingKey) -> Result<Self, Error> {
        let ak = dkg::group_ak(&public)?;
        let nk = keys::nk(sk);
        let rivk = keys::rivk_ext(&keys::qk(&keys::qsk(sk)), &ak, &nk);
        Ok(Self {
            ak,
            nk,
            rivk,
            public,
        })
    }

    pub fn encode(&self) -> Result<Vec<u8>, Error> {
        let mut out = vec![VERSION];
        out.extend_from_slice(&self.ak);
        out.extend_from_slice(&self.nk);
        out.extend_from_slice(&self.rivk);
        out.extend_from_slice(&self.public.serialize()?);
        Ok(out)
    }

    /// Проверяет, что `ak` совпадает с групповым ключом FROST и что ключ просмотра валиден.
    pub fn decode(bytes: &[u8]) -> Result<Self, Error> {
        let mut r = Reader::new(bytes)?;
        let ak = r.array()?;
        let nk = r.array()?;
        let rivk = r.array()?;
        let public = frost::keys::PublicKeyPackage::deserialize(r.rest())?;
        if dkg::group_ak(&public)? != ak {
            return Err(Error::InvalidKey("ak не совпадает с групповым ключом"));
        }
        let package = Self {
            ak,
            nk,
            rivk,
            public,
        };
        package.fvk()?;
        Ok(package)
    }

    pub fn fvk(&self) -> Result<FullViewingKey, Error> {
        keys::fvk_from_parts(&self.ak, &self.nk, &self.rivk)
    }

    /// `frost_identifier` всех участников DKG по возрастанию.
    pub fn signer_ids(&self) -> Result<Vec<SignerId>, Error> {
        let shares = self.public.verifying_shares();
        let mut ids = Vec::new();
        for id in 1..=u8::MAX {
            if shares.contains_key(&identifier(id)?) {
                ids.push(id);
            }
        }
        if ids.len() != shares.len() {
            return Err(Error::Malformed("идентификатор участника вне 1..255"));
        }
        Ok(ids)
    }

    /// Порог, если пакет его хранит.
    pub fn threshold(&self) -> Option<u16> {
        self.public.min_signers()
    }
}

/// `commitment`: `[1] || 16 × (hiding || binding)`.
#[derive(Clone, PartialEq, Eq)]
pub struct Commitments(pub Vec<SigningCommitments>);

impl Commitments {
    pub fn encode(&self) -> Result<Vec<u8>, Error> {
        let mut out = vec![VERSION];
        for c in &self.0 {
            put_commitment(&mut out, c)?;
        }
        Ok(out)
    }

    pub fn decode(bytes: &[u8]) -> Result<Self, Error> {
        let mut r = Reader::new(bytes)?;
        let list = (0..MAX_SPENDS)
            .map(|_| read_commitment(&mut r))
            .collect::<Result<_, _>>()?;
        r.finish()?;
        Ok(Self(list))
    }
}

/// Одноразовые nonces участника к `Commitments`. Секрет: `[1] || 16 × (hiding || binding)`.
pub struct Nonces(pub Vec<SigningNonces>);

impl Nonces {
    pub fn generate<R: RngCore + CryptoRng>(
        share: &frost::keys::SigningShare,
        rng: &mut R,
    ) -> (Self, Commitments) {
        let nonces: Vec<SigningNonces> = (0..MAX_SPENDS)
            .map(|_| SigningNonces::new(share, rng))
            .collect();
        let commitments = nonces.iter().map(|n| *n.commitments()).collect();
        (Self(nonces), Commitments(commitments))
    }

    pub fn commitments(&self) -> Commitments {
        Commitments(self.0.iter().map(|n| *n.commitments()).collect())
    }

    pub fn encode(&self) -> Zeroizing<Vec<u8>> {
        let mut out = Zeroizing::new(Vec::with_capacity(1 + MAX_SPENDS * 64));
        out.push(VERSION);
        for n in &self.0 {
            out.extend_from_slice(&n.hiding().serialize());
            out.extend_from_slice(&n.binding().serialize());
        }
        out
    }

    pub fn decode(bytes: &[u8]) -> Result<Self, Error> {
        let mut r = Reader::new(bytes)?;
        let mut list = Vec::with_capacity(MAX_SPENDS);
        for _ in 0..MAX_SPENDS {
            let hiding = Nonce::deserialize(r.take(32)?)?;
            let binding = Nonce::deserialize(r.take(32)?)?;
            list.push(SigningNonces::from_nonces(hiding, binding));
        }
        r.finish()?;
        Ok(Self(list))
    }
}

/// `package`: что подписывать и чьи commitments участвуют.
///
/// `[1] || ak || n_actions:u8 || action:u16 × n || n_signers:u8 || (id:u8 || commitment × n_actions) × n_signers`.
/// Для траты с номером k в списке берётся k-й commitment каждого подписанта.
/// Само сообщение (sighash) и рандомизатор участник берёт из `verification_payload`.
#[derive(Clone, PartialEq, Eq)]
pub struct SigningPackage {
    pub ak: [u8; 32],
    /// Номера действий в бандле Ironwood, которые подписывает группа.
    pub actions: Vec<u16>,
    pub signers: BTreeMap<SignerId, Vec<SigningCommitments>>,
}

impl SigningPackage {
    /// Пакет из commitments подписантов: берутся первые `actions.len()` из 16.
    pub fn new(
        ak: [u8; 32],
        actions: Vec<u16>,
        signers: &BTreeMap<SignerId, Commitments>,
    ) -> Result<Self, Error> {
        if actions.is_empty() || actions.len() > MAX_SPENDS {
            return Err(Error::Malformed("число трат вне 1..16"));
        }
        let signers = signers
            .iter()
            .map(|(id, c)| (*id, c.0.iter().take(actions.len()).copied().collect()))
            .collect();
        let package = Self {
            ak,
            actions,
            signers,
        };
        package.check()?;
        Ok(package)
    }

    fn check(&self) -> Result<(), Error> {
        if self.actions.is_empty() || self.actions.len() > MAX_SPENDS {
            return Err(Error::Malformed("число трат вне 1..16"));
        }
        let mut sorted = self.actions.clone();
        sorted.sort_unstable();
        sorted.dedup();
        if sorted.len() != self.actions.len() {
            return Err(Error::Malformed("трата повторяется"));
        }
        if self.signers.is_empty() || self.signers.contains_key(&0) {
            return Err(Error::Malformed("нет подписантов"));
        }
        if self.signers.values().any(|c| c.len() != self.actions.len()) {
            return Err(Error::Malformed("commitments не по числу трат"));
        }
        Ok(())
    }

    pub fn encode(&self) -> Result<Vec<u8>, Error> {
        self.check()?;
        let mut out = vec![VERSION];
        out.extend_from_slice(&self.ak);
        out.push(self.actions.len() as u8);
        for a in &self.actions {
            out.extend_from_slice(&a.to_be_bytes());
        }
        out.push(
            u8::try_from(self.signers.len())
                .map_err(|_| Error::Malformed("слишком много подписантов"))?,
        );
        for (id, list) in &self.signers {
            out.push(*id);
            for c in list {
                put_commitment(&mut out, c)?;
            }
        }
        Ok(out)
    }

    pub fn decode(bytes: &[u8]) -> Result<Self, Error> {
        let mut r = Reader::new(bytes)?;
        let ak = r.array()?;
        let n = usize::from(r.u8()?);
        let actions = (0..n).map(|_| r.u16()).collect::<Result<Vec<_>, _>>()?;
        let m = r.u8()?;
        let mut signers = BTreeMap::new();
        for _ in 0..m {
            let id = r.u8()?;
            let list = (0..n)
                .map(|_| read_commitment(&mut r))
                .collect::<Result<_, _>>()?;
            if signers.insert(id, list).is_some() {
                return Err(Error::Malformed("подписант повторяется"));
            }
        }
        r.finish()?;
        let package = Self {
            ak,
            actions,
            signers,
        };
        package.check()?;
        Ok(package)
    }

    /// Пакет FROST для траты с номером `k` в списке.
    pub fn frost_package(
        &self,
        k: usize,
        sighash: &[u8; 32],
    ) -> Result<frost::SigningPackage, Error> {
        let mut commitments = BTreeMap::new();
        for (id, list) in &self.signers {
            let c = list
                .get(k)
                .ok_or(Error::Malformed("нет commitment для траты"))?;
            commitments.insert(identifier(*id)?, *c);
        }
        Ok(frost::SigningPackage::new(commitments, sighash))
    }
}

/// `signature_share`: `[1] || n:u8 || доля × n`, по одной на каждую трату пакета.
pub struct SignatureShares(pub Vec<SignatureShare>);

impl SignatureShares {
    pub fn encode(&self) -> Result<Vec<u8>, Error> {
        let mut out = vec![VERSION];
        out.push(u8::try_from(self.0.len()).map_err(|_| Error::Malformed("слишком много долей"))?);
        for s in &self.0 {
            put32(&mut out, &s.serialize())?;
        }
        Ok(out)
    }

    pub fn decode(bytes: &[u8]) -> Result<Self, Error> {
        let mut r = Reader::new(bytes)?;
        let n = usize::from(r.u8()?);
        if n == 0 || n > MAX_SPENDS {
            return Err(Error::Malformed("число долей вне 1..16"));
        }
        let list = (0..n)
            .map(|_| SignatureShare::deserialize(r.take(32)?).map_err(Error::from))
            .collect::<Result<_, _>>()?;
        r.finish()?;
        Ok(Self(list))
    }
}

/// `verification_payload`: `[1] || PCZT`.
pub fn encode_payload(pczt: &[u8]) -> Vec<u8> {
    let mut out = Vec::with_capacity(1 + pczt.len());
    out.push(VERSION);
    out.extend_from_slice(pczt);
    out
}

pub fn decode_payload(bytes: &[u8]) -> Result<&[u8], Error> {
    let r = Reader::new(bytes)?;
    Ok(r.rest())
}
