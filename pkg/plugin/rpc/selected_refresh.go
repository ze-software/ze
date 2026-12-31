// Design: docs/architecture/api/process-protocol.md -- selected refresh markers.
// Related: selected.go -- the same authenticated destination output stream.
package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const MethodSelectRefresh = "ze-plugin-engine:select-refresh"

// SelectedRefreshAction is open protocol input. Normal refresh requests are
// deliberately absent: this operation brackets the selecting owner's output.
type SelectedRefreshAction uint8

const (
	SelectedRefreshUnspecified SelectedRefreshAction = iota
	SelectedRefreshBegin
	SelectedRefreshEnd
)

// SelectRefreshInput narrows the captured destination; none of these fields
// grants authority. The engine authenticates the caller and the exact peer.
type SelectRefreshInput struct {
	NetworkInstance    string                `json:"network-instance,omitempty"`
	Destination        string                `json:"destination"`
	PeerOwner          uint64                `json:"peer-owner"`
	DestinationSession uint64                `json:"destination-session"`
	Family             string                `json:"family"`
	Action             SelectedRefreshAction `json:"action"`
	DeadlineMS         int64                 `json:"deadline-ms"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *SelectRefreshInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw SelectRefreshInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = SelectRefreshInput(decoded)
	return nil
}

func (input SelectRefreshInput) Validate(now time.Time) error {
	if err := ValidateNetworkInstance(input.NetworkInstance); err != nil {
		return err
	}
	if input.Destination == "" {
		return errors.New("select-refresh destination is missing; preserve the original peer address")
	}
	if len(input.Destination) > 128 {
		return errors.New("select-refresh destination is too long; preserve the original peer address")
	}
	if input.PeerOwner == 0 {
		return errors.New("select-refresh peer owner is zero; preserve the original peer-owner")
	}
	if input.DestinationSession == 0 {
		return errors.New("select-refresh destination session is zero; preserve the original UP or refresh token")
	}
	if input.Family == "" {
		return errors.New("select-refresh family is missing; name one negotiated family")
	}
	if len(input.Family) > 64 {
		return errors.New("select-refresh family is too long; use its registered family name")
	}
	switch input.Action {
	case SelectedRefreshBegin, SelectedRefreshEnd:
	case SelectedRefreshUnspecified:
		return errors.New("select-refresh action is missing; choose begin or end")
	default:
		return errors.New("select-refresh action is unknown; choose begin or end")
	}
	if input.DeadlineMS <= now.UnixMilli() {
		return errors.New("select-refresh deadline expired; retry with a live deadline")
	}
	if input.DeadlineMS > now.Add(CancellableRequestTimeout).UnixMilli() {
		return errors.New("select-refresh deadline exceeds thirty seconds; use a bounded request")
	}
	return nil
}

// SelectedRefreshOutcome explicitly distinguishes a final write from the two
// markers that are never written. Neither zero nor nil means success.
type SelectedRefreshOutcome uint8

const (
	SelectedRefreshOutcomeUnspecified SelectedRefreshOutcome = iota
	SelectedRefreshWritten
	// SelectedRefreshNotNegotiated: the session has the family without
	// enhanced markers. The caller still replays its routes.
	SelectedRefreshNotNegotiated
	// SelectedRefreshFamilyNotNegotiated: the session does not have the family,
	// and never will. The caller MUST drop the whole refresh: no route, no End
	// and no retry.
	SelectedRefreshFamilyNotNegotiated
)

// SelectRefreshOutput echoes the entire requested marker identity. Written
// MUST follow final socket completion; queue admission MUST NOT produce it.
// A FailureCause replaces the outcome and leaves it unspecified.
type SelectRefreshOutput struct {
	NetworkInstance    string                 `json:"network-instance,omitempty"`
	Destination        string                 `json:"destination"`
	PeerOwner          uint64                 `json:"peer-owner"`
	DestinationSession uint64                 `json:"destination-session"`
	Family             string                 `json:"family"`
	Action             SelectedRefreshAction  `json:"action"`
	Outcome            SelectedRefreshOutcome `json:"outcome"`
	FailureCause       SelectedFailureCause   `json:"failure-cause,omitempty"`
	// LastUpdateID is set by a written Begin. It is the message ID of the last UPDATE
	// with a sent event that left on that connection before the BoRR, and that was not
	// written for select-routes. The caller has the receipt of each route it selected,
	// so UpdateRouteOutput.LastUpdateID can name a later UPDATE than this. The caller
	// MUST apply that event before it reads routes that it learns from sent events.
	// Zero says that no such UPDATE left, or that no BoRR did.
	LastUpdateID uint64 `json:"last-update-id,omitempty"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (output *SelectRefreshOutput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw SelectRefreshOutput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*output = SelectRefreshOutput(decoded)
	return nil
}

// Err answers the failure of a validated output: ErrSelectedSessionEnded for a
// destination session that has ended, ErrEndOfRIBNotSent for a begin that came
// before the End-of-RIB of its family, and nil for a final marker outcome.
func (output *SelectRefreshOutput) Err() error { return output.FailureCause.err() }

func (output *SelectRefreshOutput) Validate(input SelectRefreshInput) error {
	if output == nil {
		return errors.New("select-refresh final receipt is missing; reconcile the captured destination")
	}
	if output.NetworkInstance != input.NetworkInstance {
		return errors.New("select-refresh receipt names another network-instance; reconcile the captured destination")
	}
	if output.Destination != input.Destination {
		return errors.New("select-refresh receipt names another destination; reconcile the captured destination")
	}
	if output.PeerOwner != input.PeerOwner {
		return errors.New("select-refresh receipt names another peer owner; reconcile the captured destination")
	}
	if output.DestinationSession != input.DestinationSession {
		return errors.New("select-refresh receipt names another session; reconcile the captured destination")
	}
	if output.Family != input.Family {
		return errors.New("select-refresh receipt names another family; reconcile the requested family")
	}
	if output.Action != input.Action {
		return errors.New("select-refresh receipt names another action; reconcile the requested marker")
	}
	switch output.Action {
	case SelectedRefreshBegin, SelectedRefreshEnd:
	case SelectedRefreshUnspecified:
		return errors.New("select-refresh receipt has no action; request a complete receipt")
	default:
		return errors.New("select-refresh receipt has an unknown action; request a complete receipt")
	}
	refused, err := output.FailureCause.replacesMarker(output.Action)
	if err != nil {
		return fmt.Errorf("select-refresh receipt: %w", err)
	}
	if refused {
		if output.Outcome != SelectedRefreshOutcomeUnspecified {
			return errors.New("select-refresh receipt names both a failure cause and a marker outcome; request a complete receipt")
		}
		return nil
	}
	switch output.Outcome {
	case SelectedRefreshWritten, SelectedRefreshNotNegotiated, SelectedRefreshFamilyNotNegotiated:
		return nil
	case SelectedRefreshOutcomeUnspecified:
		return errors.New("select-refresh receipt has no outcome; request a complete receipt")
	default:
		return errors.New("select-refresh receipt has an unknown outcome; request a complete receipt")
	}
}

// SelectRefreshCallContext uses the selected stream's existing deadline clamp.
// The caller MUST cancel after remote cancellation and final completion join.
func SelectRefreshCallContext(ctx context.Context, input *SelectRefreshInput) (context.Context, context.CancelFunc) {
	envelope := SelectRoutesInput{DeadlineMS: input.DeadlineMS}
	work, cancel := SelectedCallContext(ctx, &envelope)
	input.DeadlineMS = envelope.DeadlineMS
	return work, cancel
}
