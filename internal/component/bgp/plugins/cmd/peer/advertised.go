// Design: docs/architecture/api/commands.md -- clear bgp rib advertised
// Related: peer.go -- the peer command registrations this one joins

package peer

import (
	"context"
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// cmdRibClearAdvertised is the command path, quoted in every refusal.
const cmdRibClearAdvertised = "clear bgp rib advertised"

// advertisedSelectorLeaf and advertisedFamilyLeaf are the leaves
// ze-peer-cmd.yang declares under clear bgp rib advertised.
const (
	advertisedSelectorLeaf = "selector"
	advertisedFamilyLeaf   = "family"
)

// advertisedTimeout bounds the withdrawal's admission and socket writes.
const advertisedTimeout = 30 * time.Second

// handleRibClearAdvertised withdraws the Adj-RIB-Out of the selected peers
// (WithdrawAdvertised). The selector is mandatory, * being the explicit form
// for every peer, and a selector that matches no peer is refused rather than
// answered as an empty table.
func handleRibClearAdvertised(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	reactor, errResp, err := plugindispatch.RequireBGPAs[bgptypes.BGPReactor](ctx, noBGPToClear)
	if err != nil {
		return errResp, err
	}

	peers := ctx.Selector(advertisedSelectorLeaf)
	if peers == "" {
		peers = ctx.Peer
	}
	if peers == "" {
		var tb textbuf.Buffer
		return &plugin.Response{Status: plugin.StatusError, Error: tb.Str(cmdRibClearAdvertised).
			Str(" needs a peer selector: ").Str(cmdRibClearAdvertised).
			Str(" * for every peer, or an address, a peer name or an AS pattern for the peers it matches").String()}, nil
	}

	var only family.Family
	if name, given := validated.Value(advertisedFamilyLeaf); given {
		fam, known := family.LookupFamily(name)
		if !known {
			var tb textbuf.Buffer
			return &plugin.Response{Status: plugin.StatusError, Error: tb.Str(cmdRibClearAdvertised).
				Str(": unknown family ").Str(name).Str(": name one as afi/safi, such as ").
				Str(cmdRibClearAdvertised).Str(" * family ipv4/unicast").String()}, nil
		}
		only = fam
	}

	// Preserve the authenticated process incarnation alongside request
	// cancellation so plugin-issued clears can withdraw their own admitted
	// origins through WithdrawNLRIBatch.
	withdrawCtx, cancel := context.WithTimeout(ctx.OriginContext(), advertisedTimeout)
	defer cancel()

	withdrawn, err := reactor.WithdrawAdvertised(withdrawCtx, selector.ParseDefault(peers), uint16(only.AFI), uint8(only.SAFI), ctx.Sender)
	if errors.Is(err, route.ErrNoPeersMatch) {
		var tb textbuf.Buffer
		fault := opererr.New(
			tb.Str(cmdRibClearAdvertised).Str(": no peer matches ").Str(peers).String(),
			"no configured peer matches that selector",
			"ze show bgp peer",
		)
		return plugin.OperatorErrorResponse(fault), nil
	}
	if err != nil {
		var tb textbuf.Buffer
		return &plugin.Response{Status: plugin.StatusError, Error: tb.Str(cmdRibClearAdvertised).Str(": ").
			Str(err.Error()).String(), Data: plugin.Map{"withdrawn": withdrawn}}, err
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"withdrawn": withdrawn}}, nil
}
