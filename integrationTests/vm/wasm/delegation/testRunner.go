package delegation

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"os"
	"sync"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/integrationTests"
	"github.com/multiversx/mx-chain-go/integrationTests/vm"
	"github.com/multiversx/mx-chain-go/integrationTests/vm/wasm"
	"github.com/multiversx/mx-chain-go/node/external"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/storage/factory"
	"github.com/multiversx/mx-chain-go/storage/storageunit"
	systemVm "github.com/multiversx/mx-chain-go/vm"
	logger "github.com/multiversx/mx-chain-logger-go"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
)

var log = logger.GetOrCreate("integrationtests/vm/wasm/delegation")

// RunDelegationStressTest will call the stake function and measure the time duration for each call
func RunDelegationStressTest(
	delegationFilename string,
	numRuns uint32,
	numBatches uint32,
	numTxPerBatch uint32,
	numQueriesPerBatch uint32,
	gasSchedule map[string]map[string]uint64,
) ([]time.Duration, error) {

	cacheConfig := storageunit.CacheConfig{
		Name:        "trie",
		Type:        "SizeLRU",
		SizeInBytes: 314572800, // 300MB
		Capacity:    500000,
	}
	trieCache, err := storageunit.NewCache(cacheConfig)
	if err != nil {
		return nil, err
	}

	dbConfig := config.DBConfig{
		FilePath:          "trie",
		Type:              "LvlDBSerial",
		BatchDelaySeconds: 2,
		MaxBatchSize:      45000,
		MaxOpenFiles:      10,
	}
	persisterFactory, err := factory.NewPersisterFactory(dbConfig)
	if err != nil {
		return nil, err
	}

	tempDir, err := os.MkdirTemp("", "integrationTest")
	if err != nil {
		return nil, err
	}

	triePersister, err := persisterFactory.Create(tempDir)
	if err != nil {
		return nil, err
	}

	trieStorage, err := storageunit.NewStorageUnit(trieCache, triePersister)
	if err != nil {
		return nil, err
	}

	defer func() {
		err = trieStorage.DestroyUnit()
		log.LogIfError(err)
	}()

	node := integrationTests.NewTestProcessorNode(integrationTests.ArgTestProcessorNode{
		MaxShards:            1,
		NodeShardId:          0,
		TxSignPrivKeyShardId: 0,
		TrieStore:            trieStorage,
		GasScheduleMap:       gasSchedule,
	})

	defer node.Close()
	if check.IfNil(node.SCQueryService) {
		return nil, external.ErrNilSCQueryService
	}
	defer func() {
		_ = node.SCQueryService.Close()
	}()

	totalSupply, _ := big.NewInt(0).SetString("20000000000000000000000000", 10) // 20MIL eGLD
	nodeInitialBalance := big.NewInt(0).Set(totalSupply)
	nodeInitialBalance.Div(nodeInitialBalance, big.NewInt(2))
	node.EconomicsData.SetMaxGasLimitPerBlock(1500000000, 0)
	node.EconomicsData.SetMinGasLimit(50000, 0)
	node.EconomicsData.SetMinGasPrice(1000000000)
	node.EconomicsData.SetTotalSupply(totalSupply)
	integrationTests.MintAllNodes([]*integrationTests.TestProcessorNode{node}, nodeInitialBalance)

	numAccounts := 100000
	accountsInitialBalance, _ := big.NewInt(0).SetString("1000000000000000000000", 10) // 1000eGLD
	addresses, err := generateAndMintAccounts(node, accountsInitialBalance, numAccounts)
	if err != nil {
		return nil, err
	}

	delegationAddr, err := node.BlockchainHook.NewAddress(node.OwnAccount.Address, node.OwnAccount.Nonce, []byte{5, 0})
	if err != nil {
		return nil, err
	}
	encodedDelegationAddr, err := integrationTests.TestAddressPubkeyConverter.Encode(delegationAddr)
	if err != nil {
		return nil, err
	}

	log.Debug("delegation contract", "address", encodedDelegationAddr)

	err = deployDelegationSC(node, delegationFilename)
	if err != nil {
		return nil, err
	}

	withQueries := numQueriesPerBatch > 0
	err = commitDelegationState(node, withQueries)
	if err != nil {
		return nil, err
	}

	stopRequest := make(chan struct{})
	var wg sync.WaitGroup
	var queryErr error
	if withQueries {
		wg.Go(func() {
			queryErr = runDelegationQueries(node.SCQueryService, delegationAddr, addresses, numBatches, numQueriesPerBatch, stopRequest)
		})
	}

	benchmarks, stakeErr := runStakeBatches(node, delegationAddr, addresses, numRuns, numBatches, numTxPerBatch, withQueries)
	close(stopRequest)
	wg.Wait()

	return benchmarks, errors.Join(stakeErr, queryErr)
}

func commitDelegationState(node *integrationTests.TestProcessorNode, withQueries bool) error {
	rootHash, err := node.AccntState.Commit()
	if err != nil || !withQueries {
		return err
	}

	// The simulation commits batches without producing blocks, so use a copy of the genesis header.
	header := node.BlockChain.GetGenesisHeader()
	if check.IfNil(header) {
		return process.ErrNilBlockHeader
	}

	err = header.SetRootHash(rootHash)
	if err != nil {
		return err
	}

	return node.BlockChain.SetCurrentBlockHeaderAndRootHash(header, rootHash)
}

func runDelegationQueries(
	service external.SCQueryService,
	delegationAddr []byte,
	addresses [][]byte,
	numBatches, numQueriesPerBatch uint32,
	stopRequest <-chan struct{},
) error {
	query := &process.SCQuery{
		ScAddress:  delegationAddr,
		CallerAddr: delegationAddr,
		CallValue:  big.NewInt(0),
	}

	for batch := range numBatches {
		query.Arguments = [][]byte{addresses[batch]}
		for range numQueriesPerBatch {
			for _, function := range []string{"getClaimableRewards", "getUserStakeByType"} {
				query.FuncName = function
				err := executeDelegationQuery(service, query)
				if err != nil {
					return fmt.Errorf("%s: %w", function, err)
				}
			}
		}

		select {
		case <-time.After(time.Second):
		case <-stopRequest:
			return nil
		}
	}

	return nil
}

func executeDelegationQuery(service external.SCQueryService, query *process.SCQuery) error {
	output, _, err := service.ExecuteQuery(query)
	if err != nil {
		return err
	}
	if output == nil {
		return process.ErrNilVMOutput
	}
	if output.ReturnCode != vmcommon.Ok {
		return fmt.Errorf("VM returned %s: %s", output.ReturnCode, output.ReturnMessage)
	}

	return nil
}

func runStakeBatches(
	node *integrationTests.TestProcessorNode,
	delegationAddr []byte,
	addresses [][]byte,
	numRuns, numBatches, numTxPerBatch uint32,
	withQueries bool,
) ([]time.Duration, error) {
	benchmarks := make([]time.Duration, 0)
	for round := range numRuns {
		log.Info("starting staking round", "round", round)
		for i := range numBatches {
			batch := addresses[i*numTxPerBatch : (i+1)*numTxPerBatch]

			startTime := time.Now()
			err := doStake(node, batch, delegationAddr)
			benchmarks = append(benchmarks, time.Since(startTime))
			if err != nil {
				return benchmarks, fmt.Errorf("stake: %w", err)
			}

			err = commitDelegationState(node, withQueries)
			if err != nil {
				return benchmarks, fmt.Errorf("commit: %w", err)
			}
		}
	}

	return benchmarks, nil
}

func deployDelegationSC(node *integrationTests.TestProcessorNode, delegationFilename string) error {
	serviceFeePer10000 := 3000
	blocksBeforeUnBond := 60
	value := big.NewInt(10)

	contractBytes, err := os.ReadFile(delegationFilename)
	if err != nil {
		return err
	}

	tx := vm.CreateDeployTx(
		node.OwnAccount.Address,
		node.OwnAccount.Nonce,
		big.NewInt(0),
		node.EconomicsData.MinGasPrice(),
		node.EconomicsData.GetMinGasLimit(0)+uint64(100000000),
		wasm.CreateDeployTxData(hex.EncodeToString(contractBytes))+
			"@"+hex.EncodeToString(systemVm.ValidatorSCAddress)+"@"+core.ConvertToEvenHex(serviceFeePer10000)+
			"@"+core.ConvertToEvenHex(serviceFeePer10000)+"@"+core.ConvertToEvenHex(blocksBeforeUnBond)+
			"@"+hex.EncodeToString(value.Bytes())+"@"+hex.EncodeToString(node.EconomicsData.GenesisTotalSupply().Bytes()),
	)

	retCode, err := node.TxProcessor.ProcessTransaction(tx)
	if err != nil {
		return err
	}
	if retCode != vmcommon.Ok {
		return fmt.Errorf("return code on deploy is not Ok, but %s", retCode.String())
	}

	return nil
}

func generateAndMintAccounts(node *integrationTests.TestProcessorNode, initialBalance *big.Int, numAccounts int) ([][]byte, error) {
	addresses := make([][]byte, 0, numAccounts)

	for i := 0; i < numAccounts; i++ {
		addr := make([]byte, integrationTests.TestAddressPubkeyConverter.Len())
		_, _ = rand.Read(addr)

		account, err := node.AccntState.LoadAccount(addr)
		if err != nil {
			return nil, err
		}

		userAccount := account.(state.UserAccountHandler)
		err = userAccount.AddToBalance(initialBalance)
		if err != nil {
			return nil, err
		}

		err = node.AccntState.SaveAccount(userAccount)
		if err != nil {
			return nil, err
		}

		addresses = append(addresses, addr)
	}

	return addresses, nil
}

func doStake(node *integrationTests.TestProcessorNode, addresses [][]byte, scAddress []byte) error {
	stakeVal, _ := big.NewInt(0).SetString("10000000000000000000", 10) // 10eGLD

	for _, addr := range addresses {
		err := doStakeOneAddress(node, addr, stakeVal, scAddress)
		if err != nil {
			return err
		}
	}

	return nil
}

func doStakeOneAddress(node *integrationTests.TestProcessorNode, address []byte, stakeVal *big.Int, scAddress []byte) error {
	accnt, err := node.AccntState.GetExistingAccount(address)
	if err != nil {
		return err
	}

	tx := vm.CreateTx(
		address,
		scAddress,
		accnt.GetNonce(),
		stakeVal,
		node.EconomicsData.MinGasPrice(),
		node.EconomicsData.MinGasLimit()+100000000,
		"stake",
	)

	retCode, err := node.TxProcessor.ProcessTransaction(tx)
	if err != nil {
		return err
	}
	if retCode != vmcommon.Ok {
		return fmt.Errorf("return code on stake execution is not Ok, but %s", retCode.String())
	}

	return nil
}
