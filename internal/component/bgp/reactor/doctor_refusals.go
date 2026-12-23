// Design: docs/architecture/doctor-and-health-checks.md -- route refusals reported by the live BGP engine.
// Decision: plan/records/ruling-bgp-route-refusal-accounting.md -- publish the exact count, reason and time together.
package reactor

import (
	"errors"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type refusalClass uint8

const (
	refusedFilter refusalClass = iota
	refusedBusSend
	refusedOrigin
	refusedForward
	refusedMessage
	refusedASPath
	// refusedReceived holds well-formed routes the peer sent that Ze does not use.
	refusedReceived
	refusalClassCount
)

type refusalReason uint8

const (
	filterMemberFailed refusalReason = iota
	filterChangeFailed
	busUpdateDenied
	routeNextHopFailed
	routeBuildFailed
	routeSizeExceeded
	routeWriteFailed
	routeFamilyMissing
	forwardHandlerFault
	forwardHandlerAbsent
	forwardSizeExceeded
	forwardBadAttributes
	forwardASPathFailed
	forwardWithdrawalFailed
	forwardSourceMissing
	forwardCacheExpired
	forwardPathOriginMissing
	forwardNextHopFailed
	forwardAIGPCostMissing
	forwardFamilyFailed
	forwardRecoveryFailed
	forwardNotDelivered
	malformedAttributeDiscard
	malformedTreatAsWithdraw
	malformedSessionReset
	malformedNLRIDiscard
	malformedPathsLimit
	malformedRefreshSubtype
	prependSkipped
	removePrivateSkipped
	receivedLinkLocalOffLink
	receivedMulticastPrefix
	refusalReasonCount
)

var refusalReasons = [refusalReasonCount]struct {
	class refusalClass
	name  string
}{
	filterMemberFailed:        {refusedFilter, "filter member failed"},
	filterChangeFailed:        {refusedFilter, "filter changes could not be applied"},
	busUpdateDenied:           {refusedBusSend, "bgp:update permission denied"},
	routeNextHopFailed:        {refusedOrigin, "next hop"},
	routeBuildFailed:          {refusedOrigin, "build"},
	routeSizeExceeded:         {refusedOrigin, "size"},
	routeWriteFailed:          {refusedOrigin, "write"},
	routeFamilyMissing:        {refusedOrigin, "family not negotiated"},
	forwardHandlerFault:       {refusedForward, modifyLabelHandlerFault},
	forwardHandlerAbsent:      {refusedForward, modifyLabelNoHandler},
	forwardSizeExceeded:       {refusedForward, "size"},
	forwardBadAttributes:      {refusedForward, "attribute rewrite"},
	forwardASPathFailed:       {refusedForward, "AS_PATH rewrite"},
	forwardWithdrawalFailed:   {refusedForward, "withdrawal conversion"},
	forwardSourceMissing:      {refusedForward, "source unavailable"},
	forwardCacheExpired:       {refusedForward, "cached UPDATE expired"},
	forwardPathOriginMissing:  {refusedForward, "ADD-PATH origin unavailable"},
	forwardNextHopFailed:      {refusedForward, "next hop not usable for destination"},
	forwardAIGPCostMissing:    {refusedForward, "AIGP next-hop cost unavailable"},
	forwardFamilyFailed:       {refusedForward, "family conversion"},
	forwardRecoveryFailed:     {refusedForward, "relay recovery"},
	forwardNotDelivered:       {refusedForward, "not delivered"},
	malformedAttributeDiscard: {refusedMessage, "attribute-discard"},
	malformedTreatAsWithdraw:  {refusedMessage, "treat-as-withdraw"},
	malformedSessionReset:     {refusedMessage, "session-reset"},
	malformedNLRIDiscard:      {refusedMessage, "malformed NLRI discarded"},
	malformedPathsLimit:       {refusedMessage, "excess PATHS-LIMIT paths dropped"},
	malformedRefreshSubtype:   {refusedMessage, "unknown ROUTE-REFRESH subtype ignored"},
	prependSkipped:            {refusedASPath, "prepend"},
	removePrivateSkipped:      {refusedASPath, "remove-private-as"},
	receivedLinkLocalOffLink:  {refusedReceived, "link-local next hop alone, not found on a link Ze shares with the peer"},
	receivedMulticastPrefix:   {refusedReceived, "multicast prefix announced as a unicast route"},
}

const (
	codeDoctorBGPSendRefused       = "doctor-bgp-send-refused"
	codeDoctorBGPForwardSuppressed = "doctor-bgp-forward-suppressed"
	codeDoctorBGPASPathEditSkipped = "doctor-bgp-aspath-edit-skipped"
	codeDoctorBGPASSetWithdrawn    = "doctor-bgp-as-set-withdrawn" //nolint:gosec // G101 reads "BGPASSet" (BGP AS_SET) as "pass"; the value is a doctor code, not a credential.
)

// codeDoctorBGPReceivedRouteRefused names well-formed received routes that Ze does
// not use. The malformed-from-peer code would misreport them.
const codeDoctorBGPReceivedRouteRefused = "doctor-bgp-received-route-refused"

var refusalCodes = [refusalClassCount]string{
	refusedFilter: codeDoctorBGPFilterFailing, refusedBusSend: codeDoctorBGPSendRefused,
	refusedOrigin: codeDoctorBGPRouteNotSent, refusedForward: codeDoctorBGPForwardSuppressed,
	refusedMessage: codeDoctorBGPMalformedFromPeer, refusedASPath: codeDoctorBGPASPathEditSkipped,
	refusedReceived: codeDoctorBGPReceivedRouteRefused,
}

// Only operator-configured identities and locally chosen outcomes or commands
// belong here. UPDATE bytes and arbitrary plugin replies never enter the record.
type refusalDetail struct {
	wholeChain bool // a combined change, or an engine step that single-filter dry-run cannot execute
	subject    string
	direction  string
	outcome    string
	fix        string
}

type latestRefusal struct {
	detail refusalDetail
	at     time.Time
	reason refusalReason
	total  uint64
}

type refusalSnapshot struct {
	counts [refusalReasonCount]uint64
	latest [refusalClassCount]latestRefusal
}

type peerRefusals struct {
	mu              sync.Mutex
	data            *refusalSnapshot
	malformedEvents malformedEventBudget
}

// recordRefusal runs only after the producer knows this neighbor lost routes.
// Read the clock while holding the count lock so competing producers agree on
// which reason was latest even if the first worker gets descheduled.
func (p *Peer) recordRefusal(reason refusalReason, count int, detail refusalDetail) {
	if count <= 0 {
		return
	}
	record := &p.refusals
	record.mu.Lock()
	defer record.mu.Unlock()
	if record.data == nil {
		record.data = new(refusalSnapshot)
	}
	units := uint64(count) //nolint:gosec // The positive count above fits in a uint64.
	record.data.counts[reason] += units
	last := &record.data.latest[refusalReasons[reason].class]
	last.total += units
	c := p.clock
	if c == nil {
		c = clock.RealClock{}
	}
	last.at = c.Now()
	last.reason = reason
	last.detail = detail
}

func (p *Peer) refusalFindings(settings *PeerSettings, rows []diagnostic.Diagnostic) []diagnostic.Diagnostic {
	if count := p.asSetWithdrawn.Load(); count > 0 {
		var message textbuf.Buffer
		message.Str("BGP peer ").Str(p.addrString).Str(" withdrew ").Uint(count).Str(" routes carrying AS_SET or AS_CONFED_SET.")
		rows = append(rows, liveDiagnostic(codeDoctorBGPASSetWithdrawn, diagnostic.SeverityWarning, message.String(),
			peerShowFix(p.addrString)))
	}
	p.refusals.mu.Lock()
	if p.refusals.data == nil {
		p.refusals.mu.Unlock()
		return rows
	}
	snapshot := *p.refusals.data
	p.refusals.mu.Unlock()
	for class := range refusalClassCount {
		last := &snapshot.latest[class]
		if last.total == 0 {
			continue
		}
		var message textbuf.Buffer
		message.Str("BGP peer ").Str(p.addrString).Str(" recorded ").Uint(last.total).Str(" refusals. ")
		for reason, count := range snapshot.counts {
			r := refusalReasons[reason]
			if count != 0 && r.class == class {
				message.Str(r.name).Str(": ").Uint(count).Str(". ")
			}
		}
		message.Str("Last at ").Str(last.at.UTC().Format(time.RFC3339Nano)).Str(": ").Str(refusalReasons[last.reason].name)
		for _, detail := range []string{last.detail.direction, last.detail.subject, last.detail.outcome} {
			if detail != "" {
				message.Byte(' ').Str(detail)
			}
		}
		fix := last.detail.fix
		if class == refusedFilter {
			selector := p.addrString
			if settings.Name != "" {
				selector = settings.Name
			}
			fix = "show policy test " + last.detail.direction
			if last.detail.subject != "" && !last.detail.wholeChain {
				fix += " filter " + last.detail.subject
			}
			fix += " update <HEX> | limit peer " + selector
		}
		if class == refusedBusSend {
			fix = p.updateGrantFix(settings, last.detail.subject)
		}
		if fix == "" {
			fix = peerShowFix(p.addrString)
		}
		severity := diagnostic.SeverityWarning
		if class == refusedFilter {
			severity = diagnostic.SeverityError
		}
		rows = append(rows, liveDiagnostic(refusalCodes[class], severity, message.Byte('.').String(), fix))
	}
	return rows
}

// The policy materializer has a closed failure vocabulary shared by the
// cached forward, route-server and originated export rails.
func (p *Peer) recordForwardModifyFailure(failure modifyFailure, count int) {
	reason := forwardBadAttributes
	switch failure {
	case modifyFailureHandlerFault:
		reason = forwardHandlerFault
	case modifyFailureNoHandler:
		reason = forwardHandlerAbsent
	case modifyFailureAttrLenRange, modifyFailureWithdrawnSize, modifyFailureOverflow:
		reason = forwardSizeExceeded
	case modifyFailureMalformed, modifyFailureTruncated:
		reason = forwardBadAttributes
	case modifyFailureNone, modifyFailureCount:
		// A refusal recorded without a failure kind still counts, under the
		// generic bad-attributes reason it was given before.
		reason = forwardBadAttributes
	}
	p.recordRefusal(reason, count, refusalDetail{})
}

// show config running answers one document, so a line filter needs the
// rendered text first (`| text | match`); a bare `| match` is refused.
const staticNextHopFix = "ze show config running | text | match next-hop"
const staticRouteFix = "ze show config running | text | match route"

// recordOriginFailure classifies a failed originated unit once for each
// affected destination. No route bytes or plugin-supplied errors are retained.
func (p *Peer) recordOriginFailure(err error, count int) {
	p.recordOriginRefusal(err, count, routeBuildFailed)
}

func (p *Peer) recordOriginRefusal(err error, count int, reason refusalReason) {
	// The export gate counted this refusal, under its own reason, where the change
	// could not be built (finalizeOriginatedBody, runLibraryChain).
	if errors.Is(err, errExportRewriteUnbuilt) {
		return
	}
	fix := staticRouteFix
	switch {
	case errors.Is(err, errAnnounceTooLarge), errors.Is(err, errWithdrawTooLarge), errors.Is(err, message.ErrNLRITooLarge),
		errors.Is(err, message.ErrMPOverheadTooLarge), errors.Is(err, message.ErrAttributesTooLarge):
		reason = routeSizeExceeded
	case errors.Is(err, ErrNextHopUnset), errors.Is(err, ErrNextHopIncompatible), errors.Is(err, errAnnounceNextHopUnencodable),
		errors.Is(err, message.ErrUnicastNextHopUnusable), errors.Is(err, attribute.ErrUnencodableNextHop), errors.Is(err, errPluginNextHopSelf):
		reason, fix = routeNextHopFailed, staticNextHopFix
	}
	p.recordRefusal(reason, count, refusalDetail{fix: fix})
}

// refusalUnits counts the routes in the refused UPDATE using the source
// framing. A refused message with no frameable routes is itself one refusal.
func refusalUnits(body []byte, contextID bgpctx.ContextID) int {
	ctx := bgpctx.Registry.Get(contextID)
	count := 0
	_ = fwdBodySections(body, func(raw []byte, fam family.Family, withdraw, _ bool) error {
		count += countPrefixEntries(familyKey(fam), raw, ctx.AddPath(fam), withdraw)
		return nil
	})
	return max(count, 1)
}

func (p *Peer) recordForwardRefusal(reason refusalReason, update *wireu.WireUpdate) {
	if p != nil {
		p.recordRefusal(reason, refusedWireUnits(update), refusalDetail{})
	}
}

// recordOffLinkRefusal counts the routes of refused, an UPDATE body that holds
// nothing but the routes Session.refuseOffLinkRoutes took out, and asks this
// peer's worker to look up the route to the peer again: the refusal rests on the
// last lookup, and a route that came back raises no address event. It never
// blocks, so the UPDATE path may call it.
func (p *Peer) recordOffLinkRefusal(refused []byte, contextID bgpctx.ContextID) {
	p.recordRefusal(receivedLinkLocalOffLink, refusalUnits(refused, contextID), refusalDetail{})
	p.wakeSenderRecheck()
}

// recordUndeliveredForward counts materialized routes while the item still
// owns its bytes. Originated writes, recovery and other owners settle their
// own outcomes. Sentinels and EOR carry no route units.
func (item *fwdItem) recordUndeliveredForward() {
	if item.authority != adjOutForwarded {
		return
	}
	if item.peer == nil {
		return
	}
	ctx := item.forwardRefusalContext()
	count := forwardedRouteUnits(ctx, item.rawBodies, item.updates)
	for i := range item.policyRemovals {
		removal := &item.policyRemovals[i]
		count += forwardedRouteUnits(ctx, removal.rawBodies, removal.updates)
	}
	item.peer.recordRefusal(forwardNotDelivered, count, refusalDetail{})
}

// forwardRefusalContext reads the captured connection's send framing. The
// observer survives socket close, while the peer's context can now belong to
// a replacement.
func (item *fwdItem) forwardRefusalContext() *bgpctx.EncodingContext {
	if session := item.session; session != nil {
		session.mu.RLock()
		writer := session.wireWriter
		session.mu.RUnlock()
		if writer != nil {
			id := bgpctx.ContextID(writer.context.Load()) //nolint:gosec // setSendCtxID publishes a ContextID.
			return bgpctx.Registry.Get(id)
		}
	}
	return item.peer.sendContext()
}

// forwardedRouteUnits walks the materialized output without repacking it.
func forwardedRouteUnits(ctx *bgpctx.EncodingContext, bodies [][]byte, updates []*message.Update) int {
	count := 0
	visit := func(raw []byte, fam family.Family, withdraw, _ bool) error {
		count += countPrefixEntries(familyKey(fam), raw, ctx.AddPath(fam), withdraw)
		return nil
	}
	for _, body := range bodies {
		_ = fwdBodySections(body, visit) //nolint:errcheck // Count entries already visited if framing stops.
	}
	for _, update := range updates {
		_ = fwdUpdateSections(update, visit) //nolint:errcheck // Count entries already visited if framing stops.
	}
	return count
}

func (p *Peer) recordExportWithdrawalFailure(member string, count int) {
	if member != "" {
		p.recordRefusal(filterChangeFailed, count, refusalDetail{direction: directionExport, subject: member, outcome: refusalOutcomeReject})
	}
}

func (p *Peer) recordForwardWithdrawalFailure(update *wireu.WireUpdate, member string) {
	count := refusedWireUnits(update)
	p.recordRefusal(forwardWithdrawalFailed, count, refusalDetail{})
	p.recordExportWithdrawalFailure(member, count)
}

func refusedWireUnits(update *wireu.WireUpdate) int {
	if update == nil {
		return 1
	}
	return refusalUnits(update.Payload(), update.SourceCtxID())
}

// refusalOutcomeReject is the outcome a refusal records when a filter rejected
// the route.
const refusalOutcomeReject = "reject"
