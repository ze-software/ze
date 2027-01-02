// Design: docs/research/vpp-deployment-reference.md -- VPP failure recovery, start-method prerequisite, and late-port doctor checks (D-10, D-12).

package vpp

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppRecoveryReportSource = "vpp-recovery"
	vppZEUnitName           = "ze.service"
	vppMinLockedMemBytes    = uint64(256 * 1024 * 1024)
	vppRecoveryCheckFix     = "ze show vpp && ze show warnings"
)

// AbsentPortStatus describes a configured Ethernet port that is not yet
// present in VPP.
type AbsentPortStatus struct {
	Name     string
	Selector string
	Since    time.Time
}

type recoveryDoctorStatus struct {
	state            LifecycleState
	lossCause        string
	since            time.Time
	nextStep         string
	withdrawn        bool
	withdrawReason   string
	restartsInWindow int
	crashLoopWindow  time.Duration
	nextAttempt      time.Time
	stabilityDue     time.Time
}

var (
	recoveryDoctorMu      sync.Mutex
	currentRecoveryDoctor recoveryDoctorStatus
	recoveryDoctorNowFn   = time.Now
	checkExecVPPCapsFn    = checkExecVPPCapabilities
	checkExecVPPMemlockFn = defaultCheckExecVPPMemlock
	probeLiveVPPSignalFn  = defaultProbeLiveVPPSignal
	vppRuntimeActiveFn    = defaultVPPRuntimeActive
	absentPortMu          sync.Mutex
	absentPortsByName     = make(map[string]AbsentPortStatus)
	activeVPPLeaseMu      sync.Mutex
	activeVPPLeaseRef     *ProcessLease
)

func setActiveVPPLease(lease *ProcessLease) {
	activeVPPLeaseMu.Lock()
	activeVPPLeaseRef = lease
	activeVPPLeaseMu.Unlock()
}

func defaultProbeLiveVPPSignal() error {
	activeVPPLeaseMu.Lock()
	lease := activeVPPLeaseRef
	activeVPPLeaseMu.Unlock()
	if lease != nil {
		return lease.ProbeSignal()
	}
	if conn := GetActiveConnector(); conn != nil {
		if peer, err := conn.currentPeerWitness(); err == nil && peer != nil {
			return peer.probeSignal()
		}
	}
	return nil
}

func setRecoveryDoctorStatus(st recoveryDoctorStatus) {
	recoveryDoctorMu.Lock()
	currentRecoveryDoctor = st
	recoveryDoctorMu.Unlock()
	syncRecoveryReportWarning(st, recoveryDoctorNowFn())
}

func clearRecoveryDoctorStatus() {
	recoveryDoctorMu.Lock()
	currentRecoveryDoctor = recoveryDoctorStatus{}
	recoveryDoctorMu.Unlock()
	report.ClearWarning(vppRecoveryReportSource, doctorVPPRecoveryCode, componentVPP)
}

func snapshotRecoveryDoctorStatus() recoveryDoctorStatus {
	recoveryDoctorMu.Lock()
	st := currentRecoveryDoctor
	recoveryDoctorMu.Unlock()
	return st
}

// IsWithdrawn reports whether VPP recovery has withdrawn dataplane readiness
// after exceeding the recovery deadline or crash-loop limit and has not yet
// recovered.
func IsWithdrawn() bool {
	return snapshotRecoveryDoctorStatus().withdrawn
}

func syncRecoveryReportWarning(st recoveryDoctorStatus, now time.Time) {
	diag, detail, ok := formatRecoveryDoctorDiagnostic(st, now)
	if !ok {
		report.ClearWarning(vppRecoveryReportSource, doctorVPPRecoveryCode, componentVPP)
		return
	}
	report.RaiseWarningFix(vppRecoveryReportSource, doctorVPPRecoveryCode, componentVPP, diag.Message, diag.Fix, detail)
}

func formatRecoveryDoctorDiagnostic(st recoveryDoctorStatus, now time.Time) (diagnostic.Diagnostic, map[string]any, bool) {
	if st.state == 0 {
		return diagnostic.Diagnostic{}, nil, false
	}
	if st.state == LifecycleStarting {
		return diagnostic.Diagnostic{}, nil, false
	}
	if st.state == LifecycleReady && !st.withdrawn {
		return diagnostic.Diagnostic{}, nil, false
	}

	detail := map[string]any{
		"state": st.state.String(),
	}
	if st.lossCause != "" {
		detail["cause"] = st.lossCause
	}
	if !st.since.IsZero() {
		detail["since"] = st.since.UTC().Format(time.RFC3339)
	}
	if st.nextStep != "" {
		detail["next-step"] = st.nextStep
	}
	if !st.nextAttempt.IsZero() {
		detail["next-attempt"] = st.nextAttempt.UTC().Format(time.RFC3339)
	}

	if st.state == LifecycleStabilizing {
		rem := time.Duration(0)
		if !st.stabilityDue.IsZero() && st.stabilityDue.After(now) {
			rem = st.stabilityDue.Sub(now).Round(time.Second)
		}
		var tb textbuf.Buffer
		tb.Str("VPP dataplane returning from crash-loop withdrawal in state ").
			Str(st.state.String()).
			Str("; remaining crash-loop stability wait ").
			Str(rem.String())
		if !st.since.IsZero() {
			tb.Str(" (since ").Str(st.since.UTC().Format(time.RFC3339)).Byte(')')
		}
		if st.nextStep != "" {
			tb.Str("; next step: ").Str(st.nextStep)
		}
		detail["remaining-wait"] = rem.String()
		return diagnostic.Diagnostic{
			Code:     doctorVPPRecoveryCode,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.String(),
			Fix:      "Wait " + rem.String() + " for VPP stability hold to finish or inspect ze show vpp",
		}, detail, true
	}

	if st.withdrawn {
		reason := st.withdrawReason
		if reason == "" {
			reason = "withdrawn"
		}
		var tb textbuf.Buffer
		tb.Str("VPP dataplane recovery withdrawn (reason ").Str(reason).
			Str(", state ").Str(st.state.String()).
			Str(", restarts ").Int(int64(st.restartsInWindow))
		if st.crashLoopWindow > 0 {
			tb.Str(" in ").Str(st.crashLoopWindow.String())
		}
		tb.Byte(')')
		if !st.since.IsZero() {
			tb.Str(" since ").Str(st.since.UTC().Format(time.RFC3339))
		}
		if !st.nextAttempt.IsZero() {
			rem := max(st.nextAttempt.Sub(now).Round(time.Second), 0)
			tb.Str("; next attempt at ").Str(st.nextAttempt.UTC().Format(time.RFC3339)).
				Str(" (in ").Str(rem.String()).Byte(')')
		} else if st.nextStep != "" {
			tb.Str("; next step: ").Str(st.nextStep)
		}
		detail["reason"] = reason
		detail["restarts"] = st.restartsInWindow
		return diagnostic.Diagnostic{
			Code:     doctorVPPRecoveryCode,
			Severity: diagnostic.SeverityError,
			Message:  tb.String(),
			Fix:      vppRecoveryCheckFix,
		}, detail, true
	}

	cause := st.lossCause
	if cause == "" {
		cause = "unrecorded"
	}
	nextStep := st.nextStep
	if nextStep == "" {
		nextStep = "recover VPP"
	}
	var tb textbuf.Buffer
	tb.Str("VPP dataplane loss in recovery (cause ").Str(cause)
	if !st.since.IsZero() {
		tb.Str(", since ").Str(st.since.UTC().Format(time.RFC3339))
	}
	tb.Str(", state ").Str(st.state.String()).
		Str(", next step: ").Str(nextStep)
	if !st.nextAttempt.IsZero() {
		rem := max(st.nextAttempt.Sub(now).Round(time.Second), 0)
		tb.Str(", next attempt at ").Str(st.nextAttempt.UTC().Format(time.RFC3339)).
			Str(" in ").Str(rem.String())
	}
	tb.Byte(')')
	return diagnostic.Diagnostic{
		Code:     doctorVPPRecoveryCode,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      vppRecoveryCheckFix,
	}, detail, true
}

// SetAbsentPorts updates the active absent-port set reported by vpp-port-absent
// while preserving each absent port's initial Since timestamp (D-12).
func SetAbsentPorts(absent []AbsentPortStatus) {
	now := recoveryDoctorNowFn()
	absentPortMu.Lock()
	defer absentPortMu.Unlock()

	next := make(map[string]AbsentPortStatus, len(absent))
	for i := range absent {
		entry := absent[i]
		if strings.TrimSpace(entry.Name) == "" {
			continue
		}
		if prev, exists := absentPortsByName[entry.Name]; exists && !prev.Since.IsZero() {
			entry.Since = prev.Since
		} else if entry.Since.IsZero() {
			entry.Since = now
		}
		next[entry.Name] = entry
		msg, fix, detail := formatAbsentPortDiagnostic(entry)
		report.RaiseWarningFix(vppRecoveryReportSource, doctorVPPPortAbsentCode, absentPortReportSubject(entry.Name), msg, fix, detail)
	}
	for name := range absentPortsByName {
		if _, kept := next[name]; !kept {
			report.ClearWarning(vppRecoveryReportSource, doctorVPPPortAbsentCode, absentPortReportSubject(name))
		}
	}
	absentPortsByName = next
}

func absentPortReportSubject(name string) string {
	return "port:" + name
}

func formatAbsentPortDiagnostic(entry AbsentPortStatus) (msg, fix string, detail map[string]any) {
	var tb textbuf.Buffer
	tb.Str("Configured VPP port ").Str(entry.Name)
	if strings.TrimSpace(entry.Selector) != "" {
		tb.Str(" (").Str(entry.Selector).Byte(')')
	}
	tb.Str(" is absent in VPP")
	if !entry.Since.IsZero() {
		tb.Str(" since ").Str(entry.Since.UTC().Format(time.RFC3339))
	}
	tb.Str("; Ze polls for it and binds and brings it up automatically when it appears")

	fix = "Wait for " + entry.Name + " to appear in VPP or verify its NIC/driver binding with ze show interface"
	detail = map[string]any{
		"port":     entry.Name,
		"selector": entry.Selector,
	}
	if !entry.Since.IsZero() {
		detail["since"] = entry.Since.UTC().Format(time.RFC3339)
	}
	return tb.String(), fix, detail
}

func lifecycleDoctorNextStep(st LifecycleState) string {
	switch st {
	case LifecycleStarting, LifecycleReady:
		return ""
	case LifecycleLost:
		return "verify whether running VPP answers within verify-time"
	case LifecycleVerifying:
		return "adopt same VPP process within verify-time or terminate on expiry"
	case LifecycleTerminating:
		return "terminate VPP via retained pidfd and wait for exit proof"
	case LifecycleBackoff:
		return "wait backoff delay before restarting VPP"
	case LifecycleRestarting:
		return "start replacement VPP and connect"
	case LifecycleReconfiguring:
		return "reapply interfaces, firewall, traffic control, and routes"
	case LifecycleWithdrawn:
		return "keep retrying VPP restart after backoff"
	case LifecycleStabilizing:
		return "wait for crash-loop stability hold before emitting vpp/recovered"
	default:
		return ""
	}
}

func defaultVPPRuntimeActive() bool {
	if GetActiveConnector() != nil {
		return true
	}
	activeVPPLeaseMu.Lock()
	hasLease := activeVPPLeaseRef != nil
	activeVPPLeaseMu.Unlock()
	if hasLease {
		return true
	}
	_, hasMethod := GetActiveVPPStartMethod()
	return hasMethod
}

func vppBackendRequiresRunningVPP(ctx diagnostic.DoctorCheckContext) (requiresVPP, vppEnabled bool) {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return false, false
	}
	if tree == nil {
		return false, false
	}
	ifaceBlock := tree.GetContainer("interface")
	if ifaceBlock == nil {
		return false, false
	}
	backend, _ := ifaceBlock.Get("backend")
	if backend != componentVPP {
		return false, false
	}
	vppBlock := tree.GetContainer(componentVPP)
	if vppBlock == nil {
		return true, false
	}
	enabled, _ := vppBlock.Get("enabled")
	return true, enabled == yangTrue
}

func vppRecoveryDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-recovery",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        807,
		Component:    componentVPP,
		Dependencies: []string{doctorDepConfigTree},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{doctorVPPRecoveryCode},
		Check: func(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			st := snapshotRecoveryDoctorStatus()
			if st.state != 0 {
				if diag, _, ok := formatRecoveryDoctorDiagnostic(st, recoveryDoctorNowFn()); ok {
					return []diagnostic.Diagnostic{diag}
				}
				return nil
			}
			var findings []diagnostic.Diagnostic
			warnings := report.Warnings()
			for i := range warnings {
				w := &warnings[i]
				if w.Source != vppRecoveryReportSource {
					continue
				}
				if w.Code != doctorVPPRecoveryCode {
					continue
				}
				sev := diagnostic.SeverityWarning
				if reason, _ := w.Detail["reason"].(string); reason != "" {
					sev = diagnostic.SeverityError
				}
				findings = append(findings, diagnostic.Diagnostic{
					Code:     doctorVPPRecoveryCode,
					Severity: sev,
					Message:  w.Message,
					Fix:      w.Fix,
				})
			}
			if len(findings) > 0 {
				return findings
			}
			requiresVPP, vppEnabled := vppBackendRequiresRunningVPP(ctx)
			if !requiresVPP {
				return nil
			}
			if vppRuntimeActiveFn() {
				return nil
			}
			fix := vppRecoveryCheckFix
			if !vppEnabled {
				fix = "set vpp enabled true"
			}
			return []diagnostic.Diagnostic{{
				Code:     doctorVPPRecoveryCode,
				Severity: diagnostic.SeverityError,
				Message:  "interface backend vpp is configured, but the vpp component is not running",
				Fix:      fix,
			}}
		},
	}
}

func vppPortAbsentDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-port-absent",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        808,
		Component:    componentVPP,
		Dependencies: []string{doctorDepConfigTree},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{doctorVPPPortAbsentCode},
		Check: func(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			absentPortMu.Lock()
			entries := make([]AbsentPortStatus, 0, len(absentPortsByName))
			for _, entry := range absentPortsByName {
				entries = append(entries, entry)
			}
			absentPortMu.Unlock()
			if len(entries) == 0 {
				return nil
			}
			slices.SortFunc(entries, func(a, b AbsentPortStatus) int {
				return cmp.Compare(a.Name, b.Name)
			})
			findings := make([]diagnostic.Diagnostic, 0, len(entries))
			for i := range entries {
				msg, fix, _ := formatAbsentPortDiagnostic(entries[i])
				findings = append(findings, diagnostic.Diagnostic{
					Code:     doctorVPPPortAbsentCode,
					Severity: diagnostic.SeverityWarning,
					Message:  msg,
					Fix:      fix,
				})
			}
			return findings
		},
	}
}

func vppStartMethodDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-start-method",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        807,
		Component:    componentVPP,
		Dependencies: []string{doctorDepConfigTree, doctorDepFilesystem},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{doctorVPPStartMethodCode},
		Check: func(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			settings, enabled, treeErr := vppDoctorSettings(ctx)
			if treeErr != nil {
				return []diagnostic.Diagnostic{{
					Code:     doctorVPPStartMethodCode,
					Severity: diagnostic.SeverityError,
					Message:  "VPP start-method check could not read VPP configuration: " + treeErr.Error(),
					Fix:      validateCmd,
				}}
			}
			// refuse-by-default: guards vppStartMethodDoctorCheck -- absent or disabled VPP needs no start-method prerequisite check
			if !enabled {
				return nil
			}
			if vppUsesSystemdUnit() {
				// Defer unit-missing and polkit-control faults to vpp-unit so neither finding is duplicated.
				if checkVPPUnitSetup() != nil {
					return nil
				}
				return checkSystemdStartMethodDiagnostics(settings)
			}
			return checkExecStartMethodDiagnostics()
		},
	}
}

func checkExecStartMethodDiagnostics() []diagnostic.Diagnostic {
	var findings []diagnostic.Diagnostic
	if capErr := checkExecVPPCapsFn(); capErr != nil {
		msg := capErr.Error()
		fix := privilege.CapabilityRemedy("CAP_NET_ADMIN", "CAP_NET_RAW") + "; in a container add --cap-add=NET_ADMIN --cap-add=NET_RAW"
		if opErr, ok := errors.AsType[*opererr.Error](capErr); ok {
			msg = opErr.Problem() + ": " + opErr.Why()
			fix = opErr.Fix()
		}
		findings = append(findings, diagnostic.Diagnostic{
			Code:     doctorVPPStartMethodCode,
			Severity: diagnostic.SeverityError,
			Message:  msg,
			Fix:      fix,
		})
	}
	hasCapIPCLock, limitBytes, memErr := checkExecVPPMemlockFn()
	if memErr == nil && !hasCapIPCLock && limitBytes < vppMinLockedMemBytes {
		var tb textbuf.Buffer
		tb.Str("RLIMIT_MEMLOCK is ").Uint(limitBytes).
			Str(" octets without CAP_IPC_LOCK, below VPP's 256 MiB (").Uint(vppMinLockedMemBytes).
			Str(" octets) locked-memory floor")
		findings = append(findings, diagnostic.Diagnostic{
			Code:     doctorVPPStartMethodCode,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.String(),
			Fix:      "Raise LimitMEMLOCK=infinity in systemd or under Docker use --ulimit memlock=-1 or --cap-add IPC_LOCK",
		})
	}
	return findings
}

func checkSystemdStartMethodDiagnostics(settings *VPPSettings) []diagnostic.Diagnostic {
	var findings []diagnostic.Diagnostic

	if sigErr := probeLiveVPPSignalFn(); sigErr != nil && !errors.Is(sigErr, errSignalProbeUnsupported) {
		findings = append(findings, diagnostic.Diagnostic{
			Code:     doctorVPPStartMethodCode,
			Severity: diagnostic.SeverityError,
			Message:  "Ze cannot signal the running VPP process via its retained pidfd: " + sigErr.Error(),
			Fix:      vppInstallFix,
		})
	}

	unitName, unitErr := resolveVPPUnitName()
	if unitErr != nil {
		return findings
	}
	if unitName == "" {
		return findings
	}

	deadline := time.Duration(DefaultRecoverySettings().Deadline) * time.Second
	if settings != nil && settings.Recovery.Deadline > 0 {
		deadline = time.Duration(settings.Recovery.Deadline) * time.Second
	}

	qCtx, cancel := context.WithTimeout(context.Background(), unitQueryTimeout)
	props, showErr := showVPPUnitPropsFn(qCtx, unitName, "LoadState", "User", "RestartUSec")
	cancel()
	if showErr == nil {
		if loadState, ok := props.LoadState(); ok && strings.TrimSpace(loadState) == unitLoadStateLoaded {
			if unitUser, hasUser := props.User(); hasUser {
				effectiveUser := strings.TrimSpace(unitUser)
				if effectiveUser == "" {
					effectiveUser = "root"
				}
				if vppEuidFn() != 0 {
					if zeUser, userErr := vppCurrentUserFn(); userErr == nil && zeUser != "" && effectiveUser != zeUser {
						findings = append(findings, diagnostic.Diagnostic{
							Code:     doctorVPPStartMethodCode,
							Severity: diagnostic.SeverityError,
							Message:  unitName + " runs with User=" + effectiveUser + " instead of Ze user " + zeUser + ", preventing signal-0 and SIGKILL recovery via pidfd",
							Fix:      vppInstallFix,
						})
					}
				}
			}
			if span, unlimited, present, spanErr := props.RestartUSec(); spanErr == nil && present && !unlimited && span > deadline {
				var fixBuf textbuf.Buffer
				fixBuf.Str("Increase set vpp recovery deadline above ").Int(int64(span/time.Second) + 1).
					Str(" or lower RestartSec= in ").Str(vppUnitTemplateFile)
				findings = append(findings, diagnostic.Diagnostic{
					Code:     doctorVPPStartMethodCode,
					Severity: diagnostic.SeverityWarning,
					Message:  unitName + " RestartUSec (" + span.String() + ") exceeds vpp recovery deadline (" + deadline.String() + ")",
					Fix:      fixBuf.String(),
				})
			}
		}
	}

	zeCtx, zeCancel := context.WithTimeout(context.Background(), unitQueryTimeout)
	zeProps, zeErr := showVPPUnitPropsFn(zeCtx, vppZEUnitName, "LoadState", "Requires", "BindsTo", "PartOf")
	zeCancel()
	if zeErr == nil {
		if zeLoad, ok := zeProps.LoadState(); !ok || strings.TrimSpace(zeLoad) == "" || strings.TrimSpace(zeLoad) == unitLoadStateLoaded {
			if couplings := findVPPUnitCouplings(zeProps, unitName); len(couplings) > 0 {
				findings = append(findings, diagnostic.Diagnostic{
					Code:     doctorVPPStartMethodCode,
					Severity: diagnostic.SeverityError,
					Message:  vppZEUnitName + " has " + strings.Join(couplings, "/") + " on " + unitName + ", which stops or restarts Ze when VPP fails",
					Fix:      "Remove " + unitName + " from " + vppZEUnitName + " and run " + vppInstallFix,
				})
			}
		}
	}
	return findings
}

func findVPPUnitCouplings(props interface {
	Requires() ([]string, bool)
	BindsTo() ([]string, bool)
	PartOf() ([]string, bool)
}, unitName string) []string {
	type depField struct {
		label string
		vals  []string
		ok    bool
	}
	reqVals, reqOK := props.Requires()
	bindVals, bindOK := props.BindsTo()
	partVals, partOK := props.PartOf()
	fields := []depField{
		{label: "Requires=", vals: reqVals, ok: reqOK},
		{label: "BindsTo=", vals: bindVals, ok: bindOK},
		{label: "PartOf=", vals: partVals, ok: partOK},
	}
	var found []string
	for _, f := range fields {
		if !f.ok {
			continue
		}
		if slices.Contains(f.vals, unitName) || slices.Contains(f.vals, vppUnitTemplateFile) {
			found = append(found, f.label)
		}
	}
	return found
}
