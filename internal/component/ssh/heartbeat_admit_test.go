// Design: docs/architecture/ssh/README.md -- which sessions commit monitored can watch, and whose values apply

package ssh

import (
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/config/system/yang" // registers ze-system-conf.yang, which the SSH module augments
	_ "github.com/ze-software/ze/internal/component/ssh/yang"           // registers ze-ssh-conf.yang, which declares the defaults
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
)

// operatorForTest builds an operator's pair. 0 leaves a value out.
func operatorForTest(t *testing.T, interval, lossLimit uint8) sshclient.OperatorHeartbeat {
	t.Helper()
	var operator sshclient.OperatorHeartbeat
	var err error
	if interval != 0 {
		operator, err = operator.WithInterval(interval)
		require.NoError(t, err)
	}
	if lossLimit != 0 {
		operator, err = operator.WithLossLimit(lossLimit)
		require.NoError(t, err)
	}
	return operator
}

func timingForTest(t *testing.T, interval, lossLimit uint8) sshclient.HeartbeatTiming {
	t.Helper()
	timing, err := sshclient.NewHeartbeatTiming(interval, lossLimit)
	require.NoError(t, err)
	return timing
}

// admitTestSession is a session from outside the router, whose client announced
// operator, on a router with its own pair.
func admitTestSession(t *testing.T, router sshclient.HeartbeatTiming, operator sshclient.OperatorHeartbeat) *monitoredSession {
	t.Helper()
	return &monitoredSession{
		client:          &heartbeatClient{operator: operator, sender: &heartbeatSender{}},
		peer:            netip.MustParseAddr("203.0.113.2"),
		routerTiming:    func() (sshclient.HeartbeatTiming, error) { return router, nil },
		routerAddresses: func(string) ([]net.Addr, error) { return nil, nil },
	}
}

// requireRefusal checks the two things that every refusal owes: it says that
// nothing was applied, and it ends with fix.
func requireRefusal(t *testing.T, err error, fix string) {
	t.Helper()
	require.Error(t, err)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "%T", err)
	assert.Contains(t, err.Error(), nothingApplied)
	if fix != "" {
		assert.Equal(t, fix, refusal.Fix())
	}
}

var confirmedFix = contract.CommitCommand(contract.CommitConfirmed)

// VALIDATES: AC-23: the pair of one side applies whole, the one with the longer
// interval times loss limit. Equal times give the router's. A value that the
// operator left out is the default within their pair, and an operator with neither
// has no pair.
// PREVENTS: a mix of the two sides' values, which neither side asked for.
//
// MUTATION: take the larger of each value, and "operator longer" answers 5 and 10.
func TestHeartbeatTakesPairWithLongerDetection(t *testing.T) {
	cases := []struct {
		name              string
		router            [2]uint8
		operator          [2]uint8
		interval, lossLim uint8
		side              heartbeatSide
	}{
		{"operator longer", [2]uint8{1, 10}, [2]uint8{5, 3}, 5, 3, heartbeatSideOperator},
		{"router longer, sides swapped", [2]uint8{5, 3}, [2]uint8{1, 10}, 5, 3, heartbeatSideRouter},
		{"equal", [2]uint8{2, 6}, [2]uint8{6, 2}, 2, 6, heartbeatSideRouter},
		{"operator sets the interval alone", [2]uint8{1, 10}, [2]uint8{4, 0}, 4, 3, heartbeatSideOperator},
		{"operator sets the loss limit alone", [2]uint8{2, 4}, [2]uint8{0, 20}, 1, 20, heartbeatSideOperator},
		{"operator sets one value, router longer", [2]uint8{2, 10}, [2]uint8{4, 0}, 2, 10, heartbeatSideRouter},
		{"operator sets none", [2]uint8{1, 2}, [2]uint8{0, 0}, 1, 2, heartbeatSideRouter},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := timingForTest(t, tc.router[0], tc.router[1])
			operator := operatorForTest(t, tc.operator[0], tc.operator[1])
			timing, side, err := agreeHeartbeat(router, operator)
			require.NoError(t, err)
			assert.Equal(t, timingForTest(t, tc.interval, tc.lossLim), timing)
			assert.Equal(t, tc.side, side)

			monitor, err := admitTestSession(t, router, operator).Admit(time.Minute)
			require.NoError(t, err)
			assert.Equal(t, time.Duration(tc.interval)*time.Second, monitor.Interval)
			assert.Equal(t, tc.lossLim, monitor.LossLimit)
			assert.NotNil(t, monitor.Heartbeat)
		})
	}
}

// VALIDATES: the Go defaults of the two values are those of the schema.
// PREVENTS: an operator's pair that is completed with a number the router does not
// use.
func TestHeartbeatDefaultsAreTheSchemaDefaults(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	interval, err := config.SchemaDefaultInt(schema, "system/ssh/heartbeat/interval")
	require.NoError(t, err)
	lossLimit, err := config.SchemaDefaultInt(schema, "system/ssh/heartbeat/loss-limit")
	require.NoError(t, err)
	assert.Equal(t, sshclient.HeartbeatIntervalDefault, interval)
	assert.Equal(t, sshclient.HeartbeatLossLimitDefault, lossLimit)
}

// VALIDATES: AC-25: a loss time that is not shorter than the idle timeout of the
// connection is refused. The message names both times, the side to change and both
// fixes. A timeout that is off is no bound. The timeout is that of the start of the
// server, whatever the configuration holds since.
// PREVENTS: an outage that the idle timeout ends before the losses are counted.
//
// MUTATION: leave idleTimeout out of Server.monitoredSession, and "a reload keeps the
// timeout of the start" fails.
func TestLossTimeBelowIdleTimeout(t *testing.T) {
	// Registered first, so it runs after the variable is restored.
	t.Cleanup(env.ResetCache)
	t.Setenv("ZE_SSH_IDLE_TIMEOUT", "")
	env.ResetCache()
	const period = time.Hour
	cases := []struct {
		name        string
		router      [2]uint8
		operator    [2]uint8
		idleTimeout time.Duration
		refused     string
	}{
		{"below", [2]uint8{10, 59}, [2]uint8{}, 600 * time.Second, ""},
		{"equal, router", [2]uint8{10, 60}, [2]uint8{}, 600 * time.Second, "which the router sets"},
		{"above, operator", [2]uint8{1, 3}, [2]uint8{11, 60}, 600 * time.Second, "start the client again"},
		{"off", [2]uint8{11, 60}, [2]uint8{}, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session := admitTestSession(t, timingForTest(t, tc.router[0], tc.router[1]), operatorForTest(t, tc.operator[0], tc.operator[1]))
			session.idleTimeout = tc.idleTimeout
			_, err := session.Admit(period)
			if tc.refused == "" {
				require.NoError(t, err)
				return
			}
			requireRefusal(t, err, confirmedFix)
			assert.ErrorContains(t, err, tc.refused)
			assert.ErrorContains(t, err, "closes this session after 600")
			assert.ErrorContains(t, err, "raise environment ssh idle-timeout")
			assert.ErrorContains(t, err, "after Ze restarts")
		})
	}

	t.Run("the variable sets the timeout", func(t *testing.T) {
		t.Cleanup(env.ResetCache)
		t.Setenv("ZE_SSH_IDLE_TIMEOUT", "3")
		env.ResetCache()
		server, err := NewServer(Config{HostKeyPath: t.TempDir() + "/key", IdleTimeout: 600})
		require.NoError(t, err)
		session := admitTestSession(t, timingForTest(t, 1, 3), sshclient.OperatorHeartbeat{})
		session.idleTimeout = server.IdleTimeout()
		_, err = session.Admit(period)
		requireRefusal(t, err, confirmedFix)
		assert.ErrorContains(t, err, "ZE_SSH_IDLE_TIMEOUT")
	})

	// The server takes the timeout when it is made. A reload gives a running server a
	// new source access policy and new listeners, and no timeout, so this case makes
	// the same two calls. It does not run the reload of the hub.
	t.Run("a reload keeps the timeout of the start", func(t *testing.T) {
		configured := heartbeatTestConfig(t)
		configured.IdleTimeout = 30
		lossLimit := uint8(3)
		configured.RouterHeartbeat = func() (sshclient.HeartbeatTiming, error) {
			return sshclient.NewHeartbeatTiming(1, lossLimit)
		}
		router := serveHeartbeatTestRouter(t, &configured)
		login := func(router *heartbeatTestRouter) *monitoredSession {
			client, _ := router.dial(t)
			require.True(t, announceForTest(t, client, sshclient.OperatorHeartbeat{}.Payload()))
			return router.openSession(t, client)
		}
		before := login(router)
		_, err := before.Admit(period)
		require.NoError(t, err, "3 seconds are below the 30 of the start")

		configured.IdleTimeout, lossLimit = 600, 40
		router.server.SetSourceAccess(configured.SourceAccess)
		require.NoError(t, router.server.Reconfigure(t.Context(), router.server.Addresses()))
		for name, session := range map[string]*monitoredSession{"session from before": before, "new session": login(router)} {
			_, err = session.Admit(period)
			requireRefusal(t, err, confirmedFix)
			assert.ErrorContains(t, err, "closes this session after 30", name)
			assert.ErrorContains(t, err, "after Ze restarts", name)
		}

		_, err = login(serveHeartbeatTestRouter(t, &configured)).Admit(period)
		assert.NoError(t, err, "a server that starts now has the 600 seconds")
	})
}

// VALIDATES: AC-7: the period must be longer than the loss time of the pair that
// applies. The refusal names the accepted range and the side that sets it, and the
// command it ends with is accepted.
// PREVENTS: a period that ends before a loss can be declared.
func TestMonitoredPeriodLongerThanLossTime(t *testing.T) {
	session := admitTestSession(t, timingForTest(t, 1, 3), sshclient.OperatorHeartbeat{})
	_, err := session.Admit(3 * time.Second)
	requireRefusal(t, err, "commit monitored 4")
	require.ErrorContains(t, err, "4 to 3600 seconds")
	assert.ErrorContains(t, err, "which the router sets")
	for _, period := range []time.Duration{4 * time.Second, time.Hour} {
		_, err = session.Admit(period)
		assert.NoError(t, err)
	}
	_, err = session.Admit(time.Hour + time.Second)
	requireRefusal(t, err, "commit monitored 4")

	session = admitTestSession(t, timingForTest(t, 1, 3), operatorForTest(t, 5, 4))
	_, err = session.Admit(20 * time.Second)
	requireRefusal(t, err, "commit monitored 21")
	assert.ErrorContains(t, err, "which your Ze client sets")

	// 60 times 60 leaves no period at all.
	session = admitTestSession(t, timingForTest(t, 60, 60), sshclient.OperatorHeartbeat{})
	_, err = session.Admit(time.Hour)
	requireRefusal(t, err, confirmedFix)
	assert.ErrorContains(t, err, "no monitored commit is longer than 3600")
}

// VALIDATES: AC-6: a session from a loopback address, or from an address of this
// router in the network instance that accepted it, is refused. So is one that Ze
// cannot judge.
// PREVENTS: heartbeats that never leave the router and read as proof.
func TestMonitoredSessionFromRouterRefused(t *testing.T) {
	own := func(instance string) ([]net.Addr, error) {
		address := "192.0.2.1/24"
		if instance == "mgmt" {
			address = "198.51.100.1/24"
		}
		ip, network, err := net.ParseCIDR(address)
		if err != nil {
			return nil, err
		}
		network.IP = ip
		return []net.Addr{network}, nil
	}
	unreadable := func(string) ([]net.Addr, error) { return nil, errors.New("no netlink") }
	cases := []struct {
		name     string
		peer     netip.Addr
		instance string
		list     func(string) ([]net.Addr, error)
		refused  string
	}{
		{"loopback", netip.MustParseAddr("127.0.0.1"), "", own, "comes from the router itself (127.0.0.1)"},
		{"mapped loopback", netip.MustParseAddr("::ffff:127.0.0.1"), "", own, "comes from the router itself"},
		{"IPv6 loopback", netip.MustParseAddr("::1"), "", own, "comes from the router itself"},
		{"own address", netip.MustParseAddr("192.0.2.1"), "", own, "comes from the router itself"},
		{"own address of another instance", netip.MustParseAddr("192.0.2.1"), "mgmt", own, ""},
		{"own address of this instance", netip.MustParseAddr("198.51.100.1"), "mgmt", own, "comes from the router itself"},
		{"another host", netip.MustParseAddr("192.0.2.2"), "", own, ""},
		{"no address", netip.Addr{}, "", own, "does not know the address"},
		{"unreadable addresses", netip.MustParseAddr("192.0.2.2"), "", unreadable, "no netlink"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session := admitTestSession(t, timingForTest(t, 1, 3), sshclient.OperatorHeartbeat{})
			session.peer, session.networkInstance, session.routerAddresses = tc.peer, tc.instance, tc.list
			_, err := session.Admit(time.Minute)
			if tc.refused == "" {
				require.NoError(t, err)
				return
			}
			requireRefusal(t, err, confirmedFix)
			assert.ErrorContains(t, err, tc.refused)
		})
	}
}

// VALIDATES: AC-5 and AC-8: a session with no announcement is refused with the
// clients that work, and the router's values are read again for each commit.
// PREVENTS: values that stay those of the login after a reload, and a commit that
// runs when the router cannot say its own values.
func TestMonitoredSessionAsksForEachCommit(t *testing.T) {
	session := admitTestSession(t, sshclient.HeartbeatTiming{}, sshclient.OperatorHeartbeat{})
	session.client = nil
	_, err := session.Admit(time.Minute)
	requireRefusal(t, err, "")
	require.ErrorContains(t, err, "ze cli")

	running := timingForTest(t, 1, 3)
	session = admitTestSession(t, running, sshclient.OperatorHeartbeat{})
	session.routerTiming = func() (sshclient.HeartbeatTiming, error) { return running, nil }
	before, err := session.Admit(time.Minute)
	require.NoError(t, err)
	running = timingForTest(t, 2, 10)
	after, err := session.Admit(time.Minute)
	require.NoError(t, err)
	assert.Equal(t, uint8(3), before.LossLimit)
	assert.Equal(t, uint8(10), after.LossLimit)
	assert.Equal(t, 2*time.Second, after.Interval)

	session.routerTiming = func() (sshclient.HeartbeatTiming, error) {
		return sshclient.HeartbeatTiming{}, errors.New("no value")
	}
	_, err = session.Admit(time.Minute)
	requireRefusal(t, err, confirmedFix)
}
