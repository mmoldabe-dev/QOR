//! Методы для JavaScript. Обёртка `index.js` делает их асинхронными и превращает
//! ошибки в `SignerError`.

use serde::Serialize;
use serde::de::DeserializeOwned;
use wasm_bindgen::prelude::*;
use zeroize::Zeroizing;

use crate::{Result, SignerError};

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct JsError<'a> {
    code: &'a str,
    message: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    member_id: Option<&'a str>,
}

fn to_js(e: &SignerError) -> JsValue {
    let err = JsError {
        code: e.code(),
        message: e.to_string(),
        member_id: e.member_id(),
    };
    serde_wasm_bindgen::to_value(&err).unwrap_or_else(|_| JsValue::from_str(&err.message))
}

fn output<O: Serialize>(o: O) -> std::result::Result<JsValue, JsValue> {
    o.serialize(&serde_wasm_bindgen::Serializer::new())
        .map_err(|e| to_js(&SignerError::Internal(e.to_string())))
}

fn run<I: DeserializeOwned, O: Serialize>(
    input: JsValue,
    f: impl FnOnce(I) -> Result<O>,
) -> std::result::Result<JsValue, JsValue> {
    let input: I = serde_wasm_bindgen::from_value(input)
        .map_err(|e| to_js(&SignerError::InvalidInput(e.to_string())))?;
    output(f(input).map_err(|e| to_js(&e))?)
}

#[wasm_bindgen(js_name = keygenRound1)]
pub fn keygen_round1(input: JsValue) -> std::result::Result<JsValue, JsValue> {
    run(input, crate::keygen_round1)
}

#[wasm_bindgen(js_name = keygenRound2)]
pub fn keygen_round2(input: JsValue) -> std::result::Result<JsValue, JsValue> {
    run(input, crate::keygen_round2)
}

#[wasm_bindgen(js_name = keygenFinalize)]
pub fn keygen_finalize(input: JsValue) -> std::result::Result<JsValue, JsValue> {
    run(input, crate::keygen_finalize)
}

#[wasm_bindgen(js_name = createCommitment)]
pub fn create_commitment(key_share: Vec<u8>) -> std::result::Result<JsValue, JsValue> {
    let key_share = Zeroizing::new(key_share);
    output(crate::create_commitment(&key_share).map_err(|e| to_js(&e))?)
}

#[wasm_bindgen]
pub fn sign(input: JsValue) -> std::result::Result<JsValue, JsValue> {
    run(input, crate::sign)
}
