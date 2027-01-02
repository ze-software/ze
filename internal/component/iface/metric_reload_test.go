// Design: docs/plugin-development/metrics.md -- when an object of a subject comes and when it goes
// Related: metric_traffic_test.go -- the same objects without the plugin
// Related: engine_learned_test.go -- startEngineWith, which runs the plugin

package iface

import (
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	engineSectionApplyMethod = "ze-plugin-callback:config-apply"
	engineUndoMethod         = "ze-plugin-callback:config-operation-rollback"
)

// metricEngine is a running interface plugin whose reloads a test drives by hand.
type metricEngine struct {
	*engineKernel
	t       *testing.T
	backend string
	send    func(method string, input any) error
}

// startMetricEngine starts the plugin with these interfaces, which MUST be the JSON members
// of the interface section.
func startMetricEngine(t *testing.T, interfaces string) *metricEngine {
	t.Helper()
	isolateMetricObjects(t)
	record := adoptions.Swap(nil)
	t.Cleanup(func() { adoptions.Store(record) })
	k := newEngineKernel(t)
	// The cards that setLinks lists, for what an apply writes to them.
	for i, name := range []string{"eth0", "lan0"} {
		k.ifaces[name] = fakeIface{name: name, linkType: "dummy", index: 2 + i, state: LinkStateUp}
	}
	backend := "test-iface-metrics-" + strconv.FormatUint(inertnessIfaceBackendSeq.Add(1), 10)
	require.NoError(t, RegisterBackend(backend, func() (Backend, error) { return k, nil }))
	e := &metricEngine{engineKernel: k, t: t, backend: backend}
	bus := &engineBus{recordingEventBus: newRecordingEventBus()}
	bridge := startEngineWith(t, bus, e.section(interfaces))
	e.send = func(method string, input any) error {
		t.Helper()
		data, err := json.Marshal(input)
		require.NoError(t, err)
		return engineAnswer(bridge.SendCallback(t.Context(), method, data))
	}
	return e
}

func (e *metricEngine) section(interfaces string) string {
	return `{"interface":{"backend":"` + e.backend + `",` + interfaces + `}}`
}

// receives lets the card of wan0 count so many bytes, and waits until a listing of the
// plugin has published them. The test makes no listing of its own: two that run at the same
// time could give their readings in the wrong order.
func (e *metricEngine) receives(received uint64) {
	e.t.Helper()
	published := make(chan struct{}, 1)
	id := SubscribeCollectNotify(func(infos []InterfaceInfo) {
		info := findInterface(infos, "eth0")
		if info == nil {
			return
		}
		if info.Stats.RxBytes == received {
			nonBlockingNotify(published)
		}
	})
	defer UnsubscribeCollectNotify(id)
	e.setLinks([]InterfaceInfo{card("eth0", 2, received), card("lan0", 3, 0)})
	select {
	case <-published:
	case <-time.After(engineWait):
		e.t.Fatal("the plugin listed no interface")
	}
}

func (e *metricEngine) verify(interfaces string) {
	e.t.Helper()
	require.NoError(e.t, e.send(engineVerifyMethod, rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{
		{Root: configRootInterface, Data: e.section(interfaces)},
		{Root: "network", Data: networkNone},
	}}))
}

// apply verifies the interfaces and applies them in the reload id.
func (e *metricEngine) apply(id, interfaces string) error {
	e.t.Helper()
	e.verify(interfaces)
	return e.send(engineApplyMethod, rpc.ConfigOperationApplyInput{
		TransactionID: id, Operation: ifaceConfigureOperation(nil), DeadlineMS: engineDeadline(),
	})
}

// undo takes the apply of the reload id back, as Ze does when another plugin refuses it.
func (e *metricEngine) undo(id string) error {
	e.t.Helper()
	return e.send(engineUndoMethod, rpc.ConfigOperationRollbackInput{
		TransactionID: id, Operations: []rpc.ConfigOperation{ifaceConfigureOperation(nil)}, DeadlineMS: engineDeadline(),
	})
}

func (e *metricEngine) end(id string, accepted bool) error {
	e.t.Helper()
	return e.send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: id, Accepted: accepted, DeadlineMS: engineDeadline()})
}

func engineDeadline() int64 { return time.Now().Add(engineWait).UnixMilli() }

// The interfaces before and after the reloads of these tests. The reload keeps wan0, whose
// card is eth0, drops lan0 and adds lan1, whose card is missing.
const (
	metricsBefore = `"ethernet":{"wan0":{"os-name":"eth0"},"lan0":{}}`
	metricsAfter  = `"ethernet":{"wan0":{"os-name":"eth0"},"lan1":{}}`
)

// startedMetricEngine is an engine with metricsBefore, whose wan0 has counted 40 bytes.
func startedMetricEngine(t *testing.T) *metricEngine {
	t.Helper()
	e := startMetricEngine(t, metricsBefore)
	require.NotEqual(t, noLines, scrapeTraffic(t).state(t, "wan0", ""), "the start gave wan0 no object")
	e.receives(100)
	e.receives(140)
	lines := scrapeTraffic(t)
	require.Equal(t, statePresent, lines.state(t, "wan0", ""))
	require.InDelta(t, 40, lines.bytesIn(t, "wan0", ""), 0)
	return e
}

// requireKept checks that wan0 has what it had before the reload.
func requireKept(t *testing.T, lines trafficLines) {
	t.Helper()
	require.Equal(t, statePresent, lines.state(t, "wan0", ""))
	require.InDelta(t, 40, lines.bytesIn(t, "wan0", ""), 0)
}

// VALIDATES: AC-7, AC-23 and A-9 of spec-metrics-one-form-1-interfaces -- an apply adds the
// new interface and takes none away. The end of the last open reload takes away what the
// published configuration does not have: the dropped interface when the reload was accepted,
// the new one when it was refused. An interface that stays keeps its state and its numbers.
// PREVENTS: an interface that leaves the graph for a commit that another plugin refused, and
// one that stays for good after it was dropped.
//
// MUTATION: drop extendMetricObjects from applyPendingConfig, and lan1 has no line after the
// apply. Drop settleMetricObjects from OnConfigComplete, and lan0 stays after an accepted
// reload. Call settleMetricObjects in place of extendMetricObjects, and lan0 is gone too early.
func TestEndOfReloadSettlesTheObjects(t *testing.T) {
	open := func(t *testing.T) {
		t.Helper()
		lines := scrapeTraffic(t)
		require.NotEqual(t, noLines, lines.state(t, "lan1", ""), "the apply did not add the new interface")
		require.NotEqual(t, noLines, lines.state(t, "lan0", ""), "the dropped interface left before the end of the reload")
		requireKept(t, lines)
	}
	accepted := func(t *testing.T) {
		t.Helper()
		lines := scrapeTraffic(t)
		require.NotEqual(t, noLines, lines.state(t, "lan1", ""))
		require.Equal(t, noLines, lines.state(t, "lan0", ""))
		requireKept(t, lines)
	}

	t.Run("accepted", func(t *testing.T) {
		e := startedMetricEngine(t)
		// The card of lan0 is out, so that no device has the name after the reload.
		e.setLinks([]InterfaceInfo{card("eth0", 2, 140)})
		require.NoError(t, e.apply("one", metricsAfter))
		open(t)
		require.NoError(t, e.end("one", true))
		accepted(t)
	})
	t.Run("refused", func(t *testing.T) {
		e := startedMetricEngine(t)
		require.NoError(t, e.apply("one", metricsAfter))
		require.NoError(t, e.undo("one"))
		open(t)
		require.NoError(t, e.end("one", false))
		lines := scrapeTraffic(t)
		require.Equal(t, noLines, lines.state(t, "lan1", ""), "the refused reload left its new interface")
		require.NotEqual(t, noLines, lines.state(t, "lan0", ""))
		requireKept(t, lines)
	})
	t.Run("two open reloads", func(t *testing.T) {
		e := startedMetricEngine(t)
		e.setLinks([]InterfaceInfo{card("eth0", 2, 140)})
		require.NoError(t, e.apply("one", metricsAfter))
		require.NoError(t, e.apply("two", metricsAfter))
		require.NoError(t, e.end("one", true))
		open(t)
		require.NoError(t, e.end("two", true))
		accepted(t)
	})
	t.Run("an apply of whole sections", func(t *testing.T) {
		e := startedMetricEngine(t)
		e.setLinks([]InterfaceInfo{card("eth0", 2, 140)})
		e.verify(metricsAfter)
		require.NoError(t, e.send(engineSectionApplyMethod, rpc.ConfigApplyInput{
			Sections: []rpc.ConfigDiffSection{{Root: configRootInterface}},
		}))
		open(t)
		require.NoError(t, e.end("named by the daemon", true))
		accepted(t)
	})
}

// VALIDATES: an apply that fails changes no object, no state and no number, and neither does
// the end of its reload.
// PREVENTS: an interface in the graph that no configuration of Ze has.
//
// MUTATION: call extendMetricObjects before the apply in applyPendingConfig, and lan1 is there.
func TestRefusedCommitKeepsTheObjects(t *testing.T) {
	e := startedMetricEngine(t)
	before := scrapeTraffic(t)
	e.createDummyErr = map[string]error{"broken0": errors.New("the kernel refuses it")}

	require.Error(t, e.apply("one", metricsAfter+`,"dummy":{"broken0":{}}`))
	require.Equal(t, before, scrapeTraffic(t))
	require.NoError(t, e.end("one", false))
	require.Equal(t, before, scrapeTraffic(t))
}

// VALIDATES: AC-24 and A-10 -- after an undo that failed, the objects are those of the
// configuration from before, which Ze publishes again.
// PREVENTS: a metric of an interface that `show configuration` does not have.
//
// MUTATION: settle with activeCfg in place of runningConfig in OnConfigComplete. activeCfg
// keeps the refused configuration when the undo fails, so lan1 stays.
func TestFailedUndoShowsThePublishedConfiguration(t *testing.T) {
	e := startMetricEngine(t, metricsBefore+`,"dummy":{"old0":{}}`)
	require.NoError(t, e.apply("one", metricsAfter))
	require.NotEqual(t, noLines, scrapeTraffic(t).state(t, "lan1", ""))

	// The apply deleted old0, and the kernel does not make it again.
	e.mu.Lock()
	delete(e.ifaces, "old0")
	e.createDummyErr = map[string]error{"old0": errors.New("the kernel refuses it")}
	e.mu.Unlock()
	require.Error(t, e.undo("one"), "the undo did not fail, so this test proves nothing")
	_ = e.end("one", false) //nolint:errcheck // It can report the undo that is left, and the objects are the question here.

	lines := scrapeTraffic(t)
	for _, name := range []string{"wan0", "lan0", "old0"} {
		require.NotEqual(t, noLines, lines.state(t, name, ""), name)
	}
	require.Equal(t, noLines, lines.state(t, "lan1", ""))
}

// VALIDATES: A-4 -- an apply that waits for the connection to VPP gives its interfaces their
// objects at once. The apply that runs later changes none.
// PREVENTS: interfaces that are in no metric until VPP connects.
//
// MUTATION: call extendMetricObjects in applyPendingConfig only when applyIsOwed is false,
// and settle with activeCfg of before the reload: late0 is in no metric.
func TestOwedApplyHasItsObjects(t *testing.T) {
	clearOwedApply(t)
	e := startMetricEngine(t, metricsBefore)
	e.mu.Lock()
	e.createDummyErr = map[string]error{"late0": errFakeNotReady}
	e.mu.Unlock()
	require.NoError(t, e.apply("one", metricsAfter+`,"dummy":{"late0":{}}`))
	require.True(t, applyIsOwed(), "the apply is not owed, so this test proves nothing")
	require.NoError(t, e.end("one", true))

	before := scrapeTraffic(t).names()
	require.Subset(t, before, []string{"wan0", "lan1", "late0"})
	e.mu.Lock()
	e.createDummyErr = nil
	e.mu.Unlock()
	errs, owed := applyOwedConfig(GetBackend())
	require.Empty(t, errs)
	require.True(t, owed)
	require.Subset(t, scrapeTraffic(t).names(), []string{"wan0", "lan1", "late0"})
}

// VALIDATES: AC-30 for the subject traffic -- a start whose configuration has no interface
// says that the subject has all its objects.
// PREVENTS: a plugin that has no interface and looks like one that has not spoken yet.
//
// MUTATION: drop the settleMetricObjects that follows applyAtStart in OnConfigure, and "a
// backend and no interface" fails. Drop the one before the return for nothingToConfigure, and
// "no interface section" fails where the build has no default backend, which Linux has.
func TestStartWithNoInterfaceIsComplete(t *testing.T) {
	t.Run("no interface section", func(t *testing.T) {
		isolateMetricObjects(t)
		registerKernelBackend(t) // The default backend of Linux.
		require.False(t, trafficSubject.Complete())
		bus := &engineBus{recordingEventBus: newRecordingEventBus()}
		startEngineOn(t, bus, rpc.ConfigSection{Root: networkinstance.ConfigRoot, Data: networkNone})
		require.True(t, trafficSubject.Complete())
	})
	t.Run("a backend and no interface", func(t *testing.T) {
		startMetricEngine(t, `"dummy":{}`)
		require.True(t, trafficSubject.Complete())
	})
}
