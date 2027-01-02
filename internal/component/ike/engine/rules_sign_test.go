// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-2: a change of the backend waits for the
// sign while the old rules stand, and the load gives the sign to the backend.
// PREVENTS: 5 seconds without any rule in the middle of a commit, and a sign that nobody gives
// back, because the backend that has to close it never got it.

package engine

import (
	"strconv"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// signRecordDP is a backend that records each sign that it is given.
type signRecordDP struct {
	*policyIfaceDP
	signs []*dataplane.RulesSign
}

func (d *signRecordDP) SignRules(sign *dataplane.RulesSign) { d.signs = append(d.signs, sign) }

func TestLoadGivesTheSignToTheBackend(t *testing.T) {
	dp := &signRecordDP{policyIfaceDP: &policyIfaceDP{}}
	name := "test-ike-sign-load-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
	if err := dataplane.Register(name, func() (dataplane.Dataplane, error) { return dp, nil }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dataplane.CloseBackend(); err != nil {
			t.Error(err)
		}
	})
	if err := loadBackend(name, &dataplane.RulesSign{}); err != nil {
		t.Fatal(err)
	}
	if len(dp.signs) != 1 {
		t.Fatalf("the backend was given a sign %d times, want once", len(dp.signs))
	}
	if dp.signs[0] == nil {
		t.Error("the backend was given no sign, although the engine had one")
	}
}

// METHOD: a real engine changes its backend, and the wait for the sign looks at the old one.
func TestBackendSwitchWaitsBeforeTheOldRulesGo(t *testing.T) {
	origOverride, origAwait := ikeDataplaneFn, awaitRulesSignFn
	ikeDataplaneFn = func() string { return "" }
	t.Cleanup(func() { ikeDataplaneFn, awaitRulesSignFn = origOverride, origAwait })

	old := &selectorSwitchDP{policyIfaceDP: &policyIfaceDP{}}
	next := &selectorSwitchDP{policyIfaceDP: &policyIfaceDP{}}
	oldName := "test-ike-sign-a-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
	nextName := "test-ike-sign-b-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
	for name, dp := range map[string]*selectorSwitchDP{oldName: old, nextName: next} {
		if err := dataplane.Register(name, func() (dataplane.Dataplane, error) { return dp, nil }); err != nil {
			t.Fatal(err)
		}
	}
	type look struct {
		wait              time.Duration
		removed, closings int
	}
	looks := make(chan look, 4)
	awaitRulesSignFn = func(name string, wait time.Duration) *dataplane.RulesSign {
		if name == nextName {
			looks <- look{wait: wait, removed: old.removedCount(), closings: int(old.closeCount.Load())}
		}
		return nil
	}

	h := startIKEEngineHarness(t, selectorPolicySection(oldName, selectorTestPolicyA, selectorTestPrefixA))
	if out := h.verify(t, selectorPolicySection(nextName, selectorTestPolicyB, selectorTestPrefixB)); out.Status != rpc.StatusOK {
		t.Fatalf("the verify fails: %+v", out)
	}
	if out := h.apply(t); out.Status != rpc.StatusOK {
		t.Fatalf("the apply fails: %+v", out)
	}
	h.shutdown(t)
	if len(looks) != 1 {
		t.Fatalf("the engine waited %d times for the sign of the new backend, want once", len(looks))
	}
	if got, want := <-looks, (look{wait: dataplane.RulesSignWait}); got != want {
		t.Errorf("at the wait: %+v, want %+v, with every old rule in force", got, want)
	}
	if old.removedCount() == 0 {
		t.Error("the old rules did not go at all, so the test proves nothing")
	}
}
