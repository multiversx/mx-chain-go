package processing_test

import (
	"bytes"
	"errors"
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/factory"
	"github.com/multiversx/mx-chain-go/factory/processing"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	processFactory "github.com/multiversx/mx-chain-go/process/factory"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/components"
	factoryMock "github.com/multiversx/mx-chain-go/testscommon/factory"
	"github.com/multiversx/mx-chain-go/vm"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSimulationMetaVM_OwnerSaveDoesNotChangeLiveAccounts(t *testing.T) {
	coordinator := mock.NewMultiShardsCoordinatorMock(3)
	coordinator.CurrentShard = core.MetachainShardId
	args := components.GetProcessComponentsFactoryArgs(coordinator)
	liveAccounts := args.State.AccountsAdapter()
	contractAddress := bytes.Clone(vm.FirstDelegationSCAddress)
	contractAddress[28]++
	oldOwner := bytes.Repeat([]byte{1}, 32)
	newOwner := bytes.Repeat([]byte{2}, 32)
	account, err := liveAccounts.LoadAccount(contractAddress)
	require.NoError(t, err)
	userAccount := account.(state.UserAccountHandler)
	userAccount.SetOwnerAddress(oldOwner)
	userAccount.SetCode(vm.FirstDelegationSCAddress)
	require.NoError(t, userAccount.SaveKeyValue([]byte("owner"), newOwner))
	require.NoError(t, liveAccounts.SaveAccount(userAccount))
	root, err := liveAccounts.Commit()
	require.NoError(t, err)

	stateComponents := factoryMock.NewStateComponentsMockFromRealComponent(args.State)
	stateComponents.AccountsAPI = liveAccounts
	args.State = stateComponents
	pcf, err := processing.NewProcessComponentsFactory(args)
	require.NoError(t, err)
	_, vmFactory, err := pcf.CreateAPITransactionEvaluator(&testscommon.EpochStartTriggerStub{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, vmFactory.Close()) })
	container, err := vmFactory.Create()
	require.NoError(t, err)
	systemVM, err := container.Get(processFactory.SystemVirtualMachine)
	require.NoError(t, err)
	output, err := systemVM.RunSmartContractCall(&vmcommon.ContractCallInput{
		RecipientAddr: contractAddress,
		Function:      "synchronizeOwner",
		VMInput:       vmcommon.VMInput{CallerAddr: oldOwner, CallValue: big.NewInt(0), GasProvided: 100000000},
	})
	require.NoError(t, err)
	require.Equal(t, vmcommon.Ok, output.ReturnCode, output.ReturnMessage)
	simulatedAccount, err := vmFactory.BlockChainHookImpl().GetUserAccount(contractAddress)
	require.NoError(t, err)
	require.Equal(t, newOwner, simulatedAccount.GetOwnerAddress())
	account, err = liveAccounts.GetExistingAccount(contractAddress)
	require.NoError(t, err)
	require.Equal(t, oldOwner, account.(state.UserAccountHandler).GetOwnerAddress())
	require.Zero(t, liveAccounts.JournalLen())
	currentRoot, err := liveAccounts.RootHash()
	require.NoError(t, err)
	require.Equal(t, root, currentRoot)
}

func TestManagedProcessComponents_createAPITransactionEvaluator(t *testing.T) {
	t.Parallel()

	shardCoordinatorForShardID2 := mock.NewMultiShardsCoordinatorMock(3)
	shardCoordinatorForShardID2.CurrentShard = 2

	shardCoordinatorForMetachain := mock.NewMultiShardsCoordinatorMock(3)
	shardCoordinatorForMetachain.CurrentShard = core.MetachainShardId

	// no further t.Parallel as these tests are quite heavy (they open netMessengers and other components that start a lot of goroutines)
	t.Run("invalid VMOutputCacher config should error", func(t *testing.T) {
		processArgs := components.GetProcessComponentsFactoryArgs(shardCoordinatorForShardID2)
		processArgs.Config.VMOutputCacher.Type = "invalid"
		pcf, err := processing.NewProcessComponentsFactory(processArgs)
		require.Nil(t, err)

		apiTransactionEvaluator, vmContainerFactory, err := pcf.CreateAPITransactionEvaluator(&testscommon.EpochStartTriggerStub{})
		assert.NotNil(t, err)
		assert.True(t, check.IfNil(apiTransactionEvaluator))
		assert.True(t, check.IfNil(vmContainerFactory))
		assert.Contains(t, err.Error(), "not supported cache type")
	})
	t.Run("missing authorizer dependency", func(t *testing.T) {
		args := components.GetProcessComponentsFactoryArgs(shardCoordinatorForShardID2)
		args.CoreData = &simulationEpochCore{CoreComponentsHolder: args.CoreData}
		pcf, err := processing.NewProcessComponentsFactory(args)
		require.NoError(t, err)

		evaluator, vmFactory, err := pcf.CreateAPITransactionEvaluator(&testscommon.EpochStartTriggerStub{})
		require.ErrorIs(t, err, accountAuthentication.ErrInvalidDependencies)
		require.Nil(t, evaluator)
		require.Nil(t, vmFactory)
	})
	t.Run("should work for shard", func(t *testing.T) {
		processArgs := components.GetProcessComponentsFactoryArgs(shardCoordinatorForShardID2)
		pcf, err := processing.NewProcessComponentsFactory(processArgs)
		require.Nil(t, err)

		apiTransactionEvaluator, vmContainerFactory, err := pcf.CreateAPITransactionEvaluator(&testscommon.EpochStartTriggerStub{})
		assert.Nil(t, err)
		assert.False(t, check.IfNil(apiTransactionEvaluator))
		assert.False(t, check.IfNil(vmContainerFactory))
		require.NoError(t, vmContainerFactory.Close())
	})
	t.Run("should work for metachain", func(t *testing.T) {
		processArgs := components.GetProcessComponentsFactoryArgs(shardCoordinatorForMetachain)
		pcf, err := processing.NewProcessComponentsFactory(processArgs)
		require.Nil(t, err)

		apiTransactionEvaluator, vmContainerFactory, err := pcf.CreateAPITransactionEvaluator(&testscommon.EpochStartTriggerStub{})
		assert.Nil(t, err)
		assert.False(t, check.IfNil(apiTransactionEvaluator))
		assert.False(t, check.IfNil(vmContainerFactory))
		require.NoError(t, vmContainerFactory.Close())
	})
}

type simulationEpochCore struct {
	factory.CoreComponentsHolder
	epochs common.EnableEpochsHandler
}

func (c *simulationEpochCore) EnableEpochsHandler() common.EnableEpochsHandler { return c.epochs }

type simulationEpochFlags struct{ common.EnableEpochsHandler }

func (f *simulationEpochFlags) GetCurrentEpoch() uint32 { return 20 }
func (f *simulationEpochFlags) IsFlagEnabledInEpoch(flag core.EnableEpochFlag, epoch uint32) bool {
	if flag == common.AccountConfiguredKeyEnforceFlag {
		return epoch >= 20
	}
	return f.EnableEpochsHandler.IsFlagEnabledInEpoch(flag, epoch)
}

func TestAPISimulationAuthorizesAtExecutionEpoch(t *testing.T) {
	coordinator := mock.NewMultiShardsCoordinatorMock(3)
	args := components.GetProcessComponentsFactoryArgs(coordinator)
	flags := &simulationEpochFlags{EnableEpochsHandler: args.CoreData.EnableEpochsHandler()}
	args.CoreData = &simulationEpochCore{CoreComponentsHolder: args.CoreData, epochs: flags}
	address := bytes.Repeat([]byte{1}, 32)
	address[31] = 0
	live := args.State.AccountsAdapter()
	account, err := live.LoadAccount(address)
	require.NoError(t, err)
	require.NoError(t, account.(state.UserAccountHandler).AddToBalance(big.NewInt(1000000000000000000)))
	require.NoError(t, live.SaveAccount(account))
	_, err = live.Commit()
	require.NoError(t, err)
	stateComponents := factoryMock.NewStateComponentsMockFromRealComponent(args.State)
	stateComponents.AccountsAPI = live
	args.State = stateComponents
	pcf, err := processing.NewProcessComponentsFactory(args)
	require.NoError(t, err)
	evaluator, vmFactory, err := pcf.CreateAPITransactionEvaluator(&testscommon.EpochStartTriggerStub{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, vmFactory.Close()) })
	for _, epoch := range []uint32{19, 20, 19} {
		require.NoError(t, args.Data.Blockchain().SetCurrentBlockHeaderAndRootHash(&block.Header{Epoch: epoch}, nil))
		tx := &transaction.Transaction{Nonce: 1, Version: 1, Value: big.NewInt(0), SndAddr: address, RcvAddr: address, GasLimit: 50000, GasPrice: 1000000000}
		result, simulationErr := evaluator.SimulateTransactionExecution(tx)
		require.NoError(t, simulationErr)
		if epoch == 20 {
			require.Equal(t, errors.Join(process.ErrTransactionNotExecutable, accountAuthentication.ErrConfiguredKeyRequired).Error(), result.FailReason)
		} else {
			require.Equal(t, process.ErrHigherNonceInTransaction.Error(), result.FailReason)
		}
		require.Equal(t, uint32(20), flags.GetCurrentEpoch())
	}
}
