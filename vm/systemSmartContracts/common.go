package systemSmartContracts

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math"
	"math/big"

	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/vm"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
)

const (
	// MaxFreeNodesForCorrectStatus represents the threshold up to which correctNodesStatus charges base gas
	MaxFreeNodesForCorrectStatus = 100

	// MaxFreeNodesForGetAllNodeStates represents the threshold up to which getAllNodeStates charges base gas
	MaxFreeNodesForGetAllNodeStates = 100

	// MaxTotalNodesPerDelegationContract represents the maximum number of nodes allowed in a delegation contract
	MaxTotalNodesPerDelegationContract = 2000

	// MaxFreeEpochsForRewards represents the threshold of elapsed epochs in computeRewards before charging extra gas per epoch
	MaxFreeEpochsForRewards = 100

	// MaxFreeSpecialRoles represents the threshold up to which ESDT special role queries charge base gas
	MaxFreeSpecialRoles = 100

	// MaxSpecialRolesAddressesPerToken represents the maximum number of addresses that can hold special roles for a token
	MaxSpecialRolesAddressesPerToken = 1000

	// MaxBLSKeysPerCall represents the maximum number of BLS keys that can be processed in a single call
	MaxBLSKeysPerCall = 100
)

// CheckIfNil verifies if contract call input is not nil
func CheckIfNil(args *vmcommon.ContractCallInput) error {
	if args == nil {
		return vm.ErrInputArgsIsNil
	}
	if args.CallValue == nil {
		return vm.ErrInputCallValueIsNil
	}
	if args.Function == "" {
		return vm.ErrInputFunctionIsNil
	}
	if args.CallerAddr == nil {
		return vm.ErrInputCallerAddrIsNil
	}
	if args.RecipientAddr == nil {
		return vm.ErrInputRecipientAddrIsNil
	}

	return nil
}

func verifyBLSPublicKeys(registrationData *ValidatorDataV2, arguments [][]byte) error {
	for _, argKey := range arguments {
		found := false
		for _, blsKey := range registrationData.BlsPubKeys {
			if bytes.Equal(argKey, blsKey) {
				found = true
				break
			}
		}

		if !found {
			return fmt.Errorf("%w, key %s not found", vm.ErrBLSPublicKeyMismatch, hex.EncodeToString(argKey))
		}
	}

	return nil
}

func isNumArgsCorrectToStake(args [][]byte) bool {
	if len(args) == 0 {
		return false
	}
	maxNodesBig := big.NewInt(0).SetBytes(args[0])
	if !maxNodesBig.IsUint64() {
		return false
	}
	maxNodesToRun := maxNodesBig.Uint64()
	if maxNodesToRun > (math.MaxUint64-3)/2 {
		return false
	}
	areEnoughArgs := uint64(len(args)) >= 2*maxNodesToRun+1       // NumNodes + LIST(BLS_KEY+SignedMessage)
	areNotTooManyArgs := uint64(len(args)) <= 2*maxNodesToRun+1+2 // +2 are the optionals - reward address, maxStakePerNode
	return areEnoughArgs && areNotTooManyArgs
}

func hasActiveGovernanceVote(
	eei vm.SystemEI,
	marshalizer marshal.Marshalizer,
	governanceSCAddress []byte,
	address []byte,
) (bool, error) {
	if len(governanceSCAddress) == 0 {
		return false, nil
	}

	marshaledData := eei.GetStorageFromAddress(governanceSCAddress, address)
	if len(marshaledData) == 0 {
		return false, nil
	}

	onGoingListV2 := &OngoingVotedListV2{}
	err := marshalizer.Unmarshal(onGoingListV2, marshaledData)
	if err != nil {
		return false, err
	}

	checkedNonces := make(map[uint64]struct{}, len(onGoingListV2.Direct)+len(onGoingListV2.DelegatedWithAddress))
	currentEpoch := uint64(eei.BlockChainHook().CurrentEpoch())

	checkNonce := func(nonce uint64) (bool, error) {
		if _, checked := checkedNonces[nonce]; checked {
			return false, nil
		}
		checkedNonces[nonce] = struct{}{}

		return isProposalActive(eei, marshalizer, governanceSCAddress, nonce, currentEpoch)
	}

	for i := len(onGoingListV2.Direct) - 1; i >= 0; i-- {
		isActive, errIsActive := checkNonce(onGoingListV2.Direct[i])
		if errIsActive != nil || isActive {
			return isActive, errIsActive
		}
	}

	for i := len(onGoingListV2.DelegatedWithAddress) - 1; i >= 0; i-- {
		delegated := onGoingListV2.DelegatedWithAddress[i]
		if delegated == nil {
			continue
		}
		isActive, errIsActive := checkNonce(delegated.Nonce)
		if errIsActive != nil || isActive {
			return isActive, errIsActive
		}
	}

	return false, nil
}

func useExtraGasForCount(
	eei vm.SystemEI,
	enableEpochsHandler common.EnableEpochsHandler,
	count uint64,
	freeLimit uint64,
	gasPerExtraUnit uint64,
) error {
	if !enableEpochsHandler.IsFlagEnabled(common.FixSystemSCsResourceLimitsFlag) || count <= freeLimit {
		return nil
	}

	extra := count - freeLimit
	return eei.UseGas(extra * gasPerExtraUnit)
}

func isProposalActive(
	eei vm.SystemEI,
	marshalizer marshal.Marshalizer,
	governanceSCAddress []byte,
	nonce uint64,
	currentEpoch uint64,
) (bool, error) {
	nonceKey := append([]byte(noncePrefix), big.NewInt(0).SetUint64(nonce).Bytes()...)
	commitHash := eei.GetStorageFromAddress(governanceSCAddress, nonceKey)
	if len(commitHash) == 0 {
		return false, nil
	}

	propKey := append([]byte(proposalPrefix), commitHash...)
	propData := eei.GetStorageFromAddress(governanceSCAddress, propKey)
	if len(propData) == 0 {
		return false, nil
	}

	proposal := &GeneralProposal{}
	err := marshalizer.Unmarshal(proposal, propData)
	if err != nil {
		return false, err
	}

	return !proposal.Closed && currentEpoch <= proposal.EndVoteEpoch, nil
}
