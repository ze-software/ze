// VALIDATES: a config reload rewrites the graceful-restart capability seam (riGRState) under
// the engine's mu, the lock deriveRICapabilities reads it under, so a reload that lands while
// the neighbor retransmit loop originates the RI LSA is not a data race.
// PREVENTS: grManager.configure writing e.riGRState with no lock while the retransmit loop
// reads it (the race TestExplicitCostReloadRepricesEveryAddressFamily hit intermittently).
// Method: one goroutine derives the RI capabilities while the test goroutine reconfigures GR.
// The race detector reports an unordered write and read whatever their interleaving, so under
// -race this test is red without the lock and green with it.
package ospf

import (
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

func TestGRReloadDoesNotRaceRIOrigination(t *testing.T) {
	const rounds = 100
	e := grEnableEngine(t, false, time.Unix(1_000_000, 0))
	var wg sync.WaitGroup
	wg.Go(func() {
		for range rounds {
			e.deriveRICapabilities(OpaqueScopeAS, types.BackboneArea, "")
		}
	})
	for range rounds {
		e.gr.configure(grTestConfig())
	}
	wg.Wait()
	caps := e.deriveRICapabilities(OpaqueScopeAS, types.BackboneArea, "")
	if !caps.GRCapable {
		t.Errorf("GR-capable bit clear after configuring planned restart support")
	}
	if !caps.GRHelper {
		t.Errorf("GR-helper bit clear after configuring helper support")
	}
}
