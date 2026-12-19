//! Входы и выходы методов, как в signer.d.ts. Bytes64 это base64 со padding.

use serde::{Deserialize, Serialize};
use serde_bytes::ByteBuf;

#[derive(Clone, Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct KeygenMember {
    pub member_id: String,
    pub identifier: String,
}

#[derive(Clone, Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct KeygenMemberRound1 {
    pub member_id: String,
    pub identifier: String,
    pub round1_package: String,
    pub transport_public_key: String,
}

#[derive(Clone, Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct KeygenStartInput {
    pub keygen_session_id: String,
    pub fund_id: String,
    pub threshold: u16,
    pub my_member_id: String,
    pub participants: Vec<KeygenMember>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct KeygenRound1Result {
    pub state: ByteBuf,
    pub public_package: String,
    pub transport_public_key: String,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct KeygenRound2Input {
    pub state: ByteBuf,
    pub participants: Vec<KeygenMemberRound1>,
}

#[derive(Clone, Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct OutgoingPackage {
    pub recipient_member_id: String,
    pub encrypted_package: String,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct KeygenRound2Result {
    pub state: ByteBuf,
    pub packages: Vec<OutgoingPackage>,
    pub safety_code: String,
}

#[derive(Clone, Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct IncomingPackage {
    pub sender_member_id: String,
    pub encrypted_package: String,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct KeygenFinalizeInput {
    pub state: ByteBuf,
    pub received: Vec<IncomingPackage>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct KeygenFinalizeResult {
    pub key_share: ByteBuf,
    pub group_public_package: String,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct CommitmentResult {
    pub nonces: ByteBuf,
    pub commitment: String,
}

#[derive(Clone, Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ApprovedOutput {
    pub address: String,
    pub amount_zat: String,
}

#[derive(Clone, Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ApprovedSpend {
    pub network: String,
    pub outputs: Vec<ApprovedOutput>,
    pub max_fee_zat: String,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct SignInput {
    pub key_share: ByteBuf,
    pub nonces: ByteBuf,
    pub package: String,
    pub verification_payload: String,
    pub approved: ApprovedSpend,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct SignResult {
    pub signature_share: String,
    pub fee_zat: String,
}
