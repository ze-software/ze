// Design: docs/architecture/diagnostics/packet-capture.md -- control-plane capture display

package cmd

import (
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func handleShowCapture(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	protocol, named := validated.Keyed("protocol")
	if !named {
		// A bare protocol selects the same capture. A peer named "bgp" or
		// "l2tp" has already been consumed by its keyword.
		for _, word := range validated.PositionalTokens() {
			if captureProtocols[word] {
				protocol = word
				break
			}
		}
	}
	peerFilter := capturePeerFilter(validated.PipeOperations())
	var tunnelIDFilter uint16
	if value, ok := validated.Keyed("tunnel-id"); ok {
		if n, err := strconv.ParseUint(value, 10, 16); err == nil {
			tunnelIDFilter = uint16(n)
		}
	}
	limit, _, refusal := captureFirstCount(validated.PipeOperations(), cmdShowCapture)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}

	result := map[string]any{}

	// The l2tp branch lives in capture_l2tp.go (//go:build ze_l2tp) with a
	// not-in-this-build stub counterpart, so this always-on dispatcher never
	// imports the gated l2tp package.
	captureL2TPInto(result, protocol, limit, tunnelIDFilter, peerFilter)

	if protocol == "" || protocol == capBGP {
		reactor, _, noBGP := plugindispatch.RequireBGP(ctx, noBGPToCapture)
		if noBGP == nil {
			if cp, ok := reactor.(plugin.BGPCaptureProvider); ok {
				entries := cp.BGPCaptureSnapshot(limit, peerFilter)
				if entries != nil {
					result["bgp"] = entries
					result["bgp-count"] = len(entries)
				} else {
					result["bgp"] = "capture not enabled"
				}
			}
		} else if protocol == capBGP {
			result["bgp"] = noBGP.Error()
		}
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(result)}, nil
}
