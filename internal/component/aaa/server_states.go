// Design: docs/architecture/aaa-tacacs.md -- the events of a server change and show aaa servers
// Overview: server_monitor.go -- the state these events and rows come from

package aaa

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// CodeAAAServerDown names the warning that is active while a server is
	// marked down.
	CodeAAAServerDown = "doctor-aaa-server-down"

	showServersCommand = "show aaa servers"
)

// ServerState is one row of show aaa servers.
type ServerState struct {
	Protocol  string
	Purpose   string
	Address   string // "host:port"
	Down      bool
	Cause     string    // why the server is down, empty while it is up
	Since     time.Time // when the server last went up or down
	NextCheck time.Time // zero while the server is up
}

// monitorSet is every live monitor. Its lock also orders the events: a change
// and its event happen under it, so a raise and a clear for one server cannot
// pass each other. It is taken before ServerMonitor.mu, never after.
type monitorSet struct {
	mu       sync.Mutex
	monitors []*ServerMonitor // oldest first
}

var liveMonitors = &monitorSet{}

func (s *monitorSet) add(m *ServerMonitor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.monitors = append(s.monitors, m)
}

// remove takes m out and clears its warnings. During a reload the old and the
// new client are both live, so a warning stays when another monitor holds the
// same server down.
func (s *monitorSet) remove(m *ServerMonitor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := slices.Index(s.monitors, m)
	if index < 0 {
		return
	}
	s.monitors = slices.Delete(s.monitors, index, index+1)
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	for _, state := range m.states() {
		if state.Down {
			s.clearLocked(state)
		}
	}
}

// markUp stores that one server is up and publishes the change.
func (s *monitorSet) markUp(m *ServerMonitor, address string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !m.setUp(address) {
		return
	}
	state := ServerState{Protocol: m.config.Protocol, Purpose: m.config.Purpose, Address: address}
	// The line reports nothing wrong, so it is not a warning. The active warning
	// of the outage ends here too.
	m.config.Logger.Info("AAA server is up: it answered, so Ze uses it again",
		"protocol", state.Protocol, "purpose", state.Purpose, "server", address,
		"show", showServersCommand)
	s.clearLocked(state)
}

// markDown stores that one server did not answer a request that started at
// started, and publishes what changed.
func (s *monitorSet) markDown(m *ServerMonitor, address string, started time.Time, cause string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	news, someUp := m.setDown(address, started, cause)
	s.publishDownLocked(m, address, cause, news, someUp)
}

// checkFailed stores why a check of a server that is down failed, and publishes
// a cause that differs from the last one.
func (s *monitorSet) checkFailed(m *ServerMonitor, server *monitoredServer, cause string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	news, someUp := m.setCheckCause(server, cause)
	s.publishDownLocked(m, server.address, cause, news, someUp)
}

// publishDownLocked logs a server that went down and raises its warning. A new
// cause of a server that was down already only refreshes the warning. The
// caller MUST hold s.mu.
func (s *monitorSet) publishDownLocked(m *ServerMonitor, address, cause string, news downNews, someUp bool) {
	if news == downNothing {
		return
	}
	state := ServerState{Protocol: m.config.Protocol, Purpose: m.config.Purpose, Address: address}
	effect := "requests go to the servers that are up"
	if !someUp {
		effect = m.config.AllDown
	}
	if news == downServer {
		m.config.Logger.Warn("AAA server is down",
			"code", CodeAAAServerDown,
			"protocol", state.Protocol, "purpose", state.Purpose, "server", address,
			"cause", cause, "effect", effect, "check-interval", ServerCheckInterval.String(),
			"show", showServersCommand)
	}
	if state.Purpose == "" {
		return
	}
	var message textbuf.Buffer
	message.Str(state.Protocol).Str(" server ").Str(address).
		Str(" is down: ").Str(cause).Str(". Now ").Str(effect).
		Str(". Ze checks it every ").Str(ServerCheckInterval.String()).
		Str(" and uses it again when it answers")
	report.RaiseWarningFix(state.Protocol, CodeAAAServerDown, state.subject(),
		report.FitMessage(message.String()), showServersCommand)
}

// clearLocked withdraws the warning of state unless another live monitor holds
// the same server down. The caller MUST hold s.mu.
func (s *monitorSet) clearLocked(state ServerState) {
	if state.Purpose == "" {
		return
	}
	for _, other := range s.monitors {
		if other.config.Protocol != state.Protocol {
			continue
		}
		if other.config.Purpose != state.Purpose {
			continue
		}
		if other.isDown(state.Address) {
			return
		}
	}
	report.ClearWarning(state.Protocol, CodeAAAServerDown, state.subject())
}

func (s ServerState) subject() string {
	var subject textbuf.Buffer
	subject.Str(s.Purpose).Str(" server ").Str(s.Address)
	return subject.String()
}

func (m *ServerMonitor) states() []ServerState {
	m.mu.Lock()
	defer m.mu.Unlock()
	states := make([]ServerState, 0, len(m.servers))
	for _, server := range m.servers {
		state := ServerState{
			Protocol: m.config.Protocol,
			Purpose:  m.config.Purpose,
			Address:  server.address,
			Down:     server.down,
			Cause:    server.cause,
			Since:    server.since,
		}
		if server.down {
			state.NextCheck = server.nextCheck
		}
		states = append(states, state)
	}
	return states
}

// ServerStates answers the servers in use, sorted by protocol and purpose, and
// inside one client in the configured order. While a reload replaces a client,
// only the newest one is listed.
func ServerStates() []ServerState {
	type use struct{ protocol, purpose string }
	liveMonitors.mu.Lock()
	newest := make(map[use]*ServerMonitor)
	for _, m := range liveMonitors.monitors {
		if m.config.Purpose != "" {
			newest[use{m.config.Protocol, m.config.Purpose}] = m
		}
	}
	liveMonitors.mu.Unlock()

	states := []ServerState{}
	for _, m := range newest {
		states = append(states, m.states()...)
	}
	slices.SortStableFunc(states, func(a, b ServerState) int {
		if order := strings.Compare(a.Protocol, b.Protocol); order != 0 {
			return order
		}
		return strings.Compare(a.Purpose, b.Purpose)
	})
	return states
}
