// Design: docs/architecture/l2tp/bng-5-pppoe.md -- PPPoE CLI handlers
//
// Package pppoe registers engine-side RPC handlers that expose the PPPoE
// subsystem's observability surface to the CLI. Handlers reach the
// subsystem through pppoe.LookupService() rather than crossing a plugin pipe.
package cmd

import (
	"encoding/json"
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

	fixShowPPPoESession = "show pppoe session | limit id <id>"

	// valueKindSessionID types `| limit id` of `show pppoe session`.
	valueKindSessionID = "pppoe-session-id"
)

// The retired plural path, folded into bare `show pppoe session`. No node
// declares it: `show pppoe` declares the word as a retired spelling, and the
// dispatcher refuses it with the singular subject before any handler runs.
const retiredWordSessions = "sessions"

// The response payload keys that the column orders below name too.
const (
	keyInterface   = "interface"
	keyInterfaces  = "interfaces"
	keyMaxSessions = "max-sessions"
	// keySessions holds the text of retiredWordSessions and names something
	// else: the session count of an interface row, not a word an operator types.
	keySessions = "sessions"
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

// registerPPPoEDisplayMetadata declares what the dispatcher judges before a
// handler runs: the session ID kind, the default selector of
// `show pppoe session` (`show pppoe session 7` runs as `| limit id 7`), and the
// retired `show pppoe sessions`. `show pppoe statistics` is the `| statistics`
// view of `show pppoe`, which the dispatcher runs as that view.
func registerPPPoEDisplayMetadata() {
	command.RegisterValueKind(command.ValueKind{
		Name:    valueKindSessionID,
		Check:   checkSessionID,
		Noun:    "PPPoE session ID",
		Plural:  "PPPoE session IDs",
		Example: "1",
		Form: "A PPPoE session ID is a decimal number from 1 to 65535: RFC 2516 uses 0 " +
			"before a session ID is assigned, so 0 names no session",
	})
	command.RegisterRetiredSpellings([]string{cmdShowPPPoE}, command.RetiredSpelling{
		Pattern:     retiredWordSessions,
		Why:         "show pppoe session lists every session bare and answers one with | limit id <id>",
		Replacement: cmdShowPPPoESession,
	})
	command.RegisterDefaultSelector([]string{cmdShowPPPoESession}, command.SelectByKey(limitKeyID))

	command.RegisterChildBoundary(cmdShowPPPoE, nil)
	// `| statistics` is a view: it replaces the summary with the protocol
	// counters, so the dispatcher hands the command nothing typed after it.
	command.RegisterPipeFilters(
		[]string{cmdShowPPPoE},
		command.PipeFilter{
			Name:           pipeOpStatistics,
			Description:    "Show PPPoE protocol message counters",
			Argument:       command.ArgNone,
			ReplacesAnswer: true,
		},
	)
	command.RegisterPipeFilters(
		[]string{cmdShowPPPoESession},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow the PPPoE session list to one session by local session ID",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyID},
			KeyKinds:    map[string]string{limitKeyID: valueKindSessionID},
		},
	)

	command.RegisterShape([]string{cmdShowPPPoE}, command.ShapeDoc)
	// `show pppoe session` lists every session bare, and answers one under
	// `| limit id <id>`.
	command.RegisterShape([]string{cmdShowPPPoEInterfaces, cmdShowPPPoESession}, command.ShapeTab)

	command.RegisterColumns([]string{cmdShowPPPoE}, command.ColumnOrder{
		"session-count", "interface-count", "captured-at", "sessions-active", keyInterfaces,
	})
	command.RegisterColumns([]string{cmdShowPPPoEInterfaces}, command.ColumnOrder{
		"name", "ifindex", keySessions, keyMaxSessions, "service-names",
	})
	command.RegisterColumns([]string{cmdShowPPPoESession}, command.ColumnOrder{
		"sid", "state", "mac", keyInterface, "service-name",
		"ppp-interface", "unit", "interface-index", "created-at",
	})
}

func handleSummary(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	snap := svc.Snapshot()
	if command.HasPipeOperation(validated.PipeOperations(), pipeOpStatistics) {
		ifaces := make([]map[string]any, 0, len(snap.Interfaces))
		for i := range snap.Interfaces {
			ifaces = append(ifaces, map[string]any{
				keyInterface:   snap.Interfaces[i].Name,
				keySessions:    snap.Interfaces[i].SessionCount,
				keyMaxSessions: snap.Interfaces[i].MaxSessions,
			})
		}
		return jsonResponse("pppoe statistics", map[string]any{
			"sessions-active": snap.SessionCount,
			keyInterfaces:     ifaces,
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
	return jsonResponse("pppoe sessions", map[string]any{keySessions: out})
}

// handleSession answers `show pppoe session`: the session list bare, or one
// session narrowed through `| limit id <id>`. The dispatcher judged the ID by
// the pppoe-session-id kind before the handler runs, so the handler only
// converts it.
func handleSession(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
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
	sid, valid := parseSessionID(ids[0])
	if !valid {
		// An internal fault, never the operator's: every route
		// judges the value by the pppoe-session-id kind before this runs.
		// The operator still reads it, so its fix is the bare session list,
		// which never reaches the ID parser that refused the value.
		var problem, why textbuf.Buffer
		problem.Str("pppoe: session ID ").Quoted(ids[0]).
			Str(" passed the session ID check, but show pppoe session cannot read it")
		why.Str("this is a Ze defect: the ").Str(valueKindSessionID).
			Str(" check and the session lookup must accept the same IDs. ").
			Str("show pppoe session with no ID lists every session")
		return nil, opererr.New(problem.String(), why.String(), cmdShowPPPoESession)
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
			keySessions:     snap.Interfaces[i].SessionCount,
			keyMaxSessions:  snap.Interfaces[i].MaxSessions,
			"service-names": snap.Interfaces[i].ServiceNames,
		}
		out = append(out, entry)
	}
	return jsonResponse("pppoe interfaces", map[string]any{keyInterfaces: out})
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
		keyInterface:      s.IfName,
		"service-name":    s.ServiceName,
		"state":           state,
		"unit":            s.UnitNum,
		"ppp-interface":   s.Identity.InterfaceName,
		"interface-index": s.Identity.NativeIndex,
		"created-at":      s.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}

// checkSessionID is the pppoe-session-id kind's check: a decimal number from 1
// to 65535, answered without leading zeros. Bounded and safe for concurrent
// use.
func checkSessionID(value string) (string, command.ValueVerdict, string) {
	sid, valid := parseSessionID(value)
	if !valid {
		return "", command.ValueMalformed, ""
	}
	var tb textbuf.Buffer
	return tb.Uint16(sid).String(), command.ValueAccepted, ""
}

// parseSessionID is the one parse of a PPPoE session ID, shared by the kind's
// check and the handler's conversion of the value the check accepted. It
// accepts what strconv.ParseUint accepts in base 10 and 16 bits, which refuses
// a sign, a space and an empty value.
func parseSessionID(value string) (uint16, bool) {
	n, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return 0, false
	}
	// RFC 2516 Section 5.1: "The CODE field is set to 0x09 and the SESSION_ID
	// MUST be set to 0x0000." 0 is the value before the PADS assigns a session
	// ID, so it names no established session.
	if n == 0 {
		return 0, false
	}
	return uint16(n), true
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
