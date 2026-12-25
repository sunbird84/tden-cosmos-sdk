package state

import (
	"fmt"
	"sync"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	"go.opentelemetry.io/otel"
	otelattr "go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"cosmossdk.io/core/header"
	"cosmossdk.io/log/v2"

	"github.com/cosmos/cosmos-sdk/baseapp/config"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

var tracer = otel.Tracer("cosmos-sdk/baseapp")

type Manager struct {
	// volatile states:
	//
	// - checkState is set on InitChain and reset on Commit
	// - finalizeBlockState is set on InitChain and FinalizeBlock and set to nil
	// on Commit.
	//
	// - checkState: Used for CheckTx, which is set based on the previous block's
	// state. This state is never committed.
	//
	// - prepareProposalState: Used for PrepareProposal, which is set based on the
	// previous block's state. This state is never committed. In case of multiple
	// consensus rounds, the state is always reset to the previous block's state.
	//
	// - processProposalState: Used for ProcessProposal, which is set based on the
	// the previous block's state. This state is never committed. In case of
	// multiple rounds, the state is always reset to the previous block's state.
	//
	// - finalizeBlockState: Used for FinalizeBlock, which is set based on the
	// previous block's state. This state is committed.
	checkState           *State
	prepareProposalState *State
	processProposalState *State
	finalizeBlockState   *State
	stateMut             sync.RWMutex
	finalizeSwapMu       sync.Mutex

	gasConfig config.GasConfig
}

func NewManager(gasConfig config.GasConfig) *Manager {
	return &Manager{
		gasConfig: gasConfig,
	}
}

func (mgr *Manager) GetState(mode sdk.ExecMode) *State {
	mgr.stateMut.RLock()
	defer mgr.stateMut.RUnlock()

	switch mode {
	case sdk.ExecModeFinalize:
		return mgr.finalizeBlockState

	case sdk.ExecModePrepareProposal:
		return mgr.prepareProposalState

	case sdk.ExecModeProcessProposal:
		return mgr.processProposalState

	default:
		return mgr.checkState
	}
}

// SetState sets the BaseApp's state for the corresponding mode with a branched
// multi-store (i.e. a CacheMultiStore) and a new Context with the same
// multi-store branch, and provided header.
func (mgr *Manager) SetState(
	mode sdk.ExecMode,
	unbranchedStore storetypes.CommitMultiStore,
	h cmtproto.Header,
	logger log.Logger,
	streamingManager storetypes.StreamingManager,
) {
	ms := unbranchedStore.CacheMultiStore()
	headerInfo := header.Info{
		Height:  h.Height,
		Time:    h.Time,
		ChainID: h.ChainID,
		AppHash: h.AppHash,
	}
	baseState := NewState(
		sdk.NewContext(ms, h, false, logger).
			WithStreamingManager(streamingManager).
			WithHeaderInfo(headerInfo),
		ms,
	)

	mgr.stateMut.Lock()
	defer mgr.stateMut.Unlock()

	switch mode {
	case sdk.ExecModeCheck:
		baseState.SetContext(baseState.Context().WithIsCheckTx(true).WithMinGasPrices(mgr.gasConfig.MinGasPrices))
		mgr.checkState = baseState

	case sdk.ExecModePrepareProposal:
		mgr.prepareProposalState = baseState

	case sdk.ExecModeProcessProposal:
		mgr.processProposalState = baseState

	case sdk.ExecModeFinalize:
		// add tracing span instrumentation here when the context is initialized for the block
		baseState.ctx, baseState.span = baseState.ctx.StartSpan(tracer, "Block",
			trace.WithAttributes(
				otelattr.Int64("height", h.Height),
				otelattr.Int64("time_unix_nano", h.Time.UnixNano()),
			),
		)
		mgr.finalizeBlockState = baseState

	default:
		panic(fmt.Sprintf("invalid runTxMode for setState: %d", mode))
	}
}

func (mgr *Manager) ClearState(mode sdk.ExecMode) {
	mgr.stateMut.Lock()
	defer mgr.stateMut.Unlock()

	switch mode {
	case sdk.ExecModeCheck:
		mgr.checkState = nil

	case sdk.ExecModePrepareProposal:
		mgr.prepareProposalState = nil

	case sdk.ExecModeProcessProposal:
		mgr.processProposalState = nil

	case sdk.ExecModeFinalize:
		// © 2026 sunbird84
		// 仅在 finalizeBlockState 及其追踪 span 均非空时结束 span，避免清理 state.NewState 构造的状态时触发空指针异常。
		// Complete tracing span instrumentation only when finalizeBlockState and span are both non-nil,
		// preventing a nil-pointer panic when clearing states constructed via state.NewState.
		if mgr.finalizeBlockState != nil && mgr.finalizeBlockState.span != nil {
			mgr.finalizeBlockState.span.End()
		}
		mgr.finalizeBlockState = nil

	default:
		panic(fmt.Sprintf("invalid runTxMode for clearState: %d", mode))
	}
}

// © 2026 sunbird84
// SwapFinalizeState 线程安全地替换 finalizeBlockState 并返回先前状态。
// SwapFinalizeState atomically replaces finalizeBlockState and returns the previous state.
func (mgr *Manager) SwapFinalizeState(st *State) *State {
	mgr.stateMut.Lock()
	defer mgr.stateMut.Unlock()

	prev := mgr.finalizeBlockState
	mgr.finalizeBlockState = st
	return prev
}

// © 2026 sunbird84
// WithFinalizeState 在独立互斥锁 finalizeSwapMu 保护下临时替换 finalizeBlockState 执行回调并确保恢复原状态。
// WithFinalizeState serializes temporary finalizeBlockState overrides with finalizeSwapMu (separate from stateMut to prevent deadlocks) and always restores the previous state.
func (mgr *Manager) WithFinalizeState(st *State, fn func() error) error {
	mgr.finalizeSwapMu.Lock()
	defer mgr.finalizeSwapMu.Unlock()

	prev := mgr.SwapFinalizeState(st)
	defer mgr.SwapFinalizeState(prev)

	return fn()
}

// © 2026 sunbird84
// WithFinalizeLock 在 finalizeSwapMu 互斥锁保护下串行执行回调，确保普通路径与 WithFinalizeState 严格互斥。
// WithFinalizeLock serializes callback execution under finalizeSwapMu so non-overriding finalize operations remain mutually exclusive with WithFinalizeState.
func (mgr *Manager) WithFinalizeLock(fn func() error) error {
	mgr.finalizeSwapMu.Lock()
	defer mgr.finalizeSwapMu.Unlock()

	return fn()
}
