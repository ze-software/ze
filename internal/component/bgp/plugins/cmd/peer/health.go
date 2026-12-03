// Design: docs/architecture/api/commands.md — show bgp health overview handler
// Detail: summary.go — the per-peer BGP summary this overview complements

package peer

import (
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// cmdBgpHealth is the command path this file answers, as an operator types it.
const cmdBgpHealth = "show bgp health"

func init() {
	registerHealthShape()

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:show-health", Handler: handleShowBGPHealth},
	)
}

// registerHealthShape declares what `show bgp health` answers, so the operators
// its answer cannot support are refused before it runs and the ones it can are
// published.
//
// The answer carries one row for each peer under "peers", beside the two
// aggregate counts (handleShowBGPHealth), so it is `tab` and the row operators
// apply: `| count` answers the peer count. The aggregate `not-established`
// counts peers whose lifecycle has not reached established.
//
// The declaration sits on `show bgp health`, which is LONGER than the empty
// declaration registerShapes writes for the same path as a child of `show bgp`
// (peer.go). An empty declaration is a floor and never overrides a value, so
// the two agree whatever order the file initializers run in
// (declarationRegistry.declare in internal/component/command/column_order.go).
func registerHealthShape() {
	command.RegisterShape([]string{cmdBgpHealth}, command.ShapeTab)

	// A row reads as the answer to one question: whose session, is it up, whose
	// AS, and for how long. The two aggregate keys beside the rows share no
	// name with the row, so they order alphabetically and no second declaration
	// is owed (tableStyle.declaredKeys, internal/component/command/pipe_table.go).
	command.RegisterColumns([]string{cmdBgpHealth},
		command.ColumnOrder{
			fieldPeer, fieldState, fieldPeerState, fieldStateReason, fieldReasonDetail, fieldNextRetry,
			"as", fieldUptime,
		},
	)

	// "peer" holds the peer address as a bare string, which is the one form
	// `| resolve` and `| origin` decorate.
	command.RegisterAddressFields([]string{cmdBgpHealth}, fieldPeer)
}

func handleShowBGPHealth(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	if ctx == nil || ctx.Reactor() == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: errReactorNotAvailable.Error()}, nil
	}
	peers := ctx.Reactor().Peers()
	rows := make([]map[string]any, 0, len(peers))
	notEstablished := 0
	for i := range peers {
		p := &peers[i]
		if p.State != plugin.PeerStateEstablished {
			notEstablished++
		}
		row := map[string]any{
			fieldPeer:   p.Address.String(),
			fieldUptime: p.Uptime.Truncate(time.Second).String(),
		}
		addPeerStateFields(row, p)
		// A dynamic peer whose OPEN has not arrived has no AS yet, so its row
		// names none rather than AS 0.
		if peerAS, known := p.PeerAS.ASN(); known {
			row["as"] = peerAS
		}
		rows = append(rows, row)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldPeers: rows, "count": len(rows), "not-established": notEstablished},
	}, nil
}
