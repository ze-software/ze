// Design: docs/guide/l2tp.md -- L2TP CLI handlers
//
// Package l2tp registers engine-side RPC handlers that expose the L2TP
// subsystem's observability and teardown surface to the CLI. The L2TP
// subsystem runs in the same process as the engine, so handlers reach
// it through the l2tp.LookupService() service locator rather than
// crossing a plugin pipe.
//
// Two package-level schemas register via init():
//
//   - internal/component/l2tp/yang (ze-l2tp-api.yang) -- RPC definitions
//   - internal/component/l2tp/cmd/yang (ze-l2tp-cmd.yang) -- CLI tree
//
// Both are imported here so a blank import of this package wires the
// full CLI surface without touching the core dispatcher.
package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/l2tp"
	_ "github.com/ze-software/ze/internal/component/l2tp/yang" // register ze-l2tp-api.yang
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Display command paths and pipe narrowing declarations owned by this package.
const (
	pipeOpLimit      = "limit"
	pipeOpStatistics = "statistics"
	limitKeyID       = "id"
	limitKeyLogin    = "login"

	cmdShowL2TP               = "show l2tp"
	cmdShowL2TPConfig         = "show l2tp config"
	cmdShowL2TPCQM            = "show l2tp cqm"
	cmdShowL2TPEcho           = "show l2tp echo"
	cmdShowL2TPListeners      = "show l2tp listeners"
	cmdShowL2TPObserver       = "show l2tp observer"
	cmdShowL2TPReliable       = "show l2tp reliable"
	cmdShowL2TPSession        = "show l2tp session"
	cmdShowL2TPSessionHistory = "show l2tp session history"
	cmdShowL2TPSessionTraffic = "show l2tp session traffic"
	cmdShowL2TPTunnel         = "show l2tp tunnel"
	cmdShowL2TPTunnelHistory  = "show l2tp tunnel history"
)

// The retired plural paths, folded into bare `show l2tp tunnel` and
// `show l2tp session`. No node declares them: `show l2tp` declares each word as
// a retired spelling, and the dispatcher refuses it with the singular subject
// before any handler runs.
const (
	cmdShowL2TPSessions = "show l2tp sessions"
	cmdShowL2TPTunnels  = "show l2tp tunnels"

	retiredWordSessions = "sessions"
	retiredWordTunnels  = "tunnels"
)

// valueKindID types every `| limit id` this package declares: a local tunnel
// or session ID.
const valueKindID = "l2tp-id"

// valueKindLogin types every `| limit login` this package declares: a
// subscriber login as the PPP peer sent it, which may hold a space.
const valueKindLogin = "subscriber-login"

// subscriberLoginOctetsMax is the longest login the subscriber-login kind
// accepts, the longest User-Name RADIUS carries.
//
// RFC 2865 Section 5: "string 1-253 octets containing binary data".
const subscriberLoginOctetsMax = 253

// heldLoginsShownMax bounds the tracked logins a refusal names.
const heldLoginsShownMax = 10

// The CLI argument keywords these handlers read.
const (
	argAll       = "all"
	argSessionID = "session-id"
	argTunnelID  = "tunnel-id"
)

// The disconnect audit keywords are shared by parsing and completion.
const (
	kwActor  = "actor"
	kwReason = "reason"
	kwCause  = "cause"
)

// The response payload keys, which the column orders below name too. Some of
// them hold the same text as an argument keyword or a retired word above and
// name something else: one is what an operator types, the other is what the
// JSON carries.
const (
	keyAction       = "action"
	keyAuthMethod   = "auth-method"
	keyAvgRTTMs     = "avg-rtt-ms"
	keyCount        = "count"
	keyCreatedAt    = "created-at"
	keyEchoCount    = "echo-count"
	keyListeners    = "listeners"
	keyLocalSID     = "local-sid"
	keyLogin        = "login"
	keyMaxSessions  = "max-sessions"
	keyMRU          = "mru"
	keyRemoteSID    = "remote-sid"
	keySessionCount = "session-count"
	keySessions     = "sessions"
	keySubscriberID = "subscriber-id"
	keyPPPInterface = "ppp-interface"
	keyError        = "error"
	keySessionID    = "session-id"
	keyState        = "state"
	keyTimestamp    = "timestamp"
	keyTunnelID     = "tunnel-id"
)

func init() {
	registerFleetSourceL2TP()
	registerL2TPDisplayMetadata()
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:summary", Handler: handleSummary},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:tunnel", Handler: handleTunnel},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:session", Handler: handleSession, Complete: completeSessionRead},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:listeners", Handler: handleListeners},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:config", Handler: handleConfig},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:observer", Handler: handleObserver, Complete: completeSessionRead},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:cqm", Handler: handleCQM},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:echo", Handler: handleEcho},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:reliable", Handler: handleReliable},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:tunnel-history", Handler: handleTunnelHistory},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:session-history", Handler: handleSessionHistory, Complete: completeSessionRead},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:tunnel-teardown", Handler: handleTunnelTeardown},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:tunnel-teardown-all", Handler: handleTunnelTeardownAll},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:session-teardown", Handler: handleSessionTeardown, Complete: completeSessionTeardown},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:session-teardown-user", Handler: handleSessionTeardownUser, Complete: completeSessionTeardownUser},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:session-teardown-address", Handler: handleSessionTeardownAddress, Complete: completeSessionTeardownAddress},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:session-teardown-all", Handler: handleSessionTeardownAll},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:session-traffic", Handler: handleSessionTraffic, Complete: completeSessionRead},
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:outgoing-call", Handler: handleOutgoingCall},
	)
}

// idCommands are the commands whose `| limit id` names a local tunnel or
// session ID, and whose default selector is that key.
var idCommands = []string{
	cmdShowL2TPTunnel,
	cmdShowL2TPTunnelHistory,
	cmdShowL2TPSession,
	cmdShowL2TPSessionHistory,
	cmdShowL2TPSessionTraffic,
	cmdShowL2TPObserver,
	cmdShowL2TPReliable,
}

// loginCommands are the commands whose `| limit login` names a subscriber
// login, and whose default selector is that key.
var loginCommands = []string{cmdShowL2TPCQM, cmdShowL2TPEcho}

// registerL2TPDisplayMetadata declares what the dispatcher judges before a
// handler runs: the ID kind, each command's default selector
// (`show l2tp session 7` runs as `| limit id 7`), and the retired spellings.
// `show l2tp statistics` is the `| statistics` view of `show l2tp`, which the
// dispatcher runs as that view.
func registerL2TPDisplayMetadata() {
	command.RegisterValueKind(command.ValueKind{
		Name:    valueKindID,
		Check:   checkL2TPID,
		Noun:    "L2TP tunnel or session ID",
		Plural:  "L2TP tunnel and session IDs",
		Example: "1",
		Form: "An L2TP tunnel or session ID is a decimal number from 1 to 65535: RFC 2661 " +
			"reserves 0, which is never assigned",
	})
	command.RegisterValueKind(command.ValueKind{
		Name:    valueKindLogin,
		Check:   checkSubscriberLogin,
		Noun:    "subscriber login",
		Plural:  "subscriber logins",
		Example: "alice",
		Form: "A subscriber login is text of 1 to 253 bytes with no control character, " +
			"the longest User-Name RADIUS carries; a login holding a space is typed in quotes",
	})
	command.RegisterDefaultSelector(idCommands, command.SelectByKey(limitKeyID))
	command.RegisterDefaultSelector(loginCommands, command.SelectByKey(limitKeyLogin))
	command.RegisterRetiredSpellings([]string{cmdShowL2TP},
		command.RetiredSpelling{
			Pattern:     retiredWordTunnels,
			Why:         "show l2tp tunnel lists every tunnel bare and answers one with | limit id <id>",
			Replacement: cmdShowL2TPTunnel,
		},
		command.RetiredSpelling{
			Pattern:     retiredWordSessions,
			Why:         "show l2tp session lists every session bare and answers one with | limit id <id>",
			Replacement: cmdShowL2TPSession,
		},
	)
	command.RegisterRetiredSpellings([]string{cmdShowL2TPObserver}, command.RetiredSpelling{
		Pattern:     argAll,
		Why:         "bare show l2tp observer returns the summary of all current event rings",
		Replacement: cmdShowL2TPObserver,
	})

	command.RegisterChildBoundary(cmdShowL2TP, nil)
	command.RegisterChildBoundary(cmdShowL2TPTunnel, nil)

	// `| statistics` is a view: it replaces the summary with the protocol
	// counters, so the dispatcher hands the command nothing typed after it.
	command.RegisterPipeFilters(
		[]string{cmdShowL2TP},
		command.PipeFilter{
			Name:           pipeOpStatistics,
			Description:    "Show aggregate L2TP protocol counters",
			Argument:       command.ArgNone,
			ReplacesAnswer: true,
		},
	)
	command.RegisterPipeFilters(
		idCommands,
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow L2TP display output by local tunnel or session ID",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyID},
			KeyKinds:    map[string]string{limitKeyID: valueKindID},
		},
	)
	command.RegisterPipeFilters(
		loginCommands,
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow L2TP line-quality output by subscriber login",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyLogin},
			KeyKinds:    map[string]string{limitKeyLogin: valueKindLogin},
		},
	)

	command.RegisterShape([]string{
		cmdShowL2TP,
		cmdShowL2TPConfig,
		cmdShowL2TPEcho,
		cmdShowL2TPReliable,
	}, command.ShapeDoc)
	// `show l2tp tunnel` and `show l2tp session` list every tunnel or session
	// bare, and answer one in detail under `| limit id <id>`.
	command.RegisterShape([]string{
		cmdShowL2TPCQM,
		cmdShowL2TPListeners,
		cmdShowL2TPObserver,
		cmdShowL2TPSession,
		cmdShowL2TPSessionHistory,
		cmdShowL2TPSessionTraffic,
		cmdShowL2TPTunnel,
		cmdShowL2TPTunnelHistory,
	}, command.ShapeTab)

	command.RegisterColumns([]string{cmdShowL2TP}, command.ColumnOrder{
		"tunnel-count", keySessionCount, "listener-count", "captured-at",
		"tunnels-active", "sessions-active",
	})
	command.RegisterColumns([]string{cmdShowL2TPConfig}, command.ColumnOrder{
		"enabled", "max-tunnels", keyMaxSessions, keyAuthMethod, keyMRU,
		"authentication-allow", "allow-no-auth", "hello-interval", "hello-retries",
		"shared-secret", keyListeners,
	})
	command.RegisterColumns([]string{cmdShowL2TPCQM}, command.ColumnOrder{
		"login", "last-state", keyEchoCount, keyAvgRTTMs, "bucket-count",
		"start", keyState, "min-rtt-ms", "max-rtt-ms",
	})
	command.RegisterColumns([]string{cmdShowL2TPEcho}, command.ColumnOrder{
		"login", "bucket-state", "last-rtt-ms", "echo-interval", "loss-ratio",
	})
	command.RegisterColumns([]string{cmdShowL2TPListeners}, command.ColumnOrder{
		"name", "address", "port",
	})
	command.RegisterColumns([]string{cmdShowL2TPObserver}, command.ColumnOrder{
		"session-id", keyTunnelID, keySubscriberID, "event-count",
		"last-event-type", "last-event-time", keyTimestamp, "type",
		"rtt-ms", "actor", "reason", "cause",
	})
	command.RegisterColumns([]string{cmdShowL2TPReliable}, command.ColumnOrder{
		keyTunnelID, "ns", "nr", "peer-nr", "outstanding",
		"retransmit-count", "cwnd", "ssthresh", "peer-rws",
	})
	command.RegisterColumns([]string{cmdShowL2TPSession}, command.ColumnOrder{
		keyLocalSID, keyRemoteSID, "tunnel-local-tid", keyState, "username",
		"assigned-addr", "family", keyMRU, "mtu", keyAuthMethod, "proxy-lcp",
		"listener", keySubscriberID, keyCreatedAt,
	})
	command.RegisterColumns([]string{cmdShowL2TPSessionHistory, cmdShowL2TPTunnelHistory}, command.ColumnOrder{
		keyTimestamp, "from", "to", "trigger",
	})
	command.RegisterColumns([]string{cmdShowL2TPSessionTraffic}, command.ColumnOrder{
		"session-id", keyTunnelID, "ppp-interface", "rx-bytes", "tx-bytes",
		"rx-packets", "tx-packets", "rx-errors", "tx-errors",
		"rx-dropped", "tx-dropped", keySubscriberID, "listener",
	})
	command.RegisterColumns([]string{cmdShowL2TPTunnel}, command.ColumnOrder{
		"local-tid", "remote-tid", "peer", "peer-hostname", keyState,
		keySessionCount, keyMaxSessions, "peer-framing", "peer-bearer",
		"peer-recv-window", keyCreatedAt, "last-activity", keySessions,
	})

	command.RegisterAddressFields([]string{cmdShowL2TPConfig}, keyListeners)
	command.RegisterAddressFields([]string{cmdShowL2TPListeners}, "address")
	command.RegisterAddressFields([]string{cmdShowL2TPSession}, "assigned-addr", "listener")
	command.RegisterAddressFields([]string{cmdShowL2TPSessionTraffic}, "listener")
	command.RegisterAddressFields([]string{cmdShowL2TPTunnel}, "peer")
}

// -----------------------------------------------------------------
// Read handlers
// -----------------------------------------------------------------

// handleSummary returns aggregate summary counters, or protocol counters when
// piped to `| statistics`.
func handleSummary(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	snap := svc.Snapshot()
	if command.HasPipeOperation(validated.PipeOperations(), pipeOpStatistics) {
		return jsonResponse("l2tp statistics", map[string]any{
			"tunnels-active":  snap.TunnelCount,
			"sessions-active": snap.SessionCount,
		})
	}
	listeners := svc.Listeners()
	payload := map[string]any{
		"tunnel-count":   snap.TunnelCount,
		keySessionCount:  snap.SessionCount,
		"listener-count": len(listeners),
		"captured-at":    snap.CapturedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
	return jsonResponse("l2tp summary", payload)
}

// handleTunnels returns the tunnel table: bare `show l2tp tunnel`, which
// handleTunnel answers with it when no `| limit id` narrows to one tunnel.
func handleTunnels(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	snap := svc.Snapshot()
	out := make([]map[string]any, 0, len(snap.Tunnels))
	for i := range snap.Tunnels {
		out = append(out, tunnelJSON(&snap.Tunnels[i], false))
	}
	return jsonResponse("l2tp tunnels", map[string]any{"tunnels": out})
}

const (
	fixShowL2TPTunnel         = "show l2tp tunnel | limit id <id>"
	fixShowL2TPTunnelHistory  = "show l2tp tunnel history | limit id <id>"
	fixShowL2TPSession        = "show l2tp session | limit id <id>"
	fixShowL2TPSessionHistory = "show l2tp session history | limit id <id>"
	fixShowL2TPSessionTraffic = "show l2tp session traffic | limit id <id>"
	fixShowL2TPObserver       = "show l2tp observer | limit id <id>"
	fixShowL2TPCQM            = "show l2tp cqm | limit login <login>"
	fixShowL2TPEcho           = "show l2tp echo | limit login <login>"
	fixShowL2TPReliable       = "show l2tp reliable | limit id <id>"
)

func requireSingleLimitID(validated command.ValidatedArgs, what, why, fix string) (string, *plugin.Response) {
	ids := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyID)
	if len(ids) == 0 {
		return "", plugin.OperatorErrorResponse(opererr.New(what, why, fix))
	}
	if len(ids) > 1 {
		return "", plugin.OperatorErrorResponse(opererr.New(
			"multiple L2TP IDs supplied",
			"narrow to one ID per invocation",
			fix,
		))
	}
	return ids[0], nil
}

func optionalSingleLimitID(validated command.ValidatedArgs, fix string) (string, bool, *plugin.Response) {
	ids := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyID)
	if len(ids) == 0 {
		return "", false, nil
	}
	if len(ids) > 1 {
		return "", false, plugin.OperatorErrorResponse(opererr.New(
			"multiple L2TP IDs supplied",
			"narrow to one ID per invocation",
			fix,
		))
	}
	return ids[0], true, nil
}

// optionalSingleLimitLogin returns the subscriber login named by
// `| limit login <login>`, refusing more than one.
func optionalSingleLimitLogin(validated command.ValidatedArgs, fix string) (string, bool, *plugin.Response) {
	logins := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyLogin)
	if len(logins) == 0 {
		return "", false, nil
	}
	if len(logins) > 1 {
		return "", false, plugin.OperatorErrorResponse(opererr.New(
			"multiple L2TP logins supplied",
			"narrow to one subscriber login per invocation",
			fix,
		))
	}
	return logins[0], true, nil
}

// checkL2TPID is the l2tp-id kind's check: a decimal number from 1 to 65535,
// answered without leading zeros. Bounded and safe for concurrent use.
func checkL2TPID(value string) (string, command.ValueVerdict, string) {
	id, valid := parseL2TPID(value)
	if !valid {
		return "", command.ValueMalformed, ""
	}
	var tb textbuf.Buffer
	return tb.Uint16(id).String(), command.ValueAccepted, ""
}

// checkSubscriberLogin is the subscriber-login kind's check: text of 1 to
// subscriberLoginOctetsMax bytes with no control character, answered as typed.
// A space is accepted, because a PPP peer may send a login holding one and the
// handlers look a login up as given. The loop is bounded by the length check
// before it. Safe for concurrent use.
func checkSubscriberLogin(value string) (string, command.ValueVerdict, string) {
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if len(value) > subscriberLoginOctetsMax {
		return "", command.ValueMalformed, ""
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", command.ValueMalformed, ""
		}
	}
	return value, command.ValueAccepted, ""
}

// parseL2TPID is the one parse of a `| limit id` value, shared by the kind's
// check and the handlers' conversion of the value the check accepted. It
// accepts what strconv.ParseUint accepts in base 10 and 16 bits, which refuses
// a sign, a space and an empty value: the set parseIDArg and parseTeardownID
// accept.
func parseL2TPID(value string) (uint16, bool) {
	n, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return 0, false
	}
	// RFC 2661 Section 5.3: "The value of 0 for Session ID and Tunnel ID is
	// special and MUST NOT be used as an Assigned Session ID or Assigned
	// Tunnel ID." No local tunnel or session holds 0.
	if n == 0 {
		return 0, false
	}
	return uint16(n), true
}

// convertLimitID converts the `| limit id` value of path, which the l2tp-id
// kind accepted before the handler ran. A value that does not convert is an
// internal fault, never a second operator refusal: every route judges the value
// by the kind first.
func convertLimitID(path, raw string) (uint16, error) {
	id, valid := parseL2TPID(raw)
	if !valid {
		return 0, fmt.Errorf("l2tp: | limit id %q reached %s without the %s check", raw, path, valueKindID)
	}
	return id, nil
}

// unknownLoginResponse refuses a subscriber login CQM does not track, naming
// the tracked logins (at most heldLoginsShownMax, sorted), so an unknown login
// never answers no rows. The walk is bounded by the logins CQM tracks.
func unknownLoginResponse(svc l2tp.Service, problem string) *plugin.Response {
	summaries := svc.LoginSummaries()
	logins := make([]string, 0, len(summaries))
	for i := range summaries {
		logins = append(logins, summaries[i].Login)
	}
	slices.Sort(logins)
	var why textbuf.Buffer
	if len(logins) == 0 {
		why.Str("CQM tracks no subscriber login now")
	} else {
		shown := logins[:min(len(logins), heldLoginsShownMax)]
		why.Str("CQM tracks these subscriber logins: ").Str(textbuf.Join(shown, ", "))
		if hidden := len(logins) - len(shown); hidden > 0 {
			why.Str(", and ").Int(int64(hidden)).Str(" more")
		}
	}
	return plugin.OperatorErrorResponse(opererr.New(problem, why.String(), cmdShowL2TPCQM))
}

func observerNotEnabledResponse() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"l2tp: observer not enabled (CQM disabled)",
		"observer and CQM views require CQM tracking to be enabled",
		"show l2tp config",
	))
}

// handleTunnel answers `show l2tp tunnel`: the tunnel table bare, or one
// tunnel in detail narrowed through `| limit id <id>`.
func handleTunnel(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	rawID, hasID, errResp := optionalSingleLimitID(validated, fixShowL2TPTunnel)
	if errResp != nil {
		return errResp, nil
	}
	if !hasID {
		return handleTunnels(ctx, validated)
	}
	tid, err := convertLimitID(cmdShowL2TPTunnel, rawID)
	if err != nil {
		return nil, err
	}
	ts, ok := svc.LookupTunnel(tid)
	if !ok {
		var tb textbuf.Buffer
		return plugin.OperatorErrorResponse(opererr.New(
			tb.Str("l2tp: no tunnel with local-tid=").Uint16(tid).String(),
			"no active L2TP tunnel matches this local tunnel ID",
			"show l2tp tunnel",
		)), nil
	}
	return jsonResponse("l2tp tunnel", tunnelJSON(&ts, true))
}

// handleSessions returns the session table (flattened across tunnels): bare
// `show l2tp session`, which handleSession answers with it when no
// `| limit id` narrows to one session.
func handleSessions(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	snap := svc.Snapshot()
	out := make([]map[string]any, 0, snap.SessionCount)
	for i := range snap.Tunnels {
		for j := range snap.Tunnels[i].Sessions {
			out = append(out, sessionJSON(&snap.Tunnels[i].Sessions[j], false))
		}
	}
	return jsonResponse("l2tp sessions", map[string]any{keySessions: out})
}

// handleSession answers `show l2tp session`: the session table bare, or one
// captured session in detail narrowed through `| limit id <id>`. The
// tunnel-id, listener and expected-id qualifiers select within an ID, so they
// are refused without one.
func handleSession(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	if len(validated.Tokens()) == 0 {
		if _, hasID, errResp := optionalSingleLimitID(validated, fixShowL2TPSession); errResp != nil {
			return errResp, nil
		} else if !hasID {
			return handleSessions(ctx, validated)
		}
	}
	rawID, errResp := requireSingleLimitID(
		validated,
		"L2TP session ID is required",
		"session qualifiers select within one session ID; supply it with | limit id <id>, or list all sessions with show l2tp session",
		fixShowL2TPSession,
	)
	if errResp != nil {
		return errResp, nil
	}
	if _, err := convertLimitID(cmdShowL2TPSession, rawID); err != nil {
		return nil, err
	}
	// Tokens are the declared tunnel-id, listener and expected-id qualifiers.
	captured, _, refusal := captureSessionRead(svc, append([]string{rawID}, validated.Tokens()...))
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	ss, err := captured.Snapshot()
	if err != nil {
		return plugin.OperatorErrorResponse(sessionReadError(err, "The captured L2TP session is no longer available")), nil
	}
	return jsonResponse("l2tp session", sessionJSON(&ss, true))
}

// handleListeners returns original names and bound UDP endpoints.
func handleListeners(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	lns := svc.Listeners()
	out := make([]map[string]any, 0, len(lns))
	for _, ln := range lns {
		row := map[string]any{
			"address": ln.Addr.Addr().String(),
			"port":    int(ln.Addr.Port()),
		}
		if ln.Name != "" {
			row["name"] = ln.Name
		}
		out = append(out, row)
	}
	return jsonResponse("l2tp listeners", map[string]any{keyListeners: out})
}

// handleConfig returns the effective runtime configuration.
func handleConfig(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	cs := svc.EffectiveConfig()
	listenAddrs := make([]string, 0, len(cs.ListenAddrs))
	for _, a := range cs.ListenAddrs {
		listenAddrs = append(listenAddrs, a.String())
	}
	payload := map[string]any{
		"enabled":              cs.Enabled,
		"max-tunnels":          int(cs.MaxTunnels),
		keyMaxSessions:         int(cs.MaxSessions),
		keyAuthMethod:          cs.AuthMethod,
		keyMRU:                 int(cs.MRU),
		"authentication-allow": cs.AuthAllow,
		"allow-no-auth":        cs.AllowNoAuth,
		"hello-interval":       int(cs.HelloInterval.Seconds()),
		"hello-retries":        int(cs.HelloRetries),
		"shared-secret":        cs.SharedSecret,
		keyListeners:           listenAddrs,
	}
	return jsonResponse("l2tp config", payload)
}

// -----------------------------------------------------------------
// Diagnostic handlers (spec-diag-1-runtime-state)
// -----------------------------------------------------------------

func handleObserver(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	rawID, hasID, errResp := optionalSingleLimitID(validated, fixShowL2TPObserver)
	if errResp != nil {
		return errResp, nil
	}
	// Tokens are the declared tunnel-id, listener and expected-id qualifiers;
	// the retired `show l2tp observer all` is refused by the dispatcher.
	tokens := validated.Tokens()
	if !hasID {
		if len(tokens) > 0 {
			return plugin.OperatorErrorResponse(opererr.New(
				"L2TP observer summary accepts no session qualifiers",
				"supply a session ID with | limit id <id> when qualifying a session",
				fixShowL2TPObserver,
			)), nil
		}
		summaries := svc.SessionSummaries()
		if summaries == nil {
			return observerNotEnabledResponse(), nil
		}
		out := make([]map[string]any, 0, len(summaries))
		for i := range summaries {
			s := &summaries[i]
			m := map[string]any{
				keySessionID:    int(s.SessionID),
				"event-count":   s.EventCount,
				keyTunnelID:     int(s.TunnelID),
				keySubscriberID: s.Birth,
			}
			if s.EventCount > 0 {
				m["last-event-type"] = s.LastEventType
				m["last-event-time"] = s.LastEventTime.UTC().Format("2006-01-02T15:04:05Z07:00")
			}
			out = append(out, m)
		}
		return jsonResponse("l2tp observer", map[string]any{
			keySessions: out,
			keyCount:    len(out),
		})
	}
	if _, err := convertLimitID(cmdShowL2TPObserver, rawID); err != nil {
		return nil, err
	}
	captured, sid, refusal := captureSessionRead(svc, append([]string{rawID}, tokens...))
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	events, err := captured.SessionEvents()
	if err != nil {
		return plugin.OperatorErrorResponse(sessionReadError(err, "The captured L2TP session history is no longer available")), nil
	}
	if events == nil {
		return plugin.OperatorErrorResponse(sessionReadError(nil, "The captured L2TP session has no observer data")), nil
	}
	out := make([]map[string]any, 0, len(events))
	for i := range events {
		ev := &events[i]
		m := map[string]any{
			keyTimestamp:    ev.Timestamp.UTC().Format("2006-01-02T15:04:05Z07:00"),
			keySubscriberID: ev.Birth,
			"type":          ev.Type.String(),
			keyTunnelID:     int(ev.TunnelID),
			keySessionID:    int(ev.SessionID),
		}
		if ev.RTT > 0 {
			m["rtt-ms"] = float64(ev.RTT.Microseconds()) / 1000.0
		}
		if ev.Actor != "" {
			m["actor"] = ev.Actor
		}
		if ev.Reason != "" {
			m["reason"] = ev.Reason
		}
		if ev.Cause != 0 {
			m["cause"] = int(ev.Cause)
		}
		out = append(out, m)
	}
	return jsonResponse("l2tp observer", map[string]any{
		keySessionID:    int(sid),
		keySubscriberID: captured.Birth(),
		argListener:     originalReadListener(captured.Listener()),
		keyTunnelID:     observerReadTunnel(events),
		"events":        out,
		keyCount:        len(out),
	})
}

// handleCQM returns the CQM summary of every tracked login, or the bucket
// history of one login selected through `| limit login <login>`
// (`show l2tp cqm alice` reaches here as `| limit login alice`). A login CQM
// does not track is refused, naming the tracked ones.
func handleCQM(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	login, hasLogin, errResp := optionalSingleLimitLogin(validated, fixShowL2TPCQM)
	if errResp != nil {
		return errResp, nil
	}
	if !hasLogin {
		summaries := svc.LoginSummaries()
		if summaries == nil {
			return observerNotEnabledResponse(), nil
		}
		out := make([]map[string]any, 0, len(summaries))
		for i := range summaries {
			s := &summaries[i]
			out = append(out, map[string]any{
				keyLogin:       s.Login,
				"bucket-count": s.BucketCount,
				"last-state":   s.LastState,
				keyEchoCount:   s.EchoCount,
				keyAvgRTTMs:    float64(s.AvgRTT.Microseconds()) / 1000.0,
			})
		}
		return jsonResponse("l2tp cqm", map[string]any{
			"logins": out,
			keyCount: len(out),
		})
	}
	buckets := svc.LoginSamples(login)
	if buckets == nil {
		return unknownLoginResponse(svc, "l2tp: no CQM data for login "+strconv.Quote(login)), nil
	}
	out := make([]map[string]any, 0, len(buckets))
	for i := range buckets {
		b := &buckets[i]
		out = append(out, map[string]any{
			"start":      b.Start.UTC().Format("2006-01-02T15:04:05Z07:00"),
			keyState:     b.State.String(),
			keyEchoCount: b.EchoCount,
			"min-rtt-ms": float64(b.MinRTT.Microseconds()) / 1000.0,
			"max-rtt-ms": float64(b.MaxRTT.Microseconds()) / 1000.0,
			keyAvgRTTMs:  float64(b.AvgRTT().Microseconds()) / 1000.0,
		})
	}
	return jsonResponse("l2tp cqm", map[string]any{
		keyLogin:  login,
		"buckets": out,
		keyCount:  len(out),
	})
}

// handleEcho returns the LCP echo state of one login selected through
// `| limit login <login>` (`show l2tp echo alice` reaches here as
// `| limit login alice`). A login CQM does not track is refused, naming the
// tracked ones.
func handleEcho(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	login, hasLogin, errResp := optionalSingleLimitLogin(validated, fixShowL2TPEcho)
	if errResp != nil {
		return errResp, nil
	}
	if !hasLogin {
		return plugin.OperatorErrorResponse(opererr.New(
			"L2TP subscriber login is required",
			"specify a login with | limit login <login>, or list tracked logins with show l2tp cqm",
			fixShowL2TPEcho,
		)), nil
	}
	state := svc.EchoState(login)
	if state == nil {
		return unknownLoginResponse(svc, "l2tp: no echo data for login "+strconv.Quote(login)), nil
	}
	m := map[string]any{
		keyLogin:       state.Login,
		"last-rtt-ms":  float64(state.LastRTT.Microseconds()) / 1000.0,
		"bucket-state": state.BucketState,
	}
	if state.EchoInterval > 0 {
		m["echo-interval"] = state.EchoInterval.String()
	}
	if state.LossRatio != nil {
		m["loss-ratio"] = *state.LossRatio
	}
	return jsonResponse("l2tp echo", m)
}

// handleReliable returns the reliable transport window of one tunnel selected
// through `| limit id <id>` (`show l2tp reliable 7` reaches here as
// `| limit id 7`).
func handleReliable(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	rawID, errResp := requireSingleLimitID(
		validated,
		"L2TP tunnel ID is required",
		"specify a tunnel ID with | limit id <id>, or list all tunnels with show l2tp tunnel",
		fixShowL2TPReliable,
	)
	if errResp != nil {
		return errResp, nil
	}
	tid, err := convertLimitID(cmdShowL2TPReliable, rawID)
	if err != nil {
		return nil, err
	}
	stats := svc.ReliableStats(tid)
	if stats == nil {
		var tb textbuf.Buffer
		return plugin.OperatorErrorResponse(opererr.New(
			tb.Str("l2tp: no tunnel with local-tid=").Uint16(tid).String(),
			"no active L2TP tunnel matches this local tunnel ID",
			"show l2tp tunnel",
		)), nil
	}
	return jsonResponse("l2tp reliable", map[string]any{
		keyTunnelID:        int(tid),
		"ns":               int(stats.NextSendSeq),
		"nr":               int(stats.NextRecvSeq),
		"peer-nr":          int(stats.PeerNr),
		"outstanding":      stats.Outstanding,
		"retransmit-count": stats.RetransmitCount,
		"cwnd":             int(stats.CWND),
		"ssthresh":         int(stats.SSThresh),
		"peer-rws":         int(stats.PeerRWS),
	})
}

// -----------------------------------------------------------------
// FSM history handlers (spec-diag-2)
// -----------------------------------------------------------------

// handleTunnelHistory returns the FSM transitions of one tunnel selected
// through `| limit id <id>` (`show l2tp tunnel history 7` reaches here as
// `| limit id 7`).
func handleTunnelHistory(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	rawID, errResp := requireSingleLimitID(
		validated,
		"L2TP tunnel ID is required",
		"specify a tunnel ID with | limit id <id>, or list all tunnels with show l2tp tunnel",
		fixShowL2TPTunnelHistory,
	)
	if errResp != nil {
		return errResp, nil
	}
	tid, err := convertLimitID(cmdShowL2TPTunnelHistory, rawID)
	if err != nil {
		return nil, err
	}
	history := svc.TunnelFSMHistory(tid)
	if history == nil {
		var tb textbuf.Buffer
		return plugin.OperatorErrorResponse(opererr.New(
			tb.Str("l2tp: no tunnel with local-tid=").Uint16(tid).String(),
			"the L2TP subsystem holds no transition history for this local tunnel ID",
			"show l2tp tunnel",
		)), nil
	}
	return jsonResponse("l2tp tunnel history", fsmTransitionsJSON(history))
}

func handleSessionHistory(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	rawID, errResp := requireSingleLimitID(
		validated,
		"L2TP session ID is required",
		"specify a session ID with | limit id <id>",
		fixShowL2TPSessionHistory,
	)
	if errResp != nil {
		return errResp, nil
	}
	if _, err := convertLimitID(cmdShowL2TPSessionHistory, rawID); err != nil {
		return nil, err
	}
	// Tokens are the declared tunnel-id, listener and expected-id qualifiers.
	captured, _, refusal := captureSessionRead(svc, append([]string{rawID}, validated.Tokens()...))
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	ss, err := captured.Snapshot()
	if err != nil {
		return plugin.OperatorErrorResponse(sessionReadError(err, "The captured L2TP session is no longer available")), nil
	}
	history, err := captured.FSMHistory()
	if err != nil {
		return plugin.OperatorErrorResponse(sessionReadError(err, "The captured L2TP session transitions are no longer available")), nil
	}
	row := fsmTransitionsJSON(history)
	row[keySubscriberID] = ss.SubscriberID
	row[keySessionID] = int(ss.LocalSID)
	row[keyTunnelID] = int(ss.TunnelLocalTID)
	if ss.Listener.IsValid() {
		row[argListener] = ss.Listener.String()
	}
	return jsonResponse("l2tp session history", row)
}

func fsmTransitionsJSON(transitions []l2tp.FSMTransition) map[string]any {
	out := make([]map[string]any, 0, len(transitions))
	for i := range transitions {
		t := &transitions[i]
		m := map[string]any{
			"from": t.From,
			"to":   t.To,
		}
		if !t.Timestamp.IsZero() {
			m[keyTimestamp] = t.Timestamp.UTC().Format("2006-01-02T15:04:05Z07:00")
		}
		if t.Trigger != "" {
			m["trigger"] = t.Trigger
		}
		out = append(out, m)
	}
	return map[string]any{"transitions": out, keyCount: len(out)}
}

// -----------------------------------------------------------------
// Destructive handlers
// -----------------------------------------------------------------

func handleTunnelTeardown(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	// The tunnel-id leaf is a string (grammar rule R8) whose YANG pattern
	// refuses 0 and values above 65535 before dispatch; parseIDArg is the
	// conversion and refuses the same set for any caller that skipped it.
	tid, err := parseIDArg(validated.Tokens(), argTunnelID)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err, "L2TP tunnel ID is invalid",
			"clear l2tp tunnel id takes the local tunnel ID Ze assigned, a decimal number from 1 to 65535",
			"show l2tp tunnel")), nil
	}
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	if err := svc.TeardownTunnel(tid); err != nil {
		return errResponse(err), nil
	}
	return jsonResponse("l2tp tunnel teardown", map[string]any{
		keyAction:   "tunnel-teardown",
		keyTunnelID: int(tid),
		"status":    "sent",
	})
}

func handleTunnelTeardownAll(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	n := svc.TeardownAllTunnels()
	return jsonResponse("l2tp tunnel teardown-all", map[string]any{
		keyAction:         "tunnel-teardown-all",
		"tunnels-cleared": n,
	})
}

func handleSessionTeardown(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	request, refusal := parseSessionTeardownRequest(validated.Tokens())
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	selector, refusal := request.resolveSelector(svc)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	captured, err := svc.CaptureSession(selector)
	if err != nil {
		if errors.Is(err, l2tp.ErrSessionAmbiguous) {
			return sessionTeardownAmbiguity(svc, selector, err), nil
		}
		if errors.Is(err, l2tp.ErrSessionNotFound) {
			return sessionTeardownNotFound(selector.SID, err), nil
		}
		return sessionTeardownFailure(selector.SID, err), nil
	}
	if captured == nil {
		return sessionTeardownNotFound(selector.SID, l2tp.ErrSessionNotFound), nil
	}
	if refusal := finishSessionTeardown(ctx, captured, selector.SID, request.disconnectAudit); refusal != nil {
		return refusal, nil
	}
	return jsonResponse("l2tp session teardown", sessionTeardownResult(selector.SID, request.disconnectAudit))
}

func handleSessionTeardownAll(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	n := svc.TeardownAllSessions()
	return jsonResponse("l2tp session teardown-all", map[string]any{
		keyAction:          "session-teardown-all",
		"sessions-cleared": n,
	})
}

// -----------------------------------------------------------------
// JSON shape helpers
// -----------------------------------------------------------------

// tunnelJSON renders a TunnelSnapshot. detail=true adds per-session
// entries; detail=false returns the table summary only. Takes a
// pointer to avoid copying the TunnelSnapshot value (the linter
// flags rangeValCopy on the 176-byte struct otherwise).
func tunnelJSON(t *l2tp.TunnelSnapshot, detail bool) map[string]any {
	m := map[string]any{
		"local-tid":     int(t.LocalTID),
		"remote-tid":    int(t.RemoteTID),
		"peer":          t.PeerAddr.String(),
		"peer-hostname": t.PeerHostName,
		keyState:        t.State,
		keySessionCount: t.SessionCount,
		keyCreatedAt:    t.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		"last-activity": formatTime(t.LastActivity),
		keyMaxSessions:  int(t.MaxSessions),
	}
	if detail {
		m["peer-framing"] = l2tp.FormatFraming(t.PeerFraming)
		m["peer-bearer"] = t.PeerBearer
		m["peer-recv-window"] = int(t.PeerRecvWindow)
		ss := make([]map[string]any, 0, len(t.Sessions))
		for i := range t.Sessions {
			ss = append(ss, sessionJSON(&t.Sessions[i], false))
		}
		m[keySessions] = ss
	}
	return m
}

// sessionJSON renders a SessionSnapshot. detail=true adds the less
// commonly-shown fields (speeds, framing, lns-mode). Takes a pointer
// to match tunnelJSON.
func sessionJSON(s *l2tp.SessionSnapshot, detail bool) map[string]any {
	assigned := ""
	if s.AssignedAddr.IsValid() {
		assigned = s.AssignedAddr.String()
	}
	m := map[string]any{
		keyLocalSID:        int(s.LocalSID),
		keyRemoteSID:       int(s.RemoteSID),
		"tunnel-local-tid": int(s.TunnelLocalTID),
		keyState:           s.State,
		"username":         s.Username,
		"assigned-addr":    assigned,
		"family":           s.Family,
		keyCreatedAt:       s.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
	if s.Birth.IsValid() {
		m["birth"] = s.Birth.String()
	}
	if s.Listener.IsValid() {
		m[argListener] = s.Listener.String()
	}
	if s.SubscriberID != "" {
		m[keySubscriberID] = s.SubscriberID
	}
	// A session may exist before LCP opens or while it renegotiates. Keep
	// unknown distinct from an agreed no-auth method and from local config.
	m[keyMRU] = nil
	m[keyAuthMethod] = nil
	if s.MRU != 0 {
		m[keyMRU] = int(s.MRU)
		m[keyAuthMethod] = s.AuthMethod
	}
	// The IP MTU PPP configured on pppN: the LCP transmit limit, lowered to
	// an accepted RADIUS Framed-MTU (RFC 2865 Section 5.12). Null until the
	// network lifetime is up and after LCP goes down.
	m["mtu"] = nil
	if s.MTU != 0 {
		m["mtu"] = int(s.MTU)
	}
	// What the LNS did with the LAC's proxy LCP (RFC 2661 Section 4.4.5):
	// accepted, renegotiated or none; null until LCP first opens.
	m["proxy-lcp"] = nil
	if s.ProxyLCP != "" {
		m["proxy-lcp"] = s.ProxyLCP
	}
	if detail {
		m["tx-connect-speed"] = int64(s.TxConnectSpeed)
		m["rx-connect-speed"] = int64(s.RxConnectSpeed)
		m["framing-type"] = l2tp.FormatFraming(s.FramingType)
		m["sequencing-required"] = s.SequencingRequired
		m["lns-mode"] = s.LNSMode
		m["kernel-setup-needed"] = s.KernelSetupNeeded
	}
	// A realm-relayed LAC session names its binding and what its ICCN
	// carried; a Service-Name relay or a local session carries none of these
	// keys (spec-home-cpe-14 AC-12).
	if rr := s.RealmRelay; rr != nil {
		m["relay-realm"] = rr.Realm
		m["relay-remote"] = rr.Remote
		m["proxy-lcp-sent"] = rr.ProxyLCPSent
		m["proxy-auth-sent"] = rr.ProxyAuthSent
		if rr.ProxyAuthReason != "" {
			m["proxy-auth-reason"] = rr.ProxyAuthReason
		}
	}
	return m
}

// formatTime renders zero-valued times as "" so CLI consumers can
// distinguish "never" from "1970-01-01T00:00:00Z".
func formatTime(t interface{ IsZero() bool }) string {
	if t.IsZero() {
		return ""
	}
	if tt, ok := t.(interface {
		UTC() interface {
			Format(string) string
		}
	}); ok {
		return tt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	return fmt.Sprintf("%v", t)
}

// -----------------------------------------------------------------
// Misc helpers
// -----------------------------------------------------------------

// parseIDArg extracts the first positional (non-flag, non-empty)
// argument and parses it as a uint16 1..65535. Returns an error with
// a human-readable message naming `fieldName` when parsing fails.
func parseIDArg(args []string, fieldName string) (uint16, error) {
	var raw string
	for _, a := range args {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		raw = a
		break
	}
	if raw == "" {
		return 0, fmt.Errorf("l2tp: missing %s argument", fieldName)
	}
	n, err := strconv.ParseUint(raw, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("l2tp: invalid %s %q: %w", fieldName, raw, err)
	}
	if n == 0 {
		return 0, fmt.Errorf("l2tp: invalid %s 0 (reserved by RFC 2661)", fieldName)
	}
	return uint16(n), nil
}

// parseKeywordArgs scans args after the first positional (the ID) for
// keyword-prefixed optional arguments: `actor <name>`, `reason <text...>`,
// and `cause <code>`. Text after "reason" is collected until the next
// keyword or end of args. "actor" and "cause" expect a single value each.
func parseKeywordArgs(args []string) (actor, reason string, cause uint32, err error) {
	seen := make(map[string]bool, 3)
	// The first token is the separately validated SID. The token count bounds
	// both this keyword walk and the nested reason-word walk.
	for index := 1; index < len(args); {
		keyword := args[index]
		if !isDisconnectAuditKeyword(keyword) {
			return "", "", 0, fmt.Errorf("unknown disconnect keyword %q", keyword)
		}
		if seen[keyword] {
			return "", "", 0, fmt.Errorf("duplicate disconnect keyword %q", keyword)
		}
		seen[keyword] = true
		index++
		if index == len(args) {
			return "", "", 0, fmt.Errorf("disconnect keyword %q requires a value", keyword)
		}
		if isDisconnectAuditKeyword(args[index]) {
			return "", "", 0, fmt.Errorf("disconnect keyword %q requires a value", keyword)
		}
		switch keyword {
		case kwActor:
			actor = args[index]
			if err := validateDisconnectText(keyword, actor); err != nil {
				return "", "", 0, err
			}
			index++
		case kwReason:
			start := index
			for index < len(args) {
				if isDisconnectAuditKeyword(args[index]) {
					break
				}
				index++
			}
			reason = textbuf.Join(args[start:index], " ")
			if err := validateDisconnectText(keyword, reason); err != nil {
				return "", "", 0, err
			}
		case kwCause:
			number, parseErr := strconv.ParseUint(args[index], 10, 32)
			if parseErr != nil {
				return "", "", 0, fmt.Errorf("invalid disconnect cause %q: %w", args[index], parseErr)
			}
			cause = uint32(number)
			index++
		}
	}
	return actor, reason, cause, nil
}

// -----------------------------------------------------------------
// Per-session traffic handler (diag-0 remaining gap)
// -----------------------------------------------------------------

func handleSessionTraffic(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := l2tp.LookupService()
	if svc == nil {
		return l2tp.ServiceUnavailableResponse(ctx), nil
	}
	rawID, hasID, errResp := optionalSingleLimitID(validated, fixShowL2TPSessionTraffic)
	if errResp != nil {
		return errResp, nil
	}
	tokens := validated.Tokens()
	if !hasID {
		if len(tokens) > 0 {
			return plugin.OperatorErrorResponse(opererr.New(
				"L2TP traffic summary accepts no session qualifiers",
				"supply a session ID with | limit id <id> when qualifying a session",
				fixShowL2TPSessionTraffic,
			)), nil
		}
		return sessionTrafficAll(svc)
	}

	if _, err := convertLimitID(cmdShowL2TPSessionTraffic, rawID); err != nil {
		return nil, err
	}
	// Tokens are the declared tunnel-id, listener and expected-id qualifiers.
	captured, _, refusal := captureSessionRead(svc, append([]string{rawID}, tokens...))
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	row, err := sessionTrafficRow(captured)
	if err != nil {
		return plugin.OperatorErrorResponse(sessionReadError(err, "The captured L2TP session traffic is no longer available")), nil
	}
	return jsonResponse("l2tp session-traffic", row)
}

func sessionTrafficAll(svc l2tp.Service) (*plugin.Response, error) {
	snap := svc.Snapshot()
	rows := make([]map[string]any, 0)
	for i := range snap.Tunnels {
		for j := range snap.Tunnels[i].Sessions {
			ss := snap.Tunnels[i].Sessions[j]
			if ss.PppInterface == "" {
				continue
			}
			if !ss.Birth.IsValid() {
				rows = append(rows, map[string]any{
					keySessionID: int(ss.LocalSID), keyTunnelID: int(ss.TunnelLocalTID),
					keyPPPInterface: ss.PppInterface,
					keyError:        sessionReadError(nil, "The inventory row has no original session reference").Error(),
				})
				continue
			}
			captured, err := svc.CaptureSession(l2tp.SessionSelector{SID: ss.LocalSID, TID: ss.TunnelLocalTID, Listener: ss.Listener, Birth: ss.Birth})
			var row map[string]any
			if err == nil {
				row, err = sessionTrafficRow(captured)
			}
			if err != nil {
				row = map[string]any{
					keySessionID:    int(ss.LocalSID),
					keyTunnelID:     int(ss.TunnelLocalTID),
					keySubscriberID: ss.SubscriberID,
					argListener:     originalReadListener(ss.Listener),
					keyPPPInterface: ss.PppInterface,
					keyError:        sessionReadError(err, "The original L2TP session traffic could not be read").Error(),
				}
			}
			rows = append(rows, row)
		}
	}
	return jsonResponse("l2tp session-traffic", map[string]any{
		keySessions: rows,
		keyCount:    len(rows),
	})
}

func sessionTrafficRow(captured l2tp.CapturedSession) (map[string]any, error) {
	ss, err := captured.Snapshot()
	if err != nil {
		return nil, err
	}
	if ss.PppInterface == "" {
		return nil, fmt.Errorf("l2tp: session %d has no PPP interface", ss.LocalSID)
	}
	stats, err := captured.Counters()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		keySessionID:    int(ss.LocalSID),
		keyTunnelID:     int(ss.TunnelLocalTID),
		keySubscriberID: ss.SubscriberID,
		argListener:     originalReadListener(ss.Listener),
		keyPPPInterface: ss.PppInterface,
		"rx-bytes":      stats.RxBytes,
		"tx-bytes":      stats.TxBytes,
		"rx-packets":    stats.RxPackets,
		"tx-packets":    stats.TxPackets,
		"rx-errors":     sessionCounterJSON(stats.RxErrors),
		"tx-errors":     sessionCounterJSON(stats.TxErrors),
		"rx-dropped":    sessionCounterJSON(stats.RxDropped),
		"tx-dropped":    sessionCounterJSON(stats.TxDropped),
	}, nil
}

// jsonResponse marshals payload into a plugin.StatusDone response.
// Returns the marshal error as a transport-level error so the caller
// surfaces it to the CLI.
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

// errResponse wraps err into a plugin.StatusError response.
func errResponse(err error) *plugin.Response {
	return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}
}
