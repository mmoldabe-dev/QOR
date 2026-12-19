//! Сквозная проверка zcash-svc в testnet: играет роль api и браузеров участников.
//!
//! Доли ключа берутся из файла спайка (`spike-frost/.data/group.json`), только testnet.
//!
//! ```text
//! cargo run --example e2e -- <group.json> register <fund_id> [birthday]
//! cargo run --example e2e -- <group.json> balance <fund_id>
//! cargo run --example e2e -- <group.json> address <fund_id> <member_id>
//! cargo run --example e2e -- <group.json> send <fund_id> <адрес> <zat> [1,3]
//! cargo run --example e2e -- <group.json> fresh-fund <fund_id>
//! cargo run --example e2e -- <group.json> watch [cursor]
//! cargo run --example e2e -- <group.json> op-register <fund_id> [birthday]
//! cargo run --example e2e -- <group.json> op-balance <fund_id>
//! cargo run --example e2e -- <group.json> op-send <fund_id> <адрес> <zat>
//! ```
//! Для op-* сервис запускается с `ZCASH_OPERATIONAL_SEED`.
//! Адрес сервиса: `ZCASH_SVC=http://127.0.0.1:50051`.

use std::collections::BTreeMap;

use orchard::keys::SpendingKey;
use qor_frost::frost;
use qor_frost::wire::{GroupPublicPackage, Nonces, SigningPackage, decode_payload};
use serde::Deserialize;
use zcash_svc::pb::zcash_service_client::ZcashServiceClient;
use zcash_svc::pb::*;

type BoxError = Box<dyn std::error::Error + Send + Sync>;

#[derive(Deserialize)]
struct ShareFile {
    key_package: frost::keys::KeyPackage,
    public: frost::keys::PublicKeyPackage,
    sk: [u8; 32],
}

#[derive(Deserialize)]
struct GroupFile {
    t: u32,
    shares: Vec<ShareFile>,
}

fn member(i: usize) -> String {
    format!("member-{i}")
}

fn rid(prefix: &str) -> String {
    format!("{prefix}-{}", uuid::Uuid::new_v4())
}

fn fresh_commitments(group: &GroupFile, who: &[usize]) -> Result<Vec<SignerCommitment>, BoxError> {
    who.iter()
        .map(|&i| {
            let (_, c) = Nonces::generate(
                group.shares[i - 1].key_package.signing_share(),
                &mut rand_core06::OsRng,
            );
            Ok(SignerCommitment {
                member_id: member(i),
                data: c.encode()?,
            })
        })
        .collect()
}

/// Код, причина и виновные из ошибки gRPC.
fn explain(err: Option<tonic::Status>) -> String {
    use prost::Message;
    let Some(st) = err else {
        return "НЕТ ОШИБКИ".into();
    };
    let mut out = format!("{:?}", st.code());
    // details это google.rpc.Status, ErrorDetail лежит в поле 3 как Any.
    #[derive(Clone, PartialEq, prost::Message)]
    struct RpcStatus {
        #[prost(message, repeated, tag = "3")]
        details: Vec<prost_types::Any>,
    }
    if let Ok(s) = RpcStatus::decode(st.details())
        && let Some(any) = s.details.first()
        && let Ok(d) = ErrorDetail::decode(any.value.as_slice())
    {
        out.push_str(&format!(" {:?} {:?}", d.reason(), d.member_ids));
    }
    out
}

#[tokio::main]
async fn main() -> Result<(), BoxError> {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let arg = |i: usize| {
        args.get(i)
            .cloned()
            .ok_or_else(|| format!("нет аргумента {i}"))
    };
    let group: GroupFile = serde_json::from_str(&std::fs::read_to_string(arg(0)?)?)?;
    let url = std::env::var("ZCASH_SVC").unwrap_or_else(|_| "http://127.0.0.1:50051".into());
    let mut svc = ZcashServiceClient::connect(url).await?;

    match arg(1)?.as_str() {
        "register" => {
            let s = &group.shares[0];
            let sk = Option::from(SpendingKey::from_bytes(s.sk)).ok_or("sk")?;
            let gpp = GroupPublicPackage::new(s.public.clone(), &sk)?.encode()?;
            let signers = (1..=group.shares.len())
                .map(|i| FundSigner {
                    member_id: member(i),
                    frost_identifier: i as u32,
                })
                .collect();
            let resp = svc
                .register_fund_wallet(RegisterFundWalletRequest {
                    request_id: format!("register-{}", arg(2)?),
                    fund_id: arg(2)?,
                    group_public_package: gpp,
                    threshold: group.t,
                    signers,
                    birthday_height: args.get(3).map(|h| h.parse()).transpose()?,
                })
                .await?
                .into_inner();
            println!(
                "адрес: {}\nдень рождения: {}",
                resp.address, resp.birthday_height
            );
        }
        "fresh-fund" => {
            // Новый фонд 2-из-2 без сохранения долей: только чтобы принять пополнение.
            let shares = qor_frost::dkg::run_local(2, 2, &mut rand_core06::OsRng)?;
            let gpp = GroupPublicPackage::new(shares[0].public.clone(), &shares[0].sk)?.encode()?;
            let resp = svc
                .register_fund_wallet(RegisterFundWalletRequest {
                    request_id: rid("register"),
                    fund_id: arg(2)?,
                    group_public_package: gpp,
                    threshold: 2,
                    signers: (1..=2u32)
                        .map(|i| FundSigner {
                            member_id: member(i as usize),
                            frost_identifier: i,
                        })
                        .collect(),
                    birthday_height: None,
                })
                .await?
                .into_inner();
            println!(
                "адрес: {}\nдень рождения: {}",
                resp.address, resp.birthday_height
            );
        }
        "balance" => {
            let b = svc
                .get_balance(GetBalanceRequest {
                    fund_id: arg(2)?,
                    operational: false,
                })
                .await?
                .into_inner();
            println!("{b:#?}");
        }
        "address" => {
            let a = svc
                .get_member_address(GetMemberAddressRequest {
                    fund_id: arg(2)?,
                    member_id: arg(3)?,
                })
                .await?
                .into_inner();
            println!("{}", a.address);
        }
        "send" => {
            let fund_id = arg(2)?;
            let to = arg(3)?;
            let amount: i64 = arg(4)?.parse()?;
            let who: Vec<usize> = args
                .get(5)
                .map(String::as_str)
                .unwrap_or("1,3")
                .split(',')
                .map(str::parse)
                .collect::<Result<_, _>>()?;

            // Голоса «за»: у каждого подписанта свои 16 commitments.
            let mut nonces = BTreeMap::new();
            let mut commitments = Vec::new();
            for &i in &who {
                let s = group.shares.get(i - 1).ok_or("нет участника")?;
                let (n, c) =
                    Nonces::generate(s.key_package.signing_share(), &mut rand_core06::OsRng);
                nonces.insert(i, n);
                commitments.push(SignerCommitment {
                    member_id: member(i),
                    data: c.encode()?,
                });
            }
            let t = std::time::Instant::now();
            let built = svc
                .build_signing_package(BuildSigningPackageRequest {
                    request_id: rid("build"),
                    fund_id: fund_id.clone(),
                    outputs: vec![Output {
                        address: to,
                        amount_zat: amount,
                    }],
                    commitments,
                    max_fee_zat: 20_000,
                })
                .await?
                .into_inner();
            println!(
                "пакет {}: комиссия {} zat, expiry {}, payload {} байт, сборка {:.1} с",
                built.package_id,
                built.fee_zat,
                built.expiry_height,
                built.verification_payload.len(),
                t.elapsed().as_secs_f32()
            );

            // Браузер: траты, sighash и alpha читает из самой транзакции, а не из пакета.
            let package = SigningPackage::decode(&built.package)?;
            let pczt = pczt::Pczt::parse(decode_payload(&built.verification_payload)?)
                .map_err(|e| format!("{e:?}"))?;
            let (_, spends) = zcash_svc::wallet::spends_to_sign(pczt)?;
            let spends: Vec<_> = spends.into_iter().map(|(_, s)| s).collect();
            let mut shares = Vec::new();
            for &i in &who {
                let s = &group.shares[i - 1];
                let n = nonces.remove(&i).ok_or("nonces")?;
                let out = qor_frost::sign::sign(&s.key_package, i as u8, &n, &package, &spends)?;
                shares.push(SignatureShare {
                    member_id: member(i),
                    data: out.encode()?,
                });
            }
            let request = AggregateAndBroadcastRequest {
                request_id: rid("aggregate"),
                fund_id: fund_id.clone(),
                package_id: built.package_id.clone(),
                shares,
            };
            let txid = svc
                .aggregate_and_broadcast(request.clone())
                .await?
                .into_inner()
                .txid;
            println!("txid: {txid}");
            // Повтор с тем же request_id должен вернуть тот же txid.
            let again = svc
                .aggregate_and_broadcast(request)
                .await?
                .into_inner()
                .txid;
            println!(
                "повтор: {}",
                if again == txid {
                    "тот же txid"
                } else {
                    "ДРУГОЙ txid"
                }
            );
            let st = svc
                .get_transaction_status(GetTransactionStatusRequest { txid })
                .await?
                .into_inner();
            println!("{st:?}");
        }
        "negative" => {
            // Отказы без отправки денег: неверная доля, повтор commitments, отмена.
            let fund_id = arg(2)?;
            let to = arg(3)?;
            let who = [1usize, 2];
            let mut nonces = BTreeMap::new();
            let mut commitments = Vec::new();
            for &i in &who {
                let s = &group.shares[i - 1];
                let (n, c) =
                    Nonces::generate(s.key_package.signing_share(), &mut rand_core06::OsRng);
                nonces.insert(i, n);
                commitments.push(SignerCommitment {
                    member_id: member(i),
                    data: c.encode()?,
                });
            }
            let build = BuildSigningPackageRequest {
                request_id: rid("build"),
                fund_id: fund_id.clone(),
                outputs: vec![Output {
                    address: to.clone(),
                    amount_zat: 10_000,
                }],
                commitments: commitments.clone(),
                max_fee_zat: 20_000,
            };
            let built = svc.build_signing_package(build.clone()).await?.into_inner();
            let again = svc.build_signing_package(build.clone()).await?.into_inner();
            println!(
                "повтор Build с тем же request_id: {}",
                if again.package_id == built.package_id {
                    "тот же пакет"
                } else {
                    "ДРУГОЙ пакет"
                }
            );
            let b = svc
                .get_balance(GetBalanceRequest {
                    fund_id: fund_id.clone(),
                    operational: false,
                })
                .await?
                .into_inner();
            println!("баланс с заблокированными нотами: {b:?}");

            let reuse = svc
                .build_signing_package(BuildSigningPackageRequest {
                    request_id: rid("build"),
                    ..build.clone()
                })
                .await;
            println!("те же commitments в новом пакете: {}", explain(reuse.err()));
            // Ноты заняты этим пакетом: второй пакет их не получит.
            let busy = svc
                .build_signing_package(BuildSigningPackageRequest {
                    request_id: rid("build"),
                    commitments: fresh_commitments(&group, &who)?,
                    ..build.clone()
                })
                .await;
            println!("второй пакет, пока ноты заняты: {}", explain(busy.err()));

            // Участник 2 подписал другим ключом: доля не пройдёт проверку.
            let package = SigningPackage::decode(&built.package)?;
            let pczt = pczt::Pczt::parse(decode_payload(&built.verification_payload)?)
                .map_err(|e| format!("{e:?}"))?;
            let (_, spends) = zcash_svc::wallet::spends_to_sign(pczt)?;
            let spends: Vec<_> = spends.into_iter().map(|(_, s)| s).collect();
            let good = qor_frost::sign::sign(
                &group.shares[0].key_package,
                1,
                &nonces[&1],
                &package,
                &spends,
            )?;
            let mut other = spends.clone();
            other[0].sighash[0] ^= 1;
            let bad = qor_frost::sign::sign(
                &group.shares[1].key_package,
                2,
                &nonces[&2],
                &package,
                &other,
            )?;
            let agg = svc
                .aggregate_and_broadcast(AggregateAndBroadcastRequest {
                    request_id: rid("aggregate"),
                    fund_id: fund_id.clone(),
                    package_id: built.package_id.clone(),
                    shares: vec![
                        SignatureShare {
                            member_id: member(1),
                            data: good.encode()?,
                        },
                        SignatureShare {
                            member_id: member(2),
                            data: bad.encode()?,
                        },
                    ],
                })
                .await;
            println!("неверная доля участника 2: {}", explain(agg.err()));

            svc.cancel_signing_package(CancelSigningPackageRequest {
                fund_id: fund_id.clone(),
                package_id: built.package_id.clone(),
            })
            .await?;
            svc.cancel_signing_package(CancelSigningPackageRequest {
                fund_id: fund_id.clone(),
                package_id: built.package_id.clone(),
            })
            .await?;
            println!("отмена дважды: ok");
            let closed = svc
                .aggregate_and_broadcast(AggregateAndBroadcastRequest {
                    request_id: rid("aggregate"),
                    fund_id: fund_id.clone(),
                    package_id: built.package_id.clone(),
                    shares: vec![SignatureShare {
                        member_id: member(1),
                        data: good.encode()?,
                    }],
                })
                .await;
            println!("подпись отменённого пакета: {}", explain(closed.err()));
            let low_fee = svc
                .build_signing_package(BuildSigningPackageRequest {
                    request_id: rid("build"),
                    commitments: fresh_commitments(&group, &who)?,
                    max_fee_zat: 1000,
                    ..build.clone()
                })
                .await;
            println!(
                "после отмены, предел комиссии 1000: {}",
                explain(low_fee.err())
            );
            // Ноты свободны и после отказа по комиссии: новый пакет собирается.
            let next = svc
                .build_signing_package(BuildSigningPackageRequest {
                    request_id: rid("build"),
                    commitments: fresh_commitments(&group, &who)?,
                    ..build.clone()
                })
                .await?
                .into_inner();
            svc.cancel_signing_package(CancelSigningPackageRequest {
                fund_id: fund_id.clone(),
                package_id: next.package_id,
            })
            .await?;
            println!("после отказа по комиссии новый пакет собран и отменён: ok");
            let b = svc
                .get_balance(GetBalanceRequest {
                    fund_id,
                    operational: false,
                })
                .await?
                .into_inner();
            println!("баланс после отмены: {b:?}");
        }
        "watch" => {
            let mut stream = svc
                .watch_transactions(WatchTransactionsRequest {
                    after_cursor: args.get(2).cloned().unwrap_or_default(),
                })
                .await?
                .into_inner();
            while let Some(msg) = stream.message().await? {
                if let Some(e) = msg.event {
                    println!(
                        "#{} {:?} fund={} txid={} out={} amount={} fee={} conf={}",
                        e.cursor,
                        e.kind(),
                        e.fund_id,
                        e.txid,
                        e.output_index,
                        e.amount_zat,
                        e.fee_zat,
                        e.confirmations
                    );
                    if e.operational {
                        println!("    ^ операционный кошелёк");
                    }
                }
            }
        }
        "op-register" => {
            let req = RegisterOperationalWalletRequest {
                fund_id: arg(2)?,
                birthday_height: args.get(3).map(|h| h.parse()).transpose()?,
            };
            let first = svc
                .register_operational_wallet(req.clone())
                .await?
                .into_inner();
            let again = svc.register_operational_wallet(req).await?.into_inner();
            println!(
                "адрес: {}\nдень рождения: {}\nповтор даёт тот же адрес: {}",
                first.address,
                first.birthday_height,
                first.address == again.address
            );
        }
        "op-balance" => {
            let b = svc
                .get_balance(GetBalanceRequest {
                    fund_id: arg(2)?,
                    operational: true,
                })
                .await?
                .into_inner();
            println!("{b:#?}");
        }
        "op-send" => {
            let fund_id = arg(2)?;
            let outputs = vec![Output {
                address: arg(3)?,
                amount_zat: arg(4)?.parse()?,
            }];
            let low_fee = svc
                .send_from_operational_wallet(SendFromOperationalWalletRequest {
                    request_id: rid("op-send"),
                    fund_id: fund_id.clone(),
                    outputs: outputs.clone(),
                    max_fee_zat: 1999,
                })
                .await
                .err();
            println!("комиссия 1999: {}", explain(low_fee));
            let req = SendFromOperationalWalletRequest {
                request_id: rid("op-send"),
                fund_id,
                outputs,
                max_fee_zat: 20_000,
            };
            let sent = svc
                .send_from_operational_wallet(req.clone())
                .await?
                .into_inner();
            let again = svc.send_from_operational_wallet(req).await?.into_inner();
            println!(
                "txid: {}\nкомиссия: {}\nповтор с тем же request_id: {}",
                sent.txid,
                sent.fee_zat,
                if again.txid == sent.txid {
                    "та же транзакция"
                } else {
                    "ДРУГАЯ транзакция"
                }
            );
        }
        other => return Err(format!("неизвестная команда {other}").into()),
    }
    Ok(())
}
