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
	cmdShowBFD             = "show bfd"
	cmdShowBFDProfile      = "show bfd profile"
	pipeOpLimit            = "limit"
	pipeOpStatus           = "status"
	pipeOpSummary          = "summary"
	limitKeyAddress        = "address"
	limitKeyName           = "name"
	fieldSessions          = "sessions"
	fieldProfiles          = "profiles"
	fieldPeer              = "peer"
	fieldState             = "state"
	fieldMode              = "mode"
	fieldVRF               = "vrf"
	fieldDiag              = "diag"
	fieldInterface         = "interface"
	fieldProfile           = "profile"
	fieldDetectMultiplier  = "detect-multiplier"
	fieldTxInterval        = "tx-interval"
	fieldRxInterval        = "rx-interval"
	fieldDetectionInterval = "detection-interval"
	fieldCount             = "count"
	fixShowBFDLimitAddress = "show bfd | limit address <peer>"
	fixShowBFDProfile      = "show bfd profile | limit name <name>"
)

type showBFDView uint8

const (
	showBFDViewDefault showBFDView = iota
	showBFDViewStatus
	showBFDViewSummary
)

func bfdServiceUnavailableResponse() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"bfd: plugin not loaded",
		"the BFD service has not published its runtime API",
		"ze show doctor",
	))
}

func init() {
	// Confine `show bfd` pipes, shape, columns, and address-fields so sibling
	// subcommands (`show bfd profile`) never inherit parent declarations via
	// longest-prefix lookup.
	command.RegisterChildBoundary(cmdShowBFD, nil)

	command.RegisterShape([]string{cmdShowBFD}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowBFD},
		command.ColumnOrder{
			fieldPeer, fieldState, fieldMode, fieldVRF, fieldDiag,
			fieldDetectMultiplier, fieldTxInterval, fieldRxInterval, fieldDetectionInterval,
			"tx-packets", "rx-packets", "local-discriminator", "remote-discriminator", "refcount",
		},
	)
	command.RegisterAddressFields([]string{cmdShowBFD}, fieldPeer)
	command.RegisterPipeFilters([]string{cmdShowBFD},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow BFD sessions by peer address",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyAddress},
		},
		command.PipeFilter{
			Name:        pipeOpStatus,
			Description: "Show BFD session operational status summary",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpSummary,
			Description: "Show compact one-line summary per BFD session",
			Argument:    command.ArgNone,
		},
	)

	command.RegisterShape([]string{cmdShowBFDProfile}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowBFDProfile},
		command.ColumnOrder{
			limitKeyName, fieldDetectMultiplier, "desired-min-tx-us", "required-min-rx-us", "passive",
		},
	)
	command.RegisterAddressFields([]string{cmdShowBFDProfile})
	command.RegisterPipeFilters([]string{cmdShowBFDProfile}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow BFD profiles by profile name",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyName},
	})

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-bfd:show-bfd",
			Handler:    handleShowBFD,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-bfd:show-profile",
			Handler:    handleShowProfile,
		},
	)
}

// handleShowBFD serves `show bfd`, narrowing server-side when
// `| limit address <peer>` is present and projecting views for `| status`
// and `| summary`. Bare `show bfd` returns a named `{"sessions": [...]}`
// envelope; stray positional tokens are refused with pipe guidance.
func handleShowBFD(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	tokens := validated.Tokens()
	if len(tokens) > 0 {
		return refuseShowBFDPositional(tokens[0]), nil
	}
	ops := validated.PipeOperations()
	addresses := command.PipeKeyValues(ops, pipeOpLimit, limitKeyAddress)
	if len(addresses) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"bfd: multiple limit address filters are not supported",
			"show bfd narrows to one peer address at a time",
			fixShowBFDLimitAddress,
		)), nil
	}

	view, viewErr := selectShowBFDView(ops)
	if viewErr != nil {
		return plugin.OperatorErrorResponse(viewErr), nil //nolint:nilerr // operational error in Response
	}

	var sessions []bfdapi.SessionState
	if len(addresses) == 1 {
		peer := addresses[0]
		if _, err := netip.ParseAddr(peer); err != nil {
			//nolint:nilerr // false positive: the refusal is the answer, carried in the Response; the handler did not fail
			return plugin.OperatorErrorResponse(opererr.New(
				"bfd: invalid peer address "+peer+": "+err.Error(),
				"peer must be a valid IPv4 or IPv6 address",
				fixShowBFDLimitAddress,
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
				cmdShowBFD,
			)), nil
		}
		sessions = []bfdapi.SessionState{session}
	} else {
		svc := bfdapi.GetService()
		if svc == nil {
			return bfdServiceUnavailableResponse(), nil
		}
		sessions = svc.Snapshot()
		if sessions == nil {
			sessions = []bfdapi.SessionState{}
		}
	}

	switch view {
	case showBFDViewStatus:
		return formatShowBFDStatus(sessions), nil
	case showBFDViewSummary:
		return formatShowBFDSummary(sessions), nil
	case showBFDViewDefault:
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldSessions: sessions},
		}, nil
	default:
		panic("BUG: bfd/cmd: unknown show bfd view")
	}
}

func selectShowBFDView(ops []command.PipeOperation) (showBFDView, *opererr.Error) {
	view := showBFDViewDefault
	count := 0
	if command.HasPipeOperation(ops, pipeOpStatus) {
		view = showBFDViewStatus
		count++
	}
	if command.HasPipeOperation(ops, pipeOpSummary) {
		view = showBFDViewSummary
		count++
	}
	if count > 1 {
		return showBFDViewDefault, opererr.New(
			"show bfd: combine at most one view pipe",
			"only one of | status or | summary can shape the answer at a time",
			"show bfd | status",
		)
	}
	return view, nil
}

func refuseShowBFDPositional(tok string) *plugin.Response {
	switch strings.ToLower(tok) {
	case fieldSessions:
		return plugin.OperatorErrorResponse(opererr.New(
			`show bfd: unexpected positional argument "sessions"`,
			"show bfd sessions was retired; bare show bfd lists all BFD sessions",
			cmdShowBFD,
		))
	case "session":
		return plugin.OperatorErrorResponse(opererr.New(
			`show bfd: unexpected positional argument "session"`,
			"show bfd session address was retired; narrow to one peer with | limit address <peer>",
			fixShowBFDLimitAddress,
		))
	case limitKeyAddress:
		return plugin.OperatorErrorResponse(opererr.New(
			`show bfd: unexpected positional argument "address"`,
			"narrow to one peer with | limit address <peer>",
			fixShowBFDLimitAddress,
		))
	default:
		return plugin.OperatorErrorResponse(opererr.New(
			"show bfd: unexpected positional argument",
			"narrow BFD sessions with | limit address <peer>, or select a view with | status or | summary",
			fixShowBFDLimitAddress,
		))
	}
}

func formatShowBFDStatus(sessions []bfdapi.SessionState) *plugin.Response {
	rows := make([]map[string]any, 0, len(sessions))
	up := 0
	down := 0
	initState := 0
	adminDown := 0
	for i := range sessions {
		switch strings.ToLower(sessions[i].State) {
		case "up":
			up++
		case "init":
			initState++
		case "admin-down":
			adminDown++
		default:
			down++
		}
		row := map[string]any{
			fieldPeer:  sessions[i].Peer,
			fieldState: sessions[i].State,
			fieldMode:  sessions[i].Mode,
			fieldVRF:   sessions[i].VRF,
			fieldDiag:  sessions[i].Diag,
		}
		if sessions[i].Interface != "" {
			row[fieldInterface] = sessions[i].Interface
		}
		if sessions[i].Profile != "" {
			row[fieldProfile] = sessions[i].Profile
		}
		rows = append(rows, row)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldSessions: rows,
			"total":       len(rows),
			"up":          up,
			"init":        initState,
			"down":        down,
			"admin-down":  adminDown,
		},
	}
}

func formatShowBFDSummary(sessions []bfdapi.SessionState) *plugin.Response {
	rows := make([]map[string]any, 0, len(sessions))
	for i := range sessions {
		row := map[string]any{
			fieldPeer:              sessions[i].Peer,
			fieldState:             sessions[i].State,
			fieldMode:              sessions[i].Mode,
			fieldVRF:               sessions[i].VRF,
			fieldDetectMultiplier:  sessions[i].DetectMult,
			fieldTxInterval:        sessions[i].TxInterval,
			fieldRxInterval:        sessions[i].RxInterval,
			fieldDetectionInterval: sessions[i].DetectionInterval,
		}
		if sessions[i].Profile != "" {
			row[fieldProfile] = sessions[i].Profile
		}
		rows = append(rows, row)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldSessions: rows,
			fieldCount:    len(rows),
		},
	}
}

// handleShowProfile returns the set of configured profiles. Bare
// `show bfd profile` returns a named `{"profiles": [...]}` envelope;
// `show bfd profile | limit name <name>` filters to one entry. An unknown
// profile returns an error so operators see a clear "not found" message.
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
	if profiles == nil {
		profiles = []bfdapi.ProfileState{}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldProfiles: profiles},
	}, nil
}
