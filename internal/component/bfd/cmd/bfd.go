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
	"slices"
	"strings"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	_ "github.com/ze-software/ze/internal/component/bfd/yang" // register ze-bfd-cmd.yang + ze-bfd-api.yang
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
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

	// fillShowBFDLimitAddress is the replacement of a retired spelling whose
	// <address> placeholder the dispatcher fills with the accepted address.
	fillShowBFDLimitAddress = "show bfd | limit address <address>"
	whyBFDSessionRetired    = "show bfd session address was retired: narrow to one peer with | limit address <peer>"
	whyBFDAddressRetired    = "show bfd address was retired: narrow to one peer with | limit address <peer>"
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
			KeyKinds:    map[string]string{limitKeyAddress: command.ValueKindIPAddress},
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
	// One word after `show bfd` is a peer address; the retired `sessions`,
	// `session address <peer>` and `address <peer>` spellings keep their hints.
	// The dispatcher judges both (docs/architecture/api/commands.md,
	// "Per-command declarations"), so no handler reads a positional word.
	command.RegisterDefaultSelector([]string{cmdShowBFD}, command.SelectByKey(limitKeyAddress))
	command.RegisterRetiredSpellings([]string{cmdShowBFD},
		command.RetiredSpelling{Pattern: fieldSessions, Why: "show bfd sessions was retired: bare show bfd lists all BFD sessions", Replacement: cmdShowBFD},
		command.RetiredSpelling{Pattern: "session", Why: whyBFDSessionRetired, Replacement: fixShowBFDLimitAddress},
		command.RetiredSpelling{Pattern: "session address", Why: whyBFDSessionRetired, Replacement: fixShowBFDLimitAddress},
		command.RetiredSpelling{Pattern: "session address <address>", Why: whyBFDSessionRetired, Replacement: fillShowBFDLimitAddress},
		command.RetiredSpelling{Pattern: "session address *", Why: whyBFDSessionRetired, Replacement: fixShowBFDLimitAddress},
		command.RetiredSpelling{Pattern: limitKeyAddress, Why: whyBFDAddressRetired, Replacement: fixShowBFDLimitAddress},
		command.RetiredSpelling{Pattern: "address <address>", Why: whyBFDAddressRetired, Replacement: fillShowBFDLimitAddress},
		command.RetiredSpelling{Pattern: "address *", Why: whyBFDAddressRetired, Replacement: fixShowBFDLimitAddress},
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
		KeyKinds:    map[string]string{limitKeyName: command.ValueKindName},
	})
	command.RegisterDefaultSelector([]string{cmdShowBFDProfile}, command.SelectByKey(limitKeyName))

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
// envelope. The dispatcher judges every word typed after the command
// (command.CanonicalLine) and the address by its ip-address kind, so no
// positional word reaches this handler.
func handleShowBFD(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	ops := validated.PipeOperations()
	addresses := command.PipeKeyValues(ops, pipeOpLimit, limitKeyAddress)
	if len(addresses) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"bfd: multiple limit address filters are not supported",
			"show bfd narrows to one peer address at a time",
			fixShowBFDLimitAddress,
		)), nil
	}

	view, viewFault := selectShowBFDView(ops)
	if viewFault != nil {
		return plugin.OperatorErrorResponse(viewFault), nil //nolint:nilerr // internal fault in Response
	}

	var sessions []bfdapi.SessionState
	if len(addresses) == 1 {
		peer := addresses[0]
		// refuse-by-default: guards SessionDetail -- the ip-address kind accepted this value at dispatch, so a value it cannot parse means the kind and this handler disagree, a Ze defect answered as one rather than looked up.
		if _, err := netip.ParseAddr(peer); err != nil {
			//nolint:nilerr // false positive: the disagreement is the answer, carried in the Response; the handler did not fail
			return plugin.OperatorErrorResponse(opererr.New(
				"show bfd cannot read the accepted | limit address value "+peer,
				"The dispatcher accepts this value as an IP address, and this handler reads it as none, so the command and its declaration disagree.",
				`show command help "show bfd"`,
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

// selectShowBFDView answers the view ops select. The dispatcher's partition
// hands the command one view at most: `| status` and `| summary` each replace
// the answer, so a view typed after another runs as the catalog's generic
// over the first view's answer and never reaches this handler. Both views
// handed anyway are a fault between the dispatcher and this handler, answered
// as one (command.TwoViewsFault) rather than with one view dropped.
func selectShowBFDView(ops []command.PipeOperation) (showBFDView, *opererr.Error) {
	wantStatus := command.HasPipeOperation(ops, pipeOpStatus)
	wantSummary := command.HasPipeOperation(ops, pipeOpSummary)
	if wantStatus {
		if wantSummary {
			return showBFDViewDefault, command.TwoViewsFault(cmdShowBFD, pipeOpStatus, pipeOpSummary)
		}
		return showBFDViewStatus, nil
	}
	if wantSummary {
		return showBFDViewSummary, nil
	}
	return showBFDViewDefault, nil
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
// `show bfd profile | limit name <name>` filters to one entry, and one word
// after the command is that name (the dispatcher's default selector). An
// unknown profile is refused, listing the configured profile names, so an
// unknown name never answers an empty table.
func handleShowProfile(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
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
		return plugin.OperatorErrorResponse(unknownProfile(wanted, profiles)), nil
	}
	if profiles == nil {
		profiles = []bfdapi.ProfileState{}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldProfiles: profiles},
	}, nil
}

// unknownProfile refuses a profile name no configured profile carries, listing
// the names the configured profiles carry.
func unknownProfile(name string, profiles []bfdapi.ProfileState) *opererr.Error {
	held := make([]string, 0, len(profiles))
	for i := range profiles {
		held = append(held, profiles[i].Name)
	}
	slices.Sort(held)
	var why textbuf.Buffer
	if len(held) == 0 {
		why.Str("no BFD profile is configured")
	} else {
		why.Str("the configured BFD profiles are ").Join(held, ", ")
	}
	return opererr.New("bfd: no profile named "+name, why.String(), cmdShowBFDProfile)
}
