package l2tp

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/metrics"
)

// sessionScrape runs one poll and returns the lines /metrics then serves for the
// sessions, comments left out.
func sessionScrape(t *testing.T, reg *metrics.PrometheusRegistry, poller *l2tpStatsPoller) []string {
	t.Helper()
	poller.poll()
	var lines []string
	for line := range strings.SplitSeq(cqmAPIScrape(t, reg), "\n") {
		if strings.HasPrefix(line, "ze_l2tp_session") {
			lines = append(lines, line)
		}
	}
	return lines
}

// newSessionPoller binds the metrics to a registry of its own and returns a
// poller over reactor that reads each interface from counters.
func newSessionPoller(t *testing.T, reactor *l2tpReactor, counters map[string]iface.InterfaceStats) (*metrics.PrometheusRegistry, *l2tpStatsPoller) {
	t.Helper()
	previous := l2tpMetricsPtr.Load()
	t.Cleanup(func() { l2tpMetricsPtr.Store(previous) })
	reg := metrics.NewPrometheusRegistry()
	bindL2TPMetrics(reg)
	poller := newL2TPStatsPoller([]*l2tpReactor{reactor}, time.Minute)
	poller.readStats = func(name string) (*iface.InterfaceStats, error) {
		stats, ok := counters[name]
		if !ok {
			return nil, fmt.Errorf("no interface %s", name)
		}
		return &stats, nil
	}
	return reg, poller
}

// sessionFor is an established session of login on ppp<sid>, with an address.
func sessionFor(sid uint16, login, address string) *L2TPSession {
	return &L2TPSession{
		localSID: sid, state: L2TPSessionEstablished, createdAt: time.Now(),
		pppInterface: fmt.Sprintf("ppp%d", sid), username: login, assignedAddr: netip.MustParseAddr(address),
	}
}

// VALIDATES: the session metrics name no customer and no session, and serve the
// same number of series for one session as for fifty.
// PREVENTS: a scrape that lists the login and the address of each subscriber, and
// one set of series for each session a router carries.
func TestSessionMetricsNameNoCustomerAndStayBounded(t *testing.T) {
	reactor := newReactorForSnapshot(t)
	insertEstablishedTunnel(t, reactor, 11, 21, netip.MustParseAddrPort("192.0.2.1:1701"),
		sessionFor(7001, "alice@isp.example", "198.51.100.1"))
	counters := map[string]iface.InterfaceStats{"ppp7001": {RxBytes: 100, TxBytes: 200, RxPackets: 1, TxPackets: 2}}
	reg, poller := newSessionPoller(t, reactor, counters)

	one := sessionScrape(t, reg, poller)
	require.NotEmpty(t, one)
	for _, private := range []string{"alice", "198.51.100.1", "7001", "caller_id=", "username=", "sid=", "ip=", "ifname="} {
		require.NotContains(t, strings.Join(one, "\n"), private)
	}

	many := make([]*L2TPSession, 0, 49)
	for i := range 49 {
		sid := uint16(8000 + i) //nolint:gosec // at most 8048
		many = append(many, sessionFor(sid, fmt.Sprintf("user%d@isp.example", i), fmt.Sprintf("203.0.113.%d", i+1)))
		counters[fmt.Sprintf("ppp%d", sid)] = iface.InterfaceStats{RxBytes: 10, TxBytes: 20, RxPackets: 1, TxPackets: 2}
	}
	insertEstablishedTunnel(t, reactor, 12, 22, netip.MustParseAddrPort("192.0.2.2:1701"), many...)

	fifty := sessionScrape(t, reg, poller)
	require.Len(t, fifty, len(one), "the number of series grew with the sessions")
	require.Contains(t, fifty, "ze_l2tp_sessions_active 50")
	require.Contains(t, fifty, `ze_l2tp_session_state{state="established"} 50`)
	require.NotContains(t, strings.Join(fifty, "\n"), "isp.example")
}

// VALIDATES: the traffic counters add up every session, never go down when one
// ends, and count a new session on a reused interface name from its first byte.
// PREVENTS: a total that loses the traffic of ended sessions, which a reader takes
// for a restart of Ze.
func TestSessionTrafficAddsUpAcrossSessions(t *testing.T) {
	reactor := newReactorForSnapshot(t)
	insertEstablishedTunnel(t, reactor, 11, 21, netip.MustParseAddrPort("192.0.2.1:1701"),
		sessionFor(1, "alice", "198.51.100.1"))
	insertEstablishedTunnel(t, reactor, 12, 22, netip.MustParseAddrPort("192.0.2.2:1701"),
		sessionFor(2, "bob", "198.51.100.2"))
	counters := map[string]iface.InterfaceStats{
		"ppp1": {RxBytes: 100, TxBytes: 1000, RxPackets: 1, TxPackets: 10},
		"ppp2": {RxBytes: 200, TxBytes: 2000, RxPackets: 2, TxPackets: 20},
	}
	reg, poller := newSessionPoller(t, reactor, counters)
	requireTraffic := func(rxBytes, txBytes, rxPackets, txPackets int) {
		t.Helper()
		lines := sessionScrape(t, reg, poller)
		require.Contains(t, lines, fmt.Sprintf("ze_l2tp_session_rx_bytes_total %d", rxBytes))
		require.Contains(t, lines, fmt.Sprintf("ze_l2tp_session_tx_bytes_total %d", txBytes))
		require.Contains(t, lines, fmt.Sprintf("ze_l2tp_session_rx_packets_total %d", rxPackets))
		require.Contains(t, lines, fmt.Sprintf("ze_l2tp_session_tx_packets_total %d", txPackets))
	}
	requireTraffic(300, 3000, 3, 30)
	requireTraffic(300, 3000, 3, 30) // Nothing moved between two polls.

	counters["ppp2"] = iface.InterfaceStats{RxBytes: 250, TxBytes: 2500, RxPackets: 3, TxPackets: 25}
	requireTraffic(350, 3500, 4, 35)

	// alice hangs up, and one poll sees her gone. Then carol gets ppp1, with more
	// traffic than alice had: all of it is carol's.
	reactor.tunnelsMu.Lock()
	delete(reactor.tunnelsByLocalID[11].sessions, 1)
	reactor.tunnelsMu.Unlock()
	requireTraffic(350, 3500, 4, 35)
	reactor.tunnelsMu.Lock()
	reactor.tunnelsByLocalID[11].sessions[3] = &L2TPSession{
		localSID: 3, state: L2TPSessionEstablished, pppInterface: "ppp1", username: "carol",
	}
	reactor.tunnelsMu.Unlock()
	counters["ppp1"] = iface.InterfaceStats{RxBytes: 1000, TxBytes: 10000, RxPackets: 10, TxPackets: 100}
	requireTraffic(1350, 13500, 14, 135)
}

// VALIDATES: the state gauge counts the sessions of each state, and a state no
// session is in any more goes back to zero.
func TestSessionStateCountsSessions(t *testing.T) {
	reactor := newReactorForSnapshot(t)
	waiting := &L2TPSession{localSID: 5, state: L2TPSessionWaitConnect}
	insertEstablishedTunnel(t, reactor, 11, 21, netip.MustParseAddrPort("192.0.2.1:1701"), waiting)
	reg, poller := newSessionPoller(t, reactor, nil)

	lines := sessionScrape(t, reg, poller)
	require.Contains(t, lines, `ze_l2tp_session_state{state="wait-connect"} 1`)
	require.Contains(t, lines, `ze_l2tp_session_state{state="established"} 0`)

	reactor.tunnelsMu.Lock()
	waiting.state = L2TPSessionEstablished
	reactor.tunnelsMu.Unlock()
	lines = sessionScrape(t, reg, poller)
	require.Contains(t, lines, `ze_l2tp_session_state{state="wait-connect"} 0`)
	require.Contains(t, lines, `ze_l2tp_session_state{state="established"} 1`)
}
