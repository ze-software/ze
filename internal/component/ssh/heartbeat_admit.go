// Design: docs/architecture/ssh/README.md -- which sessions commit monitored can watch, and whose values apply
// Overview: heartbeat.go -- the announcement and the sender that a monitored commit uses
// Related: idle_timeout.go -- the idle timeout that bounds the loss time

package ssh

import (
	"context"
	"net"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// nothingApplied ends the reason of each refusal.
const nothingApplied = "Nothing was applied"

// heartbeatSide is the side whose interval and loss limit apply.
type heartbeatSide uint8

const (
	// heartbeatSideUnspecified is the zero value; no agreement holds it.
	heartbeatSideUnspecified heartbeatSide = iota
	// heartbeatSideRouter says that the router's own pair applies.
	heartbeatSideRouter
	// heartbeatSideOperator says that the pair of the operator's machine applies.
	heartbeatSideOperator
)

// agreeHeartbeat answers the pair of one side, whole: the one that takes longer
// to call the connection lost. A wrong rollback is the cost of too short a time.
// Equal times give the router's pair.
//
// A value that the operator left out counts as the default within their pair. An
// operator who set neither value has no pair.
func agreeHeartbeat(router sshclient.HeartbeatTiming, operator sshclient.OperatorHeartbeat) (sshclient.HeartbeatTiming, heartbeatSide, error) {
	interval, intervalSet := operator.Interval()
	lossLimit, lossLimitSet := operator.LossLimit()
	if !intervalSet {
		// refuse-by-default: guards admitClient -- an operator who set neither value has no pair, so the router's applies
		if !lossLimitSet {
			return router, heartbeatSideRouter, nil
		}
		interval = sshclient.HeartbeatIntervalDefault
	}
	if !lossLimitSet {
		lossLimit = sshclient.HeartbeatLossLimitDefault
	}
	theirs, err := sshclient.NewHeartbeatTiming(interval, lossLimit)
	if err != nil {
		return sshclient.HeartbeatTiming{}, heartbeatSideUnspecified, err
	}
	if theirs.LossTime() > router.LossTime() {
		return theirs, heartbeatSideOperator, nil
	}
	return router, heartbeatSideRouter, nil
}

// monitoredSession is the confirm.MonitoredSession of one SSH session.
type monitoredSession struct {
	// client is nil when the client of the connection announced nothing.
	client announcedClient
	// peer is invalid when the address of the client is not known.
	peer            netip.Addr
	networkInstance string
	// routerTiming answers the values that the router runs with now.
	routerTiming func() (sshclient.HeartbeatTiming, error)
	// routerAddresses answers the addresses of this router in one instance.
	routerAddresses func(networkInstance string) ([]net.Addr, error)
	// idleTimeout is that of this connection, and 0 when it is off.
	idleTimeout time.Duration
}

var _ confirm.MonitoredSession = (*monitoredSession)(nil)

// monitoredSession builds the monitored session of the SSH session whose context
// is ctx and whose commits have origin. It answers nil on a server that was given
// no RouterHeartbeat, because no daemon runs a configuration there.
//
// A Ze client waits for the reply to its announcement before it opens a session,
// so ctx holds the announcement already.
func (s *Server) monitoredSession(ctx context.Context, origin sourceaccess.CommitOrigin) confirm.MonitoredSession {
	if s.config.RouterHeartbeat == nil {
		return nil
	}
	client, _ := ctx.Value(connectionClientKey{}).(announcedClient)
	return &monitoredSession{
		client:          client,
		peer:            origin.RemoteAddr,
		networkInstance: origin.NetworkInstance,
		routerTiming:    s.config.RouterHeartbeat,
		routerAddresses: network.InterfaceAddrsInInstance,
		idleTimeout:     s.IdleTimeout(),
	}
}

// Admit implements confirm.MonitoredSession.
func (m *monitoredSession) Admit(period time.Duration) (confirm.Monitor, error) {
	if refusal := m.refuseOwnAddress(); refusal != nil {
		return confirm.Monitor{}, refusal
	}
	switch client := m.client.(type) {
	case nil:
		return confirm.Monitor{}, contract.NoHeartbeat(contract.CommitConfirmed)
	case *outOfRangeClient:
		return confirm.Monitor{}, unmonitoredRefusal(client.reason,
			"your Ze client asks for a heartbeat value that this router does not accept",
			nothingApplied+". To monitor a commit, start the client again with a value in the range")
	case *heartbeatClient:
		return m.admitClient(client, period)
	}
	panic("BUG: ssh: unknown kind of announced client")
}

// admitClient agrees the values with a client that answers heartbeats, and
// judges them against the idle timeout and period.
func (m *monitoredSession) admitClient(client *heartbeatClient, period time.Duration) (confirm.Monitor, error) {
	router, err := m.routerTiming()
	if err != nil {
		return confirm.Monitor{}, unmonitoredRefusal(err,
			"Ze cannot read the heartbeat settings of this router, so it cannot monitor the commit",
			nothingApplied)
	}
	timing, side, err := agreeHeartbeat(router, client.operator)
	if err != nil {
		return confirm.Monitor{}, unmonitoredRefusal(err,
			"Ze cannot agree heartbeat values with your client, so it cannot monitor the commit",
			nothingApplied)
	}
	if refusal := refuseLossTime(timing, side, m.idleTimeout); refusal != nil {
		return confirm.Monitor{}, refusal
	}
	if refusal := refusePeriod(timing, side, period); refusal != nil {
		return confirm.Monitor{}, refusal
	}
	return confirm.Monitor{
		Heartbeat: &monitoredHeartbeat{sender: client.sender, timing: timing},
		Interval:  timing.Interval(),
		LossLimit: timing.LossLimit(),
		Closed:    client.sender.closed,
	}, nil
}

// unmonitoredRefusal refuses a monitored commit, and names the commit that the
// same session does accept. cause is nil when problem and why say it all.
func unmonitoredRefusal(cause error, problem, why string) *opererr.Error {
	fix := contract.CommitCommand(contract.CommitConfirmed)
	if cause == nil {
		return opererr.New(problem, why, fix)
	}
	return opererr.Wrap(cause, problem, why, fix)
}

// refuseOwnAddress refuses a session that comes from this router. It answers nil
// for any other. It refuses when it cannot tell, because a monitored commit that
// watches nothing would read as a proof.
func (m *monitoredSession) refuseOwnAddress() *opererr.Error {
	if !m.peer.IsValid() {
		return unmonitoredRefusal(nil,
			"Ze does not know the address that this session comes from, so it cannot monitor the commit",
			"a session from the router itself stays up when the router is unreachable. "+nothingApplied)
	}
	peer := m.peer.Unmap().WithZone("")
	if peer.IsLoopback() {
		return ownAddressRefusal(peer)
	}
	addresses, err := m.routerAddresses(m.networkInstance)
	if err != nil {
		return unmonitoredRefusal(err,
			"Ze cannot tell whether this session comes from the router itself, so it cannot monitor the commit",
			"it could not read the addresses of the router. "+nothingApplied)
	}
	for _, address := range addresses {
		prefix, ok := address.(*net.IPNet)
		if !ok {
			continue
		}
		own, ok := netip.AddrFromSlice(prefix.IP)
		if !ok {
			continue
		}
		if own.Unmap() == peer {
			return ownAddressRefusal(peer)
		}
	}
	return nil
}

func ownAddressRefusal(peer netip.Addr) *opererr.Error {
	var problem textbuf.Buffer
	return unmonitoredRefusal(nil,
		problem.Str("this session comes from the router itself (").Str(peer.String()).
			Str("), so Ze cannot monitor the commit").String(),
		"such a session stays up when the router is unreachable, so its heartbeats would prove nothing. "+nothingApplied)
}

// refuseLossTime refuses a loss time that the idle timeout of the connection
// would cut: nothing renews that timeout during an outage.
func refuseLossTime(timing sshclient.HeartbeatTiming, side heartbeatSide, idleTimeout time.Duration) *opererr.Error {
	if idleTimeout == 0 {
		return nil
	}
	if timing.LossTime() < idleTimeout {
		return nil
	}
	var problem, why textbuf.Buffer
	problem.Str("Ze would need ").Int(wholeSeconds(timing.LossTime())).
		Str(" seconds to see that the connection is lost, and the SSH idle timeout closes this session after ").
		Int(wholeSeconds(idleTimeout))
	addTimingSource(why.Str(nothingApplied).Str(". The first time is "), timing, side)
	if idleTimeoutFromEnvironment() {
		why.Str(", or raise ZE_SSH_IDLE_TIMEOUT on the router, which overrides its configured idle timeout")
	} else {
		why.Str(", or raise environment ssh idle-timeout on the router")
	}
	why.Str(". A new idle timeout applies after Ze restarts")
	return unmonitoredRefusal(nil, problem.String(), why.String())
}

// refusePeriod refuses a period that is not longer than the loss time, or is
// longer than any commit accepts.
func refusePeriod(timing sshclient.HeartbeatTiming, side heartbeatSide, period time.Duration) *opererr.Error {
	shortest := wholeSeconds(timing.LossTime()) + 1
	longest := int64(contract.CommitConfirmedSecondsMax)
	var problem, why textbuf.Buffer
	if shortest > longest {
		problem.Str("Ze would need ").Int(wholeSeconds(timing.LossTime())).
			Str(" seconds to see that the connection is lost, and no monitored commit is longer than ").Int(longest)
		addTimingSource(why.Str(nothingApplied).Str(". The first time is "), timing, side)
		return unmonitoredRefusal(nil, problem.String(), why.String())
	}
	inRange := period >= time.Duration(shortest)*time.Second && period <= time.Duration(longest)*time.Second
	if inRange {
		return nil
	}
	problem.Str("this session accepts a monitored commit of ").Int(shortest).Str(" to ").Int(longest).
		Str(" seconds, not ").Int(wholeSeconds(period))
	why.Str("the period must be longer than the ").Int(wholeSeconds(timing.LossTime())).
		Str(" seconds that Ze needs to see that the connection is lost. ").
		Str(nothingApplied).Str(". That time is ")
	addTimingSource(&why, timing, side)
	why.Str(" for a shorter period")
	var fix textbuf.Buffer
	return opererr.New(problem.String(), why.String(), fix.Str("commit monitored ").Int(shortest).String())
}

// addTimingSource writes the values in force, the side they come from and how to
// lower them there. A client reads its own values when it starts.
func addTimingSource(tb *textbuf.Buffer, timing sshclient.HeartbeatTiming, side heartbeatSide) {
	tb.Str("interval ").Int(wholeSeconds(timing.Interval())).Str(" times loss limit ").Int(int64(timing.LossLimit()))
	switch side {
	case heartbeatSideRouter:
		tb.Str(", which the router sets: lower one of them in system ssh heartbeat on the router")
	case heartbeatSideOperator:
		tb.Str(", which your Ze client sets: lower one of them on your machine and start the client again")
	case heartbeatSideUnspecified:
		panic("BUG: ssh: heartbeat values that come from no side")
	}
}

// wholeSeconds is d in seconds. Every time that is shown here is a whole number
// of them.
func wholeSeconds(d time.Duration) int64 { return int64(d / time.Second) }
