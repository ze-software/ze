// Design: docs/architecture/plugin/rib-storage-design.md -- RFC 6811 validation state queries over the receive gate
// Related: validation_state.go -- RouteValidationState, RouteValidationStateBatch, askGateStateOwner
// Related: gate_remote.go -- EligibilityQuery, EligibilityAnswer, AnswerEligibility

package ribevents

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// TestStateBatchReturnsErrorNotDefault proves RouteValidationStateBatch never
// falls back to a default state on any failure mode, returning a typed error
// and a nil slice on the first failed chunk.
//
// VALIDATES: disabled validation, unservedValidation, missing gateDispatch,
// dispatch error, GateLookupTimeout expiration, non-done status (including
// "pending" and "error"), EligibilityAnswer.Pending, short and over counts,
// unknown state words, "unavailable" entries (in-process and remote, including
// on a second chunk), and a stopped store refuser each return a nil slice and
// a matching *ValidationStateError; a done answer carrying valid, invalid,
// not-found, not-validated, and pending returns those typed states cleanly
// across multiple EligibilityBatchMax chunks.
// PREVENTS: show rib bgp | limit rpki silently answering an empty routes list
// when the receive store cannot answer RFC 6811 states.
// Method: drive RouteValidationStateBatch and routeValidationStateBatch through
// every in-process and remote failure mode with fake providers and dispatchers.
func TestStateBatchReturnsErrorNotDefault(t *testing.T) {
	v4 := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}
	peer := netip.MustParseAddr("192.0.2.1")
	r1 := ValidationRoute{Peer: peer, PeerOwner: 101, ConnectionID: 11, Family: v4, Prefix: netip.MustParsePrefix("203.0.113.0/24")}
	r2 := ValidationRoute{Peer: peer, PeerOwner: 101, ConnectionID: 11, Family: v4, Prefix: netip.MustParsePrefix("198.51.100.0/24")}
	const command = "request test gate eligibility"

	resetGate := func(t *testing.T) {
		t.Helper()
		t.Cleanup(func() { RegisterValidationLookup(nil, nil) })
		RegisterValidationLookup(nil, nil)
	}

	t.Run("disabled", func(t *testing.T) {
		resetGate(t)
		states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}})
		require.Nil(t, states)
		require.Error(t, err)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureDisabled, ve.Kind)

		emptyStates, emptyErr := RouteValidationStateBatch(nil)
		require.Nil(t, emptyStates)
		require.Error(t, emptyErr)
		ve, ok = errors.AsType[*ValidationStateError](emptyErr)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureDisabled, ve.Kind)
	})

	t.Run("unserved_validation", func(t *testing.T) {
		resetGate(t)
		NoteValidationGate(ValidationGateState{Enabled: true})
		states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}})
		require.Nil(t, states)
		require.Error(t, err)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureUnserved, ve.Kind)

		emptyStates, emptyErr := RouteValidationStateBatch(nil)
		require.Nil(t, emptyStates)
		require.Error(t, emptyErr)
		ve, ok = errors.AsType[*ValidationStateError](emptyErr)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureUnserved, ve.Kind)
	})

	t.Run("missing_dispatch", func(t *testing.T) {
		resetGate(t)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})
		states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}})
		require.Nil(t, states)
		require.Error(t, err)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureCommand, ve.Kind)
		require.Equal(t, command, ve.Command)

		emptyStates, emptyErr := RouteValidationStateBatch(nil)
		require.Nil(t, emptyStates)
		require.Error(t, emptyErr)
		ve, ok = errors.AsType[*ValidationStateError](emptyErr)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureCommand, ve.Kind)
		require.Equal(t, command, ve.Command)
	})

	t.Run("present_flag_refused", func(t *testing.T) {
		resetGate(t)
		RegisterValidationOwner(ValidationLookupConfig{
			Eligible: func(ValidationRoute, uint64) bool { return true },
			State:    func(ValidationRoute, uint64) (RouteValidationState, error) { return ValidationStateValid, nil },
		})
		states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1, Present: true}})
		require.Nil(t, states)
		require.ErrorIs(t, err, errStateQueryPresentSet)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureCommand, ve.Kind)
		require.Equal(t, r1, ve.Route)

		resetGate(t)
		calls := 0
		release := RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
			calls++
			return gateStatusDone, nil, nil
		})
		t.Cleanup(release)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})
		states, err = RouteValidationStateBatch([]EligibilityQuery{{Route: r2, MsgID: 2, Present: true}})
		require.Nil(t, states)
		require.Zero(t, calls, "present query must fail before remote dispatch")
		require.ErrorIs(t, err, errStateQueryPresentSet)
		ve, ok = errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureCommand, ve.Kind)
		require.Equal(t, command, ve.Command)
		require.Equal(t, r2, ve.Route)
	})

	t.Run("remote_empty_batch", func(t *testing.T) {
		t.Run("ok", func(t *testing.T) {
			resetGate(t)
			calls := 0
			checkCalls := 0
			release := RegisterGateDispatch(func(_ context.Context, cmd string, args ...string) (string, json.RawMessage, error) {
				calls++
				require.Equal(t, command, cmd)
				require.Len(t, args, 1)
				var req EligibilityRequest
				require.NoError(t, json.Unmarshal([]byte(args[0]), &req))
				require.True(t, req.State)
				require.Empty(t, req.Queries)
				answer, err := AnswerEligibility(args[0],
					func(ValidationRoute, uint64) bool { return true },
					func(ValidationRoute) bool { return false },
					nil,
					EligibilityStateProvider{
						Lookup: func(ValidationRoute, uint64) (RouteValidationState, error) {
							return ValidationStateValid, nil
						},
						Check: func() error {
							checkCalls++
							return nil
						},
					},
				)
				require.NoError(t, err)
				body, err := json.Marshal(answer)
				require.NoError(t, err)
				return gateStatusDone, body, nil
			})
			t.Cleanup(release)
			NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

			states, err := RouteValidationStateBatch(nil)
			require.NoError(t, err)
			require.Nil(t, states)
			require.Equal(t, 1, calls)
			require.Equal(t, 1, checkCalls)
		})

		t.Run("silent_timeout", func(t *testing.T) {
			resetGate(t)
			calls := 0
			release := RegisterGateDispatch(func(ctx context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
				calls++
				<-ctx.Done()
				return "", nil, ctx.Err()
			})
			t.Cleanup(release)
			NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

			states, err := routeValidationStateBatch(nil, 20*time.Millisecond)
			require.Nil(t, states)
			require.Equal(t, 1, calls)
			require.ErrorIs(t, err, context.DeadlineExceeded)
			ve, ok := errors.AsType[*ValidationStateError](err)
			require.True(t, ok)
			require.Equal(t, ValidationStateFailureCommand, ve.Kind)
			require.Equal(t, command, ve.Command)
		})

		t.Run("command_error", func(t *testing.T) {
			resetGate(t)
			cmdErr := errors.New("origin validation is not enabled")
			release := RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
				return "error", nil, cmdErr
			})
			t.Cleanup(release)
			NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

			states, err := RouteValidationStateBatch(nil)
			require.Nil(t, states)
			require.ErrorIs(t, err, cmdErr)
			ve, ok := errors.AsType[*ValidationStateError](err)
			require.True(t, ok)
			require.Equal(t, ValidationStateFailureCommand, ve.Kind)
			require.Equal(t, command, ve.Command)
		})
	})

	t.Run("dispatch_error_stops_on_first_chunk", func(t *testing.T) {
		resetGate(t)
		dispatchErr := errors.New("plugin connection closed")
		calls := 0
		release := RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
			calls++
			return "", nil, dispatchErr
		})
		t.Cleanup(release)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

		queries := make([]EligibilityQuery, EligibilityBatchMax+2)
		for i := range queries {
			queries[i] = EligibilityQuery{Route: r1, MsgID: uint64(i + 1)}
		}
		states, err := RouteValidationStateBatch(queries)
		require.Nil(t, states)
		require.ErrorIs(t, err, dispatchErr)
		require.Equal(t, 1, calls, "must stop on first failed chunk")
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureCommand, ve.Kind)
		require.Equal(t, command, ve.Command)
	})

	t.Run("timeout_bounds_each_chunk", func(t *testing.T) {
		resetGate(t)
		var observedRemaining time.Duration
		release := RegisterGateDispatch(func(ctx context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
			deadline, hasDeadline := ctx.Deadline()
			require.True(t, hasDeadline, "dispatch context must carry GateLookupTimeout deadline")
			observedRemaining = time.Until(deadline)
			return "", nil, context.DeadlineExceeded
		})
		t.Cleanup(release)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

		states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}})
		require.Nil(t, states)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Greater(t, observedRemaining, time.Duration(0))
		require.LessOrEqual(t, observedRemaining, GateLookupTimeout)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureCommand, ve.Kind)
		require.Equal(t, command, ve.Command)
	})

	t.Run("timeout_fires_on_silent_owner", func(t *testing.T) {
		resetGate(t)
		calls := 0
		release := RegisterGateDispatch(func(ctx context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
			calls++
			<-ctx.Done()
			return "", nil, ctx.Err()
		})
		t.Cleanup(release)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

		queries := make([]EligibilityQuery, EligibilityBatchMax+1)
		for i := range queries {
			queries[i] = EligibilityQuery{Route: r1, MsgID: uint64(i + 1)}
		}
		start := time.Now()
		states, err := routeValidationStateBatch(queries, 20*time.Millisecond)
		elapsed := time.Since(start)
		require.Nil(t, states)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, 1, calls, "must abort after first timed-out chunk")
		require.Less(t, elapsed, time.Second)
	})

	for _, badStatus := range []string{"pending", "error", ""} {
		t.Run("non_done_status_"+badStatus, func(t *testing.T) {
			resetGate(t)
			body, err := json.Marshal(EligibilityAnswer{States: []string{ValidationStateWordValid}})
			require.NoError(t, err)
			release := RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
				return badStatus, body, nil
			})
			t.Cleanup(release)
			NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

			states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}})
			require.Nil(t, states)
			require.Error(t, err)
			ve, ok := errors.AsType[*ValidationStateError](err)
			require.True(t, ok)
			require.Equal(t, ValidationStateFailureCommand, ve.Kind)
			require.Equal(t, command, ve.Command)
		})
	}

	t.Run("done_with_pending_flag", func(t *testing.T) {
		resetGate(t)
		body, err := json.Marshal(EligibilityAnswer{Pending: true})
		require.NoError(t, err)
		release := RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
			return gateStatusDone, body, nil
		})
		t.Cleanup(release)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

		states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}})
		require.Nil(t, states)
		require.Error(t, err)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureCommand, ve.Kind)
	})

	t.Run("short_and_over_count", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			states []string
		}{
			{name: "short", states: []string{ValidationStateWordValid}},
			{name: "empty", states: nil},
			{name: "over", states: []string{ValidationStateWordValid, ValidationStateWordInvalid, ValidationStateWordNotFound}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				resetGate(t)
				body, err := json.Marshal(EligibilityAnswer{States: tc.states})
				require.NoError(t, err)
				release := RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
					return gateStatusDone, body, nil
				})
				t.Cleanup(release)
				NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

				states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}, {Route: r2, MsgID: 2}})
				require.Nil(t, states)
				require.Error(t, err)
				ve, ok := errors.AsType[*ValidationStateError](err)
				require.True(t, ok)
				require.Equal(t, ValidationStateFailureCommand, ve.Kind)
			})
		}
	})

	t.Run("unknown_state_word", func(t *testing.T) {
		for _, badWord := range []string{"bogus", "", "VALID"} {
			t.Run("word_"+badWord, func(t *testing.T) {
				resetGate(t)
				body, err := json.Marshal(EligibilityAnswer{States: []string{ValidationStateWordValid, badWord}})
				require.NoError(t, err)
				release := RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
					return gateStatusDone, body, nil
				})
				t.Cleanup(release)
				NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

				states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}, {Route: r2, MsgID: 2}})
				require.Nil(t, states)
				require.Error(t, err)
				ve, ok := errors.AsType[*ValidationStateError](err)
				require.True(t, ok)
				require.Equal(t, ValidationStateFailureCommand, ve.Kind)
				require.Equal(t, r2, ve.Route)
			})
		}
	})

	t.Run("unavailable_entry_remote_and_second_chunk", func(t *testing.T) {
		resetGate(t)
		chunk := 0
		release := RegisterGateDispatch(func(_ context.Context, _ string, args ...string) (string, json.RawMessage, error) {
			chunk++
			var req EligibilityRequest
			require.NoError(t, json.Unmarshal([]byte(args[0]), &req))
			words := make([]string, len(req.Queries))
			for i := range words {
				words[i] = ValidationStateWordValid
			}
			if chunk == 2 {
				words[len(words)-1] = ValidationStateWordUnavailable
			}
			body, err := json.Marshal(EligibilityAnswer{States: words})
			require.NoError(t, err)
			return gateStatusDone, body, nil
		})
		t.Cleanup(release)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

		queries := make([]EligibilityQuery, EligibilityBatchMax+2)
		for i := range queries {
			queries[i] = EligibilityQuery{Route: r1, MsgID: uint64(i + 1)}
		}
		queries[len(queries)-1].Route = r2
		states, err := RouteValidationStateBatch(queries)
		require.Nil(t, states, "partial states from chunk 1 must not be returned when chunk 2 fails")
		require.Error(t, err)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureUnavailable, ve.Kind)
		require.Equal(t, r2, ve.Route)
	})

	t.Run("unavailable_entry_in_process", func(t *testing.T) {
		resetGate(t)
		RegisterValidationOwner(ValidationLookupConfig{
			Eligible: func(ValidationRoute, uint64) bool { return true },
			State: func(route ValidationRoute, _ uint64) (RouteValidationState, error) {
				if route == r1 {
					return ValidationStateValid, nil
				}
				return ValidationStateUnavailable, nil
			},
		})
		states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}, {Route: r2, MsgID: 2}})
		require.Nil(t, states)
		require.Error(t, err)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureUnavailable, ve.Kind)
		require.Equal(t, r2, ve.Route)
	})

	t.Run("stopped_store_refuser", func(t *testing.T) {
		resetGate(t)
		cause := errors.New("validation publication failed")
		stoppedErr := func() error {
			return &ValidationStateError{Kind: ValidationStateFailureStoreStopped, Cause: cause}
		}
		RegisterValidationOwner(ValidationLookupConfig{
			Eligible: func(ValidationRoute, uint64) bool { return false },
			Present:  func(ValidationRoute) bool { return false },
			State: func(ValidationRoute, uint64) (RouteValidationState, error) {
				return ValidationStateUnspecified, stoppedErr()
			},
			StateCheck: stoppedErr,
		})

		states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}})
		require.Nil(t, states)
		require.ErrorIs(t, err, cause)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureStoreStopped, ve.Kind)

		emptyStates, emptyErr := RouteValidationStateBatch(nil)
		require.Nil(t, emptyStates)
		require.ErrorIs(t, emptyErr, cause)
	})

	t.Run("unexpected_answers_on_state_response", func(t *testing.T) {
		resetGate(t)
		body, err := json.Marshal(EligibilityAnswer{
			Answers: []bool{true},
			States:  []string{ValidationStateWordValid},
		})
		require.NoError(t, err)
		release := RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
			return gateStatusDone, body, nil
		})
		t.Cleanup(release)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

		states, err := RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}})
		require.Nil(t, states)
		require.ErrorIs(t, err, errEligibilityAnswerUnexpectedVerdicts)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureCommand, ve.Kind)
	})

	t.Run("in_process_plain_error_wrapped", func(t *testing.T) {
		resetGate(t)
		checkErr := errors.New("state check boom")
		RegisterValidationOwner(ValidationLookupConfig{
			Eligible:   func(ValidationRoute, uint64) bool { return true },
			State:      func(ValidationRoute, uint64) (RouteValidationState, error) { return ValidationStateValid, nil },
			StateCheck: func() error { return checkErr },
		})
		states, err := RouteValidationStateBatch(nil)
		require.Nil(t, states)
		require.ErrorIs(t, err, checkErr)
		ve, ok := errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureCommand, ve.Kind)

		lookupErr := errors.New("state lookup boom")
		RegisterValidationOwner(ValidationLookupConfig{
			Eligible: func(ValidationRoute, uint64) bool { return true },
			State: func(ValidationRoute, uint64) (RouteValidationState, error) {
				return ValidationStateUnspecified, lookupErr
			},
		})
		states, err = RouteValidationStateBatch([]EligibilityQuery{{Route: r1, MsgID: 1}})
		require.Nil(t, states)
		require.ErrorIs(t, err, lookupErr)
		ve, ok = errors.AsType[*ValidationStateError](err)
		require.True(t, ok)
		require.Equal(t, ValidationStateFailureCommand, ve.Kind)
		require.Equal(t, r1, ve.Route)
	})

	t.Run("route_eligible_batch_fails_closed_on_state_query", func(t *testing.T) {
		resetGate(t)
		answers := []bool{true, true}
		RouteEligibleBatch([]EligibilityQuery{{Route: r1, MsgID: 1, State: true}, {Route: r2, MsgID: 2}}, answers)
		require.Equal(t, []bool{false, true}, answers)

		RegisterValidationOwner(ValidationLookupConfig{
			Eligible: func(ValidationRoute, uint64) bool { return true },
			Present:  func(ValidationRoute) bool { return true },
		})
		answers = []bool{true, true}
		RouteEligibleBatch([]EligibilityQuery{{Route: r1, MsgID: 1, State: true}, {Route: r2, MsgID: 2}}, answers)
		require.Equal(t, []bool{false, true}, answers)

		fsCalls := 0
		RegisterFlowSpecLookup(
			func(ValidationRoute, uint64) bool { fsCalls++; return true },
			func(ValidationRoute) bool { fsCalls++; return true },
			nil,
			nil,
		)
		t.Cleanup(func() { RegisterFlowSpecLookup(nil, nil, nil, nil) })
		fsRoute := ValidationRoute{
			Peer:   netip.MustParseAddr("192.0.2.1"),
			Family: family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec},
			NLRI:   "\x01\x18\xc0\x00\x02",
		}
		fsAnswers := []bool{true, true}
		RouteEligibleBatch([]EligibilityQuery{
			{Route: fsRoute, MsgID: 1, State: true},
			{Route: fsRoute, MsgID: 1, State: true, Present: true},
		}, fsAnswers)
		require.Equal(t, []bool{false, false}, fsAnswers)
		require.Zero(t, fsCalls, "FlowSpec lookup must not run for State:true queries")
	})

	t.Run("done_per_route_pending_and_not_validated_succeed_across_chunks", func(t *testing.T) {
		resetGate(t)
		cycle := []RouteValidationState{
			ValidationStateValid,
			ValidationStateInvalid,
			ValidationStateNotFound,
			ValidationStateNotValidated,
			ValidationStatePending,
		}
		calls := 0
		release := RegisterGateDispatch(func(_ context.Context, cmd string, args ...string) (string, json.RawMessage, error) {
			calls++
			require.Equal(t, command, cmd)
			require.Len(t, args, 1)
			var req EligibilityRequest
			require.NoError(t, json.Unmarshal([]byte(args[0]), &req))
			require.True(t, req.State, "every wire state request must carry state:true")
			for i := range req.Queries {
				require.True(t, req.Queries[i].State, "every wire query must carry state:true")
			}
			answer, err := AnswerEligibility(args[0],
				func(ValidationRoute, uint64) bool { return true },
				func(ValidationRoute) bool { return true },
				nil,
				EligibilityStateProvider{
					Lookup: func(_ ValidationRoute, msgID uint64) (RouteValidationState, error) {
						return cycle[(msgID-1)%uint64(len(cycle))], nil
					},
				},
			)
			require.NoError(t, err)
			data, err := json.Marshal(answer)
			require.NoError(t, err)
			return gateStatusDone, data, nil
		})
		t.Cleanup(release)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

		total := EligibilityBatchMax + 3
		queries := make([]EligibilityQuery, total)
		for i := range queries {
			queries[i] = EligibilityQuery{Route: r1, MsgID: uint64(i + 1)}
		}
		states, err := RouteValidationStateBatch(queries)
		require.NoError(t, err)
		require.Equal(t, 2, calls)
		require.Len(t, states, total)
		for i := range states {
			require.Equal(t, cycle[i%len(cycle)], states[i], "index %d", i)
		}
	})

	t.Run("answer_eligibility_rejects_mixed_or_missing_state_lookup", func(t *testing.T) {
		yes := func(ValidationRoute, uint64) bool { return true }
		no := func(ValidationRoute) bool { return false }
		validLookup := EligibilityStateProvider{
			Lookup: func(ValidationRoute, uint64) (RouteValidationState, error) {
				return ValidationStateValid, nil
			},
		}

		mixed, err := json.Marshal(EligibilityRequest{Queries: []EligibilityQuery{
			{Route: r1, MsgID: 1, State: true},
			{Route: r2, MsgID: 2},
		}})
		require.NoError(t, err)
		_, err = AnswerEligibility(string(mixed), yes, no, nil, validLookup)
		require.Error(t, err)

		bothFlags, err := json.Marshal(EligibilityRequest{Queries: []EligibilityQuery{
			{Route: r1, MsgID: 1, State: true, Present: true},
		}})
		require.NoError(t, err)
		_, err = AnswerEligibility(string(bothFlags), yes, no, nil, validLookup)
		require.Error(t, err)

		reqStateNonStateQuery, err := json.Marshal(EligibilityRequest{
			State:   true,
			Queries: []EligibilityQuery{{Route: r1, MsgID: 1}},
		})
		require.NoError(t, err)
		_, err = AnswerEligibility(string(reqStateNonStateQuery), yes, no, nil, validLookup)
		require.Error(t, err)

		reqStatePresentQuery, err := json.Marshal(EligibilityRequest{
			State:   true,
			Queries: []EligibilityQuery{{Route: r1, MsgID: 1, Present: true}},
		})
		require.NoError(t, err)
		_, err = AnswerEligibility(string(reqStatePresentQuery), yes, no, nil, validLookup)
		require.Error(t, err)

		stateOnly, err := json.Marshal(EligibilityRequest{Queries: []EligibilityQuery{
			{Route: r1, MsgID: 1, State: true},
		}})
		require.NoError(t, err)
		_, err = AnswerEligibility(string(stateOnly), yes, no, nil)
		require.Error(t, err)

		emptyState, err := json.Marshal(EligibilityRequest{State: true})
		require.NoError(t, err)
		_, err = AnswerEligibility(string(emptyState), yes, no, nil)
		require.Error(t, err)

		checkErr := errors.New("receive store stopped")
		_, err = AnswerEligibility(string(emptyState), yes, no, nil, EligibilityStateProvider{
			Lookup: validLookup.Lookup,
			Check:  func() error { return checkErr },
		})
		require.ErrorIs(t, err, checkErr)
	})
}

// TestLookupEligibilityRequestStatePaths proves LookupEligibilityRequest
// validates validation-state requests and responses identically on local and
// remote providers and rejects cross-talk between Answers and States.
//
// VALIDATES: LookupEligibilityRequest returns valid states for non-empty and
// empty State:true requests (local and remote), enforces local StateCheck on
// empty State:true requests, and refuses Pending+States, Pending+Answers,
// States count mismatches, unknown wire words, unexpected Answers on a state
// response, unexpected States on an eligibility response, and mixed request
// flags; askGateChunk also refuses unexpected States on an eligibility answer.
// PREVENTS: a malformed or mismatched wire answer from a remote gate owner
// being accepted silently by cold-read or state callers.
// Method: drive LookupEligibilityRequest and RouteEligibleBatch against local
// and fake-dispatch remote providers.
func TestLookupEligibilityRequestStatePaths(t *testing.T) {
	v4 := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}
	peer := netip.MustParseAddr("192.0.2.2")
	r1 := ValidationRoute{Peer: peer, PeerOwner: 201, ConnectionID: 21, Family: v4, Prefix: netip.MustParsePrefix("203.0.113.0/24")}
	r2 := ValidationRoute{Peer: peer, PeerOwner: 201, ConnectionID: 21, Family: v4, Prefix: netip.MustParsePrefix("198.51.100.0/24")}
	const command = "request test lookup eligibility"

	resetGate := func(t *testing.T) {
		t.Helper()
		t.Cleanup(func() { RegisterValidationLookup(nil, nil) })
		RegisterValidationLookup(nil, nil)
	}

	t.Run("local_valid_states_and_empty_state_check", func(t *testing.T) {
		resetGate(t)
		var checkErr error
		RegisterValidationOwner(ValidationLookupConfig{
			Eligible: func(ValidationRoute, uint64) bool { return true },
			Present:  func(ValidationRoute) bool { return true },
			State: func(route ValidationRoute, _ uint64) (RouteValidationState, error) {
				if route == r1 {
					return ValidationStateValid, nil
				}
				return ValidationStateNotFound, nil
			},
			StateCheck: func() error { return checkErr },
		})

		ans, err := LookupEligibilityRequest(t.Context(), EligibilityRequest{
			State: true,
			Queries: []EligibilityQuery{
				{Route: r1, MsgID: 1, State: true},
				{Route: r2, MsgID: 2, State: true},
			},
		})
		require.NoError(t, err)
		require.Empty(t, ans.Answers)
		require.Equal(t, []string{ValidationStateWordValid, ValidationStateWordNotFound}, ans.States)

		emptyAns, err := LookupEligibilityRequest(t.Context(), EligibilityRequest{State: true})
		require.NoError(t, err)
		require.Empty(t, emptyAns.Answers)
		require.Empty(t, emptyAns.States)

		checkErr = errors.New("origin validation is not enabled")
		_, err = LookupEligibilityRequest(t.Context(), EligibilityRequest{State: true})
		require.ErrorIs(t, err, checkErr)
	})

	t.Run("remote_valid_states_and_empty_state", func(t *testing.T) {
		resetGate(t)
		release := RegisterGateDispatch(func(_ context.Context, _ string, args ...string) (string, json.RawMessage, error) {
			answer, err := AnswerEligibility(args[0],
				func(ValidationRoute, uint64) bool { return true },
				func(ValidationRoute) bool { return false },
				nil,
				EligibilityStateProvider{
					Lookup: func(route ValidationRoute, _ uint64) (RouteValidationState, error) {
						if route == r1 {
							return ValidationStateInvalid, nil
						}
						return ValidationStatePending, nil
					},
				},
			)
			if err != nil {
				return "error", nil, err
			}
			data, err := json.Marshal(answer)
			return gateStatusDone, data, err
		})
		t.Cleanup(release)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

		ans, err := LookupEligibilityRequest(t.Context(), EligibilityRequest{
			State: true,
			Queries: []EligibilityQuery{
				{Route: r1, MsgID: 1, State: true},
				{Route: r2, MsgID: 2, State: true},
			},
		})
		require.NoError(t, err)
		require.Empty(t, ans.Answers)
		require.Equal(t, []string{ValidationStateWordInvalid, ValidationStateWordPending}, ans.States)

		emptyAns, err := LookupEligibilityRequest(t.Context(), EligibilityRequest{State: true})
		require.NoError(t, err)
		require.Empty(t, emptyAns.Answers)
		require.Empty(t, emptyAns.States)
	})

	t.Run("remote_refuses_malformed_answers", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			req    EligibilityRequest
			answer EligibilityAnswer
		}{
			{
				name:   "pending_with_states",
				req:    EligibilityRequest{State: true, Queries: []EligibilityQuery{{Route: r1, MsgID: 1, State: true}}},
				answer: EligibilityAnswer{Pending: true, States: []string{ValidationStateWordValid}},
			},
			{
				name:   "pending_with_answers",
				req:    EligibilityRequest{Queries: []EligibilityQuery{{Route: r1, MsgID: 1}}},
				answer: EligibilityAnswer{Pending: true, Answers: []bool{true}},
			},
			{
				name:   "state_count_short",
				req:    EligibilityRequest{State: true, Queries: []EligibilityQuery{{Route: r1, MsgID: 1, State: true}, {Route: r2, MsgID: 2, State: true}}},
				answer: EligibilityAnswer{States: []string{ValidationStateWordValid}},
			},
			{
				name:   "state_count_over",
				req:    EligibilityRequest{State: true, Queries: []EligibilityQuery{{Route: r1, MsgID: 1, State: true}}},
				answer: EligibilityAnswer{States: []string{ValidationStateWordValid, ValidationStateWordInvalid}},
			},
			{
				name:   "state_count_nonempty_for_empty_request",
				req:    EligibilityRequest{State: true},
				answer: EligibilityAnswer{States: []string{ValidationStateWordValid}},
			},
			{
				name:   "unknown_wire_word",
				req:    EligibilityRequest{State: true, Queries: []EligibilityQuery{{Route: r1, MsgID: 1, State: true}}},
				answer: EligibilityAnswer{States: []string{"bogus"}},
			},
			{
				name:   "unexpected_answers_on_state_response",
				req:    EligibilityRequest{State: true, Queries: []EligibilityQuery{{Route: r1, MsgID: 1, State: true}}},
				answer: EligibilityAnswer{Answers: []bool{true}, States: []string{ValidationStateWordValid}},
			},
			{
				name:   "unexpected_answers_on_empty_state_response",
				req:    EligibilityRequest{State: true},
				answer: EligibilityAnswer{Answers: []bool{true}},
			},
			{
				name:   "unexpected_states_on_eligibility_response",
				req:    EligibilityRequest{Queries: []EligibilityQuery{{Route: r1, MsgID: 1}}},
				answer: EligibilityAnswer{Answers: []bool{true}, States: []string{ValidationStateWordValid}},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				resetGate(t)
				body, err := json.Marshal(tc.answer)
				require.NoError(t, err)
				release := RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
					return gateStatusDone, body, nil
				})
				t.Cleanup(release)
				NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

				_, err = LookupEligibilityRequest(t.Context(), tc.req)
				require.Error(t, err)
			})
		}
	})

	t.Run("remote_eligibility_batch_refuses_unexpected_states", func(t *testing.T) {
		resetGate(t)
		body, err := json.Marshal(EligibilityAnswer{
			Answers: []bool{true},
			States:  []string{ValidationStateWordValid},
		})
		require.NoError(t, err)
		release := RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
			return gateStatusDone, body, nil
		})
		t.Cleanup(release)
		NoteValidationGate(ValidationGateState{Enabled: true, Command: command})

		answers := []bool{true}
		RouteEligibleBatch([]EligibilityQuery{{Route: r1, MsgID: 1}}, answers)
		require.Equal(t, []bool{false}, answers)
	})
}
