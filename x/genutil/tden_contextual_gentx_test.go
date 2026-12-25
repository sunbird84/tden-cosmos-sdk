// © 2026 sunbird84
package genutil_test

import (
	"context"
	"encoding/json"
	"testing"

	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/stretchr/testify/require"
	protov2 "google.golang.org/protobuf/proto"

	"github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/genutil"
	genutiltypes "github.com/cosmos/cosmos-sdk/x/genutil/types"
)

type recordingContextualTxHandler struct {
	contextualCalls int
	legacyCalls     int
}

func (r *recordingContextualTxHandler) ExecuteGenesisTx(_ []byte) error {
	r.legacyCalls++
	return nil
}

func (r *recordingContextualTxHandler) ExecuteGenesisTxWithContext(_ sdk.Context, _ []byte) error {
	r.contextualCalls++
	return nil
}

type noopStakingKeeper struct{}

func (noopStakingKeeper) ApplyAndReturnValidatorSetUpdates(_ context.Context) ([]abci.ValidatorUpdate, error) {
	return nil, nil
}

type passthroughTxConfig struct {
	client.TxEncodingConfig
}

type emptyTx struct{}

func (emptyTx) GetMsgs() []sdk.Msg                    { return nil }
func (emptyTx) GetMsgsV2() ([]protov2.Message, error) { return nil, nil }

func (passthroughTxConfig) TxJSONDecoder() sdk.TxDecoder {
	return func(_ []byte) (sdk.Tx, error) { return emptyTx{}, nil }
}

func (passthroughTxConfig) TxEncoder() sdk.TxEncoder {
	return func(_ sdk.Tx) ([]byte, error) { return []byte("tx"), nil }
}

func TestTDENDeliverGenTxsUsesContextualHandler(t *testing.T) {
	var _ genutiltypes.StakingKeeper = noopStakingKeeper{}
	h := &recordingContextualTxHandler{}
	_, err := genutil.DeliverGenTxs(
		sdk.Context{},
		[]json.RawMessage{json.RawMessage(`{}`)},
		noopStakingKeeper{},
		h,
		passthroughTxConfig{},
	)
	require.NoError(t, err)
	require.Equal(t, 1, h.contextualCalls, "DeliverGenTxs must invoke ExecuteGenesisTxWithContext when available")
	require.Equal(t, 0, h.legacyCalls, "DeliverGenTxs must not bypass ExecuteGenesisTxWithContext")
}
