//! Ключ фонда FROST для Zcash (ZIP 2005) и форматы байтов между signer-wasm и zcash-svc.
//!
//! Форматы описаны в `api/proto/README.md`. Роли: участник (signer-wasm) делает
//! commitments и доли подписи, координатор (zcash-svc) собирает подпись.

pub mod dkg;
mod error;
pub mod keys;
pub mod sign;
pub mod wire;

pub use error::Error;
pub use reddsa::frost::redpallas as frost;

/// Столько commitments присылает участник, поэтому не больше стольких трат в транзакции.
pub const MAX_SPENDS: usize = 16;
