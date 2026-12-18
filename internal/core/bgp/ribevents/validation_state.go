// Design: docs/architecture/plugin/rib-storage-design.md -- RFC 6811 validation state queries over the receive gate
// Related: gate_remote.go -- EligibilityQuery, EligibilityAnswer, AnswerEligibility
// Related: validation.go -- validationProvider, RegisterValidationOwner, unservedValidation
package ribevents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// RouteValidationState is the RFC 6811 origin validation state of a received
// route answered by the receive gate. Zero is Unspecified and is never a valid
// answer.
type RouteValidationState uint8

const (
	// ValidationStateUnspecified is the invalid zero value.
	ValidationStateUnspecified RouteValidationState = iota
	// ValidationStateValid means the origin AS matches a covering VRP (RFC 6811).
	ValidationStateValid
	// ValidationStateInvalid means a covering VRP exists with no AS match (RFC 6811).
	ValidationStateInvalid
	// ValidationStateNotFound means no covering VRP exists (RFC 6811).
	ValidationStateNotFound
	// ValidationStateNotValidated means no decision arrived or the fail-open timeout promoted the route.
	ValidationStateNotValidated
	// ValidationStatePending means the route is awaiting validation in the receive store.
	ValidationStatePending
	// ValidationStateUnavailable means the receive store holds no installed or pending route of that generation or cannot judge it.
	ValidationStateUnavailable
)

// Wire vocabulary words for EligibilityAnswer.States.
// enumeration: gated by internal/component/bgp/config:TestRouteValidationWordsMatchTheYANGModel.
const (
	ValidationStateWordValid        = "valid"
	ValidationStateWordInvalid      = "invalid"
	ValidationStateWordNotFound     = "not-found"
	ValidationStateWordNotValidated = "not-validated"
	ValidationStateWordPending      = "pending"
	ValidationStateWordUnavailable  = "unavailable"
)

// parseRouteValidationState parses one wire word from EligibilityAnswer.States.
// Unknown words (including empty strings) return ValidationStateUnspecified and false.
func parseRouteValidationState(word string) (RouteValidationState, bool) {
	switch word {
	case ValidationStateWordValid:
		return ValidationStateValid, true
	case ValidationStateWordInvalid:
		return ValidationStateInvalid, true
	case ValidationStateWordNotFound:
		return ValidationStateNotFound, true
	case ValidationStateWordNotValidated:
		return ValidationStateNotValidated, true
	case ValidationStateWordPending:
		return ValidationStatePending, true
	case ValidationStateWordUnavailable:
		return ValidationStateUnavailable, true
	default:
		return ValidationStateUnspecified, false
	}
}

// wireWord returns the JSON wire string for s, or an error for Unspecified or
// any unrecognized value.
func (s RouteValidationState) wireWord() (string, error) {
	switch s {
	case ValidationStateValid:
		return ValidationStateWordValid, nil
	case ValidationStateInvalid:
		return ValidationStateWordInvalid, nil
	case ValidationStateNotFound:
		return ValidationStateWordNotFound, nil
	case ValidationStateNotValidated:
		return ValidationStateWordNotValidated, nil
	case ValidationStatePending:
		return ValidationStateWordPending, nil
	case ValidationStateUnavailable:
		return ValidationStateWordUnavailable, nil
	case ValidationStateUnspecified:
		return "", errors.New("route validation state is unspecified")
	default:
		return "", fmt.Errorf("unknown route validation state %d", s)
	}
}

// String returns a human-readable label for s. Callers MUST NOT compare String
// output; compare RouteValidationState values directly.
func (s RouteValidationState) String() string {
	switch s {
	case ValidationStateValid:
		return ValidationStateWordValid
	case ValidationStateInvalid:
		return ValidationStateWordInvalid
	case ValidationStateNotFound:
		return ValidationStateWordNotFound
	case ValidationStateNotValidated:
		return ValidationStateWordNotValidated
	case ValidationStatePending:
		return ValidationStateWordPending
	case ValidationStateUnavailable:
		return ValidationStateWordUnavailable
	case ValidationStateUnspecified:
		return "unspecified"
	default:
		return "unknown"
	}
}

// ValidationStateFailureKind classifies why RouteValidationStateBatch could not
// read RFC 6811 validation states from the receive gate. Zero is Unspecified.
type ValidationStateFailureKind uint8

const (
	// ValidationStateFailureUnspecified is the invalid zero value.
	ValidationStateFailureUnspecified ValidationStateFailureKind = iota
	// ValidationStateFailureDisabled means origin validation is not enabled.
	ValidationStateFailureDisabled
	// ValidationStateFailureStoreStopped means the receive store stopped after a terminal failure.
	ValidationStateFailureStoreStopped
	// ValidationStateFailureUnserved means validation is enabled in another process that serves no eligibility command.
	ValidationStateFailureUnserved
	// ValidationStateFailureCommand means the remote eligibility command failed, timed out, or returned an invalid answer.
	ValidationStateFailureCommand
	// ValidationStateFailureUnavailable means at least one queried route returned unavailable.
	ValidationStateFailureUnavailable
)

// ValidationStateError reports why RouteValidationStateBatch could not answer
// the RFC 6811 validation state of every queried route. Callers inspect Kind,
// Command, and Route to construct an operator refusal naming why and the fix.
type ValidationStateError struct {
	Kind    ValidationStateFailureKind
	Command string
	Route   ValidationRoute
	Cause   error
}

// Error returns a plain description of the validation state failure.
func (e *ValidationStateError) Error() string {
	var base string
	switch e.Kind {
	case ValidationStateFailureDisabled:
		base = "origin validation is not enabled"
	case ValidationStateFailureStoreStopped:
		base = "the receive store stopped"
	case ValidationStateFailureUnserved:
		base = "origin validation is enabled in another process that serves no eligibility command"
	case ValidationStateFailureCommand:
		if e.Command == "" {
			base = "the receive store did not return validation states"
		} else {
			base = "the receive store eligibility command " + e.Command + " did not return validation states"
		}
	case ValidationStateFailureUnavailable:
		base = "the receive store holds no validation state for the requested route generation"
	case ValidationStateFailureUnspecified:
		base = "validation state query failed"
	default:
		base = "validation state query failed"
	}
	if e.Cause == nil {
		return base
	}
	return base + ": " + e.Cause.Error()
}

// Unwrap returns the underlying failure cause.
func (e *ValidationStateError) Unwrap() error { return e.Cause }

// ValidationStateLookup reads the authoritative Adj-RIB-In RFC 6811 validation
// state for one received route. A zero msgID asks about the current route; a
// nonzero msgID MUST match its received UPDATE. Returning
// ValidationStateUnavailable means the store holds no matching route of that
// generation or cannot judge it. Returning a non-nil error means the store
// itself cannot answer (for example after failValidationOwner stopped it).
// Implementations MUST be safe for concurrent calls and MUST NOT emit events.
type ValidationStateLookup func(route ValidationRoute, msgID uint64) (RouteValidationState, error)

var (
	errValidationGateDisabled              = errors.New("no receive validation gate is enabled")
	errValidationGateUnserved              = errors.New("validation is enabled in another process whose owner serves no eligibility command")
	errValidationStateLookupMissing        = errors.New("the registered receive validation gate provides no validation state lookup")
	errNoGateDispatch                      = errors.New("this process registered no route to the engine's command dispatcher")
	errEligibilityAnswerPending            = errors.New("eligibility original source has not finished its required UPDATEs; retry the current query within its request context")
	errEligibilityAnswerUnexpectedVerdicts = errors.New("the eligibility command answered verdicts for a validation state query")
	errValidationStateUnavailable          = errors.New("the receive store holds no installed or pending route of that generation or cannot judge it")
	errStateQueryPresentSet                = errors.New("validation state query cannot set Present")
)

// RouteValidationStateBatch queries the receive gate for the RFC 6811
// validation state of each route in queries, returning states in query order.
// Unlike RouteEligibleBatch, it writes no default on error: any failure
// (disabled validation, stopped store, unserved remote gate, dispatch error,
// GateLookupTimeout expiration, non-done status, pending answer, short or
// mismatched count, unknown state word, or an unavailable entry) returns a nil
// slice and a *ValidationStateError on the first chunk that fails.
//
// A done answer whose per-route state is ValidationStatePending or
// ValidationStateNotValidated returns that typed state cleanly.
func RouteValidationStateBatch(queries []EligibilityQuery) ([]RouteValidationState, error) {
	return routeValidationStateBatch(queries, GateLookupTimeout)
}

// routeValidationStateBatch is RouteValidationStateBatch with its per-chunk
// timeout explicit so tests prove timeout enforcement without waiting
// GateLookupTimeout.
func routeValidationStateBatch(queries []EligibilityQuery, timeout time.Duration) ([]RouteValidationState, error) {
	provider := validationLookup.Load()
	if provider == nil {
		return nil, &ValidationStateError{
			Kind:  ValidationStateFailureDisabled,
			Cause: errValidationGateDisabled,
		}
	}
	if provider == unservedValidation {
		return nil, &ValidationStateError{
			Kind:  ValidationStateFailureUnserved,
			Cause: errValidationGateUnserved,
		}
	}
	for i := range queries {
		if queries[i].Present {
			return nil, &ValidationStateError{
				Kind:    ValidationStateFailureCommand,
				Command: provider.command,
				Route:   queries[i].Route,
				Cause:   errStateQueryPresentSet,
			}
		}
	}
	if provider.stateBatch == nil {
		return nil, &ValidationStateError{
			Kind:    ValidationStateFailureCommand,
			Command: provider.command,
			Cause:   errValidationStateLookupMissing,
		}
	}
	return provider.stateBatch(queries, timeout)
}

// wrapValidationStateError preserves an existing *ValidationStateError and
// wraps any other error as ValidationStateFailureCommand so
// RouteValidationStateBatch unconditionally returns *ValidationStateError on
// failure.
func wrapValidationStateError(command string, route ValidationRoute, err error) error {
	if _, ok := errors.AsType[*ValidationStateError](err); ok {
		return err
	}
	return &ValidationStateError{
		Kind:    ValidationStateFailureCommand,
		Command: command,
		Route:   route,
		Cause:   err,
	}
}

// answerStates is the state batch of a provider whose lookup runs in this
// process. It returns a nil slice on any error or unavailable route.
func (p *validationProvider) answerStates(queries []EligibilityQuery, _ time.Duration) ([]RouteValidationState, error) {
	if p.stateCheck != nil {
		if err := p.stateCheck(); err != nil {
			return nil, wrapValidationStateError(p.command, ValidationRoute{}, err)
		}
	}
	if p.state == nil {
		return nil, &ValidationStateError{
			Kind:    ValidationStateFailureCommand,
			Command: p.command,
			Cause:   errValidationStateLookupMissing,
		}
	}
	if len(queries) == 0 {
		return nil, nil
	}
	states := make([]RouteValidationState, len(queries))
	for i := range queries {
		st, err := p.state(queries[i].Route, queries[i].MsgID)
		if err != nil {
			return nil, wrapValidationStateError(p.command, queries[i].Route, err)
		}
		if st == ValidationStateUnavailable {
			return nil, &ValidationStateError{
				Kind:    ValidationStateFailureUnavailable,
				Command: p.command,
				Route:   queries[i].Route,
				Cause:   errValidationStateUnavailable,
			}
		}
		if _, wordErr := st.wireWord(); wordErr != nil {
			return nil, &ValidationStateError{
				Kind:    ValidationStateFailureCommand,
				Command: p.command,
				Route:   queries[i].Route,
				Cause:   wordErr,
			}
		}
		states[i] = st
	}
	return states, nil
}

// refuseUnservedStateBatch returns ValidationStateFailureUnserved when
// validation is enabled in another process that serves no eligibility command.
func refuseUnservedStateBatch([]EligibilityQuery, time.Duration) ([]RouteValidationState, error) {
	return nil, &ValidationStateError{
		Kind:  ValidationStateFailureUnserved,
		Cause: errValidationGateUnserved,
	}
}

// askGateStateOwner sends state queries to the gate owner's command in chunks
// bounded by EligibilityBatchMax, failing immediately on the first failed chunk
// without returning partial or default states.
func askGateStateOwner(command string, timeout time.Duration, queries []EligibilityQuery) ([]RouteValidationState, error) {
	dispatch := gateDispatch.Load()
	if dispatch == nil {
		return nil, &ValidationStateError{
			Kind:    ValidationStateFailureCommand,
			Command: command,
			Cause:   errNoGateDispatch,
		}
	}
	if len(queries) == 0 {
		if err := askGateStateChunk(*dispatch, command, timeout, nil, nil); err != nil {
			return nil, err
		}
		return nil, nil
	}
	out := make([]RouteValidationState, len(queries))
	chunkBuf := make([]EligibilityQuery, min(len(queries), EligibilityBatchMax))
	for start := 0; start < len(queries); start += EligibilityBatchMax {
		end := min(start+EligibilityBatchMax, len(queries))
		n := copy(chunkBuf, queries[start:end])
		for i := range n {
			chunkBuf[i].State = true
		}
		if err := askGateStateChunk(*dispatch, command, timeout, chunkBuf[:n], out[start:end]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// askGateStateChunk sends one bounded state chunk to command under timeout.
// On any error dst is discarded by the caller and no default is returned.
func askGateStateChunk(dispatch GateDispatch, command string, timeout time.Duration, queries []EligibilityQuery, dst []RouteValidationState) error {
	payload, err := json.Marshal(EligibilityRequest{Queries: queries, State: true})
	if err != nil {
		return &ValidationStateError{
			Kind:    ValidationStateFailureCommand,
			Command: command,
			Cause:   err,
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	status, data, err := dispatch(ctx, command, string(payload))
	if err != nil {
		return &ValidationStateError{
			Kind:    ValidationStateFailureCommand,
			Command: command,
			Cause:   err,
		}
	}
	if status != gateStatusDone {
		return &ValidationStateError{
			Kind:    ValidationStateFailureCommand,
			Command: command,
			Cause:   fmt.Errorf("the eligibility command answered status %q, want %q", status, gateStatusDone),
		}
	}
	var answer EligibilityAnswer
	if err := json.Unmarshal(data, &answer); err != nil {
		return &ValidationStateError{
			Kind:    ValidationStateFailureCommand,
			Command: command,
			Cause:   err,
		}
	}
	if answer.Pending {
		return &ValidationStateError{
			Kind:    ValidationStateFailureCommand,
			Command: command,
			Cause:   errEligibilityAnswerPending,
		}
	}
	if len(answer.Answers) != 0 {
		return &ValidationStateError{
			Kind:    ValidationStateFailureCommand,
			Command: command,
			Cause:   errEligibilityAnswerUnexpectedVerdicts,
		}
	}
	if len(answer.States) != len(queries) {
		return &ValidationStateError{
			Kind:    ValidationStateFailureCommand,
			Command: command,
			Cause:   fmt.Errorf("the eligibility command answered %d validation states for %d queries", len(answer.States), len(queries)),
		}
	}
	for i, word := range answer.States {
		st, ok := parseRouteValidationState(word)
		if !ok {
			return &ValidationStateError{
				Kind:    ValidationStateFailureCommand,
				Command: command,
				Route:   queries[i].Route,
				Cause:   fmt.Errorf("the eligibility command answered unknown validation state %q", word),
			}
		}
		if st == ValidationStateUnavailable {
			return &ValidationStateError{
				Kind:    ValidationStateFailureUnavailable,
				Command: command,
				Route:   queries[i].Route,
				Cause:   errValidationStateUnavailable,
			}
		}
		dst[i] = st
	}
	return nil
}

// classifyEligibilityRequest checks that input is either an eligibility request
// or a validation-state request, that State requests carry no non-state or
// Present queries, and that no query sets both State and Present.
func classifyEligibilityRequest(input EligibilityRequest) (wantState bool, err error) {
	wantState = input.State
	hasEligibility := false
	for i := range input.Queries {
		q := input.Queries[i]
		if q.State {
			if q.Present {
				return false, errors.New("eligibility query cannot set both state and present")
			}
			wantState = true
			continue
		}
		if input.State {
			if q.Present {
				return false, errors.New("eligibility query cannot set both state and present")
			}
			return false, errors.New("eligibility request cannot mix state queries with eligibility queries")
		}
		hasEligibility = true
	}
	if wantState {
		if hasEligibility {
			return false, errors.New("eligibility request cannot mix state queries with eligibility queries")
		}
	}
	return wantState, nil
}
