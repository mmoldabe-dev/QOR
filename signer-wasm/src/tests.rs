#![allow(clippy::unwrap_used, clippy::expect_used, clippy::panic)]

use std::collections::BTreeMap;

use base64::Engine as _;
use base64::engine::general_purpose::STANDARD as B64;
use qor_frost::wire::{Commitments, GroupPublicPackage, Nonces, SigningPackage};
use rand_core::{OsRng, RngCore};
use serde_bytes::ByteBuf;

use super::*;

fn member(i: u8) -> String {
    format!("member-{i}")
}

fn start(n: u8, t: u16, me: u8) -> KeygenStartInput {
    KeygenStartInput {
        keygen_session_id: "kg-1".into(),
        fund_id: "fund-1".into(),
        threshold: t,
        my_member_id: member(me),
        participants: (1..=n)
            .map(|i| KeygenMember {
                member_id: member(i),
                identifier: B64.encode([i]),
            })
            .collect(),
    }
}

/// Что сервер раздаёт после первого раунда. `tamper` может подменить чужой пакет в
/// представлении конкретного участника.
struct Ceremony {
    states: Vec<ByteBuf>,
    r1: Vec<KeygenRound1Result>,
}

fn round1_all(n: u8, t: u16) -> Ceremony {
    let r1: Vec<_> = (1..=n)
        .map(|i| keygen_round1(start(n, t, i)).unwrap())
        .collect();
    Ceremony {
        states: r1.iter().map(|r| r.state.clone()).collect(),
        r1,
    }
}

impl Ceremony {
    fn view(&self) -> Vec<KeygenMemberRound1> {
        self.r1
            .iter()
            .enumerate()
            .map(|(k, r)| {
                let i = u8::try_from(k + 1).unwrap();
                KeygenMemberRound1 {
                    member_id: member(i),
                    identifier: B64.encode([i]),
                    round1_package: r.public_package.clone(),
                    transport_public_key: r.transport_public_key.clone(),
                }
            })
            .collect()
    }

    fn round2(&self, me: u8, view: Vec<KeygenMemberRound1>) -> Result<KeygenRound2Result> {
        keygen_round2(KeygenRound2Input {
            state: self.states[usize::from(me - 1)].clone(),
            participants: view,
        })
    }
}

fn inbox(r2: &[KeygenRound2Result], me: u8) -> Vec<IncomingPackage> {
    r2.iter()
        .enumerate()
        .flat_map(|(k, r)| {
            let sender = member(u8::try_from(k + 1).unwrap());
            r.packages
                .iter()
                .filter(|p| p.recipient_member_id == member(me))
                .map(move |p| IncomingPackage {
                    sender_member_id: sender.clone(),
                    encrypted_package: p.encrypted_package.clone(),
                })
        })
        .collect()
}

fn full_keygen(n: u8, t: u16) -> (Vec<KeygenRound2Result>, Vec<KeygenFinalizeResult>) {
    let c = round1_all(n, t);
    let r2: Vec<_> = (1..=n).map(|i| c.round2(i, c.view()).unwrap()).collect();
    let fin = (1..=n)
        .map(|i| {
            keygen_finalize(KeygenFinalizeInput {
                state: r2[usize::from(i - 1)].state.clone(),
                received: inbox(&r2, i),
            })
            .unwrap()
        })
        .collect();
    (r2, fin)
}

/// Доли подписывают случайное сообщение через тот же путь, что и в продукте.
fn signs(fin: &[KeygenFinalizeResult], who: &[usize]) {
    let shares: Vec<KeyShare> = fin
        .iter()
        .map(|f| KeyShare::decode(&f.key_share).unwrap())
        .collect();
    let group =
        GroupPublicPackage::decode(&B64.decode(&fin[0].group_public_package).unwrap()).unwrap();

    let mut alpha_wide = [0u8; 64];
    OsRng.fill_bytes(&mut alpha_wide);
    let alpha = ff::PrimeField::to_repr(&<pasta_curves::pallas::Scalar as ff::FromUniformBytes<
        64,
    >>::from_uniform_bytes(&alpha_wide));
    let mut sighash = [0u8; 32];
    OsRng.fill_bytes(&mut sighash);
    let spend = qor_frost::sign::Spend { sighash, alpha };

    let mut nonces = BTreeMap::new();
    let mut commitments = BTreeMap::new();
    for &k in who {
        let c = create_commitment(&fin[k].key_share).unwrap();
        let decoded = Commitments::decode(&B64.decode(&c.commitment).unwrap()).unwrap();
        commitments.insert(shares[k].id, decoded);
        nonces.insert(shares[k].id, Nonces::decode(&c.nonces).unwrap());
    }
    let package = SigningPackage::new(group.ak, vec![0], &commitments).unwrap();
    let mut sig_shares = BTreeMap::new();
    for &k in who {
        let id = shares[k].id;
        let s = qor_frost::sign::sign(&shares[k].key_package, id, &nonces[&id], &package, &[spend])
            .unwrap();
        sig_shares.insert(id, s);
    }
    qor_frost::sign::aggregate(&group.public, &package, &sig_shares, &[spend]).unwrap();
}

#[test]
fn keygen_2_of_3_gives_same_key_and_code() {
    let (r2, fin) = full_keygen(3, 2);
    assert!(r2.iter().all(|r| r.safety_code == r2[0].safety_code));
    assert_eq!(r2[0].safety_code.len(), 29);
    assert!(
        fin.iter()
            .all(|f| f.group_public_package == fin[0].group_public_package)
    );
    for (k, f) in fin.iter().enumerate() {
        let share = KeyShare::decode(&f.key_share).unwrap();
        assert_eq!(usize::from(share.id), k + 1);
        assert_eq!(share.fund_id, "fund-1");
    }
    signs(&fin, &[0, 2]);
    signs(&fin, &[1, 2]);
}

#[test]
fn keygen_3_of_5_signs() {
    let (_, fin) = full_keygen(5, 3);
    signs(&fin, &[0, 2, 4]);
    signs(&fin, &[1, 2, 3]);
}

#[test]
fn ceremonies_give_different_keys() {
    let (_, a) = full_keygen(2, 2);
    let (_, b) = full_keygen(2, 2);
    assert_ne!(a[0].group_public_package, b[0].group_public_package);
}

#[test]
fn server_swapping_round1_package_changes_safety_code_and_breaks_keygen() {
    let c = round1_all(3, 2);
    let honest = c.round2(1, c.view()).unwrap();

    // Сервер показывает участнику 2 пакет и ключ участника 1 из другой церемонии.
    let other = keygen_round1(start(3, 2, 1)).unwrap();
    let mut view = c.view();
    view[0].round1_package = other.public_package;
    view[0].transport_public_key = other.transport_public_key;
    let fooled = c.round2(2, view).unwrap();
    assert_ne!(honest.safety_code, fooled.safety_code);

    let r3 = c.round2(3, c.view()).unwrap();
    let r2 = vec![honest, fooled, r3];
    let err = keygen_finalize(KeygenFinalizeInput {
        state: r2[1].state.clone(),
        received: inbox(&r2, 2),
    })
    .err()
    .unwrap();
    assert_eq!(err.code(), "invalid_keygen_package");
    assert_eq!(err.member_id(), Some("member-1"));
}

#[test]
fn server_replacing_own_package_is_detected() {
    let c = round1_all(2, 2);
    let mut view = c.view();
    let other = keygen_round1(start(2, 2, 1)).unwrap();
    view[0].round1_package = other.public_package;
    let err = c.round2(1, view).err().unwrap();
    assert_eq!(err.code(), "invalid_keygen_package");
    assert_eq!(err.member_id(), Some("member-1"));
}

#[test]
fn corrupted_round2_package_names_sender() {
    let c = round1_all(3, 2);
    let mut r2: Vec<_> = (1..=3).map(|i| c.round2(i, c.view()).unwrap()).collect();
    let target = r2[2]
        .packages
        .iter_mut()
        .find(|p| p.recipient_member_id == member(1))
        .unwrap();
    let mut bytes = B64.decode(&target.encrypted_package).unwrap();
    let last = bytes.len() - 1;
    bytes[last] ^= 1;
    target.encrypted_package = B64.encode(bytes);

    let err = keygen_finalize(KeygenFinalizeInput {
        state: r2[0].state.clone(),
        received: inbox(&r2, 1),
    })
    .err()
    .unwrap();
    assert_eq!(err.code(), "invalid_keygen_package");
    assert_eq!(err.member_id(), Some("member-3"));
}

#[test]
fn package_for_someone_else_does_not_decrypt() {
    let c = round1_all(3, 2);
    let r2: Vec<_> = (1..=3).map(|i| c.round2(i, c.view()).unwrap()).collect();
    // Участнику 1 подсовывают пакет, который участник 3 шифровал для участника 2.
    let mut received = inbox(&r2, 1);
    let for_two = r2[2]
        .packages
        .iter()
        .find(|p| p.recipient_member_id == member(2))
        .unwrap();
    for r in &mut received {
        if r.sender_member_id == member(3) {
            r.encrypted_package = for_two.encrypted_package.clone();
        }
    }
    let err = keygen_finalize(KeygenFinalizeInput {
        state: r2[0].state.clone(),
        received,
    })
    .err()
    .unwrap();
    assert_eq!(err.member_id(), Some("member-3"));
}

#[test]
fn input_validation() {
    let mut bad = start(3, 2, 1);
    bad.threshold = 4;
    assert_eq!(keygen_round1(bad).err().unwrap().code(), "invalid_input");

    let mut bad = start(3, 2, 1);
    bad.my_member_id = "stranger".into();
    assert_eq!(keygen_round1(bad).err().unwrap().code(), "invalid_input");

    let mut bad = start(3, 2, 1);
    bad.participants[1].identifier = B64.encode([1]);
    assert_eq!(keygen_round1(bad).err().unwrap().code(), "invalid_input");

    let mut bad = start(3, 2, 1);
    bad.participants[0].identifier = B64.encode([0]);
    assert_eq!(keygen_round1(bad).err().unwrap().code(), "invalid_input");

    // Состояние второго раунда нельзя подать в round2, пакетов должно быть n-1.
    let c = round1_all(3, 2);
    let r2: Vec<_> = (1..=3).map(|i| c.round2(i, c.view()).unwrap()).collect();
    let err = keygen_round2(KeygenRound2Input {
        state: r2[0].state.clone(),
        participants: c.view(),
    })
    .err()
    .unwrap();
    assert_eq!(err.code(), "invalid_input");
    let mut received = inbox(&r2, 1);
    received.pop();
    let err = keygen_finalize(KeygenFinalizeInput {
        state: r2[0].state.clone(),
        received,
    })
    .err()
    .unwrap();
    assert_eq!(err.code(), "invalid_input");
    assert!(create_commitment(&[1, 2, 3]).is_err());
}

#[test]
fn key_share_from_another_fund_is_rejected() {
    let (_, a) = full_keygen(2, 2);
    let (_, b) = full_keygen(2, 2);
    let share_a = KeyShare::decode(&a[0].key_share).unwrap();
    let group_b =
        GroupPublicPackage::decode(&B64.decode(&b[0].group_public_package).unwrap()).unwrap();
    assert!(KeyShare::new("fund-1".into(), share_a.id, share_a.key_package, group_b).is_err());
}

#[test]
fn nonces_are_fresh_each_time() {
    let (_, fin) = full_keygen(2, 2);
    let a = create_commitment(&fin[0].key_share).unwrap();
    let b = create_commitment(&fin[0].key_share).unwrap();
    assert_ne!(a.commitment, b.commitment);
    assert_ne!(a.nonces, b.nonces);
}
