// Design: docs/architecture/plugin/rib-storage-design.md -- one validation gate for the whole process, whatever instances validate
// Related: rib_gate_events.go -- the announcement a gate-query asks for
// Related: rib_eligibility.go -- validationGateState, announcedGateCommand

package adj_rib_in

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

const (
	gateEnable  = "request bgp adj-rib-in enable-validation"
	gateDisable = "request bgp adj-rib-in disable-validation"
)

// gateRecorder holds what the readers of the gate were told, in order.
type gateRecorder struct {
	mu    sync.Mutex
	gates []bool
}

func (g *gateRecorder) announce(state ribevents.ValidationGateState) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.gates = append(g.gates, state.Enabled)
	return nil
}

// take answers the announcements since the last call.
func (g *gateRecorder) take() []bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	gates := g.gates
	g.gates = nil
	return gates
}

// newGateHost is a host with a default instance and red, which do not validate
// yet and announce to one recorder.
func newGateHost(t *testing.T) (*adjRIBHost, *gateRecorder) {
	t.Helper()
	host := newAdjRIBHost(nil)
	told := &gateRecorder{}
	for _, instance := range []string{"", "red"} {
		host.forInstance(instance).announceGate = told.announce
	}
	return host, told
}

func gateCommand(t *testing.T, host *adjRIBHost, instance, command string) {
	t.Helper()
	status, _, err := host.forInstance(instance).handleCommand(command, nil, "")
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
}

// VALIDATES: a reader is told that the gate is enabled while any instance
// validates, whatever instance the command ran in or answered a gate-query last.
// PREVENTS: a VRF that does not validate, or stopped to, telling every reader in
// the process that no route needs a verdict.
// Method: a recorder in place of the emission of both instances.
//
// MUTATION: in validationGateState, answer r.validationEnabled for a manager
// that has a host. For the end of validation: in announcedGateCommand, remove
// the call of tellOthersGateOff.
func TestValidationGateIsEnabledWhileAnyInstanceValidates(t *testing.T) {
	t.Parallel()

	t.Run("gate-query with red not enabled", func(t *testing.T) {
		t.Parallel()
		host, told := newGateHost(t)
		gateCommand(t, host, "", gateEnable)
		require.Equal(t, []bool{true}, told.take())
		require.NoError(t, host.handleJSONEvent(gateQueryEnvelope(t)))
		assert.Equal(t, []bool{true, true}, told.take(), "each instance announces for its own pinned readers")
	})

	for _, order := range [][2]string{{"", "red"}, {"red", ""}} {
		first, second := order[0], order[1]
		t.Run("first "+first+" then "+second, func(t *testing.T) {
			t.Parallel()
			host, told := newGateHost(t)
			require.NoError(t, host.handleJSONEvent(gateQueryEnvelope(t)))
			assert.Equal(t, []bool{false, false}, told.take(), "no instance validates")

			gateCommand(t, host, first, gateEnable)
			gateCommand(t, host, second, gateEnable)
			assert.Equal(t, []bool{true, true}, told.take())

			gateCommand(t, host, first, gateDisable)
			assert.Equal(t, []bool{true}, told.take(), "the other instance still validates")
			gateCommand(t, host, second, gateDisable)
			assert.Equal(t, []bool{false, false}, told.take(),
				"the end is told in every instance: the readers of the first one heard only that the gate stayed")
		})
	}
}

// VALIDATES: an announcement waits for the one of another instance that is under
// way, so the last announcement carries the last state.
// PREVENTS: two instances that change at once announcing out of order, which
// leaves the readers with a state that is no longer true.
// Method: red announces enabled and is held in the emission. The default
// instance, the last one that validates, is then disabled.
//
// MUTATION: remove the gateMu lock of announcedGateCommand.
func TestValidationGateAnnouncementsKeepOneOrder(t *testing.T) {
	t.Parallel()
	host, told := newGateHost(t)
	gateCommand(t, host, "", gateEnable)
	gateCommand(t, host, "red", gateEnable)
	told.take()

	held, release := make(chan bool, 1), make(chan struct{})
	host.forInstance("red").announceGate = func(state ribevents.ValidationGateState) error {
		held <- state.Enabled
		<-release
		return told.announce(state)
	}
	results := make(chan error, 2)
	run := func(instance string) {
		_, _, err := host.forInstance(instance).handleCommand(gateDisable, nil, "")
		results <- err
	}
	go run("red")
	require.True(t, <-held, "the default instance still validates")
	go run("")
	require.Eventually(t, func() bool { return !host.validationEnabledAnywhere() }, 10*time.Second, time.Millisecond)
	// Without the order, the default instance announces now, before red ends.
	assert.Never(t, func() bool {
		told.mu.Lock()
		defer told.mu.Unlock()
		return len(told.gates) != 0
	}, 100*time.Millisecond, 5*time.Millisecond)
	close(release)
	require.NoError(t, <-results)
	require.NoError(t, <-results)
	assert.Equal(t, []bool{true, false, false}, told.take(), "the end is told in both instances")
}
