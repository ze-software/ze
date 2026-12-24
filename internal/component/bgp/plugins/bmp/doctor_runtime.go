// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-bmp.
// Related: bmp.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: doctor.go -- post-config bgp-bmp-collectors and bgp-bmp-loc-rib-identity checks.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-bmp.

package bmp

import (
	"cmp"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// bmpRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-bmp.
	// Distinct from bgp-bmp-collectors and bgp-bmp-loc-rib-identity (doctor.go).
	bmpRuntimeDoctorName = "bgp-bmp-runtime"

	doctorSeverityError   = "error"
	doctorSeverityWarning = "warning"
)

// bmpDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-bmp.
func bmpDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  bmpRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBMPReceiverNotListening,
			codeDoctorBMPReceiverFull,
			codeDoctorBMPCollectorDown,
			codeDoctorBMPSnapshotAborted,
			codeDoctorBMPLocRIBInert,
			codeDoctorBMPPeerNotReported,
		},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-bmp.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (bp *bmpPlugin) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != bmpRuntimeDoctorName {
		return nil, opererr.New(
			"BMP has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-bmp.",
			"ze show doctor",
		)
	}
	return bp.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-bmp runtime health findings (AC-25,
// AC-26, AC-28, AC-30, AC-32, AC-33). Safe for concurrent use.
func (bp *bmpPlugin) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	recvDown := bp.receiverNotListeningDiagnostics()
	recvFull := bp.receiverFullDiagnostics()
	colDown := bp.collectorDownDiagnostics()
	snapAborted := bp.snapshotAbortedDiagnostics()
	locInert := bp.locRIBInertDiagnostics()
	peerUnrep := bp.peerNotReportedDiagnostics()
	total := len(recvDown) + len(recvFull) + len(colDown) + len(snapAborted) + len(locInert) + len(peerUnrep)
	findings := make([]rpc.DoctorCheckDiagnostic, 0, total)
	findings = append(findings, recvDown...)
	findings = append(findings, recvFull...)
	findings = append(findings, colDown...)
	findings = append(findings, snapAborted...)
	findings = append(findings, locInert...)
	findings = append(findings, peerUnrep...)
	return findings
}

func (bp *bmpPlugin) receiverNotListeningDiagnostics() []rpc.DoctorCheckDiagnostic {
	type sample struct {
		addr string
		info listenerHealthError
	}
	bp.mu.RLock()
	samples := make([]sample, 0, len(bp.listenerErrors))
	for addr, info := range bp.listenerErrors {
		samples = append(samples, sample{addr: addr, info: info})
	}
	bp.mu.RUnlock()
	if len(samples) == 0 {
		return nil
	}
	slices.SortFunc(samples, func(a, b sample) int {
		return cmp.Compare(a.addr, b.addr)
	})

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples))
	for _, s := range samples {
		var tb textbuf.Buffer
		tb.Str("BMP receiver listener ").Str(s.addr)
		if s.info.phase == listenerPhaseAccept {
			tb.Str(" accept loop terminated (")
		} else {
			tb.Str(" failed to bind (")
		}
		tb.Str(s.info.err).Str("), so monitored routers cannot connect to this address.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBMPReceiverNotListening,
			Severity: doctorSeverityError,
			Message:  tb.String(),
			Fix:      s.info.fix,
		})
	}
	return findings
}

// receiverFullDiagnostics reports each address that refused a router and still
// has no free session. A closed session ends the row before the refused router
// retries.
func (bp *bmpPlugin) receiverFullDiagnostics() []rpc.DoctorCheckDiagnostic {
	type sample struct {
		addr    string
		refused uint64
	}
	capSessions := bp.maxSessions.Load()
	bp.mu.RLock()
	samples := make([]sample, 0, len(bp.receiverRefused))
	for addr, load := range bp.receiverRefused {
		if load.active.Load() < int32(capSessions) {
			continue
		}
		if refused := load.refused.Load(); refused > 0 {
			samples = append(samples, sample{addr: addr, refused: refused})
		}
	}
	bp.mu.RUnlock()
	if len(samples) == 0 {
		return nil
	}
	slices.SortFunc(samples, func(a, b sample) int {
		return cmp.Compare(a.addr, b.addr)
	})

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples))
	for _, s := range samples {
		var tb textbuf.Buffer
		tb.Str("BMP receiver at ").Str(s.addr).Str(" reached max-sessions (").
			Uint(uint64(capSessions)).Str(") and refused ").Uint(s.refused)
		if s.refused == 1 {
			tb.Str(" monitored router connection")
		} else {
			tb.Str(" monitored router connections")
		}
		tb.Str(", so those routers are not monitored.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBMPReceiverFull,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixSetBMPMaxSessions,
		})
	}
	return findings
}

func (bp *bmpPlugin) collectorDownDiagnostics() []rpc.DoctorCheckDiagnostic {
	bp.mu.RLock()
	senders := bp.senders
	bp.mu.RUnlock()
	if len(senders) == 0 {
		return nil
	}

	type sample struct {
		name   string
		addr   string
		reason string
	}
	var samples []sample
	for _, ss := range senders {
		reason := ss.downReason()
		if reason == "" {
			continue
		}
		addr := net.JoinHostPort(ss.address, strconv.Itoa(int(ss.port)))
		samples = append(samples, sample{name: ss.name, addr: addr, reason: reason})
	}
	if len(samples) == 0 {
		return nil
	}
	slices.SortFunc(samples, func(a, b sample) int {
		return cmp.Compare(a.name, b.name)
	})

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples))
	for _, s := range samples {
		var tb textbuf.Buffer
		tb.Str("BMP collector ").Str(s.name).Str(" (").Str(s.addr).
			Str(") session is down (").Str(s.reason).
			Str("), so monitoring messages are not delivered while it retries with backoff.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBMPCollectorDown,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowBMPCollectors,
		})
	}
	return findings
}

func (bp *bmpPlugin) snapshotAbortedDiagnostics() []rpc.DoctorCheckDiagnostic {
	type sample struct {
		collector string
		peers     []string
		cause     string
	}
	bp.mu.RLock()
	samples := make([]sample, 0, len(bp.snapshotAborted))
	for collector, peerMap := range bp.snapshotAborted {
		if len(peerMap) == 0 {
			continue
		}
		peers := make([]string, 0, len(peerMap))
		for peer := range peerMap {
			peers = append(peers, peer)
		}
		slices.Sort(peers)
		samples = append(samples, sample{
			collector: collector,
			peers:     peers,
			cause:     peerMap[peers[0]],
		})
	}
	bp.mu.RUnlock()
	if len(samples) == 0 {
		return nil
	}
	slices.SortFunc(samples, func(a, b sample) int {
		return cmp.Compare(a.collector, b.collector)
	})

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples))
	for _, s := range samples {
		var tb textbuf.Buffer
		tb.Str("Initial Adj-RIB snapshot was aborted for BMP collector ").Str(s.collector).
			Str(" for BGP ").Str(peerPlural(len(s.peers))).Byte(' ').Str(strings.Join(s.peers, ", "))
		if s.cause != "" {
			tb.Str(" (").Str(s.cause).Byte(')')
		}
		tb.Str(", so the collector lacks routes for those peers until they restart or a snapshot succeeds.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBMPSnapshotAborted,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowBMPCollectors,
		})
	}
	return findings
}

func peerPlural(n int) string {
	if n == 1 {
		return "peer"
	}
	return "peers"
}

func (bp *bmpPlugin) locRIBInertDiagnostics() []rpc.DoctorCheckDiagnostic {
	bp.mu.RLock()
	reason := bp.locRIBInertReason
	bp.mu.RUnlock()
	if reason == "" {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("BMP Loc-RIB monitoring is inert (").Str(reason).
		Str("), so collectors receive no Loc-RIB Peer Up or Route Monitoring messages.")
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorBMPLocRIBInert,
		Severity: doctorSeverityError,
		Message:  tb.String(),
		Fix:      fixShowBMPCollectors,
	}}
}

// peerNotReportedDiagnostics is silent while no collector is configured, because
// nobody lacks the peer then. The record stays, so a collector that a reload
// adds draws the row for a peer that was established before it.
func (bp *bmpPlugin) peerNotReportedDiagnostics() []rpc.DoctorCheckDiagnostic {
	type sample struct {
		peer   string
		reason string
	}
	bp.mu.RLock()
	if len(bp.senders) == 0 {
		bp.mu.RUnlock()
		return nil
	}
	samples := make([]sample, 0, len(bp.unreportedPeers))
	for peer, reason := range bp.unreportedPeers {
		if _, reported := bp.peerUps[peer]; reported {
			continue
		}
		samples = append(samples, sample{peer: peer, reason: reason})
	}
	bp.mu.RUnlock()
	if len(samples) == 0 {
		return nil
	}
	slices.SortFunc(samples, func(a, b sample) int {
		return cmp.Compare(a.peer, b.peer)
	})

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples))
	for _, s := range samples {
		var tb textbuf.Buffer
		tb.Str("Established BGP peer ").Str(s.peer).
			Str(" is not reported to BMP collectors (").Str(s.reason).
			Str("), so collectors lack its Peer Up and route monitoring state.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBMPPeerNotReported,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowBMPPeers,
		})
	}
	return findings
}
