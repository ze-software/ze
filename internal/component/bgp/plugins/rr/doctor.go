// Design: docs/architecture/doctor-and-health-checks.md -- runtime and post-config doctor checks for bgp-rr.
// Related: rr.go -- Stage 1 DoctorChecks declaration, OnDoctorCheck wiring, and issuequeue lifecycle.
// Related: replay_diagnostic.go -- existing bgp-rr-replay runtime check.
// Related: register.go -- post-config bgp-rr-attach-grants registration.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-rr.

package rr

import (
	"cmp"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// rrRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-rr
	// covering unannounced gates, unclaimed replay, and owed session-ready reports.
	rrRuntimeDoctorName = "bgp-rr-runtime"

	// rrAttachGrantsCheckName names the post-config check inspecting peer bus
	// blocks that reference a bgp-rr endpoint without required UPDATE grants.
	rrAttachGrantsCheckName = "bgp-rr-attach-grants"

	// Shared codes registered by bgp-rib, bgp-rs, and the BGP reactor and
	// reported or logged by bgp-rr.
	codeDoctorBGPRIBGateUnannounced  = doctorcode.RIBGateUnannounced
	codeDoctorBGPSessionReadyFailed  = doctorcode.SessionReadyFailed
	codeDoctorBGPForwardRefused      = doctorcode.ForwardRefused
	codeDoctorBGPWithdrawalUntracked = doctorcode.WithdrawalUntracked
	codeDoctorBGPMalformedFromPeer   = doctorcode.MalformedFromPeer

	doctorSeverityWarning = "warning"

	fixShowRRStatus   = "ze show rr | status"
	fixShowErrors     = "ze show errors"
	fixShowBGPPeers   = "ze show bgp peer"
	fixConfigValidate = "ze config validate"

	bgpUpdateMessage         = "bgp:update"
	bgpNamespaceWildcard     = "bgp:*"
	busWildcardAll           = "*"
	busTagDirection          = "direction"
	busTagDirectionReceived  = "received"
	configRootBGP            = "bgp"
	rrUnknownPeerLabel       = "unknown"
	maxTrackedSessionReadyRR = 4096
)

// sessionReadyFailure records a peer whose session-ready report is still owed
// because delivery to the engine failed. Guarded by routeReflector.doctorMu.
type sessionReadyFailure struct {
	session uint64
	reason  string
}

// sessionReadySample is one sorted owed session-ready finding for doctor output.
type sessionReadySample struct {
	peer   peerIdentity
	record sessionReadyFailure
}

// runtimeDoctorDeclaration declares the bgp-rr runtime doctor check.
func runtimeDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  rrRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPRIBGateUnannounced,
			codeDoctorBGPReplayUnclaimed,
			codeDoctorBGPSessionReadyFailed,
		},
	}
}

// rrDoctorDeclarations returns all Stage 1 runtime doctor checks declared by bgp-rr.
func rrDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{
		replayDoctorDeclaration(),
		runtimeDoctorDeclaration(),
	}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-rr.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (rr *routeReflector) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	switch name {
	case replayDoctorName:
		return rr.replayDoctorCheck(name)
	case rrRuntimeDoctorName:
		return rr.runtimeDoctorCheck(), nil
	default:
		return nil, opererr.New(
			"The reflector has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-rr.",
			replayDoctorFix,
		)
	}
}

// fitReportText bounds s to maxBytes UTF-8 bytes so report-issue requests stay
// within the daemon's wire limits.
func fitReportText(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "..."
	if maxBytes <= len(suffix) {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}

// peerDetailFix returns a concrete peer inspection command when peer is a valid
// IP address, or the peer list command otherwise.
func peerDetailFix(peer string) string {
	if _, err := netip.ParseAddr(peer); err == nil {
		var tb textbuf.Buffer
		return tb.Str("ze show bgp peer | limit ip ").Str(peer).String()
	}
	return fixShowBGPPeers
}

// resetPeerFix returns the exact command that resets peer of network instance
// instance when peer is a valid IP address, or the peer list command otherwise.
func resetPeerFix(instance, peer string) string {
	if _, err := netip.ParseAddr(peer); err == nil {
		return bgp.ResetPeerCommand(instance, peer)
	}
	return fixShowBGPPeers
}

// raiseTransientError enqueues a transient error event on the daemon's report
// bus through rr.issues without blocking or taking RR state locks.
func (rr *routeReflector) raiseTransientError(code, subject, msg, fix string) error {
	if subject == "" {
		subject = rrPluginName
	}
	subject = fitReportText(subject, rpc.ReportSubjectMax)
	msg = fitReportText(msg, rpc.ReportMessageMax)
	fix = fitReportText(fix, rpc.ReportFixMax)
	return rr.issues.RaiseError(code, subject, msg, fix, func(cbErr error) {
		logger().Warn("bgp-rr: failed to report transient event to daemon",
			"code", diagnostic.CodeDoctorInternalDefect,
			"event-code", code, "subject", subject, "fix", fix, "error", cbErr)
	})
}

// recordGateQueryFailure records that the FlowSpec gate-query could not be
// sent so runtimeDoctorCheck reports it until a query or announcement succeeds.
func (rr *routeReflector) recordGateQueryFailure(err error) {
	if err == nil {
		return
	}
	rr.doctorMu.Lock()
	rr.gateQueryErr = err.Error()
	rr.doctorMu.Unlock()
}

// clearGateQueryFailure clears any recorded FlowSpec gate-query failure.
func (rr *routeReflector) clearGateQueryFailure() {
	rr.doctorMu.Lock()
	rr.gateQueryErr = ""
	rr.doctorMu.Unlock()
}

// recordReplayClaimFailure records that claiming adj-rib-in replay ownership
// failed so runtimeDoctorCheck reports it until a claim succeeds.
func (rr *routeReflector) recordReplayClaimFailure(err error) {
	if err == nil {
		return
	}
	rr.doctorMu.Lock()
	rr.replayClaimErr = err.Error()
	rr.doctorMu.Unlock()
}

// clearReplayClaimFailure clears any recorded replay-claim failure.
func (rr *routeReflector) clearReplayClaimFailure() {
	rr.doctorMu.Lock()
	rr.replayClaimErr = ""
	rr.doctorMu.Unlock()
}

// recordSessionReadyFailure records an undelivered session-ready report for
// target, logs under codeDoctorBGPSessionReadyFailed, and raises a recent event.
// It stores nothing for a session that ended, because no DOWN is left to clear
// the record. A repeat that cannot deliver the same report raises nothing more, for
// the reason logFailedRepeat gives.
func (rr *routeReflector) recordSessionReadyFailure(target peerTarget, session uint64, err error) {
	reason := "session-ready report was not delivered"
	if err != nil {
		reason = err.Error()
	}
	if rr.sessionLive(target) {
		if rr.storeSessionReadyFailure(target, session, reason) {
			return
		}
	}

	peerAddr := target.identity.address.String()
	fix := peerDetailFix(peerAddr)
	var tb textbuf.Buffer
	tb.Str("bgp-rr: session-ready report for peer ").Str(peerAddr).
		Str(" session ").Uint(session).
		Str(" was not delivered (").Str(reason).
		Str("); live forwards for this peer, and an End-of-RIB that is not sent yet, stay delayed behind the replay fence until it falls")
	msg := tb.String()
	reportErr := rr.raiseTransientError(codeDoctorBGPSessionReadyFailed, peerAddr, msg, fix)
	logger().Warn(msg,
		"code", codeDoctorBGPSessionReadyFailed,
		"peer", peerAddr,
		"session", session,
		"error", err,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// storeSessionReadyFailure stores the owed report of target and deletes it
// again if the session ended meanwhile. A DOWN marks the peer not up before it
// clears the record, so either that clear or this second look removes it. It reports
// whether the report was owed already.
func (rr *routeReflector) storeSessionReadyFailure(target peerTarget, session uint64, reason string) bool {
	rr.doctorMu.Lock()
	if rr.sessionReadyOwed == nil {
		rr.sessionReadyOwed = make(map[peerIdentity]sessionReadyFailure)
	}
	_, exists := rr.sessionReadyOwed[target.identity]
	switch {
	case exists:
		rr.sessionReadyOwed[target.identity] = sessionReadyFailure{session: session, reason: reason}
	case len(rr.sessionReadyOwed) < maxTrackedSessionReadyRR:
		rr.sessionReadyOwed[target.identity] = sessionReadyFailure{session: session, reason: reason}
	default:
		rr.sessionReadyOverflow++
	}
	rr.doctorMu.Unlock()
	if !rr.sessionLive(target) {
		rr.clearSessionReadyFailure(target.identity)
	}
	return exists
}

// clearSessionReadyFailure clears an owed session-ready report for identity.
func (rr *routeReflector) clearSessionReadyFailure(identity peerIdentity) {
	rr.doctorMu.Lock()
	delete(rr.sessionReadyOwed, identity)
	if len(rr.sessionReadyOwed) == 0 {
		rr.sessionReadyOverflow = 0
	}
	rr.doctorMu.Unlock()
}

// clearOwnerDoctorState removes per-peer runtime doctor records owned by owner.
func (rr *routeReflector) clearOwnerDoctorState(owner uint64) {
	rr.doctorMu.Lock()
	for id := range rr.sessionReadyOwed {
		if id.owner == owner {
			delete(rr.sessionReadyOwed, id)
		}
	}
	if len(rr.sessionReadyOwed) == 0 {
		rr.sessionReadyOverflow = 0
	}
	rr.doctorMu.Unlock()
}

// reportValidationRelayFailed logs and raises a recent event when a validation
// change cannot be relayed to a target peer (AC-20).
func (rr *routeReflector) reportValidationRelayFailed(target string, count int, err error) {
	if target == "" {
		target = rrPluginName
	}
	fix := peerDetailFix(target)
	if target == rrPluginName {
		fix = replayDoctorFix
	}
	var tb textbuf.Buffer
	tb.Str("bgp-rr: validation change for ").Int(int64(count))
	if count == 1 {
		tb.Str(" route was not relayed to target ")
	} else {
		tb.Str(" routes was not relayed to target ")
	}
	tb.Str(target)
	if err != nil {
		tb.Str(": ").Err(err)
	}
	tb.Str("; the target may keep stale route eligibility or miss announcements")
	msg := tb.String()
	reportErr := rr.raiseTransientError(codeDoctorBGPValidationRelayFailed, target, msg, fix)
	logger().Error(msg,
		"code", codeDoctorBGPValidationRelayFailed,
		"target", target,
		"count", count,
		"error", err,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// reportWithdrawalUntracked logs and raises an error event when bgp-rr cannot
// update its withdrawal inventory for sourcePeer (AC-24).
func (rr *routeReflector) reportWithdrawalUntracked(sourcePeer string, fam family.Family, reason string, msgID uint64) {
	peerLabel := sourcePeer
	if peerLabel == "" {
		peerLabel = rrUnknownPeerLabel
	}
	fix := resetPeerFix(rr.networkInstance, sourcePeer)
	var tb textbuf.Buffer
	tb.Str("bgp-rr: withdrawal inventory was not updated for source peer ").Str(bgp.PeerInInstance(rr.networkInstance, peerLabel))
	if fam.AFI != 0 || fam.SAFI != 0 {
		tb.Str(" family ").Str(fam.String())
	}
	if reason != "" {
		tb.Str(" (").Str(reason).Byte(')')
	}
	tb.Str("; clients may keep stale routes if this source disconnects")
	msg := tb.String()
	reportErr := rr.raiseTransientError(codeDoctorBGPWithdrawalUntracked, peerLabel, msg, fix)
	logger().Error(msg,
		"code", codeDoctorBGPWithdrawalUntracked,
		"source-peer", peerLabel,
		"message-id", msgID,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// reportInternalDefect raises a doctor-internal-defect event via rr.issues.
func (rr *routeReflector) reportInternalDefect(subject, msg string) error {
	return rr.raiseTransientError(diagnostic.CodeDoctorInternalDefect, subject, msg, replayDoctorFix)
}

// comparePeerIdentity orders peer identities deterministically for doctor rows.
func comparePeerIdentity(a, b peerIdentity) int {
	if c := a.address.Compare(b.address); c != 0 {
		return c
	}
	if c := cmp.Compare(a.owner, b.owner); c != 0 {
		return c
	}
	return cmp.Compare(a.connection, b.connection)
}

// runtimeDoctorCheck reports live bgp-rr runtime health findings (AC-8, AC-14, AC-18).
// Safe for concurrent use; reads in-memory state and makes no engine RPCs.
func (rr *routeReflector) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	rr.doctorMu.Lock()
	gateErr := rr.gateQueryErr
	claimErr := rr.replayClaimErr
	readyOverflow := rr.sessionReadyOverflow
	readySamples := make([]sessionReadySample, 0, len(rr.sessionReadyOwed))
	for id, rec := range rr.sessionReadyOwed {
		readySamples = append(readySamples, sessionReadySample{peer: id, record: rec})
	}
	rr.doctorMu.Unlock()

	var findings []rpc.DoctorCheckDiagnostic
	var tb textbuf.Buffer
	instPrefix := ""
	if rr.networkInstance != "" {
		instPrefix = "network instance " + rr.networkInstance + " "
	}

	if gateErr != "" {
		tb.Reset().Str("bgp-rr ").Str(instPrefix).Str("could not send flowspec-gate query (").Str(gateErr).
			Str("); bgp-rr lacks the FlowSpec gate and replays no FlowSpec rules until bgp-rib announces it.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRIBGateUnannounced,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowRRStatus,
		})
	}

	if claimErr != "" {
		tb.Reset().Str("bgp-rr ").Str(instPrefix).Str("could not claim peer-up replay ownership from bgp-adj-rib-in via request bgp adj-rib-in claim-replay (").
			Str(claimErr).Str("); peer-up routes may be announced twice.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPReplayUnclaimed,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowRRStatus,
		})
	}

	slices.SortFunc(readySamples, func(a, b sessionReadySample) int {
		return comparePeerIdentity(a.peer, b.peer)
	})
	for _, s := range readySamples {
		peerAddr := s.peer.address.String()
		tb.Reset().Str("bgp-rr ").Str(instPrefix).Str("session-ready report for peer ").Str(peerAddr).
			Str(" session ").Uint(s.record.session).
			Str(" is still owed")
		if s.record.reason != "" {
			tb.Str(" (").Str(s.record.reason).Byte(')')
		}
		tb.Str("; live forwards for this peer, and an End-of-RIB that is not sent yet, stay delayed behind the replay fence until it falls.")
		fix := peerDetailFix(peerAddr)
		if rr.networkInstance != "" {
			if _, err := netip.ParseAddr(peerAddr); err == nil {
				fix = "ze show network instance " + rr.networkInstance + " bgp peer | limit ip " + peerAddr
			}
		}
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPSessionReadyFailed,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fix,
		})
	}
	if readyOverflow > 0 {
		tb.Reset().Str(instPrefix).Uint(readyOverflow).Str(" additional peers beyond the ").Int(maxTrackedSessionReadyRR).
			Str("-peer tracking cap still owe a session-ready report from bgp-rr, delaying their live forwards behind replay.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPSessionReadyFailed,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowBGPPeers,
		})
	}

	return findings
}

// --- Post-config check: bgp-rr-attach-grants (AC-16) ---

// rrGrantGap is the wording and fix of one missing reflector bus grant.
type rrGrantGap struct {
	missing string
	effect  string
	fix     string
}

// checkReflectorAttachGrants walks the config tree for every peer (including
// group-inherited bus blocks) whose bus block names an endpoint resolving to
// bgp-rr, reporting one Warning per peer and endpoint when either the
// received-UPDATE feed grant or the send-to-peer grant is withheld (AC-16).
func checkReflectorAttachGrants(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	// refuse-by-default: guards registry.DoctorCheckDef -- a doctor run with no config tree has no bus blocks to inspect.
	if ctx.Tree == nil {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPRRGrantMissing,
			Severity: doctorSeverityWarning,
			Message:  "bgp-rr: could not inspect reflector bus grants because the doctor runner passed an unexpected config tree type.",
			Fix:      fixConfigValidate,
		}}
	}
	if tree == nil {
		return nil
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPRRGrantMissing,
			Severity: doctorSeverityWarning,
			Message: textbuf.New().
				Str("bgp-rr: could not inspect reflector bus grants because the YANG schema could not be loaded: ").
				Err(err).Byte('.').String(),
			Fix: fixConfigValidate,
		}}
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)
	return checkReflectorAttachGrantsTree(clone)
}

type rrDoctorBGPScope struct {
	instance   string
	bgpTree    *config.Tree
	pathPrefix string
	ownerBase  string
}

func rrDoctorBGPScopes(tree *config.Tree) []rrDoctorBGPScope {
	blocks := config.BGPBlocks(tree)
	scopes := make([]rrDoctorBGPScope, 0, len(blocks))
	for _, block := range blocks {
		if block.Tree == nil {
			continue
		}
		scopes = append(scopes, rrDoctorBGPScope{
			instance:   block.Instance,
			bgpTree:    block.Tree,
			pathPrefix: "/" + strings.Join(block.PathPrefix(), "/"),
			ownerBase:  block.OperatorPath,
		})
	}
	return scopes
}

// checkReflectorAttachGrantsTree evaluates AC-16 over an already pruned config
// tree, walking both top-level bgp and every network/instance/*/bgp block.
func checkReflectorAttachGrantsTree(tree *config.Tree) []rpc.DoctorCheckDiagnostic {
	scopes := rrDoctorBGPScopes(tree)
	// refuse-by-default: guards checkReflectorAttachGrants -- a config with no bgp container in any instance has no peers to check.
	if len(scopes) == 0 {
		return nil
	}
	plugins, err := config.ExtractPluginsFromTree(tree)
	// refuse-by-default: guards checkReflectorAttachGrants -- a tree with invalid plugin definitions is reported by config validation.
	if err != nil {
		return nil
	}
	rrEndpoints := make(map[string]bool)
	for i := range plugins {
		if plugins[i].CompiledIdentity() == rrPluginName {
			rrEndpoints[plugins[i].Name] = true
		}
	}
	if len(rrEndpoints) == 0 {
		return nil
	}
	busCfg, err := plugin.ExtractBusConfigFromMap(tree.ToMap())
	// refuse-by-default: guards checkReflectorAttachGrants -- an invalid central bus block is reported by config validation.
	if err != nil {
		return nil
	}

	var findings []rpc.DoctorCheckDiagnostic

	for _, scope := range scopes {
		bgpTree := scope.bgpTree
		// 1. Standalone peers under <scope> > peer.
		for _, pEntry := range bgpTree.GetListOrdered("peer") {
			peerPath := scope.pathPrefix + "/peer/" + pEntry.Key
			ownerPrefix := scope.ownerBase + " peer " + pEntry.Key
			ownBlock, parseErr := parseContainerBusBlock(pEntry.Value, peerPath+" > bus")
			if parseErr != nil {
				continue
			}
			effective := ownBlock
			if override, ok := busCfg.Participants[peerPath]; ok {
				effective = mergeBusBlock(effective, override.Block)
			}
			findings = append(findings, reflectorGrantFindingsForPeer(ownerPrefix, false, effective, ownBlock, rrEndpoints)...)
		}

		// 2. Peer groups (group-inherited blocks for static peers, plus dynamic groups).
		for _, gEntry := range bgpTree.GetListOrdered("group") {
			groupPath := scope.pathPrefix + "/group/" + gEntry.Key
			groupBlock, parseErr := parseContainerBusBlock(gEntry.Value, groupPath+" > bus")
			if parseErr != nil {
				continue
			}
			if override, ok := busCfg.Participants[groupPath]; ok {
				groupBlock = mergeBusBlock(groupBlock, override.Block)
			}

			groupPeers := gEntry.Value.GetListOrdered("peer")
			for _, pEntry := range groupPeers {
				peerPath := groupPath + "/peer/" + pEntry.Key
				ownerPrefix := scope.ownerBase + " group " + gEntry.Key + " peer " + pEntry.Key
				ownBlock, pErr := parseContainerBusBlock(pEntry.Value, peerPath+" > bus")
				if pErr != nil {
					continue
				}
				effective := mergeBusBlock(groupBlock, ownBlock)
				if override, ok := busCfg.Participants[peerPath]; ok {
					effective = mergeBusBlock(effective, override.Block)
				}
				findings = append(findings, reflectorGrantFindingsForPeer(ownerPrefix, true, effective, ownBlock, rrEndpoints)...)
			}

			if len(gEntry.Value.GetList("listen-range")) > 0 {
				ownerPrefix := scope.ownerBase + " group " + gEntry.Key
				findings = append(findings, reflectorGrantFindingsForPeer(ownerPrefix, false, groupBlock, groupBlock, rrEndpoints)...)
			}
		}
	}

	return findings
}

func parseContainerBusBlock(container *config.Tree, location string) (plugin.BusBlock, error) {
	// refuse-by-default: guards checkReflectorAttachGrantsTree -- absent bus container means no written bus block.
	if container == nil {
		return plugin.BusBlock{}, nil
	}
	busSub := container.GetContainer("bus")
	// refuse-by-default: guards checkReflectorAttachGrantsTree -- absent bus subcontainer means default bus permissions.
	if busSub == nil {
		return plugin.BusBlock{}, nil
	}
	return plugin.ParseBusBlockFromMap(busSub.ToMap(), location)
}

func mergeBusBlock(parent, child plugin.BusBlock) plugin.BusBlock {
	return plugin.BusBlock{
		Receive: mergeBusDirection(parent.Receive, child.Receive),
		Send:    mergeBusDirection(parent.Send, child.Send),
	}
}

func mergeBusDirection(parent, child plugin.BusDirectionBlock) plugin.BusDirectionBlock {
	out := parent.Clone()
	if child.AllowPresent {
		out.AllowPresent = true
		out.AllowNone = child.AllowNone
		out.Allow = slices.Clone(child.Allow)
	}
	if child.TargetsPresent {
		out.TargetsPresent = true
		out.TargetsNone = child.TargetsNone
		out.Targets = slices.Clone(child.Targets)
	}
	if len(child.Messages) > 0 {
		if out.Messages == nil {
			out.Messages = make(map[string]*plugin.BusMessageRule, len(child.Messages))
		}
		for msg, cRule := range child.Messages {
			if cRule == nil {
				continue
			}
			merged := out.Messages[msg].Clone()
			if merged == nil {
				merged = &plugin.BusMessageRule{}
			}
			if cRule.TargetsPresent {
				merged.TargetsPresent = true
				merged.TargetsNone = cRule.TargetsNone
				merged.Targets = slices.Clone(cRule.Targets)
			}
			if len(cRule.Tags) > 0 {
				if merged.Tags == nil {
					merged.Tags = make(map[string][]string, len(cRule.Tags))
				}
				for tag, vals := range cRule.Tags {
					merged.Tags[tag] = slices.Clone(vals)
				}
			}
			out.Messages[msg] = merged
		}
	}
	return out
}

func reflectorGrantFindingsForPeer(ownerPrefix string, hasGroup bool, effective, own plugin.BusBlock, rrEndpoints map[string]bool) []rpc.DoctorCheckDiagnostic {
	named := namedRREndpointsInBlock(effective, rrEndpoints)
	if len(named) == 0 {
		return nil
	}
	var findings []rpc.DoctorCheckDiagnostic
	for _, ep := range named {
		epPath := plugin.EndpointPath(ep)
		hasSend := busAllowPermitsUpdate(effective.Send) &&
			busTargetsPermitEndpoint(effective.Send, bgpUpdateMessage, epPath) &&
			busSendDirectionPermitsReceived(effective.Send, bgpUpdateMessage)
		hasReceive := busAllowPermitsUpdate(effective.Receive) &&
			busTargetsPermitEndpoint(effective.Receive, bgpUpdateMessage, epPath)
		if hasSend && hasReceive {
			continue
		}
		var gaps []rrGrantGap
		if !hasSend {
			gaps = append(gaps, rrGrantGap{
				missing: "send bgp:update (direction received) to " + ep,
				effect:  "the routes this peer sends are reflected to no other client",
				fix:     rrRelayGrantFix(ownerPrefix, hasGroup, "send", "to", effective.Send, own.Send, ep, true),
			})
		}
		if !hasReceive {
			gaps = append(gaps, rrGrantGap{
				missing: "receive bgp:update from " + ep,
				effect:  "this peer is sent no reflected or replayed route",
				fix:     rrRelayGrantFix(ownerPrefix, hasGroup, "receive", "from", effective.Receive, own.Receive, ep, false),
			})
		}
		var missingBuf, effectBuf, fixBuf textbuf.Buffer
		for i, gap := range gaps {
			if i > 0 {
				missingBuf.Str(" and ")
				effectBuf.Str("; ")
				fixBuf.Byte('\n')
			}
			missingBuf.Str(gap.missing)
			effectBuf.Str(gap.effect)
			fixBuf.Str(gap.fix)
		}
		var msgBuf textbuf.Buffer
		msgBuf.Str(ownerPrefix).Str(" names route reflector endpoint ").Str(ep).
			Str(" without ").Str(missingBuf.String()).
			Str(", so ").Str(effectBuf.String()).Byte('.')
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRRGrantMissing,
			Severity: doctorSeverityWarning,
			Message:  msgBuf.String(),
			Fix:      fixBuf.String(),
		})
	}
	return findings
}

func namedRREndpointsInBlock(block plugin.BusBlock, rrEndpoints map[string]bool) []string {
	seen := make(map[string]bool)
	scanTargets := func(targets []string) {
		for _, target := range targets {
			ep, ok := strings.CutPrefix(target, plugin.BusEndpointPathPrefix)
			if !ok {
				continue
			}
			if rrEndpoints[ep] {
				seen[ep] = true
			}
		}
	}
	scanDir := func(dir plugin.BusDirectionBlock) {
		if dir.TargetsPresent && !dir.TargetsNone {
			scanTargets(dir.Targets)
		}
		for _, rule := range dir.Messages {
			if rule != nil && rule.TargetsPresent && !rule.TargetsNone {
				scanTargets(rule.Targets)
			}
		}
	}
	scanDir(block.Send)
	scanDir(block.Receive)
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for ep := range seen {
		out = append(out, ep)
	}
	slices.Sort(out)
	return out
}

func busAllowPermitsUpdate(dir plugin.BusDirectionBlock) bool {
	if !dir.AllowPresent {
		return true
	}
	if dir.AllowNone {
		return false
	}
	if slices.Contains(dir.Allow, bgpUpdateMessage) {
		return true
	}
	if slices.Contains(dir.Allow, bgpNamespaceWildcard) {
		return true
	}
	return slices.Contains(dir.Allow, busWildcardAll)
}

func busTargetsPermitEndpoint(dir plugin.BusDirectionBlock, msg, epPath string) bool {
	if rule := dir.Messages[msg]; rule != nil && rule.TargetsPresent {
		if rule.TargetsNone {
			return false
		}
		for _, t := range rule.Targets {
			if plugin.PathCovers(t, epPath) {
				return true
			}
		}
		return false
	}
	if !dir.TargetsPresent {
		return true
	}
	if dir.TargetsNone {
		return false
	}
	for _, t := range dir.Targets {
		if plugin.PathCovers(t, epPath) {
			return true
		}
	}
	return false
}

func busSendDirectionPermitsReceived(dir plugin.BusDirectionBlock, msg string) bool {
	rule := dir.Messages[msg]
	// refuse-by-default: guards reflectorGrantFindingsForPeer -- absent message rule imposes no direction tag filter.
	if rule == nil {
		return true
	}
	vals, ok := rule.Tags[busTagDirection]
	// refuse-by-default: guards reflectorGrantFindingsForPeer -- absent direction tag filter permits all directions including received.
	if !ok {
		return true
	}
	return slices.Contains(vals, busTagDirectionReceived)
}

// rrRelayGrantFix builds the exact bus-block edit commands that grant only the
// missing permissions for ep, matching reactor.rsRelayGrantFix.
func rrRelayGrantFix(ownerPrefix string, hasGroup bool, direction, targets string, block, own plugin.BusDirectionBlock, ep string, checkReceivedTag bool) string {
	path := ownerPrefix + " bus " + direction
	if !hasGroup {
		own = block
	}
	epPath := plugin.EndpointPath(ep)
	var fix textbuf.Buffer
	needAllow := !busAllowPermitsUpdate(block)
	needTarget := !busTargetsPermitEndpoint(block, bgpUpdateMessage, epPath)
	needTag := checkReceivedTag && !busSendDirectionPermitsReceived(block, bgpUpdateMessage)

	if needAllow {
		fix.Str(rrRelayListEdit(path+" allow", bgpUpdateMessage, block.Allow, own.AllowPresent, own.AllowNone))
	}
	if needTarget {
		if fix.Len() > 0 {
			fix.Byte('\n')
		}
		rule := block.Messages[bgpUpdateMessage]
		hasTargets := block.AllowNone || block.TargetsPresent || (rule != nil && rule.TargetsPresent)
		targetPath := path
		if hasTargets {
			targetPath += " message " + bgpUpdateMessage
		}
		targetPath += " " + targets
		existing := block.Targets
		if rule != nil && rule.TargetsPresent {
			existing = rule.Targets
		}
		ownRule := own.Messages[bgpUpdateMessage]
		ownWritten := ownRule != nil && ownRule.TargetsPresent
		ownNone := ownRule != nil && ownRule.TargetsNone
		if !hasTargets {
			ownWritten = own.TargetsPresent
			ownNone = own.TargetsNone
		}
		fix.Str(rrRelayListEdit(targetPath, epPath, existing, ownWritten, ownNone))
	}
	if needTag {
		if fix.Len() > 0 {
			fix.Byte('\n')
		}
		fix.Str("set ").Str(path).Str(" message ").Str(bgpUpdateMessage).
			Str(" tag ").Str(busTagDirection).Str(" value ").Str(busTagDirectionReceived)
	}
	return fix.String()
}

func rrRelayListEdit(path, grant string, existing []string, written, none bool) string {
	var fix textbuf.Buffer
	if none {
		fix.Str("delete ").Str(path).Str(" none\n")
	}
	if !written {
		for _, value := range existing {
			fix.Str("set ").Str(path).Byte(' ').Str(value).Byte('\n')
		}
	}
	return fix.Str("set ").Str(path).Byte(' ').Str(grant).String()
}
