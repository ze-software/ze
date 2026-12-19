//go:build ze_bgp

// Design: docs/architecture/doctor-and-health-checks.md -- per-process BGP event write failures.
package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/report"
)

// Drive the actual subscribed delivery loop. Two failed sends to the same
// process should leave one recent incident that names the failed recipient.
func TestOnMessageReceivedWriteFailureReportsUndelivered(t *testing.T) {
	log := captureWarnJSONLog(t)
	srv := newTestServer(t)
	proc, conn := newTestProcWithConn(t, "broken-recipient")
	srv.Subscriptions().Add(proc, &pluginserver.Subscription{
		Namespace: events.LookupNamespaceID("bgp"),
		EventType: events.LookupEventTypeID(bgpevents.EventKeepalive),
		Direction: events.DirBoth,
	})
	peer := testPeerInfo()
	attachForDelivery(t, srv, peer, proc.Name())
	require.NoError(t, conn.Close())

	encoder := format.NewJSONEncoder("test")
	for range 2 {
		require.Zero(t, onMessageReceived(srv, encoder, peer, keepaliveMsg()))
	}
	issues := report.Errors(0)
	require.Len(t, issues, 1)
	require.Equal(t, CodeDoctorBGPPluginEventsUndelivered, issues[0].Code)
	require.Contains(t, issues[0].Message, proc.Name())
	require.Equal(t, "ze show system subsystem list", issues[0].Fix)
	require.Contains(t, log.String(), CodeDoctorBGPPluginEventsUndelivered)
}
