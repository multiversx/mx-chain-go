package economics

import (
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/statusHandler"
)

// WithAccountAuthenticationEpoch binds new-envelope fees without changing legacy context or subscriptions.
func (ed *economicsData) WithAccountAuthenticationEpoch(currentEpoch func() uint32) (process.FeeHandler, error) {
	if currentEpoch == nil {
		return nil, process.ErrNilAccountAuthenticationEpoch
	}
	return &economicsData{
		gasConfigHandler:           ed.gasConfigHandler,
		rewardsConfigHandler:       ed.rewardsConfigHandler,
		globalSettingsHandler:      ed.globalSettingsHandler,
		gasPriceModifier:           ed.gasPriceModifier,
		statusHandler:              statusHandler.NewNilStatusHandler(),
		enableEpochsHandler:        ed.enableEpochsHandler,
		txVersionHandler:           ed.txVersionHandler,
		accountAuthenticationEpoch: currentEpoch,
	}, nil
}

func (ed *economicsData) epochForTransaction(tx data.TransactionWithFeeHandler) uint32 {
	typed, ok := tx.(*transaction.Transaction)
	if ok && typed != nil && typed.Authentication != nil && ed.accountAuthenticationEpoch != nil {
		return ed.accountAuthenticationEpoch()
	}
	return ed.enableEpochsHandler.GetCurrentEpoch()
}
