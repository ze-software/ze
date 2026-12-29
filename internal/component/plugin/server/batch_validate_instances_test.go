// Design: docs/architecture/api/process-protocol.md -- one validation batch reaches the receive store of every network instance it names
// Related: dispatch_batch_validate.go -- dispatchBatchValidation
// Related: batch_validate_owner_test.go -- the command of a batch of one instance

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	batchInstancePeer   = "192.0.2.2"
	batchInstancePrefix = "10.0.1.0/24"
	batchInstanceConn   = uint64(41)
	batchInstanceMsg    = uint64(100)

	batchStateValid   = uint8(1)
	batchStateInvalid = uint8(3)

	batchStoreEnable      = "request bgp adj-rib-in enable-validation"
	batchStoreEligibility = "request bgp adj-rib-in eligibility"
)

// newBatchValidationServer is a server that knows the instances default, blue
// and red, and a caller pinned to pinned ("" for none) that may send batches.
func newBatchValidationServer(t *testing.T, pinned string) (*Server, *process.Process) {
	t.Helper()
	knownInstances(t)
	declareInstance(t, rpc.BatchValidateCommand)
	s := &Server{dispatcher: dispatch.NewDispatcher(), subscriptions: newSubscriptionManager()}
	s.ctx, s.cancel = context.WithCancel(t.Context())
	t.Cleanup(s.cancel)
	caller := process.NewProcess(plugin.PluginConfig{Name: "validator-alias", NetworkInstance: pinned})
	caller.SetRegistration(&plugin.PluginRegistration{Sends: []rpc.MessageSendDecl{{Message: busMsgBatchValidate}}})
	return s, caller
}

// batchDecision is the verdict on the one route of instance: Valid and accepted,
// or Invalid and ineligible.
func batchDecision(instance string, owner uint64, valid bool) rpc.ValidationDecision {
	state := batchStateInvalid
	if valid {
		state = batchStateValid
	}
	return rpc.ValidationDecision{
		NetworkInstance: instance, Accept: valid, Ineligible: !valid, ValState: state,
		PeerAddr: batchInstancePeer, PeerOwner: owner, ConnectionID: batchInstanceConn, MsgID: batchInstanceMsg,
		Family: "ipv4/unicast", Prefix: batchInstancePrefix,
	}
}

// batchProblem is the first line of the operator error err.
func batchProblem(t *testing.T, err error) string {
	t.Helper()
	refusal, isOperator := errors.AsType[*opererr.Error](err)
	require.True(t, isOperator, "%T: %v", err, err)
	return refusal.Problem()
}

// startReceiveStore runs the real bgp-adj-rib-in entry point on the transport of
// a forked plugin, with validation on and one route pending in each instance.
// The package cannot import the plugin, which imports this one: the external test
// files of this directory link it, and the registry gives its entry point.
func startReceiveStore(t *testing.T, ctx context.Context, owners map[string]uint64) *pluginengine.Engine {
	t.Helper()
	registration := registry.Lookup("bgp-adj-rib-in")
	require.NotNil(t, registration, "the external test files of this package must link the plugins")
	store := pluginengine.Start(t, pluginengine.TransportWire, registration.RunEngine)
	for instance, owner := range owners {
		_, err := store.ExecuteInInstance(ctx, instance, batchStoreEnable, nil)
		require.NoError(t, err)
		scope := ""
		if instance != "" {
			scope = fmt.Sprintf(`"network-instance":%q,`, instance)
		}
		peer := fmt.Sprintf(`"peer":{"address":%q,"remote":{"address":%q,"as":65001}},%s"connection-id":"%d","peer-owner":%d`,
			batchInstancePeer, batchInstancePeer, scope, batchInstanceConn, owner)
		require.NoError(t, store.Deliver(ctx, fmt.Sprintf(`{"type":"bgp","bgp":{"message":{"type":"state"},%s,"state":"up"}}`, peer)))
		require.NoError(t, store.Deliver(ctx, fmt.Sprintf(`{"type":"bgp","bgp":{"message":{"type":"update","id":%d,"direction":"received"},%s,"source-policy-epoch":5,`+
			`"raw":{"attributes":"40010100","nlri":{"ipv4/unicast":"180a0001"}},`+
			`"update":{"attr":{"origin":"igp"},"ipv4/unicast":[{"next-hop":%q,"action":"add","nlri":[%q]}]}}}`,
			batchInstanceMsg, peer, batchInstancePeer, batchInstancePrefix)))
	}
	return store
}

// askReceiveStore asks the store for the validation state and the eligibility of
// the route of instance.
func askReceiveStore(t *testing.T, ctx context.Context, store *pluginengine.Engine, instance string, owner uint64) (state string, eligible bool) {
	t.Helper()
	query := ribevents.EligibilityQuery{Route: ribevents.ValidationRoute{
		NetworkInstance: instance, Peer: netip.MustParseAddr(batchInstancePeer), PeerOwner: owner, ConnectionID: batchInstanceConn,
		Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix(batchInstancePrefix),
	}, MsgID: batchInstanceMsg}
	ask := func(request ribevents.EligibilityRequest) (answer ribevents.EligibilityAnswer) {
		encoded, err := json.Marshal(request)
		require.NoError(t, err)
		document, err := store.Execute(ctx, batchStoreEligibility, []string{string(encoded)})
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(document, &answer), string(document))
		return answer
	}
	verdicts := ask(ribevents.EligibilityRequest{Queries: []ribevents.EligibilityQuery{query}}).Answers
	require.Len(t, verdicts, 1)
	query.State = true
	states := ask(ribevents.EligibilityRequest{State: true, Queries: []ribevents.EligibilityQuery{query}}).States
	require.Len(t, states, 1)
	return states[0], verdicts[0]
}

// TestBatchValidateReachesTheStoreOfEachInstance sends one batch that mixes two
// network instances to the real receive store.
//
// VALIDATES: each verdict reaches the store of its own instance, so the Invalid
// route of a VRF is held as invalid and is not eligible.
// PREVENTS: a verdict of a VRF sent to the default store, which ignores it. The
// route then stays pending until its wait ends, and is forwarded as not validated.
// Method: the state must be invalid, not pending: a pending route is not eligible
// either, and becomes eligible 30 seconds later.
//
// MUTATION: in dispatchBatchValidation, send all decisions in one command in
// instance "", in place of one command for each group. The state of the VRF
// route is then pending.
func TestBatchValidateReachesTheStoreOfEachInstance(t *testing.T) {
	for _, tc := range []struct {
		name          string
		valid, refuse string
	}{
		{"default and a VRF", "", "red"},
		{"two VRFs", "blue", "red"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			owners := map[string]uint64{tc.valid: 7, tc.refuse: 8}
			store := startReceiveStore(t, ctx, owners)
			for instance, owner := range owners {
				state, _ := askReceiveStore(t, ctx, store, instance, owner)
				require.Equal(t, ribevents.ValidationStateWordPending, state, "the route of %q waits for its verdict", instance)
			}

			s, caller := newBatchValidationServer(t, "")
			done := registerExecuteCommandTarget(t, s.dispatcher, rpc.BatchValidateCommand, 2,
				func(_ int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
					document, err := store.ExecuteInInstance(ctx, input.Instance, input.Command, input.Args)
					if err != nil {
						return nil, err
					}
					return &rpc.ExecuteCommandOutput{Status: rpc.StatusDone, Data: document}, nil
				})
			result, err := s.dispatchBatchValidation(ctx, caller, []rpc.ValidationDecision{
				batchDecision(tc.valid, owners[tc.valid], true),
				batchDecision(tc.refuse, owners[tc.refuse], false),
			})
			require.NoError(t, err)
			assert.Equal(t, &rpc.BatchValidateResult{Accepted: 1, Rejected: 1}, result)

			state, eligible := askReceiveStore(t, ctx, store, tc.refuse, owners[tc.refuse])
			assert.Equal(t, ribevents.ValidationStateWordInvalid, state)
			assert.False(t, eligible, "the Invalid route of the VRF")
			state, eligible = askReceiveStore(t, ctx, store, tc.valid, owners[tc.valid])
			assert.Equal(t, ribevents.ValidationStateWordValid, state)
			assert.True(t, eligible, "the Valid route of the other instance")
			require.NoError(t, <-done)
		})
	}
}

// VALIDATES: a mixed batch is one command for each instance, in the order the
// instances first appear, with the order of the batch kept in each command, and
// its result is the sum. A batch of one instance is one command, in that
// instance.
// PREVENTS: verdicts of one route applied out of order, and a batch of one
// instance split.
//
// MUTATION: in dispatchBatchValidation, stop adding part to total, or give
// sendBatchValidation "" for the instance.
func TestBatchValidateSendsOneCommandForEachInstance(t *testing.T) {
	type sent struct {
		instance string
		owners   []string
	}
	for _, tc := range []struct {
		name      string
		instances []string
		want      []sent
	}{
		{"mixed", []string{"red", "", "red", "default"}, []sent{{"red", []string{"1", "3"}}, {"", []string{"2", "4"}}}},
		{"one VRF", []string{"red", "red"}, []sent{{"red", []string{"1", "2"}}}},
		{"default", []string{"", "default"}, []sent{{"", []string{"1", "2"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, caller := newBatchValidationServer(t, "")
			var got []sent
			done := registerExecuteCommandTarget(t, s.dispatcher, rpc.BatchValidateCommand, len(tc.want),
				func(_ int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
					one := sent{instance: input.Instance}
					for at := 7; at < len(input.Args); at += batchValidateFields {
						one.owners = append(one.owners, input.Args[at])
					}
					got = append(got, one)
					return &rpc.ExecuteCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(`{"accepted":1,"rejected":2,"early":3,"dropped":4}`)}, nil
				})
			var decisions []rpc.ValidationDecision
			for i, instance := range tc.instances {
				decisions = append(decisions, batchDecision(instance, uint64(i+1), true))
			}
			result, err := s.dispatchBatchValidation(t.Context(), caller, decisions)
			require.NoError(t, err)
			require.NoError(t, <-done)
			assert.Equal(t, tc.want, got)
			n := len(tc.want)
			assert.Equal(t, &rpc.BatchValidateResult{Accepted: n, Rejected: 2 * n, Early: 3 * n, Dropped: 4 * n}, result)
		})
	}
}

// VALIDATES: a command that fails does not stop those of the other instances,
// and the caller gets no result, but an error that names the instance that is
// not confirmed and no other. When the deadline ends, nothing more is sent and
// the rest is named as not confirmed.
// PREVENTS: the verdicts of a healthy VRF lost because another one failed, and a
// caller told that all its verdicts are confirmed.
//
// MUTATION: in dispatchBatchValidation, return at the first error, or remove the
// ctx.Err check of the loop.
func TestBatchValidateNamesTheUnconfirmedInstances(t *testing.T) {
	answer := &rpc.ExecuteCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(`{"accepted":1,"rejected":0,"early":0}`)}
	batch := func() []rpc.ValidationDecision {
		return []rpc.ValidationDecision{
			batchDecision("red", 1, true), batchDecision("blue", 2, true), batchDecision("red", 3, true), batchDecision("", 4, true),
		}
	}

	t.Run("one instance fails", func(t *testing.T) {
		s, caller := newBatchValidationServer(t, "")
		var reached []string
		done := registerExecuteCommandTarget(t, s.dispatcher, rpc.BatchValidateCommand, 3,
			func(index int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
				reached = append(reached, input.Instance)
				if index == 0 {
					return &rpc.ExecuteCommandOutput{Status: rpc.StatusError, Data: json.RawMessage(`the store stopped`)}, nil
				}
				return answer, nil
			})
		result, err := s.dispatchBatchValidation(t.Context(), caller, batch())
		require.Nil(t, result)
		require.ErrorContains(t, err, "the store stopped")
		require.NoError(t, <-done)
		assert.Equal(t, []string{"red", "blue", ""}, reached)
		assert.Contains(t, batchProblem(t, err), "did not confirm 2 of 4 RPKI validation decisions, those of network instance red (2)")
		assert.NotContains(t, batchProblem(t, err), "blue")
		assert.NotContains(t, batchProblem(t, err), "default")
	})

	t.Run("the deadline ends", func(t *testing.T) {
		s, caller := newBatchValidationServer(t, "")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := registerExecuteCommandTarget(t, s.dispatcher, rpc.BatchValidateCommand, 1,
			func(int, *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
				cancel()
				return answer, nil
			})
		result, err := s.dispatchBatchValidation(ctx, caller, batch())
		require.Nil(t, result)
		require.ErrorIs(t, err, context.Canceled)
		assert.Contains(t, batchProblem(t, err), "blue (1), default (1)")
		if err := <-done; err != nil {
			t.Logf("the answer met the canceled call, which is not the subject: %v", err)
		}
	})
}

// VALIDATES: a caller pinned to red is refused a batch that names blue anywhere,
// and nothing of that batch is sent.
// PREVENTS: the split sending the part of a batch that the pin allows, or a
// verdict of a pinned plugin reaching another instance.
//
// MUTATION: in dispatchBatchValidation, resolve the instance with
// normalizePeerInstance in place of enforceEndpointNetworkInstance.
func TestBatchValidateRefusesAnotherInstanceThanThePin(t *testing.T) {
	s, caller := newBatchValidationServer(t, "red")
	var reached []string
	done := registerExecuteCommandTarget(t, s.dispatcher, rpc.BatchValidateCommand, 1,
		func(_ int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
			reached = append(reached, input.Instance)
			return &rpc.ExecuteCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(`{"accepted":2,"rejected":0,"early":0}`)}, nil
		})
	result, err := s.dispatchBatchValidation(t.Context(), caller, []rpc.ValidationDecision{batchDecision("red", 1, true), batchDecision("blue", 2, true)})
	require.Nil(t, result)
	assert.Contains(t, batchProblem(t, err), "red")

	// The only command the store gets is the one of the next, permitted batch.
	_, err = s.dispatchBatchValidation(t.Context(), caller, []rpc.ValidationDecision{batchDecision("", 1, true), batchDecision("red", 2, true)})
	require.NoError(t, err)
	require.NoError(t, <-done)
	assert.Equal(t, []string{"red"}, reached)
}
