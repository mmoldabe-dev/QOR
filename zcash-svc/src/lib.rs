//! zcash-svc как библиотека: бинарник и пример сквозной проверки собраны из неё.

pub mod cache;
pub mod chain;
pub mod config;
pub mod error;
pub mod metrics;
pub mod service;
pub mod store;
pub mod wallet;
pub mod worker;

pub mod pb {
    #![allow(clippy::all, clippy::unwrap_used, clippy::expect_used, clippy::panic)]
    tonic::include_proto!("zcash.v1");
}
