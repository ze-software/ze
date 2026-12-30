// Design: docs/architecture/api/process-protocol.md -- selected-output failure cause.
// Related: selected.go, selected_refresh.go -- the two outputs that carry it.
// Related: update_route_result.go -- ErrTargetSessionRetired, the update-route counterpart.
package rpc

import (
	"errors"
	"fmt"
)

// SelectedFailureCause classifies a selected call the engine answered without a
// receipt. Zero means the output carries receipts and no failure.
// The numeric JSON values are part of the public plugin contract.
type SelectedFailureCause uint8

const (
	SelectedFailureUnspecified SelectedFailureCause = iota
	// SelectedFailureSessionEnded is set only when the engine found no
	// established session for the requested destination and session token, or
	// when that session lost its connection to a failed write. Its Adj-RIB-Out
	// ended with it, along with whatever part of the request was written
	// before, so the caller owes it nothing more.
	SelectedFailureSessionEnded
	// SelectedFailureEndOfRIBNotSent is set only on a select-refresh begin that
	// the engine refused because the End-of-RIB of the family has not left on
	// this session yet. Nothing was sent, and the same begin is accepted later.
	SelectedFailureEndOfRIBNotSent
)

// ErrSelectedSessionEnded is the engine's refusal of a selected call whose
// captured destination session has ended. It answers
// errors.Is(err, ErrTargetSessionRetired) too, but that wider error is not
// enough to stop using a destination: the engine also returns it when a reload
// changed the publication of a session that is still established.
var ErrSelectedSessionEnded = fmt.Errorf("the selected destination session has ended: %w", ErrTargetSessionRetired)

var errSelectedFailureUnknown = errors.New("failure cause is unknown, so the outcome stays unknown to the caller")

// sessionEnded answers whether the cause replaces the receipts. The value is
// open engine wire input, so an unknown cause is refused, and so is a cause that
// belongs to a refresh begin alone (replacesMarker accepts it there).
func (cause SelectedFailureCause) sessionEnded() (bool, error) {
	switch cause {
	case SelectedFailureUnspecified:
		return false, nil
	case SelectedFailureSessionEnded:
		return true, nil
	case SelectedFailureEndOfRIBNotSent:
		return false, errors.New("only a refresh begin can be refused before the End-of-RIB")
	default: // The set is open: a newer engine can send another cause.
		return false, errSelectedFailureUnknown
	}
}

// replacesMarker answers whether the cause replaces the outcome of one marker.
// It refuses the same causes as sessionEnded, except the one of a begin.
func (cause SelectedFailureCause) replacesMarker(action SelectedRefreshAction) (bool, error) {
	if cause != SelectedFailureEndOfRIBNotSent {
		return cause.sessionEnded()
	}
	if action != SelectedRefreshBegin {
		return cause.sessionEnded()
	}
	return true, nil
}

// err answers the failure a validated cause names, and nil for none.
func (cause SelectedFailureCause) err() error {
	switch cause {
	case SelectedFailureSessionEnded:
		return ErrSelectedSessionEnded
	case SelectedFailureEndOfRIBNotSent:
		return ErrEndOfRIBNotSent
	case SelectedFailureUnspecified:
		return nil
	default: // The set is open. Validate refuses such an output before this is read.
		return errSelectedFailureUnknown
	}
}
