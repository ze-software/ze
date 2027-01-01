// Design: docs/architecture/pool-architecture.md -- pool-stats, the operator view of the attribute tables
// Related: register.go -- the ze-bgp:pool-stats RPC registration

package poolcmd

import (
	"strconv"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage" // makes the tables of AS paths and attribute lists
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// fieldCount is the row count pool-stats answers beside its pool rows. It is
// NOT the `| count` pipe operator.
const fieldCount = "count"

// handlePoolStats answers one row for each attribute table. A slot is a stored
// value, a node of the AS path tree or an attribute list. Live ones are in use,
// waiting ones are released and not freed yet, and free ones take the next value.
func handlePoolStats(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	pools := pool.AllNamedPools()
	rows := make([]map[string]any, 0, len(pools))
	var total attrtable.Figures
	for _, table := range pools {
		f := table.Figures()
		rows = append(rows, map[string]any{
			"name":          table.Name(),
			"live-slots":    f.Live,
			"waiting-slots": f.Waiting,
			"free-slots":    f.Free,
			"live-bytes":    f.LiveOctets,
			"waiting-bytes": f.WaitingOctets,
			"free-bytes":    f.FreeOctets,
			"intern":        f.Stored,
			"hits":          f.Hits,
			"dedup-rate":    formatDedup(f),
		})
		total.Live += f.Live
		total.Waiting += f.Waiting
		total.Free += f.Free
		total.LiveOctets += f.LiveOctets
		total.WaitingOctets += f.WaitingOctets
		total.FreeOctets += f.FreeOctets
		total.Stored += f.Stored
		total.Hits += f.Hits
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"pools":               rows,
			fieldCount:            len(rows),
			"total-live-slots":    total.Live,
			"total-waiting-slots": total.Waiting,
			"total-free-slots":    total.Free,
			"total-live-bytes":    total.LiveOctets,
			"total-waiting-bytes": total.WaitingOctets,
			"total-free-bytes":    total.FreeOctets,
			"total-intern":        total.Stored,
			"total-hits":          total.Hits,
		},
	}, nil
}

// formatDedup is the share of the stored values that were there already. A table
// that nothing was stored in has saved nothing, which is 0.0%.
func formatDedup(f attrtable.Figures) string {
	rate := 0.0
	if f.Stored > 0 {
		rate = float64(f.Hits) / float64(f.Stored) * 100
	}
	return strconv.FormatFloat(rate, 'f', 1, 64) + "%"
}
