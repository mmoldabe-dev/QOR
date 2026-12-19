use crate::frost;

#[derive(Debug, thiserror::Error)]
pub enum Error {
    #[error("неверный формат: {0}")]
    Malformed(&'static str),
    #[error("неизвестная версия формата: {0}")]
    UnknownVersion(u8),
    #[error("ключ невалиден: {0}")]
    InvalidKey(&'static str),
    /// Пакет подписи собран не для этого участника, фонда или commitments.
    #[error("пакет подписи не совпадает: {0}")]
    PackageMismatch(&'static str),
    /// Доли подписи этих участников (frost_identifier) не прошли проверку.
    #[error("неверные доли подписи: {0:?}")]
    InvalidShares(Vec<u8>),
    #[error("frost: {0}")]
    Frost(#[from] frost::Error),
}
