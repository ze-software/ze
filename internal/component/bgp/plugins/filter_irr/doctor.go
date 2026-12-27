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
	"time"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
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
	// codeIRRListMissing fires when the AS-SET a session or a listen range
	// enforces has no loaded IRR prefix list, or its last lookup failed, causing
	// fail-closed rejection.
	codeIRRListMissing = "doctor-bgp-irr-list-missing"
	// codeIRRReadmitFull fires when the IRR re-admission tracker reaches its
	// held-prefix cap and cannot track additional rejected prefixes.
	codeIRRReadmitFull = "doctor-bgp-irr-readmit-full"
	// codeIRRMembersFull fires when the filter follows memberMax members of
	// listen ranges and refuses the next one, whose routes are all rejected.
	codeIRRMembersFull = "doctor-bgp-irr-members-full"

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
		codeIRRMembersFull,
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
			"rate-limited per peer string. Remedy: inspect peer state and configuration with `ze show bgp`.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowDiagPref + codeIRRInvalidPeer},
	},
	{
		Code:  codeIRRReadmitConfirmFailed,
		Title: "bgp-filter-irr could not confirm a peer session after re-admission refresh",
		Description: "bgp-filter-irr asked a peer for a ROUTE-REFRESH after an IRR prefix list authorized previously held prefixes, " +
			"but querying the peer's session state afterward failed. Any prefix still rejected when the peer re-announces will be " +
			"held again automatically. Remedy: inspect the peer session with `ze show bgp peer | limit ip <address>`.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowDiagPref + codeIRRReadmitConfirmFailed},
	},
	{
		Code:  codeIRRASSetInvalid,
		Title: "BGP peer configures an invalid IRR AS-SET name",
		Description: "A peer's `session irr as-set` value fails IRR AS-SET name validation, so the IRR filter cannot fetch " +
			"or enforce prefix lists for that peer. Remedy: set a valid IRR AS-SET name (for example `AS-EXAMPLE` or " +
			"`AS64500:AS-CUSTOMERS`) on the peer and validate the configuration.",
		Examples: []string{"ze doctor '|' json", exampleShowDiagPref + codeIRRASSetInvalid},
	},
	{
		Code:  codeIRRNoRefresh,
		Title: "IRR-enrolled BGP peer lacks Route Refresh or refresh bus grant",
		Description: "A peer enrolled in IRR filtering is missing either the BGP Route Refresh capability or a `bus { receive ... }` " +
			"grant permitting `bgp:refresh` from `/bus/endpoint/bgp-filter-irr`, so prefixes newly authorized by an IRR update " +
			"cannot be re-admitted automatically. Remedy: enable Route Refresh on the peer and grant `bgp:refresh` from " +
			"`/bus/endpoint/bgp-filter-irr` in the peer's or group's `bus` block.",
		Examples: []string{"ze doctor '|' json", exampleShowDiagPref + codeIRRNoRefresh},
	},
	{
		Code:  codeIRRListMissing,
		Title: "A BGP session has no usable IRR prefix list",
		Description: "The AS-SET `bgp-filter-irr` enforces on a session, or on the members of a listen range, has no loaded " +
			"prefix list or its last lookup failed. Every prefix those peers announce is rejected until a list is loaded. " +
			"Sessions on other AS-SETs are not affected. Remedy: inspect IRR state with `ze show bgp irr` and refresh the " +
			"set with `update irr as-set <name>`.",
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
	{
		Code:  codeIRRMembersFull,
		Title: "bgp-filter-irr follows as many listen-range members as it can",
		Description: "`bgp-filter-irr` follows at most 4096 members of listen ranges, because a remote peer chooses its own AS " +
			"number and each one can cost a PeeringDB question and an IRR fetch. Past that number a new member waits, and " +
			"ze starts its session once there is room. A member whose session is already up has every route rejected and not " +
			"kept for another evaluation. A place is free again once a member has no session and ze has not asked about it " +
			"for 10 minutes. Remedy: find the members you do not expect with " +
			"`ze show bgp irr` and narrow the listen range that admits them, or configure a peer you do expect by its " +
			"address: a configured peer takes no place.",
		Examples: []string{exampleShowDoctor, cmdShowIRR, exampleShowDiagPref + codeIRRMembersFull},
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
	if tree.GetContainer(configRootBGP) == nil && tree.GetContainer(ni.ConfigRoot) == nil {
		return nil
	}
	subtrees, err := irrBGPSubtreesFromTree(tree)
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
	var findings []rpc.DoctorCheckDiagnostic
	for _, sub := range subtrees {
		findings = append(findings, irrConfigFindings(sub)...)
	}
	return findings
}

func irrBGPSubtreesFromTree(tree *config.Tree) ([]map[string]any, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)

	sections, err := config.BuildPluginConfigSections(clone.ToPluginMap(), []string{configRootBGP, instanceRootBGP})
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	instMaps := make(map[string]map[string]any)
	for _, section := range sections {
		switch section.Root {
		case configRootBGP:
			bgpSubtree, ok := configjson.ParseBGPSubtree(section.Data)
			if !ok {
				return nil, errFilterIrrInvalidBgpConfigJson
			}
			out = append(out, bgpSubtree)
		case instanceRootBGP:
			bgpSubtree, present, parseErr := parseInstanceBGPSection(section)
			if parseErr != nil {
				return nil, parseErr
			}
			if present {
				instMaps[normalizeNetworkInstance(section.NetworkInstance)] = bgpSubtree
			}
		}
	}
	if len(instMaps) > 0 {
		names := make([]string, 0, len(instMaps))
		for name := range instMaps {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			out = append(out, instMaps[name])
		}
	}
	return out, nil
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

	// parseIRRConfig sorts both lists by name.
	for i := range cfg.Peers {
		findings = append(findings, cfg.Peers[i].readmission().findings()...)
	}
	for i := range cfg.Groups {
		findings = append(findings, cfg.Groups[i].readmission().findings()...)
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
	findings = append(findings, plug.readmitFullFindings()...)
	findings = append(findings, plug.membersFullFindings()...)
	return findings, nil
}

// judgedList is one list the filter judges routes by, and who enforces it.
type judgedList struct {
	networkInstance string
	policy          irrPolicy
	state           *datasetState // never nil: an opted-out policy has no list
	asn             uint32        // zero for a listen range, whose members each have their own
	peers           []string      // the sessions by name, empty for a listen range
	// listenRange names the group whose list this is while the filter follows no
	// member of it, and is empty for the list of a row of `show bgp irr`.
	listenRange string
}

// judgedListsLocked answers the list behind each row of `show bgp irr`, in its
// order across every active routing instance, then each AS-SET a listen range
// names while the filter follows no member of it. A row is about sessions, so
// such a list has none, and doctor is where an operator sees that it is missing
// or cannot be read before a member connects. The caller MUST hold plug.mu, and
// MUST NOT use an answer after releasing it.
func (plug *irrPlugin) judgedListsLocked() []judgedList {
	var lists []judgedList
	for _, st := range plug.allInstancesLocked() {
		rows := plug.policyRowsForLocked(st)
		for i := range rows {
			row := &rows[i]
			if row.state != nil {
				lists = append(lists, judgedList{
					networkInstance: st.name,
					policy:          row.policy,
					state:           row.state,
					asn:             row.asn,
					peers:           row.peers,
				})
			}
		}
		if st.config == nil {
			continue
		}
		followed := make(map[string]struct{}, len(st.config.Groups))
		for member := range st.members {
			followed[member.group] = struct{}{}
		}
		for i := range st.config.Groups {
			group := &st.config.Groups[i]
			if _, hasRow := followed[group.Name]; hasRow {
				continue
			}
			for _, policy := range group.Policies {
				if policy.asSet == "" {
					continue // a member's AS number chooses the set, or the range opted out
				}
				lists = append(lists, judgedList{
					networkInstance: st.name,
					policy:          policy,
					state:           plug.stateOfLocked(policy, 0),
					listenRange:     group.Name,
				})
			}
		}
	}
	return lists
}

// describe starts a finding with the AS number, the set and the sessions, or with
// the set and the listen range.
func (l *judgedList) describe(b *textbuf.Buffer) {
	b.Str("bgp-filter-irr: ")
	if l.listenRange != "" {
		b.Str(l.state.asSet).Str(" (every member of listen range ").Str(l.listenRange).Byte(')')
		b.Str(formatInstanceLabel(l.networkInstance))
		return
	}
	b.Str("AS").Uint32(l.asn)
	if l.state.asSet != "" {
		b.Byte(' ').Str(l.state.asSet)
	}
	b.Str(" (")
	writePeerNames(b, l.peers)
	b.Byte(')')
	b.Str(formatInstanceLabel(l.networkInstance))
}

// unreadableFindings is one finding per list whose stored value the reader could
// not use.
func (plug *irrPlugin) unreadableFindings() []sdk.DoctorCheckDiagnostic {
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	var out []sdk.DoctorCheckDiagnostic
	lists := plug.judgedListsLocked()
	for i := range lists {
		list := &lists[i]
		reason := list.state.problem()
		if reason == "" {
			continue
		}
		var tb textbuf.Buffer
		list.describe(&tb)
		tb.Str(" stored list cannot be used (").Str(reason).Str(")")
		out = append(out, sdk.DoctorCheckDiagnostic{
			Code: codeIRRStoredCopyUnreadable, Severity: string(diagnostic.SeverityWarning),
			Message: tb.String(), Fix: fixFetchAgain(list.state.asSet),
		})
	}
	return out
}

// listMissingFindings is one finding per list that holds no usable IRR prefix
// after its first lookup attempt (AC-42), or while the initial startup read is
// overdue past its startup wait budget. One still within its first attempt
// before that wait expires is not reported.
func (plug *irrPlugin) listMissingFindings() []sdk.DoctorCheckDiagnostic {
	interestFailed := plug.interestErr.Load() != nil
	startupTimedOut := plug.startupTimedOut.Load()
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	var out []sdk.DoctorCheckDiagnostic
	lists := plug.judgedListsLocked()
	for i := range lists {
		list := &lists[i]
		st := list.state
		if st.hasPrefixes() {
			continue
		}
		if st.readErr == "" {
			if st.attempts == 0 && !startupTimedOut {
				continue
			}
			if interestFailed {
				continue
			}
		}
		lastErr := st.readErr
		if lastErr == "" {
			if st.attempts == 0 && startupTimedOut {
				lastErr = "initial read of stored IRR prefix list timed out"
			} else {
				lastErr = "no stored IRR prefix list"
			}
		}
		lastOK := "never"
		if !st.lastOK.IsZero() {
			lastOK = st.lastOK.UTC().Format(time.RFC3339)
		}
		var tb textbuf.Buffer
		list.describe(&tb)
		tb.Str(" has no usable IRR prefix list (last error: ").Str(lastErr).Str("; last success: ").Str(lastOK).Str("); ")
		severity := diagnostic.SeverityError
		if list.policy.enforced() {
			tb.Str("every prefix these peers announce is rejected.")
		} else {
			// The peer names no IRR filter, so a missing list rejects nothing.
			severity = diagnostic.SeverityWarning
			tb.Str("no filter of these peers uses it yet, so it rejects nothing, and show bgp irr check has no list to answer from.")
		}
		out = append(out, sdk.DoctorCheckDiagnostic{
			Code: codeIRRListMissing, Severity: string(severity), Message: tb.String(), Fix: fixShowBGPIRR,
		})
	}
	return out
}

// readmitFullFindings reports each routing instance whose re-admission tracker
// reached heldPrefixMax and cannot record further rejected prefixes (AC-43).
func (plug *irrPlugin) readmitFullFindings() []sdk.DoctorCheckDiagnostic {
	var out []sdk.DoctorCheckDiagnostic
	for _, st := range plug.allInstancesSnapshot() {
		if st.readmit == nil {
			continue
		}
		full, held := st.readmit.fullState()
		if !full {
			continue
		}
		var tb textbuf.Buffer
		tb.Str("bgp-filter-irr: re-admission tracker").Str(formatInstanceLabel(st.name)).
			Str(" is full (holding ").Int(int64(held)).
			Str(" of ").Int(heldPrefixMax).
			Str(" rejected prefixes), so newly rejected prefixes cannot be tracked for automatic ROUTE-REFRESH re-admission.")
		out = append(out, sdk.DoctorCheckDiagnostic{
			Code:     codeIRRReadmitFull,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fixShowBGPIRR,
		})
	}
	return out
}

// membersFullFindings reports each routing instance where the filter follows
// memberMax members of listen ranges and refused others.
func (plug *irrPlugin) membersFullFindings() []sdk.DoctorCheckDiagnostic {
	var out []sdk.DoctorCheckDiagnostic
	for _, st := range plug.allInstancesSnapshot() {
		refused := st.memberRefused.Load()
		if refused == 0 {
			continue
		}
		var tb textbuf.Buffer
		tb.Str("bgp-filter-irr: it follows ").Int(memberMax).
			Str(" members of listen ranges").Str(formatInstanceLabel(st.name)).
			Str(", the most it can, and refused ").Uint(refused).
			Str(" since it last had room. A refused member waits, and one whose session is already up has every route rejected. ").
			Str("A place is free again once a member has no session and ze has not asked about it for 10 minutes.")
		out = append(out, sdk.DoctorCheckDiagnostic{
			Code:     codeIRRMembersFull,
			Severity: string(diagnostic.SeverityError),
			Message:  tb.String(),
			Fix:      fixShowBGPIRR,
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
