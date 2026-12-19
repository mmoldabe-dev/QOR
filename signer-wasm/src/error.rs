/// Ошибка с кодом из `SignerErrorCode` в signer.d.ts.
#[derive(Debug, thiserror::Error)]
pub enum SignerError {
    #[error("{0}")]
    InvalidInput(String),
    #[error("{message}")]
    InvalidKeygenPackage {
        message: String,
        member_id: Option<String>,
    },
    #[error("{0}")]
    TransactionMismatch(String),
    #[error("{0}")]
    PackageMismatch(String),
    #[error("{0}")]
    Internal(String),
}

impl SignerError {
    pub fn code(&self) -> &'static str {
        match self {
            Self::InvalidInput(_) => "invalid_input",
            Self::InvalidKeygenPackage { .. } => "invalid_keygen_package",
            Self::TransactionMismatch(_) => "transaction_mismatch",
            Self::PackageMismatch(_) => "package_mismatch",
            Self::Internal(_) => "internal",
        }
    }

    pub fn member_id(&self) -> Option<&str> {
        match self {
            Self::InvalidKeygenPackage { member_id, .. } => member_id.as_deref(),
            _ => None,
        }
    }
}

pub type Result<T> = std::result::Result<T, SignerError>;

pub(crate) fn input(msg: impl Into<String>) -> SignerError {
    SignerError::InvalidInput(msg.into())
}

pub(crate) fn mismatch(msg: impl Into<String>) -> SignerError {
    SignerError::TransactionMismatch(msg.into())
}

pub(crate) fn keygen(member_id: Option<&str>, msg: impl Into<String>) -> SignerError {
    SignerError::InvalidKeygenPackage {
        message: msg.into(),
        member_id: member_id.map(str::to_owned),
    }
}

pub(crate) fn internal(msg: impl Into<String>) -> SignerError {
    SignerError::Internal(msg.into())
}

impl From<qor_frost::Error> for SignerError {
    fn from(e: qor_frost::Error) -> Self {
        use qor_frost::Error as E;
        match e {
            E::Malformed(_) | E::UnknownVersion(_) | E::InvalidKey(_) => input(e.to_string()),
            E::PackageMismatch(_) => SignerError::PackageMismatch(e.to_string()),
            E::InvalidShares(_) | E::Frost(_) => internal(e.to_string()),
        }
    }
}

impl From<qor_frost::frost::Error> for SignerError {
    fn from(e: qor_frost::frost::Error) -> Self {
        internal(format!("frost: {e}"))
    }
}
