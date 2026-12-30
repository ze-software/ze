// Design: standards/rfc/short/rfc5880.md -- Reception procedure (Section 6.8.6)
// Related: session.go -- Machine state and identity
//
// Reception, transition, and outgoing-packet construction logic.
//
// The functions in this file mirror RFC 5880 Section 6.8.6 (reception)
// and Section 6.8.7 (transmission). They contain the only mutations to
// the bfd.* state variables outside of Init.
package session

import (
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/packet"
)

// Errors returned by Receive.
var (
	// ErrYourDiscriminatorReset signals an RFC 5880 Section 6.8.6 violation:
	// a packet with Your Discriminator == 0 carried a State field other than
	// Down or AdminDown. The engine MUST discard the packet without updating
	// any state.
	ErrYourDiscriminatorReset = errors.New("bfd: your-discriminator zero in a packet whose state is not Down or AdminDown")

	// ErrAuthMismatch signals an authenticated/unauthenticated mismatch
	// between local configuration and the received packet. The engine MUST
	// discard the packet.
	ErrAuthMismatch = errors.New("bfd: authentication mismatch")
)

// Receive applies an RFC 5880 Section 6.8.6 reception step to the session.
//
// It updates bfd.RemoteState, bfd.RemoteDiscr, bfd.RemoteMinRxInterval, the
// detection-time deadline, and the local FSM. The notify callback is called
// exactly once if the local SessionState changed.
//
// Receive returns an error only when the packet must be discarded *after*
// having been validated by the codec; structural errors come from
// packet.ParseControl and never reach Receive. Even on a successful return,
// the caller may need to send a Final packet (see ShouldSendFinal).
func (m *Machine) Receive(c packet.Control) error {
	// RFC 5880 Section 6.8.6: "If the Your Discriminator field is zero and
	// the State field is not Down or AdminDown, the packet MUST be
	// discarded." The State field is the packet's, not bfd.SessionState: a
	// restarted peer announces itself with Your Discriminator zero and State
	// Down, and that packet takes a live session Down.
	if c.YourDiscriminator == 0 &&
		c.State != packet.StateDown &&
		c.State != packet.StateAdminDown {
		return ErrYourDiscriminatorReset
	}

	// Authentication mismatch (Section 6.8.6).
	wantAuth := m.vars.AuthType != 0
	if c.Auth != wantAuth {
		return ErrAuthMismatch
	}

	// Field updates that happen regardless of FSM transition.
	m.vars.RemoteDiscr = c.MyDiscriminator
	m.vars.RemoteSessionState = c.State
	m.vars.RemoteDemandMode = c.Demand
	m.vars.RemoteMinRxInterval = c.RequiredMinRxInterval
	m.vars.RemoteDesiredMinTx = c.DesiredMinTxInterval
	m.vars.RemoteDetectMult = c.DetectMult
	remoteMinEchoRxPrev := m.vars.RemoteMinEchoRxInterval
	m.vars.RemoteMinEchoRxInterval = c.RequiredMinEchoRxInterval

	// RFC 5880 Section 6.8.7, Section 6.8.3.
	m.rescheduleTxLocked()

	// RFC 5880 Section 6.8.9: "The interval between transmitted BFD Echo
	// packets MUST NOT be less than the value advertised by the remote
	// system in Required Min Echo RX Interval".
	if m.vars.RemoteMinEchoRxInterval != remoteMinEchoRxPrev {
		m.rescheduleEchoLocked()
	}

	// Section 6.8.6: terminate Poll on F=1. RFC 5880 Section 6.8.3 choice 3:
	// "an additional BFD Control packet with the Final (F) bit *clear* MUST
	// be received after the Poll Sequence has completed prior to the
	// initiation of another Poll Sequence". The Final that ends the Poll
	// starts that wait, and the next packet with F clear ends it.
	if m.vars.PollOutstanding && c.Final {
		m.vars.PollOutstanding = false
		m.pollSettling = true
		// RFC 5880 Section 6.8.3: an increase held for this Poll now
		// takes effect.
		m.releaseDesiredMinTxLocked()
		// RFC 5880 Section 6.8.3: a reduction held for this Poll now enters
		// the Detection Time.
		m.rxRequiredHeld = false
	} else if !c.Final {
		m.pollSettling = false
	}
	if m.vars.SessionState == packet.StateUp {
		// RFC 5880 Section 6.8.3: a timer change that waited for the Poll in
		// flight starts its own once this one has settled.
		m.applyPendingTimersLocked()
	}

	now := m.clk.Now()
	m.lastRxTime = now
	m.armDetectionLocked(now)

	// Section 6.8.6: AdminDown discard rule.
	if m.vars.SessionState == packet.StateAdminDown {
		return nil
	}

	prevState := m.vars.SessionState

	// Section 6.8.6 transition table.
	if c.State == packet.StateAdminDown {
		if m.vars.SessionState != packet.StateDown {
			m.vars.LocalDiag = packet.DiagNeighborSignaledDown
			m.vars.SessionState = packet.StateDown
		}
	} else {
		m.applyTransitionLocked(c.State)
	}

	if m.vars.SessionState != prevState {
		m.onStateChange(prevState)
	}

	return nil
}

// applyTransitionLocked runs the non-AdminDown half of the RFC 5880
// Section 6.8.6 reception table.
func (m *Machine) applyTransitionLocked(recvState packet.State) {
	switch m.vars.SessionState {
	case packet.StateDown:
		switch recvState {
		case packet.StateDown:
			m.vars.SessionState = packet.StateInit
			m.vars.LocalDiag = packet.DiagNone
		case packet.StateInit:
			m.vars.SessionState = packet.StateUp
			m.vars.LocalDiag = packet.DiagNone
		case packet.StateUp:
			// RFC 5880 Section 6.2: ignore Up while local Down.
		case packet.StateAdminDown:
			// Handled by the AdminDown branch in Receive.
		default:
			// Received states are open wire input; unknown states do not transition.
		}
	case packet.StateInit:
		if recvState == packet.StateInit || recvState == packet.StateUp {
			m.vars.SessionState = packet.StateUp
			m.vars.LocalDiag = packet.DiagNone
		}
	case packet.StateUp:
		if recvState == packet.StateDown {
			m.vars.LocalDiag = packet.DiagNeighborSignaledDown
			m.vars.SessionState = packet.StateDown
		}
	case packet.StateAdminDown:
		// Already handled by caller; included for switch exhaustiveness.
	default:
		panic("BUG: invalid local BFD session state")
	}
}

// onStateChange runs after the FSM moves into a new state. It triggers any
// timer or Poll bookkeeping that depends on the transition and notifies
// the engine.
func (m *Machine) onStateChange(prev packet.State) {
	now := m.clk.Now()

	if m.vars.SessionState == packet.StateUp {
		// RFC 5880 Section 6.8.3 / Phase 4: a session reaching Up
		// initiates a Poll Sequence to switch from slow-start
		// intervals to the configured operating values.
		if m.vars.DesiredMinTxInterval != m.vars.ConfiguredDesiredMinTxInterval ||
			m.vars.RequiredMinRxInterval != m.vars.ConfiguredRequiredMinRxInterval {
			// RFC 5880 Section 6.8.3: a configured interval above the
			// slow-start one is an increase made in Up.
			m.holdDesiredMinTxLocked(m.vars.ConfiguredDesiredMinTxInterval)
			// RFC 5880 Section 6.8.3
			m.holdRequiredMinRxLocked(m.vars.ConfiguredRequiredMinRxInterval)
			m.vars.DesiredMinTxInterval = m.vars.ConfiguredDesiredMinTxInterval
			m.vars.RequiredMinRxInterval = m.vars.ConfiguredRequiredMinRxInterval
			m.vars.PollOutstanding = true
		}
	}

	// desiredTxRaised records that leaving Up moved bfd.DesiredMinTxInterval,
	// which owes a Poll Sequence once the Down-entry reset below has run.
	desiredTxRaised := false
	if m.vars.SessionState != packet.StateUp {
		// The holds belong to a Poll made in Up; leaving Up ends them, and a
		// pending timer change too, which the next Up transition applies
		// from the configured values.
		m.txDesiredHeld = false
		m.rxRequiredHeld = false
		m.timersPending = false
		// RFC 5880 Section 6.8.3: "When bfd.SessionState is not Up, the
		// system MUST set bfd.DesiredMinTxInterval to a value of not less
		// than one second (1,000,000 microseconds)." Every entry into a
		// state other than Up passes here, AdminDown included.
		desiredTxRaised = m.vars.DesiredMinTxInterval != SlowStartIntervalUs
		m.vars.DesiredMinTxInterval = SlowStartIntervalUs
		// Clear the echo slow-down flag so ClearEchoSchedule, which the
		// engine runs once the session has left Up, does not restore the
		// configured sub-second interval over the floor set above, and so a
		// session that recovers to Up does not carry a stale flag from the
		// previous echo activation.
		m.echoSlowdownApplied = false
	}

	if m.vars.SessionState == packet.StateDown && prev != packet.StateDown {
		m.vars.PollOutstanding = false
		m.pollSettling = false
		// RFC 5880 §6.8.1: RemoteDiscr MUST be cleared when a
		// Detection Time passes without a valid packet -- NOT on
		// every Down transition. A peer-signaled Down still leaves
		// the peer reachable, and clearing its discriminator would
		// force the handshake to re-learn it when a quick recovery
		// could otherwise reuse it. Both Control-path and Echo-path
		// detection are detection-time events.
		if m.vars.LocalDiag == packet.DiagControlDetectExpired ||
			m.vars.LocalDiag == packet.DiagEchoFailed {
			m.vars.RemoteDiscr = 0
		}
	}

	// RFC 5880 Section 6.8.3: "If either bfd.DesiredMinTxInterval is changed
	// or bfd.RequiredMinRxInterval is changed, a Poll Sequence MUST be
	// initiated (see section 6.5)." The text makes no exception for a
	// session leaving Up, so the floor set above starts a Poll too. It runs
	// after the Down-entry reset, which only discards a Poll left over from Up.
	if desiredTxRaised {
		m.vars.PollOutstanding = true
	}

	// Send the next packet immediately to communicate the new state, unless
	// the Passive role forbids it (RFC 5880 Section 6.8.7).
	m.nextTxAt = time.Time{}
	if m.transmitPermitted() {
		m.nextTxAt = now
	}

	m.notify(m.vars.SessionState, m.vars.LocalDiag)
}

// adminDownTransmitDetectionTimes is how many Detection Times Ze goes on
// sending AdminDown Control packets after the transition, before it stops.
//
// RFC 5880 Section 6.8.16: "BFD Control packets SHOULD be transmitted for at
// least a Detection Time after transitioning to AdminDown state in order to
// ensure that the remote system is aware of the state change. BFD Control
// packets MAY be transmitted indefinitely after transitioning to AdminDown
// state in order to maintain session state in each system."
//
// The SHOULD sets one Detection Time as the floor and the MAY leaves anything
// longer to the implementer. Owner decision (2026-09-30): Ze sends for three
// Detection Times, so the peer still learns of the change when a few packets
// in a row are lost, and then stops rather than transmitting indefinitely.
const adminDownTransmitDetectionTimes = 3

// AdminDown forces the session into AdminDown state with the supplied
// diagnostic. The engine calls this when an operator disables the session
// or when an external signal indicates the path is down.
func (m *Machine) AdminDown(diag packet.Diag) {
	if m.vars.SessionState == packet.StateAdminDown {
		return
	}
	prev := m.vars.SessionState
	m.vars.SessionState = packet.StateAdminDown
	m.vars.LocalDiag = diag
	m.onStateChange(prev)
	// RFC 5880 Section 6.8.16: "BFD Control packets SHOULD be transmitted for
	// at least a Detection Time after transitioning to AdminDown state in
	// order to ensure that the remote system is aware of the state change."
	// Two Detection Times bear on it: the local one (Section 6.8.4), and the
	// remote system's, which is our bfd.DetectMult times the interval we now
	// transmit at. It is read after onStateChange, which has raised
	// bfd.DesiredMinTxInterval to one second, the value these packets carry.
	// The longer of the two is the Detection Time; Ze sends for
	// adminDownTransmitDetectionTimes of it, under the Section's MAY.
	remoteDetect := time.Duration(m.vars.DetectMult) * m.TransmitInterval()
	detect := max(m.DetectionInterval(), remoteDetect)
	m.adminDownTxEnd = m.clk.Now().Add(adminDownTransmitDetectionTimes * detect)
}

// AdminDownTransmitEnd returns when Ze stops sending the Control packets that
// follow the last entry into AdminDown: adminDownTransmitDetectionTimes
// Detection Times after it (RFC 5880 Section 6.8.16). Meaningful only while
// the session is in AdminDown.
func (m *Machine) AdminDownTransmitEnd() time.Time { return m.adminDownTxEnd }

// AdminEnable transitions the session out of AdminDown back to Down so it
// can begin the handshake again. No-op if not in AdminDown.
func (m *Machine) AdminEnable() {
	if m.vars.SessionState != packet.StateAdminDown {
		return
	}
	prev := m.vars.SessionState
	m.vars.SessionState = packet.StateDown
	m.vars.LocalDiag = packet.DiagNone
	m.onStateChange(prev)
}

// DefectDown takes the session Down after a Ze defect interrupted the engine
// while it was changing this session's state: the engine's panic boundary calls
// it (engine.Loop.endServedSession). The state can no longer be trusted, and
// Down is where the three-way handshake with the peer rebuilds it, so the peer
// and every client learn of the loss the way they learn of any other.
//
// Idempotent: a session already in Down or AdminDown is left alone, so an
// operator's AdminDown survives.
func (m *Machine) DefectDown() {
	if m.vars.SessionState != packet.StateInit && m.vars.SessionState != packet.StateUp {
		return
	}
	prev := m.vars.SessionState
	// RFC 5880 Section 4.1: "A diagnostic code specifying the local system's
	// reason for the last change in session state." No code the RFC defines
	// names a local software defect, and Forwarding Plane Reset (4) would tell
	// the peer's operator the forwarding state failed when it did not, so the
	// reason is "0 -- No Diagnostic".
	m.vars.LocalDiag = packet.DiagNone
	m.vars.SessionState = packet.StateDown
	m.onStateChange(prev)
}

// ForwardingPlaneReset moves a live session to Down with diagnostic 4
// (Forwarding Plane Reset) when the local forwarding plane was reset.
// Sessions already in Down or AdminDown are left unchanged so AdminDown
// survives and an existing Down diagnostic is not overwritten.
//
// Not safe for concurrent use: the caller holds the owning Loop lock.
func (m *Machine) ForwardingPlaneReset() {
	// RFC 5880 Section 6.8.15: "When the forwarding plane in the local
	// system is reset for some reason, such that the remote system can no
	// longer rely on the local forwarding state, the local system MUST set
	// bfd.LocalDiag to 4 (Forwarding Plane Reset), and set bfd.SessionState
	// to Down."
	if m.vars.SessionState != packet.StateUp && m.vars.SessionState != packet.StateInit {
		return
	}
	prev := m.vars.SessionState
	m.vars.LocalDiag = packet.DiagForwardingPlaneReset
	m.vars.SessionState = packet.StateDown
	m.onStateChange(prev)
}

// Build fills c with the next outgoing Control packet for this session.
//
// The caller is the express-loop goroutine; Build is called either when
// the periodic TX timer fires or in response to a received Poll. The
// returned Control is ready for packet.Control.WriteTo.
func (m *Machine) Build() packet.Control {
	length := uint8(packet.MandatoryLen)
	if m.authPair != nil {
		length = uint8(packet.MandatoryLen + m.authPair.Signer.BodyLen())
	}
	return packet.Control{
		Version:                   packet.Version,
		Diag:                      m.vars.LocalDiag,
		State:                     m.vars.SessionState,
		Poll:                      m.vars.PollOutstanding,
		Final:                     false,
		CPI:                       false,
		Auth:                      m.vars.AuthType != 0,
		Demand:                    m.canSetDemand(),
		Multipoint:                false,
		DetectMult:                m.vars.DetectMult,
		Length:                    length,
		MyDiscriminator:           m.vars.LocalDiscr,
		YourDiscriminator:         m.vars.RemoteDiscr,
		DesiredMinTxInterval:      m.vars.DesiredMinTxInterval,
		RequiredMinRxInterval:     m.vars.RequiredMinRxInterval,
		RequiredMinEchoRxInterval: m.vars.RequiredMinEchoRxInterval,
	}
}

// BuildFinal returns the immediate F=1 reply to a received Poll. RFC 5880
// Section 6.8.6 says this packet is sent without respect to the TX timer
// or any other limitation.
func (m *Machine) BuildFinal() packet.Control {
	c := m.Build()
	c.Poll = false
	c.Final = true
	return c
}

// canSetDemand reports whether the D bit may be set in outgoing packets.
// RFC 5880 Section 6.8.7: D MUST NOT be set unless local DemandMode is
// active and both ends are Up.
func (m *Machine) canSetDemand() bool {
	return m.vars.DemandMode &&
		m.vars.SessionState == packet.StateUp &&
		m.vars.RemoteSessionState == packet.StateUp
}
