# tden-cosmos-sdk

简体中文 · [English](README.md)

基于官方 **Cosmos SDK `v0.55.2`** 与 **CometBFT `v0.40.1`** 维护的 **TDEN（可信数字生态网络）**最小化安全与正确性分支。

## 安全基线

- 基于官方 **Cosmos SDK `v0.55.2`**，根 `go.mod` 与 `store/go.mod` 统一锁定 **`github.com/cometbft/cometbft v0.40.1`**。
- 内置上游安全修复 **`GHSA-m5cv-cwvp-25hg`**（`CheckTx` 拒绝 `timeout_height == blockHeight` 与 `timeout_timestamp == blockTime`）以及 **`GHSA-xhmq-g59g-c4cv`**。
- **默认不启用**实验性 **`mldsa65`** 后量子共识密钥。
- 保留上游 `go.mod` 必需的 `github.com/99designs/keyring` 与 `github.com/syndtr/goleveldb` `replace` 声明；同时根模块 `go.mod` 为本仓构建与单测配置了 `github.com/cosmos/cosmos-sdk/store/v2 => ./store`（Go 工具链仅在主模块生效，不会将 `replace` 传递到下游依赖，下游项目通过显式 `replace` 指向对应的 `store/v2` 标签）。

## 相对上游 `cosmos/cosmos-sdk v0.55.2` 的 3 项最小化 TDEN 补丁

1. **OpenPGP 依赖迁移（`crypto/armor.go`、`go.mod`、`go.sum`）**：
   - 将已弃用的 `golang.org/x/crypto/openpgp/armor` 迁移至 `github.com/ProtonMail/go-crypto/openpgp/armor`。
   - 保留有界、严格的 `DecodeArmor` 校验实现（1 MiB 总长度上限、头部数量/长度/ASCII/重复键校验、正文行长限制、RFC 4880 CRC-24 校验含合法空负载往返解码，以及尾随垃圾行拒绝）。
2. **InitGenesis 缓存分支 `gentx` 执行（`baseapp/state/manager.go`、`baseapp/genesis.go`、`x/genutil/gentx.go`）**：
   - 新增线程安全的 `(*state.Manager).SwapFinalizeState`、`(*state.Manager).WithFinalizeState` 与 `(*state.Manager).WithFinalizeLock`，以及 `(*baseapp.BaseApp).ExecuteGenesisTxWithContext(sdk.Context, []byte) error`，确保 `ExecuteGenesisTx` 与 `ExecuteGenesisTxWithContext` 严格互斥串行、创世交易在调用方提供的 `CacheMultiStore` 分支内执行并在返回时恢复原 `finalizeBlockState`。
   - 在 `(*state.Manager).ClearState(sdk.ExecModeFinalize)` 中增加对 `nil` 追踪 `span` 的空指针防护，避免清理 `state.NewState` 构造的状态时发生 panic。
   - 在 `x/genutil` 新增 `ContextualGenesisTxHandler` 接口，`DeliverGenTxs` 在处理器支持时优先调用 `ExecuteGenesisTxWithContext`。
3. **`store/v2` 嵌套迭代器错误透传（`store/internal/btree/memiterator.go`、`store/cachekv/internal/mergeiterator.go`、`store/prefix/store.go`）**：
   - 纯内存 `btree` 迭代器正常耗尽时返回 `Error() == nil`，`Close()` 时置为失效。
   - `cacheMergeIterator` 通过 `errors.Join` 合并并透传父子迭代器的真实错误，任一子侧出错即判定为无效；`Close()` 同时关闭父子两侧并保留双侧关闭错误；失效或报错后继续访问触发 panic。
   - `prefixIterator` 直接透传底层迭代器的 `Error()`，底层报错时立即失效，且不将正常耗尽包装成错误。

## 许可证

遵循上游 `cosmos/cosmos-sdk` 的 Apache-2.0 许可证；本分支增量修改版权归属 © 2026 sunbird84。
