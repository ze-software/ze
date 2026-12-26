// Design: docs/architecture/diagnostics/debug-filtering.md -- live debug state query via RPC
// Related: internal/core/slogutil/ -- level and filter registries

package cmd

import (
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// RPCs returns the RPC registrations for debug commands.
func RPCs() []plugindispatch.RPCRegistration {
	return []plugindispatch.RPCRegistration{
		{WireMethod: "ze-debug:debug-state", Handler: handleDebugState},
	}
}

func handleDebugState(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	levels := slogutil.ListLevels()

	names := make([]string, 0, len(levels))
	for name := range levels {
		names = append(names, name)
	}
	slices.Sort(names)

	subsystems := make([]map[string]any, 0, len(names))
	for _, name := range names {
		entry := map[string]any{
			"name":  name,
			"level": levels[name],
		}
		if state := slogutil.ActiveFilter(name); state != nil {
			if len(state.Flags) > 0 {
				entry["flags"] = state.Flags
			}
			if len(state.Scopes) > 0 {
				entry["scopes"] = state.Scopes
			}
		}
		subsystems = append(subsystems, entry)
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"subsystems": subsystems,
			"count":      len(subsystems),
		},
	}, nil
}
