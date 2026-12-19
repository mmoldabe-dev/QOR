// Код gRPC из api/proto. protox разбирает .proto сам, системный protoc не нужен.
fn main() -> Result<(), Box<dyn std::error::Error>> {
    let root = "../api/proto";
    let files = ["zcash/v1/zcash.proto", "zcash/v1/errors.proto"];
    println!("cargo:rerun-if-changed=build.rs");
    for f in files {
        println!("cargo:rerun-if-changed={root}/{f}");
    }
    let fds = protox::compile(files, [root])?;
    // Клиент нужен примеру сквозной проверки (examples/e2e.rs).
    tonic_prost_build::configure().compile_fds(fds)?;
    Ok(())
}
