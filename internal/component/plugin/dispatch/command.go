// Design: docs/architecture/api/process-protocol.md — plugin process management
// Design: docs/architecture/api/commands.md — the dispatcher takes the line with its pipe chain
// Related: ensure.go -- ze:ensure-exists chain wrapping for compound commands
// Related: plugin_call_watch.go -- callPlugin and callSubsystem, the calls that forward a command

package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/opid"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Peer-selector resolution failures (ResolveSinglePeer). Separate sentinels so a
// caller can tell "you gave me a wildcard" from "nothing matched" from "several
// matched" without string matching.
var (
	ErrNoSpecificPeer        = errors.New("command requires one specific peer")
	ErrExcludePeerSelector   = errors.New("exclusion selector cannot name one peer")
	ErrNoPeerMatchesSelector = errors.New("no peer matches selector")
	ErrAmbiguousPeerSelector = errors.New("selector matches more than one peer")
)

// ErrUnknownCommand is the cause every refusal of a line no command serves
// wraps: the unknown-command refusal (unknownCommandRefusal) and a plugin
// command whose plugin does not run (forwardRefusal, externalCommandRefusal).
// Callers branch on it with errors.Is; its text "unknown command" is also the
// first words of the unknown-command refusal, which a plugin that receives
// the refusal as text matches across the process boundary.
var ErrUnknownCommand = errors.New("unknown command")

// ErrEmptyCommand is returned when the command is empty.
var ErrEmptyCommand = errors.New("empty command")

// ErrUnauthorized is returned when a command is denied by authorization.
// Its text is plugin.UnauthorizedMessage because operators read it directly:
// the ssh exec handler prints this error, not the Response.Error below.
var ErrUnauthorized error = authorizationRefusal{}

type authorizationRefusal struct{}

func (authorizationRefusal) Error() string { return plugin.UnauthorizedMessage }

// PermissionDenied lets transport adapters classify a refusal without importing
// this server or comparing operator-facing text.
func (authorizationRefusal) PermissionDenied() bool { return true }

// unauthorizedError builds the Response.Error for a denied command. Surfaces
// that render Response.Error rather than the returned error still name the
// command, which the operator needs when a whole pipeline is denied.
func UnauthorizedError(input string) string {
	var tb textbuf.Buffer
	return tb.Str(plugin.UnauthorizedMessage).Str(": ").Str(config.DisplayCommand(input)).String()
}

// ErrPluginProcessNotRunning is returned when a plugin command targets a non-running process.
var ErrPluginProcessNotRunning = errors.New("plugin process not running")

// ErrPluginConnectionClosed is returned when the plugin's connection is no longer available.
var ErrPluginConnectionClosed = errors.New("plugin connection closed")

// AllBuiltinRPCs returns all RPCs registered via init() + RegisterRPCs().
// Includes server, handler, and editor RPCs (when their packages are imported).
func AllBuiltinRPCs() []RPCRegistration {
	return registeredRPCs
}

// LoadBuiltins registers all builtin handlers with the dispatcher.
// The wireToPath map provides the dispatch key for each handler, derived from
// the YANG command tree (WireMethod -> CLI path). pathToDesc provides the
// one-line summary each command's ze:help extension declares, and pathToHelp
// the long explanation its YANG description declares. Handlers without a YANG
// entry are skipped. The local-data commands a YANG node declares are loaded
// beside them (loadLocalData). The first name another registration already
// holds stops the load and is returned (ErrCommandHeld).
// A non-nil cmdTree MUST come from the same resolved schema as the maps. It
// carries visibility for builtins, local-data commands and plugin declarations.
func LoadBuiltins(d *Dispatcher, wireToPath, pathToDesc, pathToHelp map[string]string, pathToArgDefs map[string][]command.ArgDef, cmdTree *command.Node) error {
	d.registry.SetCommandTree(cmdTree)
	for _, reg := range AllBuiltinRPCs() {
		name := wireToPath[reg.WireMethod]
		if name == "" {
			continue // No YANG tree entry (editor-internal)
		}
		if err := d.RegisterWithOptions(name, reg.Handler, pathToDesc[name], RegisterOptions{
			Hidden:                    command.HiddenAtPath(cmdTree, strings.Fields(name)),
			ReadOnly:                  IsReadOnlyPath(name) && !reg.NotReadOnly,
			RequireExplicitAuthz:      reg.RequireExplicitAuthz,
			RequiresSelector:          reg.RequiresSelector,
			AcceptsPeerConnection:     reg.AcceptsPeerConnection,
			AcceptsDestinationSession: reg.AcceptsDestinationSession,
			PluginProxy:               reg.PluginCommand != "",
			ArgDefs:                   pathToArgDefs[name],
			Description:               pathToHelp[name],
			Owner:                     reg.WireMethod,
			Complete:                  reg.Complete,
			CompleteWithContext:       reg.CompleteWithContext,
			CompleteOnRequest:         reg.CompleteOnRequest,
			ArgumentCommandLine:       reg.ArgumentCommandLine,
			CompletePathValues:        reg.CompletePathValues,
			AuditAction:               reg.AuditAction,
			ObserveRefusal:            reg.ObserveRefusal,
			HandlerTimeout:            reg.HandlerTimeout,
			ProxyTimeout:              d.ProxyHandlerTimeout(&reg),
			AnswersCallerAtOnce:       reg.AnswersCallerAtOnce,
		}); err != nil {
			return err
		}
	}
	wireToPaths := make(map[string][]string, len(wireToPath))
	for wire, path := range wireToPath {
		wireToPaths[wire] = []string{path}
	}
	return loadLocalData(d, wireToPaths, pathToDesc, pathToHelp, pathToArgDefs, cmdTree)
}

// ErrWireMethodHeld is the refusal for a builtin RPC whose wire method another
// linked builtin already registered.
var ErrWireMethodHeld = errors.New("wire method registered by two builtins")

// loadBuiltinsWithAliases registers the builtin handlers regs with the
// dispatcher, including all YANG command aliases for each wire method, and
// the local-data commands a YANG node declares (loadLocalData). When
// cmdTree is non-nil, commands whose YANG path passes through a
// ze:ensure-exists node are wrapped to auto-ensure the parent resource and
// rollback on failure.
//
// It refuses a wire method two registrations carry (ErrWireMethodHeld) and a
// command name two registrations reach (ErrCommandHeld), so neither owner can
// take the other's command by registering later. The server MUST NOT serve
// after a refusal.
func LoadBuiltinsWithAliases(d *Dispatcher, regs []RPCRegistration, wireToPaths map[string][]string, pathToDesc, pathToHelp map[string]string, pathToArgDefs map[string][]command.ArgDef, cmdTree *command.Node) error {
	d.registry.SetCommandTree(cmdTree)
	wireToHandler := make(map[string]Handler, len(regs))
	wireSeen := make(map[string]bool, len(regs))
	for _, reg := range regs {
		if wireSeen[reg.WireMethod] {
			return fmt.Errorf("%w: %s", ErrWireMethodHeld, reg.WireMethod)
		}
		wireSeen[reg.WireMethod] = true
		if reg.Handler != nil {
			wireToHandler[reg.WireMethod] = reg.Handler
		}
	}

	for _, reg := range regs {
		paths := wireToPaths[reg.WireMethod]
		if len(paths) == 0 {
			continue
		}
		for _, name := range paths {
			handler := reg.Handler
			if chain := BuildEnsureChain(cmdTree, name, wireToHandler); len(chain) > 0 {
				handler = WrapWithEnsureChain(handler, chain)
			}
			if err := d.RegisterWithOptions(name, handler, pathToDesc[name], RegisterOptions{
				Hidden:                    command.HiddenAtPath(cmdTree, strings.Fields(name)),
				ReadOnly:                  IsReadOnlyPath(name) && !reg.NotReadOnly,
				RequireExplicitAuthz:      reg.RequireExplicitAuthz,
				RequiresSelector:          reg.RequiresSelector,
				AcceptsPeerConnection:     reg.AcceptsPeerConnection,
				AcceptsDestinationSession: reg.AcceptsDestinationSession,
				PluginProxy:               reg.PluginCommand != "",
				ArgDefs:                   pathToArgDefs[name],
				Description:               pathToHelp[name],
				Owner:                     reg.WireMethod,
				Complete:                  reg.Complete,
				CompleteWithContext:       reg.CompleteWithContext,
				CompleteOnRequest:         reg.CompleteOnRequest,
				ArgumentCommandLine:       reg.ArgumentCommandLine,
				CompletePathValues:        reg.CompletePathValues,
				AuditAction:               reg.AuditAction,
				ObserveRefusal:            reg.ObserveRefusal,
				HandlerTimeout:            reg.HandlerTimeout,
				ProxyTimeout:              d.ProxyHandlerTimeout(&reg),
				AnswersCallerAtOnce:       reg.AnswersCallerAtOnce,
			}); err != nil {
				return err
			}
		}
	}
	return loadLocalData(d, wireToPaths, pathToDesc, pathToHelp, pathToArgDefs, cmdTree)
}

// LegacyReadRoots are the noun-first tree roots that answer a read and are not
// canonical verbs. They predate the verb-first grammar and still root commands,
// so authorization must still call them reads. `event` and `command` were
// migrated to `show event list` / `system command list`, so neither is here.
//
// This is not a verb list and it MUST NOT grow one: a new read command is
// rooted at a read verb, which command.IsReadOnlyVerb already answers for
// (docs/architecture/cli/command-verbs.md, "Read verbs and their guarantee").
var LegacyReadRoots = map[string]bool{
	"validate": true,
	"help":     true,
	"system":   true,
	"plugin":   true,
	"rib":      true,
}

// IsReadOnlyPath returns true if the command path starts with a read-only verb.
// The verb half of the answer comes from command.Verbs, the canonical
// vocabulary, so a verb whose role changes there changes the authorization
// section this path lands in. The legacy noun-first roots are the rest.
func IsReadOnlyPath(path string) bool {
	verb, _, _ := strings.Cut(path, " ")
	if command.IsReadOnlyVerb(verb) {
		return true
	}
	return LegacyReadRoots[verb]
}

// Handler processes a command and returns a response.
type Handler func(ctx *CommandContext, args command.ValidatedArgs) (*plugin.Response, error)

// CommandContext provides access to reactor and session state.
// Dependencies are accessed through Server; per-request state is stored directly.
type CommandContext struct {
	Server            Runtime           // Gateway to daemon runtime state (reactor, dispatcher, etc.)
	Process           *process.Process  // The API process (for session state)
	RequestContext    context.Context   // Request-scoped context from the trusted transport.
	Peer              string            // Peer selector: "*" for all, or specific peer selector value. Empty = "*"
	Username          string            // Authenticated username; authz.Store denies an empty one.
	RemoteAddr        string            // Remote address of the client (e.g., SSH peer IP:port)
	Surface           string            // Trusted caller surface for audit attribution.
	Authorizer        plugin.Authorizer // Request-carried policy generation; nil uses the dispatcher's live policy.
	Meta              map[string]any    // Route metadata from UpdateRoute RPC; nil if not set.
	SourcePolicyEpoch uint64            // Original received provenance from UpdateRoute RPC, not route metadata.
	PeerOwner         uint64            // Original constrained peer; zero with ConnectionID means unbound.
	ConnectionID      uint64            // Captured physical session, never a destination replay token.
	Selectors         map[string]string // Extracted typed selector values, keyed by selector keyword.
	// Sender says who issued this command, and every path that builds a
	// CommandContext states it: plugin.SenderOf(proc.Name()) on the plugin
	// server's own dispatch paths, plugin.OperatorSender() on the operator
	// surfaces, and plugin.EngineSender() for a command the engine issues for
	// no process (dispatch.go, dispatch_registry.go, cmd/ze/hub).
	//
	// A peer's `bus { receive { ... } }` block is evaluated against
	// it, so a guard that puts a message on a peer's wire reads THIS field and
	// nothing else. Process above answers a different question, which is the RPC
	// session the command arrived on. One guard consults it: InstanceRefusal
	// reads the network instance the operator pinned that process to.
	//
	// The zero value means nobody said. It is refused rather than read as the
	// operator, so a dispatch path added later cannot inherit the operator's
	// authority by omission (ai/rules/evidence.md,
	// internal/component/bgp/reactor/send_permission.go).
	Sender plugin.Sender
	// BusCLIMessage is the normalized cli:<command> [args...] message gated by
	// dispatch-command or dispatch-command-args for a plugin sender. Peer-scoped
	// command handlers check send > to targets against this message (Q-T5).
	BusCLIMessage string
	// BusCLIReportMessage is the bounded cli:<command> label reported in refusal
	// errors and metrics when BusCLIMessage target enforcement refuses a peer.
	BusCLIReportMessage string
	// RendersResidualChain is the caller's rendering statement
	// (plugin.CallerIdentity.RendersResidualChain): true leaves the residual
	// pipe chain to the surface that renders the answer. False, the zero
	// value, is the guard: Dispatch applies that chain, so a caller that says
	// nothing receives the answer the chain asked for.
	RendersResidualChain bool

	// Instance is the network instance the command runs in: the one its line
	// names, else the one RunningInstance gives a bare line, else "". The
	// engine sets it once the line is read. Only a command that declares the
	// instance form (command.RegisterInstanceCommand) runs with one, and its
	// handler MUST answer for that instance alone.
	Instance string

	// NetworkInstance is the RPC-level network-instance scope validated and
	// stamped by enforceEndpointNetworkInstance for BGP engine RPCs
	// (update-route, dispatch-command, dispatch-command-args). RunningInstance
	// turns it into the Instance of a bare line. Empty means the default
	// network instance or no scope: only the pin of Process tells them apart.
	NetworkInstance string

	// pipeOperations is the declared list of the line Dispatch is running:
	// the operations the command declares, in chain order. Only the engine
	// sets it, Dispatch from the partition and the RPC route (wrapHandler)
	// from the operations its argument judgment staged, so no caller can
	// hand a handler an operation the line did not hold.
	pipeOperations []command.PipeOperation
}

// PipeOperations answers a copy of the operations the dispatched command
// declares, in the order typed, which its handler computes with before the
// answer exists. A plugin's command receives the same list through the
// request routeToProcess sends.
func (c *CommandContext) PipeOperations() []command.PipeOperation {
	if c == nil {
		return nil
	}
	return append([]command.PipeOperation(nil), c.pipeOperations...)
}

// SetPipeOperations sets the declared pipe operations on c.
func (c *CommandContext) SetPipeOperations(ops []command.PipeOperation) {
	if c == nil {
		return
	}
	c.pipeOperations = ops
}

// Reactor returns the BGP reactor lifecycle interface via Server.
// Nil-safe: returns nil if Server is nil.
func (c *CommandContext) Reactor() plugin.ReactorLifecycle {
	if c.Server == nil {
		return nil
	}
	return c.Server.Reactor()
}

// ProtocolReactor returns a named protocol reactor from the Coordinator.
// Callers type-assert to the protocol-specific interface they need.
// Nil-safe: returns nil if Server is nil or protocol not registered.
func (c *CommandContext) ProtocolReactor(name string) any {
	if c.Server == nil {
		return nil
	}
	return c.Server.ReactorFor(name)
}

// Dispatcher returns the command dispatcher via Server. Nil-safe: returns nil if Server is nil.
func (c *CommandContext) Dispatcher() *Dispatcher {
	if c.Server == nil {
		return nil
	}
	return c.Server.Dispatcher()
}

// CommitManager returns the commit manager via Server. Nil-safe: returns nil if Server is nil.
func (c *CommandContext) CommitManager() any {
	if c.Server == nil {
		return nil
	}
	return c.Server.CommitManager()
}

// Context returns the request context for this command.
// Nil-safe: falls back from request -> server -> background.
func (c *CommandContext) Context() context.Context {
	if c != nil && c.RequestContext != nil {
		return c.RequestContext
	}
	if c != nil && c.Server != nil {
		if serverCtx := c.Server.Context(); serverCtx != nil {
			return serverCtx
		}
	}
	return context.Background()
}

// OpID returns the operation correlation ID attached to this command's context,
// or "" when none is present. Nil-safe.
func (c *CommandContext) OpID() string {
	if c == nil {
		return ""
	}
	return opid.From(c.Context())
}

// OriginContext captures original producer authority for local route commands.
// Ordinary control/read commands keep Context without an extra process token.
// An omitted/mismatched Process is an explicit failed capture, never operator.
func (c *CommandContext) OriginContext() context.Context {
	ctx := c.Context()
	if c == nil {
		return ctx
	}
	name, named := c.Sender.Issuer()
	if !named {
		return ctx
	}
	if c.Process == nil {
		return plugin.WithOriginProducerContext(ctx, plugin.SelectedOwner{}, errors.New("origin producer process is missing"))
	}
	if c.Process.Name() != name {
		return plugin.WithOriginProducerContext(ctx, plugin.SelectedOwner{}, errors.New("origin producer process does not match sender"))
	}
	owner, err := c.Process.SelectedOwner()
	return plugin.WithOriginProducerContext(ctx, owner, err)
}

// requireDaemon returns the reactor of the running daemon, or the refusal a
// daemon-wide command owes in a process that serves commands without one (the
// standalone web interface). A daemon that runs no BGP still has a reactor
// here, its Coordinator, so a BGP command MUST use RequireBGP instead.
func RequireDaemon(ctx *CommandContext) (plugin.ReactorLifecycle, *plugin.Response, error) {
	r := ctx.Reactor()
	if r == nil {
		fault := opererr.New(
			"no Ze daemon is running in this process",
			"The process serves commands without a daemon, so there is nothing to report on or reload",
			"ze start",
		)
		return nil, plugin.OperatorErrorResponse(fault), fault
	}
	return r, nil, nil
}

// ResolveSinglePeer resolves the command's peer selector to exactly one peer
// address, accepting every form the selector vocabulary defines -- an address,
// a configured peer NAME, an `as<N>` ASN, a glob -- not only an IP literal.
//
// action names the command in error text ("raw", "pause", ...).
//
// Why this exists: the peer-scoped commands split into two camps. `teardown`
// and `flush` each carried their own hand-rolled "not an IP, try the name"
// loop, while `raw`, `pause`, `resume`, `clear soft` and `delete bgp peer` went
// straight to netip.ParseAddr and rejected the very selector their YANG leaf
// advertises (the selector leaf of ze-raw-cmd.yang). An operator who
// configured `peer peer1 { ... }` and typed `peer peer1 raw ...` got
// "invalid peer address". This is the one resolver for all of them, so the two
// existing copies stop being two and a sixth cannot appear
// (ai/rules/evidence.md).
//
// The wildcard is REFUSED, deliberately and by name. Every caller acts on a
// single session -- injecting raw bytes, pausing a read loop -- and silently
// fanning that across every peer is a footgun, so `*` is rejected with the
// selector quoted rather than being allowed to mean something surprising
// (ai/rules/evidence.md). An ambiguous selector that matches several
// peers is refused the same way: this returns ONE peer or an error, never a
// guess at which one was meant.
//
// An EXCLUSION selector ("!edge1", "!as65001", "!10.0.0.0/24") is refused on
// the same grounds -- see the comment on the check below for why a set
// complement cannot address a single destructive action.
//
// Arity, not vocabulary, is what separates this from cmd/peer's
// filterPeersBySelectorValue. That one FILTERS a list for `show`, where a
// complement is a perfectly good answer and "!edge1" legitimately returns
// several peers. This one must name one target for a destructive verb, so it
// accepts the same selector spellings and a strictly narrower set of meanings.
//
// Only the peers of the network instance the command runs in count
// (PeersMatching). The address it answers names a peer in that instance alone:
// another instance can have a different peer at the same address.
func ResolveSinglePeer(ctx *CommandContext, action string) (netip.Addr, *plugin.Response, error) {
	if _, errResp, err := RequireBGP(ctx, "there is no BGP peer for this command to act on"); err != nil {
		return netip.Addr{}, errResp, err
	}

	sel := ctx.PeerSelector()
	if sel == "" {
		var tb textbuf.Buffer
		msg := tb.Str(action).Str(" requires one specific peer, got ").Quoted(sel).
			Str("; use a peer address or a configured peer name").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, ErrNoSpecificPeer
	}
	if sel == "*" {
		var tb textbuf.Buffer
		msg := tb.Str(action).Str(" requires one specific peer, got ").Quoted(sel).
			Str("; use a peer address or a configured peer name").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, ErrNoSpecificPeer
	}

	parsed := selector.ParseDefault(sel)

	// An EXCLUSION selector is refused for the same reason `*` is, only more
	// sharply. "!edge1" names a SET -- every peer except edge1 -- while every
	// caller here acts on exactly one session, so the two cannot be reconciled:
	// in a two-peer topology "!edge1" would resolve to precisely one peer and
	// silently tear down / delete / pause the OTHER one, and the same command
	// would start erroring the day a third peer is configured. A destructive
	// command whose target depends on how many peers happen to exist is not an
	// interface, so this refuses the whole exclusion family up front rather than
	// resolving it (ai/rules/evidence.md).
	//
	// The string check catches the forms ParseDefault cannot type: Parse rejects
	// "!*", "!" and "!a,b", and ParseDefault turns a parse error into
	// PeerName(s), so those would otherwise fall through to "no peer matches
	// selector "!*"" -- an accurate refusal with unusable advice, since it sends
	// the operator looking for a peer literally named "!*"
	// (ai/rules/cli.md, leg 3 must be TRUE).
	excludeRefusal := func() (netip.Addr, *plugin.Response, error) {
		var tb textbuf.Buffer
		msg := tb.Str(action).Str(": selector ").Quoted(sel).
			Str(" excludes peers instead of naming one; this command acts on a single peer, so give its address or configured name (see `show bgp`)").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, ErrExcludePeerSelector
	}
	if parsed.IsExclude() {
		return excludeRefusal()
	}
	if strings.HasPrefix(strings.TrimSpace(sel), "!") {
		return excludeRefusal()
	}

	found := PeersMatching(ctx, parsed)
	matched := make([]netip.Addr, 0, len(found))
	for i := range found {
		matched = append(matched, found[i].Address)
	}

	switch len(matched) {
	case 1:
		if errResp, err := PermitSenderPeer(ctx, matched[0]); err != nil {
			return netip.Addr{}, errResp, err
		}
		return matched[0], nil, nil
	case 0:
		// An ADDRESS that matches no current peer is passed through unchanged.
		// That is the pre-existing contract every caller was written against:
		// the handler downstream (PausePeer, RemovePeer, ...) owns "no such
		// peer" and reports it with its own context, and several unit tests
		// drive these handlers with an empty peer table on purpose. Only a
		// NON-address selector -- a name, an ASN, a glob -- has to resolve here,
		// because there is nothing downstream that could interpret it.
		if ip, perr := netip.ParseAddr(sel); perr == nil {
			if errResp, err := PermitSenderPeer(ctx, ip); err != nil {
				return netip.Addr{}, errResp, err
			}
			return ip, nil, nil
		}
		var tb textbuf.Buffer
		msg := tb.Str(action).Str(": no peer matches selector ").Quoted(sel).
			Str("; use a peer address or a configured peer name (see `show bgp`)").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, ErrNoPeerMatchesSelector
	default:
		var tb textbuf.Buffer
		msg := tb.Str(action).Str(": selector ").Quoted(sel).Str(" matches ").Int(int64(len(matched))).
			Str(" peers; it must identify exactly one").String()
		return netip.Addr{}, &plugin.Response{Status: plugin.StatusError, Error: msg}, ErrAmbiguousPeerSelector
	}
}

// SenderCLIToAll reports whether a plugin CLI sender has an unrestricted
// send > to target set (or whether the caller is not a plugin CLI dispatch).
// Plural peer handlers use this to decide whether "*" may act on all peers or
// must be narrowed to the sender's permitted peers (Q-T5, AC-33).
func SenderCLIToAll(ctx *CommandContext) bool {
	if ctx == nil {
		return true
	}
	if ctx.Server == nil {
		return true
	}
	if ctx.BusCLIMessage == "" {
		return true
	}
	issuer, isProc := ctx.Sender.Issuer()
	// refuse-by-default: guards Dispatcher.Dispatch -- non-process callers (operator or internal RPC) are outside plugin bus target scoping.
	if !isProc {
		return true
	}
	senderPath := plugin.EndpointPath(issuer)
	compiled := ctx.Server.DeliveryGraph().Compiled()
	if compiled == nil {
		return true
	}
	f := compiled.Filter(senderPath)
	if f == nil {
		return true
	}
	rule := LongestMatchingCLISendRule(f, ctx.BusCLIMessage)
	if rule == nil {
		return false
	}
	return rule.ToAll && !rule.ToNone
}

// PermitSenderPeer enforces the compiled bus send > to target restriction for a
// plugin-dispatched CLI command targeting peer addr (Q-T5, AC-33). Returns nil
// for operator or internal-RPC senders and for non-CLI dispatch paths such as
// update-route (which enforces peer targets through BGP's send permission gate).
func PermitSenderPeer(ctx *CommandContext, addr netip.Addr) (*plugin.Response, error) {
	senderPath, peerPath, rule, refused := findSenderPeerRefusal(ctx, addr)
	if refused {
		return refuseSenderPeerTarget(ctx, senderPath, peerPath, rule)
	}
	return nil, nil //nolint:nilnil // permitted peer carries no error response or error; callers branch on err != nil
}

func findSenderPeerRefusal(ctx *CommandContext, addr netip.Addr) (string, string, *busgraph.BusCompiledSendRule, bool) {
	if ctx == nil {
		return "", "", nil, false
	}
	if ctx.Server == nil {
		return "", "", nil, false
	}
	if ctx.BusCLIMessage == "" {
		return "", "", nil, false
	}
	issuer, isProc := ctx.Sender.Issuer()
	// refuse-by-default: guards ResolveSinglePeer -- non-process callers (operator or internal RPC) are outside plugin bus target scoping.
	if !isProc {
		return "", "", nil, false
	}
	senderPath := plugin.EndpointPath(issuer)
	peerPath := "/bgp/ip/" + addr.String()
	compiled := ctx.Server.DeliveryGraph().Compiled()
	if compiled == nil {
		return "", "", nil, false
	}
	f := compiled.Filter(senderPath)
	if f == nil {
		return "", "", nil, false
	}
	ok, reason := compiled.MaySend(senderPath, ctx.BusCLIMessage, peerPath)
	if ok {
		return "", "", nil, false
	}
	if reason == busgraph.SendRefusedDestination {
		if canonPath := ctx.Server.DeliveryGraph().ParticipantPathForAddr(addr.String()); canonPath != "" && canonPath != peerPath {
			if canonOK, _ := compiled.MaySend(senderPath, ctx.BusCLIMessage, canonPath); canonOK {
				return "", "", nil, false
			}
		}
	}
	rule := LongestMatchingCLISendRule(f, ctx.BusCLIMessage)
	if reason == busgraph.SendRefusedDestination {
		if compiled.Filter(peerPath) == nil {
			if rule != nil && rule.ToAll && !rule.ToNone {
				return "", "", nil, false
			}
		}
	}
	return senderPath, peerPath, rule, true
}

// RefuseSenderAllPeers builds the Reason 3 refusal when a restricted plugin CLI
// sender targets "*" and zero peers fall inside its compiled send > to set.
func RefuseSenderAllPeers(ctx *CommandContext) (*plugin.Response, error) {
	issuer, _ := ctx.Sender.Issuer()
	senderPath := plugin.EndpointPath(issuer)
	var rule *busgraph.BusCompiledSendRule
	if ctx.Server != nil {
		if compiled := ctx.Server.DeliveryGraph().Compiled(); compiled != nil {
			rule = LongestMatchingCLISendRule(compiled.Filter(senderPath), ctx.BusCLIMessage)
		}
	}
	return refuseSenderPeerTarget(ctx, senderPath, "*", rule)
}

func refuseSenderPeerTarget(
	ctx *CommandContext,
	senderPath, targetPath string,
	rule *busgraph.BusCompiledSendRule,
) (*plugin.Response, error) {
	listSource := ""
	if rule != nil {
		listSource = FirstOriginSource(rule.ToOrigin)
	}
	reportMsg := ctx.BusCLIReportMessage
	if reportMsg == "" {
		reportMsg = ctx.BusCLIMessage
	}
	refusal := FormatBusTargetRefusal(senderPath, targetPath, reportMsg, listSource)
	ReportBusSendRefusal(senderPath, reportMsg, refusal.Problem(), refusal.Fix())
	return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, refusal
}

// peersOfCommandInstance returns the peers of the network instance the command
// runs in, the default one for a bare command. A reactor that does not know
// instances has peers of the default one alone.
func peersOfCommandInstance(ctx *CommandContext) []plugin.PeerInfo {
	r := ctx.Reactor()
	if r == nil {
		return nil
	}
	instance := ctx.Instance
	if instance == "" {
		instance = ctx.NetworkInstance
	}
	if scoped, ok := r.(plugin.ReactorInstanceIntrospector); ok {
		return scoped.PeersInInstance(instance)
	}
	if instance == "" {
		return r.Peers()
	}
	if instance == networkinstance.DefaultName {
		return r.Peers()
	}
	return nil
}

// PeersMatching returns every configured peer the selector names in the network
// instance the command runs in (peersOfCommandInstance).
//
// It is the plural sibling of ResolveSinglePeer, and the two share one matcher
// on purpose: a caller that acts on a SUBSET of the fan-out has to resolve the
// same selector vocabulary a caller acting on one peer resolves, and a third
// hand-rolled loop is how "!edge1" came to mean two different things in two
// commands (see selectorMatchesPeer below).
//
// Returns nil when no reactor is attached, which is a context with nothing to
// select from rather than an empty selection.
func PeersMatching(ctx *CommandContext, sel *selector.Selector) []plugin.PeerInfo {
	if sel == nil {
		return nil
	}
	peers := peersOfCommandInstance(ctx)
	var out []plugin.PeerInfo
	for i := range peers {
		if SelectorMatchesPeer(sel, &peers[i]) {
			out = append(out, peers[i])
		}
	}
	return out
}

// SelectorMatchesPeer applies the selector to one peer, mirroring the kind
// handling the peer-listing commands use (cmd/peer's filterPeersBySelectorValue)
// so a selector means the same thing whichever command consumes it.
//
// The exclude flag is applied HERE for the name and ASN kinds, and only there.
// Selector.Matches already negates internally for the address-shaped kinds
// (KindAddr, KindAddrs, KindGlob) but returns a flat false for KindName and
// KindASN, because IP-only matching cannot answer them -- so those two arms
// own the negation. Returning the raw comparison instead INVERTS them: "!edge1"
// matched edge1 and "!as65001" matched the peer inside AS 65001, which is the
// opposite of what the operator typed. ResolveSinglePeer now refuses exclusion
// selectors outright, so nothing reaches here with one today; the polarity is
// still correct rather than merely unreachable, because a future caller reading
// the doc line above has every right to expect the parity it claims
// (ai/rules/evidence.md).
func SelectorMatchesPeer(sel *selector.Selector, p *plugin.PeerInfo) bool {
	var match bool
	// Only name and ASN selectors need peer metadata; Matches owns address matching.
	//exhaustive:ignore
	switch sel.SelectorKind() {
	case selector.KindName:
		match = p.Name == sel.NameValue()
	case selector.KindASN:
		// A peer whose AS is not yet negotiated matches no AS selector.
		asn, known := p.PeerAS.ASN()
		match = known && asn == sel.ASNValue()
	default:
		return sel.Matches(p.Address)
	}
	if sel.IsExclude() {
		return !match
	}
	return match
}

// PeerSelector returns the effective neighbor selector.
// Returns "*" if no neighbor was specified.
func (c *CommandContext) PeerSelector() string {
	if c.Peer == "" {
		return "*"
	}
	return c.Peer
}

// Selector returns the extracted typed selector value for keyword `name`.
// Nil-safe. Lookup is case-insensitive.
func (c *CommandContext) Selector(name string) string {
	if c == nil {
		return ""
	}
	if c.Selectors == nil {
		return ""
	}
	return c.Selectors[strings.ToLower(name)]
}

// ArgsOrSelector answers the positional arguments a handler reads for the
// value its YANG leaf named leaf declares, whichever form the operator used.
//
// Three forms reach a handler. `<value>` alone is answered as it is. `<leaf>
// <value>`, keyword before value (ai/rules/cli.md), is what the web admin form
// posts (commandArguments, internal/component/web/handler_admin.go): the
// dispatcher validates the pair (command.ValidateArgs) and still hands both
// tokens over, so the keyword is dropped here and the value leads. A value the
// dispatcher bound as a typed selector, because the leaf shares its name with
// a key token of the command (matchCommandTokens), reaches the handler as no
// argument at all and is answered from Selectors. A handler that reads args[0]
// therefore answers every form through this one line. Nil-safe.
func (c *CommandContext) ArgsOrSelector(args []string, leaf string) []string {
	if len(args) >= 2 && strings.EqualFold(args[0], leaf) {
		return args[1:]
	}
	if len(args) > 0 {
		return args
	}
	if value := c.Selector(leaf); value != "" {
		return []string{value}
	}
	return args
}

// Command represents a registered command with metadata.
//
// A Command is past the 160-byte rangeValCopy bound .golangci.yml
// sets. A loop over a []Command therefore ranges by index and takes the address
// of the element, rather than copying it.
type Command struct {
	Name    string
	Handler Handler
	// Owner names the registration that holds this command: the wire method of
	// the builtin RPC that serves it. A second registration of the same name is
	// refused, and the refusal names this owner. Empty means the caller declared
	// no owner, which only a test or a tool surface does.
	Owner string
	// ShortHelp is the one-line SUMMARY of the command, from its YANG ze:help
	// extension. Every surface that shows the command on one line reads it.
	ShortHelp string
	// Description is the explanation this command's own help page prints, from its
	// YANG description statement. Empty means the command declares no explanation, and
	// the help page then prints the summary alone. It is NEVER read as a
	// summary, and no one-line surface reads it at all.
	Description               string
	ReadOnly                  bool             // True if command only reads state (safe for "ze show")
	RequireExplicitAuthz      bool             // True if command requires an explicit default-deny RBAC grant.
	Hidden                    bool             // Hidden from discovery; full-path execution remains available.
	RequiresSelector          bool             // True if command requires an explicit selector instead of implicit/all scope
	AcceptsPeerConnection     bool             // Registration-owned opt-in for physical peer constraints.
	AcceptsDestinationSession bool             // Opt-in for original destination-session constraints.
	ArgDefs                   []command.ArgDef // Typed argument definitions from YANG leaves.
	// Complete answers the values the command's argument may take, from the
	// daemon's runtime state (arg_completion.go). Nil means the command
	// declares none, and its argument completes from its YANG leaves alone.
	Complete ArgCompleter
	// CompleteWithContext is the second completer form, taking the caller's
	// CommandContext, an ArgCompletionRequest, and returning candidates or an
	// error.
	CompleteWithContext ContextArgCompleter
	// CompleteOnRequest marks a command whose live candidates are queried only
	// on Tab or '?', not while typing.
	CompleteOnRequest bool
	// ArgumentCommandLine declares that the command's ze:rest-of-line leaf
	// holds an inner operational command line.
	ArgumentCommandLine bool
	// CompletePathValues lists path-value leaf names on ancestors completed by
	// CompleteWithContext.
	CompletePathValues []string
	// AuditAction is the audit action a successful run of this command records
	// (recordCommandAudit), from its builtin RPC registration. Empty means the
	// command records no audit entry.
	AuditAction string
	// ObserveRefusal is told of each refusal of this command (reportRefusal),
	// from its builtin RPC registration. Nil means that nobody is told.
	ObserveRefusal RefusalObserver
	// HandlerTimeout optionally returns the execution timeout budget for a
	// single invocation of this command. Nil uses the dispatcher default.
	HandlerTimeout func(command.ValidatedArgs) time.Duration
	// AnswersCallerAtOnce states that this command answers its caller directly
	// and creates no tracked task.
	AnswersCallerAtOnce bool
	// ProxyTimeout answers, for a builtin that proxies to a plugin command,
	// the budget the bound that plugin declared for it needs
	// (proxyHandlerTimeout). It only raises the operator default of an
	// operator dispatch (resolveHandlerTimeout). Nil means the builtin proxies
	// to no plugin command.
	ProxyTimeout func() time.Duration
}

// HasCompleter reports whether c declares either form of argument completer.
func (c *Command) HasCompleter() bool {
	if c == nil {
		return false
	}
	if c.Complete != nil {
		return true
	}
	return c.CompleteWithContext != nil
}

// TakesInlineSelector reports whether Dispatch would consume an INLINE selector
// token for this command -- the `show bgp peer <selector> detail` shape, where
// the value sits between the resource token and a later action token rather
// than trailing the whole path. The selector is the leaf named `selector`; a
// command whose only mandatory string is another leaf answers false.
//
// It answers with the dispatcher's OWN predicate (implicitSelectorDef over the
// command's key tokens and ArgDefs) rather than a second hardcoded list, so a
// caller that builds a command string cannot drift from what Dispatch accepts
// (ai/rules/evidence.md). Callers outside the dispatcher -- notably
// the MCP tool generator, which must decide whether to advertise a `peer`
// argument at all and where to splice its value -- rely on this.
//
// A single-token command can never carry an inline selector: matchCommandTokens
// only reaches the implicit-selector branch while keyIdx+1 < len(keyTokens), so
// there is no interior position to splice into.
func (c *Command) TakesInlineSelector() bool {
	if c == nil {
		return false
	}
	keyTokens := strings.Fields(c.Name)
	if len(keyTokens) < 2 {
		return false
	}
	return implicitSelectorDef(keyTokens, c.ArgDefs) != nil
}

// RegisterOptions holds optional settings for command registration.
type RegisterOptions struct {
	Hidden                    bool                                      // Schema visibility, including hidden ancestors.
	ReadOnly                  bool                                      // True if command only reads state
	RequireExplicitAuthz      bool                                      // True if command requires an explicit default-deny RBAC grant.
	RequiresSelector          bool                                      // True if the command requires an explicit selector value
	AcceptsPeerConnection     bool                                      // Registration-owned opt-in for physical peer constraints.
	AcceptsDestinationSession bool                                      // Opt-in for original destination-session constraints.
	PluginProxy               bool                                      // True if this builtin proxies to a plugin command (allows plugin to register same name)
	ArgDefs                   []command.ArgDef                          // Typed argument definitions from YANG leaves
	Description               string                                    // The long explanation the command's own help page prints (empty = none declared)
	Owner                     string                                    // The wire method of the builtin RPC registering the command (empty = none declared)
	Complete                  ArgCompleter                              // The argument completer the builtin RPC declares (nil = none declared)
	CompleteWithContext       ContextArgCompleter                       // Context-aware argument/path-value completer (nil = none declared)
	CompleteOnRequest         bool                                      // Live candidates fetched on explicit Tab/'?' only
	ArgumentCommandLine       bool                                      // Rest-of-line leaf holds an inner operational command line
	CompletePathValues        []string                                  // Path-value leaf names completed by CompleteWithContext
	AuditAction               string                                    // The audit action a successful run records (empty = no audit entry)
	ObserveRefusal            RefusalObserver                           // The observer of the command's refusals (nil = none declared)
	HandlerTimeout            func(command.ValidatedArgs) time.Duration // Optional per-command execution timeout hook
	ProxyTimeout              func() time.Duration                      // The budget a plugin proxy's declared bound needs (nil = proxies to no plugin command)
	AnswersCallerAtOnce       bool                                      // Command answers caller directly and creates no task
}

// ErrCommandHeld is the refusal Dispatcher.RegisterWithOptions returns for a
// command name another registration already holds.
var ErrCommandHeld = errors.New("command name already registered")

// ErrSelectorLeafMissing identifies a peer guard its command's model cannot satisfy.
var ErrSelectorLeafMissing = errors.New("the command model has no selector leaf")

// ErrArgumentCommandLineRequiresRestLeaf identifies an ArgumentCommandLine
// declaration whose command declares no ze:rest-of-line leaf.
var ErrArgumentCommandLineRequiresRestLeaf = errors.New("ArgumentCommandLine requires a ze:rest-of-line leaf")

// builtinCommandEntry caches a registered builtin command's key, handler
// record, and pre-split key tokens in longest-key-first order.
type builtinCommandEntry struct {
	key       string
	cmd       *Command
	keyTokens []string
}

// Dispatcher routes commands to handlers.
type Dispatcher struct {
	commands         map[string]*Command
	sortedKeys       []string                         // sorted keys for longest-match lookup (longest first)
	byFirstWord      map[string][]builtinCommandEntry // sortedKeys partitioned by lowercase first word, longest first
	maxTokens        int                              // max token count among registered builtin command keys
	registry         *CommandRegistry                 // Plugin commands
	pending          *PendingRequests                 // In-flight plugin requests
	subsystems       SubsystemRouter                  // Forked subsystem processes
	sessions         *SessionManager                  // Interactive command sessions
	hungHandlers     HungHandlerTracker               // Timed-out builtin handler ring and active counter
	refusals         refusalReporter                  // Refusals on their way to the commands' observers
	authorizer       aaa.Authorizer                   // Authorization checker (nil = allow all)
	accountant       aaa.Accountant                   // Accounting recorder (nil = disabled)
	audit            audit.Recorder                   // Local audit recorder (nil = disabled)
	handlerTimeoutMu sync.RWMutex
	handlerTimeout   time.Duration
}

// NewDispatcher creates a new command dispatcher.
func NewDispatcher() *Dispatcher {
	return &Dispatcher{
		commands:    make(map[string]*Command),
		byFirstWord: make(map[string][]builtinCommandEntry),
		registry:    NewCommandRegistry(),
		pending:     NewPendingRequests(),
		sessions:    newSessionManager(),
	}
}

// SetAuthorizer sets the authorization checker for the dispatcher.
// When set, all commands are checked against the authorizer before execution.
func (d *Dispatcher) SetAuthorizer(a aaa.Authorizer) {
	d.authorizer = a
}

// SetAccountingHook sets the accounting recorder for the dispatcher.
// When set, command START/STOP records are sent for every dispatched command.
// Accounting failures never deny execution; bounded queues may delay admission.
func (d *Dispatcher) SetAccountingHook(h aaa.Accountant) {
	d.accountant = h
}

// SetAuditRecorder sets the structured audit recorder for mutation commands.
func (d *Dispatcher) SetAuditRecorder(recorder audit.Recorder) {
	d.audit = recorder
}

// AuditRecorder returns the structured audit recorder configured on the dispatcher.
func (d *Dispatcher) AuditRecorder() audit.Recorder {
	return d.audit
}

// Subsystems returns the subsystem router.
func (d *Dispatcher) Subsystems() SubsystemRouter {
	return d.subsystems
}

// SetSubsystems sets the subsystem router.
func (d *Dispatcher) SetSubsystems(sm SubsystemRouter) {
	d.subsystems = sm
}

// Registry returns the plugin command registry.
func (d *Dispatcher) Registry() *CommandRegistry {
	return d.registry
}

// Pending returns the pending requests tracker.
func (d *Dispatcher) Pending() *PendingRequests {
	return d.pending
}

// Register adds a builtin command handler with no options and no declared
// owner. It refuses a name already held, as RegisterWithOptions does.
func (d *Dispatcher) Register(name string, handler Handler, help string) error {
	return d.RegisterWithOptions(name, handler, help, RegisterOptions{})
}

// RegisterWithOptions adds a builtin command handler with additional options,
// and marks the name builtin in the plugin registry so no plugin shadows it.
//
// A name another registration already holds is refused with ErrCommandHeld,
// naming the holder, and the holder keeps the name. The order init() runs in
// across packages is not controlled, so a silent overwrite would let whichever
// owner registered last take the other's command.
func (d *Dispatcher) RegisterWithOptions(name string, handler Handler, help string, opts RegisterOptions) error {
	// Store with lowercase key for case-insensitive matching.
	key := strings.ToLower(name)
	if holder, held := d.commands[key]; held {
		return heldCommandError(name, holder.Owner)
	}
	// A command whose parent registers a view named like its last word would
	// leave that view reachable only through the pipe, because the word typed
	// after the parent runs the child first. Every init() has declared its
	// views by now, so this side of the pair is the one registered second.
	if err := command.RegisterCommandPath(name); err != nil {
		return err
	}
	cmd := &Command{
		Name:                      name,
		Handler:                   handler,
		Owner:                     opts.Owner,
		ShortHelp:                 help,
		Description:               opts.Description,
		ReadOnly:                  opts.ReadOnly,
		RequireExplicitAuthz:      opts.RequireExplicitAuthz,
		Hidden:                    opts.Hidden,
		RequiresSelector:          opts.RequiresSelector,
		AcceptsPeerConnection:     opts.AcceptsPeerConnection,
		AcceptsDestinationSession: opts.AcceptsDestinationSession,
		ArgDefs:                   opts.ArgDefs,
		Complete:                  opts.Complete,
		CompleteWithContext:       opts.CompleteWithContext,
		CompleteOnRequest:         opts.CompleteOnRequest,
		ArgumentCommandLine:       opts.ArgumentCommandLine,
		CompletePathValues:        slices.Clone(opts.CompletePathValues),
		AuditAction:               opts.AuditAction,
		ObserveRefusal:            opts.ObserveRefusal,
		HandlerTimeout:            opts.HandlerTimeout,
		ProxyTimeout:              opts.ProxyTimeout,
		AnswersCallerAtOnce:       opts.AnswersCallerAtOnce,
	}
	if cmd.RequiresSelector && selectorDef(cmd) == nil {
		var problem textbuf.Buffer
		problem.Str("This Ze build cannot serve the builtin command ").Quoted(name)
		if cmd.Owner != "" {
			problem.Str(" (").Str(cmd.Owner).Byte(')')
		}
		return opererr.Wrap(ErrSelectorLeafMissing, problem.String(),
			"Ze cannot start because RequiresSelector requires a peer this command cannot name. "+
				"The maintainer must remove RequiresSelector for a typed target, or declare or inherit the selector leaf for a peer target",
			"Contact your Ze maintainer for a corrected build.")
	}
	if cmd.ArgumentCommandLine {
		if !hasCommandLineLeaf(name, cmd.ArgDefs, cmd.CompletePathValues) {
			var problem textbuf.Buffer
			problem.Str("This Ze build cannot serve the builtin command ").Quoted(name)
			if cmd.Owner != "" {
				problem.Str(" (").Str(cmd.Owner).Byte(')')
			}
			return opererr.Wrap(ErrArgumentCommandLineRequiresRestLeaf, problem.String(),
				"Ze cannot start because ArgumentCommandLine requires a ze:rest-of-line leaf to carry the inner command line.",
				"Contact your Ze maintainer for a corrected build.")
		}
	}
	d.commands[key] = cmd
	d.updateSortedKeys(key, cmd)
	if tokens := CommandTokenCount(key); tokens > d.maxTokens {
		d.maxTokens = tokens
	}

	// Plugin proxy handlers must not block the plugin from registering
	// the same command name in the CommandRegistry. ForwardToPlugin needs
	// the plugin's own registration to route the command to the process.
	if !opts.PluginProxy {
		d.registry.AddBuiltin(name)
	}
	return nil
}

// heldCommandError is the refusal for a name the holder already registered.
// A holder with no declared owner is named as such, never as an empty string.
func heldCommandError(name, holder string) error {
	if holder == "" {
		return fmt.Errorf("%w: %q is held by a registration that declared no owner", ErrCommandHeld, name)
	}
	return fmt.Errorf("%w: %q is held by %s", ErrCommandHeld, name, holder)
}

// updateSortedKeys inserts the newly registered command into longest-prefix
// order in both sortedKeys and the first-word dispatch index. Registration can
// add hundreds of names to this index at startup.
func (d *Dispatcher) updateSortedKeys(key string, cmd *Command) {
	i := sort.Search(len(d.sortedKeys), func(i int) bool { return len(d.sortedKeys[i]) < len(key) })
	d.sortedKeys = slices.Insert(d.sortedKeys, i, key)

	keyTokens := strings.Fields(key)
	if len(keyTokens) == 0 {
		return
	}
	if d.byFirstWord == nil {
		d.byFirstWord = make(map[string][]builtinCommandEntry)
	}
	first := keyTokens[0]
	bucket := d.byFirstWord[first]
	pos := sort.Search(len(bucket), func(i int) bool { return len(bucket[i].key) < len(key) })
	d.byFirstWord[first] = slices.Insert(bucket, pos, builtinCommandEntry{
		key:       key,
		cmd:       cmd,
		keyTokens: keyTokens,
	})
}

// matchBuiltinTokens finds the longest registered builtin whose key prefixes
// tokens, and returns it with the tokens it did not consume as arguments.
//
// THE MATCH IS REFUSED WHEN THE TOKENS REACH A REGISTERED COMMAND FURTHER DOWN.
// Longest-prefix alone hands a command registered at a SHORT path the whole
// subtree below it. That subtree includes paths another owner registered as
// commands of their own. `show bgp` is a builtin key. `show bgp rpki status` is
// a plugin name that only the fallback below reaches. So an unguarded match
// sends the rpki subtree to handleBgpSummary, which reads its first argument as
// an address FAMILY. LookupLocal (internal/component/command/registry/registry.go)
// applies the same rule to the client-side lookup, and this is its daemon twin.
//
// A command still keeps every trailing token that names no registered command,
// which is how `show bgp ipv4` reaches its handler with the family. The
// test is a registered PATH, never the presence of leftover tokens: leftovers
// are how every argument-taking command works.
//
// A command that matches only by reading a word of a shorter command as a value
// its leaf refuses is passed over (takesPathWord): `request config artifact save
// review <id>` runs `request config artifact save`, never `request config artifact
// review` on an artifact named save.
func (d *Dispatcher) MatchBuiltinTokens(tokens []string) (*Command, []string, map[string]string, bool) {
	if len(tokens) == 0 {
		return nil, nil, nil, false
	}
	bucket := d.byFirstWord[strings.ToLower(tokens[0])]
	for i := range bucket {
		entry := &bucket[i]
		if entry.cmd == nil {
			continue
		}
		if len(tokens) < len(entry.keyTokens) {
			continue
		}
		var args []string
		var selectors map[string]string
		if len(entry.cmd.ArgDefs) == 0 {
			if !matchLiteralKeyTokens(tokens, entry.keyTokens) {
				continue
			}
			args = tokens[len(entry.keyTokens):]
		} else {
			if !keyTokensInWindow(tokens, entry.keyTokens) {
				continue
			}
			var ok bool
			args, selectors, ok = MatchCommandTokens(tokens, entry.key, entry.cmd.ArgDefs)
			if !ok {
				continue
			}
			if takesPathWord(tokens, entry, selectors, bucket[i+1:]) {
				continue
			}
		}
		if d.LongerCommandPath(tokens, len(tokens)-len(args)) {
			return nil, nil, nil, false
		}
		return entry.cmd, args, selectors, true
	}
	return nil, nil, nil, false
}

// takesPathWord reports whether entry, which matched tokens with the values in
// selectors, took a word of one of the commands in shorter for a value its own
// leaf refuses (command.TakesPathWord). The line names the shorter command then.
func takesPathWord(tokens []string, entry *builtinCommandEntry, selectors map[string]string, shorter []builtinCommandEntry) bool {
	if len(selectors) == 0 {
		return false
	}
	for i := range shorter {
		if shorter[i].cmd == nil {
			continue
		}
		if command.TakesPathWord(tokens, entry.keyTokens, entry.cmd.ArgDefs, selectors, shorter[i].keyTokens) {
			return true
		}
	}
	return false
}

// matchLiteralKeyTokens reports whether the prefix of tokens equals keyTokens
// case-insensitively. Used for commands with no ArgDefs, where
// MatchInvocationPath performs pure literal prefix matching.
func matchLiteralKeyTokens(tokens, keyTokens []string) bool {
	for i := range keyTokens {
		if !strings.EqualFold(tokens[i], keyTokens[i]) {
			return false
		}
	}
	return true
}

// keyTokensInWindow reports whether every word in keyTokens after token 0
// appears within the index range MatchInvocationPath can reach. At key index k,
// MatchInvocationPath has consumed either 1 or 2 input tokens per prior key
// word, so k <= inIdx <= min(2*k, len(tokens)-(len(keyTokens)-k)). Checking
// this necessary condition avoids allocating in MatchInvocationPath for
// non-matching commands that share a verb.
func keyTokensInWindow(tokens, keyTokens []string) bool {
	n := len(tokens)
	kLen := len(keyTokens)
	for k := 1; k < kLen; k++ {
		hi := min(2*k, n-(kLen-k))
		found := false
		for j := k; j <= hi; j++ {
			if strings.EqualFold(tokens[j], keyTokens[k]) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// commandTokenCount returns the number of whitespace-separated tokens in path
// without allocating.
func CommandTokenCount(path string) int {
	count := 0
	inToken := false
	for i := range len(path) {
		switch path[i] {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			inToken = false
		default:
			if !inToken {
				count++
				inToken = true
			}
		}
	}
	return count
}

// maxCommandTokens returns the maximum token count across all commands
// registered in builtins, the plugin command registry, and forked subsystems.
func (d *Dispatcher) MaxCommandTokens() int {
	maxTok := d.maxTokens
	if d.registry != nil {
		maxTok = max(maxTok, d.registry.MaxCommandTokens())
	}
	if d.subsystems != nil {
		maxTok = max(maxTok, d.subsystems.MaxCommandTokens())
	}
	return maxTok
}

// pathWordCount answers how many leading words of tokens a registered command
// path can hold: at most as many as the longest one has (maxCommandTokens), and
// none from the first word that holds a space. A path is words joined by one
// space, so the one word typed as `"test kiosk"` would read as two words of it.
func (d *Dispatcher) pathWordCount(tokens []string) int {
	limit := min(len(tokens), d.MaxCommandTokens())
	for i, word := range tokens[:limit] {
		if strings.Contains(word, " ") {
			return i
		}
	}
	return limit
}

// longerCommandPath reports whether a prefix of tokens longer than consumed is
// itself a registered command path. consumed is how many input tokens the
// builtin match claimed, so the walk starts one token past it.
//
// The walk is bounded by the longest registered command path across builtins,
// plugins, and subsystems (pathWordCount), so long argument lists (such as
// batched prefix withdrawals) never build O(N^2) prefixes. It stops at the first
// hit and builds nothing when the match already reached or passed the longest
// registered path.
func (d *Dispatcher) LongerCommandPath(tokens []string, consumed int) bool {
	limit := d.pathWordCount(tokens)
	if consumed >= limit {
		return false
	}
	var tb textbuf.Buffer
	tb.Reset()
	for i := range consumed {
		if i > 0 {
			tb.Byte(' ')
		}
		tb.Str(strings.ToLower(tokens[i]))
	}
	for i := consumed; i < limit; i++ {
		if i > 0 {
			tb.Byte(' ')
		}
		tb.Str(strings.ToLower(tokens[i]))
		if d.isCommandPath(tb.Bytes(), i+1) {
			return true
		}
	}
	return false
}

// isCommandPath reports whether lowerPath names a registered command exactly,
// in any of the three places Dispatch resolves a command from. The four
// `show bgp` subtrees this guard protects are PLUGIN names, so a guard reading
// the builtin keys alone would see none of them.
//
// lowerPath must already be lowercased by the caller, and depth is the number
// of tokens in lowerPath.
//
// A nil registry or subsystem manager is not missing data. NewDispatcher builds
// both, so nil means no command of that kind can be registered here.
func (d *Dispatcher) isCommandPath(lowerPath []byte, depth int) bool {
	if depth <= d.maxTokens && d.commands[string(lowerPath)] != nil {
		return true
	}
	checkRegistry := d.registry != nil && depth <= d.registry.MaxCommandTokens()
	checkSubsystems := d.subsystems != nil && depth <= d.subsystems.MaxCommandTokens()
	if !checkRegistry && !checkSubsystems {
		return false
	}
	path := string(lowerPath)
	if checkRegistry && d.registry.hasCommandPath(path) {
		return true
	}
	return checkSubsystems && d.subsystems.HasCommandPath(path)
}

// lineMatch is the builtin a line's words name, as the resolver Dispatch
// reads the line with found it (Dispatcher.resolveLine), carried to
// dispatchLine so the line is matched once: cmd, the selector values typed
// inside it, and consumed, how many leading words name it. builtin is false
// when no builtin names the words, and the other fields are then zero.
//
// The words after consumed may differ between the two: the reader judges them
// and rewrites a view word or a default-selector value into its pipe stage. It
// writes the words that name a builtin as the builtin's path spells them, and
// keeps their count and each value typed among them, so consumed still counts
// them on the line as read. Only placeSelector and placePathValues change which
// words they are: they move a value among them, or add it, and then update
// selectors and consumed with the line.
type lineMatch struct {
	cmd       *Command
	selectors map[string]string
	consumed  int
	builtin   bool
}

// lineCommand is the command.CommandResolver of a daemon route that reads a
// line it does not dispatch itself, the stream route (ReadStreamLine): the
// command this dispatcher runs for words, resolved as Dispatch resolves it
// (resolveLine), with no match carried. Safe for concurrent use under
// Dispatch's registration contract.
func (d *Dispatcher) LineCommand(words []string) (command.CommandResolution, error) {
	var match lineMatch
	return d.resolveLine(words, &match)
}

// resolveLine answers the command this dispatcher runs for words, so the
// words the reader judges are the tail of that command and of no other, and
// writes the builtin it matched into match, for dispatchLine.
//
// A builtin answers first, as dispatchLine runs it (matchBuiltinTokens): its
// path is its registered name, and the selector values typed inside it
// (`show bgp peer edge1 detail`) are words of the command, never of its tail.
// Else the longest leading run of words that names a builtin, plugin or
// subsystem command (isCommandPath) answers: dispatchLine routes such a line
// to that owner, so a child a plugin registers under a builtin (`show bgp
// rpki status` under `show bgp`) is the command, never a word of its parent.
// A line naming none is unknown, and dispatchLine refuses it.
//
// The walk is bounded by the words a registered command path can hold
// (pathWordCount), so a long argument list costs no more probes than the longest
// path has words, and a quoted word that holds a space ends the command.
func (d *Dispatcher) resolveLine(words []string, match *lineMatch) (command.CommandResolution, error) {
	if cmd, args, selectors, found := d.MatchBuiltinTokens(words); found {
		consumed := len(words) - len(args)
		*match = lineMatch{cmd: cmd, selectors: selectors, consumed: consumed, builtin: true}
		// The builtin's own leaves judge its tail, the ones dispatchLine's
		// ValidateArgs reads, so a word is judged by one declaration. A leaf
		// a value typed inside the path fills (`request peer edge1 pause`)
		// takes no word of the tail, so the judgment is told which.
		return command.CommandResolution{
			Path: strings.ToLower(cmd.Name), Consumed: consumed, Known: true,
			HoldsArgDefs: true, ArgDefs: cmd.ArgDefs, HeadBound: headBoundLeaves(selectors),
		}, nil
	}
	*match = lineMatch{}
	limit := d.pathWordCount(words)
	var tb textbuf.Buffer
	tb.Reset()
	consumed, matchedEnd := 0, 0
	for i := range limit {
		if i > 0 {
			tb.Byte(' ')
		}
		tb.Str(strings.ToLower(words[i]))
		if d.isCommandPath(tb.Bytes(), i+1) {
			consumed, matchedEnd = i+1, tb.Len()
		}
	}
	// refuse-by-default: guards Dispatch -- a line naming no command this dispatcher runs is judged by no command's grammar; dispatchLine refuses it as unknown.
	if consumed == 0 {
		return command.CommandResolution{}, nil
	}
	path := string(tb.Bytes()[:matchedEnd])
	if d.registry != nil && d.registry.hasCommandPath(path) {
		// A plugin may declare a prefix (`show acme-monitor`) while its model
		// declares a deeper `ze:command` node (`show acme-monitor target`,
		// leaf name). The words naming that node are the command, judged by
		// its leaves, never words its registered parent would refuse;
		// routeToProcessWithEvents validates against the same node.
		deeper, err := command.LongestDeclaredCommand(words, consumed)
		if err != nil {
			return command.CommandResolution{}, err
		}
		if deeper.Known {
			return deeper, nil
		}
	}
	return command.CommandResolution{Path: path, Consumed: consumed, Known: true}, nil
}

// headBoundLeaves answers the names of the leaves matchCommandTokens bound to a
// value typed inside the command path (selectors), nil when none was.
func headBoundLeaves(selectors map[string]string) []string {
	if len(selectors) == 0 {
		return nil
	}
	names := make([]string, 0, len(selectors))
	for name := range selectors {
		names = append(names, name)
	}
	return names
}

// RecognizesCommand reports whether Dispatch can resolve input, without running
// authorization, accounting or a handler. Interactive surfaces use this before
// entering the config editor, so an operational command keeps its meaning even
// when its verb is also an editor command. The pipe chain runs over the answer
// or reaches the handler as its declared list, so it does not affect command
// recognition. Safe alongside registry publications;
// builtin registration follows Dispatch's existing startup/freeze contract.
func (d *Dispatcher) RecognizesCommand(input string) bool {
	// A line of the instance form is this dispatcher's only when its command
	// answers in an instance: the same words can be a configuration path
	// (`delete network instance red interface eth0`), which stays the editor's.
	input, instance := command.BareLine(input)
	tokens, pipeAt, quoteOpen, err := command.ScanInvocation(input)
	if pipeAt != noPipe {
		// Recognition reads the command part alone. A recorded pipe remains
		// authoritative when the chain after it holds an unfinished quote or
		// a quoted escape the grammar refuses: that fault belongs to the
		// chain, which every execution route refuses (command.ScanExecution).
		input = strings.TrimSpace(input[:pipeAt])
		tokens, _, quoteOpen, err = command.ScanInvocation(input)
	}
	// refuse-by-default: guards Dispatch -- a line with a scan error is refused as unrecognized rather than matched
	if err != nil {
		return false
	}
	if quoteOpen {
		return false
	}
	if len(tokens) == 0 {
		return false
	}
	if instance != "" {
		resolved, resolveErr := d.LineCommand(tokens)
		// refuse-by-default: guards Dispatch -- an unresolved instance line is refused as unrecognized rather than matched
		if resolveErr != nil {
			return false
		}
		return command.AnswersInInstance(resolved.Path)
	}
	if _, _, _, found := d.MatchBuiltinTokens(tokens); found {
		return true
	}
	if d.subsystems != nil {
		if d.subsystems.FindSubsystemHandler(input) != nil {
			return true
		}
	}
	return d.MatchPluginCommand(strings.ToLower(strings.TrimSpace(input))) != nil
}

// MatchCommandTokens matches tokens against command key and defs.
func MatchCommandTokens(tokens []string, key string, defs []command.ArgDef) ([]string, map[string]string, bool) {
	return command.MatchInvocationPath(tokens, key, defs)
}

// typedCommandHead writes the words of tokens before args, the tail the match
// left as arguments: the command as the operator typed it, a selector value
// inside the path included (`show bgp peer edge1 rib`), each word written in
// the invocation grammar so a value holding a space stays one word. args MUST
// be a tail of tokens, as matchCommandTokens answers it.
func typedCommandHead(tokens, args []string) string {
	var tb textbuf.Buffer
	for i, word := range tokens[:len(tokens)-len(args)] {
		if i > 0 {
			tb.Byte(' ')
		}
		command.WriteInvocationValue(&tb, word)
	}
	return tb.String()
}

// anchoredDef answers the leaf the model ANCHORED to this key token. It answers
// nil when no leaf names the token, and nil when two do.
//
// An anchor is the model's own statement of which value follows which keyword.
// A leaf declared on a grouping container carries that container's name
// (appendAnchored, internal/component/config/yang/command.go). That name is the
// word the operator types the value after. Reading that answer is not the same
// as deriving a second one from the leaf shapes, which is what the caller falls
// back to (ai/rules/evidence.md).
//
// It is what resolves `send bgp <selector> unicast <prefix>`. That command
// carries two mandatory pattern-less strings, selector and prefix, so
// implicitSelectorDef sees two candidates and answers nil, and the command reads
// as unknown. Only the selector is anchored, to `bgp`, the keyword the operator
// types it after.
//
// Two leaves anchored to one keyword answer nil for the same reason
// implicitSelectorDef does: the model has not said which.
func AnchoredDef(keyTok string, defs []command.ArgDef, matched map[string]string) *command.ArgDef {
	return command.AnchoredInvocationArg(keyTok, defs, matched)
}

// implicitSelectorDef returns the leaf a bare token sitting between two key tokens
// fills when the model anchors none there: the one named `selector`, or nil.
//
// A leaf that states a PATTERN is not a candidate while a pattern-less one is
// available: it is a typed value, which the operator reaches by position or by
// that leaf's own keyword.
//
// Ambiguity is refused. Two pattern-less candidates, or two patterned ones with no
// pattern-less leaf, answer nil, and so does a lone candidate that is not the
// selector (command.ImplicitInvocationArg).
func implicitSelectorDef(keyTokens []string, defs []command.ArgDef) *command.ArgDef {
	return command.ImplicitInvocationArg(keyTokens, defs, nil)
}

func applyExtractedSelectors(ctx *CommandContext, selectors map[string]string) {
	if ctx == nil {
		return
	}
	if len(selectors) == 0 {
		ctx.Selectors = nil
		return
	}
	ctx.Selectors = make(map[string]string, len(selectors))
	for name, value := range selectors {
		ctx.Selectors[strings.ToLower(name)] = value
	}
	// Compatibility bridge for existing peer-scoped handlers.
	if selector, ok := ctx.Selectors[SelectorLeaf]; ok {
		ctx.Peer = selector
	}
}

func hasCommandLineLeaf(name string, defs []command.ArgDef, pathValues []string) bool {
	for i := range defs {
		if defs[i].Rest() {
			return true
		}
	}
	pathWords := strings.Fields(name)
	for i := range defs {
		def := &defs[i]
		if def.Kind() != command.ArgString {
			continue
		}
		if def.PositionalOnly() {
			continue
		}
		if def.Anchor() != "" {
			continue
		}
		if slices.ContainsFunc(pathWords, func(tok string) bool { return strings.EqualFold(tok, def.Name()) }) {
			continue
		}
		if slices.ContainsFunc(pathValues, func(pv string) bool { return strings.EqualFold(pv, def.Name()) }) {
			continue
		}
		return true
	}
	return false
}

// Lookup finds a command by exact name.
func (d *Dispatcher) Lookup(name string) *Command {
	return d.commands[strings.ToLower(name)]
}

// Commands returns all registered commands.
func (d *Dispatcher) Commands() []*Command {
	result := make([]*Command, 0, len(d.commands))
	for _, cmd := range d.commands {
		result = append(result, cmd)
	}
	return result
}

// SortedKeys returns a copy of the registered builtin command keys ordered
// longest-first, matching dispatch precedence.
func (d *Dispatcher) SortedKeys() []string {
	return slices.Clone(d.sortedKeys)
}

// DiscoveredCommands offers each path once to list and completion. A builtin
// proxy supplies the argument completer even while a plugin serves its path.
// Only the plugin supplies a process name, as in plugin command completion.
func (d *Dispatcher) DiscoveredCommands() iter.Seq[Completion] {
	return func(yield func(Completion) bool) {
		providers := d.Registry().RegisteredPaths()
		for key, cmd := range d.commands {
			row := Completion{
				Value: cmd.Name, ShortHelp: cmd.ShortHelp, Hidden: cmd.Hidden,
				Description: cmd.Description, Completable: cmd.HasCompleter(),
				CompleteOnRequest:   cmd.CompleteOnRequest,
				ArgumentCommandLine: cmd.ArgumentCommandLine,
				CompletePathValues:  slices.Clone(cmd.CompletePathValues),
			}
			if provider := providers[key]; provider != nil {
				row.Source = provider.Process.Name()
				row.Completable = row.Completable || provider.Completable
			}
			if !yield(row) {
				return
			}
		}
		for key, cmd := range providers {
			if d.commands[key] != nil {
				continue
			}
			row := Completion{
				Value: cmd.Name, ShortHelp: cmd.ShortHelp, Hidden: cmd.Hidden,
				Description: cmd.Description, Completable: cmd.Completable, Source: cmd.Process.Name(),
			}
			if !yield(row) {
				return
			}
		}
	}
}

// ExpandCommandLineAuthzWords builds the authorization token stream for one
// matched command, expanding a command declaring ArgumentCommandLine so its
// inner operational command words and pipe stages reach the authorizer in the
// same form whether typed inside quotes or unquoted. Only authorization reads
// these words; execution, accounting, and audit keep the typed line.
func ExpandCommandLineAuthzWords(
	cmd *Command,
	pathWords, argWords []string,
	selectors map[string]string,
	outerPipe []string,
	instance string,
) ([]string, error) {
	if cmd == nil {
		return combineAuthzTokens(pathWords, argWords, outerPipe, instance), nil
	}
	if !cmd.ArgumentCommandLine {
		return combineAuthzTokens(pathWords, argWords, outerPipe, instance), nil
	}
	start, from, end := command.CommandLineArgRange(strings.Fields(cmd.Name), argWords, cmd.ArgDefs, selectors)
	if start < 0 {
		return combineAuthzTokens(pathWords, argWords, outerPipe, instance), nil
	}
	var innerTokens []string
	if from < end && end <= len(argWords) {
		var err error
		innerTokens, err = command.TypedLineTokens(strings.Join(argWords[from:end], " "))
		if err != nil {
			return nil, err
		}
	}
	trailing := argWords[min(end, len(argWords)):]
	bare := make([]string, 0, len(pathWords)+start+len(innerTokens)+len(trailing))
	bare = append(bare, pathWords...)
	bare = append(bare, argWords[:start]...)
	bare = append(bare, innerTokens...)
	bare = append(bare, trailing...)
	return append(command.WithInstance(bare, instance), outerPipe...), nil
}

func combineAuthzTokens(pathWords, argWords, outerPipe []string, instance string) []string {
	combined := make([]string, 0, len(pathWords)+len(argWords))
	combined = append(combined, pathWords...)
	combined = append(combined, argWords...)
	return append(command.WithInstance(combined, instance), outerPipe...)
}

// expandCommandLineAuthzTokens expands tokens for any matched builtin declaring
// ArgumentCommandLine. Callers pass the original tokens unchanged when changed
// is false.
func (d *Dispatcher) expandCommandLineAuthzTokens(tokens []string) (expanded []string, changed bool, err error) {
	if d == nil {
		return tokens, false, nil
	}
	if len(tokens) == 0 {
		return tokens, false, nil
	}
	bare, instance := command.SplitInstance(tokens)
	pipeIdx := slices.Index(bare, "|")
	cmdPart := bare
	var outerPipe []string
	if pipeIdx >= 0 {
		cmdPart = bare[:pipeIdx]
		outerPipe = bare[pipeIdx:]
	}
	cmd, argWords, selectors, ok := d.MatchBuiltinTokens(cmdPart)
	if !ok {
		return tokens, false, nil
	}
	if !cmd.ArgumentCommandLine {
		return tokens, false, nil
	}
	consumed := len(cmdPart) - len(argWords)
	expanded, err = ExpandCommandLineAuthzWords(cmd, cmdPart[:consumed], argWords, selectors, outerPipe, instance)
	return expanded, true, err
}

// EffectiveAuthorizer returns the active request authorizer (ctx.Authorizer
// when non-nil, else the dispatcher's live authorizer).
func (d *Dispatcher) EffectiveAuthorizer(ctx *CommandContext) aaa.Authorizer {
	var authorizer aaa.Authorizer
	if d != nil {
		authorizer = d.authorizer
	}
	if ctx != nil && ctx.Authorizer != nil {
		authorizer = ctx.Authorizer
	}
	return authorizer
}

// AuthorizeTypedLine evaluates a pre-tokenized authorization stream (already
// normalized and inner-expanded when needed) against the active authorizer.
func (d *Dispatcher) AuthorizeTypedLine(
	ctx *CommandContext,
	canonicalPath string,
	typedTokens []string,
	readOnly bool,
	requireExplicit bool,
) bool {
	if requireExplicit {
		return d.isAuthorizedExplicit(ctx, canonicalPath, typedTokens, readOnly)
	}
	return d.isAuthorized(ctx, strings.Join(typedTokens, " "), typedTokens, readOnly)
}

// IsAuthorized checks if the user is allowed to execute the command.
// Exported for use by streaming handlers (e.g., monitor) that bypass the normal dispatch path.
//
// input is the line as typed, pipe chain included (T-6 A of
// spec-pipe-chain-honored-on-every-command-surface): a string authorizer
// receives it whole and a typed one its tokens, read by the one grammar.
func (d *Dispatcher) IsAuthorized(ctx *CommandContext, input string, readOnly bool) bool {
	tokens, err := command.TypedLineTokens(input)
	if err != nil {
		// A line the grammar refuses never runs; a typed authorizer, which
		// judges tokens, has none to judge and denies it.
		tokens = nil
	}
	if err == nil && len(tokens) > 0 {
		expanded, changed, expErr := d.expandCommandLineAuthzTokens(tokens)
		// refuse-by-default: guards GetStreamingHandlerRendered -- an inner command line that fails invocation scanning fails closed.
		if expErr != nil {
			return false
		}
		if changed {
			return d.isAuthorized(ctx, strings.Join(expanded, " "), expanded, readOnly)
		}
	}
	return d.isAuthorized(ctx, input, tokens, readOnly)
}

// BeginAccounting records command START and returns a function that records STOP.
// Streaming callers MUST call it before lookup and authorization and MUST defer
// the returned function until the stream ends, including refused commands.
//
// input is the line as typed, pipe chain included: RFC 8907 Section 8.3 asks
// for a record of every command entered, and the chain is part of what was
// entered. It is masked by config.DisplayCommand first, and a typed
// accountant receives the masked line's tokens as the one grammar reads them
// (command.TypedLineTokens), so a backslash in the chain stays one token.
func (d *Dispatcher) BeginAccounting(ctx *CommandContext, input string) func() {
	if d.accountant == nil {
		return func() {}
	}
	input = config.DisplayCommand(input)
	tokens, err := command.TypedLineTokens(input)
	if err != nil {
		// A malformed command is still accounted, but never executed.
		tokens = []string{input}
	}
	return d.beginAccounting(ctx, input, tokens)
}

// beginAccountingArgs preserves typed arguments without parsing rendered text.
func (d *Dispatcher) BeginAccountingArgs(ctx *CommandContext, command string, args []string, peer string) func() {
	if d.accountant == nil {
		return func() {}
	}
	input := aaa.CanonicalCommand(command, args, peer)
	safe := config.DisplayCommand(input)
	if safe != input {
		return d.BeginAccounting(ctx, safe)
	}
	return d.beginAccounting(ctx, input, aaa.CanonicalCommandTokens(command, args, peer))
}

func (d *Dispatcher) beginAccounting(ctx *CommandContext, input string, tokens []string) func() {
	accountant := d.accountant
	var username, remoteAddr string
	if ctx != nil {
		username, remoteAddr = ctx.Username, ctx.RemoteAddr
	}
	if typed, ok := accountant.(aaa.CommandArgsAccountant); ok {
		taskID := typed.CommandStartArgs(username, remoteAddr, tokens)
		return func() {
			typed.CommandStopArgs(taskID, username, remoteAddr, tokens)
		}
	}
	taskID := accountant.CommandStart(username, remoteAddr, input)
	return func() {
		accountant.CommandStop(taskID, username, remoteAddr, input)
	}
}

// isAuthorized checks if the user is allowed to execute the command. input is
// the line as typed, for a string authorizer; tokens are its typed tokens
// (command.DispatchLine.TypedTokens), for a typed one: the command's words,
// then the pipe chain as a pipe token, each operation's name and its argument
// words. The chain tokens are for authorization only. readOnly is the
// command path's own flag, which a chain never changes.
//
// The bare command of an instance form decides the right, and a deny entry for
// the full line alone refuses it (deniesInstance).
func (d *Dispatcher) isAuthorized(ctx *CommandContext, input string, tokens []string, readOnly bool) bool {
	authorizer := d.authorizer
	var username, remoteAddr string
	if ctx != nil {
		username = ctx.Username
		remoteAddr = ctx.RemoteAddr
		if ctx.Authorizer != nil {
			authorizer = ctx.Authorizer
		}
	}
	// refuse-by-default: guards Dispatcher.Dispatch -- a dispatcher without an installed authorizer allows local callers by contract.
	if authorizer == nil {
		return true
	}
	var allowed bool
	if typed, ok := authorizer.(aaa.CommandArgsAuthorizer); ok {
		if len(tokens) == 0 {
			return false
		}
		bare, _ := command.SplitInstance(tokens)
		allowed = typed.AuthorizeCommandArgs(username, remoteAddr, bare[0], bare[1:], "*", readOnly)
	} else {
		bareInput, _ := command.BareLine(input)
		allowed = authorizer.Authorize(username, remoteAddr, bareInput, readOnly)
	}
	if !allowed {
		return false
	}
	return !deniesInstance(authorizer, username, tokens, readOnly)
}

// IsAuthorizedExplicit evaluates a RequireExplicitAuthz command against the
// caller's authorizer, expanding any inner ArgumentCommandLine tokens first.
func (d *Dispatcher) IsAuthorizedExplicit(
	ctx *CommandContext,
	canonicalPath string,
	typedTokens []string,
	isReadOnly bool,
) bool {
	expanded, changed, err := d.expandCommandLineAuthzTokens(typedTokens)
	// refuse-by-default: guards Dispatcher.Dispatch -- an inner command line that fails invocation scanning fails closed.
	if err != nil {
		return false
	}
	if changed {
		return d.isAuthorizedExplicit(ctx, canonicalPath, expanded, isReadOnly)
	}
	return d.isAuthorizedExplicit(ctx, canonicalPath, typedTokens, isReadOnly)
}

// isAuthorizedExplicit evaluates a RequireExplicitAuthz command against the
// caller's authorizer without re-expanding inner command lines. Unlike
// isAuthorized, it fails closed when ctx is nil, when no authorizer is
// installed, when typedTokens is empty, or when the installed authorizer does
// not implement aaa.ExplicitAuthorizer.
func (d *Dispatcher) isAuthorizedExplicit(
	ctx *CommandContext,
	canonicalPath string,
	typedTokens []string,
	isReadOnly bool,
) bool {
	if ctx == nil {
		return false
	}
	authorizer := d.authorizer
	if ctx.Authorizer != nil {
		authorizer = ctx.Authorizer
	}
	if authorizer == nil {
		return false
	}
	if len(typedTokens) == 0 {
		return false
	}
	bare, _ := command.SplitInstance(typedTokens)
	allowed, supported := aaa.AuthorizeExplicit(authorizer, ctx.Username, ctx.RemoteAddr, canonicalPath, bare, isReadOnly)
	if !supported {
		return false
	}
	if !allowed {
		return false
	}
	return !deniesInstance(authorizer, ctx.Username, typedTokens, isReadOnly)
}

// isAuthorizedCommandArgs checks if the user is allowed to execute a typed
// command dispatch. This must prefer aaa.CommandArgsAuthorizer when available,
// so built-in policy sees the exact command, args, and selector scope.
// aaa.CanonicalCommand is fallback only for legacy string authorizers. A command
// name in the instance form is judged as isAuthorized judges a line.
func (d *Dispatcher) IsAuthorizedCommandArgs(ctx *CommandContext, commandName string, args []string, peer string, readOnly bool) bool {
	bare, instance := SplitInstanceName(commandName)
	fullTokens := command.WithInstance(aaa.CanonicalCommandTokens(bare, args, ""), instance)
	expanded, changed, expErr := d.expandCommandLineAuthzTokens(fullTokens)
	// refuse-by-default: guards Server.dispatchCommandArgsResponse -- an inner command line that fails invocation scanning fails closed.
	if expErr != nil {
		return false
	}

	authorizer := d.authorizer
	var username, remoteAddr string
	if ctx != nil {
		username = ctx.Username
		remoteAddr = ctx.RemoteAddr
		if ctx.Authorizer != nil {
			authorizer = ctx.Authorizer
		}
	}
	// refuse-by-default: guards Server.dispatchCommandArgsResponse -- a dispatcher without an installed authorizer allows local callers by contract.
	if authorizer == nil {
		return true
	}
	if changed {
		bareExpanded, _ := command.SplitInstance(expanded)
		if len(bareExpanded) == 0 {
			return false
		}
		var allowed bool
		if authzArgs, ok := authorizer.(aaa.CommandArgsAuthorizer); ok {
			allowed = authzArgs.AuthorizeCommandArgs(username, remoteAddr, bareExpanded[0], bareExpanded[1:], peer, readOnly)
		} else {
			fallbackLine := strings.Join(bareExpanded, " ")
			if peer != "" && peer != "*" {
				fallbackLine = aaa.CanonicalCommand(bareExpanded[0], bareExpanded[1:], peer)
			}
			allowed = authorizer.Authorize(username, remoteAddr, fallbackLine, readOnly)
		}
		if !allowed {
			return false
		}
		return !deniesInstance(authorizer, username, expanded, readOnly)
	}
	var allowed bool
	if authzArgs, ok := authorizer.(aaa.CommandArgsAuthorizer); ok {
		allowed = authzArgs.AuthorizeCommandArgs(username, remoteAddr, bare, args, peer, readOnly)
	} else {
		allowed = authorizer.Authorize(username, remoteAddr, aaa.CanonicalCommand(bare, args, peer), readOnly)
	}
	if !allowed {
		return false
	}
	return !deniesInstance(authorizer, username, aaa.CanonicalCommandTokens(commandName, args, ""), readOnly)
}

// Dispatch parses and executes a command line, pipe chain included.
// Supports inline selector extraction both for typed forms like
// `show demo name <name> detail` and for positional selector slots that
// appear before a later action token.
//
// The line is accounted and authorized as read: with the words that name the
// command as Ze spells them, whatever letters were typed, in its pipe form when
// a word after the command was rewritten into a pipe stage
// (command.ReadDispatchLineWith), and with the command's mandatory selector, and
// each mandatory value a word of the command names, in the place its usage shows
// when it was typed elsewhere (placeSelector, placePathValues). A line any of
// these steps refuses is accounted as typed. The operations the command
// declares reach its handler as a list (CommandContext.PipeOperations and
// command.ValidatedArgs.PipeOperations). The residual chain runs over the
// answer, through the same ApplyPipes the operator surfaces run, unless the
// caller said it renders the chain itself (CommandContext.RendersResidualChain).
//
// A line refused before anything ran it is reported to the observer its command
// declares (RPCRegistration.ObserveRefusal), whatever refused it, and the report
// never delays the answer.
func (d *Dispatcher) Dispatch(ctx *CommandContext, input string) (resp *plugin.Response, err error) {
	// The report reads the line as typed, and the peer the caller gave: both are
	// written over below.
	typed := input
	var read lineReading
	var handoff lineHandoff
	if ctx != nil {
		enrichedCtx, _ := opid.Ensure(ctx.Context())
		ctx.RequestContext = enrichedCtx
		read.peer = ctx.Peer
	}
	defer func() {
		if !handoff.started {
			d.reportRefusal(ctx, typed, handoff.refusal(err), &read)
		}
	}()
	// The line is read once (command.ReadDispatchLineWith): the words after
	// the command this dispatcher runs (resolveLine) judged and a view word or
	// default-selector value rewritten into its pipe stage, the command part
	// and the chain scanned, and the chain partitioned for the command. The
	// operations the command declares reach its handler as a list, never as
	// arguments, and the residual chain runs over the answer. The builtin the
	// resolver matched is the one dispatchLine runs (lineMatch), so the line
	// is matched once.
	//
	// A builtin whose selector guard answers for this line (selectorAwaited)
	// is resolved with its selector leaf guarded, so the reader takes no bare
	// word as the selector by its position alone: a line with more bare words
	// than the command's open leaves take reaches dispatchLine's selector
	// guard, which says why none was taken, never a leftover refusal whose fix runs the command
	// on the first word (CommandResolution.GuardedLeaf).
	var match lineMatch
	line, err := command.ReadDispatchLineWith(input, func(words []string) (command.CommandResolution, error) {
		resolved, resolveErr := d.resolveLine(words, &match)
		if resolveErr == nil {
			guardAwaitedSelector(ctx, &resolved, &match)
		}
		read.done, read.match, read.resolved = true, match, resolved
		return resolved, resolveErr
	})
	if err == nil {
		// The selector, and every other value the usage shows between the
		// command's words, moves to its place there, so one entry of an
		// authorization profile covers every spelling of the line.
		err = placeValues(ctx, &line, &match)
	}
	if err == nil {
		// Accounting, authorization, audit and every refusal below name the
		// line that runs: the command as Ze spells it, the rewritten pipe form
		// and the moved values.
		input = line.Text()
	}
	// RFC 8907 Section 8.3: "TACACS+ client devices MUST be configured to
	// send an accounting start packet for every command entered, irrespective
	// of how the commands were authorized." Resolution and authorization
	// failures are entered commands too, and so is a line the reader or
	// placeSelector refused, which is accounted as typed.
	if strings.TrimSpace(input) != "" {
		defer d.BeginAccounting(ctx, input)()
	}
	if err != nil {
		refusal, operatorError := errors.AsType[*opererr.Error](err)
		if operatorError {
			return plugin.OperatorErrorResponse(refusal), refusal
		}
		return nil, err
	}
	engineApplies := line.HasAnswerStep() && (ctx == nil || !ctx.RendersResidualChain)
	if engineApplies {
		// Refused before any resolution, so no handler runs for a chain the
		// engine could not apply to its answer.
		if refusal := line.ResidualRefusal(); refusal != nil {
			return &plugin.Response{Status: plugin.StatusError, Error: refusal.Error()}, refusal
		}
	}
	resp, err = d.dispatchLine(ctx, &line, match, input, &handoff)
	if !engineApplies {
		return resp, err
	}
	return applyAnswerStep(&line, resp, err)
}

// applyAnswerStep runs line's residual pipe chain over a handler's answer for
// a caller that does not render it (T-1 of
// spec-pipe-chain-honored-on-every-command-surface): the answer becomes the
// chain's result, a JSON document (a chain with no format, or with `| json`
// or `| raw`), or, when the chain holds a format that prints text, that text
// as a renderedAnswer, which marshals to a JSON string. That is what
// `ze cli -c` prints for the same line. A failed answer, or one with no data,
// belongs to its failure and passes unchanged.
func applyAnswerStep(line *command.DispatchLine, resp *plugin.Response, err error) (*plugin.Response, error) {
	if err != nil {
		return resp, err
	}
	if resp == nil {
		return nil, nil //nolint:nilnil // a nil response passes through unchanged with no error
	}
	if resp.Data == nil {
		return resp, nil
	}
	if resp.Status == plugin.StatusError {
		return resp, nil
	}
	document, failure := plugin.ResponseJSON(resp, nil)
	if failure != nil {
		// A row generator is walked once, so the document it collapsed to
		// replaces it; the caller's flatten reports the same failure again.
		if document != "" {
			resp.Data = plugin.RawJSON(document)
		}
		return resp, nil
	}
	rendered, text, problem := line.ApplyAnswerStep(document)
	if problem != "" {
		chainErr := errors.New(problem)
		return &plugin.Response{Status: plugin.StatusError, Error: problem}, chainErr
	}
	if !text {
		if !json.Valid([]byte(rendered)) {
			chainErr := errors.New("the pipe chain answered no JSON document: add a format operation such as | text to the line")
			return &plugin.Response{Status: plugin.StatusError, Error: chainErr.Error()}, chainErr
		}
		resp.Data = plugin.RawJSON(rendered)
		return resp, nil
	}
	resp.Data = renderedAnswer{text: rendered}
	return resp, nil
}

// renderedAnswer is the data of an answer the engine has already rendered:
// the text a format operation (`| table`, `| text`, `| yaml`, `| ndjson`)
// printed, for a caller that does not render the pipe chain. It marshals to
// that text as one JSON string, which is the data the caller receives (T-1
// and D-6 of spec-pipe-chain-honored-on-every-command-surface).
//
// It is not plugin.RawJSON, whose guard refuses a JSON string: a HANDLER that
// answers finished text hands a rendering surface text that `| yaml` or
// `| table` would print back. This text is the end of the chain instead.
// applyAnswerStep runs only for a caller that renders nothing itself
// (CommandContext.RendersResidualChain is false), so no formatter reads it
// again. The type is unexported so that the engine alone produces it: a
// handler still answers data, and RawJSON still refuses finished text from
// one. Immutable, safe for concurrent use.
type renderedAnswer struct {
	plugin.DataMarker
	text string
}

// MarshalJSON writes the rendered text as one JSON string.
func (r renderedAnswer) MarshalJSON() ([]byte, error) {
	return json.Marshal(r.text)
}

// dispatchLine resolves and runs line, a line Dispatch already accounted and
// read. match is the builtin the reader's resolver found on the words as typed
// (resolveLine), so the line is matched once; its arguments are the words of
// the line as read after the words that name it. input is the line as read
// (DispatchLine.Text): what authorization, audit and the refusals name.
//
// handoff tells Dispatch, which reports a refusal, whether anything ran the
// command. Every route that starts one MUST set started just before it does, and
// a refusal that is no fault of the line sets its kind.
func (d *Dispatcher) dispatchLine(ctx *CommandContext, line *command.DispatchLine, match lineMatch, input string, handoff *lineHandoff) (*plugin.Response, error) {
	tokens := line.Words()
	if len(tokens) == 0 {
		return nil, ErrEmptyCommand
	}
	if match.consumed > len(tokens) {
		handoff.kind = RefusalUnavailable
		return nil, errors.New("BUG: the builtin matched on the typed line names more words than the line as read holds")
	}
	declared := line.DeclaredOperations()
	if ctx == nil {
		// The context is the declared list's carrier to a plugin process
		// (routeToProcessWithEvents reads it), so without one the list
		// would be dropped on that route with no error.
		if len(declared) > 0 {
			return nil, errors.New("a command line with declared pipe operations needs a command context to carry them")
		}
		if line.Instance() != "" {
			return nil, errInstanceNeedsContext
		}
	} else {
		ctx.pipeOperations = declared
		ctx.Instance = line.Instance()
	}
	bareInput := input
	if line.Instance() != "" {
		bareInput, _ = command.BareLine(input)
	}

	if ctx != nil {
		ctx.Selectors = nil
	}

	// The longest matching builtin command prefix, selector values allowed
	// inline where the YANG arg metadata expects them, as the reader's
	// resolver matched it. The reader keeps the count of the words that name
	// the builtin, so its arguments are what follows them on the line as read.
	matchedCmd, selectors, ok := match.cmd, match.selectors, match.builtin
	var args []string
	if ok {
		args = tokens[match.consumed:]
	}
	if ctx != nil {
		if ctx.PeerOwner != 0 {
			if !ok {
				return nil, errors.New("this command cannot bind an original physical peer; dispatch an explicitly registered physical peer command")
			}
			if !matchedCmd.AcceptsPeerConnection {
				handoff.kind = RefusalEndpoint
				return nil, errors.New("this command does not accept a physical peer constraint; dispatch an explicitly registered physical peer command")
			}
		}
	}
	if ctx != nil {
		owner, _ := ctx.Sender.Destination()
		if owner != 0 {
			if !ok {
				return nil, errors.New("command cannot bind an original destination; use a registered destination command")
			}
			if !matchedCmd.AcceptsDestinationSession {
				handoff.kind = RefusalEndpoint
				return nil, errors.New("command does not accept an original destination; use a registered destination command")
			}
		}
	}
	if ok {
		// Typed-argument validation runs HERE, ahead of the selector guard,
		// because the guard needs its answer: matchCommandTokens fills only
		// INTERIOR selector slots (it stops at a later key token), so a command
		// whose own noun is the TERMINAL key token -- `delete bgp peer
		// <selector>` -- yields no selector at all and the guard below would
		// reject the documented form. command.ValidateArgs is the one place that
		// binds a positional token to a leaf, so the guard consults ITS answer
		// rather than re-deriving a second one (ai/rules/evidence.md).
		//
		// Only the RESULT is used early. The error is HELD and reported at its
		// original place in the sequence, after authorization and the flag
		// check, so the message an operator sees is unchanged: a command typed
		// with no arguments at all is still told it "requires a selector"
		// rather than that leaf "selector" is missing.
		//
		// It runs for every matched command, including one that declares no
		// definitions, and the handler is invoked only with the value a
		// successful call returned. The reader judged the words against the
		// same definitions (resolveLine hands it cmd.ArgDefs) and refused a
		// word no leaf takes, so only an invocation flag it kept reaches a
		// command that declares none.
		//
		// No word here is a pipe operation typed as an argument: the reader
		// already judged the words after the command (command.ReadDispatchLineWith),
		// running a lone view word as its pipe stage and refusing an operation
		// inside a longer line with the pipe form as its fix.
		//
		// ValidateCommandArgs, not ValidateArgs: it also binds the leaves of the
		// command's modifier groups (a choice word such as show policy chain's
		// direction) and refuses a group given twice, as the model routes do.
		validated, argErr := command.ValidateCommandArgs(matchedCmd.Name, args, matchedCmd.ArgDefs, selectors)
		validated = validated.WithPipeOperations(declared)

		// Adopt the trailing positional as the peer selector, under three fences
		// that together mean no command which resolves today changes meaning:
		// the command must REQUIRE a selector (so the only path altered is one
		// that returns an error), none may have arrived out of band, and
		// command.ValidateArgs must have bound the value from a LONE spare token.
		// The last fence is what keeps `send bgp unicast 10.0.0.0/24 ...` --
		// a command that also carries `leaf selector mandatory` -- from taking
		// the prefix as the destination.
		adopted := ""
		if selectorAwaited(matchedCmd, selectors, ctx) {
			if value, found := adoptablePositional(validated, argErr); found {
				// A copy: the report of a refusal reads the bindings of the
				// match (lineReading), and this word is an argument.
				bound := maps.Clone(selectors)
				if bound == nil {
					bound = make(map[string]string, 1)
				}
				bound[SelectorLeaf] = value
				selectors = bound
				adopted = value
			}
		}

		// A line refused with a list of faults (several faults, one value
		// its leaf refuses, or one missing mandatory argument) is restated as every route restates it
		// (command.ArgumentFaults.RestatedForLine), with what only the
		// dispatcher knows: the command's path, where the selector is typed,
		// and the line that supplies a missing one. The guard below still
		// reads it as a list, and the held error keeps its place.
		if faults, listed := errors.AsType[*command.ArgumentFaults](argErr); listed {
			argErr = restateArgumentFaults(matchedCmd, faults, args, selectors, adopted)
		}

		applyExtractedSelectors(ctx, selectors)

		// An empty value names no peer, and CommandContext.PeerSelector reads
		// an empty peer as every peer, so it is no explicit selector.
		explicitSelector := selectors[SelectorLeaf] != ""
		// One guard per input: the selector guard speaks only when the selector
		// is the fault. When the held argErr names a fault of its own (a keyword
		// with no value, a value its leaf refuses, a word no leaf takes), that
		// fault is why no lone token was left to adopt, and fixing it lets the
		// selector resolve; the guard's "requires a selector" would name a
		// selector the operator typed. The held error is then reported at its
		// place below, after authorization and the flag check, and the handler
		// never runs on it.
		if matchedCmd.RequiresSelector && !explicitSelector && (ctx == nil || ctx.Peer == "") {
			if !argFaultOutsideSelector(argErr) {
				// Several unbound words need the guard's explanation of why no
				// selector was chosen. A typed lone missing selector with no
				// ambiguous payload keeps the shared refusal already restated
				// above, including its cause, declared purpose and whole fix.
				missing, found := errors.AsType[*command.MissingArgumentError](argErr)
				if !found {
					return nil, missingSelectorError(matchedCmd, args, validated.PositionalTokens(), nil)
				}
				unplaced := missing.UnplacedTokens()
				if len(unplaced) > 1 {
					return nil, missingSelectorError(matchedCmd, args, unplaced, missing)
				}
			}
		}

		authzTokens := line.TypedTokens()
		authzInput := input
		if matchedCmd.ArgumentCommandLine {
			baseLen := len(tokens)
			if line.Instance() != "" {
				baseLen += 3
			}
			var outerPipe []string
			if baseLen < len(authzTokens) {
				outerPipe = authzTokens[baseLen:]
			}
			var expandErr error
			authzTokens, expandErr = ExpandCommandLineAuthzWords(matchedCmd, tokens[:match.consumed], args, selectors, outerPipe, line.Instance())
			if expandErr != nil {
				if opErr, isOp := errors.AsType[*opererr.Error](expandErr); isOp {
					return plugin.OperatorErrorResponse(opErr), opErr
				}
				return &plugin.Response{Status: plugin.StatusError, Error: expandErr.Error()}, expandErr
			}
			authzInput = strings.Join(authzTokens, " ")
		}

		// Authorization check, after command resolution, before execution.
		// Interactive commands are state-changing sessions and always authorize
		// with readOnly=false. Check both static and dynamic Stage 1
		// interactive registrations so internal and external plugins route alike.
		_, isInteractive := InteractiveOneShot(matchedCmd.Name)
		if !isInteractive && d.sessions != nil {
			_, dynPrefix := d.sessions.matchDynamicInteractive(matchedCmd.Name)
			isInteractive = dynPrefix != ""
		}
		authzReadOnly := matchedCmd.ReadOnly
		if isInteractive {
			authzReadOnly = false
		}
		if matchedCmd.RequireExplicitAuthz {
			if !d.isAuthorizedExplicit(ctx, matchedCmd.Name, authzTokens, authzReadOnly) {
				d.RecordCommandAuditOutcome(ctx, matchedCmd.AuditAction, input, audit.OutcomeDenied)
				return &plugin.Response{
					Status: plugin.StatusError,
					Error:  UnauthorizedError(input),
				}, ErrUnauthorized
			}
		} else if !d.isAuthorized(ctx, authzInput, authzTokens, authzReadOnly) {
			if isInteractive {
				recordSessionAudit(d, ctx, sessionSurface(ctx, ""), audit.ActionSessionStart, input, audit.OutcomeDenied)
			}
			return &plugin.Response{
				Status: plugin.StatusError,
				Error:  UnauthorizedError(input),
			}, ErrUnauthorized
		}

		// A protocol provider's hidden command answers a line that selects
		// its protocol; typed by the operator, it is refused with that line.
		if refusal := hiddenProviderRefusal(ctx, matchedCmd.Name); refusal != nil {
			handoff.kind = RefusalEndpoint
			return plugin.OperatorErrorResponse(refusal), refusal
		}
		// An internal plugin-only plumbing command is reached through provider
		// forwarding or cross-plugin dispatch, never typed directly by an operator.
		if refusal := internalOnlyCommandRefusal(ctx, matchedCmd.Name); refusal != nil {
			handoff.kind = RefusalEndpoint
			return plugin.OperatorErrorResponse(refusal), refusal
		}

		// The command answers in the instance the line names, or the line is
		// refused: the bare answer is never given in its place.
		if refusal := d.InstanceRefusal(ctx, line.Instance(), matchedCmd.Name, bareInput); refusal != nil {
			return plugin.OperatorErrorResponse(refusal), refusal
		}
		if ctx != nil {
			ctx.Instance = RunningInstance(ctx, line.Instance(), matchedCmd.Name)
		}

		// Reject flag-shaped leftovers before the handler sees them.
		//
		// matchCommandTokens walks only the KEY's tokens and never checks that
		// the input is exhausted: it returns the unmatched tail as args and
		// reports a successful match. When the matched node has no leaves it has
		// no ArgDefs, so ValidateArgs (which runs for every matched command)
		// iterates nothing and passes the tail through unchanged to a handler
		// that may ignore it. `show l2tp --user alice tunnels` then
		// matches `show l2tp`, whose handler takes `_ command.ValidatedArgs`, and the operator
		// silently gets the summary for the DEFAULT user with exit 0.
		//
		// Only FLAG-shaped tokens are rejected here: any other word no leaf
		// takes was already refused by the reader (the leftover refusal), but
		// the reader keeps an invocation flag on the line for this refusal to
		// name. The pipe chain never reaches args: the partition took it off
		// the line, and a declared operation reaches the handler in its list.
		// A leading dash is never valid here: no ArgKind is signed. So a flag
		// can only be a client-side flag that leaked.
		flagArgs := args
		if argErr == nil {
			// Typed keyword/rest values are data. Only tokens that the
			// validator left positional can be leaked client flags.
			flagArgs = validated.PositionalTokens()
		}
		if flag := FirstFlagToken(flagArgs); flag != "" {
			if matchedCmd.RequireExplicitAuthz {
				d.RecordCommandAuditOutcome(ctx, matchedCmd.AuditAction, input, audit.OutcomeDenied)
			}
			refusal := FlagRefusal(matchedCmd.Name, flag, line.Command())
			return plugin.OperatorErrorResponse(refusal), refusal
		}

		// A streaming-only command has no one-shot answer: refuse it here,
		// where every one-shot surface dispatches, rather than ask for
		// arguments or run a handler whose reply would carry no data.
		if refusal := StreamingOnlyRefusal(matchedCmd.Name, input); refusal != nil {
			handoff.kind = RefusalEndpoint
			return &plugin.Response{
				Status: plugin.StatusError,
				Error:  refusal.Error(),
			}, refusal
		}

		// Report the argument-validation verdict computed above. It is raised
		// here, not where it was computed, so authorization, the flag check,
		// and streaming-only refusal keep answering first.
		if argErr != nil {
			if matchedCmd.RequireExplicitAuthz {
				d.RecordCommandAuditOutcome(ctx, matchedCmd.AuditAction, input, audit.OutcomeDenied)
				if refusal, matched := singleMissingArgOperatorError(argErr, tokens, args); matched {
					return plugin.OperatorErrorResponse(refusal), refusal
				}
			}
			// Only an exact local-data registration shares the local route's
			// help hint. Other handlers already own their complete model fix.
			if handler, rest := command.LookupLocalData(strings.Fields(matchedCmd.Name)); handler != nil {
				if len(rest) == 0 {
					argErr = command.ArgumentRefusal(matchedCmd.Name, argErr)
				}
			}
			return &plugin.Response{
				Status: plugin.StatusError,
				Error:  argErr.Error(),
			}, argErr
		}

		// Interactive commands run their derived bounded form on one-shot
		// dispatch routes. SessionManager records session-start/session-end
		// audit entries, so recordCommandAudit does not run again here.
		if isInteractive {
			return d.dispatchInteractiveBounded(handoff, ctx, matchedCmd.Name, input, validated)
		}

		// A line that selects a protocol provider is answered by the
		// provider's hidden command, never by the command's own handler.
		if protocol, hidden, selected := line.Provider(); selected {
			resp, forwardErr := d.forwardToProvider(handoff, ctx, matchedCmd.Name, protocol, hidden, declared)
			d.recordCommandAudit(ctx, matchedCmd, input, resp, forwardErr)
			return resp, forwardErr
		}

		// Execute handler.
		if matchedCmd.Handler == nil {
			// Answered as done, so it was not refused.
			handoff.started = true
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}

		resp, handlerErr := d.invokeHandlerBounded(handoff, ctx, matchedCmd, validated)
		d.recordCommandAudit(ctx, matchedCmd, input, resp, handlerErr)
		if shapeErr := checkOverrideAnswer(matchedCmd.Name, declared, resp, handlerErr); shapeErr != nil {
			return plugin.OperatorErrorResponse(shapeErr), shapeErr
		}
		return resp, handlerErr
	}

	// No builtin match: the command is a forked subsystem's, a plugin's, or
	// nobody's. Resolve which BEFORE authorizing, so a command that exists
	// nowhere reports ErrUnknownCommand for every caller. Authorizing first
	// makes any typo come back as an authorization denial for a read-only
	// profile (this path authorizes as a write), which sends the operator to
	// debug their RBAC config for a command that never existed.
	//
	// These routes read the command part alone: the residual chain runs over
	// their answer, and a declared operation travels in ctx.
	commandPart := line.Command()
	pluginInput := commandPart
	pluginLower := strings.ToLower(commandPart)
	peerSelector := "*"
	if ctx != nil {
		peerSelector = ctx.PeerSelector()
	}

	var subsystemHandler SubsystemTarget
	if d.subsystems != nil {
		subsystemHandler = d.subsystems.FindSubsystemHandler(commandPart)
	}
	var matchedPlugin *RegisteredCommand
	if subsystemHandler == nil {
		matchedPlugin = d.MatchPluginCommand(pluginLower)
		if matchedPlugin == nil {
			// An interactive command registered without a builtin RPC still
			// answers its derived bounded form on Dispatch.
			if _, prefix := matchInteractiveCommand(commandPart); prefix != "" {
				if !d.isAuthorized(ctx, input, line.TypedTokens(), false) {
					recordSessionAudit(d, ctx, sessionSurface(ctx, ""), audit.ActionSessionStart, input, audit.OutcomeDenied)
					return &plugin.Response{
						Status: plugin.StatusError,
						Error:  UnauthorizedError(input),
					}, ErrUnauthorized
				}
				argWords := interactiveArgWords(line.Words(), prefix)
				validated, argErr := validateInteractiveArgs(d, prefix, argWords)
				if argErr != nil {
					return &plugin.Response{
						Status: plugin.StatusError,
						Error:  argErr.Error(),
					}, argErr
				}
				return d.dispatchInteractiveBounded(handoff, ctx, prefix, input, validated)
			}
			// Refused, and not looked up again: nothing authorized this line.
			return nil, d.unmatchedLineRefusal(pluginInput, pluginLower)
		}
	}

	// The command exists. Authorization applies to these paths too; treat as
	// non-read-only (write), as before.
	var dynamicInteractivePrefix string
	if matchedPlugin != nil {
		if _, prefix := d.sessions.matchDynamicInteractive(matchedPlugin.Name); prefix != "" {
			dynamicInteractivePrefix = prefix
		}
	}
	if !d.isAuthorized(ctx, input, line.TypedTokens(), false) {
		if dynamicInteractivePrefix != "" {
			recordSessionAudit(d, ctx, sessionSurface(ctx, ""), audit.ActionSessionStart, input, audit.OutcomeDenied)
		}
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  UnauthorizedError(input),
		}, ErrUnauthorized
	}

	// The two provider steps of the builtin path: a typed hidden command is
	// refused, and a line that selects a provider is forwarded to it.
	if matchedPlugin != nil {
		if refusal := hiddenProviderRefusal(ctx, matchedPlugin.Name); refusal != nil {
			return plugin.OperatorErrorResponse(refusal), refusal
		}
		if refusal := internalOnlyCommandRefusal(ctx, matchedPlugin.Name); refusal != nil {
			return plugin.OperatorErrorResponse(refusal), refusal
		}
		if refusal := d.InstanceRefusal(ctx, line.Instance(), matchedPlugin.Name, bareInput); refusal != nil {
			return plugin.OperatorErrorResponse(refusal), refusal
		}
		if ctx != nil {
			ctx.Instance = RunningInstance(ctx, line.Instance(), matchedPlugin.Name)
		}
	} else if line.Instance() != "" {
		// A subsystem receives its command as one string, which has no place
		// for the instance.
		refusal := instanceUnsupported(line.Instance(), subsystemHandler.MatchCommand(commandPart), bareInput)
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	if dynamicInteractivePrefix != "" {
		argWords := interactiveArgWords(line.Words(), dynamicInteractivePrefix)
		validated, argErr := validateInteractiveArgs(d, dynamicInteractivePrefix, argWords)
		if argErr != nil {
			return &plugin.Response{
				Status: plugin.StatusError,
				Error:  argErr.Error(),
			}, argErr
		}
		return d.dispatchInteractiveBounded(handoff, ctx, dynamicInteractivePrefix, input, validated)
	}
	if protocol, hidden, selected := line.Provider(); selected {
		name := commandPart
		if matchedPlugin != nil {
			name = matchedPlugin.Name
		}
		return d.forwardToProvider(handoff, ctx, name, protocol, hidden, declared)
	}

	handoff.started = true
	if subsystemHandler != nil {
		return d.DispatchSubsystem(ctx, subsystemHandler, commandPart)
	}
	return d.dispatchPlugin(ctx, pluginInput, pluginLower, peerSelector)
}

// selectorAwaited reports whether the selector guard answers for cmd's line:
// cmd requires a selector, and none was typed inside its path (selectors, as
// matchCommandTokens bound them) or given out of band (ctx.Peer). Dispatch
// reads it three times, so the three agree: the line reader is told the
// selector leaf is guarded (CommandResolution.GuardedLeaf),
// placeSelector places a selector typed after the command, and dispatchLine
// adopts a lone spare token as the selector only under it.
func selectorAwaited(cmd *Command, selectors map[string]string, ctx *CommandContext) bool {
	if !cmd.RequiresSelector {
		return false
	}
	if selectors[SelectorLeaf] != "" {
		return false
	}
	if ctx == nil {
		return true
	}
	return ctx.Peer == ""
}

// guardAwaitedSelector tells the line reader, in resolved, that the selector
// guard answers for the line match names (CommandResolution.GuardedLeaf).
func guardAwaitedSelector(ctx *CommandContext, resolved *command.CommandResolution, match *lineMatch) {
	if !match.builtin {
		return
	}
	if selectorAwaited(match.cmd, match.selectors, ctx) {
		resolved.GuardedLeaf = SelectorLeaf
	}
}

// placeValues moves each value of the command match names to the place its usage
// shows: the selector (placeSelector), then every other (placePathValues).
func placeValues(ctx *CommandContext, line *command.DispatchLine, match *lineMatch) error {
	if err := placeSelector(ctx, line, match); err != nil {
		return err
	}
	return placePathValues(line, match)
}

// adoptablePositional answers the value command.ValidateArgs bound to the
// selector leaf from a lone spare token: from the value it returned, or from
// its refusal when the call left another mandatory leaf missing, so that call
// is still told which leaf is missing rather than that it "requires a
// selector". A line that left several mandatory leaves missing and holds no
// other fault (*command.ArgumentFaults of missing arguments only) binds the
// same way, because every one of its missing arguments carries the same
// binding. Any other refusal binds nothing, a list holding a fault that is not
// a missing argument included (a lone value its leaf refuses is such a list of
// one): that fault sits beside the binding, and the operator must repair it
// first.
func adoptablePositional(validated command.ValidatedArgs, argErr error) (string, bool) {
	if argErr == nil {
		return validated.Positional(SelectorLeaf)
	}
	if faults, listed := errors.AsType[*command.ArgumentFaults](argErr); listed {
		for _, fault := range faults.Faults() {
			if _, missing := errors.AsType[*command.MissingArgumentError](fault); !missing {
				return "", false
			}
		}
	}
	if missing, ok := errors.AsType[*command.MissingArgumentError](argErr); ok {
		return missing.Positional(SelectorLeaf)
	}
	return "", false
}

// argFaultOutsideSelector reports whether argErr, the verdict
// command.ValidateArgs gave a command the selector guard is about to refuse,
// names a fault other than the absent selector. A *MissingArgumentError is the
// one verdict that does not: it is what a line with nothing after the path
// gets ("delete bgp peer"), and what a line whose values carry no keyword gets,
// and for both the guard's refusal names the fix. Every other verdict names the
// token or the leaf the operator must repair. An *ArgumentFaults containing
// only the missing selector still belongs to that guard. Every other list
// names its own fault, even when every fault it holds is a missing argument: the guard's
// refusal names the selector alone, while the list (restated by
// restateArgumentFaults) names each missing leaf, the missing selector by the
// guard's own form, so an operator who supplies the selector is not refused
// again for the next leaf.
func argFaultOutsideSelector(argErr error) bool {
	if argErr == nil {
		return false
	}
	if faults, listed := errors.AsType[*command.ArgumentFaults](argErr); listed {
		members := faults.Faults()
		if len(members) != 1 {
			return true
		}
		missing, found := errors.AsType[*command.MissingArgumentError](members[0])
		// refuse-by-default: guards Dispatcher.Dispatch -- any non-MissingArgumentError fault is outside the selector guard and reports its own refusal.
		if !found {
			return true
		}
		// The selector guard still chooses the ambiguous-payload diagnostic.
		// Without that ambiguity it preserves this typed shared refusal.
		return missing.Leaf != SelectorLeaf
	}
	if _, missing := errors.AsType[*command.MissingArgumentError](argErr); missing {
		return false
	}
	return true
}

// SelectorLeaf is the YANG leaf name every peer-scoped command uses for its
// selector (e.g. the peer container of ze-peer-cmd.yang). It is the one leaf the
// dispatcher bridges onto CommandContext.Peer, and the one the matcher binds
// between two path words with nothing naming it (command.ImplicitInvocationArg).
const SelectorLeaf = command.SelectorLeaf

// flagRefusal is the answer to a flag that reached the daemon: an operator
// error naming the flag, why the daemon does not read it, and the command that
// fixes the line. A command with a local-data handler under the same path also
// runs in the operator's own process, where its flags are read, so the fix is
// that `ze` command as typed: commandPart is the line without its pipe chain,
// because a shell takes the `|` of a pasted chain as its own pipe. Any other
// command takes no flag at all, and the
// daemon cannot tell which words after the flag were the flag's value, so it
// cannot state the line without it truthfully; the fix is the command's help,
// which lists the words and the pipe operations the command takes.
func FlagRefusal(path, flag, commandPart string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("unexpected flag ").Quoted(flag)
	if handler, rest := command.LookupLocalData(strings.Fields(path)); handler != nil && len(rest) == 0 {
		return opererr.New(problem.String(),
			flagClientWhy+"; the ze command reads its flags on the host that holds what it reads",
			redact.Command("ze "+commandPart))
	}
	var why, fix textbuf.Buffer
	why.Str(flagClientWhy).Str("; ").Str(path).Str(" takes no flag, and its help lists what it takes")
	fix.Str(`show command help "`).Str(path).Byte('"')
	return opererr.New(problem.String(), why.String(), fix.String())
}

// flagClientWhy is why the daemon refuses every flag: a flag belongs to the
// process that reads it, and the daemon reads none.
const flagClientWhy = "flags are interpreted by the client, not the daemon"

// checkOverrideAnswer holds a handler's answer to the shape of the generic its
// last declared operation overrides (command.CheckOverrideAnswer), on the
// dispatcher's route as ServeLocal does on the local one. path is the command
// path, declared the list the handler was handed. Only a complete answer is
// flattened to be judged. A row generator is walked once, so it is judged
// without being consumed (command.AnswerStreamed): what it delivers is rows,
// which a `count` override never answers, and its rows are not counted.
func checkOverrideAnswer(path string, declared []command.PipeOperation, resp *plugin.Response, handlerErr error) *opererr.Error {
	if len(declared) == 0 {
		return nil
	}
	outcome := command.AnswerDone
	document := ""
	if handlerErr != nil || resp == nil || resp.Status == plugin.StatusError {
		outcome = command.AnswerFailed
	} else if _, generated := plugin.RecordRows(resp); generated {
		outcome = command.AnswerStreamed
	} else {
		flat, failure := plugin.ResponseJSON(resp, nil)
		if failure != nil {
			outcome = command.AnswerFailed
		}
		document = flat
	}
	err := command.CheckOverrideAnswer(path, declared, outcome, document)
	if err == nil {
		return nil
	}
	refusal, operatorError := errors.AsType[*opererr.Error](err)
	if !operatorError {
		return opererr.Wrap(err, "the answer of "+path+" does not keep the shape of the operation it overrides",
			"an override keeps the generic's answer shape", "show command help \""+path+"\"")
	}
	return refusal
}

// pluginPipe is the wire form of a declared list, ExecuteCommandInput.Pipe:
// each operation's name and its decoded argument words, in chain order. It
// answers nil for an empty list, because nil is what the wire states as "the
// line declared none", and an operation typed with no argument keeps nil Args
// (the argumentWords rule of the partition). It copies, so the request holds no
// slice the dispatcher's context still owns.
func pluginPipe(declared []command.PipeOperation) []rpc.PipeOperation {
	if len(declared) == 0 {
		return nil
	}
	pipe := make([]rpc.PipeOperation, 0, len(declared))
	for _, operation := range declared {
		pipe = append(pipe, rpc.PipeOperation{Name: operation.Name, Args: slices.Clone(operation.Args)})
	}
	return pipe
}

// firstFlagToken returns the first flag-shaped token in args, or "" if there is
// none. Flag-shaped means a leading dash followed by a letter ("-u", "-user",
// "--user"), which no producer of a daemon command emits.
//
// The shape itself is command.FlagShaped, so the static gate that hunts a
// client building a flag into a daemon command string (F2,
// internal/le/cli/grammar) and this refusal read one definition. A gate judging
// the shape differently from the daemon would pass a command the daemon
// rejects.
func FirstFlagToken(args []string) string {
	for _, a := range args {
		if command.FlagShaped(a) {
			return a
		}
	}
	return ""
}

// singleMissingArgOperatorError restates a single missing mandatory argument as
// an operator error whose fix preserves the typed command head (including any
// inline selector) and appends the missing keyword or argument form.
func singleMissingArgOperatorError(argErr error, tokens, args []string) (*opererr.Error, bool) {
	if faults, listed := errors.AsType[*command.ArgumentFaults](argErr); listed {
		if len(faults.Faults()) != 1 {
			return nil, false
		}
	}
	missing, ok := errors.AsType[*command.MissingArgumentError](argErr)
	if !ok {
		return nil, false
	}
	usage := missing.Usage()
	if usage == "" {
		usage = missing.Leaf
	}
	var fix textbuf.Buffer
	fix.Str(typedCommandHead(tokens, args))
	for _, arg := range args {
		fix.Byte(' ')
		command.WriteInvocationValue(&fix, arg)
	}
	fix.Byte(' ').Str(usage)
	return opererr.New(missing.Problem(), missing.Why(), fix.String()), true
}

// recordCommandAudit records one audit entry for a builtin command that ran,
// under the audit action its registration declares (RPCRegistration.AuditAction).
// An empty action records nothing. For ordinary commands, a failed or refused
// handler records nothing because the log records what changed state; for
// RequireExplicitAuthz commands, handler errors and error responses record
// OutcomeError so failed attempts remain visible in the audit trail.
func (d *Dispatcher) recordCommandAudit(ctx *CommandContext, cmd *Command, input string, resp *plugin.Response, err error) {
	if d.audit == nil {
		return
	}
	if cmd == nil {
		return
	}
	if cmd.AuditAction == "" {
		return
	}
	failed := err != nil
	if resp != nil && resp.Status == plugin.StatusError {
		failed = true
	}
	if failed {
		if !cmd.RequireExplicitAuthz {
			return
		}
		d.RecordCommandAuditOutcome(ctx, cmd.AuditAction, input, audit.OutcomeError)
		return
	}
	d.RecordCommandAuditOutcome(ctx, cmd.AuditAction, input, audit.OutcomeSuccess)
}

// recordCommandAuditOutcome records one structured audit entry under action and
// outcome with the redacted command line as its detail. It never records
// response payloads.
func (d *Dispatcher) RecordCommandAuditOutcome(ctx *CommandContext, action, input, outcome string) {
	if d.audit == nil {
		return
	}
	if action == "" {
		return
	}
	input = config.DisplayCommand(input)
	entry := audit.Entry{
		Surface: audit.CLI,
		Action:  action,
		Detail:  input,
		Outcome: outcome,
	}
	if ctx != nil {
		entry.Actor = ctx.Username
		entry.RemoteAddr = ctx.RemoteAddr
		entry.OpID = ctx.OpID()
		if ctx.Surface != "" {
			entry.Surface = ctx.Surface
		}
	}
	if recordErr := d.audit.Record(entry); recordErr != nil {
		logger().Warn("audit record failed", "code", "doctor-audit-record-failed", "action", action, "command", input, "error", recordErr)
	}
}

// dispatchSubsystem routes a command to a forked subsystem process.
//
// The subsystem receives the command as one string, so the judgment is over
// the tokens after the command the subsystem declared, against the leaves the
// model declares for it, and a refused call never reaches the process. As on
// route R9 (routeToProcessWithEvents), only the judged tokens are sent: the
// string is the command path and those tokens, each quoted as the line reader
// reads it back (configtext.QuoteCommandWord), and a word the judgment turned
// into a pipe stage (a view word, a default selector's value) is sent as that
// operation, ahead of the command's declared pipe operations because it was
// written before any chain. An InvocationWatch on the caller's context is told
// when the subsystem really answered (callSubsystem).
func (d *Dispatcher) DispatchSubsystem(ctx *CommandContext, handler SubsystemTarget, input string) (*plugin.Response, error) {
	path := handler.MatchCommand(input)
	// The subsystem declared the command when Dispatch found it (FindHandler).
	// One that starts again declares its commands anew (onRegistration), and can
	// leave this one out before the line is read here. The line then names no
	// command, and is refused as such a line is.
	if path == "" {
		return nil, d.UnknownCommandRefusal(input)
	}
	args, err := WordsAfterCommand(input, path)
	if err != nil {
		return nil, err
	}
	validated, argErr := command.ValidateModelArgs(path, args, nil)
	if argErr != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: argErr.Error()}, argErr
	}
	var line textbuf.Buffer
	line.Str(path)
	for _, token := range validated.Tokens() {
		line.Byte(' ').Str(configtext.QuoteCommandWord(token))
	}
	pipe := slices.Concat(validated.PipeOperations(), ctx.PipeOperations())
	waitCtx := ctx.Context()
	resp, handleErr := callSubsystem(waitCtx, path, opid.From(waitCtx), func(callCtx context.Context) (*plugin.Response, error) {
		return handler.Handle(callCtx, line.String(), pluginPipe(pipe))
	})
	if shapeErr := checkOverrideAnswer(path, pipe, resp, handleErr); shapeErr != nil {
		return plugin.OperatorErrorResponse(shapeErr), shapeErr
	}
	return resp, handleErr
}

// ForwardToPlugin routes a command to a plugin process by exact name lookup.
// Used by proxy handlers that bridge CLI builtins to plugin commands.
// When no running plugin registers command, it answers forwardRefusal: an
// operator error naming the plugin and how to run it, wrapping ErrUnknownCommand.
func (d *Dispatcher) ForwardToPlugin(cmdCtx *CommandContext, command string, args []string, peerSelector string) (*plugin.Response, error) {
	cmd := d.registry.Lookup(command)
	if cmd == nil {
		return nil, forwardRefusal(cmdCtx, command)
	}
	return d.RouteToProcess(cmdCtx, cmd, args, peerSelector)
}

// ForwardToPluginWithPipe is ForwardToPlugin for a proxy that names the pipe
// operations the plugin's command receives: pipe replaces the declared list
// of the caller's line (cmdCtx.PipeOperations()), which belongs to the command
// the caller ran, and may be nil. A proxy uses it when the plugin command
// computes with a narrowing the proxy read from its own line, or when no
// line was dispatched at all (a stream's sample): `show interface rate` and
// `monitor interface rate` forward their interface as `| limit name <name>`.
func (d *Dispatcher) ForwardToPluginWithPipe(cmdCtx *CommandContext, name string, args []string, pipe []command.PipeOperation, peerSelector string) (*plugin.Response, error) {
	cmd := d.registry.Lookup(name)
	if cmd == nil {
		return nil, forwardRefusal(cmdCtx, name)
	}
	return d.routeToProcessWithEvents(cmdCtx, cmd, args, pipe, peerSelector, false)
}

// ForwardToPluginAfterEvents applies the captured command owner's queued events
// before executing a command that reads their projection. The same owner and
// connection carry both operations under one deadline. Callers MUST NOT hold
// locks needed by event handlers or call from that owner's event callback.
func (d *Dispatcher) ForwardToPluginAfterEvents(cmdCtx *CommandContext, command string, args []string, peerSelector string) (*plugin.Response, error) {
	cmd := d.registry.Lookup(command)
	if cmd == nil {
		return nil, forwardRefusal(cmdCtx, command)
	}
	return d.routeToProcessWithEvents(cmdCtx, cmd, args, cmdCtx.PipeOperations(), peerSelector, true)
}

// matchPluginCommand finds the longest registered plugin command that prefixes
// lowerInput on a word boundary, or nil when the command is registered nowhere.
// The words after it are read with wordsAfterCommand.
//
// Split out of dispatchPlugin so Dispatch can answer "does this command exist?"
// without executing it: authorization must not report a denial for a command
// that exists nowhere.
// lowerInput must already be lowercased by the caller.
func (d *Dispatcher) MatchPluginCommand(lowerInput string) *RegisteredCommand {
	all := d.registry.All()
	if i := stage1.LongestReach(lowerInput, len(all), func(i int) string { return all[i].LowerName }); i >= 0 {
		return all[i]
	}
	return nil
}

// wordsAfterCommand answers the words of input after the ones that name the
// command, nil when none follows. name is the lower-case command that reaches
// the lower-cased input on a word boundary (commandReaches), or empty for a
// line that names none.
//
// The line is cut by word, never at the byte length of name. Lower-casing
// changes the length of some letters: the Kelvin sign has three bytes and the k
// it becomes has one, so that length can end inside a word of input.
func WordsAfterCommand(input, name string) ([]string, error) {
	words, err := Tokenize(input)
	if err != nil {
		return nil, err
	}
	named := CommandTokenCount(name)
	if named > len(words) {
		return nil, errors.New("BUG: the command matched on the line names more words than the line holds")
	}
	if named == len(words) {
		return nil, nil
	}
	return words[named:], nil
}

// commandSpelling answers the command typed as name in the letters the
// dispatcher holds it under, and name itself when neither a builtin nor a
// plugin registered it. A route that authorizes a command it did not read
// through Dispatch hands the authorizer this spelling: the registries match a
// name without regard to case, and a TACACS+ server may compare letters exactly.
func (d *Dispatcher) CommandSpelling(name string) string {
	if builtin := d.Lookup(name); builtin != nil {
		return builtin.Name
	}
	if registered := d.registry.Lookup(name); registered != nil {
		return registered.LowerName
	}
	return name
}

// dispatchPlugin routes a command to a plugin process.
// lowerInput must already be lowercased by the caller (Dispatch).
func (d *Dispatcher) dispatchPlugin(ctx *CommandContext, input, lowerInput, peerSelector string) (*plugin.Response, error) {
	matchedPlugin := d.MatchPluginCommand(lowerInput)
	if matchedPlugin == nil {
		return nil, d.unmatchedLineRefusal(input, lowerInput)
	}

	args, err := WordsAfterCommand(input, matchedPlugin.LowerName)
	if err != nil {
		return nil, err
	}

	// Route to process
	resp, routeErr := d.RouteToProcess(ctx, matchedPlugin, args, peerSelector)
	if shapeErr := checkOverrideAnswer(matchedPlugin.Name, ctx.PipeOperations(), resp, routeErr); shapeErr != nil {
		return plugin.OperatorErrorResponse(shapeErr), shapeErr
	}
	return resp, routeErr
}

// unmatchedLineRefusal is the answer to a line that matches no command. It only
// refuses, so a caller that has not authorized the line may ask it: a plugin
// that registers the command at this moment does not run.
func (d *Dispatcher) unmatchedLineRefusal(input, lowerInput string) error {
	// A prefix of registered commands is refused with the whole forms, so
	// stopping before the selector never reaches an all-effect.
	if err := d.incompleteCommand(lowerInput); err != nil {
		return err
	}
	// A line on the node of an external plugin's module is that plugin's
	// command: every surface offers it, and the plugin is not running.
	if refusal, reached := externalCommandRefusal(lowerInput); reached {
		return refusal
	}
	all := d.registry.All()
	names := make([]string, len(all))
	for i, c := range all {
		names[i] = c.Name
	}
	// The line is unmatched, so nothing says which of its words is a
	// secret: it is logged through config.DisplayCommand, as the audit
	// detail is, so a mistyped `update data key <k> content <base64>` or a
	// password never reaches the log in clear.
	logger().Debug("dispatchPlugin: no match", "input", config.DisplayCommand(lowerInput), "registry_count", len(all), "registered", textbuf.Join(names, ", "))
	return d.UnknownCommandRefusal(input)
}

// routeToProcess sends a command request to a plugin process via synchronous RPC.
//
// The plugin's answer always arrives as a sequence: a head, its records and a
// terminator (PluginConn.SendExecuteCommandAnswer). A streamed answer becomes a
// plugin.Records payload, so the engine forwards the rows a consumer reads and
// never holds the collection (AC-4 and AC-8 of spec-record-answers-1-sdk-path).
// Every other answer is one document and becomes the plugin.RawJSON payload it
// has always been.
func (d *Dispatcher) RouteToProcess(cmdCtx *CommandContext, cmd *RegisteredCommand, args []string, peerSelector string) (*plugin.Response, error) {
	return d.routeToProcessWithEvents(cmdCtx, cmd, args, cmdCtx.PipeOperations(), peerSelector, false)
}

// commandInstance answers the network instance the plugin command name runs in
// (RunningInstance). It also covers a command handed over by name, with no line.
func commandInstance(cmdCtx *CommandContext, name string) string {
	if cmdCtx == nil {
		return ""
	}
	return RunningInstance(cmdCtx, cmdCtx.Instance, name)
}

// routeToProcessWithEvents runs route R9 for cmd: pipe is the declared list
// the caller hands the plugin (the caller's line's, or the one a proxy names
// through ForwardToPluginWithPipe). An InvocationWatch on the caller's context
// is told when the plugin really answered, and when the bound the plugin
// declared ended the caller's wait (callPlugin).
func (d *Dispatcher) routeToProcessWithEvents(cmdCtx *CommandContext, cmd *RegisteredCommand, args []string, pipe []command.PipeOperation, peerSelector string, applyEvents bool) (*plugin.Response, error) {
	// Route R9, every plugin-process command: the tokens are judged against
	// the leaves the model declares for the plugin's command, or for the
	// deepest command node it declares below it (modelJudgedArgs), before any
	// process is asked, and only the judged tokens are sent. A builtin proxy
	// forwarding here is judged again for the plugin's path, with the
	// selectors the dispatcher already bound. A forwarded word the judgment
	// turns into a pipe stage (a view word, or the value of the command's
	// default selector) is sent as that operation, ahead of pipe because it
	// was written before any chain, so no forwarded word is dropped unseen.
	var bound map[string]string
	if cmdCtx != nil {
		bound = cmdCtx.Selectors
	}
	sent, staged, argErr := modelJudgedArgs(cmd.LowerName, args, bound)
	if argErr != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: argErr.Error()}, argErr
	}

	instance := commandInstance(cmdCtx, cmd.Name)
	instanceTable, refusal := d.InstanceTableOf(cmdCtx, instance, cmd.Name)
	if refusal != nil {
		return nil, refusal
	}

	proc := cmd.Process
	if proc == nil {
		return nil, stoppedPluginRefusal(cmdCtx, cmd)
	}
	if !proc.Running() {
		return nil, stoppedPluginRefusal(cmdCtx, cmd)
	}

	conn := proc.Conn()
	if conn == nil {
		return nil, closedConnectionRefusal(cmdCtx, cmd.Name, proc.Name())
	}

	parentCtx := context.Background()
	if cmdCtx != nil {
		parentCtx = cmdCtx.Context()
	}

	// The deadline bounds the ANSWER and not only the call, because a streamed
	// answer is read after this returns. So cancel travels with the walk rather
	// than being deferred here, and every path that does not hand the walk on
	// releases it before it returns.
	limit := &limitCause{InvocationLimit{Command: cmd.Name, Plugin: proc.Name(), Limit: cmd.Timeout}}
	rpcCtx, cancel := context.WithTimeoutCause(parentCtx, cmd.Timeout, limit)

	// A command that declares AfterQueuedEvents needs its place behind the queued
	// events and no more. An event that failed earlier does not refuse it: that
	// failure stays for the life of the plugin and would end every later run. A
	// caller that reads what the events built asks for the strict drain.
	var drain func(context.Context) error
	if cmd.AfterQueuedEvents {
		drain = proc.DrainEventsHandled
	}
	if applyEvents {
		drain = proc.DrainEventsApplied
	}
	if drain != nil {
		if err := d.drainCommandEvents(rpcCtx, cmd, proc, conn, drain); err != nil {
			invocationWatchOf(rpcCtx).noteExpiry(rpcCtx)
			cancel()
			return nil, undrainedCommandRefusal(cmdCtx, cmd, err)
		}
	}

	// The declared list travels beside the arguments, never inside them: the
	// plugin's handler computes with it, and the engine runs the rest of the
	// chain over the answer.
	input := &rpc.ExecuteCommandInput{
		Command: cmd.Name,
		Args:    sent,
		Peer:    peerSelector,
		Pipe:    pluginPipe(slices.Concat(staged, pipe)),

		Instance:      instance,
		InstanceTable: instanceTable,
	}
	answer, end, err := callPlugin(rpcCtx, cmd.Name, opid.From(parentCtx), func(callCtx context.Context) (*rpc.Answer, error) {
		return conn.SendExecuteCommandAnswer(callCtx, input)
	})
	// refuse-by-default: guards RouteToProcess -- the failure is an error Response, which callers would drop beside a non-nil error
	if err != nil {
		// Built before cancel: it reads rpcCtx to tell a call that ran out of
		// time from a plugin that refused.
		failure := unansweredCommandResponse(rpcCtx, cmdCtx, cmd.Name, proc.Name(), conn.HasBridge(), err)
		cancel()
		return failure, nil
	}
	if answer.Type != rpc.AnswerTypeDocument {
		return streamedPluginResponse(cmd.Name, answer, end, sync.OnceFunc(cancel)), nil
	}

	defer cancel()
	return documentPluginResponse(cmd.Name, proc.Name(), answer, end)
}

// modelJudgedArgs judges args, the words typed after the plugin command
// registered as lowerName, against the leaves the model declares, and answers
// the words the plugin is sent and the pipe stages the judgment made of the
// others (a view word, a default selector's value), which the plugin is sent
// as operations. A plugin may register a prefix (`show acme-monitor`) whose
// model declares a deeper `ze:command` node (`show acme-monitor target`, leaf
// name), as resolveLine reads the line: the words after that node are judged
// by its leaves, and the plugin still receives every word after the name it
// registered, the node's own words first.
func modelJudgedArgs(lowerName string, args []string, bound map[string]string) (tokens []string, staged []command.PipeOperation, err error) {
	nameWords := strings.Fields(lowerName)
	deeper, err := command.LongestDeclaredCommand(slices.Concat(nameWords, args), len(nameWords))
	if err != nil {
		return nil, nil, err
	}
	if !deeper.Known {
		validated, argErr := command.ValidateModelArgs(lowerName, args, bound)
		if argErr != nil {
			return nil, nil, argErr
		}
		return validated.Tokens(), validated.PipeOperations(), nil
	}
	nodeWords := deeper.Consumed - len(nameWords)
	validated, argErr := command.ValidateModelArgs(deeper.Path, args[nodeWords:], bound)
	if argErr != nil {
		return nil, nil, argErr
	}
	return slices.Concat(args[:nodeWords], validated.Tokens()), validated.PipeOperations(), nil
}

// drainCommandEvents never substitutes a replacement process or connection for
// the owner whose queue was drained. No registry or process lock spans the wait.
// drain is the drain of proc that the command needs, strict or for order alone.
func (d *Dispatcher) drainCommandEvents(ctx context.Context, cmd *RegisteredCommand, proc *process.Process, conn *pluginipc.PluginConn, drain func(context.Context) error) error {
	if err := drain(ctx); err != nil {
		return err
	}
	current := d.registry.Lookup(cmd.Name)
	if current == nil {
		return ErrPluginProcessNotRunning
	}
	if current.Process != proc {
		return errCommandOwnerReplaced
	}
	if !proc.Running() {
		return ErrPluginProcessNotRunning
	}
	if proc.Conn() != conn {
		return ErrPluginConnectionClosed
	}
	return nil
}

// streamedPluginResponse is the response a plugin's streamed answer becomes: the
// rows as they arrive, under the envelope and the column schema the head
// declared.
//
// The status is done, because the head declares no outcome and a streamed
// answer has not ended yet: what the walk turns out to be is stated by the
// terminator, which arrives after the last row. A consumer reads it through the
// walk (rpc.Verdict), exactly as it does for the engine's own answer to a
// failing command (WriteAnswer, internal/component/plugin/dispatch.go). end is
// how the answer ended (callPlugin).
func streamedPluginResponse(command string, answer *rpc.Answer, end answerEnd, release func()) *plugin.Response {
	response := &plugin.Response{Status: plugin.StatusDone}
	response.Data = plugin.Records{
		Key:    answer.Key,
		Fields: answer.Fields,
		Rows:   pluginAnswerRows(command, answer, end, release, response),
		// The terminator the walk ends on states them.
		Scalars: end.EnvelopeScalars,
		// A rejected row does not stop a walk, so the verdict cannot say this:
		// a broken-off answer reads partial, as one that rejected a row does.
		Stopped: func() bool { return end.Err() != nil || end.Message() != "" },
	}
	return response
}

// pluginAnswerRows yields the rows of a plugin's streamed answer and releases
// the call that carried it when the walk ends.
//
// The walk is the ONE reading of this answer, so the engine forwards each row
// and never holds the collection: a command that walks a million rows costs the
// rows the consumer keeps, which is what bounds `| first 10` over a plugin's
// table. Nothing here starts a goroutine, for the answer or for a row
// (ai/rules/goroutine-lifecycle.md). A call that an InvocationWatch counts has
// one of its own, started with the call and not here (watchedAnswer).
//
// release runs exactly once, when the range ends by exhaustion or by the
// consumer stopping it, and it is where the call's deadline is given back. A
// consumer that never ranges at all leaves it to that deadline, which is the
// second reason the call carries one.
//
// Every row is checked before it is forwarded, because a plugin's record is
// untrusted and the parser hands its bytes on unread (rpc.Record). A row that is
// not JSON is rejected rather than forwarded (checkedRecord).
//
// An answer that stopped before its terminator is reported as ONE rejected row
// rather than handed on as complete, so an operator sees that the walk ended
// early instead of reading a short answer as the whole. That row carries a fixed
// sentence and the count: the cause is a Go error and goes to the daemon log,
// because a fault payload reaches an operator (Security Review of
// spec-record-answers-1-sdk-path).
func pluginAnswerRows(command string, answer *rpc.Answer, end answerEnd, release func(), response *plugin.Response) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		defer release()

		// The rows arrive as bytes and leave as the appender the engine's
		// writer takes. One row carries them all in turn: the writer appends it
		// before the yield returns and keeps no reference to it (rpc.Row), so
		// forwarding a plugin's table of a million rows allocates for none of
		// them.
		var forwarded rpc.RawRow

		var produced, count, faults uint64
		for record := range answer.Records {
			produced++
			checked := checkedRecord(produced, record)
			if len(checked.Fault) > 0 {
				faults++
			} else {
				count++
			}
			if !yield(forwardedRow(&forwarded, checked)) {
				return
			}
		}
		// Read after the range, never before: the range is what fills it.
		err := end.Err()
		var metadata *rpc.ExecuteCommandRecordAnswer
		if err == nil {
			metadata, err = end.RecordAnswerMetadata()
		}
		if err != nil {
			reportTruncatedPluginAnswer(command, produced, err)
			forwarded = rpc.RawRow(answerTruncatedFault(produced))
			if !yield(rpc.RowRecord{Fault: &forwarded}) {
				return
			}
			faults++
			metadata = &rpc.ExecuteCommandRecordAnswer{}
		}
		// Counts describe the validated rows forwarded above. An invalid row
		// became a refused row, and a missing end added one sanitized fault.
		metadata.Count, metadata.Faults = count, faults
		if err := response.CompleteRecordAnswer(metadata); err != nil {
			response.Status = plugin.StatusError
			response.Error = opererr.New("Cannot read the outcome of "+command,
				"The plugin returned inconsistent record metadata, so completion cannot be confirmed",
				"ze show errors").Error()
			logger().Warn("plugin answer outcome is invalid",
				"command", command, "error", err, "code", CodeDoctorPluginAnswerUndelivered)
			raiseDispatchEvent(CodeDoctorPluginAnswerUndelivered, command, "plugin answer outcome is invalid: "+err.Error())
		}
	}
}

// forwardedRow states one arrived record as the appending row the engine's
// answer writer takes, through the one row this walk refills for each of them.
//
// A record that is neither an item nor a fault cannot arrive here: checkedRecord
// rejects an empty payload as a rejected row, because nothing is not a row
// either.
func forwardedRow(forwarded *rpc.RawRow, record rpc.Record) rpc.RowRecord {
	if len(record.Fault) > 0 {
		*forwarded = rpc.RawRow(record.Fault)
		return rpc.RowRecord{Fault: forwarded}
	}
	*forwarded = rpc.RawRow(record.Item)
	return rpc.RowRecord{Item: forwarded}
}

// checkedRecord is record when its payload is JSON, and the rejected row that
// stands in for it when it is not.
//
// A record line's payload is the plugin's own bytes and the parser
// forwards them unread (rpc.Record), so this is the boundary where an untrusted
// payload is checked before an operator's rendering treats it as JSON. The
// buffered reading of the same answer checks it too, by re-encoding each row
// (rpc.CollapseRecords), so both readings refuse the same row.
//
// Rejecting the row rather than ending the walk is what keeps the rest of the
// answer, exactly as a row too wide for one line does (boundedRecord,
// pkg/plugin/rpc/answer_write.go): refusing one row must not cost the operator
// the rows around it. A record carrying neither an item nor a fault is rejected
// here as well, because nothing is not a row either.
//
// ordinal is the record's position in the walk, counted from one.
func checkedRecord(ordinal uint64, record rpc.Record) rpc.Record {
	payload := record.Item
	if len(record.Fault) > 0 {
		payload = record.Fault
	}
	if json.Valid(payload) {
		return record
	}
	return rpc.Record{Fault: answerRowNotJSONFault(ordinal, len(payload))}
}

// answerRowNotJSONFaultCapacity is the capacity answerRowNotJSONFault builds
// into: 62 bytes of fixed text and two decimal numbers of at most 20 digits
// each, so 128 holds every fault it can write without growing the slice.
const answerRowNotJSONFaultCapacity = 128

// answerRowNotJSONFault is the rejected row that stands in for a plugin record
// whose payload is not JSON. It names the record by its position in the walk and
// states its size, so an operator can find the row that was rejected.
//
// It quotes nothing of the payload. Those bytes are whatever the plugin sent,
// and a fault carrying them would put them in front of the operator through the
// rejection meant to keep them away.
func answerRowNotJSONFault(ordinal uint64, size int) json.RawMessage {
	fault := make([]byte, 0, answerRowNotJSONFaultCapacity)
	fault = append(fault, `{"message":"plugin answer row is not JSON","record":`...)
	fault = strconv.AppendUint(fault, ordinal, 10)
	fault = append(fault, `,"bytes":`...)
	fault = strconv.AppendInt(fault, int64(size), 10)
	return append(fault, '}')
}

// answerTruncatedFaultCapacity is the capacity answerTruncatedFault builds into:
// 66 bytes of fixed text and one decimal number of at most 20 digits, so 96
// holds every fault it can write without growing the slice.
const answerTruncatedFaultCapacity = 96

// answerTruncatedFault is the rejected row that states a plugin answer which
// stopped before its terminator. It names how many records did arrive, so an
// operator can tell an empty answer from a short one.
//
// It quotes no Go error and no path. The text an operator reads must not carry
// either, and the cause is logged beside it for whoever reads the daemon log.
func answerTruncatedFault(produced uint64) json.RawMessage {
	fault := make([]byte, 0, answerTruncatedFaultCapacity)
	fault = append(fault, `{"message":"plugin answer ended before its terminator","records":`...)
	fault = strconv.AppendUint(fault, produced, 10)
	return append(fault, '}')
}

// ErrBackslashInCommand reports an unquoted backslash in a command line.
var ErrBackslashInCommand = command.ErrBackslashInInvocation

// noPipe is the pipe offset scanCommand answers for a line that holds no pipe
// character outside quotes.
const noPipe = -1

// Tokenize splits a command string into tokens.
// Handles quoted strings: "hello world" → single token "hello world".
// Unquoted backslash is rejected; double-quoted values decode their escapes.
// Quotes are stripped from the result.
//
// It splits the argument text after a matched plugin or subsystem command,
// which holds no pipe chain: Dispatch read the line through
// command.ReadDispatchLineWith, which took the chain off it. Accounting and
// authorization read the typed tokens of that scan instead.
func Tokenize(input string) ([]string, error) {
	tokens, _, err := scanCommand(input)
	return tokens, err
}

// scanCommand reads the shared operational scan of a command line. It answers the
// tokens tokenize answers, and the byte offset in input of the first pipe
// character outside double quotes, or noPipe when there is none.
//
// The offset comes from this scan and never from the tokens: the quotes are
// stripped from a token, so a quoted pipe (a value that is a literal pipe
// character) and an operator's pipe are the same token after it. A pipe joined
// to a word ("a|b") is found too, because every operator surface cuts at a pipe
// outside double quotes, joined to a word or not (command.ParsePipe).
func scanCommand(input string) (tokens []string, pipeAt int, err error) {
	tokens, pipeAt, _, err = command.ScanInvocation(input)
	if err != nil {
		return nil, noPipe, err
	}
	return tokens, pipeAt, err
}
