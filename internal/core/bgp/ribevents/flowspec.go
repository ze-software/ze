// Design: docs/architecture/plugin/rib-storage-design.md -- FlowSpec authorization and selection
// RFC: standards/rfc/short/rfc8955.md -- Section 6, updated by RFC 9117 Section 4
package ribevents

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
)

// FlowSpecChange carries one selected, authorized rule. Byte slices are owned
// by the event. NLRI includes its native length and RD, without ADD-PATH.
// Communities contain concatenated values without their attribute headers:
// eight octets for ExtendedCommunities, twenty for IPv6ExtendedCommunities.
type FlowSpecChange struct {
	NetworkInstance         string `json:"network-instance,omitempty"`
	Family                  family.Family
	NLRI                    []byte
	ExtendedCommunities     []byte
	IPv6ExtendedCommunities []byte
	Withdraw                bool
}

var FlowSpecChanged = events.Register[*FlowSpecChange](Namespace, "flowspec-change")

// FlowSpecPath supplies the current received generation for recovery export.
// Attributes is an owned path-attribute block, including MP_REACH_NLRI.
type FlowSpecPath struct {
	Attributes        []byte
	MsgID             uint64
	SourcePolicyEpoch uint64
	// SourceReceipt is the original source Session, never a current-peer lookup.
	// Zero is explicitly unrecorded.
	SourceReceipt uint64
}

type flowSpecProvider struct {
	progress EligibilityProgress
	command  string
	eligible ValidationLookup
	present  func(ValidationRoute) bool
	path     func(ValidationRoute) (FlowSpecPath, bool)
	routes   func() []ValidationRoute
	// redirect is the RIB's redirect verdict reached in another process; in
	// the RIB's own process RegisterFlowSpecRedirectLookup holds it instead.
	redirect func(ValidationRoute, uint64) bool
	// batch answers many queries at once. Each result MUST be seeded with its
	// refusing value by the caller.
	batch func(queries []FlowSpecQuery, results []FlowSpecResult)
	// announced marks a provider NoteFlowSpecGate installed from an
	// announcement, as opposed to the one the RIB registered here.
	announced bool
}

var flowSpecLookup atomic.Pointer[flowSpecProvider]

// IsFlowSpec reports the two SAFIs whose routes require unicast authorization.
func IsFlowSpec(fam family.Family) bool {
	return fam.SAFI == family.SAFIFlowSpec || fam.SAFI == family.SAFIFlowSpecVPN
}

// FlowSpecKey retains native NLRI framing with the shortest length encoding.
// Callers MUST remove ADD-PATH first. Malformed lengths return an empty key.
// RFC 8955 Section 4 permits either length encoding below 240 octets; both
// name one rule and MUST share eligibility, replacement and withdrawal state.
func FlowSpecKey(raw []byte) string {
	fam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	payload, err := nlrisplit.GetPrefixKey(fam)(raw, nil, false)
	if err != nil {
		return ""
	}
	if len(payload) < 240 {
		if len(raw) == len(payload)+2 {
			return string(raw[1:])
		}
	}
	return string(raw)
}

// RegisterFlowSpecLookup installs the selecting RIB's mandatory gate. Its owner
// MUST register before receiving peer events and MUST unregister after stopping
// delivery. This registration is independent of optional RPKI validation.
func RegisterFlowSpecLookup(eligible ValidationLookup, present func(ValidationRoute) bool, path func(ValidationRoute) (FlowSpecPath, bool), routes func() []ValidationRoute, progress ...EligibilityProgress) {
	if eligible == nil {
		flowSpecLookup.Store(nil)
		return
	}
	provider := &flowSpecProvider{eligible: eligible, present: present, path: path, routes: routes}
	if len(progress) > 0 {
		provider.progress = progress[0]
	}
	provider.batch = provider.localFlowSpecBatch
	flowSpecLookup.Store(provider)
}

// LookupFlowSpecPath returns owned attributes for the current received path.
// Missing providers and removed routes return false, so replay can withdraw.
func LookupFlowSpecPath(route ValidationRoute) (FlowSpecPath, bool) {
	provider := flowSpecLookup.Load()
	if provider == nil || provider.path == nil {
		return FlowSpecPath{}, false
	}
	return provider.path(route)
}

// FlowSpecRoutes returns owned keys for currently authorized received paths.
// It supplies peer-up replay when the optional Adj-RIB-In plugin is absent.
func FlowSpecRoutes() []ValidationRoute {
	provider := flowSpecLookup.Load()
	if provider == nil || provider.routes == nil {
		return nil
	}
	return provider.routes()
}

// FlowSpecRedirectRefused answers whether the selecting RIB refused the
// redirect-to-IP action (0x0800) of one received FlowSpec rule, route, in its
// received generation msgID, under draft-simpson-idr-flowspec-redirect-02
// Section 3's EBGP check. The verdict is per rule, because the longest match
// for the redirect address is looked up in the rule's own domain, and two
// rules of one flow-vpn UPDATE can carry two Route Distinguishers. route is
// keyed as RouteEligible keys it (FlowSpecKey, ADD-PATH removed). A forward
// rail asks it (or FlowSpecRedirectRefusedBatch) for each rule it sends and
// moves a refused rule to a copy without 0x0800. With no provider the answer is false: the eligibility gate
// (RouteEligible) already forwards no FlowSpec route then. A process that
// reaches the RIB in another process (NoteFlowSpecGate) asks it, and an
// answer it cannot obtain is refused.
func FlowSpecRedirectRefused(route ValidationRoute, msgID uint64) bool {
	refused := flowSpecRedirect.Load()
	if refused != nil {
		return (*refused)(route, msgID)
	}
	provider := flowSpecLookup.Load()
	return provider != nil && provider.redirect != nil && provider.redirect(route, msgID)
}

// FlowSpecRedirectRefusedBatch answers FlowSpecRedirectRefused for every
// query's route and generation (Present is ignored) into refused
// (len(refused) MUST be len(queries)). A RIB in another process is asked once
// per EligibilityBatchMax rules rather than once per rule, which is why a
// forward rail relaying a whole section uses it. An answer it cannot obtain
// is refused, as FlowSpecRedirectRefused refuses it.
func FlowSpecRedirectRefusedBatch(queries []EligibilityQuery, refused []bool) {
	if local := flowSpecRedirect.Load(); local != nil {
		for i := range queries {
			refused[i] = (*local)(queries[i].Route, queries[i].MsgID)
		}
		return
	}
	provider := flowSpecLookup.Load()
	// refuse-by-default: guards FlowSpecRedirectRefused -- with no remote redirect lookup the eligibility gate already forwards no FlowSpec route, and a local RIB without RegisterFlowSpecRedirectLookup refuses no redirect
	if provider == nil || provider.redirect == nil {
		clear(refused[:len(queries)])
		return
	}
	asked := make([]FlowSpecQuery, len(queries))
	results := make([]FlowSpecResult, len(queries))
	for i := range queries {
		asked[i] = FlowSpecQuery{Operation: FlowSpecRedirect, Route: queries[i].Route, MsgID: queries[i].MsgID}
		results[i].Verdict = true
	}
	provider.batch(asked, results)
	for i := range results {
		refused[i] = results[i].Verdict
	}
}

var flowSpecRedirect atomic.Pointer[func(ValidationRoute, uint64) bool]

// RegisterFlowSpecRedirectLookup installs the RIB's redirect verdict beside
// RegisterFlowSpecLookup, with the same register and unregister contract. nil
// unregisters it.
func RegisterFlowSpecRedirectLookup(refused func(route ValidationRoute, msgID uint64) bool) {
	if refused == nil {
		flowSpecRedirect.Store(nil)
		return
	}
	flowSpecRedirect.Store(&refused)
}
