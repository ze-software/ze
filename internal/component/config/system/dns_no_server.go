// Design: docs/architecture/resolve.md -- daemon doctor-dns-no-server report and waiting-name tracking
// Overview: register.go -- the init() that registers the runtime doctor check
// Related: resolv.go -- Resolvers, the registry whose server selection and updates clear this state
// Related: register_doctor_codes.go -- CodeDoctorDNSNoServer metadata and event-code registration

package system

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// dnsNoServerDoctorCheckName registers the runtime doctor check for
	// waiting DNS lookups when no usable DNS server is available.
	dnsNoServerDoctorCheckName = "dns-no-server"

	dnsNoServerReportSource  = "dns"
	dnsNoServerReportSubject = "system-dns"
	dnsNoServerPath          = "system/name-server"

	// maxWaitingDNSNames is the maximum number of waiting hostnames listed in
	// doctor-dns-no-server; the 17th and later distinct names are counted and
	// not listed.
	maxWaitingDNSNames = 16
	// maxWaitingExtraTracked bounds the overflow deduplication map so repeated
	// retries of an unlisted 17th+ hostname do not inflate the overflow count
	// or grow memory without limit.
	maxWaitingExtraTracked = 1024

	noServerProblemSep = " does not resolve: "
)

// noServerReportAction tells post-lock callers how to synchronize the
// doctor-dns-no-server warning on the report bus after a Resolvers refresh.
type noServerReportAction uint8

const (
	noServerReportNone noServerReportAction = iota
	noServerReportClear
	noServerReportRefresh
)

// dnsNoServerDoctorCheck reports waiting hostnames that could not resolve
// because Ze has no usable DNS server. It reads live daemon state from
// ProcessResolvers(), so it runs in the runtime doctor phase only.
var dnsNoServerDoctorCheck = diagnostic.DoctorCheck{
	Name:         dnsNoServerDoctorCheckName,
	Phase:        diagnostic.DoctorPhaseRuntime,
	Order:        105,
	Component:    doctorComponentSystem,
	Dependencies: []string{"dns-source-registry"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{CodeDoctorDNSNoServer},
	Check:        checkDNSNoServer,
}

func checkDNSNoServer(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	diag, ok := ProcessResolvers().DNSNoServerDiagnostic()
	// refuse-by-default: guards dnsNoServerDoctorCheck -- no waiting lookups or a usable DNS server means no finding to emit.
	if !ok {
		return nil
	}
	return []diagnostic.Diagnostic{diag}
}

// SetFleetFrozenCheck installs a callback that reports whether this device's
// own configuration is currently frozen by fleet management. Passing nil
// clears the callback (treating the device as not frozen). Safe for concurrent
// use.
func (r *Resolvers) SetFleetFrozenCheck(fn func() bool) {
	r.mu.Lock()
	r.fleetFrozenCheck = fn
	r.mu.Unlock()
}

// SetReportNoServer enables or disables publishing doctor-dns-no-server
// warnings to the process report bus. Safe for concurrent use.
func (r *Resolvers) SetReportNoServer(enabled bool) {
	r.mu.Lock()
	r.reportNoServer = enabled
	r.mu.Unlock()
}

// ClearNoServerState clears recorded waiting hostnames and clears any active
// doctor-dns-no-server warning on the report bus when publishing is enabled.
// Safe for concurrent use.
func (r *Resolvers) ClearNoServerState() {
	r.mu.Lock()
	r.clearWaitingNamesLocked()
	shouldClear := r.reportNoServer
	r.mu.Unlock()
	if shouldClear {
		report.ClearWarning(dnsNoServerReportSource, CodeDoctorDNSNoServer, dnsNoServerReportSubject)
	}
}

// DaemonDNSState snapshots the config-agnostic facts describing why the
// daemon's DNS selection currently yields no usable server. Safe for
// concurrent use.
func (r *Resolvers) DaemonDNSState(fleetFrozen bool) network.DaemonDNSState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.daemonDNSStateLocked(fleetFrozen)
}

func (r *Resolvers) daemonDNSStateLocked(fleetFrozen bool) network.DaemonDNSState {
	list := r.list
	if list.IsZero() {
		list = routerDefault
	}
	sources := list.Sources()
	now := r.now()
	received := list.Received(r.records(), now)
	return network.DaemonDNSState{
		UsesConfigured:            slices.Contains(sources, dnssource.ClassConfigured),
		UsesReceived:              slices.Contains(sources, dnssource.ClassReceived),
		HasUsableConfigured:       len(r.static) > 0,
		FirstSourcelessConfigured: r.firstSourceless,
		HasLearned:                len(received) > 0,
		FleetFrozen:               fleetFrozen,
	}
}

// RefuseNoServerLookup builds the structured operator refusal for host from
// the live daemon DNS state, records host in the bounded waiting-names list
// (at most 16 listed, counting any 17th+), and raises doctor-dns-no-server on
// the report bus when publishing is enabled. Safe for concurrent use.
func (r *Resolvers) RefuseNoServerLookup(host string) *opererr.Error {
	fleetFrozen := r.isFleetFrozen()

	r.mu.Lock()
	state := r.daemonDNSStateLocked(fleetFrozen)
	r.recordWaitingNameLocked(host)
	waiting := slices.Clone(r.waitingNames)
	extraCount := r.waitingExtraCount
	shouldReport := r.reportNoServer
	r.mu.Unlock()

	spec := network.ClassifyDaemonNoServer(state)
	opErr := network.NoServerError(host, spec)
	if shouldReport && len(waiting) > 0 {
		raiseDNSNoServerReport(spec, waiting, extraCount)
	}
	return opErr
}

// DNSNoServerDiagnostic returns the current doctor-dns-no-server finding when
// at least one hostname is waiting and no usable DNS server is selected, or
// false otherwise. Safe for concurrent use.
func (r *Resolvers) DNSNoServerDiagnostic() (diagnostic.Diagnostic, bool) {
	fleetFrozen := r.isFleetFrozen()

	r.mu.Lock()
	if len(r.snapshot.Router.Servers) > 0 {
		r.mu.Unlock()
		return diagnostic.Diagnostic{}, false
	}
	if len(r.waitingNames) == 0 {
		r.mu.Unlock()
		return diagnostic.Diagnostic{}, false
	}
	state := r.daemonDNSStateLocked(fleetFrozen)
	waiting := slices.Clone(r.waitingNames)
	extraCount := r.waitingExtraCount
	r.mu.Unlock()

	spec := network.ClassifyDaemonNoServer(state)
	message, fix := formatDNSNoServerReport(spec, waiting, extraCount)
	return diagnostic.Diagnostic{
		Code:     CodeDoctorDNSNoServer,
		Severity: diagnostic.SeverityWarning,
		Message:  message,
		Path:     dnsNoServerPath,
		Fix:      fix,
	}, true
}

func (r *Resolvers) isFleetFrozen() bool {
	r.mu.Lock()
	fn := r.fleetFrozenCheck
	r.mu.Unlock()
	if fn == nil {
		return false
	}
	return fn()
}

func (r *Resolvers) recordWaitingNameLocked(host string) {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return
	}
	if _, listed := r.waitingSeen[trimmed]; listed {
		return
	}
	if len(r.waitingNames) < maxWaitingDNSNames {
		if r.waitingSeen == nil {
			r.waitingSeen = make(map[string]struct{}, maxWaitingDNSNames)
		}
		r.waitingSeen[trimmed] = struct{}{}
		r.waitingNames = append(r.waitingNames, trimmed)
		return
	}
	if _, counted := r.waitingExtraSeen[trimmed]; counted {
		return
	}
	if len(r.waitingExtraSeen) < maxWaitingExtraTracked {
		if r.waitingExtraSeen == nil {
			r.waitingExtraSeen = make(map[string]struct{})
		}
		r.waitingExtraSeen[trimmed] = struct{}{}
		r.waitingExtraCount++
	}
}

func (r *Resolvers) clearWaitingNamesLocked() {
	r.waitingNames = nil
	r.waitingSeen = nil
	r.waitingExtraSeen = nil
	r.waitingExtraCount = 0
}

// syncNoServerReport synchronizes the report bus after r.refresh() releases
// r.mu. It MUST be called without r.mu held.
func (r *Resolvers) syncNoServerReport(action noServerReportAction) {
	switch action {
	case noServerReportNone:
		return
	case noServerReportClear:
		report.ClearWarning(dnsNoServerReportSource, CodeDoctorDNSNoServer, dnsNoServerReportSubject)
	case noServerReportRefresh:
		fleetFrozen := r.isFleetFrozen()
		r.mu.Lock()
		if !r.reportNoServer {
			r.mu.Unlock()
			return
		}
		if len(r.snapshot.Router.Servers) > 0 {
			r.mu.Unlock()
			return
		}
		if len(r.waitingNames) == 0 {
			r.mu.Unlock()
			return
		}
		state := r.daemonDNSStateLocked(fleetFrozen)
		waiting := slices.Clone(r.waitingNames)
		extraCount := r.waitingExtraCount
		r.mu.Unlock()

		spec := network.ClassifyDaemonNoServer(state)
		raiseDNSNoServerReport(spec, waiting, extraCount)
	default:
		panic("BUG: system: unknown noServerReportAction")
	}
}

func raiseDNSNoServerReport(spec network.NoServerSpec, waiting []string, extraCount int) {
	message, fix := formatDNSNoServerReport(spec, waiting, extraCount)
	detail := map[string]any{
		"waiting":       slices.Clone(waiting),
		"waiting-count": len(waiting) + extraCount,
		"waiting-extra": extraCount,
		"fleet-frozen":  spec.FleetFrozen,
	}
	report.RaiseWarningFix(
		dnsNoServerReportSource,
		CodeDoctorDNSNoServer,
		dnsNoServerReportSubject,
		report.FitMessage(message),
		fix,
		detail,
	)
}

func formatDNSNoServerReport(spec network.NoServerSpec, waiting []string, extraCount int) (message, fix string) {
	sample := network.NoServerError(waiting[0], spec)
	_, cause, ok := strings.Cut(sample.Problem(), noServerProblemSep)
	if !ok {
		cause = sample.Problem()
	}

	var tb textbuf.Buffer
	tb.Str(cause).Str("; waiting names: ")
	for i, name := range waiting {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(name)
	}
	if extraCount > 0 {
		tb.Str(" (and ").Int(int64(extraCount)).Str(" more)")
	}
	return tb.String(), sample.Fix()
}
