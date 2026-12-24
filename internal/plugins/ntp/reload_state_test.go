// VALIDATES: what a start and a reload do with the saved time, with the servers
// DHCP named and with the pace of each server. Method: the worker is run inline
// with a fixed clock, and the plugin is driven through its real connection, from
// the first declaration to a config-apply, with a clock the test moves.
// PREVENTS: a reload that moves the clock to a saved time, a wrong time saved for
// the next start, a reload that forgets the servers of the lease, and one that
// asks a server too soon.

package ntp

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beevik/ntp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// leaseBus keeps the handler of each live subscription under its event name, so
// a test delivers an event only to who asked for that event.
type leaseBus struct {
	mu       sync.Mutex
	next     int
	handlers map[string]map[int]func(any)
	held     func() // what a DHCP client does when it is asked for its leases
}

func newLeaseBus() *leaseBus {
	return &leaseBus{handlers: map[string]map[int]func(any){}}
}

// Emit answers a request for the held leases as a DHCP client does: inside the call.
func (b *leaseBus) Emit(namespace, event string, _ any) (int, error) {
	if namespace != ifaceevents.Namespace || event != ifaceevents.EventDHCPReplayRequest {
		return 0, nil
	}
	b.mu.Lock()
	answer := b.held
	b.mu.Unlock()
	if answer != nil {
		answer()
	}
	return 1, nil
}

func (b *leaseBus) Subscribe(namespace, event string, handler func(any)) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := namespace + ":" + event
	if b.handlers[key] == nil {
		b.handlers[key] = map[int]func(any){}
	}
	b.next++
	id := b.next
	b.handlers[key][id] = handler
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.handlers[key], id)
	}
}

// deliver sends one lease event that names servers and returns how many
// handlers received it.
func (b *leaseBus) deliver(t *testing.T, event string, servers ...string) int {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"name": "eth0", "unit": "0", "address": "192.0.2.10", "prefix-length": 24,
		"lease-time": 3600, "ntp-servers": servers,
	})
	require.NoError(t, err)

	b.mu.Lock()
	var live []func(any)
	for _, handler := range b.handlers[ifaceevents.Namespace+":"+event] {
		live = append(live, handler)
	}
	b.mu.Unlock()
	for _, handler := range live {
		handler(string(data))
	}
	return len(live)
}

// firstStart makes the next worker the first NTP worker of the process.
func firstStart(t *testing.T) {
	t.Helper()
	previous := clientStarted.Swap(false)
	t.Cleanup(func() { clientStarted.Store(previous) })
}

// VALIDATES: at a start the saved time sets the clock only when it is later than
// the clock, and at a reload it never does.
// PREVENTS: a reload moving a clock the operator corrected back to a wrong saved
// time.
func TestSavedTimeMovesTheClockOnlyForward(t *testing.T) {
	now := testNow
	for _, tc := range []struct {
		name  string
		saved time.Time
		want  []time.Time
	}{
		{"earlier", now.Add(-50 * time.Minute), nil},
		{"equal", now, nil},
		{"later", now.Add(50 * time.Minute), []time.Time{now.Add(50 * time.Minute)}},
	} {
		for _, reload := range []bool{false, true} {
			name, want := tc.name+" at a start", tc.want
			if reload {
				name, want = tc.name+" at a reload", nil
			}
			t.Run(name, func(t *testing.T) {
				firstStart(t)
				w, _ := newRoundWorker(t, ntpConfig{})
				w.session.restoreDue = true
				if reload {
					require.True(t, w.session.takeRestore(), "the first worker restores")
					old := w
					w = newSyncWorker(old.cfg, nil)
					w.session = old.session
				}
				store := newTimeStore(t)
				require.NoError(t, saveTime(context.Background(), store, tc.saved))
				w.state = store
				var set []time.Time
				setClockFn = func(to time.Time) error { set = append(set, to.UTC()); return nil }

				// No server is configured, so only the restore can set the clock. The
				// first wait ends the worker.
				w.clock = waitClock{now: now, delay: func(time.Duration) time.Duration {
					close(w.stop)
					return time.Hour
				}}
				w.run()
				assert.Equal(t, want, set)
			})
		}
	}
}

// manualClock is a clock the test moves. A wait of a second or more is announced
// on waits and ends when the test calls fire. The jitter before a round ends at
// once and takes no time.
type manualClock struct {
	clock.RealClock

	waits chan time.Duration

	mu      sync.Mutex
	now     time.Time
	pending *manualTimer
}

type manualTimer struct {
	wait  time.Duration
	fired chan time.Time
}

func (*manualTimer) Stop() bool               { return true }
func (*manualTimer) Reset(time.Duration) bool { return false }
func (m *manualTimer) C() <-chan time.Time    { return m.fired }

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) NewTimer(d time.Duration) clock.Timer {
	if d < time.Second {
		return c.RealClock.NewTimer(0)
	}
	timer := &manualTimer{wait: d, fired: make(chan time.Time, 1)}
	c.mu.Lock()
	c.pending = timer
	c.mu.Unlock()
	c.waits <- d
	return timer
}

// advance lets time pass that ends no wait.
func (c *manualClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// fire lets the newest announced wait pass.
func (c *manualClock) fire() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(c.pending.wait)
	c.pending.fired <- c.now
}

// ntpEngine is the daemon side of one NTP plugin connection.
type ntpEngine struct {
	mux    *rpc.MuxConn
	exited chan int
	puts   atomic.Int32              // how often the plugin saved the time
	saved  atomic.Pointer[time.Time] // the last time it saved; nil before the first
}

// recordPut keeps what a state-put wrote. A value that is not a time is left for
// the test to miss in saved.
func (e *ntpEngine) recordPut(params json.RawMessage) {
	e.puts.Add(1)
	var put rpc.StateInput
	if err := json.Unmarshal(params, &put); err != nil {
		return
	}
	var saved time.Time
	if err := saved.UnmarshalText(put.Data); err != nil {
		return
	}
	e.saved.Store(&saved)
}

// startNTPEngine runs the plugin on a pipe and takes it through its five startup
// stages with config. saved is the time the state store answers.
func startNTPEngine(ctx context.Context, t *testing.T, config string, saved time.Time) *ntpEngine {
	t.Helper()
	pluginSide, engineSide := net.Pipe()
	e := &ntpEngine{mux: rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide)), exited: make(chan int, 1)}
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		e.exited <- runNTPPlugin(pluginSide)
	}()
	served := make(chan struct{})
	serving := false
	t.Cleanup(func() {
		_ = e.mux.Close()
		_ = pluginSide.Close()
		if serving {
			<-served
		}
		// The caller replaced package variables before it started the plugin, and
		// their cleanup runs after this one. The plugin must be gone by then.
		select {
		case <-returned:
		case <-time.After(10 * time.Second):
			t.Error("the plugin did not return after its connection closed")
		}
	})

	stage := func(want string, answer func(id uint64) error) {
		select {
		case req := <-e.mux.Requests():
			require.NotNil(t, req)
			require.Equal(t, want, req.Method)
			require.NoError(t, answer(req.ID))
		case <-ctx.Done():
			t.Fatalf("the plugin did not send %s", want)
		}
	}
	ok := func(id uint64) error { return e.mux.SendOK(ctx, id) }
	stage(rpc.MethodDeclareRegistration, func(id uint64) error {
		return e.mux.SendResult(ctx, id, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion})
	})
	e.call(ctx, t, "configure", rpc.ConfigureInput{Sections: []rpc.ConfigSection{{Root: configRootEnvironment, Data: config}}})
	stage("ze-plugin-engine:declare-capabilities", ok)
	e.call(ctx, t, "share-registry", rpc.ShareRegistryInput{})
	stage("ze-plugin-engine:ready", ok)

	savedText, err := saved.MarshalText()
	require.NoError(t, err)
	serving = true
	go func() {
		defer close(served)
		for req := range e.mux.Requests() {
			var sendErr error
			switch req.Method {
			case rpc.MethodStateGet:
				sendErr = e.mux.SendResult(ctx, req.ID, &rpc.StateOutput{Status: rpc.StateOK, Data: savedText})
			case rpc.MethodStatePut:
				e.recordPut(req.Params)
				sendErr = e.mux.SendResult(ctx, req.ID, &rpc.StateOutput{Status: rpc.StateOK})
			default:
				sendErr = e.mux.SendOK(ctx, req.ID)
			}
			if sendErr != nil {
				return // the connection closed
			}
		}
	}()
	return e
}

// call sends one callback and fails the test when the plugin refuses it.
func (e *ntpEngine) call(ctx context.Context, t *testing.T, name string, params any) {
	t.Helper()
	raw, err := e.mux.CallRPC(ctx, "ze-plugin-callback:"+name, params)
	require.NoError(t, err, name)
	if len(raw) == 0 {
		return
	}
	var answer struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &answer), name)
	require.NotEqual(t, "error", answer.Status, "%s: %s", name, answer.Error)
}

// ntpLab is a running plugin with its bus, its clock and its servers.
type ntpLab struct {
	ctx    context.Context
	bus    *leaseBus
	clock  *manualClock
	engine *ntpEngine
	asked  chan string
	steps  atomic.Int32

	mu    sync.Mutex
	reply *ntp.Response // what every server answers
	held  func()        // what the next query runs before it answers; nil is nothing
}

const (
	labEnabled  = `{"environment":{"ntp":{"enabled":"true","interval":"3600"}}}`
	labLonger   = `{"environment":{"ntp":{"enabled":"true","interval":"7200"}}}`
	labDisabled = `{"environment":{"ntp":{"enabled":"false"}}}`
	labServer   = `{"environment":{"ntp":{"enabled":"true","interval":"3600","server":{"a":{"address":"192.0.2.1","source-address":"auto"}}}}}`
)

// newNTPLab replaces the seams of the package. It starts no plugin.
func newNTPLab(t *testing.T) *ntpLab {
	t.Helper()
	restoreNTPSeams(t)
	origSlew, origRTC, origClock := slewClockFn, setRTCFn, clientClock
	previousBus, previousState := getEventBus(), loadState()
	previousEnded := lastEnded.Swap(nil) // no other test's plugin ended before this one
	t.Cleanup(func() {
		lastEnded.Store(previousEnded)
		slewClockFn, setRTCFn, clientClock = origSlew, origRTC, origClock
		setEventBus(previousBus)
		storeState(previousState)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	l := &ntpLab{
		ctx:   ctx,
		bus:   newLeaseBus(),
		clock: &manualClock{now: testNow, waits: make(chan time.Duration, 64)},
		asked: make(chan string, 64),
		reply: validNTPResponse(5 * time.Millisecond),
	}
	ntpQueryFn = func(addr string) (*ntp.Response, error) {
		l.asked <- addr
		if held := l.takeHeld(); held != nil {
			held()
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.reply, nil
	}
	setClockFn = func(time.Time) error { l.steps.Add(1); return nil }
	slewClockFn = func(time.Duration) error { return nil }
	setRTCFn = func(time.Time) error { return nil }
	clientClock = l.clock
	setEventBus(l.bus)
	return l
}

func (l *ntpLab) answer(reply *ntp.Response) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reply = reply
}

// hold makes the next query run before before it answers.
func (l *ntpLab) hold(before func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held = before
}

func (l *ntpLab) takeHeld() func() {
	l.mu.Lock()
	defer l.mu.Unlock()
	held := l.held
	l.held = nil
	return held
}

// expect reads the servers asked since the last call, and then the wait that
// follows them.
func (l *ntpLab) expect(t *testing.T, when string, wait time.Duration, asked ...string) {
	t.Helper()
	select {
	case got := <-l.clock.waits:
		require.Equal(t, wait, got, "the wait %s", when)
	case <-l.ctx.Done():
		t.Fatalf("the plugin did not wait %s", when)
	}
	var got []string
	for len(l.asked) > 0 {
		got = append(got, <-l.asked)
	}
	require.Equal(t, asked, got, "the servers asked %s", when)
}

func (l *ntpLab) renew(t *testing.T, server string) {
	t.Helper()
	require.Equal(t, 1, l.bus.deliver(t, ifaceevents.EventDHCPRenewed, server), "one subscription to renewals")
}

func (l *ntpLab) reload(t *testing.T, config string) {
	t.Helper()
	sections := []rpc.ConfigSection{{Root: configRootEnvironment, Data: config}}
	l.engine.call(l.ctx, t, "config-verify", rpc.ConfigVerifyInput{Sections: sections})
	l.engine.call(l.ctx, t, "config-apply", rpc.ConfigApplyInput{})
}

func (l *ntpLab) bye(t *testing.T) {
	t.Helper()
	l.engine.call(l.ctx, t, "bye", rpc.ByeInput{Reason: "test complete"})
	select {
	case code := <-l.engine.exited:
		require.Equal(t, 0, code)
	case <-l.ctx.Done():
		t.Fatal("the plugin did not end after its bye")
	}
	assert.Equal(t, 0, l.bus.deliver(t, ifaceevents.EventDHCPRenewed, "192.0.2.99"), "a subscription outlived the plugin")
}

// VALIDATES: a reload of the running plugin keeps the server a renewal named and
// asks it once, 16 seconds after the last query. A renewal that names another
// server is acted on at once, and the final save still happens when the last
// worker has not synchronized itself.
// PREVENTS: a router with no configured server having none after each reload
// until its next renewal, and each reload sending one more query at once.
func TestReloadKeepsTheServersOfTheLease(t *testing.T) {
	l := newNTPLab(t)
	l.engine = startNTPEngine(l.ctx, t, labEnabled, testNow.Add(-time.Hour))
	l.expect(t, "with no server", 2*time.Second)

	l.renew(t, "192.0.2.1")
	l.expect(t, "after the renewal", time.Hour, "192.0.2.1")

	l.reload(t, labLonger)
	l.expect(t, "after the reload", 16*time.Second)
	assert.Equal(t, testNow, loadState().LastSync.UTC(), "the reload hid the last synchronization")
	l.clock.fire()
	l.expect(t, "16 seconds after the reload", 2*time.Hour, "192.0.2.1")

	l.renew(t, "192.0.2.2")
	l.expect(t, "after a renewal that names another server", 2*time.Hour, "192.0.2.2")
	assert.Equal(t, 1, l.bus.deliver(t, ifaceevents.EventDHCPAcquired, "192.0.2.2"))

	l.reload(t, labEnabled)
	l.expect(t, "after the second reload", 16*time.Second)
	l.bye(t)
	assert.Zero(t, l.steps.Load(), "the saved time moved a correct clock")
	assert.Equal(t, int32(4), l.engine.puts.Load(), "one save for each of three synchronizations and one at the stop")
}

// VALIDATES: RFC 5905 Section 7.4: the longer interval of a server that said RATE
// lasts through a reload, and through a lease that drops the server and names it
// again.
// PREVENTS: a reload or a renewal making Ze ask that server at once.
func TestRateOutlivesAReloadAndAListChange(t *testing.T) {
	l := newNTPLab(t)
	l.answer(kissReply())
	l.engine = startNTPEngine(l.ctx, t, labEnabled, testNow.Add(-time.Hour))
	l.expect(t, "with no server", 2*time.Second)
	l.renew(t, "192.0.2.1")
	l.expect(t, "after the first RATE", 16*time.Second, "192.0.2.1")
	l.clock.fire()
	l.expect(t, "after the second RATE", 32*time.Second, "192.0.2.1")

	l.reload(t, labLonger)
	l.expect(t, "after the reload", 32*time.Second)
	servers := loadState().Servers
	require.Len(t, servers, 1)
	assert.Equal(t, ntp.ErrKissOfDeath.Error(), servers[0].LastError, "the status must say why the server is not asked")
	l.clock.fire()
	l.expect(t, "after the third RATE", 64*time.Second, "192.0.2.1")

	l.answer(validNTPResponse(5 * time.Millisecond))
	l.renew(t, "192.0.2.2")
	l.expect(t, "with another server", 2*time.Hour, "192.0.2.2")
	l.renew(t, "192.0.2.1")
	l.expect(t, "with the first server again", 64*time.Second)
	l.clock.fire()
	l.expect(t, "after a usable reply", 2*time.Hour, "192.0.2.1")
	l.bye(t)
}

// VALIDATES: the longer interval of a server that said RATE lasts when the ntp block
// is removed and added again in one daemon.
// PREVENTS: the new plugin asking that server at once and forgetting its RATE.
func TestRateOutlivesTheRemovalOfTheBlock(t *testing.T) {
	l := newNTPLab(t)
	l.answer(kissReply())
	l.engine = startNTPEngine(l.ctx, t, labServer, testNow.Add(-time.Hour))
	l.expect(t, "after the first RATE", 16*time.Second, "192.0.2.1")
	l.clock.fire()
	l.expect(t, "after the second RATE", 32*time.Second, "192.0.2.1")
	l.bye(t)

	l.engine = startNTPEngine(l.ctx, t, labServer, testNow.Add(-time.Hour))
	l.expect(t, "when the block is back", 32*time.Second)
	l.clock.fire()
	l.expect(t, "after the third RATE", 64*time.Second, "192.0.2.1")
	l.bye(t)
}

// VALIDATES: a plugin that Ze refuses at Stage 1 leaves what the plugin before it
// left, so the next one still leaves a RATE server alone. A configuration that is
// delivered twice does not make the plugin forget it either.
// PREVENTS: a refused start storing its empty session over the pace and the trusted
// time of the plugin that ended.
func TestARefusedStartKeepsWhatTheLastPluginLeft(t *testing.T) {
	l := newNTPLab(t)
	l.answer(kissReply())
	l.engine = startNTPEngine(l.ctx, t, labServer, testNow.Add(-time.Hour))
	l.expect(t, "after the first RATE", 16*time.Second, "192.0.2.1")
	l.clock.fire()
	l.expect(t, "after the second RATE", 32*time.Second, "192.0.2.1")
	l.bye(t)
	left := lastEnded.Load()
	require.NotNil(t, left, "the plugin that ended left nothing")

	for _, internal := range []bool{true, false} {
		require.Equal(t, 1, driveNTPStage1Abort(t, internal))
		require.Same(t, left, lastEnded.Load(), "a refused start replaced it (internal %t)", internal)
	}

	l.engine = startNTPEngine(l.ctx, t, labServer, testNow.Add(-time.Hour))
	l.expect(t, "when the block is back", 32*time.Second)
	sections := []rpc.ConfigSection{{Root: configRootEnvironment, Data: labServer}}
	l.engine.call(l.ctx, t, "configure", rpc.ConfigureInput{Sections: sections})
	l.expect(t, "after a second delivery of the configuration", 32*time.Second)
	l.bye(t)
}

// VALIDATES: a plugin that found no server saves, when it stops, the time it read
// at its start plus the time it has run, whether that time set the clock or not.
// PREVENTS: a router with no hardware clock that runs long with its uplink down
// starting again at the time of its start before.
func TestAStopSavesTheRestoredTimeCarriedForward(t *testing.T) {
	const ran = 5 * time.Hour
	for _, tc := range []struct {
		name  string
		saved time.Time
		steps int32
	}{
		{"the clock was behind it", testNow.Add(50 * time.Minute), 1},
		{"the clock was not behind it", testNow.Add(-50 * time.Minute), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			firstStart(t)
			l := newNTPLab(t)
			l.engine = startNTPEngine(l.ctx, t, labEnabled, tc.saved)
			l.expect(t, "at the start", 2*time.Second)
			require.Equal(t, tc.steps, l.steps.Load())
			l.clock.advance(ran)
			l.bye(t)
			saved := l.engine.saved.Load()
			require.NotNil(t, saved, "the stop saved nothing")
			assert.Equal(t, tc.saved.Add(ran), saved.UTC())
		})
	}
}

// VALIDATES: a lease that arrives while NTP is disabled gives its servers to the
// client a later commit enables, at the first start and after a disable.
// PREVENTS: a client that is enabled again having no server until the renewal.
func TestDisabledClientStillLearnsServers(t *testing.T) {
	l := newNTPLab(t)
	l.engine = startNTPEngine(l.ctx, t, labDisabled, testNow.Add(-time.Hour))
	l.renew(t, "192.0.2.1")
	l.reload(t, labEnabled)
	l.expect(t, "after NTP is enabled", time.Hour, "192.0.2.1")

	l.reload(t, labDisabled)
	l.renew(t, "192.0.2.2")
	l.reload(t, labEnabled)
	l.expect(t, "after NTP is enabled again", time.Hour, "192.0.2.2")
	l.bye(t)
}

// VALIDATES: the first start of the process restores a later saved time. A
// reload, and a plugin that is removed and added again, do not. The plugin that is
// added again still saves the restored time when it stops.
// PREVENTS: a saved time coming back after the operator corrected the clock.
func TestOnlyTheFirstStartRestoresTheClock(t *testing.T) {
	firstStart(t)
	l := newNTPLab(t)
	later := testNow.Add(50 * time.Minute)
	l.engine = startNTPEngine(l.ctx, t, labEnabled, later)
	l.expect(t, "at the start", 2*time.Second)
	assert.Equal(t, int32(1), l.steps.Load(), "the first start restores")

	l.reload(t, labLonger)
	l.expect(t, "after the reload", 2*time.Second)
	assert.Equal(t, int32(1), l.steps.Load(), "the reload restored the clock")
	l.bye(t)

	l.engine = startNTPEngine(l.ctx, t, labEnabled, later)
	l.expect(t, "at the second start", 2*time.Second)
	assert.Equal(t, int32(1), l.steps.Load(), "the second plugin of the process restored the clock")
	l.bye(t)
	saved := l.engine.saved.Load()
	require.NotNil(t, saved, "the second plugin saved nothing")
	assert.Equal(t, later, saved.UTC())
}

// VALIDATES: the plugin answers the stop drain while its worker waits for a server,
// after it saved the time, and joins that worker before it ends.
// PREVENTS: a silent server holding a stop past DrainBudget, which the daemon
// reports as an incomplete drain although the time was saved.
func TestDrainAnswersWhileTheWorkerIsInAQuery(t *testing.T) {
	l := newNTPLab(t)
	l.engine = startNTPEngine(l.ctx, t, labServer, testNow.Add(-time.Hour))
	l.expect(t, "after the synchronization", time.Hour, "192.0.2.1")

	inQuery, release := make(chan struct{}), make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	t.Cleanup(releaseOnce)
	l.hold(func() {
		close(inQuery)
		<-release
	})
	l.clock.fire()
	<-inQuery

	l.engine.call(l.ctx, t, "drain", rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: time.Now().Add(5 * time.Second)})
	assert.Equal(t, int32(2), l.engine.puts.Load(), "one save for the synchronization and one for the drain")
	releaseOnce()
	l.bye(t)
	assert.Equal(t, int32(2), l.engine.puts.Load(), "the bye after a drain saves nothing more")
}

// VALIDATES: a plugin with no event bus, as in a process of its own, says that it
// cannot learn servers from DHCP when no server is configured.
// PREVENTS: a router that takes its servers from DHCP never setting its clock, with
// nothing that says why.
func TestNoBusAndNoServerIsWarned(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		asked        []string
		wait         time.Duration
		warned       bool
	}{
		{"no server", labEnabled, nil, 2 * time.Second, true},
		{"a configured server", labServer, []string{"192.0.2.1"}, time.Hour, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newNTPLab(t)
			setEventBus(nil)
			var logged bytes.Buffer
			previous := loggerPtr.Swap(slog.New(slog.NewTextHandler(&logged, nil)))
			t.Cleanup(func() { loggerPtr.Store(previous) })
			l.engine = startNTPEngine(l.ctx, t, tc.config, testNow.Add(-time.Hour))
			l.expect(t, "at the start", tc.wait, tc.asked...)
			l.bye(t)
			assert.Equal(t, tc.warned, strings.Contains(logged.String(), "cannot learn servers from DHCP"))
		})
	}
}
