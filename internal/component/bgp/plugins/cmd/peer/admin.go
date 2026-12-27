// Design: docs/architecture/api/commands.md — BGP peer lifecycle and introspection handlers
// Related: peer.go — registration and the teardown handler beside these
// RFC: standards/rfc/short/rfc9003.md -- Section 2, Shutdown Communication

package peer

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// isCeaseShutdownSubcode reports whether code and subcode carry an RFC 9003
// Shutdown Communication (Cease Administrative Shutdown or Administrative
// Reset).
//
// RFC 9003 Section 2: "The Error Subcode value MUST be one of the following
// values: 2 ("Administrative Shutdown") or 4 ("Administrative Reset")."
func isCeaseShutdownSubcode(code message.NotifyErrorCode, subcode uint8) bool {
	if code != message.NotifyCease {
		return false
	}
	if subcode == message.NotifyCeaseAdminShutdown {
		return true
	}
	return subcode == message.NotifyCeaseAdminReset
}

// buildValidatedShutdownData builds and validates the NOTIFICATION Data field
// for an operator-supplied message under the single RFC 9003 length (0..128
// octets) and UTF-8 contract shared by request peer teardown, request peer
// notify, and request peer disable.
//
// RFC 9003 Section 2: "The Shutdown Communication field MUST be encoded using UTF-8"
// RFC 9003 Section 2: "UTF-8 'Shortest Form' encoding is REQUIRED"
// RFC 9003 Section 3: "Otherwise, a Shutdown Communication MAY be sent, but it SHOULD NOT be longer than 128 octets."
func buildValidatedShutdownData(code message.NotifyErrorCode, subcode uint8, text string) ([]byte, error) {
	return message.BuildTeardownData(code, subcode, text)
}

// shutdownCommunicationRefusal builds the shared operator error refusal when
// NOTIFICATION text or an RFC 9003 Shutdown Communication is rejected before
// closing the session. Both request peer teardown and request peer notify
// return this exact refusal for invalid Shutdown Communication inputs.
func shutdownCommunicationRefusal(code message.NotifyErrorCode, subcode uint8, cause error) (*plugin.Response, error) {
	fix := "Retype the NOTIFICATION text as valid UTF-8 within 4075 octets"
	if isCeaseShutdownSubcode(code, subcode) {
		fix = "Retype the Shutdown Communication as valid UTF-8 within 128 octets"
	}
	fault := opererr.Wrap(
		cause,
		"NOTIFICATION text refused; the session stays up",
		"Ze refuses to truncate or rewrite NOTIFICATION text on the wire",
		fix,
	)
	return plugin.OperatorErrorResponse(fault), fault
}

// The leaves of teardown and disable (ze-peer-cmd.yang). message carries
// ze:rest-of-line, so it holds every word after the grammar in front of it,
// and no word in it is read as a keyword (command.ValidateArgs).
const (
	leafCeaseSubcode    = "cease-subcode"
	leafShutdownMessage = "message"
)

// shutdownMessage answers the Shutdown Communication the operator typed: the
// message leaf, or "" when no word was typed for it, which each caller sends
// as the communication its subcode names.
func shutdownMessage(validated command.ValidatedArgs) string {
	text, typed := validated.Keyed(leafShutdownMessage)
	if typed {
		return text
	}
	return ""
}

// handlePeerDisable handles "request peer <sel> disable [message]": the peer is
// held administratively down until "request peer <sel> enable". The message
// leaf is every word after the verb, joined by one space, as teardown's is.
func handlePeerDisable(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if _, errResp, err := plugindispatch.RequireBGP(ctx, noBGPToChange); err != nil {
		return errResp, err
	}
	addr, errResp, err := resolveSinglePeerInInstance(ctx, "disable")
	if err != nil {
		return errResp, err
	}

	shutdownMsg := shutdownMessage(validated)
	// RFC 9003 Section 2: "The Shutdown Communication field MUST be encoded using UTF-8"
	wireData, err := buildValidatedShutdownData(message.NotifyCease, message.NotifyCeaseAdminShutdown, shutdownMsg)
	if err != nil {
		return shutdownCommunicationRefusal(message.NotifyCease, message.NotifyCeaseAdminShutdown, err)
	}
	inst := effectiveInstance(ctx)
	if inst == "" {
		err = ctx.Reactor().DisablePeer(addr, shutdownMsg)
	} else {
		ctrl, ctrlResp, ctrlErr := instanceController(ctx.Reactor(), inst)
		if ctrlErr != nil {
			return ctrlResp, ctrlErr
		}
		err = ctrl.DisablePeerInInstance(inst, addr, shutdownMsg)
	}
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("disable failed: %v", err),
		}, fmt.Errorf("disable peer %s: %w", addr, err)
	}

	resp := map[string]any{fieldPeer: addr.String(), "admin-state": "down"}
	if shutdownMsg != "" {
		// RFC 9003 Section 2: the communication is carried in the Cease
		// "Administrative Shutdown". The answer echoes the validated text sent on the wire.
		if len(wireData) > 1 {
			if wireData[0] > 0 {
				resp["shutdown-message"] = string(wireData[1:])
			}
		}
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(resp)}, nil
}

// handlePeerEnable handles "request peer <sel> enable": an administrative hold
// is released and the peer connects straight away. It takes no argument.
func handlePeerEnable(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if _, errResp, err := plugindispatch.RequireBGP(ctx, noBGPToChange); err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)
	if extra := validated.Tokens(); len(extra) > 0 {
		var tb textbuf.Buffer
		reason := tb.Str("enable takes no argument, got '").Str(textbuf.Join(extra, " ")).
			Str("': run '").Str(instanceCommand("request peer <selector> enable", inst)).Str("'").String()
		return &plugin.Response{Status: plugin.StatusError, Error: reason}, errEnableTakesNoArgument
	}
	addr, errResp, err := resolveSinglePeerInInstance(ctx, "enable")
	if err != nil {
		return errResp, err
	}
	if inst == "" {
		err = ctx.Reactor().EnablePeer(addr)
	} else {
		ctrl, ctrlResp, ctrlErr := instanceController(ctx.Reactor(), inst)
		if ctrlErr != nil {
			return ctrlResp, ctrlErr
		}
		err = ctrl.EnablePeerInInstance(inst, addr)
	}
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("enable failed: %v", err),
		}, fmt.Errorf("enable peer %s: %w", addr, err)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldPeer: addr.String(), "admin-state": "up"},
	}, nil
}
