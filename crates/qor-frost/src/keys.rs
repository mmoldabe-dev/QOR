//! Ключ просмотра группы по ZIP 2005 (ветка `use_qsk`).
//!
//! У FROST-группы нет обычного spending key: `ak` даёт DKG. `nk` и `rivk`
//! выводятся из общего секрета `sk`, который участники согласуют при DKG:
//! `nk = H^nk(sk)`, `qsk = truncate_32(PRF^expand_sk([0x0C]))`,
//! `qk = BLAKE3.derive_key("Zcash ZIP 2005 qk-derivation v1", qsk)`,
//! `rivk = ToScalar(PRF^expand_qk([0x0D] || ak || nk))`.
//! В orchard 0.17 этих функций нет. Схема та же, что в zkool2 (MIT),
//! проверка по опубликованным векторам `use_qsk`.

use ff::{FromUniformBytes, PrimeField};
use orchard::keys::{FullViewingKey, SpendingKey};
use pasta_curves::pallas;

use crate::Error;

const QK_CONTEXT: &str = "Zcash ZIP 2005 qk-derivation v1";

/// `PRF^expand_key(t)`, § 5.4.2 спецификации.
fn prf_expand(key: &[u8], t: &[&[u8]]) -> [u8; 64] {
    let mut state = blake2b_simd::Params::new()
        .hash_length(64)
        .personal(b"Zcash_ExpandSeed")
        .to_state();
    state.update(key);
    for part in t {
        state.update(part);
    }
    *state.finalize().as_array()
}

pub fn nk(sk: &SpendingKey) -> [u8; 32] {
    let fvk = FullViewingKey::from(sk).to_bytes();
    let mut out = [0u8; 32];
    out.copy_from_slice(&fvk[32..64]);
    out
}

pub fn qsk(sk: &SpendingKey) -> [u8; 32] {
    let mut out = [0u8; 32];
    out.copy_from_slice(&prf_expand(sk.to_bytes(), &[&[0x0C]])[..32]);
    out
}

pub fn qk(qsk: &[u8; 32]) -> [u8; 32] {
    blake3::derive_key(QK_CONTEXT, qsk)
}

pub fn rivk_ext(qk: &[u8; 32], ak: &[u8; 32], nk: &[u8; 32]) -> [u8; 32] {
    let bytes = prf_expand(qk, &[&[0x0D], ak, nk]);
    pallas::Scalar::from_uniform_bytes(&bytes).to_repr()
}

/// FVK группы: `ak` из DKG (чётный y), `nk` и `rivk` из общего `sk`.
pub fn group_fvk(sk: &SpendingKey, ak: &[u8; 32]) -> Result<FullViewingKey, Error> {
    let nk = nk(sk);
    let rivk = rivk_ext(&qk(&qsk(sk)), ak, &nk);
    fvk_from_parts(ak, &nk, &rivk)
}

/// FVK из трёх частей. Так его собирает zcash-svc, которому `sk` неизвестен.
pub fn fvk_from_parts(
    ak: &[u8; 32],
    nk: &[u8; 32],
    rivk: &[u8; 32],
) -> Result<FullViewingKey, Error> {
    if ak[31] & 0x80 != 0 {
        return Err(Error::InvalidKey("ak должен иметь чётный y"));
    }
    let mut bytes = [0u8; 96];
    bytes[..32].copy_from_slice(ak);
    bytes[32..64].copy_from_slice(nk);
    bytes[64..].copy_from_slice(rivk);
    FullViewingKey::from_bytes(&bytes).ok_or(Error::InvalidKey("FVK группы невалиден"))
}

#[cfg(test)]
#[allow(clippy::unwrap_used)]
mod tests {
    use super::*;

    // ak в векторах произвольный ключ группы, из sk он не выводится.
    // sk, ak, nk, qsk, qk, rivk_ext из zafe-core `zip2005_use_qsk.json`
    // (в том виде, как их приводит zkool2, rust/src/frost/keys.rs).
    const VECTORS: &[[&str; 6]] = &[
        [
            "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
            "262473baab7c8fbf24c39e0b2d2dd4736f7b74d7f3b6d32d1e8c62421368ad0e",
            "415e752227cb69652e2afa94816f630dcec1acdf3c3fb02e1e6b046e12a43111",
            "3282b2ba8b4e2a167865e5f83cbfe0ba868c7511996646d688c47d0df9d0800e",
            "eb2b2b6e29b2821e638deb0936ac7ee8c67cceb9bc0bda903bffef016a339496",
            "3961a3868cc3489cf7c6c3b6b619f11c208d38d63f05fb8500bcce5d4c6cef29",
        ],
        [
            "202122232425262728292a2b2c2d2e2f303132333435363738393a3b3c3d3e3f",
            "b6c6ed12bf8de427e60a72615e3ef838cd90572bb3a7b87cd92a928e4c959924",
            "c3e108702d8eab6e18289d40ec275ad48723d6f1bd9a0e5bdc35f56d8126820b",
            "d2f191d5316a447c9b3695168b6a199ea5bfa9d6c1ee538c34cc3e6c72207092",
            "ebee3906d5b8219fb1c88df7717fc12bf70875fa3cb32574e5d2f515e3cd4a76",
            "bdfd6c44d326a9afe81584d21d8f56977abb12fea2c26f8fa24c22d88e0ffd28",
        ],
        [
            "404142434445464748494a4b4c4d4e4f505152535455565758595a5b5c5d5e5f",
            "7199cb8dcad65ac39e07845e6e90dad3db3678d0d94ad5319fb9cc480b799a2c",
            "4dab5080d322b5edbe965f14eb9018cf1ae45fcebd2bec18d0b14aa2b9ca550a",
            "55c38ef2db8674e006602899e59c9b596a3a443cb5401933a64a9177028e5fe3",
            "c4441905e40aaebd8612340e58937c30d8c5c3facbfdd3a449900b13309f3411",
            "dbefd1758ed49ad4407e0dd2b7f9817183cef03d2d1c6c089867d02e9d87840e",
        ],
        [
            "606162636465666768696a6b6c6d6e6f707172737475767778797a7b7c7d7e7f",
            "a11032f8472dac59c147446a31e9d5216ad3633d23fea457c09687ed20de4e30",
            "e9c1f5e89f6dd09730b34d9c53850061fe0e27fedf1a129d070e55e51c54663f",
            "4f30b0163bd2e244c2342ba391397fd637888d917e59911c91557308316dbb83",
            "59769600e97271c9abb6e37f42983ec72d3943c18d6b87a007ae5e0ab7c6f992",
            "14880f506da0342f710da7ebe5f9893aa70882a14fce3de51564dc0e1b756c24",
        ],
        [
            "808182838485868788898a8b8c8d8e8f909192939495969798999a9b9c9d9e9f",
            "bc8e295497b870df6e9245fca673644a573fac6e87c06a359947052a484d4e34",
            "f7d65fb89f857e2d33d780b6f320912ae96b041f59202a413be9ed2b61a00526",
            "f0b03c8a52c26c8f7c6da17fb39ca102e24bdab578532038442989a1c9ad3e46",
            "2981b127055c8bcfa7e907f54b711b36f960aea9ffd9f3e8ed5056eb11932c53",
            "5e4d9ac9325c8459f454e965bbfe22e1e74bf00cd1b32dd603c453894e4e5c33",
        ],
        [
            "a0a1a2a3a4a5a6a7a8a9aaabacadaeafb0b1b2b3b4b5b6b7b8b9babbbcbdbebf",
            "54fc20a13108675cc4e9c2b3a7db4935c6a5e0ae3b7d06a414e942bb0924f533",
            "ed939edfe0fd34727520bf3fe1c897e64e018f036ac6d72de58e98a8b7fe3102",
            "11fcf1e2a269d29a054484ed675c4a1d6b373959bf76c7f69f0293fbcbbbe6ed",
            "729120bc0a537024e08c54bf2608fbc0d96c1d1b0282ad45b9b45e96b9f99e2c",
            "bd4b9f800e66d5dcc36a7433203bbdcfa9b50a68f9200f8d901642ef7833d73d",
        ],
        [
            "c0c1c2c3c4c5c6c7c8c9cacbcccdcecfd0d1d2d3d4d5d6d7d8d9dadbdcdddedf",
            "b9c12dae434a642dee6b4f2a69f89b94b2ab5c49c068aeebbe718cbaeacff715",
            "01fd7cfb9766b81d0576747bc26e8c5863ce168fc3de4592c378ad0eb2001f36",
            "ce0e4e78f8016917aa163de34243c3dcb7b347fd71478e1efc54d18525c1b19d",
            "f28a544e6ecdd91afb0582475015a0110a8b7d7b1f6bb99112b525d810e9c67b",
            "3dbc80db8723f3309908dcfd77e77b07d4e1987518853a912113d91993217315",
        ],
        [
            "e0e1e2e3e4e5e6e7e8e9eaebecedeeeff0f1f2f3f4f5f6f7f8f9fafbfcfdfeff",
            "b305ad406f711aa989d1d6cd4884c9ef363400a1c9710013d91042610c27d139",
            "85aa381d0d90261d2778480d39ca0dd6d7e8c7622f49fcd40427376994c9ed0f",
            "c275d3b32fc163bcd5b21fdd0f6bea2bb43c6fbc735c3afe3b18d544f997b0ff",
            "bf2f6500f2b79c408cee47e9e803214d3f78eda43b13ff5e28e2f792aac834d7",
            "f19e0b2847c4c04a2258f7e2822281884460d337dee34a6b101413fff8d1041b",
        ],
    ];

    fn b32(h: &str) -> [u8; 32] {
        hex::decode(h).unwrap().try_into().unwrap()
    }

    #[test]
    fn use_qsk_matches_published_vectors() {
        for (i, v) in VECTORS.iter().enumerate() {
            let sk = SpendingKey::from_bytes(b32(v[0])).unwrap();
            let ak = b32(v[1]);
            assert_eq!(hex::encode(nk(&sk)), v[2], "{i}: nk");
            let q = qsk(&sk);
            assert_eq!(hex::encode(q), v[3], "{i}: qsk");
            assert_eq!(hex::encode(qk(&q)), v[4], "{i}: qk");
            let fvk = group_fvk(&sk, &ak).unwrap().to_bytes();
            assert_eq!(
                hex::encode(fvk),
                format!("{}{}{}", v[1], v[2], v[5]),
                "{i}: fvk"
            );
        }
    }
}
