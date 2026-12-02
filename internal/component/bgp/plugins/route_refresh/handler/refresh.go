// Design: docs/architecture/api/commands.md — BGP route refresh handlers
// Overview: ../register.go — bgp-route-refresh SDK plugin registration
// Related: clear_soft.go — BGP soft clear handler

package handler

import (
	"context"
	"errors"
	"fmt"

	"github.com/ze-software/ze/pkg/plugin/rpc"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
)

var errMissingFamily = errors.New("missing family")

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-refresh", Handler: handleRefresh, RequiresSelector: true, AcceptsDestinationSession: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-borr", Handler: handleBoRR, RequiresSelector: true, AcceptsDestinationSession: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-eorr", Handler: handleEoRR, RequiresSelector: true, AcceptsDestinationSession: true},
	)
}

// handleRefresh sends a normal ROUTE-REFRESH message.
// RFC 2918 Section 3: "A BGP speaker may send a ROUTE-REFRESH message to
// its peer only if it has received the Route Refresh Capability from its peer.".
func handleRefresh(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	owner, _ := ctx.Sender.Destination()
	if owner != 0 {
		bound, ok := r.(plugin.ReactorBoundForwardCoordinator)
		if !ok {
			return nil, opererr.New("The route refresh cannot use its original destination session",
				"This BGP reactor does not provide captured destination completion, so the request cannot safely send a refresh.",
				"ze request restart")
		}
		return handleRefreshMarker(ctx, args, "refresh", func(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
			return bound.SendRefreshBound(ctx.OriginContext(), sel, afi, safi, sender)
		})
	}
	return handleRefreshMarker(ctx, args, "refresh", r.SendRefresh)
}

// handleBoRR sends a Beginning of Route Refresh marker.
// RFC 7313 Section 4: "Before the speaker starts a route refresh...
// the speaker MUST send a BoRR message.".
func handleBoRR(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	return handleRefreshMarker(ctx, args, "borr", r.SendBoRR)
}

// handleEoRR sends an End of Route Refresh marker.
// RFC 7313 Section 4: "After the speaker completes the re-advertisement
// of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message.".
func handleEoRR(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	return handleRefreshMarker(ctx, args, "eorr", r.SendEoRR)
}

// handleRefreshMarker implements the shared logic for borr/eorr commands.
// Usage: bgp peer <selector> {borr|eorr} <family>.
func handleRefreshMarker(
	ctx *pluginserver.CommandContext,
	args []string,
	cmd string,
	send func(*selector.Selector, uint16, uint8, plugin.Sender) error,
) (*plugin.Response, error) {
	if len(args) < 1 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: bgp peer <selector> " + cmd + " <family>",
		}, errMissingFamily
	}

	// Parse family (e.g., "ipv4/unicast")
	fam, ok := family.LookupFamily(args[0])
	if !ok {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "invalid family: " + args[0],
		}, fmt.Errorf("invalid family: %s", args[0])
	}

	sel := selector.ParseDefault(ctx.PeerSelector())

	var sendErr error
	owner, _ := ctx.Sender.Destination()
	if owner != 0 && cmd != "refresh" {
		bounded, ok := ctx.Reactor().(interface {
			SendBoundRefresh(context.Context, *selector.Selector, uint16, uint8, rpc.SelectedRefreshAction, plugin.Sender) error
		})
		if !ok {
			return nil, errors.New("BGP reactor cannot complete the original replay marker; rebuild the BGP engine with its bound marker implementation")
		}
		action := rpc.SelectedRefreshUnspecified
		if cmd == "borr" {
			action = rpc.SelectedRefreshBegin
		}
		if cmd == "eorr" {
			action = rpc.SelectedRefreshEnd
		}
		sendErr = bounded.SendBoundRefresh(ctx.OriginContext(), sel, uint16(fam.AFI), uint8(fam.SAFI), action, ctx.Sender)
	} else {
		sendErr = send(sel, uint16(fam.AFI), uint8(fam.SAFI), ctx.Sender)
	}
	if err := sendErr; err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("%s failed: %v", cmd, err),
		}, err
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"selector": sel.String(),
			"family":   fam.String(),
		},
	}, nil
}
