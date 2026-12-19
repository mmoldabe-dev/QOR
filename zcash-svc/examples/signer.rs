//! Сквозная проверка signer-wasm (через его Rust-API) вместе с zcash-svc в testnet.
//!
//! ```text
//! cargo run --example signer -- keygen <shares.json> <fund_id> <n> <t>
//! cargo run --example signer -- from-spike <group.json> <shares.json> <fund_id>
//! cargo run --example signer -- send <shares.json> <адрес> <zat> [1,3]
//! ```
//! `keygen` проводит DKG между n участниками в одном процессе и регистрирует фонд.
//! `send` собирает платёж, проверяет отказы подписанта на подменённом approved,
//! затем подписывает честно и отправляет. Файл долей содержит секреты, только testnet.
//! Адрес сервиса: `ZCASH_SVC=http://127.0.0.1:50051`.

use base64::Engine as _;
use base64::engine::general_purpose::STANDARD as B64;
use orchard::keys::SpendingKey;
use qor_frost::frost;
use qor_frost::wire::GroupPublicPackage;
use qor_signer_wasm::types::*;
use qor_signer_wasm::{KeyShare, SignerError};
use serde::{Deserialize, Serialize};
use serde_bytes::ByteBuf;
use zcash_svc::pb::zcash_service_client::ZcashServiceClient;
use zcash_svc::pb::*;

type BoxError = Box<dyn std::error::Error + Send + Sync>;

#[derive(Serialize, Deserialize)]
struct SharesFile {
    fund_id: String,
    threshold: u32,
    /// keyShare участников member-1..n в base64.
    shares: Vec<String>,
}

#[derive(Deserialize)]
struct SpikeShare {
    key_package: frost::keys::KeyPackage,
    public: frost::keys::PublicKeyPackage,
    sk: [u8; 32],
}

#[derive(Deserialize)]
struct SpikeGroup {
    t: u32,
    shares: Vec<SpikeShare>,
}

fn member(i: usize) -> String {
    format!("member-{i}")
}

fn rid(prefix: &str) -> String {
    format!("{prefix}-{}", uuid::Uuid::new_v4())
}

fn err(e: SignerError) -> BoxError {
    format!("{}: {e} {:?}", e.code(), e.member_id()).into()
}

async fn register(
    svc: &mut ZcashServiceClient<tonic::transport::Channel>,
    file: &SharesFile,
    gpp: Vec<u8>,
) -> Result<(), BoxError> {
    let resp = svc
        .register_fund_wallet(RegisterFundWalletRequest {
            request_id: format!("register-{}", file.fund_id),
            fund_id: file.fund_id.clone(),
            group_public_package: gpp,
            threshold: file.threshold,
            signers: (1..=file.shares.len())
                .map(|i| FundSigner {
                    member_id: member(i),
                    frost_identifier: i as u32,
                })
                .collect(),
            birthday_height: None,
        })
        .await?
        .into_inner();
    println!(
        "фонд {} зарегистрирован, адрес: {}, день рождения: {}",
        file.fund_id, resp.address, resp.birthday_height
    );
    Ok(())
}

#[tokio::main]
async fn main() -> Result<(), BoxError> {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let arg = |i: usize| {
        args.get(i)
            .cloned()
            .ok_or_else(|| format!("нет аргумента {i}"))
    };
    let url = std::env::var("ZCASH_SVC").unwrap_or_else(|_| "http://127.0.0.1:50051".into());

    match arg(0)?.as_str() {
        "keygen" => {
            let fund_id = arg(2)?;
            let n: u8 = arg(3)?.parse()?;
            let t: u16 = arg(4)?.parse()?;
            let participants: Vec<KeygenMember> = (1..=n)
                .map(|i| KeygenMember {
                    member_id: member(usize::from(i)),
                    identifier: B64.encode([i]),
                })
                .collect();
            let session = rid("kg");
            let r1: Vec<_> = (1..=n)
                .map(|i| {
                    qor_signer_wasm::keygen_round1(KeygenStartInput {
                        keygen_session_id: session.clone(),
                        fund_id: fund_id.clone(),
                        threshold: t,
                        my_member_id: member(usize::from(i)),
                        participants: participants.clone(),
                    })
                })
                .collect::<Result<_, _>>()
                .map_err(err)?;
            let view: Vec<KeygenMemberRound1> = r1
                .iter()
                .enumerate()
                .map(|(k, r)| KeygenMemberRound1 {
                    member_id: member(k + 1),
                    identifier: B64.encode([k as u8 + 1]),
                    round1_package: r.public_package.clone(),
                    transport_public_key: r.transport_public_key.clone(),
                })
                .collect();
            let r2: Vec<_> = r1
                .iter()
                .map(|r| {
                    qor_signer_wasm::keygen_round2(KeygenRound2Input {
                        state: r.state.clone(),
                        participants: view.clone(),
                    })
                })
                .collect::<Result<_, _>>()
                .map_err(err)?;
            for (k, r) in r2.iter().enumerate() {
                println!("код безопасности у {}: {}", member(k + 1), r.safety_code);
            }
            let mut shares = Vec::new();
            let mut gpp = None;
            for (k, r) in r2.iter().enumerate() {
                let me = member(k + 1);
                let received = r2
                    .iter()
                    .enumerate()
                    .flat_map(|(j, other)| {
                        let sender = member(j + 1);
                        other
                            .packages
                            .iter()
                            .filter(|p| p.recipient_member_id == me)
                            .map(move |p| IncomingPackage {
                                sender_member_id: sender.clone(),
                                encrypted_package: p.encrypted_package.clone(),
                            })
                    })
                    .collect();
                let fin = qor_signer_wasm::keygen_finalize(KeygenFinalizeInput {
                    state: r.state.clone(),
                    received,
                })
                .map_err(err)?;
                if gpp.get_or_insert(fin.group_public_package.clone()) != &fin.group_public_package
                {
                    return Err("group_public_package у участников разный".into());
                }
                shares.push(B64.encode(&fin.key_share));
            }
            let file = SharesFile {
                fund_id,
                threshold: u32::from(t),
                shares,
            };
            std::fs::write(arg(1)?, serde_json::to_string_pretty(&file)?)?;
            let gpp = B64.decode(gpp.ok_or("нет участников")?)?;
            let mut svc = ZcashServiceClient::connect(url).await?;
            register(&mut svc, &file, gpp).await?;
        }
        "from-spike" => {
            let group: SpikeGroup = serde_json::from_str(&std::fs::read_to_string(arg(1)?)?)?;
            let fund_id = arg(3)?;
            let mut shares = Vec::new();
            for (k, s) in group.shares.iter().enumerate() {
                let sk = Option::from(SpendingKey::from_bytes(s.sk)).ok_or("sk")?;
                let gpp = GroupPublicPackage::new(s.public.clone(), &sk)?;
                let share = KeyShare::new(fund_id.clone(), k as u8 + 1, s.key_package.clone(), gpp)
                    .map_err(err)?;
                shares.push(B64.encode(share.encode().map_err(err)?.as_slice()));
            }
            let file = SharesFile {
                fund_id,
                threshold: group.t,
                shares,
            };
            std::fs::write(arg(2)?, serde_json::to_string_pretty(&file)?)?;
            println!("готово: {} долей", file.shares.len());
        }
        "send" => {
            let file: SharesFile = serde_json::from_str(&std::fs::read_to_string(arg(1)?)?)?;
            let to = arg(2)?;
            let amount: u64 = arg(3)?.parse()?;
            let who: Vec<usize> = args
                .get(4)
                .map(String::as_str)
                .unwrap_or("1,3")
                .split(',')
                .map(str::parse)
                .collect::<Result<_, _>>()?;
            let key_share = |i: usize| -> Result<Vec<u8>, BoxError> {
                Ok(B64.decode(file.shares.get(i - 1).ok_or("нет участника")?)?)
            };

            // Голоса «за»: каждый браузер делает commitment.
            let mut nonces = Vec::new();
            let mut commitments = Vec::new();
            for &i in &who {
                let c = qor_signer_wasm::create_commitment(&key_share(i)?).map_err(err)?;
                commitments.push(SignerCommitment {
                    member_id: member(i),
                    data: B64.decode(&c.commitment)?,
                });
                nonces.push(c.nonces);
            }
            let max_fee = 20_000u64;
            let mut svc = ZcashServiceClient::connect(url).await?;
            let t0 = std::time::Instant::now();
            let built = svc
                .build_signing_package(BuildSigningPackageRequest {
                    request_id: rid("build"),
                    fund_id: file.fund_id.clone(),
                    outputs: vec![Output {
                        address: to.clone(),
                        amount_zat: i64::try_from(amount)?,
                    }],
                    commitments,
                    max_fee_zat: i64::try_from(max_fee)?,
                })
                .await?
                .into_inner();
            println!(
                "пакет {}: комиссия {} zat, сборка {:.1} с",
                built.package_id,
                built.fee_zat,
                t0.elapsed().as_secs_f32()
            );

            let approved = |address: &str, amount: u64, max_fee: u64| ApprovedSpend {
                network: "testnet".into(),
                outputs: vec![ApprovedOutput {
                    address: address.into(),
                    amount_zat: amount.to_string(),
                }],
                max_fee_zat: max_fee.to_string(),
            };
            let input = |k: usize, approved: ApprovedSpend| -> Result<SignInput, BoxError> {
                Ok(SignInput {
                    key_share: ByteBuf::from(key_share(who[k])?),
                    nonces: nonces[k].clone(),
                    package: B64.encode(&built.package),
                    verification_payload: B64.encode(&built.verification_payload),
                    approved,
                })
            };

            // Отказы: в проде nonces после неудачной попытки выбрасывают, здесь это
            // безопасно, потому что ни одна доля подписи не вышла наружу.
            let fund_addr = svc
                .get_member_address(GetMemberAddressRequest {
                    fund_id: file.fund_id.clone(),
                    member_id: member(1),
                })
                .await?
                .into_inner()
                .address;
            let cases = [
                ("другая сумма", approved(&to, amount + 1, max_fee)),
                ("другой получатель", approved(&fund_addr, amount, max_fee)),
                ("комиссия выше одобренной", approved(&to, amount, 1999)),
            ];
            for (name, a) in cases {
                match qor_signer_wasm::sign(input(0, a)?) {
                    Err(e) => println!("{name}: {} ({e})", e.code()),
                    Ok(_) => return Err(format!("{name}: подписал, а не должен").into()),
                }
            }
            // Сервер портит шифротексты для восстановления выходов: деньги дошли бы до
            // получателя невидимыми. Подписант должен отказаться.
            let pczt = pczt::Pczt::parse(qor_frost::wire::decode_payload(
                &built.verification_payload,
            )?)
            .map_err(|e| format!("{e:?}"))?;
            let mut ciphertexts = Vec::new();
            pczt::roles::verifier::Verifier::new(pczt)
                .map_err(|e| format!("{e:?}"))?
                .with_ironwood::<(), _>(|bundle| {
                    for a in bundle.actions() {
                        ciphertexts.push(a.output().encrypted_note().out_ciphertext.to_vec());
                    }
                    Ok(())
                })
                .map_err(|e| format!("{e:?}"))?;
            let mut payload = built.verification_payload.clone();
            for ct in &ciphertexts {
                let pos = payload
                    .windows(ct.len())
                    .position(|w| w == ct.as_slice())
                    .ok_or("шифротекст не найден в payload")?;
                payload[pos] ^= 1;
            }
            let mut garbled = input(0, approved(&to, amount, max_fee))?;
            garbled.verification_payload = B64.encode(&payload);
            match qor_signer_wasm::sign(garbled) {
                Err(e) => println!("испорченный шифротекст: {} ({e})", e.code()),
                Ok(_) => return Err("подписал транзакцию с испорченным шифротекстом".into()),
            }

            let mut shares = Vec::new();
            for (k, &i) in who.iter().enumerate() {
                let out = qor_signer_wasm::sign(input(k, approved(&to, amount, max_fee))?)
                    .map_err(err)?;
                println!(
                    "{} подписал, комиссия по транзакции {} zat",
                    member(i),
                    out.fee_zat
                );
                shares.push(SignatureShare {
                    member_id: member(i),
                    data: B64.decode(&out.signature_share)?,
                });
            }
            let txid = svc
                .aggregate_and_broadcast(AggregateAndBroadcastRequest {
                    request_id: rid("aggregate"),
                    fund_id: file.fund_id.clone(),
                    package_id: built.package_id,
                    shares,
                })
                .await?
                .into_inner()
                .txid;
            println!("txid: {txid}");
        }
        other => return Err(format!("неизвестная команда {other}").into()),
    }
    Ok(())
}
