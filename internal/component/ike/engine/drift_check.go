// Design: docs/architecture/ike/ipsec-dataplane-inspection.md -- the "ipsec" answer of show system drift
// Related: health_drift.go -- ObserveDataplane and absentChildSAsFrom, the read and the comparison
// Related: register.go -- runEngine declares the subsystem at Stage 1 and answers it through OnDriftCheck

package engine

import (
	"errors"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// driftSubsystemIPsec names this engine's answer in show system drift. The Stage 1
	// declaration and the answer both read it, so the daemon never asks for a name the
	// handler does not answer.
	driftSubsystemIPsec = ipsecName
	driftActualAbsent   = "absent"
	driftRepeatCommand  = "run ze show system drift again"
)

// answerDriftCheck answers ze-plugin-callback:drift-check for driftSubsystemIPsec, the
// one subsystem the engine declares. It reads the dataplane and writes nothing. Safe for
// concurrent use.
func answerDriftCheck(_ string) (rpc.DriftCheckOutput, error) {
	// No engine holds no belief to contradict, so it must not dump the SAD, and it
	// must not answer clean either.
	if ActiveTable() == nil {
		return unreadDrift(drift.StatusUnavailable, "the IKE engine is not running, so there is no expected Child SA to check"), nil
	}
	observation, err := ObserveDataplane()
	if err != nil {
		return driftReadFailure(err), nil
	}
	return driftAnswerFrom(observation), nil
}

// unreadDrift is the answer of a check that compared nothing. It never says clean, and
// Error always carries the reason: the SDK's answer for a plugin with no handler is
// unavailable with no reason, and the two must not read alike.
func unreadDrift(status drift.Status, reason string) rpc.DriftCheckOutput {
	return rpc.DriftCheckOutput{
		Subsystem: driftSubsystemIPsec,
		Status:    string(status),
		Findings:  []rpc.DriftFinding{},
		Error:     reason,
	}
}

// driftReadFailure answers for the error ObserveDataplane returned. A Child SA in the
// middle of an install or a removal and an engine with no backend are states in which
// drift cannot be asked, so they are unavailable. Every other error is a read that was
// tried and failed.
func driftReadFailure(err error) rpc.DriftCheckOutput {
	var reason textbuf.Buffer
	switch {
	case errors.Is(err, errDataplaneChanging):
		reason.Str("a Child SA is being installed or removed, so IPsec drift is unknown: ").Err(err).
			Str("; to fix it: ").Str(driftRepeatCommand)
		return unreadDrift(drift.StatusUnavailable, reason.String())
	case errors.Is(err, dataplane.ErrNotRegistered):
		reason.Str("no IPsec dataplane backend is loaded, so IPsec drift is unknown: ").Err(err).
			Str("; to fix it: remove the cause that the Ze log names in its line \"dataplane load failed\", then restart ze")
		return unreadDrift(drift.StatusUnavailable, reason.String())
	case errors.Is(err, dataplane.ErrNotSupported):
		reason.Str("the active IPsec dataplane backend cannot list its SAs, so IPsec drift is unknown: ").Err(err)
	case errors.Is(err, dataplane.ErrVPPRead):
		reason.Str("cannot read the SAs VPP holds, so IPsec drift is unknown: ").Err(err).
			Str("; to fix it: check VPP daemon status and stats socket access, then ").Str(driftRepeatCommand)
	default:
		reason.Str("cannot read the SAs the kernel holds, so IPsec drift is unknown: ").
			Str(XFRMRequestCause(err)).Str(": ").Err(err).
			Str("; to fix it: ").Str(XFRMRequestFix(err, driftRepeatCommand))
	}
	return unreadDrift(drift.StatusError, reason.String())
}

// driftAnswerFrom answers for a consistent observation: one missing finding per
// drifting peer, sorted by peer. An SA no peer expects is never a finding, because the
// comparison is one-directional (absentChildSAsFrom). Findings stop at
// drift.MaxFindingsPerSubsystem, and Drifted counts the rest too.
func driftAnswerFrom(observation DataplaneSnapshot) rpc.DriftCheckOutput {
	checked := 0
	for name := range observation.Peers {
		if observation.Peers[name].HasChild {
			checked++
		}
	}

	drifting := absentChildSAsFrom(observation)
	reported := drifting[:min(len(drifting), drift.MaxFindingsPerSubsystem)]
	findings := make([]rpc.DriftFinding, 0, len(reported))
	for _, absent := range reported {
		info := observation.Peers[absent.peer]
		findings = append(findings, absentChildFinding(absent, info.ChildInSPI, info.ChildOutSPI))
	}

	status := drift.StatusClean
	if len(drifting) > 0 {
		status = drift.StatusDrifted
	}
	return rpc.DriftCheckOutput{
		Subsystem: driftSubsystemIPsec,
		Status:    string(status),
		Checked:   checked,
		Drifted:   len(drifting),
		Truncated: len(drifting) > len(reported),
		Findings:  findings,
	}
}

// absentChildFinding names the absent SAs of one peer. Expected lists only those, so it
// and Actual speak of the same SAs. The SPI is decimal, as the spi key of `show vpn
// ipsec dataplane sa` takes it. No key material reaches a finding.
func absentChildFinding(absent absentChildSAs, inboundSPI, outboundSPI uint32) rpc.DriftFinding {
	var expected textbuf.Buffer
	var detail string
	switch {
	case absent.inbound && absent.outbound:
		expected.Str("inbound SPI ").Uint(uint64(inboundSPI)).Str(", outbound SPI ").Uint(uint64(outboundSPI))
		detail = "both Child SAs, inbound and outbound"
	case absent.inbound:
		expected.Str("inbound SPI ").Uint(uint64(inboundSPI))
		detail = "the inbound Child SA"
	default:
		expected.Str("outbound SPI ").Uint(uint64(outboundSPI))
		detail = "the outbound Child SA"
	}
	return rpc.DriftFinding{
		Subject:  absent.peer,
		Kind:     string(drift.KindMissing),
		Expected: expected.String(),
		Actual:   driftActualAbsent,
		Detail:   detail,
	}
}
