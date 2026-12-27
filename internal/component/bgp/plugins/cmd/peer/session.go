// Design: docs/architecture/api/commands.md — BGP peer session handlers
// Overview: peer.go — BGP peer lifecycle and introspection handlers

package peer

import (
	"fmt"
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:plugin-session-peer-ready", Handler: handlePeerSessionReady, AcceptsDestinationSession: true},
	)
}

// handlePeerSessionReady signals that a peer-specific API process has completed initialization.
//
// ctx.Sender names the reporter and the token identifies the peer-UP replay
// being completed. Only that reporter's share of the current session's live
// forward fence can be released; EOR publication has its own lifetime.
func handlePeerSessionReady(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	var initialReplay uint64
	if len(args) != 0 {
		if len(args) != 2 || args[0] != "session" {
			return nil, fmt.Errorf("plugin session ready expects session <initial-replay token>")
		}
		var err error
		initialReplay, err = strconv.ParseUint(args[1], 10, 64)
		if err != nil || initialReplay == 0 {
			return nil, fmt.Errorf("plugin session ready requires a nonzero decimal session token from the peer UP event")
		}
	}
	if !ctx.Sender.IsOperator() && initialReplay == 0 {
		return nil, fmt.Errorf("plugin session ready requires session <initial-replay token> from the peer UP event")
	}
	if ctx.Reactor() != nil && ctx.Peer != "" && ctx.Peer != "*" {
		inst := effectiveInstance(ctx)
		var readyErr error
		if inst == "" {
			readyErr = ctx.Reactor().SignalPeerAPIReady(ctx.Context(), ctx.Peer, ctx.Sender, initialReplay)
		} else if sc, ok := ctx.Reactor().(plugin.ReactorInstanceStartupCoordinator); ok {
			readyErr = sc.SignalPeerAPIReadyInInstance(ctx.Context(), inst, ctx.Peer, ctx.Sender, initialReplay)
		} else {
			readyErr = ctx.Reactor().SignalPeerAPIReady(ctx.Context(), ctx.Peer, ctx.Sender, initialReplay)
		}
		if readyErr != nil {
			return nil, opererr.Wrap(
				readyErr,
				"peer "+ctx.Peer+" readiness refused",
				"the BGP session rejected the plugin peer-ready acknowledgement",
				zeInstanceCommand(cmdBgpPeer, inst),
			)
		}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"api": "peer ready acknowledged",
		},
	}, nil
}
