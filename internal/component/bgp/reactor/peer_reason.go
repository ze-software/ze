// Design: docs/architecture/behavior/peer-lifecycle.md — current state reasons.
// Related: peer_run.go — owns the session cycles and retry waits.
// Related: peer_local_address.go -- the wait behind address-wait, and its detail

package reactor

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
)

// dialErrorDetailBytesMax bounds the OS diagnostic retained per peer.
const dialErrorDetailBytesMax = 256

// bfdHoldDownDetail is the bfd-wait detail while the hold-down interval runs.
// The other details are BFD sub-state names (fsm.BfdSubState).
const bfdHoldDownDetail = "hold-down"

type peerDialFailure struct {
	reason plugin.PeerStateReason
	detail string
	at     time.Time
}

type peerRetryWait struct {
	deadline time.Time
	prefix   *prefixLimitError // Only the dedicated prefix-limit reconnect timer carries a cause.
}

// stateReasonLocked derives the current reason beside the selected session's
// FSM. The caller MUST hold p.mu and supply state, sub-state and stats read in
// that hold. A fixed local close can win last-error independently of the
// NOTIFICATION selected here.
func (p *Peer) stateReasonLocked(state PeerState, sessionState fsm.State, bfdSubState string, stats *PeerStats) (plugin.PeerStateReason, string, time.Time) {
	if p.adminDown.Load() {
		return plugin.PeerStateReasonOperatorShutdown, p.shutdownMessage, time.Time{}
	}
	if hold := p.prefixHold.Load(); hold != nil {
		return plugin.PeerStateReasonPrefixLimit, hold.Family, time.Time{}
	}
	if local := p.addressWait.local; local.IsValid() {
		return plugin.PeerStateReasonAddressWait, addressWaitDetail(local), time.Time{}
	}
	if p.filterWait != "" {
		return plugin.PeerStateReasonFilterDataWait, p.filterWait, time.Time{}
	}
	holdDown := p.bfdHoldDownLocked(state, sessionState)
	if sessionState == fsm.StateEstablished && !holdDown {
		return plugin.PeerStateReasonNone, "", time.Time{}
	}
	retry := p.retryWait.deadline
	if !retry.IsZero() && retry.Before(p.clock.Now()) {
		retry = time.Time{}
	}
	if prefix := p.retryWait.prefix; prefix != nil {
		return plugin.PeerStateReasonPrefixLimit, prefix.Family, retry
	}
	if bfdSubState != "" {
		// The reason applies to pending BFD during DelayOpen or the OPEN exchange.
		//exhaustive:ignore
		switch sessionState {
		case fsm.StateConnect, fsm.StateActive, fsm.StateOpenSent, fsm.StateOpenConfirm:
			return plugin.PeerStateReasonBFDWait, bfdSubState, retry
		}
	}
	if holdDown {
		return plugin.PeerStateReasonBFDWait, bfdHoldDownDetail, retry
	}
	if !stats.LastNotifTime.Before(p.dialFailure.at) {
		notification := message.Notification{
			ErrorCode:    message.NotifyErrorCode(stats.LastNotifCode),
			ErrorSubcode: stats.LastNotifSubcode,
		}
		switch stats.LastNotifDirection {
		case plugin.NotifReceived:
			return plugin.PeerStateReasonNotificationReceived, notification.String(), retry
		case plugin.NotifSent:
			return plugin.PeerStateReasonNotificationSent, notification.String(), retry
		case plugin.NotifSendFailed:
			return plugin.PeerStateReasonNotificationSent, notification.String() + " (not sent)", retry
		case plugin.NotifNone:
			// No NOTIFICATION exists for this peer yet.
		}
	}
	if !p.dialFailure.at.IsZero() && !p.sessionTransportConnectedLocked() {
		return p.dialFailure.reason, p.dialFailure.detail, retry
	}
	if state == PeerStatePassive && sessionState == fsm.StateActive && p.settings.Connection.IsPassive() {
		// Active can also hold an accepted TCP socket during DelayOpen.
		if p.session != nil && p.session.transport.Load() == nil {
			return plugin.PeerStateReasonPassiveWait, "", retry
		}
	}
	return plugin.PeerStateReasonNone, "", retry
}

// bfdHoldDownLocked reports whether the selected session holds the peer's
// KEEPALIVE for the BFD hold-down interval. OpenConfirm has no BFD sub-state to
// say so. The flag outlives a session that closed in the interval, so Idle is no
// wait, and neither is a peer whose Established state is published. The caller
// MUST hold p.mu.
func (p *Peer) bfdHoldDownLocked(state PeerState, sessionState fsm.State) bool {
	if p.session == nil {
		return false
	}
	if state == PeerStateEstablished {
		return false
	}
	switch sessionState {
	case fsm.StateOpenSent, fsm.StateOpenConfirm, fsm.StateEstablished:
		return p.session.bfdHoldDownKeepalive.Load()
	case fsm.StateIdle, fsm.StateConnect, fsm.StateActive:
		return false
	}
	return false
}

// sessionTransportConnectedLocked reports whether the selected session already
// holds a live TCP transport. The caller MUST hold p.mu.
func (p *Peer) sessionTransportConnectedLocked() bool {
	if p.session == nil {
		return false
	}
	return p.session.transport.Load() != nil
}

// clearDialFailure discards any stored dial error once the selected session
// connects over TCP or reaches Established.
func (p *Peer) clearDialFailure(session *Session) {
	p.mu.Lock()
	if p.session == session {
		p.dialFailure = peerDialFailure{}
	}
	p.mu.Unlock()
}

// recordDialFailure retains only errors from the selected session's outbound
// TCP dial. The caller keeps the original error for its own return path.
func (p *Peer) recordDialFailure(session *Session, err error) {
	detail := err.Error()
	if len(detail) > dialErrorDetailBytesMax {
		cut := dialErrorDetailBytesMax
		for cut > 0 && !utf8.RuneStart(detail[cut]) {
			cut--
		}
		detail = strings.Clone(detail[:cut])
	}
	reason := classifyDialError(err)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.session != session {
		return
	}
	p.dialFailure = peerDialFailure{reason: reason, detail: detail, at: p.clock.Now()}
}

func classifyDialError(err error) plugin.PeerStateReason {
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return plugin.PeerStateReasonConnectRefused
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return plugin.PeerStateReasonConnectUnreachable
	case errors.Is(err, syscall.ETIMEDOUT), errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return plugin.PeerStateReasonConnectTimeout
	}
	if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
		return plugin.PeerStateReasonConnectTimeout
	}
	return plugin.PeerStateReasonConnectFailed
}

// startRetryWait records the deadline for the exact duration passed to the
// timer. The run loop MUST call clearRetryWait on every exit from the wait.
func (p *Peer) startRetryWait(wait time.Duration, prefix *prefixLimitError) <-chan time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.retryWait = peerRetryWait{deadline: p.clock.Now().Add(wait), prefix: prefix}
	return p.clock.After(wait)
}

// clearRetryWait retires the wait before the run loop attempts another cycle.
func (p *Peer) clearRetryWait() {
	p.mu.Lock()
	p.retryWait = peerRetryWait{}
	p.mu.Unlock()
}
