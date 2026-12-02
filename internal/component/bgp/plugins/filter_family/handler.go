// Design: docs/architecture/core-design.md -- family-filter per-update decision
// Related: match.go -- matching every reachability section and detecting whole suppression
// Related: config.go -- family-filter instance parsing
// RFC: standards/rfc/short/rfc4760.md -- multiprotocol family removal (Section 6)
// RFC: standards/rfc/short/rfc4271.md -- NOTIFICATION on tear-down (Section 6)
// RFC: standards/rfc/short/rfc4486.md -- Cease / Connection Rejected subcode

package filter_family

import (
	"encoding/json"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// Direction values on rpc.FilterRoute.Direction and BGP filter chain blocks.
const (
	dirImport = "import"
	dirExport = "export"
)

const (
	// maxTrackedMissingFilters bounds the per-filter rate-limiter map so
	// arbitrary unknown filter names cannot grow memory without limit.
	maxTrackedMissingFilters = 1024

	fixShowFamilyFilter = "ze show config policy family-filter"
)

// missingFilterLimiter rate-limits transient report-issue raises for missing
// family-filter instances to one event per filter per rpc.ReportRaiseWindow.
// Safe for concurrent use.
type missingFilterLimiter struct {
	mu   sync.Mutex
	last map[string]time.Time
	now  func() time.Time
}

var missingFilterReports = &missingFilterLimiter{
	last: make(map[string]time.Time),
	now:  time.Now,
}

func (l *missingFilterLimiter) shouldRaise(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if prev, ok := l.last[key]; ok {
		if now.Sub(prev) < rpc.ReportRaiseWindow {
			return false
		}
	}
	if len(l.last) >= maxTrackedMissingFilters {
		for k, ts := range l.last {
			if now.Sub(ts) >= rpc.ReportRaiseWindow {
				delete(l.last, k)
			}
		}
		if len(l.last) >= maxTrackedMissingFilters {
			if _, exists := l.last[key]; !exists {
				return false
			}
		}
	}
	l.last[key] = now
	return true
}

func (l *missingFilterLimiter) reset() {
	l.mu.Lock()
	clear(l.last)
	l.mu.Unlock()
}

// reportMissingFamilyFilter logs and enqueues a bounded transient error event
// under doctor-bgp-filter-family-no-instance (AC-41). Safe for hot-path calls:
// never performs synchronous SDK I/O.
func reportMissingFamilyFilter(filter, peer, reason string) {
	subject := filter
	if subject == "" {
		subject = pluginName
	}
	if !missingFilterReports.shouldRaise(subject) {
		logger().Warn(reason,
			"code", codeDoctorBGPFilterFamilyNoInstance,
			"filter", filter, "peer", peer,
			"fix", fixShowFamilyFilter,
			"report", "rate-limited")
		return
	}
	var msg textbuf.Buffer
	msg.Str("bgp-filter-family has no loaded instance for filter ").Quoted(filter).
		Str(" (").Str(reason).Str(") while evaluating peer ").Str(peer).
		Str("; every route through that filter is rejected fail-closed.")
	queued := filterIssues.Load().RaiseError(
		codeDoctorBGPFilterFamilyNoInstance,
		fitFilterReportText(subject, rpc.ReportSubjectMax),
		fitFilterReportText(msg.String(), rpc.ReportMessageMax),
		fixShowFamilyFilter,
		func(cbErr error) {
			logger().Warn("bgp-filter-family failed to report missing filter to daemon",
				"code", codeDoctorBGPFilterFamilyNoInstance,
				"filter", filter, "peer", peer,
				"fix", fixShowFamilyFilter,
				"error", cbErr)
		},
	)
	logger().Warn(reason,
		"code", codeDoctorBGPFilterFamilyNoInstance,
		"filter", filter, "peer", peer,
		"fix", fixShowFamilyFilter,
		issuequeue.Outcome(queued))
}

func fitFilterReportText(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// evaluateFamilyFilter judges one route against the named instance, on
// either transport, from the raw body it declared. It reads only the
// instance set installFamilyFilters swaps whole, so it is safe for
// concurrent use and never blocks. It answers every case with a verdict:
//
//   - unknown instance / configure-before-load: reject (fail-closed).
//   - missing or malformed raw body: accept (cannot inspect; BGP-layer validation
//     still applies, and we must not drop valid traffic on a decode failure).
//   - family does not match: accept (AC-6).
//   - remove + match: reject when removal empties the UPDATE; otherwise modify
//     with the family-strip intent, which the engine resolves across legacy
//     announcements, withdrawals and both MP attributes.
//   - tear-down + match (import only): reject + Teardown with a Cease / Connection
//     Rejected NOTIFICATION (RFC 4271, RFC 4486). On export it is accepted
//     (defensive; config validation already forbids tear-down in export, AC-7).
func evaluateFamilyFilter(route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
	return judgeFamily(route), nil
}

// judgeFamily is evaluateFamilyFilter's verdict.
func judgeFamily(in *sdk.FilterRoute) *sdk.FilterUpdateOutput {
	instP := instancesByName.Load()
	if instP == nil {
		reportMissingFamilyFilter(in.Filter(), in.Peer(), "filter-update before configure")
		return &sdk.FilterUpdateOutput{Action: sdk.FilterReject}
	}
	inst, ok := (*instP)[in.Filter()]
	if !ok {
		reportMissingFamilyFilter(in.Filter(), in.Peer(), "unknown family-filter")
		return &sdk.FilterUpdateOutput{Action: sdk.FilterReject}
	}

	payload := in.Raw()
	if len(payload) < 4 {
		logger().Debug("filter-family: missing/short raw body, accepting", "filter", in.Filter(), "peer", in.Peer())
		return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept}
	}

	// RFC 4271 Section 4.3; RFC 4760 Sections 3 and 4: interpret each reachability section.
	matched, only, ok := familyMatch(payload, inst.family)
	if !ok {
		return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept} // malformed; leave untouched
	}
	if !matched {
		return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept} // AC-6: no match
	}
	fam := inst.family

	if inst.action == actionTearDown {
		if in.Direction() != dirImport {
			return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept} // export: forbidden, accept defensively
		}
		logger().Info("filter-family tear-down", "filter", in.Filter(), "peer", in.Peer(), "family", fam.String())
		return &sdk.FilterUpdateOutput{
			Action:        sdk.FilterReject,
			Teardown:      true,
			NotifyCode:    uint8(message.NotifyCease),
			NotifySubcode: message.NotifyCeaseConnectionRejected,
		}
	}

	// actionRemove.
	if only {
		// Stripping the family empties the UPDATE: suppress it whole. This is a
		// verdict, not a rewrite, because the engine sends what the strip
		// leaves and an UPDATE with no NLRI must not be sent in its place.
		logger().Info("filter-family remove (suppress)", "filter", in.Filter(), "peer", in.Peer(), "family", fam.String())
		return &sdk.FilterUpdateOutput{Action: sdk.FilterReject}
	}
	// The engine resolves the family-strip intent across all four reachability
	// sections, retaining every other family; the plugin writes no UPDATE body.
	logger().Info("filter-family remove (strip)", "filter", in.Filter(), "peer", in.Peer(), "family", fam.String())
	return &sdk.FilterUpdateOutput{Action: sdk.FilterModify, Sets: []rpc.FilterSet{{
		Field: fieldFamily, Action: rpc.FilterSetActionRemove, Value: familyValue(fam),
	}}}
}

// familyValue answers fam as the JSON string a family remove carries, such
// as "ipv4/flow". A family name is a registered ASCII token, so quoting it is
// its JSON encoding.
func familyValue(fam family.Family) json.RawMessage {
	return strconv.AppendQuote(nil, fam.String())
}
