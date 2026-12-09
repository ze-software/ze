// Design: docs/architecture/bfd.md -- BFD CLI handlers
//
// Package bfd registers engine-side RPC handlers that expose the BFD
// plugin's observability surface to the CLI. Unlike the bgp-rib or
// sysrib proxies that hop through ForwardToPlugin, BFD is an
// in-process plugin and publishes its api.Service via
// internal/component/bfd/api. The handlers call GetService() directly
// and format the response; the plugin process boundary does not
// apply.
//
// Two package-level schemas register via init():
//
//   - internal/component/bfd/yang (ze-bfd-api.yang) -- RPC definitions
//   - internal/component/bfd/yang (ze-bfd-cmd.yang) -- CLI tree
//
// Both are imported here so a blank import of this package wires the
// CLI surface completely without touching the core dispatcher.
package cmd

import (
	"net/netip"
	"strings"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	_ "github.com/ze-software/ze/internal/component/bfd/yang" // register ze-bfd-cmd.yang + ze-bfd-api.yang
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdShowBFDProfile = "show bfd profile"
	pipeOpLimit       = "limit"
	limitKeyName      = "name"
	fixShowBFDProfile = "show bfd profile | limit name <name>"
)

func bfdServiceUnavailableResponse() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"bfd: plugin not loaded",
		"the BFD service has not published its runtime API",
		"ze show doctor",
	))
}

func init() {
	command.RegisterPipeFilters([]string{cmdShowBFDProfile}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow BFD profiles by profile name",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyName},
	})

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-bfd:show-sessions",
			Handler:    handleShowSessions,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-bfd:show-session",
			Handler:    handleShowSession,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-bfd:show-profile",
			Handler:    handleShowProfile,
		},
	)
}

// handleShowSessions returns every live session as a JSON array.
// Called via `ze show bfd sessions` or the interactive CLI
// `show bfd sessions`.
func handleShowSessions(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := bfdapi.GetService()
	if svc == nil {
		return bfdServiceUnavailableResponse(), nil
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Slice[bfdapi.SessionState](svc.Snapshot())}, nil
}

// handleShowSession returns one session matched by peer address.
// Called via `show bfd session address <peer>`.
func handleShowSession(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	peer := ""
	if ctx != nil {
		peer = ctx.Selector("address")
	}
	if peer == "" {
		for _, a := range args {
			if a == "" {
				continue
			}
			if strings.HasPrefix(a, "-") {
				continue
			}
			peer = a
			break
		}
	}
	if peer == "" {
		return plugin.OperatorErrorResponse(opererr.New(
			"bfd: missing peer address",
			"show bfd session requires the peer IP address",
			"show bfd session address <peer>",
		)), nil
	}
	if _, err := netip.ParseAddr(peer); err != nil {
		//nolint:nilerr // false positive: the refusal is the answer, carried in the Response; the handler did not fail
		return plugin.OperatorErrorResponse(opererr.New(
			"bfd: invalid peer address "+peer+": "+err.Error(),
			"peer must be a valid IPv4 or IPv6 address",
			"show bfd session address <peer>",
		)), nil
	}
	svc := bfdapi.GetService()
	if svc == nil {
		return bfdServiceUnavailableResponse(), nil
	}
	session, ok := svc.SessionDetail(peer)
	if !ok {
		return plugin.OperatorErrorResponse(opererr.New(
			"bfd: no session for peer "+peer,
			"no active BFD session matches that peer address",
			"show bfd sessions",
		)), nil
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: session}, nil
}

// handleShowProfile returns the set of configured profiles. Bare
// `show bfd profile` returns every profile; `show bfd profile | limit name <name>`
// filters to one entry. An unknown profile returns an error so operators see
// a clear "not found" message.
func handleShowProfile(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"bfd: unexpected argument on show bfd profile",
			"narrow BFD profiles through the limit pipe operation",
			fixShowBFDProfile,
		)), nil
	}
	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyName)
	if len(names) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"bfd: multiple limit name filters are not supported",
			"show bfd profile narrows to one profile name at a time",
			fixShowBFDProfile,
		)), nil
	}
	svc := bfdapi.GetService()
	if svc == nil {
		return bfdServiceUnavailableResponse(), nil
	}
	profiles := svc.Profiles()
	if len(names) == 1 {
		wanted := names[0]
		for i := range profiles {
			if profiles[i].Name == wanted {
				return &plugin.Response{Status: plugin.StatusDone, Data: profiles[i]}, nil
			}
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"bfd: no profile named "+wanted,
			"no configured BFD profile carries that name",
			cmdShowBFDProfile,
		)), nil
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Slice[bfdapi.ProfileState](profiles)}, nil
}
