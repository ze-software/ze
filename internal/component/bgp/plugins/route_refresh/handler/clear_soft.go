// Design: docs/architecture/api/commands.md — BGP soft clear handler
// Overview: ../register.go — bgp-route-refresh SDK plugin registration
// Related: refresh.go — BGP route refresh handlers

package handler

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/selector"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-clear-soft", Handler: handleBgpPeerClearSoft, RequiresSelector: true},
	)
}

// handleBgpPeerClearSoft performs a soft clear by sending ROUTE-REFRESH
// for all negotiated families of the specified peer.
// RFC 2918 Section 4: soft reset via route refresh.
func handleBgpPeerClearSoft(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}

	// Accepts an address OR a configured peer name; the wildcard is refused,
	// since a soft clear targets a single session.
	addr, errResp, err := plugindispatch.ResolveSinglePeer(ctx, "clear soft")
	if err != nil {
		return errResp, err
	}

	families, err := r.SoftClearPeer(selector.Addr(addr), ctx.Sender)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("soft clear failed: %v", err),
		}, fmt.Errorf("soft clear peer %s: %w", addr, err)
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"peer":               addr.String(),
			"action":             "soft-clear",
			"families-refreshed": families,
		},
	}, nil
}
