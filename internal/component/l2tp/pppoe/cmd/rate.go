// Design: docs/architecture/l2tp/bng-5-pppoe.md -- synchronous local PPPoE policer rate RPC
// Related: ../rate_transaction.go -- Subsystem.ExecuteRateTransaction

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdRequestPPPoERate  = "request pppoe rate"
	wirePPPoERate        = "ze-l2tp:pppoe-rate"
	leafPPPoETransaction = "transaction"
	leafPPPoESource      = "source"
)

// handleRate serves the hidden `request pppoe rate transaction <json>` RPC for
// VPP PPPoE subscriber rate changes.
func handleRate(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	transaction, found := validated.Keyed(leafPPPoETransaction)
	if !found {
		fault := opererr.New(
			cmdRequestPPPoERate+" was given no transaction",
			"The command runs one JSON rate transaction after the keyword transaction.",
			cmdRequestPPPoERate+" transaction <json>",
		)
		return plugin.OperatorErrorResponse(fault), nil
	}
	result, err := svc.ExecuteRateTransaction([]string{leafPPPoETransaction, transaction}, resolvedRatePeer(ctx, validated))
	if err != nil {
		refusal := opererr.Wrap(
			err,
			"PPPoE subscriber rate change failed",
			"The requested change was not confirmed by the PPPoE data plane",
			cmdShowPPPoESession,
		)
		return plugin.OperatorErrorResponse(refusal), nil
	}
	return jsonResponse("pppoe rate", result)
}

func resolvedRatePeer(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) string {
	if ctx != nil {
		if peer := ctx.PeerSelector(); peer != "" {
			if peer != "*" {
				return peer
			}
		}
	}
	if source, hasSource := validated.Keyed(leafPPPoESource); hasSource {
		return source
	}
	return ""
}
