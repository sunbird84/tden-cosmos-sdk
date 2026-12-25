package baseapp

import (
	"errors"

	"github.com/cometbft/cometbft/abci/types"

	"cosmossdk.io/core/genesis"

	"github.com/cosmos/cosmos-sdk/baseapp/state"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

var _ genesis.TxHandler = (*BaseApp)(nil)

// © 2026 sunbird84
// executeGenesisTxUnlocked 在调用方已持有 finalize 串行锁（或 stateManager 为空）时直接执行创世交易。
// executeGenesisTxUnlocked executes a genesis transaction assuming the caller already holds the finalize lock (or stateManager is nil).
func (ba *BaseApp) executeGenesisTxUnlocked(tx []byte) error {
	res := ba.deliverTx(tx, nil, nil, -1, nil)

	if res.Code != types.CodeTypeOK {
		return errors.New(res.Log)
	}

	return nil
}

// © 2026 sunbird84
// ExecuteGenesisTx implements genesis.GenesisState from
// cosmossdk.io/core/genesis to set initial state in genesis,
// serialized against ExecuteGenesisTxWithContext via stateManager.WithFinalizeLock when stateManager is non-nil.
func (ba *BaseApp) ExecuteGenesisTx(tx []byte) error {
	if ba.stateManager != nil {
		return ba.stateManager.WithFinalizeLock(func() error {
			return ba.executeGenesisTxUnlocked(tx)
		})
	}

	return ba.executeGenesisTxUnlocked(tx)
}

// © 2026 sunbird84
// ExecuteGenesisTxWithContext 在给定的缓存上下文分支中执行创世交易，并在返回时恢复原 finalizeBlockState。
// ExecuteGenesisTxWithContext executes a genesis transaction inside the supplied cached context branch
// and restores the previous finalizeBlockState on return.
func (ba *BaseApp) ExecuteGenesisTxWithContext(ctx sdk.Context, tx []byte) error {
	if ctx.IsZero() {
		return errors.New("genesis tx context must not be zero")
	}
	ms, ok := ctx.MultiStore().(storetypes.CacheMultiStore)
	if !ok {
		return errors.New("genesis tx context multistore must implement CacheMultiStore")
	}
	if ba.stateManager == nil {
		return errors.New("baseapp state manager must not be nil")
	}
	if ctx.BlockGasMeter() == nil {
		ctx = ctx.WithBlockGasMeter(storetypes.NewInfiniteGasMeter())
	}

	return ba.stateManager.WithFinalizeState(state.NewState(ctx, ms), func() error {
		return ba.executeGenesisTxUnlocked(tx)
	})
}
