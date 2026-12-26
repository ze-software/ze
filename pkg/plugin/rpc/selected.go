// Design: docs/architecture/api/process-protocol.md -- selected-route output.
// Related: types.go -- StoredRoute remains the legacy retained-wire carrier.
package rpc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// MethodSelectRoutes submits one bounded destination batch and answers only
// after its final writer settles. Queue admission alone MUST NOT answer success.
const MethodSelectRoutes = "ze-plugin-engine:select-routes"

// SelectedRouteKind names the payload variant. Zero is never an admission.
// The numeric JSON values are part of the public plugin contract.
type SelectedRouteKind uint8

const (
	SelectedRouteUnspecified SelectedRouteKind = iota
	SelectedRouteReceived
	SelectedRouteOrigin
	SelectedRouteAbsent
)

// SelectedStaleLevel is the deciding owner's explicit stale treatment, whose
// authority is validated against the engine-issued received-source receipt.
type SelectedStaleLevel uint8

const (
	SelectedStaleUnspecified SelectedStaleLevel = iota
	SelectedFresh
	SelectedStale
	SelectedLLGR
)

// SelectedRoute is raw input, not forwarding authority. KeyNLRI is native
// advertisement framing with the source ADD-PATH identifier removed. The engine
// derives its registered semantic key; it MUST NOT project every family to IP.
// A received path's identifier, including zero, remains separate in Route.
// Route is absent only for SelectedRouteAbsent. Source and origin receipts are
// engine-issued handles; clients cannot name an owner or destination incarnation.
type SelectedRoute struct {
	Kind          SelectedRouteKind  `json:"kind"`
	Family        string             `json:"family"`
	KeyNLRI       []byte             `json:"key-nlri"`
	Revision      uint64             `json:"revision"`
	Route         *StoredRoute       `json:"route,omitempty"`
	SourceReceipt uint64             `json:"source-receipt,omitempty"`
	OriginReceipt uint64             `json:"origin-receipt,omitempty"`
	SourceAddPath bool               `json:"source-add-path,omitempty"`
	Retained      bool               `json:"retained,omitempty"`
	StaleLevel    SelectedStaleLevel `json:"stale-level,omitempty"`
	// FlowSpecRedirectRefused is the selecting owner's current authorization
	// projection. The engine accepts it only on a received FlowSpec selection
	// and strips the redirect action through its existing egress treatment.
	FlowSpecRedirectRefused bool `json:"flowspec-redirect-refused,omitempty"`
}

// SelectRoutesInput borrows its fields until SelectRoutes returns. The caller
// MUST leave them unchanged for that interval. DestinationSession is the exact
// InitialReplay token of the destination's UP, for live output as well as replay.
// Revisions increase per native key and admitted scope in one owner lifetime.
type SelectRoutesInput struct {
	NetworkInstance    string `json:"network-instance,omitempty"`
	Destination        string `json:"destination"`
	DestinationSession uint64 `json:"destination-session"`
	// Refresh asks the writer to readvertise eligible routes for an explicit
	// replay. It carries no session, origin, or export authority.
	Refresh bool `json:"refresh,omitempty"`
	// DeadlineMS is the absolute Unix-millisecond work bound. SDK calls derive
	// it from their context; a socket request MUST carry a positive deadline.
	DeadlineMS int64           `json:"deadline-ms,omitempty"`
	Routes     []SelectedRoute `json:"routes"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *SelectRoutesInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw SelectRoutesInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = SelectRoutesInput(decoded)
	return nil
}

// SelectedRouteOutcome is a final receipt. Zero and unknown values are refused.
type SelectedRouteOutcome uint8

const (
	SelectedOutcomeUnspecified SelectedRouteOutcome = iota
	SelectedWritten
	SelectedSuppressed
	SelectedAbsent
	SelectedStaleRevision
	SelectedUnchanged
	SelectedHeldBack
	SelectedRefused
)

// SelectedRefusal says why the writer could not announce a route to this peer.
// It accompanies SelectedRefused and no other outcome. The refusal is of the
// route itself, so sending the same route again is refused again.
type SelectedRefusal uint8

const (
	SelectedRefusalUnspecified SelectedRefusal = iota
	SelectedRefusalSize
	SelectedRefusalNextHop
	SelectedRefusalBuild
)

// String returns the human-readable cause of r.
func (r SelectedRefusal) String() string {
	switch r {
	case SelectedRefusalUnspecified:
		return wireUnspecified
	case SelectedRefusalSize:
		return "the route does not fit in the largest message this peer accepts"
	case SelectedRefusalNextHop:
		return "the route has no next hop this peer can use"
	case SelectedRefusalBuild:
		return "the attributes of the route cannot be encoded for this peer"
	default:
		// Wire values are open; unknown numeric causes render clearly.
		var tb textbuf.Buffer
		return tb.Str("unknown(").Uint(uint64(r)).Byte(')').String()
	}
}

// String returns the human-readable name of o.
func (o SelectedRouteOutcome) String() string {
	switch o {
	case SelectedOutcomeUnspecified:
		return wireUnspecified
	case SelectedWritten:
		return "written"
	case SelectedSuppressed:
		return "suppressed"
	case SelectedAbsent:
		return "absent"
	case SelectedStaleRevision:
		return "stale-revision"
	case SelectedUnchanged:
		return "unchanged"
	case SelectedHeldBack:
		return "held-back"
	case SelectedRefused:
		return "refused"
	default:
		// Wire values are open; unknown numeric outcomes render clearly.
		var tb textbuf.Buffer
		return tb.Str("unknown(").Uint(uint64(o)).Byte(')').String()
	}
}

// SelectedRouteResult echoes one requested identity and revision. CurrentRevision
// is the final writer's stream frontier, not a sent-event or source message ID.
// Unchanged confirms that a selected origin or received route remains installed
// at this revision without another announcement, and with no sent event for it.
// Suppressed and Absent confirm retirement. Refused confirms it too, for a route
// this peer cannot be sent: Refusal says why, and the request MUST NOT be retried.
type SelectedRouteResult struct {
	Family          string               `json:"family"`
	KeyNLRI         []byte               `json:"key-nlri"`
	Revision        uint64               `json:"revision"`
	CurrentRevision uint64               `json:"current-revision"`
	Outcome         SelectedRouteOutcome `json:"outcome"`
	Refusal         SelectedRefusal      `json:"refusal,omitempty"`
}

// SelectRoutesOutput contains exactly one ordered final receipt per request,
// or no receipt and the FailureCause that says why.
type SelectRoutesOutput struct {
	Results      []SelectedRouteResult `json:"results"`
	FailureCause SelectedFailureCause  `json:"failure-cause,omitempty"`
}

// Err answers the failure of a validated output: ErrSelectedSessionEnded for a
// destination session that has ended, and nil for a complete set of receipts.
func (out *SelectRoutesOutput) Err() error { return out.FailureCause.err() }

// Validate checks result completeness on both transports. An empty/missing
// result never means that a requested write or retirement completed. A typed
// failure cause is valid without receipts; Err then reports it.
func (out *SelectRoutesOutput) Validate(input SelectRoutesInput) error {
	if out == nil {
		return errors.New("select-routes: final result is missing")
	}
	ended, err := out.FailureCause.sessionEnded()
	if err != nil {
		return fmt.Errorf("select-routes: %w", err)
	}
	if ended {
		if len(out.Results) != 0 {
			return errors.New("select-routes: an ended session cannot return route receipts")
		}
		return nil
	}
	if len(out.Results) != len(input.Routes) {
		return fmt.Errorf("select-routes: got %d final results for %d routes", len(out.Results), len(input.Routes))
	}
	for i := range input.Routes {
		want, got := &input.Routes[i], &out.Results[i]
		if got.Family != want.Family {
			return fmt.Errorf("select-routes: result %d has a different family", i)
		}
		if !bytes.Equal(got.KeyNLRI, want.KeyNLRI) {
			return fmt.Errorf("select-routes: result %d has a different native key", i)
		}
		if got.Revision != want.Revision {
			return fmt.Errorf("select-routes: result %d has a different requested revision", i)
		}
		if got.Revision == 0 {
			return fmt.Errorf("select-routes: result %d has no selected revision", i)
		}
		if err := selectedResultRevision(got, want.Kind, input.Refresh); err != nil {
			return fmt.Errorf("select-routes: result %d: %w", i, err)
		}
	}
	return nil
}

func selectedResultRevision(result *SelectedRouteResult, kind SelectedRouteKind, refresh bool) error {
	if result.Outcome != SelectedRefused {
		if result.Refusal != SelectedRefusalUnspecified {
			return errors.New("only a refused route carries a refusal")
		}
	}
	// The result is open plugin/engine wire input; unknown values fail closed.
	switch result.Outcome {
	case SelectedRefused:
		if kind == SelectedRouteAbsent {
			return errors.New("absence cannot complete as refused")
		}
		if result.Refusal == SelectedRefusalUnspecified {
			return errors.New("a refused route names no cause")
		}
		if result.Refusal > SelectedRefusalBuild {
			return fmt.Errorf("refusal %d is unknown", result.Refusal)
		}
	case SelectedWritten:
		if kind == SelectedRouteAbsent {
			return errors.New("absence cannot complete as an announcement")
		}
	case SelectedUnchanged:
		if refresh {
			return errors.New("refresh cannot complete as unchanged")
		}
		if kind == SelectedRouteAbsent {
			return errors.New("absence cannot complete as unchanged")
		}
	case SelectedHeldBack:
		if kind == SelectedRouteAbsent {
			return errors.New("absence cannot complete as held back")
		}
	case SelectedSuppressed:
		if kind == SelectedRouteAbsent {
			return errors.New("an absence requires a retirement receipt")
		}
	case SelectedAbsent:
		if kind != SelectedRouteAbsent {
			return errors.New("only an absence can complete as absent")
		}
	case SelectedStaleRevision:
		if result.CurrentRevision < result.Revision {
			return errors.New("stale result has an older current revision")
		}
		return nil
	case SelectedOutcomeUnspecified:
		return errors.New("final outcome is unspecified")
	default:
		return fmt.Errorf("final outcome %d is unknown", result.Outcome)
	}
	if result.CurrentRevision != result.Revision {
		return errors.New("completed result has a different current revision")
	}
	return nil
}

// SelectRoutesFrameSize measures the actual JSON envelope with the widest RPC
// correlation ID. Batch producers MUST keep this at or below MaxMessageSize;
// route count alone cannot bound hex/base64 payloads or escaped family names.
func SelectRoutesFrameSize(input SelectRoutesInput) (int, error) {
	encoded, err := json.Marshal(input)
	if err != nil {
		return 0, err
	}
	return idPrefixMax + len(MethodSelectRoutes) + 1 + len(encoded), nil
}

// SelectRoutesExchangeSize bounds both frames before a batch can be applied.
// A selected absence's result is larger than its request. The answer reserves
// the widest current revision, even when a stale request has a smaller one;
// the request reserves the absolute deadline the SDK adds before sending.
func SelectRoutesExchangeSize(input SelectRoutesInput) (int, error) {
	request, response, err := SelectRoutesExchangeSizes(input)
	if err != nil {
		return 0, err
	}
	return max(request, response), nil
}

// SelectRoutesExchangeSizes measures both complete frames under the same
// widest deadline, correlation identity and response rules as final admission.
// An empty nonnil Routes slice supplies a batch producer's array-envelope base.
func SelectRoutesExchangeSizes(input SelectRoutesInput) (int, int, error) {
	input.DeadlineMS = math.MaxInt64
	request, err := SelectRoutesFrameSize(input)
	if err != nil {
		return 0, 0, err
	}
	output := SelectRoutesOutput{Results: make([]SelectedRouteResult, len(input.Routes))}
	for i, route := range input.Routes {
		output.Results[i] = selectedRouteWidestResult(route)
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		return 0, 0, err
	}
	response := idPrefixMax + len("ok ") + len(encoded)
	return request, response, nil
}

// SelectRoutesItemSizes measures one array member without its comma or frame.
// Producers can cache immutable item sizes and add the exact empty envelope;
// they MUST reserve the widest requested revision before caching a size that
// will be reused for later revisions.
func SelectRoutesItemSizes(route SelectedRoute) (int, int, error) {
	request, err := json.Marshal(route)
	if err != nil {
		return 0, 0, err
	}
	response, err := json.Marshal(selectedRouteWidestResult(route))
	if err != nil {
		return 0, 0, err
	}
	return len(request), len(response), nil
}

func selectedRouteWidestResult(route SelectedRoute) SelectedRouteResult {
	return SelectedRouteResult{Family: route.Family, KeyNLRI: route.KeyNLRI,
		Revision: route.Revision, CurrentRevision: math.MaxUint64, Outcome: SelectedRefused, Refusal: SelectedRefusalBuild}
}
