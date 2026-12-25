# tden-cosmos-sdk

[简体中文](README.zh.md) · English

Minimal security and correctness fork of official **Cosmos SDK `v0.55.2`** pinned to **CometBFT `v0.40.1`**, maintained for **TDEN (Trusted Digital Ecosystem Network)**.

## Security Baseline

- Built on official **Cosmos SDK `v0.55.2`** and **CometBFT `v0.40.1`** (both root `go.mod` and `store/go.mod` pin `github.com/cometbft/cometbft v0.40.1`).
- Includes upstream security fixes **`GHSA-m5cv-cwvp-25hg`** (CheckTx rejects `timeout_height == blockHeight` and `timeout_timestamp == blockTime`) and **`GHSA-xhmq-g59g-c4cv`**.
- Experimental **`mldsa65`** post-quantum consensus keys are **not enabled by default**.
- Upstream `replace` directives required by Cosmos SDK (`github.com/99designs/keyring` and `github.com/syndtr/goleveldb`) are preserved. The root `go.mod` also maps `github.com/cosmos/cosmos-sdk/store/v2 => ./store` so in-repo builds and unit tests exercise the patched local `store/v2` module; Go only applies `replace` directives to the main module and never propagates them transitively, so downstream consumers pin the patched `store/v2` release tag via their own explicit `replace` directive.

## Minimal TDEN Patches over Upstream `cosmos/cosmos-sdk v0.55.2`

1. **OpenPGP migration (`crypto/armor.go`, `go.mod`, `go.sum`)**:
   - Replaces deprecated `golang.org/x/crypto/openpgp/armor` with `github.com/ProtonMail/go-crypto/openpgp/armor`.
   - Implements bounded, strict `DecodeArmor` validation (1 MiB size cap, header count/length/ASCII/duplicate checks, body line length cap, CRC-24 verification including valid empty-payload RFC 4880 CRC-24 roundtrip, and trailing-line rejection).
2. **InitGenesis cached-branch `gentx` execution (`baseapp/state/manager.go`, `baseapp/genesis.go`, `x/genutil/gentx.go`)**:
   - Adds thread-safe `(*state.Manager).SwapFinalizeState`, `(*state.Manager).WithFinalizeState`, and `(*state.Manager).WithFinalizeLock`, plus `(*baseapp.BaseApp).ExecuteGenesisTxWithContext(sdk.Context, []byte) error`, so `ExecuteGenesisTx` and `ExecuteGenesisTxWithContext` are mutually serialized, execute contextual genesis transactions strictly inside the caller's `CacheMultiStore` branch, and always restore the previous `finalizeBlockState` on return.
   - Guards `nil` tracing spans in `(*state.Manager).ClearState(sdk.ExecModeFinalize)` so clearing states constructed via `state.NewState` never panics.
   - Adds `ContextualGenesisTxHandler` in `x/genutil` so `DeliverGenTxs` dispatches to `ExecuteGenesisTxWithContext` when supported by the handler.
3. **`store/v2` nested iterator error propagation (`store/internal/btree/memiterator.go`, `store/cachekv/internal/mergeiterator.go`, `store/prefix/store.go`)**:
   - In-memory `btree` iterator reports `Error() == nil` on healthy exhaustion and invalidates itself on `Close()`.
   - `cacheMergeIterator` exposes real errors from both parent and cache children via `errors.Join`, marks itself invalid whenever either child fails, closes both children and joins close errors, and panics when used while invalid or errored.
   - `prefixIterator` delegates `Error()` directly to its underlying iterator and invalidates on underlying failure without turning healthy exhaustion into an error.

## License

Apache-2.0 (inherited from upstream `cosmos/cosmos-sdk`). Modifications © 2026 sunbird84.
