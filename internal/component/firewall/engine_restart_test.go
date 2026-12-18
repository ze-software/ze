// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- what each way to stop the engine removes, and what a restart gives back
// Related: engine.go -- runEngine, configureAfterFlush, flushOnStop
// Related: registry.go -- FlushAllTables, readmitFlushedTables

package firewall

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: the engine learns why it stops from the bye alone, on both plugin
// transports. A bye "removed" is a reload taking the plugin away while the
// daemon lives on, and leaves copp's table; any other end of the connection is
// a daemon stop and flushes it.
// PREVENTS: deleting `system conntrack` flushing copp's table with it, and a
// daemon stop leaving ze_copp in the kernel.
func TestEngineStopReadsItsReasonFromTheBye(t *testing.T) {
	coppTable := tableNamePrefix + "copp"
	for _, transport := range pluginengine.Transports() {
		for _, stop := range []struct {
			name string
			bye  string
			want []string
		}{
			{"removed by a reload", "removed", []string{coppTable}},
			{"shutdown bye", "shutdown", nil},
			{"connection closed", "", nil},
		} {
			t.Run(transport.String()+"/"+stop.name, func(t *testing.T) {
				_, applied := helperBackend(t, "engine-stop")
				if err := RegisterTables("copp", []Table{{Name: coppTable, Family: FamilyInet}}); err != nil {
					t.Fatal(err)
				}
				if err := ApplyAll(); err != nil {
					t.Fatal(err)
				}
				// The subtest's cleanup closes the connection and joins the engine.
				t.Run("engine", func(t *testing.T) {
					engine := pluginengine.Start(t, transport, runEngine)
					if stop.bye == "" {
						return
					}
					ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
					defer cancel()
					if err := engine.Bye(ctx, stop.bye); err != nil {
						t.Fatal(err)
					}
				})
				if got := tableNames(*applied); !slices.Equal(got, stop.want) {
					t.Fatalf("the stopped engine left %v, want %v", got, stop.want)
				}
			})
		}
	}
}

// VALIDATES: `request plugin restart firewall` gives every other owner its
// tables back. The stopping engine flushes as on a daemon stop, and the next
// engine start in the same process reconciles them again, with an idle config
// and with one that installs its own tables.
// PREVENTS: ze_copp gone until its next commit, so the control plane takes
// unlimited traffic after the operator restarts the firewall plugin.
func TestEngineRestartGivesOtherOwnersTheirTablesBack(t *testing.T) {
	own := `{"firewall":{"backend":"engine-restart","table":{"own":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept"}}}}}}`
	for name, sections := range map[string][]sdk.ConfigSection{
		"idle config":         nil,
		"engine's own tables": {{Root: ConfigRoot, Data: own}},
	} {
		t.Run(name, func(t *testing.T) {
			_, applied := helperBackend(t, "engine-restart")
			for _, owner := range []string{"copp", "policy-routes"} {
				if err := RegisterTables(owner, []Table{{Name: tableNamePrefix + owner, Family: FamilyInet}}); err != nil {
					t.Fatal(err)
				}
			}
			var activeCfg atomic.Pointer[firewallConfig]
			if err := configureAfterFlush(sections, &activeCfg, nil, slogutil.DiscardLogger()); err != nil {
				t.Fatal(err)
			}
			if err := ApplyAll(); err != nil {
				t.Fatal(err)
			}
			before := tableNames(*applied)
			if !slices.Contains(before, tableNamePrefix+"copp") {
				t.Fatalf("before the restart the backend holds %v, want copp's table in it", before)
			}

			if err := flushOnStop(false); err != nil {
				t.Fatal(err)
			}
			if len(*applied) != 0 {
				t.Fatalf("the stopping engine left %v", tableNames(*applied))
			}
			// policy-routes loses its config while the engine is down.
			if err := RegisterTables("policy-routes", nil); err != nil {
				t.Fatal(err)
			}

			if err := configureAfterFlush(sections, &activeCfg, nil, slogutil.DiscardLogger()); err != nil {
				t.Fatal(err)
			}
			want := slices.DeleteFunc(before, func(table string) bool { return table == tableNamePrefix+"policy-routes" })
			if got := tableNames(*applied); !slices.Equal(got, want) {
				t.Fatalf("after the restart the backend holds %v, want %v", got, want)
			}
			if readmitFlushedTables() {
				t.Fatal("the flushed tables are still held after a start gave them back")
			}
		})
	}
}
