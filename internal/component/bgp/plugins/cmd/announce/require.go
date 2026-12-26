// Design: docs/architecture/bgp/on-demand-origination.md -- the BGP reactor the announce commands act on

package announce

import (
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// noBGPConsequence says what these commands cannot do on a daemon that runs no
// BGP (plugin.BGPNotRunning).
const noBGPConsequence = "there are no BGP peers to announce routes to or withdraw them from"

// requireBGPReactor returns the reactor as a BGPReactor, or the refusal the
// command owes when no BGP runs. Use it when the handler needs BGP operations
// (route announce, cache, RIB, raw message) that ReactorLifecycle does not have.
func requireBGPReactor(ctx *plugindispatch.CommandContext) (bgptypes.BGPReactor, *plugin.Response, error) {
	return plugindispatch.RequireBGPAs[bgptypes.BGPReactor](ctx, noBGPConsequence)
}

// refuseNoBGP answers the refusal of a command whose registry could not be
// built because BGP stopped after the command's own check passed.
func refuseNoBGP() (*plugin.Response, error) {
	fault := plugin.BGPNotRunning(noBGPConsequence)
	return plugin.OperatorErrorResponse(fault), fault
}
