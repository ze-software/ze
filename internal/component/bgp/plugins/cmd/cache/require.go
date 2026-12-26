// Design: docs/architecture/api/commands.md -- the BGP reactor the cached-update commands act on

package cache

import (
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// noBGPConsequence says what these commands cannot do on a daemon that runs no
// BGP (plugin.BGPNotRunning).
const noBGPConsequence = "there is no cache of received updates to use"

// requireBGPReactor returns the reactor as a BGPReactor, or the refusal the
// command owes when no BGP runs. Use it when the handler needs BGP operations
// (route announce, cache, RIB, raw message) that ReactorLifecycle does not have.
func requireBGPReactor(ctx *plugindispatch.CommandContext) (bgptypes.BGPReactor, *plugin.Response, error) {
	return plugindispatch.RequireBGPAs[bgptypes.BGPReactor](ctx, noBGPConsequence)
}
