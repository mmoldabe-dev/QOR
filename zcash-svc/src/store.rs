//! Собственная БД сервиса (svc.sqlite): фонды, пакеты подписи, идемпотентность и
//! журнал событий. Ноты и транзакции хранит кошелёк (wallet.sqlite).

use std::path::Path;
use std::sync::Mutex;
use std::time::Duration;

use rusqlite::{Connection, OptionalExtension, params};

use crate::error::{SvcError, SvcResult};
use crate::pb::{ErrorReason, TransactionEvent};

const SCHEMA: &str = "
CREATE TABLE IF NOT EXISTS funds (
    fund_id TEXT PRIMARY KEY,
    account_uuid BLOB NOT NULL UNIQUE,
    group_package BLOB NOT NULL,
    threshold INTEGER NOT NULL,
    birthday_height INTEGER NOT NULL,
    address TEXT NOT NULL,
    ufvk TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS fund_signers (
    fund_id TEXT NOT NULL REFERENCES funds(fund_id),
    member_id TEXT NOT NULL,
    frost_identifier INTEGER NOT NULL,
    PRIMARY KEY (fund_id, member_id),
    UNIQUE (fund_id, frost_identifier)
);
CREATE TABLE IF NOT EXISTS member_addresses (
    fund_id TEXT NOT NULL REFERENCES funds(fund_id),
    member_id TEXT NOT NULL,
    address TEXT NOT NULL,
    PRIMARY KEY (fund_id, member_id)
);
CREATE TABLE IF NOT EXISTS requests (
    method TEXT NOT NULL,
    request_id TEXT NOT NULL,
    fingerprint BLOB NOT NULL,
    response BLOB NOT NULL,
    PRIMARY KEY (method, request_id)
);
CREATE TABLE IF NOT EXISTS packages (
    package_id TEXT PRIMARY KEY,
    fund_id TEXT NOT NULL REFERENCES funds(fund_id),
    state TEXT NOT NULL,
    pczt BLOB NOT NULL,
    proposal BLOB NOT NULL,
    lock_owner BLOB NOT NULL,
    package BLOB NOT NULL,
    fee_zat INTEGER NOT NULL,
    amount_zat INTEGER NOT NULL,
    expiry_height INTEGER NOT NULL,
    txid TEXT UNIQUE,
    raw_tx BLOB,
    mined_height INTEGER,
    last_sent_at INTEGER
);
CREATE INDEX IF NOT EXISTS packages_state ON packages (state);
CREATE TABLE IF NOT EXISTS package_signers (
    package_id TEXT NOT NULL REFERENCES packages(package_id),
    member_id TEXT NOT NULL,
    frost_identifier INTEGER NOT NULL,
    PRIMARY KEY (package_id, member_id)
);
-- Повтор nonce раскрывает долю ключа, поэтому commitment принимается один раз навсегда.
CREATE TABLE IF NOT EXISTS used_commitments (
    digest BLOB PRIMARY KEY,
    package_id TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS events (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    kind INTEGER NOT NULL,
    fund_id TEXT NOT NULL,
    txid TEXT NOT NULL,
    output_index INTEGER NOT NULL,
    address TEXT NOT NULL,
    amount_zat INTEGER NOT NULL,
    fee_zat INTEGER NOT NULL,
    confirmations INTEGER NOT NULL,
    failure_reason INTEGER NOT NULL,
    UNIQUE (kind, fund_id, txid, output_index)
);
-- Операционный кошелёк фонда: счёт с ключом траты, выведенным из сида сервиса.
CREATE TABLE IF NOT EXISTS operational_wallets (
    fund_id TEXT PRIMARY KEY REFERENCES funds(fund_id),
    account_uuid BLOB NOT NULL UNIQUE,
    account_index INTEGER NOT NULL UNIQUE,
    birthday_height INTEGER NOT NULL,
    address TEXT NOT NULL
);
";

/// Колонки, добавленные после первой версии схемы: (таблица, колонка, определение).
const ADDED_COLUMNS: &[(&str, &str, &str)] = &[
    ("packages", "operational", "INTEGER NOT NULL DEFAULT 0"),
    ("events", "operational", "INTEGER NOT NULL DEFAULT 0"),
];

fn migrate(conn: &Connection) -> rusqlite::Result<()> {
    for (table, column, definition) in ADDED_COLUMNS {
        let exists: bool = conn.query_row(
            &format!("SELECT COUNT(*) > 0 FROM pragma_table_info('{table}') WHERE name = ?1"),
            [column],
            |r| r.get(0),
        )?;
        if !exists {
            conn.execute_batch(&format!(
                "ALTER TABLE {table} ADD COLUMN {column} {definition}"
            ))?;
        }
    }
    Ok(())
}

#[derive(Debug, Clone)]
pub struct Fund {
    pub fund_id: String,
    pub account_uuid: [u8; 16],
    pub group_package: Vec<u8>,
    pub threshold: u32,
    pub birthday_height: u32,
    pub address: String,
    pub ufvk: String,
}

#[derive(Debug, Clone)]
pub struct OperationalWallet {
    pub fund_id: String,
    pub account_uuid: [u8; 16],
    /// Номер счёта ZIP 32 под сидом сервиса.
    pub account_index: u32,
    pub birthday_height: u32,
    pub address: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Signer {
    pub member_id: String,
    pub frost_identifier: u8,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum PackageState {
    /// Собран, ноты заблокированы, ждёт подписей.
    Built,
    Cancelled,
    /// Не подписан до истечения срока транзакции.
    Expired,
    /// Подписан и сохранён в кошельке, отправка ещё не подтверждена.
    Signed,
    Broadcast,
    Confirmed,
    /// Отправлен, но не попал в блок до истечения срока.
    Failed,
}

impl PackageState {
    fn as_str(self) -> &'static str {
        match self {
            Self::Built => "built",
            Self::Cancelled => "cancelled",
            Self::Expired => "expired",
            Self::Signed => "signed",
            Self::Broadcast => "broadcast",
            Self::Confirmed => "confirmed",
            Self::Failed => "failed",
        }
    }

    fn parse(s: &str) -> rusqlite::Result<Self> {
        Ok(match s {
            "built" => Self::Built,
            "cancelled" => Self::Cancelled,
            "expired" => Self::Expired,
            "signed" => Self::Signed,
            "broadcast" => Self::Broadcast,
            "confirmed" => Self::Confirmed,
            "failed" => Self::Failed,
            _ => return Err(rusqlite::Error::InvalidQuery),
        })
    }
}

#[derive(Debug, Clone)]
pub struct Package {
    pub package_id: String,
    pub fund_id: String,
    pub state: PackageState,
    pub pczt: Vec<u8>,
    pub proposal: Vec<u8>,
    pub lock_owner: [u8; 32],
    /// Закодированный `qor_frost::wire::SigningPackage`.
    pub package: Vec<u8>,
    pub fee_zat: i64,
    pub amount_zat: i64,
    pub expiry_height: u32,
    pub txid: Option<String>,
    pub raw_tx: Option<Vec<u8>>,
    pub mined_height: Option<u32>,
    pub last_sent_at: Option<i64>,
    pub signers: Vec<Signer>,
    /// Платёж операционного кошелька: подписан сервисом, без подписантов и commitments.
    pub operational: bool,
}

pub struct Store {
    conn: Mutex<Connection>,
}

fn blob<const N: usize>(v: Vec<u8>) -> rusqlite::Result<[u8; N]> {
    v.try_into().map_err(|_| rusqlite::Error::InvalidQuery)
}

impl Store {
    pub fn open(path: &Path) -> SvcResult<Self> {
        let conn = Connection::open(path)?;
        conn.busy_timeout(Duration::from_secs(30))?;
        conn.pragma_update(None, "journal_mode", "WAL")?;
        conn.pragma_update(None, "foreign_keys", "ON")?;
        conn.execute_batch(SCHEMA)?;
        migrate(&conn)?;
        Ok(Self {
            conn: Mutex::new(conn),
        })
    }

    fn with<T>(&self, f: impl FnOnce(&mut Connection) -> rusqlite::Result<T>) -> SvcResult<T> {
        let mut conn = self
            .conn
            .lock()
            .map_err(|_| SvcError::internal("store mutex poisoned"))?;
        Ok(f(&mut conn)?)
    }

    /// Ответ на уже выполненный запрос. Тот же request_id с другими данными даёт конфликт.
    pub fn stored_response(
        &self,
        method: &str,
        request_id: &str,
        fingerprint: &[u8],
    ) -> SvcResult<Option<Vec<u8>>> {
        let row: Option<(Vec<u8>, Vec<u8>)> = self.with(|c| {
            c.query_row(
                "SELECT fingerprint, response FROM requests WHERE method = ?1 AND request_id = ?2",
                params![method, request_id],
                |r| Ok((r.get(0)?, r.get(1)?)),
            )
            .optional()
        })?;
        match row {
            None => Ok(None),
            Some((fp, response)) if fp == fingerprint => Ok(Some(response)),
            Some(_) => Err(SvcError::new(
                ErrorReason::RequestConflict,
                "request_id уже использован с другими данными",
            )),
        }
    }

    pub fn save_response(
        &self,
        method: &str,
        request_id: &str,
        fingerprint: &[u8],
        response: &[u8],
    ) -> SvcResult<()> {
        self.with(|c| {
            c.execute(
                "INSERT OR IGNORE INTO requests (method, request_id, fingerprint, response) VALUES (?1, ?2, ?3, ?4)",
                params![method, request_id, fingerprint, response],
            )
        })?;
        Ok(())
    }

    fn fund_row(r: &rusqlite::Row<'_>) -> rusqlite::Result<Fund> {
        Ok(Fund {
            fund_id: r.get(0)?,
            account_uuid: blob(r.get(1)?)?,
            group_package: r.get(2)?,
            threshold: r.get(3)?,
            birthday_height: r.get(4)?,
            address: r.get(5)?,
            ufvk: r.get(6)?,
        })
    }

    const FUND_COLUMNS: &str =
        "fund_id, account_uuid, group_package, threshold, birthday_height, address, ufvk";

    pub fn fund(&self, fund_id: &str) -> SvcResult<Option<Fund>> {
        self.with(|c| {
            c.query_row(
                &format!(
                    "SELECT {} FROM funds WHERE fund_id = ?1",
                    Self::FUND_COLUMNS
                ),
                [fund_id],
                Self::fund_row,
            )
            .optional()
        })
    }

    pub fn require_fund(&self, fund_id: &str) -> SvcResult<Fund> {
        self.fund(fund_id)?
            .ok_or_else(|| SvcError::new(ErrorReason::FundNotFound, "фонд не найден"))
    }

    pub fn funds(&self) -> SvcResult<Vec<Fund>> {
        self.with(|c| {
            let mut st = c.prepare(&format!("SELECT {} FROM funds", Self::FUND_COLUMNS))?;
            st.query_map([], Self::fund_row)?.collect()
        })
    }

    pub fn insert_fund(&self, fund: &Fund, signers: &[Signer]) -> SvcResult<()> {
        self.with(|c| {
            let tx = c.transaction()?;
            tx.execute(
                &format!("INSERT INTO funds ({}) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)", Self::FUND_COLUMNS),
                params![
                    fund.fund_id,
                    fund.account_uuid.as_slice(),
                    fund.group_package,
                    fund.threshold,
                    fund.birthday_height,
                    fund.address,
                    fund.ufvk
                ],
            )?;
            for s in signers {
                tx.execute(
                    "INSERT INTO fund_signers (fund_id, member_id, frost_identifier) VALUES (?1, ?2, ?3)",
                    params![fund.fund_id, s.member_id, s.frost_identifier],
                )?;
            }
            tx.commit()
        })
    }

    pub fn signers(&self, fund_id: &str) -> SvcResult<Vec<Signer>> {
        self.with(|c| {
            let mut st = c.prepare(
                "SELECT member_id, frost_identifier FROM fund_signers WHERE fund_id = ?1 ORDER BY frost_identifier",
            )?;
            st.query_map([fund_id], |r| Ok(Signer { member_id: r.get(0)?, frost_identifier: r.get(1)? }))?.collect()
        })
    }

    pub fn member_address(&self, fund_id: &str, member_id: &str) -> SvcResult<Option<String>> {
        self.with(|c| {
            c.query_row(
                "SELECT address FROM member_addresses WHERE fund_id = ?1 AND member_id = ?2",
                [fund_id, member_id],
                |r| r.get(0),
            )
            .optional()
        })
    }

    pub fn save_member_address(
        &self,
        fund_id: &str,
        member_id: &str,
        address: &str,
    ) -> SvcResult<()> {
        self.with(|c| {
            c.execute(
                "INSERT OR IGNORE INTO member_addresses (fund_id, member_id, address) VALUES (?1, ?2, ?3)",
                [fund_id, member_id, address],
            )
        })?;
        Ok(())
    }

    pub fn operational_wallet(&self, fund_id: &str) -> SvcResult<Option<OperationalWallet>> {
        self.with(|c| {
            c.query_row(
                "SELECT fund_id, account_uuid, account_index, birthday_height, address
                 FROM operational_wallets WHERE fund_id = ?1",
                [fund_id],
                Self::operational_row,
            )
            .optional()
        })
    }

    pub fn operational_wallets(&self) -> SvcResult<Vec<OperationalWallet>> {
        self.with(|c| {
            let mut st = c.prepare(
                "SELECT fund_id, account_uuid, account_index, birthday_height, address FROM operational_wallets",
            )?;
            st.query_map([], Self::operational_row)?.collect()
        })
    }

    fn operational_row(r: &rusqlite::Row<'_>) -> rusqlite::Result<OperationalWallet> {
        Ok(OperationalWallet {
            fund_id: r.get(0)?,
            account_uuid: blob(r.get(1)?)?,
            account_index: r.get(2)?,
            birthday_height: r.get(3)?,
            address: r.get(4)?,
        })
    }

    pub fn insert_operational_wallet(&self, w: &OperationalWallet) -> SvcResult<()> {
        self.with(|c| {
            c.execute(
                "INSERT INTO operational_wallets (fund_id, account_uuid, account_index, birthday_height, address)
                 VALUES (?1, ?2, ?3, ?4, ?5)",
                params![
                    w.fund_id,
                    w.account_uuid.as_slice(),
                    w.account_index,
                    w.birthday_height,
                    w.address
                ],
            )
        })?;
        Ok(())
    }

    /// Хоть один из commitments уже принят раньше.
    pub fn used_commitments(&self, digests: &[[u8; 32]]) -> SvcResult<Vec<usize>> {
        self.with(|c| {
            let mut st = c.prepare("SELECT 1 FROM used_commitments WHERE digest = ?1")?;
            let mut used = Vec::new();
            for (i, d) in digests.iter().enumerate() {
                if st.exists([d.as_slice()])? {
                    used.push(i);
                }
            }
            Ok(used)
        })
    }

    /// Сохраняет пакет и навсегда помечает его commitments. `false`, если commitment уже был.
    pub fn insert_package(&self, p: &Package, digests: &[[u8; 32]]) -> SvcResult<bool> {
        self.with(|c| {
            let tx = c.transaction()?;
            tx.execute(
                "INSERT INTO packages (package_id, fund_id, state, pczt, proposal, lock_owner, package,
                    fee_zat, amount_zat, expiry_height, operational)
                 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11)",
                params![
                    p.package_id,
                    p.fund_id,
                    p.state.as_str(),
                    p.pczt,
                    p.proposal,
                    p.lock_owner.as_slice(),
                    p.package,
                    p.fee_zat,
                    p.amount_zat,
                    p.expiry_height,
                    p.operational
                ],
            )?;
            for s in &p.signers {
                tx.execute(
                    "INSERT INTO package_signers (package_id, member_id, frost_identifier) VALUES (?1, ?2, ?3)",
                    params![p.package_id, s.member_id, s.frost_identifier],
                )?;
            }
            for d in digests {
                let n = tx.execute(
                    "INSERT OR IGNORE INTO used_commitments (digest, package_id) VALUES (?1, ?2)",
                    params![d.as_slice(), p.package_id],
                )?;
                if n == 0 {
                    return Ok(false);
                }
            }
            tx.commit()?;
            Ok(true)
        })
    }

    fn load_package(
        c: &Connection,
        where_sql: &str,
        arg: &str,
    ) -> rusqlite::Result<Option<Package>> {
        let p = c
            .query_row(
                &format!(
                    "SELECT package_id, fund_id, state, pczt, proposal, lock_owner, package, fee_zat, amount_zat,
                        expiry_height, txid, raw_tx, mined_height, last_sent_at, operational
                     FROM packages WHERE {where_sql}"
                ),
                [arg],
                |r| {
                    Ok(Package {
                        package_id: r.get(0)?,
                        fund_id: r.get(1)?,
                        state: PackageState::parse(&r.get::<_, String>(2)?)?,
                        pczt: r.get(3)?,
                        proposal: r.get(4)?,
                        lock_owner: blob(r.get(5)?)?,
                        package: r.get(6)?,
                        fee_zat: r.get(7)?,
                        amount_zat: r.get(8)?,
                        expiry_height: r.get(9)?,
                        txid: r.get(10)?,
                        raw_tx: r.get(11)?,
                        mined_height: r.get(12)?,
                        last_sent_at: r.get(13)?,
                        signers: Vec::new(),
                        operational: r.get(14)?,
                    })
                },
            )
            .optional()?;
        let Some(mut p) = p else { return Ok(None) };
        let mut st = c.prepare(
            "SELECT member_id, frost_identifier FROM package_signers WHERE package_id = ?1 ORDER BY frost_identifier",
        )?;
        p.signers = st
            .query_map([&p.package_id], |r| {
                Ok(Signer {
                    member_id: r.get(0)?,
                    frost_identifier: r.get(1)?,
                })
            })?
            .collect::<rusqlite::Result<_>>()?;
        Ok(Some(p))
    }

    pub fn package(&self, package_id: &str) -> SvcResult<Option<Package>> {
        self.with(|c| Self::load_package(c, "package_id = ?1", package_id))
    }

    pub fn package_by_txid(&self, txid: &str) -> SvcResult<Option<Package>> {
        self.with(|c| Self::load_package(c, "txid = ?1", txid))
    }

    /// Пакеты, за которыми ещё нужно следить.
    pub fn open_packages(&self) -> SvcResult<Vec<Package>> {
        let ids: Vec<String> = self.with(|c| {
            let mut st = c.prepare(
                "SELECT package_id FROM packages WHERE state IN ('built', 'signed', 'broadcast')",
            )?;
            st.query_map([], |r| r.get(0))?.collect()
        })?;
        let mut out = Vec::with_capacity(ids.len());
        for id in ids {
            if let Some(p) = self.package(&id)? {
                out.push(p);
            }
        }
        Ok(out)
    }

    /// Меняет состояние, только если оно всё ещё `from`. `false`: кто-то успел раньше.
    pub fn transition(
        &self,
        package_id: &str,
        from: PackageState,
        to: PackageState,
    ) -> SvcResult<bool> {
        let n = self.with(|c| {
            c.execute(
                "UPDATE packages SET state = ?3 WHERE package_id = ?1 AND state = ?2",
                params![package_id, from.as_str(), to.as_str()],
            )
        })?;
        Ok(n == 1)
    }

    pub fn mark_signed(&self, package_id: &str, txid: &str, raw_tx: &[u8]) -> SvcResult<()> {
        self.with(|c| {
            c.execute(
                "UPDATE packages SET state = 'signed', txid = ?2, raw_tx = ?3 WHERE package_id = ?1 AND state = 'built'",
                params![package_id, txid, raw_tx],
            )
        })?;
        Ok(())
    }

    /// Попытка отправки. `accepted`: сеть приняла транзакцию, пакет становится `broadcast`.
    pub fn mark_sent(&self, package_id: &str, now: i64, accepted: bool) -> SvcResult<()> {
        self.with(|c| {
            c.execute(
                "UPDATE packages SET last_sent_at = ?2,
                    state = CASE WHEN ?3 AND state = 'signed' THEN 'broadcast' ELSE state END
                 WHERE package_id = ?1",
                params![package_id, now, accepted],
            )
        })?;
        Ok(())
    }

    pub fn set_mined_height(&self, package_id: &str, height: Option<u32>) -> SvcResult<()> {
        self.with(|c| {
            c.execute(
                "UPDATE packages SET mined_height = ?2 WHERE package_id = ?1",
                params![package_id, height],
            )
        })?;
        Ok(())
    }

    /// Добавляет событие, если такого ещё не было. `true`, если добавлено.
    pub fn insert_event(&self, e: &TransactionEvent) -> SvcResult<bool> {
        let n = self.with(|c| {
            c.execute(
                // Не INSERT OR IGNORE: пропущенная вставка тратила бы номер курсора.
                "INSERT INTO events (kind, fund_id, txid, output_index, address, amount_zat, fee_zat,
                    confirmations, failure_reason, operational)
                 SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10
                 WHERE NOT EXISTS (SELECT 1 FROM events
                     WHERE kind = ?1 AND fund_id = ?2 AND txid = ?3 AND output_index = ?4)",
                params![
                    e.kind,
                    e.fund_id,
                    e.txid,
                    e.output_index,
                    e.address,
                    e.amount_zat,
                    e.fee_zat,
                    e.confirmations,
                    e.failure_reason,
                    e.operational
                ],
            )
        })?;
        Ok(n == 1)
    }

    pub fn events_after(&self, seq: i64, limit: u32) -> SvcResult<Vec<TransactionEvent>> {
        self.with(|c| {
            let mut st = c.prepare(
                "SELECT seq, kind, fund_id, txid, output_index, address, amount_zat, fee_zat, confirmations,
                    failure_reason, operational FROM events WHERE seq > ?1 ORDER BY seq LIMIT ?2",
            )?;
            st.query_map(params![seq, limit], |r| {
                Ok(TransactionEvent {
                    cursor: r.get::<_, i64>(0)?.to_string(),
                    kind: r.get(1)?,
                    fund_id: r.get(2)?,
                    txid: r.get(3)?,
                    output_index: r.get(4)?,
                    address: r.get(5)?,
                    amount_zat: r.get(6)?,
                    fee_zat: r.get(7)?,
                    confirmations: r.get(8)?,
                    failure_reason: r.get(9)?,
                    operational: r.get(10)?,
                })
            })?
            .collect()
        })
    }
}

#[cfg(test)]
#[allow(clippy::unwrap_used)]
mod tests {
    use super::*;

    fn store() -> Store {
        let dir = std::env::temp_dir().join(format!("zcash-svc-test-{}", uuid::Uuid::new_v4()));
        std::fs::create_dir_all(&dir).unwrap();
        Store::open(&dir.join("svc.sqlite")).unwrap()
    }

    fn fund(s: &Store) {
        let f = Fund {
            fund_id: "f1".into(),
            account_uuid: [1; 16],
            group_package: vec![1],
            threshold: 2,
            birthday_height: 10,
            address: "utest1".into(),
            ufvk: "uviewtest1".into(),
        };
        s.insert_fund(
            &f,
            &[Signer {
                member_id: "m1".into(),
                frost_identifier: 1,
            }],
        )
        .unwrap();
    }

    fn package(id: &str) -> Package {
        Package {
            package_id: id.into(),
            fund_id: "f1".into(),
            state: PackageState::Built,
            pczt: vec![],
            proposal: vec![],
            lock_owner: [0; 32],
            package: vec![],
            fee_zat: 2000,
            amount_zat: 1,
            expiry_height: 100,
            txid: None,
            raw_tx: None,
            mined_height: None,
            last_sent_at: None,
            signers: vec![Signer {
                member_id: "m1".into(),
                frost_identifier: 1,
            }],
            operational: false,
        }
    }

    #[test]
    fn commitment_is_accepted_once() {
        let s = store();
        fund(&s);
        assert!(s.insert_package(&package("p1"), &[[7; 32]]).unwrap());
        assert_eq!(s.used_commitments(&[[1; 32], [7; 32]]).unwrap(), vec![1]);
        assert!(!s.insert_package(&package("p2"), &[[7; 32]]).unwrap());
        assert!(
            s.package("p2").unwrap().is_none(),
            "пакет с повторным commitment не сохраняется"
        );
    }

    #[test]
    fn same_request_id_with_other_data_conflicts() {
        let s = store();
        s.save_response("M", "r1", b"a", b"resp").unwrap();
        assert_eq!(
            s.stored_response("M", "r1", b"a").unwrap(),
            Some(b"resp".to_vec())
        );
        assert!(s.stored_response("M", "r1", b"b").is_err());
        assert_eq!(s.stored_response("Other", "r1", b"b").unwrap(), None);
    }

    #[test]
    fn events_are_deduplicated_and_ordered() {
        let s = store();
        let e = TransactionEvent {
            kind: 1,
            fund_id: "f1".into(),
            txid: "aa".into(),
            ..Default::default()
        };
        assert!(s.insert_event(&e).unwrap());
        assert!(!s.insert_event(&e).unwrap());
        let e2 = TransactionEvent {
            kind: 2,
            ..e.clone()
        };
        assert!(s.insert_event(&e2).unwrap());
        let all = s.events_after(0, 10).unwrap();
        assert_eq!(all.len(), 2);
        assert_eq!(all[1].cursor, "2", "повтор не тратит номер курсора");
        let rest = s.events_after(all[0].cursor.parse().unwrap(), 10).unwrap();
        assert_eq!(rest.len(), 1);
        assert_eq!(rest[0].kind, 2);
    }

    #[test]
    fn transition_only_from_expected_state() {
        let s = store();
        fund(&s);
        s.insert_package(&package("p1"), &[]).unwrap();
        assert!(
            s.transition("p1", PackageState::Built, PackageState::Cancelled)
                .unwrap()
        );
        assert!(
            !s.transition("p1", PackageState::Built, PackageState::Expired)
                .unwrap()
        );
    }
    #[test]
    fn operational_wallet_and_flags_round_trip() {
        let s = store();
        fund(&s);
        let w = OperationalWallet {
            fund_id: "f1".into(),
            account_uuid: [2; 16],
            account_index: 42,
            birthday_height: 11,
            address: "utest1op".into(),
        };
        s.insert_operational_wallet(&w).unwrap();
        assert!(
            s.insert_operational_wallet(&w).is_err(),
            "один кошелёк на фонд"
        );
        let got = s.operational_wallet("f1").unwrap().unwrap();
        assert_eq!((got.account_index, got.address.as_str()), (42, "utest1op"));
        assert_eq!(s.operational_wallets().unwrap().len(), 1);
        assert!(s.operational_wallet("f2").unwrap().is_none());

        let mut p = package("op1");
        p.operational = true;
        p.signers.clear();
        assert!(s.insert_package(&p, &[]).unwrap());
        assert!(s.package("op1").unwrap().unwrap().operational);
        assert!(s.insert_package(&package("p1"), &[]).unwrap());
        assert!(!s.package("p1").unwrap().unwrap().operational);

        let e = TransactionEvent {
            kind: 1,
            fund_id: "f1".into(),
            txid: "aa".into(),
            operational: true,
            ..Default::default()
        };
        s.insert_event(&e).unwrap();
        assert!(s.events_after(0, 10).unwrap()[0].operational);
    }

    #[test]
    fn old_schema_gets_new_columns() {
        let dir = std::env::temp_dir().join(format!("zcash-svc-test-{}", uuid::Uuid::new_v4()));
        std::fs::create_dir_all(&dir).unwrap();
        let path = dir.join("svc.sqlite");
        {
            // Таблицы первой версии, без колонок operational.
            let c = Connection::open(&path).unwrap();
            c.execute_batch(
                "CREATE TABLE packages (package_id TEXT PRIMARY KEY, fund_id TEXT NOT NULL,
                    state TEXT NOT NULL, pczt BLOB NOT NULL, proposal BLOB NOT NULL,
                    lock_owner BLOB NOT NULL, package BLOB NOT NULL, fee_zat INTEGER NOT NULL,
                    amount_zat INTEGER NOT NULL, expiry_height INTEGER NOT NULL, txid TEXT UNIQUE,
                    raw_tx BLOB, mined_height INTEGER, last_sent_at INTEGER);
                 CREATE TABLE events (seq INTEGER PRIMARY KEY AUTOINCREMENT, kind INTEGER NOT NULL,
                    fund_id TEXT NOT NULL, txid TEXT NOT NULL, output_index INTEGER NOT NULL,
                    address TEXT NOT NULL, amount_zat INTEGER NOT NULL, fee_zat INTEGER NOT NULL,
                    confirmations INTEGER NOT NULL, failure_reason INTEGER NOT NULL,
                    UNIQUE (kind, fund_id, txid, output_index));
                 INSERT INTO events (kind, fund_id, txid, output_index, address, amount_zat, fee_zat,
                    confirmations, failure_reason) VALUES (1, 'f1', 'aa', 0, '', 1, 0, 1, 0);",
            )
            .unwrap();
        }
        let s = Store::open(&path).unwrap();
        let events = s.events_after(0, 10).unwrap();
        assert_eq!(events.len(), 1);
        assert!(!events[0].operational);
        // Повторное открытие не пытается добавить колонки второй раз.
        drop(s);
        Store::open(&path).unwrap();
    }
}
