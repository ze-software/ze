// Design: docs/architecture/config/yang-config-design.md -- commit monitored: what the window asks of the connection it watches
// Related: confirm.go -- the daemon's confirmed-commit window
// Related: watch.go -- the one caller of Exchange

package confirm

import (
	"context"
	"time"
)

// MonitoredSession is an operator's session that `commit monitored` can watch.
// An editor whose session has none MUST hold a nil interface, and the command is
// then refused.
type MonitoredSession interface {
	// Admit checks that a monitored commit of this period can be judged over the
	// session, and agrees the interval and the loss limit with the client. It
	// sends nothing and waits for nothing. Its error is the refusal to show, and
	// says that nothing was applied.
	Admit(period time.Duration) (Monitor, error)
}

// Monitor is what one monitored commit is judged by. The values are agreed when
// the command is typed and never change for that commit, so the change under
// test cannot alter its own test. Only MonitoredSession.Admit builds one.
type Monitor struct {
	Heartbeat Heartbeat
	// Interval is the time between two heartbeats, and at least one second.
	Interval time.Duration
	// LossLimit is how many losses in a row revert the change, and at least 1.
	LossLimit uint8
	// Closed is closed when the connection ends, so that the change goes back then
	// and not at the next heartbeat, which can be a minute away. Nil says that only
	// a heartbeat can find it out.
	Closed <-chan struct{}
}

// Heartbeat is the connection that a monitored commit watches: the one from the
// Ze client of the operator who typed it. The session supplies it, so this
// package imports no SSH code.
//
// Exchange sends one heartbeat and waits for its answer. apply is the number of
// the commit under test, new for each apply, and tells the client when to log in
// again. Exchange can wait for as long as the connection is open, so the
// window's worker MUST NOT call it. At most one call may be in progress.
//
// A canceled ctx ends the wait. Every error means that the heartbeat was not
// answered: one that wraps net.ErrClosed says that the connection is gone, so
// no later heartbeat can be answered either.
type Heartbeat interface {
	Exchange(ctx context.Context, apply uint64) (HeartbeatAnswer, error)
}

// HeartbeatAnswer is what the client says when it answers a heartbeat.
type HeartbeatAnswer struct {
	// Apply is the number that the answer is about. It can be an earlier one
	// than the heartbeat carried. The connection then works, and LoggedIn says
	// nothing about the commit under test.
	Apply uint64
	// LoggedIn reports that a new login worked after that apply. False means not
	// yet.
	LoggedIn bool
}
