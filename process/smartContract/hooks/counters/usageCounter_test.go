package counters

import (
	"errors"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/marshallerMock"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/multiversx/mx-chain-vm-common-go/parsers"
	"github.com/stretchr/testify/assert"
)

func generateMapsOfValues(value uint64) map[string]uint64 {
	return map[string]uint64{
		maxTrieReads:    value,
		maxTransfers:    value,
		maxBuiltinCalls: value,
	}
}

func TestNewUsageCounter(t *testing.T) {
	t.Parallel()

	t.Run("nil esdt transfer parser should error", func(t *testing.T) {
		t.Parallel()

		counter, err := NewUsageCounter(nil, enableEpochsHandlerMock.NewEnableEpochsHandlerStub())
		assert.True(t, check.IfNil(counter))
		assert.Equal(t, process.ErrNilESDTTransferParser, err)
	})
	t.Run("nil enable epochs handler should error", func(t *testing.T) {
		t.Parallel()

		counter, err := NewUsageCounter(&testscommon.ESDTTransferParserStub{}, nil)
		assert.True(t, check.IfNil(counter))
		assert.Equal(t, process.ErrNilEnableEpochsHandler, err)
	})
	t.Run("invalid enable epochs handler should error", func(t *testing.T) {
		t.Parallel()

		counter, err := NewUsageCounter(&testscommon.ESDTTransferParserStub{}, enableEpochsHandlerMock.NewEnableEpochsHandlerStubWithNoFlagsDefined())
		assert.True(t, check.IfNil(counter))
		assert.ErrorIs(t, err, core.ErrInvalidEnableEpochsHandler)
	})
	t.Run("valid parameters should work", func(t *testing.T) {
		t.Parallel()

		counter, err := NewUsageCounter(&testscommon.ESDTTransferParserStub{}, enableEpochsHandlerMock.NewEnableEpochsHandlerStub())
		assert.False(t, check.IfNil(counter))
		assert.Nil(t, err)
	})
}

func TestUsageCounter_ProcessCrtNumberOfTrieReadsCounter(t *testing.T) {
	t.Parallel()

	counter, _ := NewUsageCounter(&testscommon.ESDTTransferParserStub{}, enableEpochsHandlerMock.NewEnableEpochsHandlerStub())
	counter.SetMaximumValues(generateMapsOfValues(3))

	assert.Nil(t, counter.ProcessCrtNumberOfTrieReadsCounter())                                 // counter is now 1
	assert.Nil(t, counter.ProcessCrtNumberOfTrieReadsCounter())                                 // counter is now 2
	assert.Nil(t, counter.ProcessCrtNumberOfTrieReadsCounter())                                 // counter is now 3
	assert.ErrorIs(t, counter.ProcessCrtNumberOfTrieReadsCounter(), process.ErrMaxCallsReached) // counter is now 4, error signalled
	err := counter.ProcessCrtNumberOfTrieReadsCounter()                                         // counter is now 5, error signalled
	assert.ErrorIs(t, err, process.ErrMaxCallsReached)
	t.Run("backwards compatibility on error message string", func(t *testing.T) {
		assert.Equal(t, "max calls reached: too many reads from trie", err.Error())
	})

	countersMap := counter.GetCounterValues()
	expectedMap := map[string]uint64{
		crtBuiltinCalls: 0,
		crtTransfers:    0,
		crtTrieReads:    5,
	}
	assert.Equal(t, expectedMap, countersMap)

	counter.ResetCounters()

	assert.Nil(t, counter.ProcessCrtNumberOfTrieReadsCounter()) // counter is now 1
	countersMap = counter.GetCounterValues()
	expectedMap = map[string]uint64{
		crtBuiltinCalls: 0,
		crtTransfers:    0,
		crtTrieReads:    1,
	}
	assert.Equal(t, expectedMap, countersMap)
}

func TestUsageCounter_ProcessMaxBuiltInCounters(t *testing.T) {
	t.Parallel()

	t.Run("builtin functions exceeded", func(t *testing.T) {
		t.Parallel()

		counter, _ := NewUsageCounter(&testscommon.ESDTTransferParserStub{}, enableEpochsHandlerMock.NewEnableEpochsHandlerStub())
		counter.SetMaximumValues(generateMapsOfValues(3))

		vmInput := &vmcommon.ContractCallInput{}

		assert.Nil(t, counter.ProcessMaxBuiltInCounters(vmInput))                                 // counter is now 1
		assert.Nil(t, counter.ProcessMaxBuiltInCounters(vmInput))                                 // counter is now 2
		assert.Nil(t, counter.ProcessMaxBuiltInCounters(vmInput))                                 // counter is now 3
		assert.ErrorIs(t, counter.ProcessMaxBuiltInCounters(vmInput), process.ErrMaxCallsReached) // counter is now 4, error signalled
		err := counter.ProcessMaxBuiltInCounters(vmInput)                                         // counter is now 5, error signalled
		assert.ErrorIs(t, err, process.ErrMaxCallsReached)
		t.Run("backwards compatibility on error message string", func(t *testing.T) {
			assert.Equal(t, "max calls reached: too many built-in functions calls", err.Error())
		})

		countersMap := counter.GetCounterValues()
		expectedMap := map[string]uint64{
			crtBuiltinCalls: 5,
			crtTransfers:    0,
			crtTrieReads:    0,
		}
		assert.Equal(t, expectedMap, countersMap)

		counter.ResetCounters()

		assert.Nil(t, counter.ProcessMaxBuiltInCounters(vmInput)) // counter is now 1
		countersMap = counter.GetCounterValues()
		expectedMap = map[string]uint64{
			crtBuiltinCalls: 1,
			crtTransfers:    0,
			crtTrieReads:    0,
		}
		assert.Equal(t, expectedMap, countersMap)
	})
	t.Run("number of transfers exceeded", func(t *testing.T) {
		t.Parallel()

		counter, _ := NewUsageCounter(
			&testscommon.ESDTTransferParserStub{
				ParseESDTTransfersCalled: func(sndAddr []byte, rcvAddr []byte, function string, args [][]byte) (*vmcommon.ParsedESDTTransfers, error) {
					return &vmcommon.ParsedESDTTransfers{
						ESDTTransfers: make([]*vmcommon.ESDTTransfer, 2),
					}, nil
				},
			},
			enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
		)
		values := generateMapsOfValues(6)
		values[maxBuiltinCalls] = 1000
		counter.SetMaximumValues(values)

		vmInput := &vmcommon.ContractCallInput{}

		assert.Nil(t, counter.ProcessMaxBuiltInCounters(vmInput))                                 // counter is now 2
		assert.Nil(t, counter.ProcessMaxBuiltInCounters(vmInput))                                 // counter is now 4
		assert.Nil(t, counter.ProcessMaxBuiltInCounters(vmInput))                                 // counter is now 6
		assert.ErrorIs(t, counter.ProcessMaxBuiltInCounters(vmInput), process.ErrMaxCallsReached) // counter is now 8, error signalled
		err := counter.ProcessMaxBuiltInCounters(vmInput)                                         // counter is now 10, error signalled
		assert.ErrorIs(t, err, process.ErrMaxCallsReached)
		t.Run("backwards compatibility on error message string", func(t *testing.T) {
			assert.Equal(t, "max calls reached: too many ESDT transfers", err.Error())
		})

		countersMap := counter.GetCounterValues()
		expectedMap := map[string]uint64{
			crtBuiltinCalls: 5,
			crtTransfers:    10,
			crtTrieReads:    0,
		}
		assert.Equal(t, expectedMap, countersMap)

		counter.ResetCounters()

		assert.Nil(t, counter.ProcessMaxBuiltInCounters(vmInput)) // counter is now 2
		countersMap = counter.GetCounterValues()
		expectedMap = map[string]uint64{
			crtBuiltinCalls: 1,
			crtTransfers:    2,
			crtTrieReads:    0,
		}
		assert.Equal(t, expectedMap, countersMap)
	})
	t.Run("parser error on transfer function propagates error when flag enabled", func(t *testing.T) {
		t.Parallel()

		expectedErr := errors.New("malformed transfer arguments")
		counter, _ := NewUsageCounter(
			&testscommon.ESDTTransferParserStub{
				ParseESDTTransfersCalled: func(sndAddr []byte, rcvAddr []byte, function string, args [][]byte) (*vmcommon.ParsedESDTTransfers, error) {
					return nil, expectedErr
				},
			},
			enableEpochsHandlerMock.NewEnableEpochsHandlerStub(common.FixCorrectSmallIntAndGasLimitsFlag),
		)
		values := generateMapsOfValues(10)
		counter.SetMaximumValues(values)

		vmInput := &vmcommon.ContractCallInput{
			Function: core.BuiltInFunctionMultiESDTNFTTransfer,
		}

		err := counter.ProcessMaxBuiltInCounters(vmInput)
		assert.Equal(t, expectedErr, err)

		vmInputSingle := &vmcommon.ContractCallInput{
			Function: core.BuiltInFunctionESDTTransfer,
		}
		err = counter.ProcessMaxBuiltInCounters(vmInputSingle)
		assert.Equal(t, expectedErr, err)

		vmInputNFT := &vmcommon.ContractCallInput{
			Function: core.BuiltInFunctionESDTNFTTransfer,
		}
		err = counter.ProcessMaxBuiltInCounters(vmInputNFT)
		assert.Equal(t, expectedErr, err)
	})
	t.Run("parser error on transfer function is ignored when flag disabled", func(t *testing.T) {
		t.Parallel()

		counter, _ := NewUsageCounter(
			&testscommon.ESDTTransferParserStub{
				ParseESDTTransfersCalled: func(sndAddr []byte, rcvAddr []byte, function string, args [][]byte) (*vmcommon.ParsedESDTTransfers, error) {
					return nil, errors.New("malformed transfer arguments")
				},
			},
			enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
		)
		values := generateMapsOfValues(10)
		counter.SetMaximumValues(values)

		vmInput := &vmcommon.ContractCallInput{
			Function: core.BuiltInFunctionMultiESDTNFTTransfer,
		}

		err := counter.ProcessMaxBuiltInCounters(vmInput)
		assert.Nil(t, err)

		vmInputSingle := &vmcommon.ContractCallInput{
			Function: core.BuiltInFunctionESDTTransfer,
		}
		err = counter.ProcessMaxBuiltInCounters(vmInputSingle)
		assert.Nil(t, err)

		vmInputNFT := &vmcommon.ContractCallInput{
			Function: core.BuiltInFunctionESDTNFTTransfer,
		}
		err = counter.ProcessMaxBuiltInCounters(vmInputNFT)
		assert.Nil(t, err)
	})
	t.Run("parser error on non-transfer function is ignored", func(t *testing.T) {
		t.Parallel()

		counter, _ := NewUsageCounter(
			&testscommon.ESDTTransferParserStub{
				ParseESDTTransfersCalled: func(sndAddr []byte, rcvAddr []byte, function string, args [][]byte) (*vmcommon.ParsedESDTTransfers, error) {
					return nil, errors.New("not an ESDT transfer")
				},
			},
			enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
		)
		values := generateMapsOfValues(10)
		counter.SetMaximumValues(values)

		vmInput := &vmcommon.ContractCallInput{
			Function: "someCustomFunction",
		}

		err := counter.ProcessMaxBuiltInCounters(vmInput)
		assert.Nil(t, err)
	})
	t.Run("real parser counts multi-transfer with uint64-shaped dest under FixRawHooksCopyGasLimitsFlag", func(t *testing.T) {
		t.Parallel()

		epochs := enableEpochsHandlerMock.NewEnableEpochsHandlerStub(common.FixRawHooksCopyGasLimitsFlag)
		parser, err := parsers.NewESDTTransferParserWithEnableEpochs(&marshallerMock.MarshalizerMock{}, epochs)
		assert.Nil(t, err)

		counter, err := NewUsageCounter(parser, epochs)
		assert.Nil(t, err)
		values := generateMapsOfValues(2)
		values[maxBuiltinCalls] = 100
		counter.SetMaximumValues(values)

		sender := make([]byte, 32)
		sender[0] = 0x11
		uint64Dest := make([]byte, 32)
		uint64Dest[31] = 1

		args := [][]byte{
			uint64Dest, {3},
			[]byte("TOK-abcdef"), {1}, {1},
			[]byte("TOK-abcdef"), {2}, {1},
			[]byte("TOK-abcdef"), {3}, {1},
		}
		vmInput := &vmcommon.ContractCallInput{
			VMInput: vmcommon.VMInput{
				CallerAddr: sender,
				Arguments:  args,
			},
			RecipientAddr: sender,
			Function:      core.BuiltInFunctionMultiESDTNFTTransfer,
		}

		err = counter.ProcessMaxBuiltInCounters(vmInput)
		assert.ErrorIs(t, err, process.ErrMaxCallsReached)
		assert.Equal(t, uint64(3), counter.GetCounterValues()[crtTransfers])
	})
}
