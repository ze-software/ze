// Design: docs/architecture/aaa-tacacs.md -- a server that does not answer is marked down and checked
// Related: server_choice.go -- what a request may do with a server that is down
// Detail: server_states.go -- the live monitors, their events and show aaa servers

package aaa

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// ServerCheckInterval is the time between two checks of a server that is
	// down, and the longest one check may take. The first check starts when the
	// server goes down.
	ServerCheckInterval = 30 * time.Second

	// ServerCheckUser is the user name every check logs in with. It is a name no
	// operator should create, and each check draws a new random password, so the
	// expected answer is a rejection. Any answer shows that the server is back.
	ServerCheckUser = "ze-server-check"

	// PurposeLogin and PurposeSubscriber name what a client's servers decide:
	// who may log in to this device, and which subscriber may open a session.
	PurposeLogin      = "login"
	PurposeSubscriber = "subscriber"

	// CauseNoAnswer and CauseRefused are the causes every protocol shares. A
	// cause completes the sentence "the server is down: ...".
	CauseNoAnswer = "it did not answer"
	CauseRefused  = "it refused the connection"
)

// checkGuard is the panic boundary of every server check. A contained panic is
// logged, counted in ze_task_panics_total{component="aaa",task="server-check"}
// and crash-recorded.
var checkGuard = taskguard.New("aaa", slogutil.Logger("aaa"))

// checkTask is declared once so its count exists before the first panic.
var checkTask = checkGuard.Task("server-check",
	"the server stays marked down and Ze checks it again after the interval")

// ServerMonitorConfig describes the servers of one client.
type ServerMonitorConfig struct {
	Protocol string // the backend name the state is shown and reported under
	// Purpose is what the servers decide. A monitor with none is not shown and
	// raises no event: its client asks nothing that marks a server down.
	Purpose string
	Servers []string // "host:port", in the configured order
	// Check sends one check request to a server and answers nil when the server
	// gave any valid reply. It MUST return when ctx ends.
	Check func(ctx context.Context, address string) error
	// Cause says why a check failed with err, or answers "" for an error it does
	// not know. It MUST NOT put a secret in its answer. Nil knows no error.
	Cause func(err error) string
	// AllDown says what happens to requests while every server is down, in the
	// words of a log line.
	AllDown string
	Logger  *slog.Logger
	Clock   clock.Clock // nil means the system clock
}

// ServerMonitor holds which servers of one client are down, and checks those
// until they answer. Every server starts up. Safe for concurrent use.
// Callers MUST call Close when the client ends.
type ServerMonitor struct {
	config    ServerMonitorConfig
	servers   []*monitoredServer // configured order, one entry for each address
	byAddress map[string]*monitoredServer
	ctx       context.Context //nolint:containedctx // the workers' lifetime, ended by Close
	cancel    context.CancelFunc
	workers   sync.WaitGroup

	mu        sync.Mutex
	downCount int
	closed    bool
}

// monitoredServer is one server's state. ServerMonitor.mu guards every field
// but address and wake.
type monitoredServer struct {
	address   string
	wake      chan struct{} // tells the worker that the server went down
	down      bool
	cause     string    // why the server is down, empty while it is up
	since     time.Time // when the server last went up or down
	answered  time.Time // when the last valid answer came, zero before the first
	nextCheck time.Time // the check after the one running; meaningful only while down
	silences  uint64    // requests the server did not answer
}

// NewServerMonitor starts one worker for each server. A worker waits, without a
// timer, until its server goes down.
func NewServerMonitor(config ServerMonitorConfig) *ServerMonitor {
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	if config.Clock == nil {
		config.Clock = clock.RealClock{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &ServerMonitor{
		config:    config,
		byAddress: make(map[string]*monitoredServer, len(config.Servers)),
		ctx:       ctx,
		cancel:    cancel,
	}
	now := config.Clock.Now()
	for _, address := range config.Servers {
		if _, known := m.byAddress[address]; known {
			continue
		}
		server := &monitoredServer{address: address, wake: make(chan struct{}, 1), since: now}
		m.byAddress[address] = server
		m.servers = append(m.servers, server)
	}
	liveMonitors.add(m)
	for _, server := range m.servers {
		m.workers.Go(func() { m.watch(server) })
	}
	return m
}

// Close stops the checks, waits for the workers and withdraws the monitor's
// warnings and rows. The state then stays as it is and OrderServers still
// answers from it, so a client may send its last requests after Close. A
// second call only waits. Safe for concurrent use.
func (m *ServerMonitor) Close() {
	m.cancel()
	m.workers.Wait()
	liveMonitors.remove(m)
}

// OrderServers sorts servers for one request. order holds the servers to ask:
// the ones that are up in the configured order, then, when choice allows them,
// the ones that are down. skipped holds the ones choice leaves out because they
// are down. A server that already failed the login of choice is in neither.
func OrderServers[S any](m *ServerMonitor, servers []S, address func(S) string, choice ServerChoice) (order, skipped []S) {
	m.mu.Lock()
	defer m.mu.Unlock()
	order = make([]S, 0, len(servers))
	var down []S
	for _, server := range servers {
		name := address(server)
		state, known := m.byAddress[name]
		isDown := known && state.down
		if choice.excludes(name, isDown) {
			continue
		}
		if isDown {
			down = append(down, server)
			continue
		}
		order = append(order, server)
	}
	if !choice.upOnly {
		return append(order, down...), nil
	}
	if len(down) > 0 && choice.login != nil {
		choice.login.leftOut = true
	}
	return order, down
}

// Now reads the monitor's clock. A caller reads it when a request starts and
// gives it to NoteUnanswered when that request ends with no answer.
func (m *ServerMonitor) Now() time.Time { return m.config.Clock.Now() }

// NoteAnswered records that address gave a valid answer, so the server is up.
func (m *ServerMonitor) NoteAnswered(address string) {
	if !m.recordAnswer(address) {
		return
	}
	liveMonitors.markUp(m, address)
}

// NoteUnanswered records that address did not answer a request that started at
// started (Now), so the server is down until it answers one. cause completes
// the sentence "the server is down: ..." and MUST NOT hold a secret.
//
// It changes nothing when the server answered another request after started: the
// server is there, and only this request got no answer.
func (m *ServerMonitor) NoteUnanswered(address string, started time.Time, cause string) {
	liveMonitors.markDown(m, address, started, cause)
}

// SilenceCount answers how many requests address left without an answer, except
// the ones NoteUnanswered ignored. known is false for an address the monitor
// does not hold, which has no count. A caller that waits its turn for a server
// compares two counts to learn that the server failed somebody else in the
// meantime.
func (m *ServerMonitor) SilenceCount(address string) (count uint64, known bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	server, known := m.byAddress[address]
	if !known {
		return 0, false
	}
	return server.silences, true
}

func (m *ServerMonitor) isDown(address string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	server, known := m.byAddress[address]
	if !known {
		return false
	}
	return server.down
}

// recordAnswer stores the time of a valid answer from address. It reports
// whether the server is still marked down, so the caller must mark it up.
func (m *ServerMonitor) recordAnswer(address string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	server, known := m.byAddress[address]
	if !known {
		return false
	}
	server.answered = m.config.Clock.Now()
	return server.down
}

// setUp stores that address is up and reports whether it was down.
func (m *ServerMonitor) setUp(address string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false
	}
	server, known := m.byAddress[address]
	if !known {
		return false
	}
	if !server.down {
		return false
	}
	server.down = false
	server.cause = ""
	server.since = m.config.Clock.Now()
	m.downCount--
	return true
}

// downNews is what a request or a check without an answer changed.
type downNews uint8

const (
	downNothing downNews = iota // the state is as it was
	downCause                   // the server was down already, for another cause
	downServer                  // the server was up until now
)

// setDown stores what a request that started at started and got no answer says
// about address. someUp reports whether a server that is up remains.
func (m *ServerMonitor) setDown(address string, started time.Time, cause string) (news downNews, someUp bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return downNothing, false
	}
	server, known := m.byAddress[address]
	if !known {
		return downNothing, false
	}
	if server.answered.After(started) {
		return downNothing, false
	}
	server.silences++
	if server.down {
		return m.setCauseLocked(server, cause)
	}
	now := m.config.Clock.Now()
	server.down = true
	server.cause = cause
	server.since = now
	server.nextCheck = now.Add(ServerCheckInterval)
	m.downCount++
	select {
	case server.wake <- struct{}{}:
	default: // the worker already has a wake it did not take yet
	}
	return downServer, m.downCount < len(m.servers)
}

// setCheckCause stores why a check of server failed.
func (m *ServerMonitor) setCheckCause(server *monitoredServer, cause string) (news downNews, someUp bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return downNothing, false
	}
	if !server.down {
		return downNothing, false // a request got an answer during the check
	}
	return m.setCauseLocked(server, cause)
}

// setCauseLocked gives a server that is down its latest cause. The caller MUST
// hold m.mu.
func (m *ServerMonitor) setCauseLocked(server *monitoredServer, cause string) (news downNews, someUp bool) {
	if server.cause == cause {
		return downNothing, false
	}
	server.cause = cause
	return downCause, m.downCount < len(m.servers)
}

// watch is one server's worker. It waits until the server goes down, checks it
// at once, then once in each interval until it is up. A healthy server that
// left one request without an answer is therefore back after one round trip. It
// ends when Close cancels the context.
func (m *ServerMonitor) watch(server *monitoredServer) {
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-server.wake:
		}
		for m.checkNow(server) && m.awaitCheck(server) {
			// The server is still down and its next check is due.
		}
	}
}

// checkNow checks the server. It reports whether the worker must go on: the
// check failed and Close was not called.
func (m *ServerMonitor) checkNow(server *monitoredServer) bool {
	if !m.startCheck(server) {
		return false
	}
	err := m.check(server)
	if m.ctx.Err() != nil {
		return false
	}
	if err == nil {
		m.NoteAnswered(server.address)
		return false
	}
	m.config.Logger.Debug("AAA server check got no valid answer",
		"protocol", m.config.Protocol, "server", server.address, "error", err)
	liveMonitors.checkFailed(m, server, m.checkCause(err))
	return true
}

// checkCause says why a check failed, in the words of the protocol when it
// knows the error.
func (m *ServerMonitor) checkCause(err error) string {
	if m.config.Cause != nil {
		if cause := m.config.Cause(err); cause != "" {
			return cause
		}
	}
	var cause textbuf.Buffer
	cause.Str("the check of it failed (").Str(slogutil.BoundText(err.Error())).Str(")")
	return cause.String()
}

// check makes one check, bounded by ServerCheckInterval.
func (m *ServerMonitor) check(server *monitoredServer) (err error) {
	describe := func() taskguard.Context {
		var unit textbuf.Buffer
		unit.Str(m.config.Protocol).Str(" server ").Str(server.address)
		return taskguard.Context{Unit: unit.String()}
	}
	defer checkTask.Contain(describe, func(p *taskguard.Panic) { err = p })

	ctx, cancel := context.WithTimeout(m.ctx, ServerCheckInterval)
	defer cancel()
	return m.config.Check(ctx, server.address)
}

// startCheck plans the check after this one, one interval from now. It reports
// false when the server is up, so no check is needed.
func (m *ServerMonitor) startCheck(server *monitoredServer) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !server.down {
		return false
	}
	server.nextCheck = m.config.Clock.Now().Add(ServerCheckInterval)
	return true
}

// untilCheck answers the wait until the server's next check, which is a whole
// interval when the last check used all of its own. It reports false when the
// server is up.
func (m *ServerMonitor) untilCheck(server *monitoredServer) (time.Duration, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !server.down {
		return 0, false
	}
	now := m.config.Clock.Now()
	if !server.nextCheck.After(now) {
		server.nextCheck = now.Add(ServerCheckInterval)
	}
	return server.nextCheck.Sub(now), true
}

// awaitCheck waits until the server's next check is due. A server that went up
// and down again in the meantime is due at once. It reports false when the
// server is up or Close was called.
func (m *ServerMonitor) awaitCheck(server *monitoredServer) bool {
	wait, down := m.untilCheck(server)
	if !down {
		return false
	}
	fired := make(chan struct{}, 1)
	timer := m.config.Clock.AfterFunc(wait, func() { fired <- struct{}{} })
	defer timer.Stop()
	select {
	case <-m.ctx.Done():
		return false
	case <-server.wake:
		return true
	case <-fired:
		return true
	}
}
