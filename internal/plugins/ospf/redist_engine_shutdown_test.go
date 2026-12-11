// Design: docs/architecture/ospf/ospf-4-component-config.md -- OSPFv2 engine skeleton and its shutdown
// Related: redist_wiring_test.go -- newRedistEngine, the helper whose engines these tests shut down

package ospf

import (
	"testing"

	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// redistShutdownConfig originates a default route, so the engine's LSDB
// changes and arms SPF work the moment the config is applied.
const redistShutdownConfig = `{"ospf":{"router-id":"10.0.9.1","default-information":{"originate":true,"always":true}}}`

// TestNewRedistEngineShutsItsEngineDownWhenTheTestEnds holds newRedistEngine
// to shutting its engine down when the test that built it ends.
//
// VALIDATES: an engine built inside a subtest has its context canceled, the
// mark shutdown leaves, once that subtest ends, and not before.
// PREVENTS: a helper-built engine whose SPF timers outlive its test and fire
// into the process-wide Loc-RIB while later tests of the package run.
func TestNewRedistEngineShutsItsEngineDownWhenTheTestEnds(t *testing.T) {
	var eng *engine
	t.Run("build", func(t *testing.T) {
		eng, _ = newRedistEngine(t, redistShutdownConfig)
		if eng.ctx.Err() != nil {
			t.Fatal("newRedistEngine shut its engine down before the test that built it ended")
		}
	})
	if eng == nil {
		t.Fatal("the subtest built no engine")
	}
	if eng.ctx.Err() == nil {
		t.Fatal("newRedistEngine left its engine running after the test that built it ended, so its SPF timers outlive the test")
	}
}

// TestEngineShutdownTwiceIsANoOp holds engine.shutdown to the contract its
// comment states: it is safe to run more than once.
//
// The property held before newRedistEngine began relying on it, so this test
// was green before that change: it pins the contract a test's own deferred
// shutdown and the helper's t.Cleanup now both reach, so a teardown step added
// later that is not idempotent goes red here rather than panicking or hanging
// some other test's cleanup.
//
// VALIDATES: a second and a third shutdown of an engine with SPF work pending
// return and leave the engine shut down.
// PREVENTS: a teardown step that closes a channel or joins a worker twice
// panicking or hanging a test whose deferred shutdown runs before the helper's
// cleanup runs it again.
func TestEngineShutdownTwiceIsANoOp(t *testing.T) {
	eng, _ := newRedistEngine(t, redistShutdownConfig)
	eng.triggerSPF(types.BackboneArea)

	eng.shutdown()
	if eng.ctx.Err() == nil {
		t.Fatal("the first shutdown left the engine context live")
	}
	eng.shutdown()
	if eng.ctx.Err() == nil {
		t.Fatal("the second shutdown left the engine context live")
	}
}
