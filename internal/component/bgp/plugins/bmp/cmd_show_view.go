// Design: docs/architecture/cli/output-and-pipes.md -- show bmp as one structured tree with pipe views
// Related: cmd_show.go -- engine-side proxy that forwards show bmp to this plugin
// Related: state.go -- the session, peer and collector rows this tree carries
// Related: bmp.go -- OnExecuteCommand hands show bmp to handleCommand

package bmp

import (
	"context"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// cmdShowBMP is the one BMP display subject. The retired `show bmp sessions`,
// `peers`, `collectors` and `rib` subcommands are branches of its tree, reached
// with `| get <branch>` or the branch alias of the same name.
const cmdShowBMP = "show bmp"

const (
	pipeOpStatus  = "status"
	pipeOpSummary = "summary"
	pipeOpGet     = "get"

	pipeArgNone = "none"
	pipeArgText = "text"

	branchSessions   = "sessions"
	branchPeers      = "peers"
	branchCollectors = "collectors"
	branchRIB        = "rib"

	// ribDispatchTimeout bounds the `| rib` branch, which asks the RIB plugin.
	ribDispatchTimeout = 10 * time.Second
)

// bmpShowView names which answer a `show bmp` pipe chain selects.
type bmpShowView uint8

const (
	bmpViewOverview bmpShowView = iota
	bmpViewStatus
	bmpViewSummary
	bmpViewBranch
)

// bmpShowQuery is a parsed `show bmp` pipe chain.
type bmpShowQuery struct {
	view   bmpShowView
	branch string
}

// handleCommand answers the commands this plugin serves. `show bmp` is the only
// one: any other name, and any positional word after `show bmp`, is refused
// with the pipe form that replaced it.
func (bp *bmpPlugin) handleCommand(command string, args []string, pipes []sdk.PipeOperation) (string, any, error) {
	if command != cmdShowBMP {
		var tb textbuf.Buffer
		tb.Str("bmp: unknown command ").Quoted(boundedBMPWord(command))
		return statusError, "", opererr.New(tb.String(), "the bgp-bmp plugin serves show bmp only", cmdShowBMP)
	}
	if len(args) > 0 {
		return statusError, "", refuseBMPPositionalArgs(args)
	}
	query, err := parseBMPShowPipe(pipes)
	if err != nil {
		return statusError, "", err
	}
	switch query.view {
	case bmpViewStatus:
		return statusDone, bmpStatusPayload(bp.showRows()), nil
	case bmpViewSummary:
		return statusDone, bmpCountsPayload(bp.showRows()), nil
	case bmpViewBranch:
		return bp.branchCommand(query.branch)
	case bmpViewOverview:
		return statusDone, bmpOverviewPayload(bp.showRows()), nil
	default:
		panic("BUG: bmp: unknown show view")
	}
}

// bmpShowRows is one consistent read of the three row lists of `show bmp`.
type bmpShowRows struct {
	sessions   []monitoredRouter
	peers      []monitoredPeer
	collectors []collectorStatus
}

func (bp *bmpPlugin) showRows() bmpShowRows {
	bp.mu.RLock()
	senders := bp.senders
	bp.mu.RUnlock()
	return bmpShowRows{
		sessions:   bp.state.sessionRows(),
		peers:      bp.state.peerRows(),
		collectors: collectorRows(senders),
	}
}

// branchCommand answers one branch, in the same named envelope the retired
// subcommand of that name answered.
func (bp *bmpPlugin) branchCommand(branch string) (string, any, error) {
	switch branch {
	case branchSessions:
		return bp.state.sessionsCommand()
	case branchPeers:
		return bp.state.peersCommand()
	case branchCollectors:
		bp.mu.RLock()
		senders := bp.senders
		bp.mu.RUnlock()
		return bp.state.collectorsCommand(senders)
	case branchRIB:
		// The BMP RIB is the BGP RIB's bmp protocol namespace, so the branch is
		// materialized only when selected, never on the bare command.
		if bp.plugin == nil {
			return statusError, "", errPluginNotInitialized
		}
		ctx, cancel := context.WithTimeout(context.Background(), ribDispatchTimeout)
		defer cancel()
		status, data, err := bp.plugin.DispatchCommand(ctx, "show bgp rib | limit protocol "+protocolBMP)
		if err != nil {
			return statusError, "", err
		}
		return status, data, nil
	}
	panic("BUG: bmp: branch " + branch + " passed parseBMPShowPipe")
}

func bmpCountsPayload(rows bmpShowRows) map[string]any {
	peersUp := 0
	for i := range rows.peers {
		if rows.peers[i].IsUp {
			peersUp++
		}
	}
	return map[string]any{
		"sessions-total":       len(rows.sessions),
		"peers-total":          len(rows.peers),
		"peers-up":             peersUp,
		"collectors-total":     len(rows.collectors),
		"collectors-connected": connectedCollectors(rows.collectors),
	}
}

// bmpStatusPayload is the health view: the totals, whether every configured
// collector holds a connection, and the collector rows that decide it.
func bmpStatusPayload(rows bmpShowRows) map[string]any {
	payload := bmpCountsPayload(rows)
	payload["healthy"] = connectedCollectors(rows.collectors) == len(rows.collectors)
	payload[branchCollectors] = rows.collectors
	return payload
}

// bmpOverviewPayload is bare `show bmp`: the totals beside the session, peer
// and collector rows. The RIB branch stays lazy (`| rib`).
func bmpOverviewPayload(rows bmpShowRows) map[string]any {
	payload := bmpCountsPayload(rows)
	payload[branchSessions] = rows.sessions
	payload[branchPeers] = rows.peers
	payload[branchCollectors] = rows.collectors
	return payload
}

func connectedCollectors(collectors []collectorStatus) int {
	connected := 0
	for i := range collectors {
		if collectors[i].Connected {
			connected++
		}
	}
	return connected
}

// parseBMPShowPipe reads the declared operations of a `show bmp` chain:
// `| status`, `| summary` and `| get <branch>` (the branch aliases expand to
// `| get`). It refuses two views at once and a branch the tree does not hold.
func parseBMPShowPipe(pipes []sdk.PipeOperation) (bmpShowQuery, error) {
	var query bmpShowQuery
	for _, op := range pipes {
		var next bmpShowQuery
		switch strings.ToLower(op.Name) {
		case pipeOpStatus:
			next.view = bmpViewStatus
		case pipeOpSummary:
			next.view = bmpViewSummary
		case pipeOpGet:
			branch, err := bmpBranchOf(op.Args)
			if err != nil {
				return bmpShowQuery{}, err
			}
			next = bmpShowQuery{view: bmpViewBranch, branch: branch}
		default:
			var tb textbuf.Buffer
			tb.Str("show bmp does not own the pipe operation ").Quoted(boundedBMPWord(op.Name))
			return bmpShowQuery{}, opererr.New(tb.String(),
				"show bmp answers | status, | summary and | get <branch>",
				"show bmp | status")
		}
		if query.view != bmpViewOverview {
			return bmpShowQuery{}, opererr.New(
				"show bmp selects one view at a time",
				"| status, | summary and a branch (| sessions, | peers, | collectors, | rib) are separate views of show bmp",
				"show bmp | status")
		}
		query = next
	}
	return query, nil
}

func bmpBranchOf(args []string) (string, error) {
	if len(args) == 1 {
		switch branch := strings.ToLower(args[0]); branch {
		case branchSessions, branchPeers, branchCollectors, branchRIB:
			return branch, nil
		}
	}
	return "", opererr.New(
		"show bmp | get takes one branch name",
		"the show bmp tree holds the branches sessions, peers, collectors and rib",
		"show bmp | get peers")
}

// refuseBMPPositionalArgs refuses a word after `show bmp`. The four retired
// subcommands and the retired status view are named with the pipe that
// replaced each; any other word is refused without echoing it.
func refuseBMPPositionalArgs(args []string) *opererr.Error {
	switch word := strings.ToLower(args[0]); word {
	case branchSessions, branchPeers, branchCollectors, branchRIB, pipeOpStatus:
		var problem, why, fix textbuf.Buffer
		problem.Quoted(cmdShowBMP + " " + word).Str(" is retired")
		why.Str("BMP ").Str(word).Str(" moved onto show bmp as the | ").Str(word).Str(" pipe view")
		fix.Str(cmdShowBMP).Str(" | ").Str(word)
		return opererr.New(problem.String(), why.String(), fix.String())
	}
	return opererr.New(
		"show bmp takes no positional arguments",
		"select a view with | status, | summary, | sessions, | peers, | collectors or | rib",
		cmdShowBMP)
}

// boundedBMPWord bounds an operator-typed word before it lands in a refusal.
func boundedBMPWord(word string) string {
	const wordOctetsMax = 64
	if len(word) > wordOctetsMax {
		return word[:wordOctetsMax]
	}
	return word
}

// commandDecls are the commands this plugin answers. It has two readers and
// MUST stay one function: init() puts it on the registry.Registration, and
// runBMPPlugin sends it in the Stage 1 sdk.Registration.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:      cmdShowBMP,
			ShortHelp: "Show BMP receiver sessions, monitored peers and collectors, with their totals.",
			Description: "Lists BMP receiver sessions, the peers they report and the collectors this " +
				"router feeds, beside their totals. Select one branch with | sessions, | peers, " +
				"| collectors or | rib (the BMP-monitored routes), or a view with | status or | summary.",
			Shape: "tab",
			Columns: []string{
				"remote", "router", "name", "rib-peer", "address", "sys-name", "peer-as", "port",
				"peer-bgp-id", "up", "connected", "sys-descr", "ipv6", "since", "initiation-strings",
			},
			AddressFields: []string{"remote", "router", "address"},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowBMP, Summary: "Show BMP sessions, monitored peers and collectors"},
				{Command: cmdShowBMP + " | status", Summary: "Show whether every BMP collector is connected"},
				{Command: cmdShowBMP + " | peers", Summary: "Show the peers BMP sessions report"},
				{Command: cmdShowBMP + " | rib", Summary: "Show the routes BMP sessions report"},
			},
		},
	}
}

// pipeDecls declares the pipe operations and branch aliases `show bmp` owns.
// Both registry.Registration and sdk.Registration read this one declaration.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{Command: cmdShowBMP, Name: pipeOpStatus, Description: "Show BMP totals and whether every collector is connected", Argument: pipeArgNone},
		{Command: cmdShowBMP, Name: pipeOpSummary, Description: "Show compact BMP totals without rows", Argument: pipeArgNone},
		{Command: cmdShowBMP, Name: pipeOpGet, Description: "Select one branch: sessions, peers, collectors or rib", Argument: pipeArgText},
		{Command: cmdShowBMP, Name: branchSessions, Description: "Show BMP receiver sessions", Expansion: "get " + branchSessions},
		{Command: cmdShowBMP, Name: branchPeers, Description: "Show the peers BMP sessions report", Expansion: "get " + branchPeers},
		{Command: cmdShowBMP, Name: branchCollectors, Description: "Show BMP collector connections", Expansion: "get " + branchCollectors},
		{Command: cmdShowBMP, Name: branchRIB, Description: "Show the routes BMP sessions report", Expansion: "get " + branchRIB},
	}
}
