# tden-cosmos-sdk

简体中文 · [English](README.md)

**TDEN（可信数字生态网络）**维护的 Cosmos SDK `v0.50.15` 安全依赖分支，供 `tden-chain` 与 `tden-gateway` 统一依赖。

## 仓库定位

`tden-chain/go.mod` 与 `tden-gateway/go.mod` 均通过 `replace` 指令固定引用本仓库：

```go
replace github.com/cosmos/cosmos-sdk => github.com/sunbird84/tden-cosmos-sdk v0.50.15-tden.1.0.20261110142155-5781cfb2f706
```

## 相对上游 `cosmos/cosmos-sdk v0.50.15` 的核心改动

1. **OpenPGP 安全依赖迁移（`276ae184e452`，标签 `v0.50.15-tden.1`）**：
   - 将已停止维护的 `golang.org/x/crypto/openpgp` 迁移至 `github.com/ProtonMail/go-crypto/openpgp`，消除 `govulncheck` 报告的遗留 OpenPGP 漏洞风险。
2. **创世交易初始化上下文修复（`5781cfb2f706`，标签 `v0.50.15-tden.2`）**：
   - 修正 `x/genutil` 与 `baseapp` 创世路径（`baseapp/genesis.go`、`x/genutil/gentx.go`），确保创世交易在正确的初始化上下文中执行，满足 TDEN 干净创世装配与回放一致性要求。

## 维护边界

- 本仓库仅作 Cosmos SDK `v0.50.15` 的最小化安全与正确性维护分支。
- 严禁重写已被 `go.mod` / `go.sum` 锁定的历史提交（`276ae184e452`、`5781cfb2f706`），确保全链与网关的可复现构建和摘要核验长期有效。
- 继承自上游的 GitHub Actions 工作流在本 fork 上保持禁用。

## 许可证

遵循上游 `cosmos/cosmos-sdk` 的 Apache-2.0 许可证；本分支增量修改版权归属 © 2026 sunbird84。
