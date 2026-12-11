// Design: docs/architecture/l2tp/bng-5-pppoe.md -- PPPoE CLI handlers
//
// Package pppoe registers engine-side RPC handlers that expose the PPPoE
// subsystem's observability surface to the CLI. Handlers reach the
// subsystem through pppoe.LookupService() rather than crossing a plugin pipe.
package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	_ "github.com/ze-software/ze/internal/component/l2tp/pppoe/yang" // register ze-pppoe-api.yang
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	pipeOpLimit      = "limit"
	pipeOpStatistics = "statistics"
	limitKeyID       = "id"

	cmdShowPPPoE           = "show pppoe"
	cmdShowPPPoEInterfaces = "show pppoe interfaces"
	cmdShowPPPoESession    = "show pppoe session"

	fixShowPPPoEStatistics = "show pppoe | statistics"
	fixShowPPPoESession    = "show pppoe session | limit id <id>"
)

// The retired plural path, folded into bare `show pppoe session`. No node
// declares it: handleSummary meets the word after `show pppoe` and refuses it
// with the singular subject.
const (
	cmdShowPPPoESessions = "show pppoe sessions"
	retiredWordSessions  = "sessions"
)

var (
	errPppoeMissingSessionIDArgument  = errors.New("pppoe: missing session-id argument")
	errPppoeInvalidSessionID0Reserved = errors.New("pppoe: invalid session-id 0 (reserved by RFC 2516)")
)

// serviceAbsence explains a PPPoE command that found pppoe.LookupService nil.
// The hub always registers the subsystem, and a disabled one, or one naming
// no access interface, starts idle and publishes nothing; a commit that
// enables it starts discovery with no restart (pppoe.Subsystem startLocked,
// docs/guide/pppoe.md).
var serviceAbsence = pluginserver.SubsystemAbsence{
	Problem:       "pppoe: subsystem not running",
	Subject:       "PPPoE",
	StatusCommand: "show pppoe",
	NotRunningWhy: "PPPoE discovery runs only while pppoe enabled is true and the pppoe block names " +
		"at least one access interface. ze may also have refused the pppoe block (ze doctor names why), " +
		"or be stopping. Commit the change below; discovery starts without a restart",
	NotRunningFix: "set pppoe enabled true",
	Published:     func() bool { return pppoe.LookupService() != nil },
}

func init() {
	registerFleetSourcePPPoE()
	registerPPPoEDisplayMetadata()
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:pppoe-summary", Handler: handleSummary},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:pppoe-session", Handler: handleSession},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:pppoe-interfaces", Handler: handleInterfaces},
	)
}

func registerPPPoEDisplayMetadata() {
	command.RegisterChildBoundary(cmdShowPPPoE, nil)
	command.RegisterPipeFilters(
		[]string{cmdShowPPPoE},
		command.PipeFilter{
			Name:        pipeOpStatistics,
			Description: "Show PPPoE protocol message counters",
			Argument:    command.ArgNone,
		},
	)
	command.RegisterPipeFilters(
		[]string{cmdShowPPPoESession},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow the PPPoE session list to one session by local session ID",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyID},
		},
	)

	command.RegisterShape([]string{cmdShowPPPoE}, command.ShapeDoc)
	// `show pppoe session` lists every session bare, and answers one under
	// `| limit id <id>`.
	command.RegisterShape([]string{cmdShowPPPoEInterfaces, cmdShowPPPoESession}, command.ShapeTab)

	command.RegisterColumns([]string{cmdShowPPPoE}, command.ColumnOrder{
		"session-count", "interface-count", "captured-at", "sessions-active", "interfaces",
	})
	command.RegisterColumns([]string{cmdShowPPPoEInterfaces}, command.ColumnOrder{
		"name", "ifindex", "sessions", "max-sessions", "service-names",
	})
	command.RegisterColumns([]string{cmdShowPPPoESession}, command.ColumnOrder{
		"sid", "state", "mac", "interface", "service-name",
		"ppp-interface", "unit", "interface-index", "created-at",
	})
}

func handleSummary(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	if tokens := validated.Tokens(); len(tokens) > 0 {
		if tokens[0] == pipeOpStatistics {
			return plugin.OperatorErrorResponse(opererr.New(
				"show pppoe statistics was retired",
				"PPPoE protocol counters are now a pipe view on show pppoe",
				fixShowPPPoEStatistics,
			)), nil
		}
		if tokens[0] == retiredWordSessions {
			return plugin.OperatorErrorResponse(opererr.New(
				cmdShowPPPoESessions+" was retired",
				"show pppoe session lists every session bare and answers one with | limit id <id>",
				cmdShowPPPoESession,
			)), nil
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"unexpected positional arguments for show pppoe",
			"show pppoe takes no positional arguments; pipe to | statistics for counters",
			fixShowPPPoEStatistics,
		)), nil
	}
	snap := svc.Snapshot()
	if command.HasPipeOperation(validated.PipeOperations(), pipeOpStatistics) {
		ifaces := make([]map[string]any, 0, len(snap.Interfaces))
		for i := range snap.Interfaces {
			ifaces = append(ifaces, map[string]any{
				"interface":    snap.Interfaces[i].Name,
				"sessions":     snap.Interfaces[i].SessionCount,
				"max-sessions": snap.Interfaces[i].MaxSessions,
			})
		}
		return jsonResponse("pppoe statistics", map[string]any{
			"sessions-active": snap.SessionCount,
			"interfaces":      ifaces,
		})
	}
	payload := map[string]any{
		"session-count":   snap.SessionCount,
		"interface-count": snap.InterfaceCount,
		"captured-at":     snap.CapturedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
	return jsonResponse("pppoe summary", payload)
}

// listSessions answers bare `show pppoe session`: every live session from one
// snapshot, inside the named sessions envelope.
func listSessions(svc *pppoe.Subsystem) (*plugin.Response, error) {
	snap := svc.Snapshot()
	out := make([]map[string]any, 0, len(snap.Sessions))
	for i := range snap.Sessions {
		out = append(out, sessionJSON(&snap.Sessions[i]))
	}
	return jsonResponse("pppoe sessions", map[string]any{"sessions": out})
}

// handleSession answers `show pppoe session`: the session list bare, or one
// session narrowed through `| limit id <id>`.
func handleSession(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	if len(validated.Tokens()) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"unexpected positional arguments for show pppoe session",
			"narrow by session ID with | limit id <id>",
			fixShowPPPoESession,
		)), nil
	}
	ids := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyID)
	if len(ids) == 0 {
		return listSessions(svc)
	}
	if len(ids) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"pppoe: multiple session IDs supplied",
			"show pppoe session inspects one session at a time",
			fixShowPPPoESession,
		)), nil
	}
	sid, err := parseIDArg(ids[0])
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"pppoe: invalid session ID",
			"supply a decimal session ID between 1 and 65535",
			fixShowPPPoESession,
		)), nil
	}
	ss, ok := svc.LookupSession(sid)
	if !ok {
		var tb textbuf.Buffer
		return plugin.OperatorErrorResponse(opererr.New(
			tb.Str("pppoe: no session with sid=").Uint16(sid).String(),
			"no active PPPoE session matches this session ID",
			cmdShowPPPoESession,
		)), nil
	}
	return jsonResponse("pppoe session", sessionJSON(&ss))
}

func handleInterfaces(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	snap := svc.Snapshot()
	out := make([]map[string]any, 0, len(snap.Interfaces))
	for i := range snap.Interfaces {
		entry := map[string]any{
			"name":          snap.Interfaces[i].Name,
			"ifindex":       snap.Interfaces[i].IfIndex,
			"sessions":      snap.Interfaces[i].SessionCount,
			"max-sessions":  snap.Interfaces[i].MaxSessions,
			"service-names": snap.Interfaces[i].ServiceNames,
		}
		out = append(out, entry)
	}
	return jsonResponse("pppoe interfaces", map[string]any{"interfaces": out})
}

func sessionJSON(s *pppoe.SessionSnapshot) map[string]any {
	var state string
	switch s.State {
	case pppoe.StateDiscovery:
		state = "discovery"
	case pppoe.StateSession:
		state = "session"
	case pppoe.StateTeardown:
		state = "teardown"
	default:
		panic("BUG: unknown PPPoE session state")
	}
	return map[string]any{
		"sid":             s.SID,
		"mac":             s.MAC.String(),
		"interface":       s.IfName,
		"service-name":    s.ServiceName,
		"state":           state,
		"unit":            s.UnitNum,
		"ppp-interface":   s.Identity.InterfaceName,
		"interface-index": s.Identity.NativeIndex,
		"created-at":      s.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}

func parseIDArg(raw string) (uint16, error) {
	if raw == "" {
		return 0, errPppoeMissingSessionIDArgument
	}
	n, err := strconv.ParseUint(raw, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("pppoe: invalid session-id %q: %w", raw, err)
	}
	if n == 0 {
		return 0, errPppoeInvalidSessionID0Reserved
	}
	return uint16(n), nil
}

func jsonResponse(_ string, payload any) (*plugin.Response, error) {
	if m, ok := payload.(map[string]any); ok {
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(m)}, nil
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(data)}, nil
}
