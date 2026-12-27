// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- clear vpn ipsec sa handler
// Related: complete_peer.go -- Tab completion of the peer name

package cmd

import (
	"errors"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// responseKeyAction names the member of a clear-command response that says
// which clear was performed. It is not the `action` of an XFRM policy
// (show_dataplane.go), which says allow or block.
const responseKeyAction = "action"

func init() {
	command.RegisterFailures(
		[]string{cmdClearVPNIPsecSAAll, cmdClearVPNIPsecSAPeer},
		ipsecEngineNotRunningFailure,
	)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-ike:clear-vpn-ipsec-sa", Handler: handleClearIPsecSAAll},
		plugindispatch.RPCRegistration{WireMethod: "ze-ike:clear-vpn-ipsec-sa-peer", Handler: handleClearIPsecSAPeer, Complete: completeConfiguredPeers},
	)
}

// handleClearIPsecSAAll answers `clear vpn ipsec sa all`. The bare
// `clear vpn ipsec sa` reaches no handler: the dispatcher refuses it as a
// prefix, so every SA is terminated only when the operator types all.
func handleClearIPsecSAAll(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) != 0 {
		return &plugin.Response{Status: plugin.StatusError, Error: "clear vpn ipsec sa all: unexpected arguments; to clear one peer type clear vpn ipsec sa peer <name>"}, nil
	}
	count, err := engine.TerminateAllSAs()
	if errors.Is(err, engine.ErrEngineNotRunning) {
		return ipsecEngineNotRunningResponse(), nil
	}
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"clear vpn ipsec sa all failed",
			"the IKEv2 engine could not clear active security associations",
			fixShowVPNIPsecStatus,
		)), nil
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{responseKeyAction: "clear-all", "terminated": count},
	}, nil
}

// handleClearIPsecSAPeer answers `clear vpn ipsec sa peer <name>`, and the
// same command with the leaf keyword typed, `clear vpn ipsec sa peer name
// <name>`: the YANG leaf name carries the value either way.
func handleClearIPsecSAPeer(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	name, found := validated.Value(peerNameLeaf)
	if !found {
		return &plugin.Response{Status: plugin.StatusError, Error: "clear vpn ipsec sa peer: give exactly one peer name, as in clear vpn ipsec sa peer <name>"}, nil
	}
	// The value alone is one token and the keyword form two, so a third token
	// is a word this command does not take.
	if len(validated.Tokens()) > 2 {
		return &plugin.Response{Status: plugin.StatusError, Error: "clear vpn ipsec sa peer: unexpected words after the peer name; type clear vpn ipsec sa peer <name>"}, nil
	}
	if name == "" {
		return &plugin.Response{Status: plugin.StatusError, Error: "clear vpn ipsec sa peer: name must be 1-255 characters"}, nil
	}
	if len(name) > 255 {
		return &plugin.Response{Status: plugin.StatusError, Error: "clear vpn ipsec sa peer: name must be 1-255 characters"}, nil
	}
	terminated, err := engine.TerminatePeerSA(name)
	if errors.Is(err, engine.ErrEngineNotRunning) {
		return ipsecEngineNotRunningResponse(), nil
	}
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"clear vpn ipsec sa peer failed",
			"the IKEv2 engine could not clear the peer security association",
			fixShowVPNIPsecStatus,
		)), nil
	}
	if !terminated {
		return plugin.OperatorErrorResponse(opererr.New(
			"clear vpn ipsec sa peer: peer not found: "+name,
			"no active IPsec peer has that name, so no SA was cleared; show vpn ipsec lists the peers",
			cmdShowVPNIPsec)), nil
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{responseKeyAction: "clear-peer", "peer": name},
	}, nil
}
