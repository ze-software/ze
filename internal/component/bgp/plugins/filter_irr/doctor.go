// Design: docs/architecture/bgp/filter-irr.md -- what the filter reports when it cannot use the stored lists
// Related: stored.go -- the reader that records each problem
// Related: register.go -- registers the codes at init
//
// What the filter knows is live state of its own process: which stored copy
// it could not read, whether its interest key was saved, which generation it
// has applied. The filter may run forked, so `show doctor` asks it through the
// doctor callback: the check is a runtime check declared at Stage 1
// (docs/architecture/doctor-and-health-checks.md, "The phase decides what a
// check may read"). The irr plugin reports its own fetch and store problems.

package filter_irr

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// codeIRRStoredCopyUnreadable fires when a stored list, its pointer or an
	// AS number's binding exists and cannot be used, so the filter enforces
	// the list it read before, or none.
	codeIRRStoredCopyUnreadable = "doctor-bgp-irr-stored-copy-unreadable"
	// codeIRRStoredCopyBehind fires when the irr plugin raised a generation
	// the filter has not applied: a notice was not delivered, so the filter
	// may enforce an older copy than the one stored.
	codeIRRStoredCopyBehind = "doctor-bgp-irr-stored-copy-behind"
	// codeIRRInterestUnsaved fires when the filter's interest key was not
	// written, so the irr plugin may not fetch a newly configured AS-SET.
	codeIRRInterestUnsaved = "doctor-bgp-irr-interest-unsaved"
	// codeIRRInvalidPeer fires when a filter UPDATE verdict carries a peer
	// identifier that does not parse as an IP address, so rejected prefixes
	// cannot be tracked for ROUTE-REFRESH re-admission.
	codeIRRInvalidPeer = "doctor-bgp-irr-invalid-peer"
	// codeIRRReadmitConfirmFailed fires when the re-admission worker sent a
	// ROUTE-REFRESH for newly authorized prefixes but could not confirm the
	// peer session state afterward.
	codeIRRReadmitConfirmFailed = "doctor-bgp-irr-readmit-confirm-failed"
	// codeIRRASSetInvalid fires when a peer's session irr as-set fails
	// IRR AS-SET name validation.
	codeIRRASSetInvalid = "doctor-bgp-irr-as-set-invalid"
	// codeIRRNoRefresh fires when an IRR-enrolled peer lacks either the
	// bgp:refresh bus grant or the Route Refresh capability.
	codeIRRNoRefresh = "doctor-bgp-irr-no-refresh"
	// codeIRRListMissing fires when an enrolled ASN has no loaded IRR prefix
	// list or its last lookup failed, causing fail-closed rejection.
	codeIRRListMissing = "doctor-bgp-irr-list-missing"
	// codeIRRReadmitFull fires when the IRR re-admission tracker reaches its
	// held-prefix cap and cannot track additional rejected prefixes.
	codeIRRReadmitFull = "doctor-bgp-irr-readmit-full"

	fixShowBGPPeerList  = "ze show bgp peer"
	fixShowBGPIRR       = "ze show bgp irr"
	fixConfigValidate   = "ze config validate"
	exampleShowErrors   = "ze show errors"
	exampleShowDiagPref = "ze show diagnostic "
)

// irrConfigCheckName names the post-config doctor check registered in
// registry.Registration.DoctorChecks. It differs from storedCopyCheckName so
// Stage 1 and registry checks never collide.
const irrConfigCheckName = "bgp-filter-irr-config"

// storedCopyCheckName names the runtime check in the Stage 1 registration and
// in the doctor callback's dispatch.
const storedCopyCheckName = "bgp-filter-irr-stored-copies"

// storedCopyCheckDecl declares the runtime check. Codes is a literal, so
// `./le arch doctor-coverage check` reads what the check declares.
var storedCopyCheckDecl = sdk.DoctorCheckDecl{
	Name:  storedCopyCheckName,
	Phase: sdk.DoctorPhaseRuntime,
	Codes: []string{
		codeIRRStoredCopyUnreadable,
		codeIRRStoredCopyBehind,
		codeIRRInterestUnsaved,
		codeIRRListMissing,
		codeIRRReadmitFull,
	},
}

// doctorGenerationTimeout bounds the generation read a doctor answer makes.
const doctorGenerationTimeout = 5 * time.Second

const exampleShowDoctor = "ze show doctor"

// irrDiagnosticCodes is the explanation of each code, for
// `ze show diagnostic <code>`. It lives with the plugin, so removing the
// plugin removes the codes.
var irrDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeIRRStoredCopyUnreadable,
		Title: "bgp-filter-irr cannot read a stored IRR list",
		Description: "The irr plugin stored a list for an AS-SET bgp-filter-irr enforces, and the filter could not read it, or " +
			"it failed its digest. The filter keeps the list it read before; with none, the peer's announcements are rejected " +
			"and held. Run 'update irr as-set <name>' to fetch and store the set again; the filter reads it on the notice.",
		Examples: []string{exampleShowDoctor, cmdShowIRR, exampleShowDiagPref + codeIRRStoredCopyUnreadable},
	},
	{
		Code:  codeIRRStoredCopyBehind,
		Title: "bgp-filter-irr missed a stored IRR list",
		Description: "The irr plugin stored a newer list than bgp-filter-irr has read: a notice did not reach the filter. The " +
			"filter catches up at the next notice. Run 'update irr all' to store every set again, which sends the notices.",
		Examples: []string{exampleShowDoctor, cmdShowIRR, exampleShowDiagPref + codeIRRStoredCopyBehind},
	},
	{
		Code:  codeIRRInterestUnsaved,
		Title: "bgp-filter-irr could not save the AS-SETs it enforces",
		Description: "The store refused the key through which bgp-filter-irr tells the irr plugin which AS-SETs and AS numbers " +
			"it enforces, so a newly configured one may not be fetched. The filter writes it again every minute. Fix the store " +
			"error in the message, or run 'update irr as-set <name>' to fetch a set now.",
		Examples: []string{exampleShowDoctor, "ze show irr", exampleShowDiagPref + codeIRRInterestUnsaved},
	},
	{
		Code:  codeIRRInvalidPeer,
		Title: "bgp-filter-irr received a filter UPDATE with an invalid peer address",
		Description: "A BGP filter UPDATE reached bgp-filter-irr with a peer identifier that is not a valid IP address, so rejected " +
			"prefixes cannot be held for automatic ROUTE-REFRESH re-admission when the IRR prefix list updates. Warnings are " +
			"rate-limited per peer string. Remedy: inspect peer state and configuration with `ze show bgp peer`.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowDiagPref + codeIRRInvalidPeer},
	},
	{
		Code:  codeIRRReadmitConfirmFailed,
		Title: "bgp-filter-irr could not confirm a peer session after re-admission refresh",
		Description: "bgp-filter-irr asked a peer for a ROUTE-REFRESH after an IRR prefix list authorized previously held prefixes, " +
			"but querying the peer's session state afterward failed. Any prefix still rejected when the peer re-announces will be " +
			"held again automatically. Remedy: inspect the peer session with `ze show bgp peer | limit peer <peer> | extensive`.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowDiagPref + codeIRRReadmitConfirmFailed},
	},
	{
		Code:  codeIRRASSetInvalid,
		Title: "BGP peer configures an invalid IRR AS-SET name",
		Description: "A peer's `session irr as-set` value fails IRR AS-SET name validation, so the IRR filter cannot fetch " +
			"or enforce prefix lists for that peer. Remedy: set a valid IRR AS-SET name (for example `AS-EXAMPLE` or " +
			"`AS64500:AS-CUSTOMERS`) on the peer and validate the configuration.",
		Examples: []string{"ze doctor --json", exampleShowDiagPref + codeIRRASSetInvalid},
	},
	{
		Code:  codeIRRNoRefresh,
		Title: "IRR-enrolled BGP peer lacks Route Refresh or refresh bus grant",
		Description: "A peer enrolled in IRR filtering is missing either the BGP Route Refresh capability or a `bus { receive ... }` " +
			"grant permitting `bgp:refresh` from `/bus/endpoint/bgp-filter-irr`, so prefixes newly authorized by an IRR update " +
			"cannot be re-admitted automatically. Remedy: enable Route Refresh on the peer and grant `bgp:refresh` from " +
			"`/bus/endpoint/bgp-filter-irr` in the peer's or group's `bus` block.",
		Examples: []string{"ze doctor --json", exampleShowDiagPref + codeIRRNoRefresh},
	},
	{
		Code:  codeIRRListMissing,
		Title: "Enrolled ASN has no usable IRR prefix list",
		Description: "An ASN enforced by `bgp-filter-irr` has no loaded IRR prefix list or its last lookup failed, so all " +
			"prefixes from that ASN are rejected fail-closed until a list is loaded. Remedy: inspect IRR state with " +
			"`ze show bgp irr` and refresh the set with `update irr as-set <name>`.",
		Examples: []string{exampleShowDoctor, cmdShowIRR, exampleShowDiagPref + codeIRRListMissing},
	},
	{
		Code:  codeIRRReadmitFull,
		Title: "IRR re-admission tracker reached its held-prefix capacity",
		Description: "The `bgp-filter-irr` re-admission tracker reached its held-prefix limit and cannot record additional " +
			"rejected prefixes for automatic ROUTE-REFRESH re-admission. Remedy: inspect IRR lists and peer announcements with " +
			"`ze show bgp irr` and refresh any missing AS-SETs.",
		Examples: []string{exampleShowDoctor, cmdShowIRR, exampleShowDiagPref + codeIRRReadmitFull},
	},
}

// irrEventCodes declares the transient report-bus event codes this package raises.
var irrEventCodes = []diagnostic.EventCode{
	{Code: codeIRRInvalidPeer},
	{Code: codeIRRReadmitConfirmFailed},
}

// fixFetchAll is the command that fetches and stores every referenced set
// again: the fix when no single AS-SET names the problem.
const fixFetchAll = "update irr all"

// fixFetchAgain is the command that fetches and stores asSet again, or every
// set when the AS number's set is not known yet.
func fixFetchAgain(asSet string) string {
	if asSet == "" {
		return fixFetchAll
	}
	return "update irr as-set " + asSet
}

// checkIRRConfig inspects the pruned BGP config tree for invalid IRR AS-SET
// names (AC-34) and IRR-enrolled peers missing the bgp:refresh bus grant or
// Route Refresh capability (AC-36).
func checkIRRConfig(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	if ctx.Tree == nil {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeIRRASSetInvalid,
			Severity: string(diagnostic.SeverityWarning),
			Message:  "bgp-filter-irr: could not inspect IRR peer configuration because the doctor runner passed an unexpected config tree type.",
			Fix:      fixConfigValidate,
		}}
	}
	if tree == nil {
		return nil
	}
	if tree.GetContainer(configRootBGP) == nil {
		return nil
	}
	bgpSubtree, err := irrBGPSubtreeFromTree(tree)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("bgp-filter-irr: could not inspect IRR peer configuration because the bgp configuration could not be read: ").Err(err).Byte('.')
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeIRRASSetInvalid,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fixConfigValidate,
		}}
	}
	if bgpSubtree == nil {
		return nil
	}
	return irrConfigFindings(bgpSubtree)
}

func irrBGPSubtreeFromTree(tree *config.Tree) (map[string]any, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)

	sections, err := config.BuildPluginConfigSections(clone.ToPluginMap(), []string{configRootBGP})
	if err != nil {
		return nil, err
	}
	for _, section := range sections {
		if section.Root != configRootBGP {
			continue
		}
		bgpSubtree, ok := configjson.ParseBGPSubtree(section.Data)
		if !ok {
			return nil, errFilterIrrInvalidBgpConfigJson
		}
		return bgpSubtree, nil
	}
	return map[string]any{}, nil
}

// irrConfigFindings evaluates AC-34 (invalid session irr as-set) and AC-36
// (IRR-enrolled peers missing refresh bus grant or Route Refresh capability)
// against a decoded bgp config subtree.
func irrConfigFindings(bgpSubtree map[string]any) []rpc.DoctorCheckDiagnostic {
	invalid := findInvalidASSets(bgpSubtree)
	cfg := parseIRRConfig(bgpSubtree)

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(invalid))
	for _, inv := range invalid {
		var tb textbuf.Buffer
		tb.Str("bgp-filter-irr: ").Str(inv.target).Str(" configures invalid session irr as-set ").Quoted(inv.value).
			Str(" (").Str(inv.reason).Str("); ").Str(validASSetFormDesc).
			Str(", so bgp-filter-irr cannot fetch or enforce prefix lists for it.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeIRRASSetInvalid,
			Severity: string(diagnostic.SeverityError),
			Message:  tb.String(),
			Fix:      inv.fix,
		})
	}

	enrolled := make([]peerIRRConfig, 0, len(cfg.Peers))
	for i := range cfg.Peers {
		if cfg.Peers[i].enrolled() {
			enrolled = append(enrolled, cfg.Peers[i])
		}
	}
	slices.SortFunc(enrolled, func(a, b peerIRRConfig) int {
		return strings.Compare(a.PeerAddr, b.PeerAddr)
	})
	for i := range enrolled {
		peer := &enrolled[i]
		if !peer.RefreshGrant {
			var tb textbuf.Buffer
			tb.Str("bgp-filter-irr: IRR-enrolled peer ").Str(peer.PeerAddr).
				Str(" does not permit ").Str(busRefreshMessage).Str(" from ").Str(busFilterIRREndpoint).
				Str(" in its bus receive block, so prefixes rejected before its IRR list loads stay rejected until the peer re-announces them.")
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     codeIRRNoRefresh,
				Severity: string(diagnostic.SeverityWarning),
				Message:  tb.String(),
				Fix:      peer.RefreshFix,
			})
		}
		if !peer.RouteRefresh {
			var tb textbuf.Buffer
			tb.Str("bgp-filter-irr: IRR-enrolled peer ").Str(peer.PeerAddr).
				Str(" does not advertise the Route Refresh capability, so prefixes rejected before its IRR list loads cannot be re-admitted automatically.")
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     codeIRRNoRefresh,
				Severity: string(diagnostic.SeverityWarning),
				Message:  tb.String(),
				Fix:      routeRefreshFix(peer.PeerAddr, peer.GroupName),
			})
		}
	}
	return findings
}

// answerDoctorCheck is the plugin's doctor callback. It answers the one
// runtime check the plugin declares and refuses a name it did not declare.
func (plug *irrPlugin) answerDoctorCheck(name string) ([]sdk.DoctorCheckDiagnostic, error) {
	if name != storedCopyCheckName {
		return nil, fmt.Errorf("bgp-filter-irr: unknown doctor check %s", name)
	}
	findings := plug.unreadableFindings()
	if failure := plug.interestErr.Load(); failure != nil {
		var tb textbuf.Buffer
		tb.Str("bgp-filter-irr: the AS-SETs it enforces were not saved since ").Str(failure.since.UTC().Format(time.RFC3339))
		tb.Str(" (").Str(failure.err).Str(")")
		findings = append(findings, sdk.DoctorCheckDiagnostic{
			Code: codeIRRInterestUnsaved, Severity: string(diagnostic.SeverityWarning),
			Message: tb.String(), Fix: fixFetchAll,
		})
	}
	if behind, ok := plug.behindFinding(); ok {
		findings = append(findings, behind)
	}
	findings = append(findings, plug.listMissingFindings()...)
	if full, ok := plug.readmitFullFinding(); ok {
		findings = append(findings, full)
	}
	return findings, nil
}

// listMissingFindings reports each enrolled ASN that has no usable IRR prefix
// list after its first lookup attempt (AC-42), causing fail-closed rejection.
// An ASN still within its first lookup attempt is not reported.
func (plug *irrPlugin) listMissingFindings() []sdk.DoctorCheckDiagnostic {
	interestFailed := plug.interestErr.Load() != nil
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	asns := make([]uint32, 0, len(plug.byASN))
	for number, st := range plug.byASN {
		if st.list != nil && len(st.list.entries) > 0 {
			continue
		}
		if st.attempts == 0 && st.readErr == "" {
			continue
		}
		if interestFailed && st.readErr == "" {
			continue
		}
		asns = append(asns, number)
	}
	slices.Sort(asns)
	out := make([]sdk.DoctorCheckDiagnostic, 0, len(asns))
	for _, number := range asns {
		st := plug.byASN[number]
		lastErr := st.readErr
		if lastErr == "" {
			lastErr = "no stored IRR prefix list"
		}
		lastOK := "never"
		if !st.lastOK.IsZero() {
			lastOK = st.lastOK.UTC().Format(time.RFC3339)
		}
		var tb textbuf.Buffer
		tb.Str("bgp-filter-irr: AS").Uint32(number)
		if st.asSet != "" {
			tb.Byte(' ').Str(st.asSet)
		}
		tb.Str(" has no usable IRR prefix list (last error: ").Str(lastErr).
			Str("; last success: ").Str(lastOK).
			Str("); all announced prefixes from this ASN are rejected fail-closed.")
		out = append(out, sdk.DoctorCheckDiagnostic{
			Code:     codeIRRListMissing,
			Severity: string(diagnostic.SeverityError),
			Message:  tb.String(),
			Fix:      fixShowBGPIRR,
		})
	}
	return out
}

// readmitFullFinding reports when the re-admission tracker reached
// heldPrefixMax and cannot record further rejected prefixes (AC-43).
func (plug *irrPlugin) readmitFullFinding() (sdk.DoctorCheckDiagnostic, bool) {
	if plug.readmit == nil {
		return sdk.DoctorCheckDiagnostic{}, false
	}
	full, held := plug.readmit.fullState()
	if !full {
		return sdk.DoctorCheckDiagnostic{}, false
	}
	var tb textbuf.Buffer
	tb.Str("bgp-filter-irr: re-admission tracker is full (holding ").Int(int64(held)).
		Str(" of ").Int(heldPrefixMax).
		Str(" rejected prefixes), so newly rejected prefixes cannot be tracked for automatic ROUTE-REFRESH re-admission.")
	return sdk.DoctorCheckDiagnostic{
		Code:     codeIRRReadmitFull,
		Severity: string(diagnostic.SeverityWarning),
		Message:  tb.String(),
		Fix:      fixShowBGPIRR,
	}, true
}

// unreadableFindings is one finding per enrolled ASN whose stored value the
// reader could not use, sorted by AS number.
func (plug *irrPlugin) unreadableFindings() []sdk.DoctorCheckDiagnostic {
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	asns := make([]uint32, 0, len(plug.byASN))
	for number, st := range plug.byASN {
		if st.readErr != "" || st.keyErr != "" {
			asns = append(asns, number)
		}
	}
	slices.Sort(asns)
	out := make([]sdk.DoctorCheckDiagnostic, 0, len(asns))
	for _, number := range asns {
		st := plug.byASN[number]
		reason := st.readErr
		if st.keyErr != "" {
			reason = st.keyErr
		}
		var tb textbuf.Buffer
		tb.Str("bgp-filter-irr: AS").Uint32(number).Str(" ").Str(st.asSet).Str(" stored list cannot be used (").Str(reason).Str(")")
		out = append(out, sdk.DoctorCheckDiagnostic{
			Code: codeIRRStoredCopyUnreadable, Severity: string(diagnostic.SeverityWarning),
			Message: tb.String(), Fix: fixFetchAgain(st.asSet),
		})
	}
	return out
}

// behindFinding compares the generation the irr plugin last raised with the
// one the reader applied. A generation that cannot be read is no finding here:
// the irr plugin's own check reports an unreadable store.
func (plug *irrPlugin) behindFinding() (sdk.DoctorCheckDiagnostic, bool) {
	if plug.reader == nil {
		return sdk.DoctorCheckDiagnostic{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), doctorGenerationTimeout)
	defer cancel()
	stored, err := store.ReadGeneration(ctx, plug.reader.state)
	if err != nil {
		return sdk.DoctorCheckDiagnostic{}, false
	}
	applied := plug.reader.seen.Load()
	if stored <= applied {
		return sdk.DoctorCheckDiagnostic{}, false
	}
	var tb textbuf.Buffer
	tb.Str("bgp-filter-irr: applied IRR generation ").Uint32(applied).Str(", the irr plugin stored ").Uint32(stored)
	return sdk.DoctorCheckDiagnostic{
		Code: codeIRRStoredCopyBehind, Severity: string(diagnostic.SeverityWarning),
		Message: tb.String(), Fix: fixFetchAll,
	}, true
}
