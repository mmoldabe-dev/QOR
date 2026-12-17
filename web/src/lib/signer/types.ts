/**
 * Порт `signer-wasm/signer.d.ts` v0 (коммит a50be98) внутрь web.
 * Когда Азамат опубликует npm-пакет @qor/signer-wasm, loadSigner() ниже начнёт
 * возвращать настоящую реализацию без правки экранов.
 *
 * Публичные данные — строки base64 (Bytes64), их передают в API и обратно без изменений.
 * Секреты — Uint8Array: нельзя отправлять на сервер и логировать, в IndexedDB
 * хранить только зашифрованными. После использования массив обнуляется: fill(0).
 */

/** Стандартный base64 с padding, как OpaqueBytes в OpenAPI. */
export type Bytes64 = string

/** Целое число zatoshi строкой, как Zatoshi в OpenAPI. */
export type ZatoshiString = string

/** Секретные байты. */
export type SecretBytes = Uint8Array

export interface KeygenMember {
  memberId: string
  /** Поле identifier из KeygenSession. */
  identifier: Bytes64
}

export interface KeygenMemberRound1 extends KeygenMember {
  /** Поле round1_package из KeygenSession. */
  round1Package: Bytes64
  /** Поле transport_public_key из KeygenSession. */
  transportPublicKey: Bytes64
}

export interface KeygenStartInput {
  keygenSessionId: string
  fundId: string
  threshold: number
  myMemberId: string
  /** Все участники церемонии, включая текущего. */
  participants: KeygenMember[]
}

export interface KeygenRound1Result {
  /** Состояние для второго раунда. Хранится зашифрованным до отправки. */
  state: SecretBytes
  /** В POST /keygen/{id}/round1 как public_package. */
  publicPackage: Bytes64
  /** В POST /keygen/{id}/round1 как transport_public_key. */
  transportPublicKey: Bytes64
}

export interface KeygenRound2Input {
  state: SecretBytes
  /** Все участники церемонии, включая текущего, когда у каждого есть пакет раунда 1. */
  participants: KeygenMemberRound1[]
}

export interface KeygenRound2Result {
  /** Заменяет состояние первого раунда. */
  state: SecretBytes
  /** В POST /keygen/{id}/round2: по одному пакету каждому другому участнику. */
  packages: { recipientMemberId: string; encryptedPackage: Bytes64 }[]
  /** Код церемонии: у всех участников совпадает, сверяют голосом до пополнения фонда. */
  safetyCode: string
}

export interface KeygenFinalizeInput {
  state: SecretBytes
  /** Поле my_received_packages из KeygenSession. */
  received: { senderMemberId: string; encryptedPackage: Bytes64 }[]
}

export interface KeygenFinalizeResult {
  /** Доля ключа. Сохраняется в хранилище и бэкап до POST /keygen/{id}/finalize. */
  keyShare: SecretBytes
  /** В POST /keygen/{id}/finalize как group_public_package. У всех участников одинаковый. */
  groupPublicPackage: Bytes64
}

export interface CommitmentResult {
  /**
   * Одноразовые nonces к этому commitment. Хранятся зашифрованными до подписи.
   * В бэкап не включаются.
   */
  nonces: SecretBytes
  /** В POST /proposals/{id}/votes или /signing/{id}/commitments как commitment. */
  commitment: Bytes64
}

/** То, что одобрил пользователь: из заявки, которую он видел, а не из пакета подписи. */
export interface ApprovedSpend {
  network: 'testnet'
  outputs: { address: string; amountZat: ZatoshiString }[]
  maxFeeZat: ZatoshiString
}

export interface SignInput {
  keyShare: SecretBytes
  nonces: SecretBytes
  /** Поле package из SigningPackage. */
  package: Bytes64
  /** Поле verification_payload из SigningPackage (PCZT). */
  verificationPayload: Bytes64
  approved: ApprovedSpend
}

export interface SignResult {
  /** В POST /signing/{id}/shares как signature_share. */
  signatureShare: Bytes64
  /** Комиссия, прочитанная из самой транзакции. */
  feeZat: ZatoshiString
}

export interface Signer {
  keygenRound1(input: KeygenStartInput): Promise<KeygenRound1Result>
  keygenRound2(input: KeygenRound2Input): Promise<KeygenRound2Result>
  keygenFinalize(input: KeygenFinalizeInput): Promise<KeygenFinalizeResult>

  /** Для каждого голоса «за» и каждой новой сессии подписи нужен новый вызов. */
  createCommitment(keyShare: SecretBytes): Promise<CommitmentResult>

  /**
   * Проверяет, что транзакция совпадает с approved, и только потом подписывает.
   *
   * Повтор nonces раскрывает долю ключа. Порядок обязателен:
   *   1. в одной транзакции IndexedDB прочитать и удалить nonces (vault.takeNonces);
   *   2. вызвать sign;
   *   3. отправить signatureShare; при сбое сети повторять отправку, а не sign.
   */
  sign(input: SignInput): Promise<SignResult>
}

export interface SignerError extends Error {
  name: 'SignerError'
  code: SignerErrorCode
  /** Чей пакет не прошёл проверку, если это известно. */
  memberId?: string
}

export type SignerErrorCode =
  /** Входные данные не разобрать или не хватает участника. */
  | 'invalid_input'
  /** Пакет DKG не прошёл проверку или не расшифрован. Церемонию начать заново. */
  | 'invalid_keygen_package'
  /** Транзакция не совпала с approved. Подписывать нельзя, это повод для тревоги. */
  | 'transaction_mismatch'
  /** Пакет подписи собран для других commitments или другого фонда. */
  | 'package_mismatch'
  | 'internal'
