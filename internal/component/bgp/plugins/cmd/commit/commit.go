// Design: docs/architecture/api/commands.md — BGP commit workflow handlers

package commit

import (
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/transaction"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Keys of the response payload every commit handler returns.
//
// The peer identity and counter spellings are the ones every other multi-peer
// answer publishes (internal/component/bgp/plugins/cmd/peer/fields.go), so an
// operator who learned them at `show bgp` reads this answer already.
const (
	jsonKeyCommit  = "commit"
	jsonKeyMessage = "message"
	jsonKeyPeer    = "peer"
	jsonKeyPeers   = "peers"
	jsonKeyName    = "name"
	jsonKeyState   = "state"
	jsonKeyAction  = "action"

	// What the commit HELD. Named apart from the delivered counts because a
	// count of offered work read as delivered work is the defect this answer
	// exists to remove.
	jsonKeyRoutesQueued  = "routes-queued"
	jsonKeyWithdrawalsQd = "withdrawals-queued"

	// What LEFT, per peer and summed over the peers.
	jsonKeyRoutesAnn   = "routes-announced"
	jsonKeyRoutesWdr   = "routes-withdrawn"
	jsonKeyUpdatesSent = "updates-sent"
	jsonKeyEORSent     = "eor-sent"

	// What the operator ASKED for, which is a different fact from what left.
	jsonKeyEORRequested = "eor-requested"

	jsonKeyFamilies        = "families"
	jsonKeyReasons         = "reasons"
	jsonKeyRoutesDiscarded = "routes-discarded"
)

var (
	errMissingCommitArguments = errors.New("missing commit arguments")

	// errCommitNotCarriedInFull is what a shortfall error unwraps to, so a Go
	// caller can tell a shortfall from a command that could not run at all. It
	// is never returned on its own: the text an operator reads is the sentence
	// naming each peer, and shortfallError below says why that sentence has to
	// be the error's own text rather than the response's.
	errCommitNotCarriedInFull = errors.New("commit not carried in full by every matched peer")
)

// shortfallError is the error a shortfall answers with, and its text IS the
// operator-facing sentence naming each peer that took less than the commit
// queued.
//
// The sentence cannot live in the response alone. Every layer above the handler
// drops the response when the handler returns an error beside it:
// (*Server).dispatchCommandResponse (internal/component/plugin/server/dispatch.go)
// returns the error and discards the whole *plugin.Response before
// responseToDispatchOutput is reached, so the Error and Data fields go together.
// The Go error's own text is the one thing every transport carries, so the
// detail an operator needs belongs there.
type shortfallError struct {
	sentence string
}

// Error answers the sentence naming each peer and its reason.
func (e shortfallError) Error() string { return e.sentence }

// Unwrap answers the sentinel, so errors.Is keeps telling a shortfall from a
// command that could not run.
func (e shortfallError) Unwrap() error { return errCommitNotCarriedInFull }

// Sentinel errors for commit handlers.
var (
	// ErrCommitManagerNotAvailable is returned when the commit manager is nil.
	ErrCommitManagerNotAvailable = errors.New("commit manager not available")

	// ErrCommitManagerTypeAssertionFailed is returned when the commit manager
	// cannot be type-asserted to *transaction.CommitManager.
	ErrCommitManagerTypeAssertionFailed = errors.New("commit manager type assertion failed")
)

// requireCommitManager returns the commit manager or an error response.
// Type-asserts from the opaque any stored in plugin.Server.
func requireCommitManager(ctx *pluginserver.CommandContext) (*transaction.CommitManager, *plugin.Response, error) {
	cm := ctx.CommitManager()
	if cm == nil {
		return nil, &plugin.Response{
			Status: plugin.StatusError,
			Error:  "commit manager not available",
		}, ErrCommitManagerNotAvailable
	}
	typed, ok := cm.(*transaction.CommitManager)
	if !ok {
		return nil, &plugin.Response{
			Status: plugin.StatusError,
			Error:  "commit manager not available",
		}, ErrCommitManagerTypeAssertionFailed
	}
	return typed, nil, nil
}

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:commit", Handler: handleCommit},
	)
}

// Commit action constants.
const (
	actionEnd      = "end"
	actionEOR      = "eor"
	actionStart    = "start"
	actionRollback = "rollback"
	actionShow     = "show"
	actionWithdraw = "withdraw"
	actionList     = "list"
)

// commitActionKeywords is the set of valid commit action keywords.
var commitActionKeywords = map[string]bool{
	actionList: true, actionStart: true, actionEnd: true, actionEOR: true,
	actionRollback: true, actionShow: true, actionWithdraw: true,
}

// leafRoute is the keyword-only leaf of request commit that carries the prefix
// withdraw queues (ze-cli-commit-cmd).
const leafRoute = "route"

// handleCommit dispatches commit subcommands from the leaves the command model
// bound (ze-cli-commit-cmd): the action and name leaves, which take the words
// no keyword took, in the order typed, and the route leaf after its keyword.
//
// Canonical grammar (action before identifier):
//
//	commit list                          - list active commits
//	commit start <name>                  - start named commit
//	commit end <name>                    - flush without EOR
//	commit eor <name>                    - flush with EOR
//	commit rollback <name>               - discard queued routes
//	commit show <name>                   - show queued count
//	commit withdraw <name> route <pfx>   - withdraw a route
//
// Deprecated grammar (accepted with deprecation warning):
//
//	commit <name> start|end|eor|rollback|show|withdraw ...
func handleCommit(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	words := validated.PositionalTokens()
	if len(words) == 0 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: commit start|end|eor|rollback|show|withdraw <name> or commit list",
		}, errMissingCommitArguments
	}

	_, errResp, err := pluginserver.RequireReactor(ctx)
	if err != nil {
		return errResp, err
	}

	call, errResp, err := commitCallOf(words)
	if err != nil {
		return errResp, err
	}
	route, routeTyped := validated.Keyed(leafRoute)
	if routeTyped && call.action != actionWithdraw {
		return commitWordRefusal(leafRoute, call.action)
	}
	if call.action == actionList {
		if call.name != "" {
			return commitWordRefusal(call.name, actionList)
		}
		return handleCommitList(ctx)
	}
	if call.name == "" {
		return commitNameRefusal(call.action)
	}
	if call.action == actionWithdraw && !routeTyped {
		return commitRouteRefusal(call.name)
	}
	return dispatchCommitAction(ctx, call.action, call.name, route, call.deprecated)
}

// commitCall is the action and name the words no keyword took spell, in
// either order the grammar accepts.
type commitCall struct {
	action     string
	name       string // empty when no name was typed
	deprecated bool   // typed in the older <name> <action> order
}

// commitCallOf reads the action and name leaves from the words no keyword
// took. The action comes first, or second after the name in the deprecated
// order. A word past those two is a word the grammar does not declare, and is
// refused.
func commitCallOf(words []string) (commitCall, *plugin.Response, error) {
	var call commitCall
	switch {
	case commitActionKeywords[words[0]]:
		call.action, words = words[0], words[1:]
		if len(words) > 0 {
			call.name, words = words[0], words[1:]
		}
	case len(words) < 2:
		return call, &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: commit start|end|eor|rollback|show|withdraw <name>",
		}, fmt.Errorf("missing action for commit %q", words[0])
	case !commitActionKeywords[words[1]]:
		var tb textbuf.Buffer
		return call, &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Str("unknown commit action: ").Str(words[1]).String(),
		}, fmt.Errorf("unknown commit action: %s", words[1])
	default:
		call.name, call.action, call.deprecated, words = words[0], words[1], true, words[2:]
	}
	if len(words) > 0 {
		resp, err := commitWordRefusal(words[0], call.action)
		return call, resp, err
	}
	return call, nil, nil
}

// commitWordRefusal refuses a word that action does not take, naming the
// grammar it does take.
func commitWordRefusal(word, action string) (*plugin.Response, error) {
	var problem textbuf.Buffer
	problem.Str("unexpected word ").Quoted(word).Str(" after commit ").Str(action)
	refusal := opererr.New(problem.String(),
		"commit list takes no name, withdraw takes a name and route <prefix>, and every other action takes a name alone",
		commitGrammarOf(action))
	return plugin.OperatorErrorResponse(refusal), refusal
}

// commitNameRefusal refuses an action other than list typed with no name.
func commitNameRefusal(action string) (*plugin.Response, error) {
	var problem textbuf.Buffer
	problem.Str("missing name after commit ").Str(action)
	refusal := opererr.New(problem.String(),
		"every commit action but list acts on one named commit, and request commit list answers the names open now",
		commitGrammarOf(action))
	return plugin.OperatorErrorResponse(refusal), refusal
}

// commitRouteRefusal refuses a withdraw on the named commit typed with no
// route. The fix carries the name the operator typed.
func commitRouteRefusal(name string) (*plugin.Response, error) {
	var problem, fix textbuf.Buffer
	problem.Str("missing route after commit withdraw ").Str(name)
	fix.Str("request commit withdraw ").Str(name).Str(" route <prefix>")
	refusal := opererr.New(problem.String(),
		"withdraw queues the withdrawal of one prefix, given after the route keyword",
		fix.String())
	return plugin.OperatorErrorResponse(refusal), refusal
}

// commitGrammarOf is the line an operator types for action, the fix every
// commit refusal names.
func commitGrammarOf(action string) string {
	var grammar textbuf.Buffer
	grammar.Str("request commit ").Str(action)
	if action == actionWithdraw {
		grammar.Str(" <name> route <prefix>")
	} else if action != actionList {
		grammar.Str(" <name>")
	}
	return grammar.String()
}

// dispatchCommitAction routes a commit action to the right handler. route is
// the prefix withdraw queues, and is read by withdraw alone.
func dispatchCommitAction(ctx *pluginserver.CommandContext, action, name, route string, deprecated bool) (*plugin.Response, error) {
	withDeprecation := func(resp *plugin.Response, err error) (*plugin.Response, error) {
		if !deprecated || resp == nil || resp.Status != plugin.StatusDone {
			return resp, err
		}
		var tb textbuf.Buffer
		newForm := tb.Str("commit ").Str(action).Byte(' ').Str(name).String()
		if data, ok := resp.Data.(plugin.Map); ok {
			data["deprecated"] = tb.Reset().Str("use: ").Str(newForm).String()
		}
		return resp, err
	}

	switch action {
	case actionStart:
		return withDeprecation(handleNamedCommitStart(ctx, name))
	case actionEnd:
		return withDeprecation(handleNamedCommitEnd(ctx, name, false))
	case actionEOR:
		return withDeprecation(handleNamedCommitEnd(ctx, name, true))
	case actionRollback:
		return withDeprecation(handleNamedCommitRollback(ctx, name))
	case actionShow:
		return withDeprecation(handleNamedCommitShow(ctx, name))
	case actionWithdraw:
		return withDeprecation(handleNamedCommitWithdraw(ctx, name, route))
	default:
		var tb textbuf.Buffer
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Str("unknown commit action: ").Str(action).String(),
		}, fmt.Errorf("unknown commit action: %s", action)
	}
}

// handleCommitList returns all active commit names.
func handleCommitList(ctx *pluginserver.CommandContext) (*plugin.Response, error) {
	cm, errResp, err := requireCommitManager(ctx)
	if err != nil {
		return errResp, err
	}
	names := cm.List()
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"commits": names,
			"count":   len(names),
		},
	}, nil
}

// handleNamedCommitStart begins a new named commit.
func handleNamedCommitStart(ctx *pluginserver.CommandContext, name string) (*plugin.Response, error) {
	cm, errResp, err := requireCommitManager(ctx)
	if err != nil {
		return errResp, err
	}
	peerSelector := ctx.PeerSelector()

	if err := cm.Start(name, peerSelector); err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("failed to start commit: %v", err),
		}, err
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			jsonKeyCommit:  name,
			jsonKeyPeer:    peerSelector,
			jsonKeyMessage: "commit started",
		},
	}, nil
}

// handleNamedCommitEnd flushes the named commit.
// If sendEOR is true, sends EOR for affected families after routes.
func handleNamedCommitEnd(ctx *pluginserver.CommandContext, name string, sendEOR bool) (*plugin.Response, error) {
	cm, errResp, cmErr := requireCommitManager(ctx)
	if cmErr != nil {
		return errResp, cmErr
	}
	tx, err := cm.End(name)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("commit failed: %v", err),
		}, err
	}

	// Get routes and withdrawals from transaction
	routes := tx.Routes()
	withdrawals := tx.Withdrawals()

	if len(routes) == 0 && len(withdrawals) == 0 {
		// No routes to send
		action := actionEnd
		if sendEOR {
			action = actionEOR
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data: plugin.Map{
				jsonKeyCommit:  name,
				"action":       action,
				"queued":       0,
				jsonKeyMessage: "commit empty, nothing sent",
			},
		}, nil
	}

	// Send routes to matching peers via BGP Reactor
	bgpReactor, errResp, bgpErr := requireBGPReactor(ctx)
	if bgpErr != nil {
		return errResp, bgpErr
	}
	result, err := bgpReactor.SendRoutes(selector.ParseDefault(tx.PeerSelector()), routes, withdrawals, sendEOR, ctx.Sender)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("failed to send routes: %v", err),
		}, err
	}

	action := actionEnd
	if sendEOR {
		action = actionEOR
	}

	data := plugin.Map{
		jsonKeyCommit:        name,
		jsonKeyAction:        action,
		jsonKeyPeer:          tx.PeerSelector(),
		jsonKeyRoutesQueued:  result.RoutesQueued,
		jsonKeyWithdrawalsQd: result.WithdrawalsQueued,
		jsonKeyRoutesAnn:     result.RoutesAnnounced,
		jsonKeyRoutesWdr:     result.RoutesWithdrawn,
		jsonKeyUpdatesSent:   result.UpdatesSent,
		jsonKeyEORSent:       result.EORSent,
		jsonKeyEORRequested:  result.EORRequested,
		jsonKeyFamilies:      result.Families,
		jsonKeyPeers:         peerRows(result.Peers),
	}

	// A peer that took less than the commit queued makes this an error, because
	// this rail drops the work rather than queueing it for establishment
	// (SendRoutes, reactor_api_batch.go). A `done` envelope over dropped work
	// tells a script nothing, which is the defect this answer exists to remove.
	short := shortfallSentence(name, action, result.Peers)
	if short == "" {
		return &plugin.Response{Status: plugin.StatusDone, Data: data}, nil
	}

	// The sentence repeats what the rows already say, on purpose: every
	// transport that carries an error answer drops Data with it
	// (responseToDispatchOutput in internal/component/plugin/server/dispatch.go,
	// answerValue in pkg/plugin/sdk/sdk_engine.go), so the sentence is the only
	// part a plugin or a remote operator receives. It is returned as the error's
	// own text as well, because the layer above discards this response whole
	// whenever an error comes back with it (shortfallError).
	return &plugin.Response{
		Status: plugin.StatusError,
		Error:  short,
		Data:   data,
	}, shortfallError{sentence: short}
}

// peerRows renders the reactor's per-peer rows as the answer's `peers` payload:
// a map keyed by peer address, which is the shape every multi-peer answer here
// already uses (handleBgpPeerList, internal/component/bgp/plugins/cmd/peer).
// `| table` renders it as one row per peer with no other support needed.
func peerRows(peers []bgptypes.PeerCommitResult) map[string]any {
	rows := make(map[string]any, len(peers))
	for i := range peers {
		p := &peers[i]
		row := map[string]any{
			jsonKeyState:       p.State,
			jsonKeyRoutesAnn:   p.RoutesAnnounced,
			jsonKeyRoutesWdr:   p.RoutesWithdrawn,
			jsonKeyUpdatesSent: p.UpdatesSent,
			jsonKeyEORSent:     p.EORSent,
		}
		if p.Name != "" {
			row[jsonKeyName] = p.Name
		}
		if len(p.Reasons) > 0 {
			row[jsonKeyReasons] = p.Reasons
		}
		rows[p.Address] = row
	}
	return rows
}

// shortfallSentence names every peer that took less than the commit queued, with
// the reason each one carries. It answers the empty string when every peer took
// everything, which is what makes the command answer `done`.
func shortfallSentence(name, action string, peers []bgptypes.PeerCommitResult) string {
	var tb textbuf.Buffer
	tb.Str("commit ").Str(action).Byte(' ').Str(name).Str(" not carried in full by: ")

	written := 0
	for i := range peers {
		p := &peers[i]
		if len(p.Reasons) == 0 {
			continue
		}
		if written > 0 {
			tb.Str(", ")
		}
		tb.Str(p.Address).Str(" (").Str(textbuf.Join(p.Reasons, " ")).Byte(')')
		written++
	}
	if written == 0 {
		return ""
	}
	return tb.String()
}

// handleNamedCommitRollback discards all queued routes in the commit.
func handleNamedCommitRollback(ctx *pluginserver.CommandContext, name string) (*plugin.Response, error) {
	cm, errResp, cmErr := requireCommitManager(ctx)
	if cmErr != nil {
		return errResp, cmErr
	}
	discarded, err := cm.Rollback(name)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("rollback failed: %v", err),
		}, err
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			jsonKeyCommit:          name,
			jsonKeyRoutesDiscarded: discarded,
			jsonKeyMessage:         "commit rolled back",
		},
	}, nil
}

// handleNamedCommitShow returns info about a pending commit.
func handleNamedCommitShow(ctx *pluginserver.CommandContext, name string) (*plugin.Response, error) {
	cm, errResp, cmErr := requireCommitManager(ctx)
	if cmErr != nil {
		return errResp, cmErr
	}
	tx, err := cm.Get(name)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("commit not found: %v", err),
		}, err
	}

	families := tx.Families()
	familyStrs := make([]string, len(families))
	for i, f := range families {
		var b textbuf.Buffer
		familyStrs[i] = b.Reset().Int(int64(f.AFI)).Byte('/').Int(int64(f.SAFI)).String()
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			jsonKeyCommit: name,
			jsonKeyPeer:   tx.PeerSelector(),
			"queued":      tx.Count(),
			"withdrawals": tx.WithdrawalCount(),
			"families":    familyStrs,
		},
	}, nil
}

// handleNamedCommitWithdraw queues a route withdrawal to a named commit.
// Syntax: commit withdraw <name> route <prefix>; route is the value of the
// route leaf.
func handleNamedCommitWithdraw(ctx *pluginserver.CommandContext, name, route string) (*plugin.Response, error) {
	cm, errResp, cmErr := requireCommitManager(ctx)
	if cmErr != nil {
		return errResp, cmErr
	}
	tx, err := cm.Get(name)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("commit not found: %v", err),
		}, err
	}

	prefix, err := netip.ParsePrefix(route)
	if err != nil {
		var tb textbuf.Buffer
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Str("invalid prefix: ").Str(route).String(),
		}, err
	}

	// Build NLRI
	var n nlri.NLRI
	if prefix.Addr().Is4() {
		n = nlri.NewINET(family.IPv4Unicast, prefix, 0, false)
	} else {
		n = nlri.NewINET(family.IPv6Unicast, prefix, 0, false)
	}

	// Queue withdrawal
	tx.QueueWithdraw(n)

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			jsonKeyCommit: name,
			"prefix":      prefix.String(),
			"withdrawals": tx.WithdrawalCount(),
		},
	}, nil
}
