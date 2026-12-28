// Design: docs/architecture/doctor-and-health-checks.md -- L3VPN MPLS label allocation health and config checks
// Related: rib_l3vpn_label.go -- l3vpnLabelAllocator raising and clearing label failures
// Related: register.go -- registers doctor-bgp-l3vpn-label and post-config check

package rib

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/mplsfib"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// codeDoctorBGPL3VPNLabel reports L3VPN per-(VRF, AF) MPLS label allocation
	// or synchronous data-plane apply failures.
	codeDoctorBGPL3VPNLabel = "doctor-bgp-l3vpn-label"

	l3vpnLabelDoctorName       = "bgp-rib-l3vpn-labels"
	l3vpnLabelConfigDoctorName = "bgp-rib-l3vpn-label-writer"

	l3vpnLabelDoctorFix = "ze show mpls forwarding"
	l3vpnLabelDummyFix  = "delete fib dummy"

	maxTrackedL3VPNLabelFailures = 4096
	l3vpnLabelGlobalSubject      = "l3vpn-labels"
)

var l3vpnLabelDoctorMeta = diagnostic.CodeMeta{
	Code:  codeDoctorBGPL3VPNLabel,
	Title: "L3VPN MPLS VPN label could not be allocated or installed",
	Description: "The BGP RIB could not allocate a free 20-bit MPLS VPN label or could not synchronously install the VRF " +
		"egress pop entry in the active data plane (fib-kernel or fib-vpp). Until the VRF's MPLS pop entry is acknowledged, " +
		"the PE suppresses originating VPNv4 and VPNv6 routes for that VRF so traffic is never blackholed or misrouted.",
	Examples: []string{
		l3vpnLabelDoctorFix,
		exampleShowDoctor,
		exampleShowDiagPrefix + codeDoctorBGPL3VPNLabel,
	},
}

// registerL3VPNDoctorCodes registers the L3VPN label diagnostic metadata and
// report-bus event code from init().
func registerL3VPNDoctorCodes() {
	if err := diagnostic.Register(l3vpnLabelDoctorMeta); err != nil {
		panic("BUG: bgp rib: l3vpn label diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPL3VPNLabel}); err != nil {
		panic("BUG: bgp rib: l3vpn label event code registration failed: " + err.Error())
	}
}

// l3vpnLabelDoctorCheckDecl returns the Stage 1 runtime doctor check
// declaration for L3VPN label health.
func l3vpnLabelDoctorCheckDecl() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  l3vpnLabelDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeDoctorBGPL3VPNLabel},
	}
}

// l3vpnLabelConfigDoctorCheck reports when an L3VPN export configuration selects
// fib dummy or a data plane without a registered label writer.
var l3vpnLabelConfigDoctorCheck = registry.DoctorCheckDef{
	Name:         l3vpnLabelConfigDoctorName,
	Phase:        rpc.DoctorPhasePostConfig,
	Order:        2138,
	Dependencies: []string{familyConfigDoctorName},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorBGPL3VPNLabel},
	Check:        checkL3VPNLabelWriter,
}

func checkL3VPNLabelWriter(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	if ctx.DaemonConfig {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards l3vpnLabelConfigDoctorCheck -- missing-config phases pass no tree, so no L3VPN is configured
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	if tree.GetContainer(ni.ConfigRoot) == nil {
		return nil
	}
	l3vpnMap, err := ni.ParseL3VPNMap(tree.ToPluginMap())
	if err != nil {
		return nil
	}
	var exportVRFs []string
	for name := range l3vpnMap {
		if l3vpnMap[name].ExportEnabled() {
			exportVRFs = append(exportVRFs, name)
		}
	}
	if len(exportVRFs) == 0 {
		return nil
	}
	slices.Sort(exportVRFs)

	if hasFIBDummyConfig(tree) {
		var tb textbuf.Buffer
		tb.Str("L3VPN export is configured for network instance")
		if len(exportVRFs) > 1 {
			tb.Byte('s')
		}
		tb.Byte(' ').Str(strings.Join(exportVRFs, ", ")).
			Str(", but fib dummy installs no MPLS labels, so VRF pop entries will be refused and VPN routes will not be advertised.")
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPL3VPNLabel,
			Severity: doctorSeverityError,
			Message:  tb.String(),
			Fix:      l3vpnLabelDummyFix,
		}}
	}

	backend := configuredInterfaceBackend(tree)
	if _, writerErr := registry.DataPlaneWriter(pluginName, backend); writerErr != nil {
		fix := l3vpnLabelDoctorFix
		if opErr, isOp := errors.AsType[*opererr.Error](writerErr); isOp {
			fix = opErr.Fix()
		}
		var tb textbuf.Buffer
		tb.Str("L3VPN export is configured for network instance")
		if len(exportVRFs) > 1 {
			tb.Byte('s')
		}
		tb.Byte(' ').Str(strings.Join(exportVRFs, ", ")).
			Str(", but no MPLS data-plane writer is available for backend ").Quoted(backend).
			Str(": ").Err(writerErr)
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPL3VPNLabel,
			Severity: doctorSeverityError,
			Message:  tb.String(),
			Fix:      fix,
		}}
	}
	return nil
}

func hasFIBDummyConfig(tree *config.Tree) bool {
	fib := tree.GetContainer("fib")
	if fib == nil {
		return false
	}
	return fib.GetContainer("dummy") != nil
}

const l3vpnBackendKernel = "kernel"

func configuredInterfaceBackend(tree *config.Tree) string {
	iface := tree.GetContainer("interface")
	if iface == nil {
		return l3vpnBackendKernel
	}
	if v, ok := iface.Get("backend"); ok {
		if v != "" {
			return v
		}
	}
	return l3vpnBackendKernel
}

type l3vpnLabelFailure struct {
	label uint32
	err   string
	fix   string
}

type l3vpnLabelFailureSample struct {
	slot    l3vpnLabelSlot
	failure l3vpnLabelFailure
}

// l3vpnLabelDoctorTracker records active L3VPN label allocation and data-plane
// apply failures until recovered or released.
//
// Concurrency: safe for concurrent use. mu is a leaf mutex and NEVER held
// across RPC calls.
type l3vpnLabelDoctorTracker struct {
	mu       sync.Mutex
	issues   *issuequeue.Queue
	failures map[l3vpnLabelSlot]l3vpnLabelFailure
	overflow uint64
	globalOp string
	global   l3vpnLabelFailure
}

func (t *l3vpnLabelDoctorTracker) setIssues(q *issuequeue.Queue) {
	t.mu.Lock()
	t.issues = q
	t.mu.Unlock()
}

func (t *l3vpnLabelDoctorTracker) recordSlotFailure(tableID uint32, af l3vpnAF, label uint32, err error) {
	if err == nil {
		return
	}
	errText := err.Error()
	fix := l3vpnLabelFixForError(errText)
	slot := l3vpnLabelSlot{tableID: tableID, af: af}

	t.mu.Lock()
	if t.failures == nil {
		t.failures = make(map[l3vpnLabelSlot]l3vpnLabelFailure)
	}
	if _, exists := t.failures[slot]; !exists {
		if len(t.failures) >= maxTrackedL3VPNLabelFailures {
			t.overflow++
			issues := t.issues
			t.mu.Unlock()
			msg := formatL3VPNSlotFailureMessage(slot, label, errText)
			subj := formatL3VPNSlotSubject(slot)
			logger().Warn(msg,
				"code", codeDoctorBGPL3VPNLabel,
				"table-id", tableID,
				"af", af.String(),
				"in-label", label,
				"fix", fix,
				"error", err,
			)
			raiseL3VPNWarning(issues, subj, msg, fix)
			return
		}
	}
	t.failures[slot] = l3vpnLabelFailure{
		label: label,
		err:   errText,
		fix:   fix,
	}
	issues := t.issues
	t.mu.Unlock()

	msg := formatL3VPNSlotFailureMessage(slot, label, errText)
	subj := formatL3VPNSlotSubject(slot)
	logger().Warn(msg,
		"code", codeDoctorBGPL3VPNLabel,
		"table-id", tableID,
		"af", af.String(),
		"in-label", label,
		"fix", fix,
		"error", err,
	)
	raiseL3VPNWarning(issues, subj, msg, fix)
}

func (t *l3vpnLabelDoctorTracker) clearSlotFailure(tableID uint32, af l3vpnAF) {
	slot := l3vpnLabelSlot{tableID: tableID, af: af}
	t.mu.Lock()
	_, existed := t.failures[slot]
	if existed {
		delete(t.failures, slot)
		if len(t.failures) == 0 {
			t.overflow = 0
		}
	}
	issues := t.issues
	t.mu.Unlock()

	if existed {
		clearL3VPNWarning(issues, formatL3VPNSlotSubject(slot))
	}
}

func (t *l3vpnLabelDoctorTracker) clearTable(tableID uint32) {
	t.clearSlotFailure(tableID, l3vpnAFIPv4)
	t.clearSlotFailure(tableID, l3vpnAFIPv6)
}

func (t *l3vpnLabelDoctorTracker) recordGlobalFailure(op string, err error) {
	if err == nil {
		return
	}
	errText := err.Error()
	fix := l3vpnLabelFixForError(errText)

	t.mu.Lock()
	t.globalOp = op
	t.global = l3vpnLabelFailure{err: errText, fix: fix}
	issues := t.issues
	t.mu.Unlock()

	msg := formatL3VPNGlobalFailureMessage(op, errText)
	logger().Warn(msg,
		"code", codeDoctorBGPL3VPNLabel,
		"operation", op,
		"fix", fix,
		"error", err,
	)
	raiseL3VPNWarning(issues, l3vpnLabelGlobalSubject, msg, fix)
}

func (t *l3vpnLabelDoctorTracker) clearGlobalFailure() {
	t.mu.Lock()
	existed := t.global.err != ""
	t.globalOp = ""
	t.global = l3vpnLabelFailure{}
	issues := t.issues
	t.mu.Unlock()

	if existed {
		clearL3VPNWarning(issues, l3vpnLabelGlobalSubject)
	}
}

func (t *l3vpnLabelDoctorTracker) clearAll() {
	t.mu.Lock()
	subjects := make([]string, 0, len(t.failures)+1)
	for slot := range t.failures {
		subjects = append(subjects, formatL3VPNSlotSubject(slot))
	}
	if t.global.err != "" {
		subjects = append(subjects, l3vpnLabelGlobalSubject)
	}
	clear(t.failures)
	t.overflow = 0
	t.globalOp = ""
	t.global = l3vpnLabelFailure{}
	issues := t.issues
	t.mu.Unlock()

	for _, subj := range subjects {
		clearL3VPNWarning(issues, subj)
	}
}

func (t *l3vpnLabelDoctorTracker) diagnostics() []rpc.DoctorCheckDiagnostic {
	t.mu.Lock()
	samples := make([]l3vpnLabelFailureSample, 0, len(t.failures))
	for slot, f := range t.failures {
		samples = append(samples, l3vpnLabelFailureSample{slot: slot, failure: f})
	}
	overflow := t.overflow
	globalOp := t.globalOp
	globalFailure := t.global
	t.mu.Unlock()

	if len(samples) == 0 {
		if overflow == 0 {
			if globalFailure.err == "" {
				return nil
			}
		}
	}

	slices.SortFunc(samples, func(a, b l3vpnLabelFailureSample) int {
		if c := cmp.Compare(a.slot.tableID, b.slot.tableID); c != 0 {
			return c
		}
		return cmp.Compare(a.slot.af, b.slot.af)
	})

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples)+2)
	for _, s := range samples {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPL3VPNLabel,
			Severity: doctorSeverityError,
			Message:  formatL3VPNSlotFailureMessage(s.slot, s.failure.label, s.failure.err),
			Fix:      s.failure.fix,
		})
	}
	if overflow > 0 {
		var tb textbuf.Buffer
		tb.Uint(overflow).Str(" additional L3VPN label allocation failures occurred beyond the ").
			Int(maxTrackedL3VPNLabelFailures).Str("-slot tracking cap.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPL3VPNLabel,
			Severity: doctorSeverityError,
			Message:  tb.String(),
			Fix:      l3vpnLabelDoctorFix,
		})
	}
	if globalFailure.err != "" {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPL3VPNLabel,
			Severity: doctorSeverityError,
			Message:  formatL3VPNGlobalFailureMessage(globalOp, globalFailure.err),
			Fix:      globalFailure.fix,
		})
	}
	return findings
}

func l3vpnLabelFixForError(errText string) string {
	if strings.Contains(errText, "fib dummy") {
		return l3vpnLabelDummyFix
	}
	return l3vpnLabelDoctorFix
}

func formatL3VPNSlotSubject(slot l3vpnLabelSlot) string {
	var tb textbuf.Buffer
	return tb.Str("table-").Uint32(slot.tableID).Byte('/').Str(slot.af.String()).String()
}

func formatL3VPNSlotFailureMessage(slot l3vpnLabelSlot, label uint32, errText string) string {
	var tb textbuf.Buffer
	tb.Str("L3VPN VRF table ").Uint32(slot.tableID).Str(" (").Str(slot.af.String()).Str(")")
	if label != 0 {
		tb.Str(" MPLS label ").Uint32(label)
	}
	tb.Str(" failed data-plane installation: ").Str(errText)
	return tb.String()
}

func formatL3VPNGlobalFailureMessage(op, errText string) string {
	var tb textbuf.Buffer
	tb.Str("L3VPN MPLS label ").Str(op).Str(" failed: ").Str(errText)
	return tb.String()
}

func raiseL3VPNWarning(issues *issuequeue.Queue, subject, msg, fix string) {
	if issues == nil {
		return
	}
	subject = fitReportText(subject, rpc.ReportSubjectMax)
	msg = fitReportText(msg, rpc.ReportMessageMax)
	fix = fitReportText(fix, rpc.ReportFixMax)
	_ = issues.RaiseWarning(codeDoctorBGPL3VPNLabel, subject, msg, fix, func(cbErr error) {
		logger().Warn("bgp-rib: failed to raise L3VPN label issue on report bus",
			"code", mplsfib.CodeDoctorNoWriter, "subject", subject, "fix", fix, "error", cbErr)
	})
}

func clearL3VPNWarning(issues *issuequeue.Queue, subject string) {
	if issues == nil {
		return
	}
	subject = fitReportText(subject, rpc.ReportSubjectMax)
	_ = issues.ClearWarning(codeDoctorBGPL3VPNLabel, subject, func(cbErr error) {
		logger().Warn("bgp-rib: failed to clear L3VPN label issue on report bus",
			"code", mplsfib.CodeDoctorNoWriter, "subject", subject, "error", cbErr)
	})
}
