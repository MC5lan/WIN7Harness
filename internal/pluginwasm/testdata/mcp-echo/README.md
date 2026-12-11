# WASM MCP echo fixture

Minimal std-only Rust WASI MCP server used by `TestMCPServerOverWASM`.
It answers `initialize`, `tools/list` and `tools/call` for a read-only `echo` tool.

`mcp-echo.wasm` is checked in so `go test` does not require a Rust toolchain.
`mcp-input.jsonl` is a manual stdio transcript.

Rebuild (Rust 1.97+, target `wasm32-wasip1`):

```powershell
rustup target add wasm32-wasip1
cargo build --release --target wasm32-wasip1
Copy-Item target\wasm32-wasip1\release\wasm-mcp-echo.wasm .\mcp-echo.wasm -Force
```
