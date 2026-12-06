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
	"strings"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"

	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/l2tp/pppoe/yang" // register ze-pppoe-api.yang
)

var (
	errPppoeMissingSessionIdArgument  = errors.New("pppoe: missing session-id argument")
	errPppoeInvalidSessionId0Reserved = errors.New("pppoe: invalid session-id 0 (reserved by RFC 2516)")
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
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:pppoe-summary", Handler: handleSummary},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:pppoe-sessions", Handler: handleSessions},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:pppoe-session", Handler: handleSession},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:pppoe-statistics", Handler: handleStatistics},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:pppoe-interfaces", Handler: handleInterfaces},
	)
}

func handleSummary(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	snap := svc.Snapshot()
	payload := map[string]any{
		"session-count":   snap.SessionCount,
		"interface-count": snap.InterfaceCount,
		"captured-at":     snap.CapturedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
	return jsonResponse("pppoe summary", payload)
}

func handleSessions(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	snap := svc.Snapshot()
	out := make([]map[string]any, 0, len(snap.Sessions))
	for i := range snap.Sessions {
		out = append(out, sessionJSON(&snap.Sessions[i]))
	}
	return jsonResponse("pppoe sessions", out)
}

func handleSession(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	sid, err := parseIDArg(args)
	if err != nil {
		return errResponse(err), nil
	}
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	ss, ok := svc.LookupSession(sid)
	if !ok {
		return errResponse(fmt.Errorf("pppoe: no session with sid=%d", sid)), nil
	}
	return jsonResponse("pppoe session", sessionJSON(&ss))
}

func handleStatistics(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := pppoe.LookupService()
	if svc == nil {
		return serviceAbsence.Response(ctx), nil
	}
	snap := svc.Snapshot()
	ifaces := make([]map[string]any, 0, len(snap.Interfaces))
	for i := range snap.Interfaces {
		ifaces = append(ifaces, map[string]any{
			"interface":    snap.Interfaces[i].Name,
			"sessions":     snap.Interfaces[i].SessionCount,
			"max-sessions": snap.Interfaces[i].MaxSessions,
		})
	}
	payload := map[string]any{
		"sessions-active": snap.SessionCount,
		"interfaces":      ifaces,
	}
	return jsonResponse("pppoe statistics", payload)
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
	return jsonResponse("pppoe interfaces", out)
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

func parseIDArg(args []string) (uint16, error) {
	var raw string
	for _, a := range args {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		raw = a
		break
	}
	if raw == "" {
		return 0, errPppoeMissingSessionIdArgument
	}
	n, err := strconv.ParseUint(raw, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("pppoe: invalid session-id %q: %w", raw, err)
	}
	if n == 0 {
		return 0, errPppoeInvalidSessionId0Reserved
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

func errResponse(err error) *plugin.Response {
	return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}
}
