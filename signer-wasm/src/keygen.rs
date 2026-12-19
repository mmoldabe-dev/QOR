//! Создание ключа фонда: DKG FROST из трёх шагов и общий `sk` для ключа просмотра.
//!
//! Раунд 1. Участник публикует `public_package = [1] || commit(c_i) || round1::Package`
//! и транспортный ключ X25519. `c_i` это его вклад в `sk` (см. `qor_frost::dkg`).
//!
//! Раунд 2. Каждому другому участнику уходит `[1] || nonce:24 || XChaCha20-Poly1305(c_i || round2::Package)`.
//! Ключ шифрования выводится из X25519 двух участников и хеша всех пакетов первого раунда
//! (транскрипта), поэтому подменённый первый раунд не расшифруется. Код безопасности это
//! тот же транскрипт: у всех участников он совпадает, только если сервер всем отдал одно и то же.
//!
//! Финал. Участник расшифровывает пакеты, сверяет `c_j` с commitments, получает долю
//! FROST и общий `sk`, приводит ключ к чётному y и собирает `group_public_package`.

use std::collections::{BTreeMap, BTreeSet};

use base64::Engine as _;
use base64::engine::general_purpose::STANDARD as B64;
use chacha20poly1305::aead::{Aead, KeyInit, Payload};
use chacha20poly1305::{XChaCha20Poly1305, XNonce};
use qor_frost::frost::keys::EvenY as _;
use qor_frost::wire::{GroupPublicPackage, SignerId, identifier};
use qor_frost::{dkg, frost};
use rand_core::{CryptoRng, RngCore};
use serde::{Deserialize, Serialize};
use serde_bytes::ByteBuf;
use x25519_dalek::{PublicKey, StaticSecret};
use zeroize::Zeroizing;

use crate::error::{Result, input, internal, keygen};
use crate::share::KeyShare;
use crate::types::*;

const VERSION: u8 = 1;
const STATE_VERSION: u8 = 1;
const AAD: &[u8] = b"QOR keygen round2 v1";
/// Не больше стольких участников: идентификатор занимает один байт.
const MAX_PARTICIPANTS: usize = 255;

pub(crate) fn b64(s: &str, what: &str) -> Result<Vec<u8>> {
    B64.decode(s)
        .map_err(|_| input(format!("{what}: не base64")))
}

pub(crate) fn to_b64(bytes: &[u8]) -> String {
    B64.encode(bytes)
}

fn blake2b<const N: usize>(personal: &[u8; 16], parts: &[&[u8]]) -> [u8; N] {
    let mut h = blake2b_simd::Params::new()
        .hash_length(N)
        .personal(personal)
        .to_state();
    for p in parts {
        h.update(p);
    }
    let mut out = [0u8; N];
    out.copy_from_slice(h.finalize().as_bytes());
    out
}

/// Длина и байты: чтобы разные разбиения строк не давали один хеш.
fn framed(bytes: &[u8]) -> Vec<u8> {
    let len = u32::try_from(bytes.len()).unwrap_or(u32::MAX);
    let mut out = Vec::with_capacity(4 + bytes.len());
    out.extend_from_slice(&len.to_be_bytes());
    out.extend_from_slice(bytes);
    out
}

fn sk_commitment(session_id: &str, id: SignerId, contribution: &[u8; 32]) -> [u8; 32] {
    blake2b(
        b"QOR_SkCommit_v1\0",
        &[&framed(session_id.as_bytes()), &[id], contribution],
    )
}

#[derive(Clone, Serialize, Deserialize)]
struct Peer {
    member_id: String,
    id: SignerId,
}

#[derive(Clone, Serialize, Deserialize)]
struct PeerRound1 {
    member_id: String,
    id: SignerId,
    transport_key: [u8; 32],
    public_package: Vec<u8>,
}

impl PeerRound1 {
    fn commitment(&self) -> Result<[u8; 32]> {
        Ok(split_public_package(&self.public_package, &self.member_id)?.0)
    }

    fn frost_package(&self) -> Result<frost::keys::dkg::round1::Package> {
        Ok(split_public_package(&self.public_package, &self.member_id)?.1)
    }
}

#[derive(Serialize, Deserialize)]
struct Ceremony {
    session_id: String,
    fund_id: String,
    threshold: u16,
    me: SignerId,
}

#[derive(Serialize, Deserialize)]
enum State {
    Round1 {
        ceremony: Ceremony,
        peers: Vec<Peer>,
        frost_secret: Zeroizing<Vec<u8>>,
        contribution: Zeroizing<[u8; 32]>,
        transport_secret: Zeroizing<[u8; 32]>,
        public_package: Vec<u8>,
    },
    Round2 {
        ceremony: Ceremony,
        /// Все участники, включая текущего, по возрастанию id.
        peers: Vec<PeerRound1>,
        frost_secret: Zeroizing<Vec<u8>>,
        contribution: Zeroizing<[u8; 32]>,
        transport_secret: Zeroizing<[u8; 32]>,
        #[serde(with = "serde_bytes")]
        transcript: [u8; 64],
    },
}

impl State {
    fn encode(&self) -> Result<ByteBuf> {
        let body = Zeroizing::new(
            postcard::to_allocvec(self).map_err(|e| internal(format!("состояние: {e}")))?,
        );
        let mut out = Vec::with_capacity(1 + body.len());
        out.push(STATE_VERSION);
        out.extend_from_slice(&body);
        Ok(ByteBuf::from(out))
    }

    fn decode(bytes: &[u8]) -> Result<Self> {
        match bytes.split_first() {
            Some((&STATE_VERSION, body)) => {
                postcard::from_bytes(body).map_err(|_| input("state не разобрать"))
            }
            Some((v, _)) => Err(input(format!("неизвестная версия state: {v}"))),
            None => Err(input("state пустой")),
        }
    }
}

fn parse_identifier(member_id: &str, b64_id: &str) -> Result<SignerId> {
    match b64(b64_id, "identifier")?.as_slice() {
        [id] if *id != 0 => Ok(*id),
        _ => Err(input(format!(
            "identifier участника {member_id} должен быть одним ненулевым байтом"
        ))),
    }
}

fn validate(input_: &KeygenStartInput) -> Result<(Vec<Peer>, SignerId)> {
    let n = input_.participants.len();
    if !(2..=MAX_PARTICIPANTS).contains(&n) {
        return Err(input(format!("участников {n}, нужно от 2 до 255")));
    }
    if input_.threshold < 2 || usize::from(input_.threshold) > n {
        return Err(input(format!(
            "порог {} при {n} участниках",
            input_.threshold
        )));
    }
    if input_.keygen_session_id.is_empty() || input_.fund_id.is_empty() {
        return Err(input("пустой keygenSessionId или fundId"));
    }
    let mut peers = Vec::with_capacity(n);
    let mut ids = BTreeSet::new();
    let mut members = BTreeSet::new();
    for p in &input_.participants {
        let id = parse_identifier(&p.member_id, &p.identifier)?;
        if !ids.insert(id) || !members.insert(p.member_id.clone()) {
            return Err(input(format!("участник {} повторяется", p.member_id)));
        }
        peers.push(Peer {
            member_id: p.member_id.clone(),
            id,
        });
    }
    peers.sort_by_key(|p| p.id);
    let me = peers
        .iter()
        .find(|p| p.member_id == input_.my_member_id)
        .map(|p| p.id)
        .ok_or_else(|| input("текущего участника нет в списке"))?;
    Ok((peers, me))
}

fn split_public_package(
    bytes: &[u8],
    member_id: &str,
) -> Result<([u8; 32], frost::keys::dkg::round1::Package)> {
    let bad = |m: &str| keygen(Some(member_id), format!("пакет первого раунда: {m}"));
    let (&v, rest) = bytes.split_first().ok_or_else(|| bad("пустой"))?;
    if v != VERSION {
        return Err(bad("неизвестная версия"));
    }
    if rest.len() < 32 {
        return Err(bad("обрывается"));
    }
    let (commit, package) = rest.split_at(32);
    let package =
        frost::keys::dkg::round1::Package::deserialize(package).map_err(|_| bad("не разобрать"))?;
    let mut c = [0u8; 32];
    c.copy_from_slice(commit);
    Ok((c, package))
}

fn transcript(ceremony: &Ceremony, peers: &[PeerRound1]) -> [u8; 64] {
    let mut parts: Vec<Vec<u8>> = vec![
        framed(ceremony.session_id.as_bytes()),
        framed(ceremony.fund_id.as_bytes()),
        ceremony.threshold.to_be_bytes().to_vec(),
        vec![u8::try_from(peers.len()).unwrap_or(u8::MAX)],
    ];
    for p in peers {
        parts.push(vec![p.id]);
        parts.push(framed(p.member_id.as_bytes()));
        parts.push(p.transport_key.to_vec());
        parts.push(framed(&p.public_package));
    }
    let refs: Vec<&[u8]> = parts.iter().map(Vec::as_slice).collect();
    blake2b(b"QOR_KeygenTr_v1\0", &refs)
}

/// 25 цифр группами по 5 (~83 бита): подобрать два разных транскрипта с одним кодом
/// стоит порядка 2^41 попыток.
fn safety_code(transcript: &[u8; 64]) -> String {
    let h: [u8; 32] = blake2b(b"QOR_SafetyCode1\0", &[transcript]);
    let mut first = [0u8; 16];
    first.copy_from_slice(&h[..16]);
    let digits = format!("{:025}", u128::from_be_bytes(first) % 10u128.pow(25));
    digits
        .as_bytes()
        .chunks(5)
        .map(|c| String::from_utf8_lossy(c).into_owned())
        .collect::<Vec<_>>()
        .join(" ")
}

fn channel_key(
    my_secret: &StaticSecret,
    their_key: &PublicKey,
    sender: &PeerRound1,
    recipient: &PeerRound1,
    transcript: &[u8; 64],
) -> Option<Zeroizing<[u8; 32]>> {
    let shared = my_secret.diffie_hellman(their_key);
    if !shared.was_contributory() {
        return None;
    }
    Some(Zeroizing::new(blake2b(
        b"QOR_KeygenKey_v1",
        &[
            shared.as_bytes(),
            &sender.transport_key,
            &recipient.transport_key,
            transcript,
            &[sender.id, recipient.id],
        ],
    )))
}

fn encrypt<R: RngCore + CryptoRng>(
    key: &[u8; 32],
    plaintext: &[u8],
    rng: &mut R,
) -> Result<Vec<u8>> {
    let mut nonce = [0u8; 24];
    rng.fill_bytes(&mut nonce);
    let cipher = XChaCha20Poly1305::new(key.into());
    let ct = cipher
        .encrypt(
            XNonce::from_slice(&nonce),
            Payload {
                msg: plaintext,
                aad: AAD,
            },
        )
        .map_err(|_| internal("шифрование пакета"))?;
    let mut out = Vec::with_capacity(1 + 24 + ct.len());
    out.push(VERSION);
    out.extend_from_slice(&nonce);
    out.extend_from_slice(&ct);
    Ok(out)
}

fn decrypt(key: &[u8; 32], envelope: &[u8]) -> Option<Zeroizing<Vec<u8>>> {
    let (&v, rest) = envelope.split_first()?;
    if v != VERSION || rest.len() < 24 {
        return None;
    }
    let (nonce, ct) = rest.split_at(24);
    XChaCha20Poly1305::new(key.into())
        .decrypt(XNonce::from_slice(nonce), Payload { msg: ct, aad: AAD })
        .ok()
        .map(Zeroizing::new)
}

/// Участник по идентификатору FROST, для ошибок с виновным.
fn culprit_error(peers: &[PeerRound1], e: &frost::Error, what: &str) -> crate::SignerError {
    let culprit = e.culprits().into_iter().find_map(|c| {
        peers
            .iter()
            .find(|p| identifier(p.id).is_ok_and(|id| id == c))
            .map(|p| p.member_id.clone())
    });
    keygen(culprit.as_deref(), format!("{what}: {e}"))
}

pub fn round1<R: RngCore + CryptoRng>(
    input_: KeygenStartInput,
    rng: &mut R,
) -> Result<KeygenRound1Result> {
    let (peers, me) = validate(&input_)?;
    let n = u16::try_from(peers.len()).map_err(|_| input("слишком много участников"))?;
    let (secret, package) =
        frost::keys::dkg::part1(identifier(me)?, n, input_.threshold, &mut *rng)
            .map_err(|e| internal(format!("DKG part1: {e}")))?;
    let contribution = Zeroizing::new(dkg::sk_contribution(rng));
    let transport_secret = StaticSecret::random_from_rng(&mut *rng);
    let transport_key = PublicKey::from(&transport_secret);

    let mut public_package = vec![VERSION];
    public_package.extend_from_slice(&sk_commitment(&input_.keygen_session_id, me, &contribution));
    public_package.extend_from_slice(
        &package
            .serialize()
            .map_err(|e| internal(format!("пакет: {e}")))?,
    );

    let state = State::Round1 {
        ceremony: Ceremony {
            session_id: input_.keygen_session_id,
            fund_id: input_.fund_id,
            threshold: input_.threshold,
            me,
        },
        peers,
        frost_secret: Zeroizing::new(
            secret
                .serialize()
                .map_err(|e| internal(format!("секрет: {e}")))?,
        ),
        contribution,
        transport_secret: Zeroizing::new(transport_secret.to_bytes()),
        public_package: public_package.clone(),
    };
    Ok(KeygenRound1Result {
        state: state.encode()?,
        public_package: to_b64(&public_package),
        transport_public_key: to_b64(transport_key.as_bytes()),
    })
}

pub fn round2<R: RngCore + CryptoRng>(
    input_: KeygenRound2Input,
    rng: &mut R,
) -> Result<KeygenRound2Result> {
    let State::Round1 {
        ceremony,
        peers,
        frost_secret,
        contribution,
        transport_secret,
        public_package,
    } = State::decode(&input_.state)?
    else {
        return Err(input("state не первого раунда"));
    };
    if input_.participants.len() != peers.len() {
        return Err(input("состав участников изменился"));
    }

    let mut all = Vec::with_capacity(peers.len());
    for peer in &peers {
        let p = input_
            .participants
            .iter()
            .find(|p| p.member_id == peer.member_id)
            .ok_or_else(|| input(format!("нет участника {}", peer.member_id)))?;
        if parse_identifier(&p.member_id, &p.identifier)? != peer.id {
            return Err(input(format!(
                "identifier участника {} изменился",
                p.member_id
            )));
        }
        let transport_key: [u8; 32] = b64(&p.transport_public_key, "transportPublicKey")?
            .try_into()
            .map_err(|_| keygen(Some(&p.member_id), "транспортный ключ не 32 байта"))?;
        all.push(PeerRound1 {
            member_id: peer.member_id.clone(),
            id: peer.id,
            transport_key,
            public_package: b64(&p.round1_package, "round1Package")?,
        });
    }

    let secret = StaticSecret::from(*transport_secret);
    let mine = all
        .iter()
        .find(|p| p.id == ceremony.me)
        .ok_or_else(|| internal("себя нет в списке"))?
        .clone();
    if mine.public_package != public_package
        || mine.transport_key != *PublicKey::from(&secret).as_bytes()
    {
        return Err(keygen(
            Some(&mine.member_id),
            "сервер вернул чужой пакет первого раунда вместо нашего",
        ));
    }

    let mut others = BTreeMap::new();
    for p in all.iter().filter(|p| p.id != ceremony.me) {
        others.insert(identifier(p.id)?, p.frost_package()?);
    }
    let frost_secret = frost::keys::dkg::round1::SecretPackage::deserialize(&frost_secret)
        .map_err(|_| input("state: секрет первого раунда не разобрать"))?;
    let (secret2, packages) = frost::keys::dkg::part2(frost_secret, &others)
        .map_err(|e| culprit_error(&all, &e, "пакет первого раунда не прошёл проверку"))?;

    let transcript = transcript(&ceremony, &all);
    let mut outgoing = Vec::with_capacity(all.len() - 1);
    for p in all.iter().filter(|p| p.id != ceremony.me) {
        let package = packages
            .get(&identifier(p.id)?)
            .ok_or_else(|| internal("нет пакета второго раунда"))?;
        let mut plaintext = Zeroizing::new(Vec::new());
        plaintext.extend_from_slice(contribution.as_ref());
        plaintext.extend_from_slice(&Zeroizing::new(
            package
                .serialize()
                .map_err(|e| internal(format!("пакет: {e}")))?,
        ));
        let key = channel_key(
            &secret,
            &PublicKey::from(p.transport_key),
            &mine,
            p,
            &transcript,
        )
        .ok_or_else(|| keygen(Some(&p.member_id), "слабый транспортный ключ"))?;
        outgoing.push(OutgoingPackage {
            recipient_member_id: p.member_id.clone(),
            encrypted_package: to_b64(&encrypt(&key, &plaintext, rng)?),
        });
    }

    let state = State::Round2 {
        ceremony,
        peers: all,
        frost_secret: Zeroizing::new(
            secret2
                .serialize()
                .map_err(|e| internal(format!("секрет: {e}")))?,
        ),
        contribution,
        transport_secret,
        transcript,
    };
    Ok(KeygenRound2Result {
        state: state.encode()?,
        packages: outgoing,
        safety_code: safety_code(&transcript),
    })
}

pub fn finalize(input_: KeygenFinalizeInput) -> Result<KeygenFinalizeResult> {
    let State::Round2 {
        ceremony,
        peers,
        frost_secret,
        contribution,
        transport_secret,
        transcript,
    } = State::decode(&input_.state)?
    else {
        return Err(input("state не второго раунда"));
    };
    let secret = StaticSecret::from(*transport_secret);
    let mine = peers
        .iter()
        .find(|p| p.id == ceremony.me)
        .ok_or_else(|| internal("себя нет в списке"))?;

    if input_.received.len() != peers.len() - 1 {
        return Err(input(format!(
            "пакетов второго раунда {}, ожидалось {}",
            input_.received.len(),
            peers.len() - 1
        )));
    }
    let mut r1 = BTreeMap::new();
    let mut r2 = BTreeMap::new();
    let mut contributions = BTreeMap::new();
    contributions.insert(identifier(ceremony.me)?, *contribution);
    for p in peers.iter().filter(|p| p.id != ceremony.me) {
        let mut found = input_
            .received
            .iter()
            .filter(|r| r.sender_member_id == p.member_id);
        let (Some(envelope), None) = (found.next(), found.next()) else {
            return Err(input(format!(
                "от участника {} нужен ровно один пакет",
                p.member_id
            )));
        };
        let bad = |m: &str| keygen(Some(&p.member_id), m.to_owned());
        let key = channel_key(
            &secret,
            &PublicKey::from(p.transport_key),
            p,
            mine,
            &transcript,
        )
        .ok_or_else(|| bad("слабый транспортный ключ"))?;
        let plaintext = decrypt(&key, &b64(&envelope.encrypted_package, "encryptedPackage")?)
            .ok_or_else(|| bad("пакет второго раунда не расшифровать"))?;
        if plaintext.len() < 32 {
            return Err(bad("пакет второго раунда обрывается"));
        }
        let (c, package) = plaintext.split_at(32);
        let mut c_j = [0u8; 32];
        c_j.copy_from_slice(c);
        if sk_commitment(&ceremony.session_id, p.id, &c_j) != p.commitment()? {
            return Err(bad("вклад в ключ просмотра не совпал с commitment"));
        }
        let package = frost::keys::dkg::round2::Package::deserialize(package)
            .map_err(|_| bad("пакет второго раунда не разобрать"))?;
        let id = identifier(p.id)?;
        r1.insert(id, p.frost_package()?);
        r2.insert(id, package);
        contributions.insert(id, c_j);
    }
    if input_
        .received
        .iter()
        .any(|r| !peers.iter().any(|p| p.member_id == r.sender_member_id))
    {
        return Err(input("пакет от постороннего участника"));
    }

    let secret2 = frost::keys::dkg::round2::SecretPackage::deserialize(&frost_secret)
        .map_err(|_| input("state: секрет второго раунда не разобрать"))?;
    let (key_package, public) = frost::keys::dkg::part3(&secret2, &r1, &r2)
        .map_err(|e| culprit_error(&peers, &e, "доля ключа не прошла проверку"))?;
    let sk = dkg::combine_sk(&contributions)?;
    let even = public.has_even_y();
    let key_package = key_package.into_even_y(Some(even));
    let public = public.into_even_y(Some(even));

    let group = GroupPublicPackage::new(public, &sk)?;
    let group_bytes = group.encode()?;
    let share = KeyShare::new(ceremony.fund_id.clone(), ceremony.me, key_package, group)?;
    Ok(KeygenFinalizeResult {
        key_share: ByteBuf::from(share.encode()?.to_vec()),
        group_public_package: to_b64(&group_bytes),
    })
}
