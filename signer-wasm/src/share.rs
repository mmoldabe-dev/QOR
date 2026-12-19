//! Доля ключа участника (keyShare). Секрет.
//!
//! `[1] || id:u8 || len:u16 || fund_id || len:u16 || KeyPackage || group_public_package`.

use qor_frost::frost;
use qor_frost::wire::{GroupPublicPackage, SignerId, identifier};
use zeroize::Zeroizing;

use crate::error::{Result, input};

const VERSION: u8 = 1;

pub struct KeyShare {
    pub fund_id: String,
    pub id: SignerId,
    pub key_package: frost::keys::KeyPackage,
    pub group: GroupPublicPackage,
}

fn put_len(out: &mut Vec<u8>, len: usize) -> Result<()> {
    let len = u16::try_from(len).map_err(|_| input("поле длиннее 65535 байт"))?;
    out.extend_from_slice(&len.to_be_bytes());
    Ok(())
}

fn take<'a>(buf: &mut &'a [u8], n: usize) -> Result<&'a [u8]> {
    if buf.len() < n {
        return Err(input("keyShare обрывается"));
    }
    let (head, rest) = buf.split_at(n);
    *buf = rest;
    Ok(head)
}

fn take_len<'a>(buf: &mut &'a [u8]) -> Result<&'a [u8]> {
    let len = take(buf, 2)?;
    let n = usize::from(u16::from_be_bytes([len[0], len[1]]));
    take(buf, n)
}

impl KeyShare {
    /// Проверяет, что доля относится к групповому ключу фонда.
    pub fn new(
        fund_id: String,
        id: SignerId,
        key_package: frost::keys::KeyPackage,
        group: GroupPublicPackage,
    ) -> Result<Self> {
        let me = identifier(id)?;
        if *key_package.identifier() != me {
            return Err(input("доля не этого участника"));
        }
        let ak = key_package.verifying_key().serialize()?;
        if ak.as_slice() != group.ak {
            return Err(input("доля от другого фонда"));
        }
        if group.public.verifying_shares().get(&me) != Some(key_package.verifying_share()) {
            return Err(input("доля не совпадает с ключом группы"));
        }
        Ok(Self {
            fund_id,
            id,
            key_package,
            group,
        })
    }

    pub fn encode(&self) -> Result<Zeroizing<Vec<u8>>> {
        let kp = Zeroizing::new(self.key_package.serialize()?);
        let group = self.group.encode()?;
        let mut out = Zeroizing::new(Vec::with_capacity(
            6 + self.fund_id.len() + kp.len() + group.len(),
        ));
        out.push(VERSION);
        out.push(self.id);
        put_len(&mut out, self.fund_id.len())?;
        out.extend_from_slice(self.fund_id.as_bytes());
        put_len(&mut out, kp.len())?;
        out.extend_from_slice(&kp);
        out.extend_from_slice(&group);
        Ok(out)
    }

    pub fn decode(bytes: &[u8]) -> Result<Self> {
        let mut buf = bytes;
        let head = take(&mut buf, 2)?;
        if head[0] != VERSION {
            return Err(input(format!("неизвестная версия keyShare: {}", head[0])));
        }
        let id = head[1];
        let fund_id = std::str::from_utf8(take_len(&mut buf)?)
            .map_err(|_| input("fund_id не UTF-8"))?
            .to_owned();
        let key_package = frost::keys::KeyPackage::deserialize(take_len(&mut buf)?)
            .map_err(|_| input("KeyPackage не разобрать"))?;
        let group = GroupPublicPackage::decode(buf)?;
        Self::new(fund_id, id, key_package, group)
    }
}
