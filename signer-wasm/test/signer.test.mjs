// Проверка собранного пакета (pkg/) через тот же loadSigner, что видит фронт.
// Запуск: npm run build && npm test
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import { loadSigner } from "../index.js";

const wasm = await readFile(new URL("../pkg/qor_signer_wasm_bg.wasm", import.meta.url));
const signer = await loadSigner(wasm);

const n = 3;
const members = Array.from({ length: n }, (_, k) => ({
  memberId: `member-${k + 1}`,
  identifier: Buffer.from([k + 1]).toString("base64"),
}));

async function keygen() {
  const r1 = [];
  for (const m of members) {
    r1.push(
      await signer.keygenRound1({
        keygenSessionId: "kg-node",
        fundId: "fund-node",
        threshold: 2,
        myMemberId: m.memberId,
        participants: members,
      }),
    );
  }
  const view = members.map((m, k) => ({
    ...m,
    round1Package: r1[k].publicPackage,
    transportPublicKey: r1[k].transportPublicKey,
  }));
  const r2 = [];
  for (const r of r1) r2.push(await signer.keygenRound2({ state: r.state, participants: view }));
  const fin = [];
  for (const [k, r] of r2.entries()) {
    const received = r2.flatMap((other, j) =>
      other.packages
        .filter((p) => p.recipientMemberId === members[k].memberId)
        .map((p) => ({ senderMemberId: members[j].memberId, encryptedPackage: p.encryptedPackage })),
    );
    fin.push(await signer.keygenFinalize({ state: r.state, received }));
  }
  return { r1, r2, fin };
}

test("loadSigner возвращает тот же экземпляр", async () => {
  assert.equal(await loadSigner(), signer);
});

test("DKG 2-из-3: типы, одинаковый ключ и код безопасности", async () => {
  const { r1, r2, fin } = await keygen();
  assert.ok(r1[0].state instanceof Uint8Array);
  assert.equal(typeof r1[0].publicPackage, "string");
  assert.equal(Buffer.from(r1[0].transportPublicKey, "base64").length, 32);
  assert.ok(r2.every((r) => r.safetyCode === r2[0].safetyCode));
  assert.match(r2[0].safetyCode, /^\d{5}( \d{5}){4}$/);
  assert.equal(r2[0].packages.length, n - 1);
  assert.ok(fin.every((f) => f.groupPublicPackage === fin[0].groupPublicPackage));
  assert.ok(fin[0].keyShare instanceof Uint8Array);

  const c = await signer.createCommitment(fin[0].keyShare);
  assert.ok(c.nonces instanceof Uint8Array);
  assert.equal(Buffer.from(c.commitment, "base64").length, 1 + 16 * 64);
});

test("ошибки приходят как SignerError с кодом и виновным", async () => {
  await assert.rejects(signer.createCommitment(new Uint8Array([1, 2, 3])), (e) => {
    assert.equal(e.name, "SignerError");
    assert.equal(e.code, "invalid_input");
    return true;
  });
  await assert.rejects(signer.keygenRound1({ nonsense: true }), { name: "SignerError", code: "invalid_input" });

  const { r2 } = await keygen();
  const received = r2.slice(1).map((other, j) => {
    const p = other.packages.find((x) => x.recipientMemberId === "member-1");
    const bytes = Buffer.from(p.encryptedPackage, "base64");
    bytes[bytes.length - 1] ^= 1;
    return { senderMemberId: members[j + 1].memberId, encryptedPackage: bytes.toString("base64") };
  });
  await assert.rejects(signer.keygenFinalize({ state: r2[0].state, received }), (e) => {
    assert.equal(e.code, "invalid_keygen_package");
    assert.ok(["member-2", "member-3"].includes(e.memberId));
    return true;
  });
});

test("sign отклоняет мусор до подписи", async () => {
  const { fin } = await keygen();
  const c = await signer.createCommitment(fin[0].keyShare);
  await assert.rejects(
    signer.sign({
      keyShare: fin[0].keyShare,
      nonces: c.nonces,
      package: "AQ==",
      verificationPayload: "AQ==",
      approved: { network: "testnet", outputs: [], maxFeeZat: "10000" },
    }),
    { name: "SignerError", code: "invalid_input" },
  );
});
