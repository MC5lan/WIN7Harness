# WASM capability fixture

Std-only Rust WASI module used by `TestCapabilityHostFunctions`.
It imports the explicit `harness` host module:

- `log(level, ptr, len)`
- `read_file(path_ptr, path_len, out_ptr, out_cap) -> i32`
- `write_file(path_ptr, path_len, data_ptr, data_len) -> i32`
- `config(key_ptr, key_len, out_ptr, out_cap) -> i32`

Arguments: `<input relative path> <output relative path>`.
The module logs both return codes to stderr.

Rebuild (Rust 1.97+, target `wasm32-wasip1`):

```powershell
rustup target add wasm32-wasip1
cargo build --release --target wasm32-wasip1
Copy-Item target\wasm32-wasip1\release\wasm-capability-fixture.wasm .\capabilities.wasm -Force
```
