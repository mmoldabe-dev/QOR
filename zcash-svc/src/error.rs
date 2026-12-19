//! Ошибки сервиса и их перевод в gRPC-статус с `ErrorDetail` (см. errors.proto).

use prost::Message;
use tonic::Code;

use crate::pb::{ErrorDetail, ErrorReason};

#[derive(Debug, thiserror::Error)]
pub enum SvcError {
    #[error("{message}")]
    Reason {
        code: Code,
        reason: ErrorReason,
        message: String,
        member_ids: Vec<String>,
    },
    /// Сбой внутри сервиса. Текст уходит в лог, клиенту только код.
    #[error("внутренняя ошибка: {0}")]
    Internal(String),
}

pub type SvcResult<T> = Result<T, SvcError>;

impl SvcError {
    pub fn new(reason: ErrorReason, message: impl Into<String>) -> Self {
        let code = match reason {
            ErrorReason::Unspecified => Code::Unknown,
            ErrorReason::InvalidInput
            | ErrorReason::InvalidAddress
            | ErrorReason::InvalidCommitment
            | ErrorReason::InvalidSignatureShare => Code::InvalidArgument,
            ErrorReason::FundNotFound
            | ErrorReason::PackageNotFound
            | ErrorReason::TransactionNotFound
            | ErrorReason::OperationalWalletNotFound => Code::NotFound,
            ErrorReason::RequestConflict => Code::AlreadyExists,
            ErrorReason::InsufficientFunds
            | ErrorReason::TooManyNotes
            | ErrorReason::FeeLimitExceeded
            | ErrorReason::CommitmentReused
            | ErrorReason::PackageClosed
            | ErrorReason::PackageAlreadySubmitted
            | ErrorReason::OperationalWalletDisabled => Code::FailedPrecondition,
            ErrorReason::NetworkUnavailable | ErrorReason::WalletSyncing => Code::Unavailable,
        };
        Self::Reason {
            code,
            reason,
            message: message.into(),
            member_ids: Vec::new(),
        }
    }

    pub fn with_members(mut self, ids: Vec<String>) -> Self {
        if let Self::Reason { member_ids, .. } = &mut self {
            *member_ids = ids;
        }
        self
    }

    pub fn invalid(message: impl Into<String>) -> Self {
        Self::new(ErrorReason::InvalidInput, message)
    }

    pub fn internal(e: impl std::fmt::Display) -> Self {
        Self::Internal(e.to_string())
    }

    pub fn code(&self) -> Code {
        match self {
            Self::Reason { code, .. } => *code,
            Self::Internal(_) => Code::Internal,
        }
    }
}

/// google.rpc.Status: Go-клиент читает детали через status.Details().
#[derive(Clone, PartialEq, Message)]
struct RpcStatus {
    #[prost(int32, tag = "1")]
    code: i32,
    #[prost(string, tag = "2")]
    message: String,
    #[prost(message, repeated, tag = "3")]
    details: Vec<prost_types::Any>,
}

impl From<SvcError> for tonic::Status {
    fn from(e: SvcError) -> Self {
        match e {
            SvcError::Reason {
                code,
                reason,
                message,
                member_ids,
            } => {
                let detail = ErrorDetail {
                    reason: reason as i32,
                    member_ids,
                };
                let status = RpcStatus {
                    code: code as i32,
                    message: message.clone(),
                    details: vec![prost_types::Any {
                        type_url: "type.googleapis.com/zcash.v1.ErrorDetail".into(),
                        value: detail.encode_to_vec(),
                    }],
                };
                tonic::Status::with_details(code, message, status.encode_to_vec().into())
            }
            SvcError::Internal(_) => tonic::Status::internal("internal error"),
        }
    }
}

impl From<rusqlite::Error> for SvcError {
    fn from(e: rusqlite::Error) -> Self {
        Self::Internal(format!("sqlite: {e}"))
    }
}
