// © 2026 sunbird84
package baseapp_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	abci "github.com/cometbft/cometbft/abci/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/stretchr/testify/require"
	protov2 "google.golang.org/protobuf/proto"

	"github.com/cosmos/cosmos-sdk/baseapp"
	baseappconfig "github.com/cosmos/cosmos-sdk/baseapp/config"
	"github.com/cosmos/cosmos-sdk/baseapp/state"
	baseapptestutil "github.com/cosmos/cosmos-sdk/baseapp/testutil"
	sdkcrypto "github.com/cosmos/cosmos-sdk/crypto"
	"github.com/cosmos/cosmos-sdk/store/v2/cachekv"
	"github.com/cosmos/cosmos-sdk/store/v2/dbadapter"
	"github.com/cosmos/cosmos-sdk/store/v2/prefix"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	authante "github.com/cosmos/cosmos-sdk/x/auth/ante"
)

type contextualGenesisRunner interface {
	ExecuteGenesisTxWithContext(sdk.Context, []byte) error
}

type timeoutHeightTestTx struct {
	height    uint64
	timestamp time.Time
}

func (timeoutHeightTestTx) GetMsgs() []sdk.Msg                        { return nil }
func (timeoutHeightTestTx) GetMsgsV2() ([]protov2.Message, error)     { return nil, nil }
func (t timeoutHeightTestTx) GetTimeoutHeight() uint64                { return t.height }
func (t timeoutHeightTestTx) GetTimeoutTimeStamp() time.Time          { return t.timestamp }

func TestTDENExecuteGenesisTxWithContextIsolation(t *testing.T) {
	suite := NewBaseAppSuite(t, func(bapp *baseapp.BaseApp) {
		bapp.SetInitChainer(func(_ sdk.Context, _ *abci.RequestInitChain) (*abci.ResponseInitChain, error) {
			return &abci.ResponseInitChain{}, nil
		})
	})
	deliverKey := []byte("tden-gentx-isolation")
	baseapptestutil.RegisterCounterServer(suite.baseApp.MsgServiceRouter(), CounterServerImpl{t, capKey1, deliverKey})

	_, err := suite.baseApp.InitChain(&abci.RequestInitChain{
		ConsensusParams: &cmtproto.ConsensusParams{},
	})
	require.NoError(t, err)

	runner, ok := any(suite.baseApp).(contextualGenesisRunner)
	require.True(t, ok, "*BaseApp must implement ExecuteGenesisTxWithContext(sdk.Context, []byte) error")

	tx := newTxCounter(t, suite.txConfig, 0, 0)
	txBz, err := suite.txConfig.TxEncoder()(tx)
	require.NoError(t, err)

	parentCtx := suite.baseApp.NewContext(false)
	require.Nil(t, parentCtx.KVStore(capKey1).Get(deliverKey))

	// Child cache branch that is discarded MUST NOT pollute parent state.
	discardCtx, _ := parentCtx.CacheContext()
	require.NoError(t, runner.ExecuteGenesisTxWithContext(discardCtx, txBz))
	require.NotNil(t, discardCtx.KVStore(capKey1).Get(deliverKey), "genesis tx must write inside child cache")
	require.Nil(t, parentCtx.KVStore(capKey1).Get(deliverKey), "discarded child cache must not pollute parent")

	// Child cache branch that is committed MUST persist into parent state.
	commitCtx, writeCache := parentCtx.CacheContext()
	require.NoError(t, runner.ExecuteGenesisTxWithContext(commitCtx, txBz))
	require.NotNil(t, commitCtx.KVStore(capKey1).Get(deliverKey))
	writeCache()
	afterCommit1 := append([]byte(nil), parentCtx.KVStore(capKey1).Get(deliverKey)...)
	require.NotEmpty(t, afterCommit1, "committed child cache must propagate to parent")

	// Error return and concurrent overlapping calls MUST restore BaseApp's original finalizeBlockState.
	require.Error(t, runner.ExecuteGenesisTxWithContext(discardCtx, []byte("invalid-tx-bytes")))

	tx2 := newTxCounter(t, suite.txConfig, 1, 1)
	tx2Bz, err := suite.txConfig.TxEncoder()(tx2)
	require.NoError(t, err)

	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			childCtx, _ := parentCtx.CacheContext()
			errs[n] = runner.ExecuteGenesisTxWithContext(childCtx, tx2Bz)
		}(i)
	}
	wg.Wait()
	for i, e := range errs {
		require.NoError(t, e, "concurrent ExecuteGenesisTxWithContext goroutine %d failed", i)
	}
	require.Equal(t, afterCommit1, parentCtx.KVStore(capKey1).Get(deliverKey), "discarded concurrent child caches must not mutate parent state")

	// Subsequent ExecuteGenesisTx (without context override) MUST write to BaseApp's own finalize state, advancing counter 1 -> 2.
	require.NoError(t, suite.baseApp.ExecuteGenesisTx(tx2Bz))
	afterDirect2 := suite.baseApp.NewContext(false).KVStore(capKey1).Get(deliverKey)
	require.NotEmpty(t, afterDirect2)
	require.NotEqual(t, afterCommit1, afterDirect2, "finalizeBlockState must be restored to parent after concurrent ExecuteGenesisTxWithContext calls")
}

func TestTDENConcurrentMixedGenesisTxAndClearStateSafety(t *testing.T) {
	suite := NewBaseAppSuite(t, func(bapp *baseapp.BaseApp) {
		bapp.SetInitChainer(func(_ sdk.Context, _ *abci.RequestInitChain) (*abci.ResponseInitChain, error) {
			return &abci.ResponseInitChain{}, nil
		})
	})

	var inFlight int32
	var maxInFlight int32
	baseapptestutil.RegisterCounterServer(suite.baseApp.MsgServiceRouter(), mockCounterServer{
		incrementCounterFn: func(ctx context.Context, msg *baseapptestutil.MsgCounter) (*baseapptestutil.MsgCreateCounterResponse, error) {
			cur := atomic.AddInt32(&inFlight, 1)
			for {
				prev := atomic.LoadInt32(&maxInFlight)
				if cur <= prev || atomic.CompareAndSwapInt32(&maxInFlight, prev, cur) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			sdkCtx := sdk.UnwrapSDKContext(ctx)
			sdkCtx.KVStore(capKey1).Set([]byte(fmt.Sprintf("mixed-%d", msg.Counter)), []byte("ok"))
			atomic.AddInt32(&inFlight, -1)
			return &baseapptestutil.MsgCreateCounterResponse{}, nil
		},
	})

	_, err := suite.baseApp.InitChain(&abci.RequestInitChain{
		ConsensusParams: &cmtproto.ConsensusParams{},
	})
	require.NoError(t, err)

	runner, ok := any(suite.baseApp).(contextualGenesisRunner)
	require.True(t, ok)

	parentCtx := suite.baseApp.NewContext(false)

	const workers = 4
	mainTxs := make([][]byte, workers)
	discardTxs := make([][]byte, workers)
	for i := 0; i < workers; i++ {
		bzMain, err := suite.txConfig.TxEncoder()(newTxCounter(t, suite.txConfig, int64(100+i), int64(100+i)))
		require.NoError(t, err)
		mainTxs[i] = bzMain

		bzDiscard, err := suite.txConfig.TxEncoder()(newTxCounter(t, suite.txConfig, int64(200+i), int64(200+i)))
		require.NoError(t, err)
		discardTxs[i] = bzDiscard
	}

	var wg sync.WaitGroup
	errs := make([]error, workers*2)
	for i := 0; i < workers; i++ {
		wg.Add(2)
		go func(idx int) {
			defer wg.Done()
			childCtx, _ := parentCtx.CacheContext()
			errs[idx*2] = runner.ExecuteGenesisTxWithContext(childCtx, discardTxs[idx])
		}(i)
		go func(idx int) {
			defer wg.Done()
			errs[idx*2+1] = suite.baseApp.ExecuteGenesisTx(mainTxs[idx])
		}(i)
	}
	wg.Wait()

	for i, runErr := range errs {
		require.NoError(t, runErr, "mixed concurrent worker %d failed", i)
	}
	require.Equal(t, int32(1), atomic.LoadInt32(&maxInFlight), "ExecuteGenesisTx and ExecuteGenesisTxWithContext must be mutually serialized")

	for i := 0; i < workers; i++ {
		require.Equal(t, []byte("ok"), parentCtx.KVStore(capKey1).Get([]byte(fmt.Sprintf("mixed-%d", 100+i))),
			"ExecuteGenesisTx write %d must land in parent state and never be hijacked by discardCtx", i)
		require.Nil(t, parentCtx.KVStore(capKey1).Get([]byte(fmt.Sprintf("mixed-%d", 200+i))),
			"discarded ExecuteGenesisTxWithContext write %d must not pollute parent state", i)
	}

	// Clearing a finalize state created via state.NewState (nil span) must never panic.
	mgr := state.NewManager(baseappconfig.GasConfig{})
	mgr.SwapFinalizeState(state.NewState(parentCtx, nil))
	require.NotPanics(t, func() {
		mgr.ClearState(sdk.ExecModeFinalize)
	}, "ClearState(ExecModeFinalize) must guard nil tracing span")
	require.Nil(t, mgr.GetState(sdk.ExecModeFinalize))
}

type rootFaultStoreV1 struct {
	storetypes.KVStore
	err error
}

type rootFaultIterV1 struct {
	storetypes.Iterator
	err error
}

func (it rootFaultIterV1) Error() error { return it.err }
func (s rootFaultStoreV1) Iterator(start, end []byte) storetypes.Iterator {
	return rootFaultIterV1{Iterator: s.KVStore.Iterator(start, end), err: s.err}
}
func (s rootFaultStoreV1) ReverseIterator(start, end []byte) storetypes.Iterator {
	return rootFaultIterV1{Iterator: s.KVStore.ReverseIterator(start, end), err: s.err}
}

func TestTDENRootModuleUsesPatchedStoreV2(t *testing.T) {
	db := dbm.NewMemDB()
	defer db.Close()
	base := dbadapter.Store{DB: db}
	base.Set([]byte("sources/a"), []byte("v1"))

	// Healthy exhaustion must return Error() == nil.
	healthy := cachekv.NewStore(prefix.NewStore(base, []byte("sources/")))
	it := healthy.Iterator(nil, nil)
	cnt := 0
	for ; it.Valid(); it.Next() {
		cnt++
	}
	require.Equal(t, 1, cnt)
	require.NoError(t, it.Error(), "root module store/v2 must return nil Error() on healthy exhaustion")
	require.NoError(t, it.Close())

	// Faulty parent must preserve sentinel I/O error.
	sentinel := errors.New("root-store-v2-parent-io-fault")
	faulty := cachekv.NewStore(prefix.NewStore(rootFaultStoreV1{KVStore: base, err: sentinel}, []byte("sources/")))
	fit := faulty.Iterator(nil, nil)
	for ; fit.Valid(); fit.Next() {
	}
	require.ErrorIs(t, fit.Error(), sentinel, "root module store/v2 must preserve underlying parent I/O error")
	require.NoError(t, fit.Close())
}

func TestTDENTimeoutHeightCheckTxRejectsEqualHeightAndTime(t *testing.T) {
	suite := NewBaseAppSuite(t)
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	header := cmtproto.Header{Height: 42, Time: now}
	ctx := suite.baseApp.NewContextLegacy(true, header).WithIsInitialBlock(false)

	dec := authante.NewTxTimeoutHeightDecorator()
	noop := func(ctx sdk.Context, tx sdk.Tx, simulate bool) (sdk.Context, error) { return ctx, nil }

	_, err := dec.AnteHandle(ctx, timeoutHeightTestTx{height: 42}, false, noop)
	require.ErrorIs(t, err, sdkerrors.ErrTxTimeoutHeight, "CheckTx must reject timeout_height == blockHeight (GHSA-m5cv-cwvp-25hg)")

	_, err = dec.AnteHandle(ctx, timeoutHeightTestTx{timestamp: now}, false, noop)
	require.ErrorIs(t, err, sdkerrors.ErrTxTimeout, "CheckTx must reject timeout_timestamp == blockTime (GHSA-m5cv-cwvp-25hg)")

	_, err = dec.AnteHandle(ctx, timeoutHeightTestTx{height: 43, timestamp: now.Add(time.Second)}, false, noop)
	require.NoError(t, err, "future timeout_height and timeout_timestamp must pass CheckTx")
}

func TestTDENArmorAndForkPolicies(t *testing.T) {
	armored := sdkcrypto.EncodeArmor("TENDERMINT KEY INFO", map[string]string{"version": "0.0.0"}, []byte("tden-v0552"))
	bType, headers, payload, err := sdkcrypto.DecodeArmor(armored)
	require.NoError(t, err)
	require.Equal(t, "TENDERMINT KEY INFO", bType)
	require.Equal(t, "0.0.0", headers["version"])
	require.Equal(t, []byte("tden-v0552"), payload)

	_, _, _, err = sdkcrypto.DecodeArmor("not valid armor")
	require.Error(t, err)

	// Tampered CRC-24 checksum must be rejected.
	lines := strings.Split(armored, "\n")
	tamperedCRC := false
	for idx, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "=") {
			if strings.TrimSpace(line) == "=AAAA" {
				lines[idx] = "=BBBB"
			} else {
				lines[idx] = "=AAAA"
			}
			tamperedCRC = true
			break
		}
	}
	require.True(t, tamperedCRC, "encoded armor must include a CRC-24 line")
	_, _, _, err = sdkcrypto.DecodeArmor(strings.Join(lines, "\n"))
	require.Error(t, err, "tampered CRC-24 checksum must be rejected")

	// Empty payload with valid RFC 4880 CRC-24 must round-trip cleanly.
	emptyArmored := sdkcrypto.EncodeArmor("TENDERMINT KEY INFO", map[string]string{"version": "0.0.0"}, []byte{})
	ebType, eHeaders, ePayload, err := sdkcrypto.DecodeArmor(emptyArmored)
	require.NoError(t, err, "valid empty-payload armor with CRC-24 must decode cleanly")
	require.Equal(t, "TENDERMINT KEY INFO", ebType)
	require.Equal(t, "0.0.0", eHeaders["version"])
	require.Empty(t, ePayload)

	goModBytes, err := os.ReadFile(filepath.Join("..", "go.mod"))
	require.NoError(t, err)
	goMod := string(goModBytes)
	require.NotContains(t, goMod, "golang.org/x/crypto/openpgp", "deprecated golang.org/x/crypto/openpgp must be replaced by ProtonMail/go-crypto")
	require.Contains(t, goMod, "github.com/ProtonMail/go-crypto", "ProtonMail/go-crypto must be used for armor")
	require.Contains(t, goMod, "github.com/cometbft/cometbft v0.40.1", "root go.mod must pin CometBFT v0.40.1")

	storeModBytes, err := os.ReadFile(filepath.Join("..", "store", "go.mod"))
	require.NoError(t, err)
	require.Contains(t, string(storeModBytes), "github.com/cometbft/cometbft v0.40.1", "store/go.mod must pin CometBFT v0.40.1")

	for _, name := range []string{"README.md", "README.zh.md"} {
		b, err := os.ReadFile(filepath.Join("..", name))
		require.NoError(t, err)
		txt := string(b)
		require.Contains(t, txt, "v0.55.2", "%s must document Cosmos SDK v0.55.2", name)
		require.Contains(t, txt, "v0.40.1", "%s must document CometBFT v0.40.1", name)
		require.Contains(t, txt, "WithFinalizeState", "%s must document WithFinalizeState", name)
		require.Contains(t, txt, "WithFinalizeLock", "%s must document WithFinalizeLock", name)
		require.Contains(t, txt, "sunbird84", "%s must carry sunbird84 attribution", name)
		require.False(t, strings.Contains(txt, "v0.50.15"), "%s must not retain stale v0.50.15 fork description", name)
	}
}
