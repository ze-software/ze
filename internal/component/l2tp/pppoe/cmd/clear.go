// Design: docs/architecture/l2tp/bng-5-pppoe.md -- operator PPPoE session clear handlers
// Related: ../clear.go -- Subsystem.ClearSessionByID, ClearSessionByUser, ClearSessionByAddress

package cmd

import (
	"context"
	"errors"
	"math"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	wirePPPoEClearID      = "ze-l2tp:pppoe-clear-session-id"
	wirePPPoEClearUser    = "ze-l2tp:pppoe-clear-session-user"
	wirePPPoEClearAddress = "ze-l2tp:pppoe-clear-session-address"
)

func contextOrBackground(ctx *plugindispatch.CommandContext) context.Context {
	if ctx != nil && ctx.Context() != nil {
		return ctx.Context()
	}
	return context.Background()
}

func parseClearAudit(validated command.ValidatedArgs) (l2tpevents.TerminateCause, string, *opererr.Error) {
	var cause l2tpevents.TerminateCause
	if causeText, ok := validated.Keyed("cause"); ok {
		n, err := strconv.ParseUint(causeText, 10, 64)
		if err != nil {
			return 0, "", opererr.Wrap(err,
				"pppoe: invalid clear cause "+strconv.Quote(causeText),
				"Cause must be a positive RFC 2866 Acct-Terminate-Cause number.",
				cmdShowPPPoESession,
			)
		}
		if n == 0 {
			return 0, "", opererr.New(
				"pppoe: invalid clear cause "+strconv.Quote(causeText),
				"Cause must be a positive RFC 2866 Acct-Terminate-Cause number.",
				cmdShowPPPoESession,
			)
		}
		if n > math.MaxUint32 {
			return 0, "", opererr.New(
				"pppoe: invalid clear cause "+strconv.Quote(causeText),
				"Cause must be a positive RFC 2866 Acct-Terminate-Cause number.",
				cmdShowPPPoESession,
			)
		}
		cause = l2tpevents.TerminateCause(n)
	}
	reason, _ := validated.Keyed("reason")
	return cause, reason, nil
}

func clearResponse(res pppoe.ClearResult) (*plugin.Response, error) {
	payload := map[string]any{
		"action":     "pppoe-session-teardown",
		"session-id": int(res.SID),
		keyInterface: res.Interface,
		"status":     "sent",
	}
	if res.Username != "" {
		payload["username"] = res.Username
	}
	if res.Address != "" {
		payload["address"] = res.Address
	}
	if res.Reason != "" {
		payload["reason"] = res.Reason
	}
	if res.Cause != 0 {
		payload["cause"] = uint32(res.Cause)
	}
	return jsonResponse("pppoe session clear", payload)
}

func operatorRefusal(err error) (*plugin.Response, error) {
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	return plugin.OperatorErrorResponse(opererr.Wrap(err,
		"pppoe: session clear failed",
		"The PPPoE session could not be disconnected cleanly.",
		cmdShowPPPoESession,
	)), nil
}

// handleClearSessionID serves `clear pppoe session id <sid> [interface <name>] [cause <code>] [reason <text>]`.
func handleClearSessionID(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	sidText, ok := validated.Value("session-id")
	if !ok {
		if toks := validated.PositionalTokens(); len(toks) > 0 {
			sidText = toks[0]
			ok = true
		}
	}
	if !ok {
		return operatorRefusal(opererr.New(
			"pppoe: session-id is required",
			"Specify the session ID to disconnect.",
			cmdShowPPPoESession,
		))
	}
	sid, valid := parseSessionID(sidText)
	if !valid {
		return operatorRefusal(opererr.New(
			"pppoe: invalid session-id "+strconv.Quote(sidText),
			"RFC 2516 reserves 0; provide a decimal session ID between 1 and 65534.",
			cmdShowPPPoESession,
		))
	}
	ifaceName, _ := validated.Keyed(keyInterface)
	cause, reason, auditErr := parseClearAudit(validated)
	if auditErr != nil {
		return plugin.OperatorErrorResponse(auditErr), nil
	}
	res, err := svc.ClearSessionByID(contextOrBackground(ctx), sid, ifaceName, cause, reason)
	if err != nil {
		return operatorRefusal(err)
	}
	return clearResponse(res)
}

// handleClearSessionUser serves `clear pppoe session user <username> [cause <code>] [reason <text>]`.
func handleClearSessionUser(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	username, ok := validated.Value("username")
	if !ok {
		if toks := validated.PositionalTokens(); len(toks) > 0 {
			username = toks[0]
			ok = true
		}
	}
	if !ok {
		return operatorRefusal(opererr.New(
			"pppoe: user name is required",
			"Provide a valid subscriber user name or clear by session ID.",
			cmdShowPPPoESession,
		))
	}
	if strings.HasPrefix(username, "-") {
		return operatorRefusal(opererr.New(
			"pppoe: invalid user name "+strconv.Quote(username),
			"Provide a valid subscriber user name or clear by session ID.",
			cmdShowPPPoESession,
		))
	}
	cause, reason, auditErr := parseClearAudit(validated)
	if auditErr != nil {
		return plugin.OperatorErrorResponse(auditErr), nil
	}
	res, err := svc.ClearSessionByUser(contextOrBackground(ctx), username, cause, reason)
	if err != nil {
		return operatorRefusal(err)
	}
	return clearResponse(res)
}

// handleClearSessionAddress serves `clear pppoe session address <ip> [cause <code>] [reason <text>]`.
func handleClearSessionAddress(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	addrText, ok := validated.Value("assigned-address")
	if !ok {
		if toks := validated.PositionalTokens(); len(toks) > 0 {
			addrText = toks[0]
			ok = true
		}
	}
	if !ok {
		return operatorRefusal(opererr.New(
			"pppoe: session address is required",
			"Provide an assigned IPv4 or delegated IPv6 address.",
			cmdShowPPPoESession,
		))
	}
	addr, err := netip.ParseAddr(addrText)
	if err != nil {
		return operatorRefusal(opererr.Wrap(err,
			"pppoe: invalid session address "+strconv.Quote(addrText),
			"Provide an assigned IPv4 or delegated IPv6 address.",
			cmdShowPPPoESession,
		))
	}
	cause, reason, auditErr := parseClearAudit(validated)
	if auditErr != nil {
		return plugin.OperatorErrorResponse(auditErr), nil
	}
	res, clearErr := svc.ClearSessionByAddress(contextOrBackground(ctx), addr, cause, reason)
	if clearErr != nil {
		return operatorRefusal(clearErr)
	}
	return clearResponse(res)
}
