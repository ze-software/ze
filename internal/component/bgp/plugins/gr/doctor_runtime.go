// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-gr.
// Related: gr.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: doctor.go -- post-config bgp-gr-capability check and code constants.

package gr

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// grRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-gr.
	// Distinct from bgp-gr-capability (the post-config check in register.go).
	grRuntimeDoctorName = "bgp-gr-runtime"

	// Operator fixing commands rendered alone on their own line in doctor output.
	fixShowDoctor        = "ze show doctor"
	fixShowErrors        = "ze show errors"
	fixShowBGPPeerPrefix = "ze show bgp peer | limit ip "
)

// grCapabilityOmission records one configured GR or LLGR address family that
// the running bgp-gr plugin omitted when building the capability payload.
type grCapabilityOmission struct {
	networkInstance string
	peer            string
	phase           string
	family          string
	reason          string
}

// grRuntimeConfig is what this plugin reads from the active BGP configuration
// beyond its capabilities, installed whole by the configuration transaction
// (Stage 2 configure, reload apply, and rollback): the omissions the runtime
// doctor check reports, the settings the LLGR egress step reads, and how long the
// stale routes of each peer may stay (peerRetentionLimits).
type grRuntimeConfig struct {
	omissions      []grCapabilityOmission
	advertiseStale advertiseStaleSettings
	staleLimits    staleLimitSettings
}

// openDecodeFailureRecord holds the last unreadable GR (code 64) or LLGR
// (code 71) capability decode failure for one peer owner. Guarded by grPlugin.mu.
type openDecodeFailureRecord struct {
	networkInstance string
	peer            string
	connectionID    uint64
	kind            string
	detail          string
	reason          string
}

type openDecodeFailureSample struct {
	owner  uint64
	record openDecodeFailureRecord
}

// fixShowBGPPeerDetail returns the exact per-peer detail command alone on one line.
func fixShowBGPPeerDetail(peer string) string {
	return fixShowBGPPeerDetailInInstance("", peer)
}

func fixShowBGPPeerDetailInInstance(inst, peer string) string {
	var tb textbuf.Buffer
	if inst != "" {
		return tb.Str("ze show network instance ").Str(inst).Str(" bgp peer | limit ip ").Str(peer).String()
	}
	return tb.Str(fixShowBGPPeerPrefix).Str(peer).String()
}

// grRuntimeDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-gr.
func grRuntimeDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  grRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPGRCapability,
			codeDoctorBGPLLGREgressUnloaded,
			codeDoctorBGPGRCapabilityDecode,
		},
	}}
}

// parseGRRuntimeConfigOver validates the BGP configuration sections and captures
// the runtime capability family omissions, the advertise-llgr-stale settings and
// the max-stale-time limits over the running ones, without mutating plugin state.
// A reload delivers only the sections that changed, so a network instance the
// delivery does not name keeps what it has, and one delivered with no bgp block
// loses it.
func parseGRRuntimeConfigOver(running grRuntimeConfig, sections []sdk.ConfigSection) (grRuntimeConfig, bool, error) {
	if err := refuseUncarriedGRSections(sections); err != nil {
		return grRuntimeConfig{}, false, err
	}
	omissions := slices.Clone(running.omissions)
	present := false
	for _, section := range sections {
		switch section.Root {
		case configRootBGP:
			present = true
			omissions = withoutInstanceOmissions(omissions, "")
			omissions = append(omissions, collectGRCapabilityOmissions(section.Data)...)
		case instanceRootBGP:
			present = true
			inst, bgpSubtree, hasBGP, err := parseGRInstanceBGPSection(section)
			if err != nil {
				return grRuntimeConfig{}, false, err
			}
			omissions = withoutInstanceOmissions(omissions, inst)
			if !hasBGP {
				continue
			}
			if bgpSubtree == nil {
				continue
			}
			omissions = append(omissions, collectGRCapabilityOmissionsFromSubtree(inst, bgpSubtree)...)
		}
	}
	advertiseStale, err := parseAdvertiseStale(running.advertiseStale, sections)
	if err != nil {
		return grRuntimeConfig{}, false, err
	}
	staleLimits, err := parseStaleLimits(running.staleLimits, sections)
	if err != nil {
		return grRuntimeConfig{}, false, err
	}
	return grRuntimeConfig{omissions: omissions, advertiseStale: advertiseStale, staleLimits: staleLimits}, present, nil
}

// withoutInstanceOmissions drops the omissions of one normalized network
// instance. It reuses the slice, which MUST be the caller's own copy.
func withoutInstanceOmissions(omissions []grCapabilityOmission, instance string) []grCapabilityOmission {
	return slices.DeleteFunc(omissions, func(o grCapabilityOmission) bool {
		return o.networkInstance == instance
	})
}

// runningRuntimeConfig answers what the last install left, less the omissions
// of the peers removed since (onPeerRemoved). A reload's delivery is parsed over
// it. It is empty before the first install. Safe for concurrent use.
func (gp *grPlugin) runningRuntimeConfig() grRuntimeConfig {
	var running grRuntimeConfig
	if settings := gp.staleAdvertising.settings.Load(); settings != nil {
		running.advertiseStale = *settings
	}
	if limits := gp.staleLimits.Load(); limits != nil {
		running.staleLimits = *limits
	}
	gp.mu.Lock()
	running.omissions = slices.Clone(gp.capabilityOmissions)
	gp.mu.Unlock()
	return running
}

// setCapabilityOmissions replaces the active runtime capability omission list
// with one that covers every network instance, as parseGRRuntimeConfigOver
// builds it. Safe for concurrent use.
func (gp *grPlugin) setCapabilityOmissions(omissions []grCapabilityOmission) {
	gp.mu.Lock()
	gp.capabilityOmissions = slices.Clone(omissions)
	gp.mu.Unlock()
}

// recordOpenDecodeFailure stores the latest unreadable GR/LLGR OPEN capability
// failure for source.owner so the runtime doctor check surfaces it even when
// repeated warnings are rate-limited. Safe for concurrent use.
func (gp *grPlugin) recordOpenDecodeFailure(source grSource, kind, detail string, err error) {
	reason := ""
	if err != nil {
		reason = err.Error()
	}
	rec := openDecodeFailureRecord{
		networkInstance: source.networkInstance,
		peer:            source.peer(),
		connectionID:    source.connectionID,
		kind:            kind,
		detail:          detail,
		reason:          reason,
	}
	gp.mu.Lock()
	st := gp.ensureStateForInstanceLocked(source.networkInstance)
	if st.openDecodeFailures == nil {
		st.openDecodeFailures = make(map[uint64]openDecodeFailureRecord)
	}
	st.openDecodeFailures[source.owner] = rec
	gp.mu.Unlock()
}

func (gp *grPlugin) clearOpenDecodeFailureInInstance(inst string, owner uint64) {
	gp.mu.Lock()
	if st := gp.stateForInstanceLocked(inst); st != nil {
		delete(st.openDecodeFailures, owner)
	}
	gp.mu.Unlock()
}

func (gp *grPlugin) clearSentOpenDecodeFailureInInstance(inst string, owner uint64) {
	gp.mu.Lock()
	if st := gp.stateForInstanceLocked(inst); st != nil {
		if rec, ok := st.openDecodeFailures[owner]; ok {
			if isSentOpenDecodeKind(rec.kind) {
				delete(st.openDecodeFailures, owner)
			}
		}
	}
	gp.mu.Unlock()
}

func (gp *grPlugin) clearOpenDecodeFailureForConnectionInInstance(inst string, owner, connectionID uint64) {
	gp.mu.Lock()
	if st := gp.stateForInstanceLocked(inst); st != nil {
		if rec, ok := st.openDecodeFailures[owner]; ok {
			if rec.connectionID == connectionID {
				delete(st.openDecodeFailures, owner)
			}
		}
	}
	gp.mu.Unlock()
}

func isSentOpenDecodeKind(kind string) bool {
	switch kind {
	case openDecodeKindSentOpenUnpack, openDecodeKindSentLLGRCap71, openDecodeKindSentLLGRCap71Hex:
		return true
	default:
		return false
	}
}

// reportRetentionNotSent logs and raises a transient error event under
// codeDoctorBGPGRRetentionNotSent when bgp-gr cannot encode or emit a retention
// verdict for a restarting peer. Safe for concurrent use.
func (gp *grPlugin) reportRetentionNotSent(source grSource, stage string, err error) {
	peer := source.peer()
	var msgBuf textbuf.Buffer
	msg := fitReportText(
		msgBuf.Str("gr: retention verdict ").Str(stage).Str(" for peer ").Str(peer).
			Str(": ").Err(err).
			Str("; bgp-rr and bgp-rs withdraw this restarting peer's routes instead of retaining them").String(),
		rpc.ReportMessageMax,
	)
	subject := fitReportText(peer, rpc.ReportSubjectMax)
	reportErr := gp.issues.RaiseError(codeDoctorBGPGRRetentionNotSent, subject, msg, fixShowDoctor, func(cbErr error) {
		logger().Warn("gr: failed to report retention verdict error to daemon",
			"code", codeDoctorBGPGRRetentionNotSent,
			"fix", fixShowDoctor,
			"peer", peer,
			"stage", stage,
			"error", cbErr)
	})
	logger().Error(msg,
		"code", codeDoctorBGPGRRetentionNotSent,
		"fix", fixShowDoctor,
		"peer", peer,
		"stage", stage,
		"err", err,
		issuequeue.Outcome(reportErr))
}

// reportRIBCommandFailed logs and raises a transient error event under
// codeDoctorBGPGRRIBCommandFailed when a RIB command (mark-stale,
// attach-community, purge-stale, etc.) fails or is refused. Safe for concurrent use.
func (gp *grPlugin) reportRIBCommandFailed(peer, command string, args []string, err error) {
	var msgBuf textbuf.Buffer
	msgBuf.Str("gr: RIB command ").Quoted(command).Str(" failed")
	if peer != "" {
		msgBuf.Str(" for peer ").Str(peer)
	}
	msgBuf.Str(": ").Err(err).Str("; stale route state in bgp-rib may be out of sync")
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)

	var subjBuf textbuf.Buffer
	if peer != "" {
		subjBuf.Str(peer).Byte('/')
	}
	subjBuf.Str(command)
	subject := fitReportText(subjBuf.String(), rpc.ReportSubjectMax)

	reportErr := gp.issues.RaiseError(codeDoctorBGPGRRIBCommandFailed, subject, msg, fixShowDoctor, func(cbErr error) {
		logger().Warn("gr: failed to report RIB command failure to daemon",
			"code", codeDoctorBGPGRRIBCommandFailed,
			"fix", fixShowDoctor,
			"peer", peer,
			"command", command,
			"error", cbErr)
	})
	logger().Warn(msg,
		"code", codeDoctorBGPGRRIBCommandFailed,
		"fix", fixShowDoctor,
		"peer", peer,
		"command", command,
		"args", args,
		"err", err,
		issuequeue.Outcome(reportErr))
}

// reportInternalDefect logs and raises a transient error event under
// diagnostic.CodeDoctorInternalDefect for engine-contract invariants (AC-80).
// Safe for concurrent use.
func (gp *grPlugin) reportInternalDefect(subject, detail string, err error) {
	var msgBuf textbuf.Buffer
	msgBuf.Str("gr: ").Str(detail)
	if err != nil {
		msgBuf.Str(": ").Err(err)
	}
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)
	boundedSubject := fitReportText(subject, rpc.ReportSubjectMax)
	reportErr := gp.issues.RaiseError(diagnostic.CodeDoctorInternalDefect, boundedSubject, msg, fixShowErrors, func(cbErr error) {
		logger().Warn("gr: failed to report internal defect to daemon",
			"code", diagnostic.CodeDoctorInternalDefect,
			"fix", fixShowErrors,
			"subject", boundedSubject,
			"error", cbErr)
	})
	logger().Warn(msg,
		"code", diagnostic.CodeDoctorInternalDefect,
		"fix", fixShowErrors,
		"subject", boundedSubject,
		issuequeue.Outcome(reportErr))
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-gr.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (gp *grPlugin) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != grRuntimeDoctorName {
		return nil, opererr.New(
			"bgp-gr has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-gr.",
			fixShowDoctor,
		)
	}
	return gp.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-gr runtime health findings across
// AC-48 (runtime capability omissions), AC-49 (LLGR egress state unloaded),
// and AC-50 (per-peer unreadable GR/LLGR OPEN capabilities).
// Safe for concurrent use.
func (gp *grPlugin) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	gp.mu.Lock()
	omissions := slices.Clone(gp.capabilityOmissions)
	decodeSamples := make([]openDecodeFailureSample, 0, len(gp.openDecodeFailures))
	for owner, rec := range gp.openDecodeFailures {
		decodeSamples = append(decodeSamples, openDecodeFailureSample{owner: owner, record: rec})
	}
	for inst, st := range gp.instances {
		if st == nil {
			continue
		}
		for owner, rec := range st.openDecodeFailures {
			rec.networkInstance = inst
			decodeSamples = append(decodeSamples, openDecodeFailureSample{owner: owner, record: rec})
		}
	}
	gp.mu.Unlock()

	var findings []rpc.DoctorCheckDiagnostic

	if egressStateUnloaded() {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPLLGREgressUnloaded,
			Severity: string(diagnostic.SeverityError),
			Message: "bgp-gr: LLGR egress state is not loaded in the process running the egress filter; " +
				"long-lived stale routes are withdrawn from every neighbor, as if no destination were LLGR-capable.",
			Fix: fixShowDoctor,
		})
	}

	slices.SortFunc(omissions, compareCapabilityOmission)
	for _, o := range omissions {
		var tb textbuf.Buffer
		tb.Str("bgp-gr: ")
		if o.networkInstance != "" {
			tb.Str("network instance ").Str(o.networkInstance).Byte(' ')
		}
		tb.Str("omitted configured graceful-restart ").Str(o.phase).
			Str(" family ").Str(o.family).
			Str(" for peer ").Str(o.peer).
			Str(" (").Str(o.reason).
			Str("); stale routes for this family will not be retained during restart.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPGRCapability,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      grDoctorFix,
		})
	}

	slices.SortFunc(decodeSamples, compareOpenDecodeFailureSample)
	for _, sample := range decodeSamples {
		rec := sample.record
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPGRCapabilityDecode,
			Severity: string(diagnostic.SeverityWarning),
			Message:  openDecodeFailureMessage(rec),
			Fix:      fixShowBGPPeerDetailInInstance(rec.networkInstance, rec.peer),
		})
	}

	return findings
}

func openDecodeFailureMessage(rec openDecodeFailureRecord) string {
	var tb textbuf.Buffer
	sent := isSentOpenDecodeKind(rec.kind)
	tb.Str("bgp-gr: ")
	if rec.networkInstance != "" {
		tb.Str("network instance ").Str(rec.networkInstance).Byte(' ')
	}
	if sent {
		tb.Str("the OPEN Ze sent to peer ").Str(rec.peer).
			Str(" carries a Graceful Restart / LLGR capability bgp-gr could not read (").Str(rec.detail)
	} else {
		tb.Str("peer ").Str(rec.peer).
			Str(" sent an unreadable Graceful Restart / LLGR capability (").Str(rec.detail)
	}
	if rec.reason != "" {
		tb.Str(": ").Str(rec.reason)
	}
	if sent {
		return tb.Str("); long-lived retention is not applied to this peer's routes when it restarts.").String()
	}
	return tb.Str("); helper mode is not applied when this peer restarts.").String()
}

func compareCapabilityOmission(a, b grCapabilityOmission) int {
	if c := cmp.Compare(a.networkInstance, b.networkInstance); c != 0 {
		return c
	}
	if c := cmp.Compare(a.peer, b.peer); c != 0 {
		return c
	}
	if c := cmp.Compare(a.phase, b.phase); c != 0 {
		return c
	}
	if c := cmp.Compare(a.family, b.family); c != 0 {
		return c
	}
	return cmp.Compare(a.reason, b.reason)
}

func compareOpenDecodeFailureSample(a, b openDecodeFailureSample) int {
	if c := cmp.Compare(a.record.networkInstance, b.record.networkInstance); c != 0 {
		return c
	}
	if c := cmp.Compare(a.record.peer, b.record.peer); c != 0 {
		return c
	}
	return cmp.Compare(a.owner, b.owner)
}
