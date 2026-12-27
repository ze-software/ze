// Design: docs/architecture/api/commands.md -- Monitor Commands per network instance
// Related: monitor.go -- StreamMonitorInInstance

package monitor

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
)

// TestStreamMonitorIsolatesNetworkInstance proves `monitor network instance red bgp`
// streams only events from instance `red`, never from the default instance or
// another named instance, and that bare `monitor bgp` streams only default
// instance events.
//
// VALIDATES: AC-2, AC-39.
// PREVENTS: VRF BGP events leaking across default and named-instance monitor streams.
func TestStreamMonitorIsolatesNetworkInstance(t *testing.T) {
	assert.True(t, command.AnswersInInstance(cmdMonitorBGP), "monitor bgp must declare Instance: true")
	assert.True(t, command.AnswersInInstance(cmdMonitorEvent), "monitor event must declare Instance: true")

	mm := pluginserver.NewMonitorManager()
	ctx, cancel := context.WithCancel(t.Context())

	var redBuf, defBuf syncBuffer
	doneRed := make(chan error, 1)
	doneDef := make(chan error, 1)
	go func() {
		doneRed <- StreamMonitorInInstance(ctx, mm, &redBuf, "red", nil)
	}()
	go func() {
		doneDef <- StreamMonitorInInstance(ctx, mm, &defBuf, "", nil)
	}()

	require.Eventually(t, func() bool {
		return mm.Count() == 2
	}, 2*time.Second, 10*time.Millisecond)

	redEvent := `{"type":"bgp","network-instance":"red","peer":"192.0.2.1"}`
	blueEvent := `{"type":"bgp","network-instance":"blue","peer":"192.0.2.1"}`
	defEvent := `{"type":"bgp","peer":"192.0.2.1"}`

	mm.DeliverInInstance(bgpevents.Namespace, bgpevents.EventUpdate, events.DirectionReceived, "red", "192.0.2.1", "red-peer", redEvent)
	mm.DeliverInInstance(bgpevents.Namespace, bgpevents.EventUpdate, events.DirectionReceived, "blue", "192.0.2.1", "blue-peer", blueEvent)
	mm.DeliverInInstance(bgpevents.Namespace, bgpevents.EventUpdate, events.DirectionReceived, "", "192.0.2.1", "def-peer", defEvent)

	require.Eventually(t, func() bool {
		return strings.Contains(redBuf.String(), redEvent) && strings.Contains(defBuf.String(), defEvent)
	}, 2*time.Second, 10*time.Millisecond)

	require.Never(t, func() bool {
		return strings.Contains(redBuf.String(), defEvent) ||
			strings.Contains(redBuf.String(), blueEvent) ||
			strings.Contains(defBuf.String(), redEvent) ||
			strings.Contains(defBuf.String(), blueEvent)
	}, 50*time.Millisecond, 10*time.Millisecond)

	cancel()
	require.NoError(t, <-doneRed)
	require.NoError(t, <-doneDef)

	assert.Contains(t, redBuf.String(), "monitoring: all events, all peers, instance=red")
	assert.Contains(t, redBuf.String(), redEvent)
	assert.NotContains(t, redBuf.String(), defEvent)
	assert.NotContains(t, redBuf.String(), blueEvent)

	assert.Contains(t, defBuf.String(), "monitoring: all events, all peers\n")
	assert.Contains(t, defBuf.String(), defEvent)
	assert.NotContains(t, defBuf.String(), redEvent)
	assert.NotContains(t, defBuf.String(), blueEvent)
}
