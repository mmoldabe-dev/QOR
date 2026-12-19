// Сборка pkg/: cargo под wasm32, затем wasm-bindgen. Нужны rustup target
// wasm32-unknown-unknown, clang и wasm-bindgen-cli той же версии, что в Cargo.lock.
import { execFileSync } from "node:child_process";
import { existsSync, rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const pkgRoot = join(here, "..");
const repoRoot = join(pkgRoot, "..");
const env = {
  ...process.env,
  // secp256k1 из pczt собирается из C: под wasm нужен clang.
  CC_wasm32_unknown_unknown: process.env.CC_wasm32_unknown_unknown ?? "clang",
  AR_wasm32_unknown_unknown: process.env.AR_wasm32_unknown_unknown ?? "llvm-ar",
};

function run(cmd, args) {
  console.log(`> ${cmd} ${args.join(" ")}`);
  execFileSync(cmd, args, { cwd: repoRoot, env, stdio: "inherit" });
}

run("cargo", ["build", "--release", "--locked", "-p", "qor-signer-wasm", "--target", "wasm32-unknown-unknown"]);

const out = join(pkgRoot, "pkg");
rmSync(out, { recursive: true, force: true });
run("wasm-bindgen", [
  "--target", "web",
  "--no-typescript",
  "--out-dir", out,
  join(repoRoot, "target", "wasm32-unknown-unknown", "release", "qor_signer_wasm.wasm"),
]);

const wasmFile = join(out, "qor_signer_wasm_bg.wasm");
try {
  run("wasm-opt", ["-Oz", "--enable-bulk-memory", "--enable-nontrapping-float-to-int", "-o", wasmFile, wasmFile]);
} catch {
  console.log("wasm-opt не найден или упал: оставляю файл без сжатия");
}
if (!existsSync(wasmFile)) throw new Error("pkg не собран");
