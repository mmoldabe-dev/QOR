//! Спайк FROST на Zcash testnet (Ironwood). Команды:
//!   dkg [n] [t]          DKG в одном процессе, сохраняет доли в .data/group.json
//!   init                 создаёт кошелёк группы (только ключ просмотра)
//!   sync                 синхронизация через lightwalletd и баланс
//!   send <адрес> <zat> [участники, напр. 1,3]   отправка с FROST-подписью
//! Lightwalletd: переменная LWD_URL, по умолчанию https://testnet.zec.rocks:443.

mod cache;
mod dkg;
mod keys;
mod sign;
mod wallet;

use std::path::PathBuf;

use anyhow::{Context, Result, bail};
use orchard::keys::Scope;
use serde::{Deserialize, Serialize};
use zcash_keys::address::UnifiedAddress;
use zcash_keys::keys::UnifiedFullViewingKey;

/// Только testnet: все доли лежат в одном файле, в продукте так нельзя.
#[derive(Serialize, Deserialize)]
struct Group {
    n: u16,
    t: u16,
    shares: Vec<dkg::Share>,
    ufvk: String,
    address: String,
}

fn data_dir() -> PathBuf {
    PathBuf::from(".data")
}

fn load() -> Result<Group> {
    let s = std::fs::read_to_string(data_dir().join("group.json")).context("нет .data/group.json: сначала dkg")?;
    Ok(serde_json::from_str(&s)?)
}

fn ufvk_of(g: &Group) -> Result<UnifiedFullViewingKey> {
    UnifiedFullViewingKey::decode(&wallet::NETWORK, &g.ufvk).map_err(|e| anyhow::anyhow!("ufvk: {e}"))
}

#[tokio::main]
async fn main() -> Result<()> {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let lwd = std::env::var("LWD_URL").unwrap_or_else(|_| "https://testnet.zec.rocks:443".into());
    let db = data_dir().join("wallet.sqlite");
    match args.first().map(String::as_str) {
        Some("dkg") => {
            let n: u16 = args.get(1).map(|s| s.parse()).transpose()?.unwrap_or(3);
            let t: u16 = args.get(2).map(|s| s.parse()).transpose()?.unwrap_or(2);
            if data_dir().join("group.json").exists() {
                bail!(".data/group.json уже есть: удалите его вручную, если нужен новый ключ");
            }
            let shares = dkg::run(n, t, &mut rand::rngs::OsRng)?;
            let fvk = dkg::fvk(&shares[0])?;
            let ufvk = UnifiedFullViewingKey::from_orchard_fvk(fvk.clone()).map_err(|e| anyhow::anyhow!("{e:?}"))?;
            let ua = UnifiedAddress::from_receivers(Some(fvk.address_at(0u32, Scope::External)), None, None, None, None)
                .context("UA")?;
            let g = Group {
                n,
                t,
                shares,
                ufvk: ufvk.encode(&wallet::NETWORK).map_err(|e| anyhow::anyhow!("{e:?}"))?,
                address: ua.encode(&wallet::NETWORK),
            };
            std::fs::create_dir_all(data_dir())?;
            std::fs::write(data_dir().join("group.json"), serde_json::to_string_pretty(&g)?)?;
            println!("DKG {t}-из-{n} готов\nадрес: {}\nufvk:  {}", g.address, g.ufvk);
        }
        Some("init") => {
            let g = load()?;
            let mut c = wallet::connect(&lwd).await?;
            let birthday = wallet::init(&db, &mut c, &ufvk_of(&g)?).await?;
            println!("кошелёк создан, birthday {birthday}\nадрес: {}", g.address);
        }
        Some("sync") => {
            let mut c = wallet::connect(&lwd).await?;
            let t = std::time::Instant::now();
            wallet::sync(&db, &mut c).await?;
            let b = wallet::balance(&db)?;
            println!(
                "синк {:.1} с, высота {}/{}\nдоступно {} zat, всего {}, сдача в пути {}, ждёт подтверждений {}",
                t.elapsed().as_secs_f32(), b.scanned, b.tip, b.spendable, b.total, b.pending_change, b.pending
            );
        }
        Some("send") => {
            let g = load()?;
            let to = args.get(1).context("нужен адрес")?;
            let amount: u64 = args.get(2).context("нужна сумма в zat")?.parse()?;
            let signers: Vec<usize> = match args.get(3) {
                Some(s) => s.split(',').map(|x| x.parse::<usize>().map(|i| i - 1)).collect::<Result<_, _>>()?,
                None => (0..g.t as usize).collect(),
            };
            if signers.len() < g.t as usize || signers.iter().any(|&i| i >= g.shares.len()) {
                bail!("нужно не меньше {} участников из 1..={}", g.t, g.n);
            }
            let mut c = wallet::connect(&lwd).await?;
            wallet::sync(&db, &mut c).await?;
            let txid = wallet::send(&db, &mut c, &g.shares, &signers, to, amount).await?;
            println!("отправлено: {txid}");
        }
        _ => bail!("команды: dkg [n] [t] | init | sync | send <адрес> <zat> [1,3]"),
    }
    Ok(())
}
