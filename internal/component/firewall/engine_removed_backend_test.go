// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- what each way to stop the engine removes
// Related: engine_restart_test.go -- the tables each stop leaves

package firewall

import (
	"context"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/test/pluginengine"
)

// VALIDATES: a reload that removes the firewall plugin keeps the backend while
// copp holds a table, so copp's withdrawal afterwards reaches the kernel.
// PREVENTS: ze_copp staying in the kernel for the life of the daemon, because
// its withdrawal found no backend and had nothing to apply.
func TestRemovedEngineLeavesOtherOwnersABackend(t *testing.T) {
	coppTable := tableNamePrefix + "copp"
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			_, applied := helperBackend(t, "engine-removed")
			if err := RegisterTables("copp", []Table{{Name: coppTable, Family: FamilyInet}}); err != nil {
				t.Fatal(err)
			}
			if err := ApplyAll(); err != nil {
				t.Fatal(err)
			}
			// The subtest's cleanup closes the connection and joins the engine.
			t.Run("engine", func(t *testing.T) {
				engine := pluginengine.Start(t, transport, runEngine)
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				if err := engine.Bye(ctx, byeReasonRemoved); err != nil {
					t.Fatal(err)
				}
			})
			if err := RegisterTables("copp", nil); err != nil {
				t.Fatal(err)
			}
			if err := ApplyAll(); err != nil {
				t.Fatal(err)
			}
			if got := tableNames(*applied); len(got) != 0 {
				t.Fatalf("the backend still holds %v after copp withdrew its table", got)
			}
		})
	}
}
