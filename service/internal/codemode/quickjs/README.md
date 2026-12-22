# QuickJS

`qjs-wasi.wasm` is the unmodified WASI build of [quickjs-ng](https://github.com/quickjs-ng/quickjs) v0.18.0 (MIT, see
`LICENSE`), from its [release page](https://github.com/quickjs-ng/quickjs/releases/tag/v0.18.0). It is embedded in the
SickRock binary and runs the scripts sent to the MCP server.

To update it, replace the file with a newer release's `qjs-wasi.wasm`, check the digest against the one GitHub lists for
that release, and change `quickJSSHA256` in `../sandbox_test.go`. The tests in that file check the isolation.
