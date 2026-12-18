package interceptors_test

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/batch"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/interceptors"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/storage/storageunit"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/p2pmocks"
	"github.com/stretchr/testify/require"
)

type policyTransaction struct {
	*testscommon.InterceptedDataStub
	*mock.InterceptedTxHandlerStub
	integrity func() error
}

func (tx *policyTransaction) CheckIntegrity() error           { return tx.integrity() }
func (tx *policyTransaction) CheckValidityForRecovery() error { return tx.CheckValidity() }

func TestTransactionPolicyVerifierRoutingAndOrder(t *testing.T) {
	for _, test := range []struct {
		name                                              string
		cross, requested, invalidPolicy, invalidIntegrity bool
		method                                            p2p.BroadcastMethod
		expected                                          []string
	}{
		{name: "fresh", method: p2p.Broadcast, expected: []string{"integrity", "policy", "signatures"}},
		{name: "fresh requested hash", requested: true, method: p2p.Broadcast, expected: []string{"integrity", "policy", "signatures"}},
		{name: "invalid policy", invalidPolicy: true, method: p2p.Broadcast, expected: []string{"integrity", "policy"}},
		{name: "invalid requested gossip", requested: true, invalidPolicy: true, method: p2p.Broadcast, expected: []string{"integrity", "policy"}},
		{name: "malformed", invalidIntegrity: true, method: p2p.Broadcast, expected: []string{"integrity"}},
		{name: "cross shard execution data", cross: true, invalidPolicy: true, method: p2p.Broadcast, expected: []string{"signatures"}},
		{name: "requested direct", requested: true, invalidPolicy: true, method: p2p.Direct, expected: []string{"signatures"}},
		{name: "unsolicited direct", invalidPolicy: true, method: p2p.Direct, expected: []string{"integrity", "policy"}},
		{name: "unsolicited cross topic direct", cross: true, invalidPolicy: true, method: p2p.Direct, expected: []string{"integrity", "policy"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := []string{}
			policyErr := errors.New("policy rejected")
			tx := &policyTransaction{InterceptedDataStub: &testscommon.InterceptedDataStub{}, InterceptedTxHandlerStub: &mock.InterceptedTxHandlerStub{}, integrity: func() error {
				calls = append(calls, "integrity")
				if test.invalidIntegrity {
					return process.ErrInvalidChainID
				}
				return nil
			}}
			inner := &mock.InterceptedDataVerifierMock{VerifyCalled: func(data process.InterceptedData, topic string, method p2p.BroadcastMethod) error {
				calls = append(calls, "signatures")
				if test.cross && test.method == p2p.Broadcast || test.requested && test.method == p2p.Direct {
					require.Equal(t, tx.Hash(), data.Hash())
					require.NoError(t, data.CheckValidity())
				} else {
					require.Same(t, tx, data)
				}
				require.Equal(t, test.method, method)
				return nil
			}}
			validator := &mock.TxValidatorStub{CheckTxPolicyCalled: func(data process.InterceptedTransactionHandler) error {
				calls = append(calls, "policy")
				require.Same(t, tx, data)
				if test.invalidPolicy {
					return policyErr
				}
				return nil
			}}
			filter, err := interceptors.NewTransactionPolicyVerifier(inner, validator, &testscommon.WhiteListHandlerStub{IsWhiteListedCalled: func(process.InterceptedData) bool { return test.requested }}, test.cross)
			require.NoError(t, err)
			err = filter.Verify(tx, "topic", test.method)
			if test.invalidIntegrity {
				require.ErrorIs(t, err, process.ErrInvalidInterceptedData)
				require.NotErrorIs(t, err, process.ErrInvalidChainID)
			} else if test.invalidPolicy && !(test.cross && test.method == p2p.Broadcast) && !(test.requested && test.method == p2p.Direct) {
				require.ErrorIs(t, err, p2p.ErrMessageShouldBeIgnored)
				require.ErrorIs(t, err, policyErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, test.expected, calls)
		})
	}
}

func TestTransactionPolicyVerifierDependenciesAndDelegation(t *testing.T) {
	verifier := &mock.InterceptedDataVerifierMock{}
	validator := &mock.TxValidatorStub{}
	whitelist := &testscommon.WhiteListHandlerStub{}
	_, err := interceptors.NewTransactionPolicyVerifier(nil, validator, whitelist, false)
	require.ErrorIs(t, err, process.ErrNilInterceptedDataVerifier)
	_, err = interceptors.NewTransactionPolicyVerifier(verifier, nil, whitelist, false)
	require.ErrorIs(t, err, process.ErrNilTxValidator)
	_, err = interceptors.NewTransactionPolicyVerifier(verifier, validator, nil, false)
	require.ErrorIs(t, err, process.ErrNilWhiteListHandler)
	filter, err := interceptors.NewTransactionPolicyVerifier(verifier, validator, whitelist, false)
	require.NoError(t, err)
	require.False(t, filter.IsInterfaceNil())
	data := &testscommon.InterceptedDataStub{}
	require.ErrorIs(t, filter.Verify(data, "topic", p2p.Broadcast), process.ErrWrongTypeAssertion)
	recoveryFilter, err := interceptors.NewTransactionPolicyVerifier(verifier, validator, &testscommon.WhiteListHandlerStub{
		IsWhiteListedCalled: func(process.InterceptedData) bool { return true },
	}, true)
	require.NoError(t, err)
	require.ErrorIs(t, recoveryFilter.Verify(data, "topic", p2p.Direct), process.ErrWrongTypeAssertion)
	require.ErrorIs(t, recoveryFilter.Verify(data, "topic", p2p.Broadcast), process.ErrWrongTypeAssertion)
	marked := false
	verifier.MarkVerifiedCalled = func(got process.InterceptedData, method p2p.BroadcastMethod) {
		require.Same(t, data, got)
		require.Equal(t, p2p.Direct, method)
		marked = true
	}
	filter.MarkVerified(data, p2p.Direct)
	require.True(t, marked)
}

func TestTransactionPolicyVerifierDoesNotCacheAuthority(t *testing.T) {
	cache, err := storageunit.NewCache(storageunit.CacheConfig{Type: storageunit.LRUCache, Capacity: 10})
	require.NoError(t, err)
	inner, err := interceptors.NewInterceptedDataVerifier(cache)
	require.NoError(t, err)
	signatureCalls := 0
	tx := &policyTransaction{InterceptedDataStub: &testscommon.InterceptedDataStub{
		HashCalled:          func() []byte { return []byte("transaction") },
		CheckValidityCalled: func() error { signatureCalls++; return nil },
	}, InterceptedTxHandlerStub: &mock.InterceptedTxHandlerStub{}, integrity: func() error { return nil }}
	var policyErr error
	filter, err := interceptors.NewTransactionPolicyVerifier(inner, &mock.TxValidatorStub{CheckTxPolicyCalled: func(process.InterceptedTransactionHandler) error { return policyErr }}, &testscommon.WhiteListHandlerStub{IsWhiteListedCalled: func(process.InterceptedData) bool { return true }}, false)
	require.NoError(t, err)
	require.NoError(t, filter.Verify(tx, "transactions_0", p2p.Broadcast))
	filter.MarkVerified(tx, p2p.Broadcast)
	require.Equal(t, 1, signatureCalls)
	policyErr = errors.New("signing scheme retired")
	require.ErrorIs(t, filter.Verify(tx, "transactions_0", p2p.Broadcast), policyErr)
	require.Equal(t, 1, signatureCalls)
	require.NoError(t, filter.Verify(tx, "transactions_0", p2p.Direct))
	require.ErrorIs(t, filter.Verify(tx, "transactions_0", p2p.Broadcast), policyErr)
	policyErr = nil
	require.NoError(t, filter.Verify(tx, "transactions_0", p2p.Broadcast))
	require.Equal(t, 1, signatureCalls)
}

func TestPolicyFilterStopsLocalAndRemoteGossipBatch(t *testing.T) {
	for _, local := range []bool{false, true} {
		for _, mixed := range []bool{false, true} {
			args := createMockArgMultiDataInterceptor()
			var signatures, saves, blacklists int32
			rejected := errors.New("account policy rejected")
			args.AntifloodHandler = &mock.P2PAntifloodHandlerStub{BlacklistPeerCalled: func(core.PeerID, string, time.Duration) { atomic.AddInt32(&blacklists, 1) }}
			args.DataFactory = &mock.InterceptedDataFactoryStub{CreateCalled: func(bytes []byte) (process.InterceptedData, error) {
				tx := &policyTransaction{InterceptedDataStub: &testscommon.InterceptedDataStub{
					IsForCurrentShardCalled: func() bool { return true },
					HashCalled:              func() []byte { return bytes },
				}, InterceptedTxHandlerStub: &mock.InterceptedTxHandlerStub{}, integrity: func() error { return nil }}
				return tx, nil
			}}
			inner := &mock.InterceptedDataVerifierMock{VerifyCalled: func(process.InterceptedData, string, p2p.BroadcastMethod) error {
				atomic.AddInt32(&signatures, 1)
				return nil
			}}
			validator := &mock.TxValidatorStub{CheckTxPolicyCalled: func(tx process.InterceptedTransactionHandler) error {
				if string(tx.(process.InterceptedData).Hash()) == "bad" {
					return rejected
				}
				return nil
			}}
			filter, err := interceptors.NewTransactionPolicyVerifier(inner, validator, args.WhiteListRequest, false)
			require.NoError(t, err)
			args.InterceptedDataVerifier = filter
			args.Processor = &mock.InterceptorProcessorStub{ValidateCalled: func(process.InterceptedData) error { return nil }, SaveCalled: func(process.InterceptedData) (bool, error) { atomic.AddInt32(&saves, 1); return true, nil }}
			mdi, err := interceptors.NewMultiDataInterceptor(args)
			require.NoError(t, err)
			txs := [][]byte{[]byte("bad")}
			if mixed {
				txs = append([][]byte{[]byte("good")}, txs...)
			}
			payload, err := args.Marshalizer.Marshal(&batch.Batch{Data: txs})
			require.NoError(t, err)
			peer := fromConnectedPeerId
			if local {
				peer = args.CurrentPeerId
			}
			msg := &p2pmocks.P2PMessageMock{DataField: payload, FromField: peer.Bytes(), PeerField: peer, BroadcastMethodField: p2p.Broadcast}
			_, err = mdi.ProcessReceivedMessage(msg, peer, &p2pmocks.MessengerStub{})
			require.ErrorIs(t, err, p2p.ErrMessageShouldBeIgnored)
			require.ErrorIs(t, err, rejected)
			expectedSignatures := int32(0)
			if mixed {
				expectedSignatures = 1
			}
			require.Equal(t, expectedSignatures, atomic.LoadInt32(&signatures))
			require.Zero(t, atomic.LoadInt32(&saves))
			require.Zero(t, atomic.LoadInt32(&blacklists))
		}
	}
}

func TestRequestedDirectPolicyExceptionUsesExactLiveHash(t *testing.T) {
	cache, err := storageunit.NewCache(storageunit.CacheConfig{Type: storageunit.LRUCache, Capacity: 10})
	require.NoError(t, err)
	requested, err := interceptors.NewWhiteListDataVerifier(cache, time.Minute)
	require.NoError(t, err)
	requested.Add([][]byte{[]byte("requested")})
	deny := errors.New("fresh policy rejected")
	verified := 0
	inner := &mock.InterceptedDataVerifierMock{VerifyCalled: func(process.InterceptedData, string, p2p.BroadcastMethod) error { verified++; return nil }}
	filter, err := interceptors.NewTransactionPolicyVerifier(inner, &mock.TxValidatorStub{CheckTxPolicyCalled: func(process.InterceptedTransactionHandler) error { return deny }}, requested, false)
	require.NoError(t, err)
	makeTx := func(hash string) *policyTransaction {
		return &policyTransaction{InterceptedDataStub: &testscommon.InterceptedDataStub{HashCalled: func() []byte { return []byte(hash) }, IdentifiersCalled: func() [][]byte { return [][]byte{[]byte(hash)} }}, InterceptedTxHandlerStub: &mock.InterceptedTxHandlerStub{}, integrity: func() error { return nil }}
	}
	tx := makeTx("requested")
	require.NoError(t, filter.Verify(tx, "transactions_0", p2p.Direct))
	require.Equal(t, 1, verified)
	require.ErrorIs(t, filter.Verify(makeTx("other"), "transactions_0", p2p.Direct), deny)
	require.ErrorIs(t, filter.Verify(tx, "transactions_0", p2p.Broadcast), deny)
	cache.Put([]byte("requested"), time.Now().Add(-time.Hour), 0)
	require.ErrorIs(t, filter.Verify(tx, "transactions_0", p2p.Direct), deny)
	require.Equal(t, 1, verified)
	requested.Add([][]byte{[]byte("requested")})
	invalidSignature := errors.New("invalid signature")
	inner.VerifyCalled = func(process.InterceptedData, string, p2p.BroadcastMethod) error { return invalidSignature }
	require.ErrorIs(t, filter.Verify(tx, "transactions_0", p2p.Direct), invalidSignature)
}
