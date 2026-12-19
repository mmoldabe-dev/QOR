//! Проверка транзакции перед подписью: подписываем только то, что одобрил участник.
//!
//! Из PCZT берутся суммы и получатели всех выходов. Каждое значение сверяется с
//! криптографией самой транзакции (commitment ноты, commitment суммы), поэтому сервер не
//! может показать одно, а провести другое. Допускаются:
//! - выходы из `approved`: адрес и сумма совпадают;
//! - сдача на адрес самого фонда;
//! - пустые выходы (сумма 0), которые сборщик добавляет для приватности.
//!
//! Всё, что ушло сверх этого, это комиссия, и она не больше `maxFeeZat`.
//!
//! Шифротекст каждого ненулевого выхода тоже проверяется, иначе сервер мог бы испортить
//! его, и получатель не увидел бы деньги. Сдачу фонд расшифровывает своим ключом входящих,
//! внешний выход восстанавливает ключом исходящих (ovk): если нота восстановилась и
//! совпала, получатель расшифрует её тем же ключом. Мемо не сверяется.

use orchard::keys::{FullViewingKey, PreparedIncomingViewingKey, Scope};
use qor_frost::sign::Spend;
use qor_frost::wire::SigningPackage;
use zcash_address::unified::{self, Container as _};
use zcash_address::{ConversionError, TryFromAddress, ZcashAddress};
use zcash_protocol::consensus::NetworkType;

use crate::error::{Result, SignerError, input, internal, mismatch};
use crate::types::ApprovedSpend;

/// Больше всех монет Zcash быть не может.
const MAX_MONEY: u64 = 21_000_000 * 100_000_000;

pub struct Checked {
    pub spends: Vec<Spend>,
    pub fee: u64,
}

/// Куда должен прийти платёж.
#[derive(Clone, Debug, PartialEq, Eq)]
enum Target {
    /// Получатель Orchard: деньги приходят в пул Ironwood.
    Shielded([u8; 43]),
    /// scriptPubKey прозрачного адреса.
    Script(Vec<u8>),
}

fn p2pkh(hash: [u8; 20]) -> Vec<u8> {
    let mut s = vec![0x76, 0xa9, 0x14];
    s.extend_from_slice(&hash);
    s.extend_from_slice(&[0x88, 0xac]);
    s
}

fn p2sh(hash: [u8; 20]) -> Vec<u8> {
    let mut s = vec![0xa9, 0x14];
    s.extend_from_slice(&hash);
    s.push(0x87);
    s
}

struct Parsed {
    net: NetworkType,
    target: Option<Target>,
}

impl TryFromAddress for Parsed {
    type Error = ();

    fn try_from_unified(
        net: NetworkType,
        ua: unified::Address,
    ) -> std::result::Result<Self, ConversionError<()>> {
        // Как кошелёк: при наличии получателя Orchard платёж идёт ему, иначе в прозрачный.
        let items = ua.items();
        let orchard = items.iter().find_map(|r| match r {
            unified::Receiver::Orchard(raw) => Some(Target::Shielded(*raw)),
            _ => None,
        });
        let transparent = items.iter().find_map(|r| match r {
            unified::Receiver::P2pkh(h) => Some(Target::Script(p2pkh(*h))),
            unified::Receiver::P2sh(h) => Some(Target::Script(p2sh(*h))),
            _ => None,
        });
        Ok(Self {
            net,
            target: orchard.or(transparent),
        })
    }

    fn try_from_transparent_p2pkh(
        net: NetworkType,
        h: [u8; 20],
    ) -> std::result::Result<Self, ConversionError<()>> {
        Ok(Self {
            net,
            target: Some(Target::Script(p2pkh(h))),
        })
    }

    fn try_from_transparent_p2sh(
        net: NetworkType,
        h: [u8; 20],
    ) -> std::result::Result<Self, ConversionError<()>> {
        Ok(Self {
            net,
            target: Some(Target::Script(p2sh(h))),
        })
    }

    fn try_from_tex(
        net: NetworkType,
        h: [u8; 20],
    ) -> std::result::Result<Self, ConversionError<()>> {
        Ok(Self {
            net,
            target: Some(Target::Script(p2pkh(h))),
        })
    }
}

fn target(address: &str) -> Result<Target> {
    let parsed = ZcashAddress::try_from_encoded(address)
        .map_err(|_| input(format!("адрес не разобрать: {address}")))?
        .convert::<Parsed>()
        .map_err(|_| input(format!("тип адреса не поддерживается: {address}")))?;
    if parsed.net != NetworkType::Test {
        return Err(input(format!("адрес не из testnet: {address}")));
    }
    parsed.target.ok_or_else(|| {
        input(format!(
            "в адресе нет получателя Orchard или прозрачного: {address}"
        ))
    })
}

pub(crate) fn parse_zat(s: &str, what: &str) -> Result<u64> {
    if s.is_empty() || !s.bytes().all(|b| b.is_ascii_digit()) {
        return Err(input(format!("{what}: не целое число zatoshi")));
    }
    s.parse::<u64>()
        .ok()
        .filter(|v| *v <= MAX_MONEY)
        .ok_or_else(|| input(format!("{what}: слишком большая сумма")))
}

struct ShieldedOutput {
    receiver: [u8; 43],
    value: u64,
    to_fund: bool,
}

/// Траты фонда и выходы Ironwood, каждое значение сверено с commitments.
struct Ironwood {
    ours: Vec<(u16, [u8; 32])>,
    spent: u64,
    outputs: Vec<ShieldedOutput>,
}

fn read_ironwood(pczt: pczt::Pczt, fvk: &FullViewingKey) -> Result<(pczt::Pczt, Ironwood)> {
    use pczt::roles::verifier::{OrchardError, Verifier};
    type E = OrchardError<SignerError>;

    let mut out = Ironwood {
        ours: Vec::new(),
        spent: 0,
        outputs: Vec::new(),
    };
    let pczt = Verifier::new(pczt)
        .map_err(|e| input(format!("PCZT невалиден: {e:?}")))?
        .with_ironwood::<SignerError, _>(|bundle| {
            bundle.verify_cross_address_restriction()?;
            for (i, action) in bundle.actions().iter().enumerate() {
                action.verify_cv_net()?;
                let spend = action.spend();
                let value = spend
                    .value()
                    .ok_or(E::Custom(mismatch("у траты нет суммы")))?
                    .inner();
                if spend.spend_auth_sig().is_none() {
                    // Трату подписывает группа: это нота фонда.
                    if spend.fvk().as_ref().is_some_and(|f| f != fvk) {
                        return Err(E::Custom(mismatch("трата чужой ноты")));
                    }
                    spend.verify_rk(Some(fvk))?;
                    spend.verify_nullifier(Some(fvk))?;
                    let alpha = spend
                        .alpha()
                        .ok_or(E::Custom(mismatch("у траты нет alpha")))?;
                    let index = u16::try_from(i)
                        .map_err(|_| E::Custom(mismatch("слишком много действий")))?;
                    out.ours.push((index, ff::PrimeField::to_repr(&alpha)));
                    out.spent = out
                        .spent
                        .checked_add(value)
                        .ok_or(E::Custom(mismatch("переполнение суммы трат")))?;
                } else if value != 0 {
                    return Err(E::Custom(mismatch("в транзакции трата не из фонда")));
                }

                let output = action.output();
                output.verify_note_commitment(spend)?;
                let recipient = output
                    .recipient()
                    .ok_or(E::Custom(mismatch("у выхода нет получателя")))?;
                let value = output
                    .value()
                    .ok_or(E::Custom(mismatch("у выхода нет суммы")))?;
                let scope = fvk.scope_for_address(&recipient);
                if value.inner() != 0 {
                    let version = *bundle.bundle_version();
                    let same = |found: Option<(orchard::Note, orchard::Address, [u8; 512])>| {
                        found.is_some_and(|(note, addr, _)| {
                            note.value() == value && addr == recipient
                        })
                    };
                    let readable =
                        match scope {
                            Some(scope) => {
                                let ivk = PreparedIncomingViewingKey::new(&fvk.to_ivk(scope));
                                same(action.decrypt_output_with_ivk(&ivk, version).map_err(
                                    |_| E::Custom(mismatch("неизвестная версия бандла")),
                                )?)
                            }
                            None => [Scope::External, Scope::Internal].iter().any(|s| {
                                action
                                    .recover_output_with_ovk(&fvk.to_ovk(*s), version)
                                    .is_ok_and(same)
                            }),
                        };
                    if !readable {
                        return Err(E::Custom(mismatch(format!(
                            "шифротекст выхода {} zat не совпадает с нотой",
                            value.inner()
                        ))));
                    }
                }
                out.outputs.push(ShieldedOutput {
                    receiver: recipient.to_raw_address_bytes(),
                    value: value.inner(),
                    to_fund: scope.is_some(),
                });
            }
            Ok(())
        })
        .map_err(|e| match e {
            OrchardError::Custom(e) => e,
            OrchardError::Verify(e) => mismatch(format!("транзакция не сходится: {e:?}")),
            other => input(format!("бандл Ironwood не разобрать: {other:?}")),
        })?
        .finish();
    Ok((pczt, out))
}

pub fn check(
    pczt_bytes: &[u8],
    package: &SigningPackage,
    fvk: &FullViewingKey,
    approved: &ApprovedSpend,
) -> Result<Checked> {
    if approved.network != "testnet" {
        return Err(input("поддерживается только testnet"));
    }
    if approved.outputs.is_empty() {
        return Err(input("в approved нет получателей"));
    }
    let max_fee = parse_zat(&approved.max_fee_zat, "maxFeeZat")?;
    let mut wanted = Vec::with_capacity(approved.outputs.len());
    for o in &approved.outputs {
        let amount = parse_zat(&o.amount_zat, "amountZat")?;
        if amount == 0 {
            return Err(input("получатель с суммой 0"));
        }
        wanted.push((target(&o.address)?, amount, o.address.as_str()));
    }

    let pczt =
        pczt::Pczt::parse(pczt_bytes).map_err(|e| input(format!("PCZT не разобрать: {e:?}")))?;
    let t = pczt.transparent();
    if !t.inputs().is_empty() || !t.pq_inputs().is_empty() || !t.pq_outputs().is_empty() {
        return Err(mismatch("в транзакции прозрачные входы"));
    }
    let mut transparent: Vec<(Vec<u8>, u64, bool)> = t
        .outputs()
        .iter()
        .map(|o| (o.script_pubkey().clone(), *o.value(), false))
        .collect();
    if !pczt.sapling().spends().is_empty() || !pczt.sapling().outputs().is_empty() {
        return Err(mismatch("в транзакции есть Sapling"));
    }
    if !pczt.orchard().actions().is_empty() {
        return Err(mismatch("в транзакции есть действия Orchard"));
    }

    let (pczt, ironwood) = read_ironwood(pczt, fvk)?;
    let actions: Vec<u16> = ironwood.ours.iter().map(|(i, _)| *i).collect();
    if actions != package.actions {
        return Err(SignerError::PackageMismatch(
            "пакет подписи не совпадает с тратами транзакции".into(),
        ));
    }

    let mut used = vec![false; ironwood.outputs.len()];
    for (target, amount, address) in &wanted {
        let found = match target {
            Target::Shielded(raw) => ironwood
                .outputs
                .iter()
                .zip(used.iter_mut())
                .find(|(o, u)| !**u && o.receiver == *raw && o.value == *amount)
                .map(|(_, u)| *u = true),
            Target::Script(script) => transparent
                .iter_mut()
                .find(|(s, v, u)| !*u && s == script && v == amount)
                .map(|(_, _, u)| *u = true),
        };
        if found.is_none() {
            return Err(mismatch(format!(
                "в транзакции нет выхода {amount} zat на {address}"
            )));
        }
    }
    let mut paid: u64 = 0;
    for (o, u) in ironwood.outputs.iter().zip(&used) {
        if !*u && o.value != 0 && !o.to_fund {
            return Err(mismatch(format!(
                "выход {} zat на неодобренный адрес",
                o.value
            )));
        }
        paid = paid
            .checked_add(o.value)
            .ok_or_else(|| mismatch("переполнение суммы выходов"))?;
    }
    for (_, v, u) in &transparent {
        if !*u {
            return Err(mismatch(format!(
                "прозрачный выход {v} zat на неодобренный адрес"
            )));
        }
        paid = paid
            .checked_add(*v)
            .ok_or_else(|| mismatch("переполнение суммы выходов"))?;
    }
    let fee = ironwood
        .spent
        .checked_sub(paid)
        .ok_or_else(|| mismatch("выходы больше трат"))?;
    if fee > max_fee {
        return Err(mismatch(format!(
            "комиссия {fee} zat больше одобренной {max_fee} zat"
        )));
    }

    let signer = pczt::roles::signer::Signer::new(pczt, NetworkType::Test)
        .map_err(|e| mismatch(format!("PCZT не для подписи в testnet: {e:?}")))?;
    let mut spends = Vec::with_capacity(ironwood.ours.len());
    for (i, alpha) in ironwood.ours {
        let sighash = signer
            .ironwood_sighash(usize::from(i))
            .map_err(|e| internal(format!("sighash: {e:?}")))?;
        spends.push(Spend { sighash, alpha });
    }
    Ok(Checked { spends, fee })
}

#[cfg(test)]
#[allow(clippy::unwrap_used)]
mod tests {
    use super::*;
    use zcash_address::ToAddress as _;

    #[test]
    fn zatoshi_parsing() {
        assert_eq!(parse_zat("2000", "x").unwrap(), 2000);
        assert!(parse_zat("", "x").is_err());
        assert!(parse_zat("-1", "x").is_err());
        assert!(parse_zat("1.5", "x").is_err());
        assert!(parse_zat("2100000000000001", "x").is_err());
    }

    #[test]
    fn address_targets() {
        let ua = "utest135n2l63yusee69s9p9rwmd3f8fnhhea00xtwy8ak4rad3qgzgr4mdqph7456g9ljq7yp5050shl8l8rqg2lttwxfna5daar5ygey6cy0";
        assert!(matches!(target(ua).unwrap(), Target::Shielded(_)));

        let t = ZcashAddress::from_transparent_p2pkh(NetworkType::Test, [7; 20]).encode();
        assert_eq!(target(&t).unwrap(), Target::Script(p2pkh([7; 20])));

        let main = ZcashAddress::from_transparent_p2pkh(NetworkType::Main, [7; 20]).encode();
        assert!(target(&main).is_err());
        assert!(target("garbage").is_err());
    }
}
