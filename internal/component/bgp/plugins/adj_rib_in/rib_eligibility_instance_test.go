// Design: docs/architecture/plugin/rib-storage-design.md -- the eligibility command answers each query's own instance
// Related: rib_eligibility.go -- eligibilityAnswerCommand
// Related: host.go -- the per-instance validation lookups

package adj_rib_in

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	eligibilityPeer        = "192.0.2.2"
	eligibilityOwner       = uint64(42)
	eligibilityConn        = uint64(1)
	eligibilityShared      = "10.0.1.0/24"
	eligibilityDefaultOnly = "10.0.2.0/24"
)

// newEligibilityHost builds the store of a forked bgp-adj-rib-in (no SDK
// plugin, so no lookup is registered in memory) holding one peer address,
// owner and connection in the default instance and in red, with validation on:
//
//	10.0.1.0/24  default: Invalid, ineligible (UPDATE 1)   red: Valid, accepted (UPDATE 2)
//	10.0.2.0/24  default: Valid, accepted (UPDATE 3)       red: absent
//
// The two stores disagree on both prefixes, so an answer read from the wrong
// one is the wrong answer.
func newEligibilityHost(t *testing.T) *adjRIBHost {
	t.Helper()
	host := newAdjRIBHost(nil)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(false, nil))
	require.NoError(t, err)
	for _, inst := range []string{"", "red"} {
		require.NoError(t, host.handleStructuredEvents([]any{&rpc.StructuredEvent{
			NetworkInstance: inst,
			EventType:       rpc.EventKindState,
			PeerAddress:     eligibilityPeer,
			PeerOwner:       eligibilityOwner,
			ConnectionID:    eligibilityConn,
			State:           rpc.SessionStateUp,
		}}))
		status, _, err := host.forInstance(inst).handleCommand("request bgp adj-rib-in enable-validation", nil, "")
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
	}
	feed := func(inst string, msgID uint64, nlri []byte) {
		event := structuredFilteredEvent(t, ctxID, eligibilityPeer, eligibilityOwner, eligibilityConn, msgID,
			rpc.EventKindUpdate, "", ipv4FilteredBody(nlri, nil))
		event.NetworkInstance = inst
		require.NoError(t, host.handleStructuredEvents([]any{event}))
	}
	feed("", 1, []byte{24, 10, 0, 1})
	feed("red", 2, []byte{24, 10, 0, 1})
	feed("", 3, []byte{24, 10, 0, 2})

	decide := func(inst, prefix string, msgID uint64, accept bool, state uint8) rpc.ValidationDecision {
		return rpc.ValidationDecision{
			NetworkInstance: inst, Accept: accept, Ineligible: !accept, ValState: state, MsgID: msgID,
			PeerAddr: eligibilityPeer, PeerOwner: eligibilityOwner, ConnectionID: eligibilityConn,
			Family: "ipv4/unicast", Prefix: prefix,
		}
	}
	_, err = host.handleBatchValidateTyped([]rpc.ValidationDecision{
		decide("", eligibilityShared, 1, false, ValidationInvalid),
		decide("red", eligibilityShared, 2, true, ValidationValid),
		decide("", eligibilityDefaultOnly, 3, true, ValidationValid),
	})
	require.NoError(t, err)
	return host
}

func eligibilityRoute(inst, prefix string) ribevents.ValidationRoute {
	return ribevents.ValidationRoute{
		NetworkInstance: inst,
		Peer:            netip.MustParseAddr(eligibilityPeer),
		PeerOwner:       eligibilityOwner,
		ConnectionID:    eligibilityConn,
		Family:          family.IPv4Unicast,
		Prefix:          netip.MustParsePrefix(prefix),
	}
}

// askEligibility runs the eligibility command for caller, the instance name the
// engine sent, through the method the OnExecuteInstanceCommand callback calls
// (runAdjRIBInPlugin). The engine names no instance, so it reaches the default
// manager.
func askEligibility(t *testing.T, host *adjRIBHost, caller string, request ribevents.EligibilityRequest) (ribevents.EligibilityAnswer, error) {
	t.Helper()
	encoded, err := json.Marshal(request)
	require.NoError(t, err)
	return askEligibilityJSON(t, host, caller, string(encoded))
}

// askEligibilityJSON sends request as written. ribevents.ValidationRoute encodes
// `default` as no name, so only text written here can name it.
func askEligibilityJSON(t *testing.T, host *adjRIBHost, caller, request string) (ribevents.EligibilityAnswer, error) {
	t.Helper()
	status, data, err := host.handleInstanceCommand(caller, eligibilityCommand, []string{request}, "")
	if err != nil {
		require.Equal(t, statusError, status)
		return ribevents.EligibilityAnswer{}, err
	}
	require.Equal(t, statusDone, status)
	answer, ok := data.(ribevents.EligibilityAnswer)
	require.True(t, ok)
	return answer, nil
}

// TestEligibilityCommandAnswersTheInstanceOfEachQuery proves the command a
// forked receive store serves answers every query from the store of the
// instance the query names, as the lookups registered in the daemon do.
//
// VALIDATES: a query for a VRF's route, sent in no instance as the engine sends
// it, is answered by the VRF's store; one batch mixes instances; an instance
// with no store is refused and gains none; a query that names no instance is
// answered by the instance the command runs in; a command that runs in a VRF is
// refused a query for another instance.
// PREVENTS: a plugin pinned to one VRF reading the verdicts of another; a VRF's validated routes never being forwarded while
// bgp-adj-rib-in runs forked, because the default instance's store does not
// hold them.
// Method: one store holds the same peer and prefix in two instances with
// opposite verdicts, and the command runs through handleInstanceCommand.
func TestEligibilityCommandAnswersTheInstanceOfEachQuery(t *testing.T) {
	t.Parallel()

	t.Run("route of a VRF", func(t *testing.T) {
		t.Parallel()
		answer, err := askEligibility(t, newEligibilityHost(t), "", ribevents.EligibilityRequest{Queries: []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("red", eligibilityShared), MsgID: 2},
		}})
		require.NoError(t, err)
		require.Equal(t, []bool{true}, answer.Answers)
	})

	t.Run("one batch mixes instances", func(t *testing.T) {
		t.Parallel()
		answer, err := askEligibility(t, newEligibilityHost(t), "", ribevents.EligibilityRequest{Queries: []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("", eligibilityShared)},
			{Route: eligibilityRoute("red", eligibilityShared)},
			{Route: eligibilityRoute("", eligibilityDefaultOnly)},
			{Route: eligibilityRoute("red", eligibilityDefaultOnly)},
			{Route: eligibilityRoute("", eligibilityDefaultOnly), Present: true},
			{Route: eligibilityRoute("red", eligibilityDefaultOnly), Present: true},
		}})
		require.NoError(t, err)
		require.Equal(t, []bool{false, true, true, false, true, false}, answer.Answers)
	})

	t.Run("instance with no store is refused", func(t *testing.T) {
		t.Parallel()
		host := newEligibilityHost(t)
		answer, err := askEligibility(t, host, "", ribevents.EligibilityRequest{Queries: []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("ghost", eligibilityDefaultOnly)},
			{Route: eligibilityRoute("ghost", eligibilityDefaultOnly), Present: true},
		}})
		require.NoError(t, err)
		require.Equal(t, []bool{false, false}, answer.Answers)
		require.Nil(t, host.forInstanceIfExists("ghost"), "a query must not create a store")
	})

	t.Run("default instance", func(t *testing.T) {
		t.Parallel()
		answer, err := askEligibility(t, newEligibilityHost(t), "", ribevents.EligibilityRequest{Queries: []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("", eligibilityShared), MsgID: 1},
			{Route: eligibilityRoute("", eligibilityDefaultOnly), MsgID: 3},
		}})
		require.NoError(t, err)
		require.Equal(t, []bool{false, true}, answer.Answers)
	})

	// bgp-rr and bgp-rs run the command in their own instance, and their
	// queries name none.
	t.Run("query without an instance uses the one the command runs in", func(t *testing.T) {
		t.Parallel()
		answer, err := askEligibility(t, newEligibilityHost(t), "red", ribevents.EligibilityRequest{Queries: []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("", eligibilityShared), MsgID: 2, AfterMsgID: 2},
			{Route: eligibilityRoute("", eligibilityDefaultOnly)},
		}})
		require.NoError(t, err)
		require.False(t, answer.Pending)
		require.Equal(t, []bool{true, false}, answer.Answers)
	})

	// A caller pinned to red runs the command in red. Its request is refused
	// whole, with one text whether or not the other instance exists.
	//
	// MUTATION: remove the refuseForeignInstance call of eligibilityAnswerCommand.
	t.Run("query for another instance than the one the command runs in", func(t *testing.T) {
		t.Parallel()
		host := newEligibilityHost(t)
		require.NotNil(t, host.forInstance("blue"))
		var refusals []string
		for _, other := range []string{"blue", "ghost"} {
			for _, query := range []ribevents.EligibilityQuery{
				{Route: eligibilityRoute(other, eligibilityShared)},
				{Route: eligibilityRoute(other, eligibilityShared), Present: true},
				{Route: eligibilityRoute(other, eligibilityShared), AfterMsgID: 1},
				{Route: eligibilityRoute(other, eligibilityShared), State: true},
			} {
				own := ribevents.EligibilityQuery{Route: eligibilityRoute("red", eligibilityShared), State: query.State}
				answer, err := askEligibility(t, host, "red", ribevents.EligibilityRequest{State: query.State, Queries: []ribevents.EligibilityQuery{own, query}})
				require.ErrorContains(t, err, `query 1 names another network instance than "red"`)
				require.Empty(t, answer)
				refusals = append(refusals, err.Error())
			}
		}
		for _, refusal := range refusals {
			require.Equal(t, refusals[0], refusal)
		}
		require.Nil(t, host.forInstanceIfExists("ghost"))
	})

	t.Run("query for the instance the command runs in", func(t *testing.T) {
		t.Parallel()
		answer, err := askEligibility(t, newEligibilityHost(t), "red", ribevents.EligibilityRequest{Queries: []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("red", eligibilityShared), MsgID: 2},
		}})
		require.NoError(t, err)
		require.Equal(t, []bool{true}, answer.Answers)
	})

	// MUTATION: use lookups.StateCheck for a named instance too.
	t.Run("states in one instance while another is stopped", func(t *testing.T) {
		t.Parallel()
		host := newEligibilityHost(t)
		stopped := host.forInstance("")
		stopped.mu.Lock()
		stopped.terminal = errReceiveStoreStopped
		stopped.mu.Unlock()
		answer, err := askEligibility(t, host, "red", ribevents.EligibilityRequest{State: true, Queries: []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("", eligibilityShared), State: true},
		}})
		require.NoError(t, err)
		require.Equal(t, []string{ribevents.ValidationStateWordValid}, answer.States)
	})

	// A process pinned to `default` sends that name, and the engine sends none.
	// Both reach the default store, so only the name tells them apart.
	//
	// MUTATION: normalize caller in handleInstanceCommand.
	t.Run("caller pinned to default asks about red", func(t *testing.T) {
		t.Parallel()
		host := newEligibilityHost(t)
		for _, query := range []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("red", eligibilityShared), MsgID: 2},
			{Route: eligibilityRoute("red", eligibilityShared), State: true},
		} {
			answer, err := askEligibility(t, host, "default", ribevents.EligibilityRequest{State: query.State, Queries: []ribevents.EligibilityQuery{query}})
			require.ErrorContains(t, err, `query 0 names another network instance than "default"`)
			require.Empty(t, answer)
		}
	})

	// The name in each query is written by hand: `default`, or none.
	t.Run("name default in a query", func(t *testing.T) {
		t.Parallel()
		host := newEligibilityHost(t)
		route, err := json.Marshal(eligibilityRoute("", eligibilityDefaultOnly))
		require.NoError(t, err)
		bare := `{"queries":[{"route":` + string(route) + `}]}`
		named := `{"queries":[{"route":{"network-instance":"default",` + string(route[1:]) + `}]}`
		for _, request := range []string{bare, named} {
			for _, caller := range []string{"", "default"} {
				answer, err := askEligibilityJSON(t, host, caller, request)
				require.NoError(t, err)
				require.Equal(t, []bool{true}, answer.Answers)
			}
		}

		// MUTATION: compare the name ribevents.ValidationRoute decodes.
		answer, err := askEligibilityJSON(t, host, "red", named)
		require.ErrorContains(t, err, `query 0 names another network instance than "red"`)
		require.Empty(t, answer)
	})

	// MUTATION: choose stateCheck by the instance of the store, not by caller.
	t.Run("states for a caller pinned to default while red is stopped", func(t *testing.T) {
		t.Parallel()
		host := newEligibilityHost(t)
		red := host.forInstance("red")
		red.mu.Lock()
		red.terminal = errReceiveStoreStopped
		red.mu.Unlock()
		request := ribevents.EligibilityRequest{State: true, Queries: []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("", eligibilityShared), State: true},
		}}
		answer, err := askEligibility(t, host, "default", request)
		require.NoError(t, err)
		require.Equal(t, []string{ribevents.ValidationStateWordInvalid}, answer.States)
		_, err = askEligibility(t, host, "", request)
		require.ErrorIs(t, err, errReceiveStoreStopped)
	})

	// The default instance processed UPDATE 3 of this source. Red did not.
	t.Run("processing position of a VRF", func(t *testing.T) {
		t.Parallel()
		answer, err := askEligibility(t, newEligibilityHost(t), "", ribevents.EligibilityRequest{Queries: []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("red", eligibilityShared), AfterMsgID: 3},
		}})
		require.NoError(t, err)
		require.True(t, answer.Pending)
		require.Empty(t, answer.Answers)
	})

	t.Run("validation states of two instances", func(t *testing.T) {
		t.Parallel()
		answer, err := askEligibility(t, newEligibilityHost(t), "", ribevents.EligibilityRequest{State: true, Queries: []ribevents.EligibilityQuery{
			{Route: eligibilityRoute("", eligibilityShared), State: true},
			{Route: eligibilityRoute("red", eligibilityShared), State: true},
		}})
		require.NoError(t, err)
		require.Equal(t, []string{ribevents.ValidationStateWordInvalid, ribevents.ValidationStateWordValid}, answer.States)
	})

	// MUTATION: in adjRIBHost.validationStateReady, return the first error.
	t.Run("states while another instance does not validate", func(t *testing.T) {
		t.Parallel()
		host := newEligibilityHost(t)
		ask := func(inst string) (ribevents.EligibilityAnswer, error) {
			return askEligibility(t, host, "", ribevents.EligibilityRequest{State: true, Queries: []ribevents.EligibilityQuery{
				{Route: eligibilityRoute(inst, eligibilityShared), State: true},
			}})
		}
		setValidation := func(inst string, on bool) {
			store := host.forInstance(inst)
			store.mu.Lock()
			store.validationEnabled = on
			store.mu.Unlock()
		}
		setValidation("", false)
		answer, err := ask("red")
		require.NoError(t, err)
		require.Equal(t, []string{ribevents.ValidationStateWordValid}, answer.States)
		_, err = ask("")
		require.ErrorIs(t, err, errValidationNotEnabled)

		setValidation("red", false)
		_, err = askEligibility(t, host, "", ribevents.EligibilityRequest{State: true})
		require.ErrorIs(t, err, errValidationNotEnabled)
	})

	// An empty state batch names no instance, so a stopped store anywhere
	// refuses it, as StateCheck does in the daemon.
	t.Run("empty state batch with one store stopped", func(t *testing.T) {
		t.Parallel()
		host := newEligibilityHost(t)
		_, err := askEligibility(t, host, "", ribevents.EligibilityRequest{State: true})
		require.NoError(t, err)
		red := host.forInstance("red")
		red.mu.Lock()
		red.terminal = errReceiveStoreStopped
		red.mu.Unlock()
		_, err = askEligibility(t, host, "", ribevents.EligibilityRequest{State: true})
		require.ErrorIs(t, err, errReceiveStoreStopped)
	})
}
