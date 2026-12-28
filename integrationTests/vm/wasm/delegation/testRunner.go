package delegation

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"os"
	"sync/atomic"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/holders"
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

const numAccounts = 100000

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

	if uint64(numBatches)*uint64(numTxPerBatch) > numAccounts || (numQueriesPerBatch > 0 && numBatches > numAccounts) {
		return nil, fmt.Errorf("delegation batches exceed the %d available accounts", numAccounts)
	}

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
		log.LogIfError(trieStorage.DestroyUnit())
	}()

	node := integrationTests.NewTestProcessorNode(integrationTests.ArgTestProcessorNode{
		MaxShards:              1,
		NodeShardId:            0,
		TxSignPrivKeyShardId:   0,
		TrieStore:              trieStorage,
		GasScheduleMap:         gasSchedule,
		SkipFullSCQueryService: numQueriesPerBatch == 0,
	})
	defer node.Close()
	if numQueriesPerBatch > 0 {
		if check.IfNil(node.SCQueryService) {
			return nil, external.ErrNilSCQueryService
		}
		defer func() { log.LogIfError(node.SCQueryService.Close()) }()
	}

	totalSupply, _ := big.NewInt(0).SetString("20000000000000000000000000", 10) // 20MIL eGLD
	nodeInitialBalance := big.NewInt(0).Set(totalSupply)
	nodeInitialBalance.Div(nodeInitialBalance, big.NewInt(2))
	node.EconomicsData.SetMaxGasLimitPerBlock(1500000000, 0)
	node.EconomicsData.SetMinGasLimit(50000, 0)
	node.EconomicsData.SetMinGasPrice(1000000000)
	node.EconomicsData.SetTotalSupply(totalSupply)
	integrationTests.MintAllNodes([]*integrationTests.TestProcessorNode{node}, nodeInitialBalance)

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

	rootHash, err := node.AccntState.Commit()
	if err != nil {
		return nil, err
	}
	if numQueriesPerBatch == 0 {
		return runStakingBatches(node, addresses, delegationAddr, numRuns, numBatches, numTxPerBatch, nil)
	}

	var latest atomic.Pointer[block.Header]
	latest.Store(&block.Header{RootHash: bytes.Clone(rootHash)})
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- runDelegationQueries(node, &latest, addresses[:numBatches], delegationAddr, numQueriesPerBatch, stop)
	}()

	benchmarks, err := runStakingBatches(node, addresses, delegationAddr, numRuns, numBatches, numTxPerBatch, &latest)
	close(stop)
	return benchmarks, errors.Join(err, <-done)
}

func runStakingBatches(
	node *integrationTests.TestProcessorNode,
	addresses [][]byte,
	delegationAddr []byte,
	numRuns, numBatches, numTxPerBatch uint32,
	latest *atomic.Pointer[block.Header],
) ([]time.Duration, error) {
	benchmarks := make([]time.Duration, 0)
	for j := uint32(0); j < numRuns; j++ {
		log.Info("starting staking round", "round", j)
		for i := uint32(0); i < numBatches; i++ {
			batch := addresses[i*numTxPerBatch : (i+1)*numTxPerBatch]

			startTime := time.Now()
			err := doStake(node, batch, delegationAddr)
			if err != nil {
				return benchmarks, err
			}
			benchmarks = append(benchmarks, time.Since(startTime))

			rootHash, err := node.AccntState.Commit()
			if err != nil {
				return benchmarks, err
			}
			if latest != nil {
				latest.Store(&block.Header{RootHash: bytes.Clone(rootHash)})
			}
		}
	}

	return benchmarks, nil
}

func runDelegationQueries(
	node *integrationTests.TestProcessorNode,
	latest *atomic.Pointer[block.Header],
	addresses [][]byte,
	delegationAddr []byte,
	numQueriesPerBatch uint32,
	stop <-chan struct{},
) error {
	var current *block.Header
	var expected common.BlockInfo
	for batch, address := range addresses {
		if batch > 0 {
			select {
			case <-time.After(time.Second):
			case <-stop:
				return nil
			}
		}
		query := &process.SCQuery{
			ScAddress:  delegationAddr,
			CallerAddr: delegationAddr,
			CallValue:  big.NewInt(0),
			Arguments:  [][]byte{address},
		}
		for i := uint32(0); i < numQueriesPerBatch; i++ {
			// Only the query worker updates the chain so both calls see the same committed root.
			header := latest.Load()
			if current != header {
				if err := node.BlockChain.SetCurrentBlockHeaderAndRootHash(header, header.RootHash); err != nil {
					return err
				}
				hash, err := core.CalculateHash(integrationTests.TestMarshaller, integrationTests.TestHasher, header)
				if err != nil {
					return err
				}
				node.BlockChain.SetCurrentBlockHeaderHash(hash)
				current = header
				expected = holders.NewBlockInfo(hash, header.Nonce, header.RootHash)
			}
			for _, name := range []string{"getClaimableRewards", "getUserStakeByType"} {
				query.FuncName = name
				if err := executeDelegationQuery(node.SCQueryService, query, expected); err != nil {
					return err
				}
			}
			select {
			case <-stop:
				return nil
			default:
			}
		}
	}
	return nil
}

func executeDelegationQuery(service external.SCQueryService, query *process.SCQuery, expected common.BlockInfo) error {
	output, info, err := service.ExecuteQuery(query)
	if err != nil {
		return fmt.Errorf("%s: %w", query.FuncName, err)
	}
	if output == nil {
		return fmt.Errorf("%s: missing VM output", query.FuncName)
	}
	if output.ReturnCode != vmcommon.Ok {
		return fmt.Errorf("%s: %s", query.FuncName, output.ReturnCode)
	}
	if !expected.Equal(info) {
		return fmt.Errorf("%s: inconsistent query block information", query.FuncName)
	}
	return nil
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
