// Реализация loadSigner из signer.d.ts поверх wasm-модуля из pkg/.
import init, * as wasm from "./pkg/qor_signer_wasm.js";

function signerError(code, message, memberId) {
  const err = new Error(message);
  err.name = "SignerError";
  err.code = code;
  if (memberId) err.memberId = memberId;
  return err;
}

function toSignerError(e) {
  if (e && typeof e === "object" && typeof e.code === "string") {
    return signerError(e.code, e.message ?? e.code, e.memberId);
  }
  // Сбой самого wasm (например, нехватка памяти): экземпляр лучше не переиспользовать.
  return signerError("internal", String(e?.message ?? e));
}

function method(fn) {
  return async (arg) => {
    try {
      return fn(arg);
    } catch (e) {
      throw toSignerError(e);
    }
  };
}

let loading = null;

/**
 * Загружает wasm. Повторные вызовы возвращают тот же экземпляр.
 * Необязательный source (URL, Response или байты wasm) нужен там, где файл не
 * находится по import.meta.url, например в Node.
 */
export function loadSigner(source) {
  if (!loading) {
    loading = init(source === undefined ? undefined : { module_or_path: source }).then(
      () =>
        Object.freeze({
          keygenRound1: method(wasm.keygenRound1),
          keygenRound2: method(wasm.keygenRound2),
          keygenFinalize: method(wasm.keygenFinalize),
          createCommitment: method(wasm.createCommitment),
          sign: method(wasm.sign),
        }),
      (e) => {
        loading = null;
        throw signerError("internal", `wasm не загрузился: ${e?.message ?? e}`);
      },
    );
  }
  return loading;
}
