# tden-cosmos-sdk

[简体中文](README.zh.md) · English

Security-maintained Cosmos SDK `v0.50.15` dependency fork used by **TDEN (Trusted Digital Ecosystem Network)** (`tden-chain` and `tden-gateway`).

## Purpose

Both `tden-chain/go.mod` and `tden-gateway/go.mod` pin this repository via `replace`:

```go
replace github.com/cosmos/cosmos-sdk => github.com/sunbird84/tden-cosmos-sdk v0.50.15-tden.1.0.20261110142155-5781cfb2f706
```

## Key Differences from Upstream `cosmos/cosmos-sdk v0.50.15`

1. **OpenPGP dependency security migration (`276ae184e452`, tag `v0.50.15-tden.1`)**:
   - Migrates legacy `golang.org/x/crypto/openpgp` usage to `github.com/ProtonMail/go-crypto/openpgp` so Go vulnerability scans (`govulncheck`) stay free of deprecated OpenPGP advisories.
2. **Genesis initialization context fix (`5781cfb2f706`, tag `v0.50.15-tden.2`)**:
   - Ensures `x/genutil` executes genesis transactions inside the initialization context (`baseapp/genesis.go`, `x/genutil/gentx.go`), matching TDEN clean-network genesis assembly and replay verification.

## Maintenance Policy

- This repository is strictly a minimal security and correctness dependency fork of Cosmos SDK `v0.50.15`.
- Keep pinned commit hashes (`276ae184e452`, `5781cfb2f706`) immutable so reproducible builds and `go.sum` verification across `tden-chain` and `tden-gateway` remain intact.
- Upstream GitHub Actions workflows inherited from `cosmos/cosmos-sdk` are disabled on this fork.

## License

Apache-2.0 (inherited from upstream `cosmos/cosmos-sdk`). Modifications © 2026 sunbird84.
