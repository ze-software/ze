// VALIDATES: spec-ipsec-rules-outlive-ze-in-vpp AC-13, the part of the engine: a commit that
// deletes `vpn ipsec` or switches the backend ends the rules of VPP, also the old ones that are
// not settled yet.
// PREVENTS: old rules that outlive the commit that deleted them.

package engine

import (
	"fmt"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
)

// unsettledVPP is a VPP whose old rules are not taken over while an interface is bound, as the
// real backend is when VPP refuses a hold. Without an interface nothing has to be held.
type unsettledVPP struct {
	*takeoverDP
	closed int
}

func (d *unsettledVPP) SetPolicyInterface(name string) error {
	if name == "" {
		d.waits = nil
	}
	return d.takeoverDP.SetPolicyInterface(name)
}

func (d *unsettledVPP) Close() error {
	d.closed++
	return d.takeoverDP.Close()
}

// METHOD: a ze beside old rules, settled or still waiting, gets a commit that deletes
// `vpn ipsec`, and one that names another backend. What the real backend removes when it is
// closed is the subject of TestCloseRemovesTheOldRules in the dataplane package.
func TestDeletedIPsecLeavesNothing(t *testing.T) {
	start := func(t *testing.T, settled bool) (*unsettledVPP, *ikeEngineState) {
		t.Helper()
		resetSPDLeft(t)
		previous := resolveInterfaceAddrFn
		resolveInterfaceAddrFn = func(string) (string, error) { return "127.0.0.1", nil }
		t.Cleanup(func() { resolveInterfaceAddrFn = previous })
		dp := &unsettledVPP{takeoverDP: &takeoverDP{}}
		dp.requireIface = true
		if !settled {
			dp.waits = fmt.Errorf("%w: the hold is refused", dataplane.ErrTakeoverWaits)
		}
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)
		state.loadedBackend = moveBackend
		if err := state.applyConfig(finalEntryConfig(t, dataplane.SPActionDiscard), applyStartup); err != nil {
			t.Fatal(err)
		}
		if got := state.takeoverRefused == nil; got != settled {
			t.Fatalf("the old rules are settled: %v, want %v", got, settled)
		}
		dp.calls = nil
		return dp, state
	}

	for name, settled := range map[string]bool{"settled": true, "not settled yet": false} {
		t.Run("deleted, "+name, func(t *testing.T) {
			dp, state := start(t, settled)
			if err := state.applyReloadWithBackendSwitch(ipsec.EmptyConfig(), moveBackend); err != nil {
				t.Fatal(err)
			}
			state.endTransaction()
			cleared := slices.Index(dp.calls, "clear")
			if cleared < 0 || !slices.Contains(dp.calls[cleared:], "settle") {
				t.Errorf("the engine asked for %q, want that the old rules are removed after the unbind", dp.calls)
			}
			if len(dp.judged) != 0 || len(dp.live) != 0 || state.takeoverRefused != nil {
				t.Errorf("after the commit the rules are on %q with %d entries, and the takeover waits for %v", dp.judged, len(dp.live), state.takeoverRefused)
			}
		})
		t.Run("another backend, "+name, func(t *testing.T) {
			dp, state := start(t, settled)
			other := "leftovers-other-" + t.Name()
			if err := dataplane.Register(other, func() (dataplane.Dataplane, error) { return &refusingSPDDP{}, nil }); err != nil {
				t.Fatal(err)
			}
			if err := state.applyReloadWithBackendSwitch(lifecycleConfig(t), other); err != nil {
				t.Fatal(err)
			}
			if dp.closed != 1 {
				t.Errorf("the backend for VPP was closed %d times, want once: its end removes the old rules", dp.closed)
			}
			state.endTransaction()
		})
	}
}
