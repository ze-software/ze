// Design: docs/architecture/plugin/rib-storage-design.md -- validation eligibility between receive stores
// RFC: standards/rfc/short/draft-ietf-sidrops-aspa-verification.md -- Section 5.7 retained ineligible routes
// Related: validation_state.go -- ValidationStateLookup, RouteValidationStateBatch
package ribevents

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ValidationRoute identifies a received path without its attribute bytes.
type ValidationRoute struct {
	// NetworkInstance is empty for the default network instance and holds the
	// 1..15-byte VRF label for a named network instance.
	NetworkInstance string
	Peer            netip.Addr
	// PeerOwner is the original stable engine Peer identity. Zero is
	// unrecorded provenance; exact lookups MUST NOT infer it from Peer.
	PeerOwner uint64
	// ConnectionID names the original received physical connection. Zero is
	// unrecorded; consumers MUST NOT infer it from a current peer.
	ConnectionID uint64
	Family       family.Family
	Prefix       netip.Prefix
	PathID       uint32
	// NLRI is the full native wire encoding for a non-CIDR route, without
	// ADD-PATH. FlowSpec uses FlowSpecKey's shortest length encoding.
	// A string keeps the key comparable and owns its bytes.
	NLRI string
}

// validationRouteJSON is ValidationRoute as a plugin-process subscriber of
// ValidationChange receives it: kebab-case keys, and the NLRI as hex, because
// JSON replaces bytes that are not valid UTF-8 and a FlowSpec key is binary.
type validationRouteJSON struct {
	NetworkInstance string        `json:"network-instance,omitempty"`
	Peer            netip.Addr    `json:"peer-address"`
	PeerOwner       uint64        `json:"peer-owner"`
	ConnectionID    uint64        `json:"connection-id,string"`
	Family          family.Family `json:"family"`
	Prefix          netip.Prefix  `json:"prefix"`
	PathID          uint32        `json:"path-id"`
	NLRI            string        `json:"nlri,omitempty"`
}

var validationRouteJSONFixed = validationRouteJSONFixedSize()

func validationRouteJSONFixedSize() int {
	// Unkeyed and nonempty on purpose: a schema addition MUST update the byte
	// bound before compilation succeeds. Keep the optional NetworkInstance and
	// NLRI keys present.
	probe := validationRouteJSON{"x", netip.Addr{}, math.MaxUint64, math.MaxUint64, family.IPv4Unicast, netip.Prefix{}, math.MaxUint32, "x"}
	encoded, err := json.Marshal(probe)
	if err != nil {
		panic("BUG: validation route size probe is not encodable")
	}
	return len(encoded)
}

// JSONSizeBound is an allocation-free upper bound on MarshalJSON, saturated
// at the RPC ceiling plus one. It is a fit proof, never a refusal. Peer and
// prefix text need at most 46 and 49 ASCII bytes excluding a peer's zone;
// arbitrary zone, family, and network-instance names may need six bytes per
// source byte. Native NLRI is hex, exactly twice its source width. The probe
// includes maximum PathID and both original identity fields.
// The receiver MUST be non-nil.
func (r *ValidationRoute) JSONSizeBound() int {
	bound := validationRouteJSONFixed + 46 + 49
	for _, value := range [...]string{r.NetworkInstance, r.Peer.Zone(), r.Family.String()} {
		if len(value) > (rpc.MaxMessageSize-bound)/6 {
			return rpc.MaxMessageSize + 1
		}
		bound += 6 * len(value)
	}
	if len(r.NLRI) > (rpc.MaxMessageSize-bound)/2 {
		return rpc.MaxMessageSize + 1
	}
	return bound + 2*len(r.NLRI)
}

// MarshalJSON writes the route in the form validationRouteJSON names. A
// network-instance longer than networkinstance.MaxNameLen (15 bytes) is
// refused before serialization.
func (r ValidationRoute) MarshalJSON() ([]byte, error) {
	inst := normalizeNetworkInstance(r.NetworkInstance)
	if len(inst) > networkinstance.MaxNameLen {
		return nil, fmt.Errorf("ribevents: validation route network-instance %q exceeds %d bytes", inst, networkinstance.MaxNameLen)
	}
	return json.Marshal(validationRouteJSON{
		NetworkInstance: inst,
		Peer:            r.Peer,
		PeerOwner:       r.PeerOwner,
		ConnectionID:    r.ConnectionID,
		Family:          r.Family,
		Prefix:          r.Prefix,
		PathID:          r.PathID,
		NLRI:            hex.EncodeToString([]byte(r.NLRI)),
	})
}

// UnmarshalJSON reads the form MarshalJSON writes. An nlri that is not hex or
// a network-instance exceeding networkinstance.MaxNameLen refuses the route,
// so a decoder never invents a key; r changes only on success.
func (r *ValidationRoute) UnmarshalJSON(data []byte) error {
	var wire validationRouteJSON
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	inst := normalizeNetworkInstance(wire.NetworkInstance)
	if len(inst) > networkinstance.MaxNameLen {
		return fmt.Errorf("ribevents: validation route network-instance %q exceeds %d bytes", inst, networkinstance.MaxNameLen)
	}
	nlri, err := hex.DecodeString(wire.NLRI)
	if err != nil {
		return err
	}
	*r = ValidationRoute{
		NetworkInstance: inst,
		Peer:            wire.Peer,
		PeerOwner:       wire.PeerOwner,
		ConnectionID:    wire.ConnectionID,
		Family:          wire.Family,
		Prefix:          wire.Prefix,
		PathID:          wire.PathID,
		NLRI:            string(nlri),
	}
	return nil
}

// ValidationLookup reads the authoritative Adj-RIB-In eligibility. A zero msgID
// asks about the current route; a nonzero msgID MUST match its received UPDATE.
// Implementations MUST be safe for concurrent calls and MUST NOT emit events.
type ValidationLookup func(route ValidationRoute, msgID uint64) bool

// ValidationLookupConfig holds the callbacks a receive-gate owner registers
// with RegisterValidationOwner.
type ValidationLookupConfig struct {
	Eligible ValidationLookup
	Present  func(ValidationRoute) bool
	Progress EligibilityProgress
	State    ValidationStateLookup
	// StateCheck runs before answering a validation-state batch (including an
	// empty batch) so a stopped or disabled store reports its error even when
	// no route queries were supplied.
	StateCheck func() error
}

type validationProvider struct {
	progress   EligibilityProgress
	command    string
	eligible   ValidationLookup
	present    func(ValidationRoute) bool
	state      ValidationStateLookup
	stateCheck func() error
	// batch answers many queries at once. It MUST write every answer.
	batch func(queries []EligibilityQuery, answers []bool)
	// stateBatch answers RFC 6811 validation states for queries without writing
	// defaults on failure.
	stateBatch func(queries []EligibilityQuery, timeout time.Duration) ([]RouteValidationState, error)
	// announced marks a provider NoteValidationGate installed from an
	// announcement, as opposed to one the gate's owner registered here.
	announced bool
}

var validationLookup atomic.Pointer[validationProvider]

// RegisterValidationOwner installs the receive gate with its full callback set
// (eligibility, presence, causal progress, and RFC 6811 validation state).
// Passing a nil Eligible unregisters the gate.
func RegisterValidationOwner(cfg ValidationLookupConfig) {
	if cfg.Eligible == nil {
		validationLookup.Store(nil)
		return
	}
	provider := &validationProvider{
		eligible:   cfg.Eligible,
		present:    cfg.Present,
		progress:   cfg.Progress,
		state:      cfg.State,
		stateCheck: cfg.StateCheck,
	}
	provider.batch = provider.answerEach
	provider.stateBatch = provider.answerStates
	validationLookup.Store(provider)
}

// RegisterValidationLookup installs the receive gate before peer events start.
// The owner MUST unregister with nil after stopping event delivery.
func RegisterValidationLookup(fn ValidationLookup, present func(ValidationRoute) bool, progress ...EligibilityProgress) {
	cfg := ValidationLookupConfig{Eligible: fn, Present: present}
	if len(progress) > 0 {
		cfg.Progress = progress[0]
	}
	RegisterValidationOwner(cfg)
}

// answerEach is the batch of a provider whose lookup runs in this process.
// Queries with State set fail closed here, matching the remote path; callers
// wanting RFC 6811 states MUST use RouteValidationStateBatch.
func (p *validationProvider) answerEach(queries []EligibilityQuery, answers []bool) {
	for i := range queries {
		if queries[i].State {
			answers[i] = false
			continue
		}
		if queries[i].Present {
			answers[i] = p.present != nil && p.present(queries[i].Route)
			continue
		}
		answers[i] = p.eligible(queries[i].Route, queries[i].MsgID)
	}
}

// gateLogger reports a receive gate this process cannot reach.
var gateLogger = slogutil.LazyLoggerWithDesc("bgp.ribevents", "BGP RIB event payload validation")

// unservedValidation is the provider a process holds when the receive gate's
// owner enabled validation in another process: the lookup function lives
// there, so nothing here can answer it. It refuses every route (fail closed),
// because answering eligible would forward and select routes RPKI and ASPA
// never judged, with no error anywhere. The first refusal is logged, so an
// operator learns why nothing is advertised.
var unservedValidation = &validationProvider{
	eligible:   refuseUnservedRoute,
	present:    func(ValidationRoute) bool { return false },
	batch:      refuseUnservedBatch,
	stateBatch: refuseUnservedStateBatch,
	announced:  true,
}

// refuseUnservedBatch refuses every query, as refuseUnservedRoute does.
func refuseUnservedBatch(queries []EligibilityQuery, answers []bool) {
	for i := range queries {
		if queries[i].State {
			answers[i] = false
			continue
		}
		if queries[i].Present {
			answers[i] = false
			continue
		}
		answers[i] = refuseUnservedRoute(queries[i].Route, queries[i].MsgID)
	}
}

// unservedRefusalLogged makes refuseUnservedRoute log once per unserved period.
var unservedRefusalLogged atomic.Bool

func refuseUnservedRoute(route ValidationRoute, _ uint64) bool {
	if unservedRefusalLogged.CompareAndSwap(false, true) {
		gateLogger().Error("route refused: the receive validation gate is enabled in another process and cannot be read from this one",
			"peer", route.Peer, "family", route.Family.String(), "prefix", route.Prefix,
			"fix", "run bgp-adj-rib-in internal (in the daemon), where its eligibility lookup is reachable")
	}
	return false
}

// EventValidationGate announces the receive gate's state. The gate's owner
// emits it whenever validation is enabled or disabled, on both transports, so
// every process that reads RouteEligible learns that a gate exists even when
// the lookup function itself lives in another process.
const EventValidationGate = "validation-gate"

// ValidationGateState is the EventValidationGate payload.
type ValidationGateState struct {
	Enabled bool `json:"enabled"`
	// Command is the command the gate's owner serves for eligibility queries
	// (EligibilityRequest in, EligibilityAnswer out). The owner declares it, so
	// no reader names the plugin that owns the gate. Empty means the owner
	// serves none, and a process without the lookup then refuses every route.
	Command string `json:"command,omitempty"`
}

// ValidationGate is the typed handle of EventValidationGate.
var ValidationGate = events.Register[ValidationGateState](Namespace, EventValidationGate)

// NoteValidationGate applies an EventValidationGate announcement to this
// process. A process that holds the owner's lookup (RegisterValidationLookup
// ran here) keeps it: the announcement changes nothing. A process that holds
// none asks the owner through the command the announcement names
// (remoteValidation), or fails closed when it names none, while the gate is
// enabled, and returns to "no validation" when it is disabled. It never
// replaces or removes a registered lookup. Safe for concurrent use.
func NoteValidationGate(state ValidationGateState) {
	current := validationLookup.Load()
	if current != nil && !current.announced {
		return
	}
	if !state.Enabled {
		validationLookup.CompareAndSwap(current, nil)
		return
	}
	if state.Command != "" {
		validationLookup.CompareAndSwap(current, remoteValidation(state.Command))
		return
	}
	if validationLookup.CompareAndSwap(current, unservedValidation) && current != unservedValidation {
		unservedRefusalLogged.Store(false)
		gateLogger().Error("receive validation gate unreachable: every route is refused until it is",
			"reason", "validation was enabled in another process, and its owner serves no eligibility command",
			"fix", "run the receive store internal (in the daemon), or one that declares an eligibility command")
	}
}

// DecodeValidationGate reads an enveloped delivered EventValidationGate, as
// DecodeValidationChange reads its event: matched reports the event, and err
// refuses a payload that does not decode.
func DecodeValidationGate(delivered string) (state ValidationGateState, matched bool, err error) {
	payload, matched := envelopedPayload(delivered, EventValidationGate)
	if !matched {
		return ValidationGateState{}, false, nil
	}
	if err := json.Unmarshal(payload, &state); err != nil {
		return ValidationGateState{}, true, err
	}
	return state, true, nil
}

// ValidationEnabled reports whether a receive validator has enabled its gate.
// The owner registers its lookup when enabling validation and unregisters at
// stop. A gate enabled in another process (NoteValidationGate) also counts:
// the forward path and selection must then consult RouteEligible, which
// refuses.
func ValidationEnabled() bool {
	return validationLookup.Load() != nil
}

// RouteEligible combines independent validators. FlowSpec fails closed until
// the selecting RIB has authorized the exact received generation.
func RouteEligible(route ValidationRoute, msgID uint64) bool {
	if IsFlowSpec(route.Family) {
		provider := flowSpecLookup.Load()
		if provider == nil || !provider.eligible(route, msgID) {
			return false
		}
	}
	fn := validationLookup.Load()
	if fn == nil {
		return true
	}
	return fn.eligible(route, msgID)
}

// RouteEligibleBatch answers RouteEligible, or RoutePresent where a query sets
// Present, for every query, into answers (len(answers) MUST be len(queries)).
// A provider in another process is asked once per EligibilityBatchMax
// queries rather than once per route, which is why a per-UPDATE caller (the
// reactor's forward path) uses it.
func RouteEligibleBatch(queries []EligibilityQuery, answers []bool) {
	provider := validationLookup.Load()
	if provider == nil {
		for i := range queries {
			if queries[i].State {
				answers[i] = false
				continue
			}
			answers[i] = !queries[i].Present
		}
	} else {
		provider.batch(queries, answers)
	}
	flowSpecBatch(queries, answers)
}

// flowSpecBatch applies the FlowSpec half of RouteEligibleBatch: every
// FlowSpec query goes to the selecting RIB's lookup in one batch, so a RIB in
// another process is asked once per EligibilityBatchMax rules. Without a RIB
// no FlowSpec route is eligible or present.
func flowSpecBatch(queries []EligibilityQuery, answers []bool) {
	var indexes []int
	var asked []FlowSpecQuery
	for i := range queries {
		if queries[i].State {
			continue
		}
		if !IsFlowSpec(queries[i].Route.Family) {
			continue
		}
		operation := FlowSpecEligible
		if queries[i].Present {
			operation = FlowSpecPresent
		}
		indexes = append(indexes, i)
		asked = append(asked, FlowSpecQuery{Operation: operation, Route: queries[i].Route, MsgID: queries[i].MsgID})
	}
	if len(asked) == 0 {
		return
	}
	results := make([]FlowSpecResult, len(asked))
	if provider := flowSpecLookup.Load(); provider != nil {
		provider.batch(asked, results)
	}
	for k, i := range indexes {
		if queries[i].Present {
			answers[i] = results[k].Verdict
			continue
		}
		answers[i] = answers[i] && results[k].Verdict
	}
}

// RoutePresent reports whether the receive store still owns a pending or
// installed path, including an ineligible one. Retained paths must keep their
// regenerated ADD-PATH identity across temporary validation withdrawals.
// Without a receive gate there is no retained validation ownership.
func RoutePresent(route ValidationRoute) bool {
	if IsFlowSpec(route.Family) {
		provider := flowSpecLookup.Load()
		return provider != nil && provider.present != nil && provider.present(route)
	}
	provider := validationLookup.Load()
	return provider != nil && provider.present != nil && provider.present(route)
}

// EventValidationChange requests selection after the receive gate changes.
const EventValidationChange = "validation-change"

// ValidationChange names paths whose eligibility may have changed. Producers
// MUST emit after releasing the receive-store lock. Consumers MUST re-read the
// gate rather than trusting event order; independent plugin delivery can race.
var ValidationChange = events.Register[[]ValidationRoute](Namespace, EventValidationChange)

// DecodeValidationChange reads an enveloped delivered event: matched reports
// whether it is the ValidationChange event, and err refuses a batch that does
// not decode, so a consumer never acts on half a batch. A plugin process
// declaring ValidationChange in its Stage 1 Receives (with SetEnvelope)
// receives it this way on both transports, where the typed Subscribe reaches
// only a subscriber holding the daemon's own bus.
func DecodeValidationChange(delivered string) (routes []ValidationRoute, matched bool, err error) {
	payload, matched := envelopedPayload(delivered, EventValidationChange)
	if !matched {
		return nil, false, nil
	}
	if err := json.Unmarshal(payload, &routes); err != nil {
		return nil, true, err
	}
	return routes, true, nil
}

// envelopedPayload returns the payload of delivered when it is the enveloped
// event eventType of this namespace. A text event, another namespace or
// another event is not matched; nothing is refused.
func envelopedPayload(delivered, eventType string) (json.RawMessage, bool) {
	if delivered == "" {
		return nil, false
	}
	if delivered[0] != '{' {
		return nil, false
	}
	envelope, err := rpc.ParseEventEnvelope(delivered)
	if err != nil {
		return nil, false //nolint:nilerr // a text event is not an envelope: not this event, nothing refused
	}
	if envelope.Namespace != Namespace {
		return nil, false
	}
	if envelope.Event != eventType {
		return nil, false
	}
	return envelope.Payload, true
}
