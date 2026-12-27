// Design: docs/architecture/api/commands.md — BGP commit workflow handlers
// Detail: announce.go — the announcements a commit holds and releases
// Detail: send.go — the send bgp commands a commit stands for, and their judgment
// Detail: retry.go — the commands offered for what a commit did not carry
// Detail: peers.go — the rows that state what each peer took

package commit

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/transaction"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Keys of the response payload every commit handler returns.
const (
	jsonKeyCommit          = "commit"
	jsonKeyNetworkInstance = "network-instance"
	jsonKeyMessage         = "message"
	jsonKeyPeer            = "peer"
	jsonKeyAction          = "action"
	jsonKeyQueued          = "queued"
	jsonKeyWithdr          = "withdrawals"

	// What the commit HELD. Named apart from the delivered counts because a
	// count of offered work read as delivered work is the defect this answer
	// exists to remove.
	jsonKeyRoutesQueued  = "routes-queued"
	jsonKeyWithdrawalsQd = "withdrawals-queued"

	// What was HANDED OVER, as `send bgp` counts it: a route a peer's queue took
	// for the establishment of its session is counted.
	jsonKeyRoutesAnn = "routes-announced"

	// What was SENT, summed over the peers: a withdrawal that waits in a queue is
	// not counted. An End-of-RIB is, once it is queued behind the routes it closes.
	jsonKeyRoutesWdr = "routes-withdrawn"
	jsonKeyEORSent   = "eor-sent"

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
	// naming each part, and shortfallError below says why that sentence has to
	// be the error's own text rather than the response's.
	errCommitNotCarriedInFull = errors.New("commit not carried in full by every matched peer")
)

// shortfallError is the error a shortfall answers with, and its text IS the
// operator-facing sentence naming each part of the commit that was not carried
// in full, with its peers.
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

// Error answers the sentence naming each part and its reason.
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
func requireCommitManager(ctx *plugindispatch.CommandContext) (*transaction.CommitManager, *plugin.Response, error) {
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
	command.RegisterInstanceCommand("request commit")
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:commit", Handler: handleCommit},
	)
}

// enumeration: yang ze-cli-commit-cmd/request/commit/action
//
// Commit action constants.
const (
	actionEnd      = "end"
	actionEOR      = "eor"
	actionStart    = "start"
	actionRollback = "rollback"
	actionShow     = "show"
	actionWithdraw = "withdraw"
	actionList     = "list"
	actionAnnounce = "announce"
)

// commitActions are the commit action keywords, in the order the YANG
// enumeration of the action leaf declares them (ze-cli-commit-cmd).
var commitActions = []string{
	actionList, actionStart, actionEnd, actionEOR, actionRollback, actionShow, actionWithdraw, actionAnnounce,
}

// commitActionFix is the fix of a first word that is no commit action: the
// help of request commit, which lists its actions and their grammar.
const commitActionFix = `show command help "request commit"`

// leafRoute is the keyword-only leaf of request commit that carries the prefix
// withdraw queues (ze-cli-commit-cmd).
const leafRoute = "route"

// leafPeer and leafText are the keyword-only leaves announce takes: the peers
// the routes are for, and the update text, which takes the rest of the line.
const (
	leafPeer = "peer"
	leafText = "text"
)

// handleCommit dispatches commit subcommands from the leaves the command model
// bound (ze-cli-commit-cmd): the action and name leaves, which take the words
// no keyword took, in the order typed, and the route leaf after its keyword.
//
// Grammar (action before identifier):
//
//	commit list                          - list active commits
//	commit start <name>                  - start named commit
//	commit end <name>                    - flush without EOR
//	commit eor <name>                    - flush with EOR
//	commit rollback <name>               - discard queued routes
//	commit show <name>                   - show queued count
//	commit withdraw <name> route <pfx>   - withdraw a route
//	commit announce <name> peer <selector> text <update text>
//	                                     - hold an announcement
func handleCommit(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	words := validated.PositionalTokens()
	if len(words) == 0 {
		return commitActionMissing()
	}

	_, errResp, err := plugindispatch.RequireBGP(ctx, noBGPConsequence)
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
	peer, peerTyped := validated.Keyed(leafPeer)
	if peerTyped && call.action != actionAnnounce {
		return commitWordRefusal(leafPeer, call.action)
	}
	text, textTyped := validated.Keyed(leafText)
	if textTyped && call.action != actionAnnounce {
		return commitWordRefusal(leafText, call.action)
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
	if call.action == actionAnnounce {
		if !peerTyped {
			return commitAnnounceRefusal(call.name, leafPeer)
		}
		if !textTyped {
			return commitAnnounceRefusal(call.name, leafText)
		}
		return handleNamedCommitAnnounce(ctx, call.name, peer, text)
	}
	return dispatchCommitAction(ctx, call.action, call.name, route)
}

// commitCall is the action and name the words no keyword took spell.
type commitCall struct {
	action string
	name   string // empty when no name was typed
}

// commitCallOf reads the action and name leaves from the words no keyword
// took, the action first and the name after it. A first word that is no
// action, and a word past those two, are words the grammar does not declare,
// and are refused.
func commitCallOf(words []string) (commitCall, *plugin.Response, error) {
	var call commitCall
	if !slices.Contains(commitActions, words[0]) {
		resp, err := commitActionRefusal(words[0])
		return call, resp, err
	}
	call.action, words = words[0], words[1:]
	if len(words) > 0 {
		call.name, words = words[0], words[1:]
	}
	if len(words) > 0 {
		resp, err := commitWordRefusal(words[0], call.action)
		return call, resp, err
	}
	return call, nil, nil
}

// commitActionMissing refuses request commit typed with no action.
func commitActionMissing() (*plugin.Response, error) {
	var why textbuf.Buffer
	why.Str("request commit takes its action first, one of: ").Str(strings.Join(commitActions, ", "))
	refusal := opererr.Wrap(errMissingCommitArguments, "missing action after commit", why.String(), commitActionFix)
	return plugin.OperatorErrorResponse(refusal), refusal
}

// commitActionRefusal refuses a first word that is none of the commit
// actions, naming the actions the grammar takes there. Its fix is the
// command's help, a line the operator can run as written, and is built from
// no word the operator typed.
func commitActionRefusal(word string) (*plugin.Response, error) {
	var problem, why textbuf.Buffer
	problem.Str("unknown commit action ").Quoted(word)
	why.Str("request commit takes its action first, one of: ").Str(strings.Join(commitActions, ", "))
	refusal := opererr.New(problem.String(), why.String(), commitActionFix)
	return plugin.OperatorErrorResponse(refusal), refusal
}

// commitWordRefusal refuses a word that action does not take, naming the
// grammar it does take.
func commitWordRefusal(word, action string) (*plugin.Response, error) {
	var problem textbuf.Buffer
	problem.Str("unexpected word ").Quoted(word).Str(" after commit ").Str(action)
	refusal := opererr.New(problem.String(),
		"commit list takes no name, withdraw takes a name and route <prefix>, announce takes a name, peer <selector> and text <update text>, and every other action takes a name alone",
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
	fix.Str("request commit withdraw ")
	command.WriteInvocationValue(&fix, name)
	fix.Str(" route <prefix>")
	refusal := opererr.New(problem.String(),
		"withdraw queues the withdrawal of one prefix, given after the route keyword",
		fix.String())
	return plugin.OperatorErrorResponse(refusal), refusal
}

// commitAnnounceRefusal refuses an announce typed without the peer or the text
// leaf. An absent peer is never read as every peer.
func commitAnnounceRefusal(name, leaf string) (*plugin.Response, error) {
	var problem, fix textbuf.Buffer
	problem.Str("missing ").Str(leaf).Str(" after commit announce ").Str(name)
	fix.Str("request commit announce ")
	command.WriteInvocationValue(&fix, name)
	fix.Str(" peer <selector> text <update text>")
	refusal := opererr.New(problem.String(),
		"announce holds the routes of one update text for the peers named after the peer keyword, * for every peer",
		fix.String())
	return plugin.OperatorErrorResponse(refusal), refusal
}

// commitGrammarOf is the line an operator types for action, the fix every
// commit refusal names.
func commitGrammarOf(action string) string {
	var grammar textbuf.Buffer
	grammar.Str("request commit ").Str(action)
	switch action {
	case actionList:
	case actionWithdraw:
		grammar.Str(" <name> route <prefix>")
	case actionAnnounce:
		grammar.Str(" <name> peer <selector> text <update text>")
	default:
		grammar.Str(" <name>")
	}
	return grammar.String()
}

// dispatchCommitAction routes a commit action to the right handler. route is
// the prefix withdraw queues, and is read by withdraw alone.
func dispatchCommitAction(ctx *plugindispatch.CommandContext, action, name, route string) (*plugin.Response, error) {
	switch action {
	case actionStart:
		return handleNamedCommitStart(ctx, name)
	case actionEnd:
		return handleNamedCommitEnd(ctx, name, false)
	case actionEOR:
		return handleNamedCommitEnd(ctx, name, true)
	case actionRollback:
		return handleNamedCommitRollback(ctx, name)
	case actionShow:
		return handleNamedCommitShow(ctx, name)
	case actionWithdraw:
		return handleNamedCommitWithdraw(ctx, name, route)
	default:
		var tb textbuf.Buffer
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Str("unknown commit action: ").Str(action).String(),
		}, fmt.Errorf("unknown commit action: %s", action)
	}
}

func effectiveInstance(ctx *plugindispatch.CommandContext) string {
	if ctx == nil {
		return ""
	}
	if ctx.Instance != "" {
		return normalizeInstance(ctx.Instance)
	}
	return normalizeInstance(ctx.NetworkInstance)
}

func instanceCommand(bare, instance string) string {
	if instance == "" {
		return bare
	}
	words := strings.Fields(bare)
	if len(words) == 0 {
		return bare
	}
	return textbuf.Join(command.WithInstance(words, instance), " ")
}

func normalizeInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

// handleCommitList returns all active commit names in ctx's network instance.
func handleCommitList(ctx *plugindispatch.CommandContext) (*plugin.Response, error) {
	cm, errResp, err := requireCommitManager(ctx)
	if err != nil {
		return errResp, err
	}
	names := cm.ListInInstance(effectiveInstance(ctx))
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"commits": names,
			"count":   len(names),
		},
	}, nil
}

// handleNamedCommitStart begins a new named commit in ctx's network instance.
func handleNamedCommitStart(ctx *plugindispatch.CommandContext, name string) (*plugin.Response, error) {
	cm, errResp, err := requireCommitManager(ctx)
	if err != nil {
		return errResp, err
	}
	peerSelector := ctx.PeerSelector()
	inst := effectiveInstance(ctx)

	if err := cm.StartInInstance(inst, name, peerSelector); err != nil {
		if errors.Is(err, transaction.ErrTooManyCommits) {
			return announceRefusal(startRefusal(name, err))
		}
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("failed to start commit: %v", err),
		}, err
	}

	data := plugin.Map{
		jsonKeyCommit:  name,
		jsonKeyPeer:    peerSelector,
		jsonKeyMessage: "commit started",
	}
	if inst != "" {
		data[jsonKeyNetworkInstance] = inst
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   data,
	}, nil
}

// handleNamedCommitEnd sends what the named commit holds: the withdrawals first,
// then the announcements in the order they were queued, then, if sendEOR is
// true, an End-of-RIB for each affected family.
//
// Every held route, withdrawn or announced, is judged before anything is sent,
// for the caller that ends the commit. A refusal leaves the commit open and
// unsent.
func handleNamedCommitEnd(ctx *plugindispatch.CommandContext, name string, sendEOR bool) (*plugin.Response, error) {
	cm, errResp, cmErr := requireCommitManager(ctx)
	if cmErr != nil {
		return errResp, cmErr
	}
	tx, err := cm.GetInInstance(effectiveInstance(ctx), name)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("commit failed: %v", err),
		}, err
	}
	bgpReactor, errResp, bgpErr := requireBGPReactor(ctx)
	if bgpErr != nil {
		return errResp, bgpErr
	}

	announcements, withdrawals, revision := tx.Held()
	if refusal := judgeHeld(ctx, bgpReactor, tx, announcements, withdrawals); refusal != nil {
		return announceRefusal(refusal)
	}
	held := tx.Count()
	if err := cm.EndAt(tx, revision); err != nil {
		return announceRefusal(endRefusal(name, err))
	}

	action := actionEnd
	if sendEOR {
		action = actionEOR
	}
	if len(announcements) == 0 && len(withdrawals) == 0 {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data: plugin.Map{
				jsonKeyCommit:  name,
				"action":       action,
				jsonKeyQueued:  0,
				jsonKeyMessage: "commit empty, nothing sent",
			},
		}, nil
	}

	sent := sentLines{lines: announcements}
	var released releasedRoutes
	releaseWithdrawals(ctx, tx.PeerSelector(), withdrawals, &sent, &released)
	releaseAnnouncements(ctx, &sent, &released)
	if sendEOR {
		releaseEOR(ctx, bgpReactor, announcements, tx.PeerSelector(), withdrawals, &released)
	}

	data := plugin.Map{
		jsonKeyCommit:            name,
		jsonKeyAction:            action,
		jsonKeyPeer:              tx.PeerSelector(),
		jsonKeyRoutesQueued:      held,
		jsonKeyWithdrawalsQd:     len(withdrawals),
		jsonKeyRoutesAnn:         released.announced,
		jsonKeyRoutesWdr:         released.withdrawn,
		jsonKeyEORSent:           released.eorSent,
		jsonKeyEORRequested:      sendEOR,
		jsonKeyFamilies:          heldFamilies(announcements, withdrawals),
		jsonKeyWithdrawalResults: released.withdrawalRows,
		jsonKeyAnnouncements:     released.announcementRows,
	}
	if inst := tx.NetworkInstance(); inst != "" {
		data[jsonKeyNetworkInstance] = inst
	}

	// A commit that only announced asked the reactor about no peer, so it has no
	// row: the rows of jsonKeyAnnouncements are its outcome.
	peers := released.report.Peers
	if len(peers) > 0 {
		withdrew := len(withdrawals) > 0
		data[jsonKeyPeers] = peerRows(peers, withdrew)
		if withdrew {
			data[jsonKeyUpdatesSent] = released.report.Totals().UpdatesSent
		}
	}

	// Work the commit held and lost makes this an error. A `done` envelope over
	// dropped work tells a script nothing. Work a peer's queue holds is not lost.
	failures := append(peerFailures(peers), released.failures...)
	if len(failures) == 0 {
		return &plugin.Response{Status: plugin.StatusDone, Data: data}, nil
	}
	short := shortfallSentence(name, action, failures) + retryAdvice(released.retries)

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

// shortfallSentence names each part of the commit that was not carried in full,
// with its peers and its reason.
func shortfallSentence(name, action string, failures []string) string {
	var tb textbuf.Buffer
	tb.Str("commit ").Str(action).Byte(' ').Str(name).Str(" not carried in full by: ").Str(textbuf.Join(failures, ", "))
	return tb.String()
}

// handleNamedCommitRollback discards all queued routes in the commit. The
// caller needs the authorization to send every one of them, as at end, so that
// a caller allowed `request commit` alone cannot discard the commit of another.
// Whether the peers still exist is not asked: a commit for a removed peer has
// no other way to be closed.
func handleNamedCommitRollback(ctx *plugindispatch.CommandContext, name string) (*plugin.Response, error) {
	cm, errResp, cmErr := requireCommitManager(ctx)
	if cmErr != nil {
		return errResp, cmErr
	}
	tx, err := cm.GetInInstance(effectiveInstance(ctx), name)
	if err != nil {
		return rollbackFailure(err)
	}
	for {
		announcements, withdrawals, revision := tx.Held()
		if refusal := authorizeSends(ctx, heldSends(tx, announcements, withdrawals)); refusal != nil {
			return announceRefusal(refusal)
		}
		err := cm.EndAt(tx, revision)
		if err == nil {
			break
		}
		// Another caller queued a route since, which is judged in its turn. Each
		// pass needs one more such route, and the budget bounds those.
		if !errors.Is(err, transaction.ErrCommitChanged) {
			return rollbackFailure(err)
		}
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			jsonKeyCommit:          name,
			jsonKeyRoutesDiscarded: tx.TotalCount(), // Closed, so nothing changes it.
			jsonKeyMessage:         "commit rolled back",
		},
	}, nil
}

func rollbackFailure(err error) (*plugin.Response, error) {
	return &plugin.Response{
		Status: plugin.StatusError,
		Error:  fmt.Sprintf("rollback failed: %v", err),
	}, err
}

// handleNamedCommitShow returns info about a pending commit.
func handleNamedCommitShow(ctx *plugindispatch.CommandContext, name string) (*plugin.Response, error) {
	cm, errResp, cmErr := requireCommitManager(ctx)
	if cmErr != nil {
		return errResp, cmErr
	}
	tx, err := cm.GetInInstance(effectiveInstance(ctx), name)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("commit not found: %v", err),
		}, err
	}

	announcements, withdrawals, _ := tx.Held()
	families := tx.Families()
	familyStrs := make([]string, len(families))
	for i, f := range families {
		var b textbuf.Buffer
		familyStrs[i] = b.Reset().Int(int64(f.AFI)).Byte('/').Int(int64(f.SAFI)).String()
	}

	data := plugin.Map{
		jsonKeyCommit: name,
		jsonKeyPeer:   tx.PeerSelector(),
		jsonKeyQueued: tx.Count(),
		jsonKeyWithdr: tx.WithdrawalCount(),
		"families":    familyStrs,

		jsonKeyAnnouncements:    announcementRows(announcements),
		jsonKeyWithdrawalRoutes: withdrawalRows(withdrawals),
	}
	if inst := tx.NetworkInstance(); inst != "" {
		data[jsonKeyNetworkInstance] = inst
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   data,
	}, nil
}

// handleNamedCommitWithdraw queues a route withdrawal to a named commit.
// Syntax: commit withdraw <name> route <prefix>; route is the value of the
// route leaf.
//
// The withdrawal is judged as handleNamedCommitAnnounce judges an announcement:
// one that could not be sent would keep the whole commit from ending.
// handleNamedCommitEnd judges it again, because the answer can change while the
// commit is open.
func handleNamedCommitWithdraw(ctx *plugindispatch.CommandContext, name, route string) (*plugin.Response, error) {
	cm, errResp, cmErr := requireCommitManager(ctx)
	if cmErr != nil {
		return errResp, cmErr
	}
	inst := effectiveInstance(ctx)
	tx, err := cm.GetInInstance(inst, name)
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

	if masked := prefix.Masked(); masked != prefix {
		var problem, fix textbuf.Buffer
		problem.Str(route).Str(" has bits set past its prefix length")
		fix.Str(instanceCommand("request commit withdraw", inst)).Byte(' ')
		command.WriteInvocationValue(&fix, name)
		fix.Str(" route ").Str(masked.String())
		return announceRefusal(opererr.New(problem.String(),
			"a route is named by its network prefix, and those bits are not part of it", fix.String()))
	}

	// Build NLRI
	var n nlri.NLRI
	if prefix.Addr().Is4() {
		n = nlri.NewINET(family.IPv4Unicast, prefix, 0, false)
	} else {
		n = nlri.NewINET(family.IPv6Unicast, prefix, 0, false)
	}

	bgpReactor, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	var fix textbuf.Buffer
	fix.Str(instanceCommand("request commit withdraw", inst)).Byte(' ')
	command.WriteInvocationValue(&fix, name)
	fix.Str(" route <prefix>")
	if refusal := judgeSends(ctx, bgpReactor, withdrawalSends(tx.PeerSelector(), []nlri.NLRI{n}), fix.String()); refusal != nil {
		return announceRefusal(refusal)
	}

	// Queue withdrawal
	if err := tx.QueueWithdraw(n); err != nil {
		return announceRefusal(queueRefusal(name, err))
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			jsonKeyCommit: name,
			"prefix":      prefix.String(),
			jsonKeyWithdr: tx.WithdrawalCount(),
		},
	}, nil
}
