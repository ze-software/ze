// Design: docs/research/l2tpv2-ze-integration.md -- l2tp-shaper event handlers
// Related: shaper.go -- applyOwnedRates, which these tests drive
// Related: doctor_test.go -- doctorBackend and the session helpers

package l2tpshaper

import (
	"context"
	"encoding/json"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	ownedOtherSubscriber = "l2tp-1-200"
	ownedOtherInterface  = "ppp1"
	ownedWait            = 5 * time.Second
	ownedEngineBackend   = "test-shaper-engine"
)

// loadNewBackend replaces the loaded backend by one that holds no limit, as the
// traffic engine does when it closes one backend and loads another.
func loadNewBackend(t *testing.T) *doctorBackend {
	t.Helper()
	backend := &doctorBackend{mockBackend: &mockBackend{applied: map[string]traffic.InterfaceQoS{}}}
	doctorBackendCurrent.Store(backend)
	if err := traffic.LoadBackend("test-shaper-doctor"); err != nil {
		t.Fatal(err)
	}
	return backend
}

func otherSessionUp(owner *shaperPlugin) {
	owner.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{
		SubscriberID: ownedOtherSubscriber, TunnelID: 1, SessionID: 200, Interface: ownedOtherInterface,
	}))
}

func mustLimit(t *testing.T, backend *mockBackend, iface string, download, upload uint64) {
	t.Helper()
	qos, found := backend.getApplied(iface)
	if !found {
		t.Fatalf("the backend holds no limit on %s", iface)
	}
	if qos.Qdisc.RateBps != download || qos.Ingress.RateBps != upload {
		t.Fatalf("%s is limited to %d/%d, want %d/%d", iface, qos.Qdisc.RateBps, qos.Ingress.RateBps, download, upload)
	}
}

// mustWarn checks whether doctorTestSubscriber has the warning of a session with no limit.
func mustWarn(t *testing.T, want bool) {
	t.Helper()
	if _, found := shaperWarning(codeShaperNotApplied, doctorTestSubscriber); found != want {
		t.Fatalf("%s warning for %s = %v, want %v", codeShaperNotApplied, doctorTestSubscriber, found, want)
	}
}

// VALIDATES: each live session gets its current rate in both directions on a backend
// loaded in place of the one that held it.
// PREVENTS: connected subscribers with no limit after a restart of traffic control.
func TestShaperAppliesLimitsAgainOnALoadedBackend(t *testing.T) {
	owner, _ := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	otherSessionUp(owner)
	doctorRateChange(owner)
	backend := loadNewBackend(t)

	owner.applyOwnedRates()

	mustLimit(t, backend.mockBackend, doctorTestInterface, 40_000_000, 8_000_000)
	mustLimit(t, backend.mockBackend, ownedOtherInterface, 10_000_000, 5_000_000)
}

// VALIDATES: a session that ended gets no limit again, and with no session the
// shaper programs nothing.
// PREVENTS: a departed subscriber's limit on a pppN that the next session reuses.
func TestShaperAppliesNoLimitOfAnEndedSession(t *testing.T) {
	owner, _ := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	doctorSessionDown(owner, doctorTestSubscriber)
	backend := loadNewBackend(t)

	owner.applyOwnedRates()
	// The session ended after the walk read its ID.
	owner.applyOwnedRate(doctorTestSubscriber)

	if _, found := backend.getApplied(doctorTestInterface); found {
		t.Fatalf("%s is limited again after its session ended", doctorTestInterface)
	}
}

// VALIDATES: a limit the loaded backend refuses raises the not-applied warning of its
// subscriber and leaves `show l2tp shaper`. The next backend that accepts it clears
// the warning.
// PREVENTS: a session with no limit that nothing reports.
func TestShaperReportsALimitTheLoadedBackendRefuses(t *testing.T) {
	owner, _ := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	loadNewBackend(t).failApply.Store(true)

	owner.applyOwnedRates()

	mustWarn(t, true)
	if rows, raw := showShaperRows(t, owner); len(rows) != 0 {
		t.Fatalf("show l2tp shaper lists a session with no limit: %s", raw)
	}

	backend := loadNewBackend(t)
	owner.applyOwnedRates()

	mustWarn(t, false)
	mustLimit(t, backend.mockBackend, doctorTestInterface, 10_000_000, 5_000_000)
	if rows, raw := showShaperRows(t, owner); len(rows) != 1 {
		t.Fatalf("show l2tp shaper = %s, want the session", raw)
	}
}

// VALIDATES: a session that came up while no backend was loaded gets its limit when
// one is.
// PREVENTS: a subscriber that stays without a limit until it reconnects.
func TestShaperLimitsASessionThatCameUpWithNoBackend(t *testing.T) {
	owner, _ := newDoctorOwner(t)
	if err := traffic.CloseBackend(); err != nil {
		t.Fatal(err)
	}
	doctorSessionUp(owner, doctorTestSubscriber)
	mustWarn(t, true)
	backend := loadNewBackend(t)

	owner.applyOwnedRates()

	mustLimit(t, backend.mockBackend, doctorTestInterface, 10_000_000, 5_000_000)
	mustWarn(t, false)
}

// VALIDATES: after a loaded backend refused a limit, a change to that same rate
// programs it.
// PREVENTS: a rate change that is accepted and does nothing, because the shaper still
// counts a limit that is gone.
func TestShaperSameRateChangeAppliesARefusedLimit(t *testing.T) {
	owner, _ := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	doctorRateChange(owner)
	backend := loadNewBackend(t)
	backend.failApply.Store(true)
	owner.applyOwnedRates()
	backend.failApply.Store(false)

	doctorRateChange(owner)

	mustLimit(t, backend.mockBackend, doctorTestInterface, 40_000_000, 8_000_000)
	mustWarn(t, false)
}

// VALIDATES: a RADIUS rate transaction works for a session that has no limit in the
// backend: its apply programs the rate, and its rollback the limit the session is owed.
// PREVENTS: a CoA-NAK for the rate change that would repair the session.
func TestShaperRateTransactionLimitsAnOwedSession(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	backend.failApply.Store(true)
	doctorSessionUp(owner, doctorTestSubscriber)
	backend.failApply.Store(false)

	token, err := shaperRateCommand(t, owner, rateRequest{Operation: "prepare", SubscriberID: doctorTestSubscriber,
		Interface: doctorTestInterface, DownloadRate: 48_000_000})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "apply", Token: token}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	mustLimit(t, backend.mockBackend, doctorTestInterface, 48_000_000, 5_000_000)
	mustWarn(t, false)

	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "rollback", Token: token}); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	mustLimit(t, backend.mockBackend, doctorTestInterface, 10_000_000, 5_000_000)
}

// VALIDATES: a rate transaction that the backend refuses for a session with no limit
// ends, and the session is still owed its earlier rate.
// PREVENTS: one such session that refuses the rate change of every other subscriber.
func TestShaperRefusedTransactionOfAnOwedSessionFreesTheSlot(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	otherSessionUp(owner)
	backend.failApply.Store(true)
	doctorSessionUp(owner, doctorTestSubscriber)

	token, err := shaperRateCommand(t, owner, rateRequest{Operation: "prepare", SubscriberID: doctorTestSubscriber,
		Interface: doctorTestInterface, DownloadRate: 48_000_000})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "apply", Token: token}); err == nil {
		t.Fatal("apply succeeded on a backend that refuses it")
	}
	mustWarn(t, true)
	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "prepare", SubscriberID: ownedOtherSubscriber,
		Interface: ownedOtherInterface, DownloadRate: 48_000_000}); err != nil {
		t.Fatalf("prepare for another subscriber: %v", err)
	}

	backend.failApply.Store(false)
	owner.applyOwnedRates()
	mustLimit(t, backend.mockBackend, doctorTestInterface, 10_000_000, 5_000_000)
}

// gatedBackend holds its first Apply until release is closed. RestoreOriginal
// removes the limit of the interface, as the kernel backend does.
type gatedBackend struct {
	*mockBackend
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (b *gatedBackend) Apply(ctx context.Context, desired map[string]traffic.InterfaceQoS) error {
	b.once.Do(func() {
		close(b.entered)
		<-b.release
	})
	return b.mockBackend.Apply(ctx, desired)
}

func (b *gatedBackend) RestoreOriginal(_ context.Context, ifaceName string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.applied, ifaceName)
	return nil
}

var (
	gatedRegistration sync.Once
	gatedCurrent      atomic.Pointer[gatedBackend]
)

// VALIDATES: a session comes up and another ends while the shaper applies the limits
// again. Both finish, the new session is limited, and the ended one is not.
// PREVENTS: a deadlock between the session events and the backend load, and a limit
// that comes back after its session ended.
func TestShaperSessionsChangeWhileLimitsAreAppliedAgain(t *testing.T) {
	owner, _ := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	gated := &gatedBackend{mockBackend: &mockBackend{applied: map[string]traffic.InterfaceQoS{}},
		entered: make(chan struct{}), release: make(chan struct{})}
	gatedCurrent.Store(gated)
	gatedRegistration.Do(func() {
		if err := traffic.RegisterBackend("test-shaper-gated", func() (traffic.Backend, error) {
			return gatedCurrent.Load(), nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := traffic.LoadBackend("test-shaper-gated"); err != nil {
		t.Fatal(err)
	}

	var running sync.WaitGroup
	running.Go(owner.applyOwnedRates)
	select {
	case <-gated.entered:
	case <-time.After(ownedWait):
		t.Fatal("the shaper applied no limit")
	}
	running.Go(func() { doctorSessionDown(owner, doctorTestSubscriber) })
	running.Go(func() { otherSessionUp(owner) })
	close(gated.release)
	finished := make(chan struct{})
	go func() {
		running.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(ownedWait):
		t.Fatal("the session events and the backend load wait for each other")
	}

	mustLimit(t, gated.mockBackend, ownedOtherInterface, 10_000_000, 5_000_000)
	if _, found := gated.getApplied(doctorTestInterface); found {
		t.Fatalf("%s keeps the limit of a session that ended", doctorTestInterface)
	}
}

// startPlugin runs the registered plugin name and takes it through its startup with
// section. It returns the call that ends the plugin, and the plugin's refusal of
// section.
func startPlugin(t *testing.T, name string, section rpc.ConfigSection) (*rpc.DirectBridge, func(), error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), ownedWait)
	defer cancel()
	reg := registry.Lookup(name)
	if reg == nil {
		t.Fatalf("the plugin %s is not registered", name)
	}
	pluginEnd, engineEnd := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		reg.RunEngine(rpc.NewBridgedConn(pluginEnd, bridge))
	}()
	stop := sync.OnceFunc(func() {
		bridge.CloseCallbacks()
		_ = mux.Close()       //nolint:errcheck // ends the plugin
		_ = pluginEnd.Close() //nolint:errcheck // ends the plugin
		_ = engineEnd.Close() //nolint:errcheck // ends the plugin
		select {
		case <-done:
		case <-time.After(ownedWait):
			t.Errorf("the plugin %s did not stop", name)
		}
	})
	t.Cleanup(stop)
	nextRequest := func() *rpc.Request {
		t.Helper()
		select {
		case request := <-mux.Requests():
			if request == nil {
				t.Fatalf("the plugin %s closed its connection", name)
			}
			return request
		case <-ctx.Done():
			t.Fatalf("the plugin %s sent no request", name)
			return nil
		}
	}

	if err := mux.SendResult(ctx, nextRequest().ID, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion, PluginName: name,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:configure",
		&rpc.ConfigureInput{Sections: []rpc.ConfigSection{section}}); err != nil {
		return bridge, stop, err
	}
	if err := mux.SendOK(ctx, nextRequest().ID); err != nil { // declare-capabilities
		t.Fatal(err)
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		t.Fatal(err)
	}
	if err := mux.SendOK(ctx, nextRequest().ID); err != nil { // ready
		t.Fatal(err)
	}
	if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		t.Fatal(err)
	}
	return bridge, stop, nil
}

// startTraffic is startPlugin for the traffic plugin on ownedEngineBackend, with one
// interface to limit.
func startTraffic(t *testing.T) (func(), error) {
	t.Helper()
	_, stop, err := startPlugin(t, "traffic", rpc.ConfigSection{
		Root: "traffic/control",
		Data: `{"traffic":{"control":{"backend":"` + ownedEngineBackend +
			`","interface":{"eth0":{"qdisc":{"type":"tbf","rate":"10mbit"}}}}}}`,
	})
	return stop, err
}

func mustStartTraffic(t *testing.T) (stop func()) {
	t.Helper()
	stop, err := startTraffic(t)
	if err != nil {
		t.Fatalf("start of traffic control: %v", err)
	}
	return stop
}

// VALIDATES: the registered shaper gives a live session its limit again when the
// registered traffic plugin restarts.
// PREVENTS: a shaper that can apply the limits again and that nothing calls.
func TestShaperIsCalledWhenTheTrafficPluginRestarts(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(traffic.ResetBackendsForTest())
	var loaded []*mockBackend
	if err := traffic.RegisterBackend(ownedEngineBackend, func() (traffic.Backend, error) {
		backend := &mockBackend{applied: map[string]traffic.InterfaceQoS{}}
		loaded = append(loaded, backend)
		return backend, nil
	}); err != nil {
		t.Fatal(err)
	}
	shaperInstance.cfgPtr.Store(&shaperConfig{QdiscType: traffic.QdiscTBF, DefaultRate: 10_000_000, UploadRate: 5_000_000})
	t.Cleanup(func() { shaperInstance.cfgPtr.Store(nil) })

	stop := mustStartTraffic(t)
	doctorSessionUp(shaperInstance, doctorTestSubscriber)
	t.Cleanup(func() { doctorSessionDown(shaperInstance, doctorTestSubscriber) })
	stop()
	mustStartTraffic(t)

	if len(loaded) != 2 {
		t.Fatalf("the traffic plugin loaded %d backends, want 2", len(loaded))
	}
	mustLimit(t, loaded[1], doctorTestInterface, 10_000_000, 5_000_000)
}

// VALIDATES: a live session that lost its limit has the not-applied warning and no row
// in `show l2tp shaper`, after traffic control stopped and after its next start failed.
// The next start that works limits the session and clears the warning.
// PREVENTS: subscribers with no limit while `show l2tp shaper` still lists their rates.
func TestShaperReportsTheLimitsAFailedTrafficStartLost(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(traffic.ResetBackendsForTest())
	var refuse atomic.Bool
	var loaded *mockBackend
	if err := traffic.RegisterBackend(ownedEngineBackend, func() (traffic.Backend, error) {
		backend := &doctorBackend{mockBackend: &mockBackend{applied: map[string]traffic.InterfaceQoS{}}}
		backend.failApply.Store(refuse.Load())
		loaded = backend.mockBackend
		return backend, nil
	}); err != nil {
		t.Fatal(err)
	}
	shaperInstance.cfgPtr.Store(&shaperConfig{QdiscType: traffic.QdiscTBF, DefaultRate: 10_000_000, UploadRate: 5_000_000})
	t.Cleanup(func() { shaperInstance.cfgPtr.Store(nil) })
	mustReportLost := func(when string) {
		t.Helper()
		mustWarn(t, true)
		if rows, raw := showShaperRows(t, shaperInstance); len(rows) != 0 {
			t.Fatalf("%s show l2tp shaper lists a session with no limit: %s", when, raw)
		}
	}

	stop := mustStartTraffic(t)
	doctorSessionUp(shaperInstance, doctorTestSubscriber)
	t.Cleanup(func() { doctorSessionDown(shaperInstance, doctorTestSubscriber) })
	mustWarn(t, false)
	stop()
	mustReportLost("after the stop")

	// Withdrawn, so that only the failed start can raise it again.
	clearNotApplied(doctorTestSubscriber)
	refuse.Store(true)
	stop, err := startTraffic(t)
	if err == nil {
		t.Fatal("traffic control started on a backend that refuses its config")
	}
	stop()
	mustReportLost("after the failed start")

	refuse.Store(false)
	mustStartTraffic(t)
	mustWarn(t, false)
	mustLimit(t, loaded, doctorTestInterface, 10_000_000, 5_000_000)
}

// VALIDATES: the commit of a rate transaction fails when traffic control loaded a
// backend after the apply and that backend refused the rate. The rollback that follows
// leaves the session owed its earlier rate.
// PREVENTS: a CoA-ACK for a rate that nothing enforces (RFC 5176 Section 2.3).
func TestShaperCommitRefusesARateTheBackendLost(t *testing.T) {
	owner, _ := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	token, err := shaperRateCommand(t, owner, rateRequest{Operation: "prepare", SubscriberID: doctorTestSubscriber,
		Interface: doctorTestInterface, DownloadRate: 48_000_000})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "apply", Token: token}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	backend := loadNewBackend(t)
	backend.failApply.Store(true)
	owner.applyOwnedRates()

	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "commit", Token: token}); err == nil {
		t.Fatal("commit confirmed a rate that the loaded backend refused")
	}
	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "rollback", Token: token}); err == nil {
		t.Fatal("rollback succeeded on a backend that refuses every rate")
	}

	backend.failApply.Store(false)
	owner.applyOwnedRates()
	mustLimit(t, backend.mockBackend, doctorTestInterface, 10_000_000, 5_000_000)
}

// VALIDATES: the commit of a rate transaction fails, and `show l2tp shaper` has no row,
// while a loaded backend was not asked for the rate yet.
// PREVENTS: a CoA-ACK on the answer of a backend that is closed (RFC 5176 Section 2.3).
func TestShaperCommitRefusesARateOnlyTheClosedBackendHeld(t *testing.T) {
	owner, _ := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	token, err := shaperRateCommand(t, owner, rateRequest{Operation: "prepare", SubscriberID: doctorTestSubscriber,
		Interface: doctorTestInterface, DownloadRate: 48_000_000})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "apply", Token: token}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	loadNewBackend(t)

	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "commit", Token: token}); err == nil {
		t.Fatal("commit confirmed a rate that the loaded backend does not hold")
	}
	if rows, raw := showShaperRows(t, owner); len(rows) != 0 {
		t.Fatalf("show l2tp shaper lists a limit of the closed backend: %s", raw)
	}
}

// VALIDATES: the not-restored warning of an interface stays while no backend is loaded,
// and ends when traffic control loads one.
// PREVENTS: a warning that no event clears once the subscriber is gone.
func TestShaperLoadedBackendClearsNotRestored(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	backend.failRestore.Store(true)
	doctorSessionDown(owner, doctorTestSubscriber)
	if err := traffic.CloseBackend(); err != nil {
		t.Fatal(err)
	}

	owner.applyOwnedRates()
	if _, found := shaperWarning(codeShaperNotRestored, doctorTestInterface); !found {
		t.Fatalf("%s warning cleared with no backend loaded", codeShaperNotRestored)
	}

	loadNewBackend(t)
	owner.applyOwnedRates()
	if _, found := shaperWarning(codeShaperNotRestored, doctorTestInterface); found {
		t.Fatalf("%s warning still active after a backend load", codeShaperNotRestored)
	}
}
