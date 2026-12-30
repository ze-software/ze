// Design: docs/architecture/cli/output-and-pipes.md -- show bmp as one structured tree with pipe views
// Design: docs/architecture/api/commands.md -- unified show rib route row layout and nested BGP attributes
// Related: cmd_show.go -- engine-side proxy that forwards show bmp to this plugin
// Related: show_rib_provider.go -- bmp protocol provider on show rib sharing the same bgp-rib query
// Related: state.go -- the session, peer and collector rows this tree carries
// Related: bmp.go -- OnExecuteCommand hands show bmp to handleCommand

package bmp

import (
	"context"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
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
	view        bmpShowView
	branch      string
	asnFilters  []string
	peerFilters []string
}

// handleCommand answers the commands this plugin serves. `show bmp` is the only
// one, and any other name is refused. It reads no argument: the model declares
// no leaf for `show bmp`, so the engine judges every word typed after it before
// any process is asked (command.ValidateModelArgs on the plugin route), running
// a view word as its pipe (`show bmp peers` as `show bmp | peers`) and refusing
// any other word with the views as its fix.
func (bp *bmpPlugin) handleCommand(command string, _ []string, pipes []sdk.PipeOperation) (string, any, error) {
	if command != cmdShowBMP {
		var tb textbuf.Buffer
		tb.Str("bmp: unknown command ").Quoted(boundedBMPWord(command))
		return statusError, "", opererr.New(tb.String(), "the bgp-bmp plugin serves show bmp only", cmdShowBMP)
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
		return bp.branchCommand(query)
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
func (bp *bmpPlugin) branchCommand(query bmpShowQuery) (string, any, error) {
	switch query.branch {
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
		// materialized only when selected, never on the bare command. It
		// dispatches bgp-rib's query-routes command directly rather than
		// show rib or request bmp rib provider-query so both spellings share
		// one producer and never dispatch back to bgp-bmp.
		if bp.plugin == nil {
			return statusError, "", errPluginNotInitialized
		}
		args := []string{ribrows.KeyProtocol, protocolBMP}
		if len(query.asnFilters) > 0 {
			matchedKeys, err := matchBMPPeerKeys(bp.state.peerRows(), query.asnFilters, query.peerFilters)
			if err != nil {
				return statusError, "", err
			}
			for _, key := range matchedKeys {
				args = append(args, limitKeyPeer, key)
			}
		} else {
			for _, sel := range query.peerFilters {
				args = append(args, limitKeyPeer, sel)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), ribDispatchTimeout)
		defer cancel()
		status, data, err := bp.plugin.DispatchCommandArgs(ctx, cmdBGPRIBQueryRoutes, args, "")
		if err != nil {
			return statusError, "", err
		}
		return status, data, nil
	}
	panic("BUG: bmp: branch " + query.branch + " passed parseBMPShowPipe")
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
// `| get`), plus optional `| limit asn` / `| limit peer` on the `rib` branch.
// It refuses two views at once and a branch the tree does not hold.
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
		case ribrows.OperationLimit:
			if len(op.Args) == 2 {
				switch strings.ToLower(op.Args[0]) {
				case limitKeyASN:
					query.asnFilters = append(query.asnFilters, op.Args[1])
					continue
				case limitKeyPeer:
					query.peerFilters = append(query.peerFilters, op.Args[1])
					continue
				}
			}
			return bmpShowQuery{}, opererr.New(
				"show bmp | limit requires asn or peer with a value",
				"only show bmp | rib accepts | limit asn <asn> or | limit peer <peer>",
				"show rib bmp | limit asn 65001")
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
		query.view = next.view
		query.branch = next.branch
	}
	if (len(query.asnFilters) > 0 || len(query.peerFilters) > 0) && (query.view != bmpViewBranch || query.branch != branchRIB) {
		return bmpShowQuery{}, opererr.New(
			"show bmp | limit applies only to the rib branch",
			"| limit asn and | limit peer narrow BMP routes on | rib or show rib bmp",
			"show rib bmp | limit asn 65001")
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
			Name:  cmdShowBMP,
			Shape: "tab",
			Columns: []string{
				"remote", "router", "name", "rib-peer", fieldAddress, "sys-name", "peer-as", fieldPort,
				"peer-bgp-id", "up", "connected", "sys-descr", "ipv6", "since", "initiation-strings",
			},
			AddressFields: []string{"remote", "router", fieldAddress},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowBMP, Summary: "Show BMP sessions, monitored peers and collectors"},
				{Command: cmdShowBMP + " | status", Summary: "Show whether every BMP collector is connected"},
				{Command: cmdShowBMP + " | peers", Summary: "Show the peers BMP sessions report"},
				{Command: cmdShowBMP + " | rib", Summary: "Show the routes BMP sessions report (same answer as show rib bmp)"},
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
