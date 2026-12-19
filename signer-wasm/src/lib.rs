//! Подписант QOR: создание ключа фонда и частичная подпись FROST на устройстве участника.
//!
//! Интерфейс для фронта описан в `signer.d.ts`; здесь те же методы на Rust, а `wasm`
//! отдаёт их в JavaScript. Форматы байтов, общие с zcash-svc, лежат в `qor-frost`.

mod check;
mod error;
mod keygen;
mod share;
pub mod types;
#[cfg(target_arch = "wasm32")]
mod wasm;

pub use error::{Result, SignerError};
pub use share::KeyShare;

use qor_frost::wire::{Nonces, SignatureShares, SigningPackage, decode_payload};
use rand_core::OsRng;
use serde_bytes::ByteBuf;
use zeroize::Zeroizing;

use crate::error::input;
use crate::keygen::{b64, to_b64};
use crate::types::*;

pub fn keygen_round1(input: KeygenStartInput) -> Result<KeygenRound1Result> {
    keygen::round1(input, &mut OsRng)
}

pub fn keygen_round2(input: KeygenRound2Input) -> Result<KeygenRound2Result> {
    keygen::round2(input, &mut OsRng)
}

pub fn keygen_finalize(input: KeygenFinalizeInput) -> Result<KeygenFinalizeResult> {
    keygen::finalize(input)
}

/// Commitments на 16 трат и одноразовые nonces к ним.
pub fn create_commitment(key_share: &[u8]) -> Result<CommitmentResult> {
    let share = KeyShare::decode(key_share)?;
    let (nonces, commitments) = Nonces::generate(share.key_package.signing_share(), &mut OsRng);
    Ok(CommitmentResult {
        nonces: ByteBuf::from(nonces.encode().to_vec()),
        commitment: to_b64(&commitments.encode()?),
    })
}

/// Проверяет транзакцию против `approved` и только потом подписывает.
pub fn sign(input_: SignInput) -> Result<SignResult> {
    let key_share = Zeroizing::new(input_.key_share.into_vec());
    let nonces = Zeroizing::new(input_.nonces.into_vec());
    let share = KeyShare::decode(&key_share)?;
    let nonces = Nonces::decode(&nonces).map_err(|e| input(format!("nonces: {e}")))?;
    let package = SigningPackage::decode(&b64(&input_.package, "package")?)
        .map_err(|e| input(format!("package: {e}")))?;
    let payload = b64(&input_.verification_payload, "verificationPayload")?;
    let pczt = decode_payload(&payload).map_err(|e| input(format!("verificationPayload: {e}")))?;

    if package.ak != share.group.ak {
        return Err(SignerError::PackageMismatch("пакет другого фонда".into()));
    }
    let fvk = share.group.fvk()?;
    let checked = check::check(pczt, &package, &fvk, &input_.approved)?;
    let shares: SignatureShares = qor_frost::sign::sign(
        &share.key_package,
        share.id,
        &nonces,
        &package,
        &checked.spends,
    )?;
    Ok(SignResult {
        signature_share: to_b64(&shares.encode()?),
        fee_zat: checked.fee.to_string(),
    })
}

#[cfg(test)]
mod tests;
