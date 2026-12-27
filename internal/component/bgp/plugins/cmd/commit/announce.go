// Design: docs/architecture/api/commands.md -- announcements a named commit holds until it ends
// Overview: commit.go -- the commit actions
// Related: internal/component/bgp/plugins/cmd/update/update_text.go -- the parser and the send this shares

package commit

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/plugins/cmd/update"
	"github.com/ze-software/ze/internal/component/bgp/transaction"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Keys of the rows that name held and released announcements.
const (
	jsonKeyAnnouncements     = "announcements"
	jsonKeyWithdrawalRoutes  = "withdrawal-routes"
	jsonKeyWithdrawalResults = "withdrawal-results"
	jsonKeyRoutes            = "routes"
	jsonKeyUpdate            = "update"
	jsonKeyWarnings          = "warnings"
)

// allPeersSelector names every peer.
const allPeersSelector = "*"

// handleNamedCommitAnnounce holds the routes of one line of update text in a
// named commit. Nothing is sent before the commit ends.
// Syntax: commit announce <name> peer <selector> text <update text>.
//
// Everything `send bgp <selector> update text` refuses before it sends is
// refused here, so the operator reads the fault while the line can still be
// corrected: the caller's authorization, the text, and a selector that names no
// peer configured for the family. handleNamedCommitEnd asks the first and the
// last again, because both can change while the commit is open.
func handleNamedCommitAnnounce(ctx *plugindispatch.CommandContext, name, peer, text string) (*plugin.Response, error) {
	cm, errResp, err := requireCommitManager(ctx)
	if err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)
	tx, err := cm.GetInInstance(inst, name)
	if err != nil {
		var problem, fix textbuf.Buffer
		problem.Str("no commit named ").Quoted(name).Str(" is open")
		fix.Str(instanceCommand("request commit start", inst)).Byte(' ')
		command.WriteInvocationValue(&fix, name)
		return announceRefusal(opererr.Wrap(err, problem.String(),
			"an announcement is held by an open commit, and start is what opens one", fix.String()))
	}
	if _, err := selector.Parse(peer); err != nil {
		return announceRefusal(opererr.Wrap(err, "the peer selector is not valid: "+err.Error(),
			"the commit sends the routes to the peers this selector names", commitGrammarOf(actionAnnounce)))
	}

	parsed, err := update.ParseSendableUpdateText(strings.Fields(text))
	if err != nil {
		return announceRefusal(opererr.Wrap(err, "the update text cannot be sent: "+err.Error(),
			"a commit holds only what send bgp update would send, so the text is judged before it is held",
			`show command help "send bgp update"`))
	}
	if refusal := refuseNonAnnouncement(name, parsed); refusal != nil {
		return announceRefusal(refusal)
	}

	line := transaction.Announcement{Selector: peer, Text: text, Groups: parsed.Groups}
	bgpReactor, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	if refusal := judgeSends(ctx, bgpReactor, []heldSend{announcementSend(&line)}, commitGrammarOf(actionAnnounce)); refusal != nil {
		return announceRefusal(refusal)
	}
	if err := tx.QueueAnnounce(line); err != nil {
		return announceRefusal(queueRefusal(name, err))
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			jsonKeyCommit:  name,
			jsonKeyPeer:    peer,
			jsonKeyQueued:  tx.Count(),
			jsonKeyWithdr:  tx.WithdrawalCount(),
			jsonKeyMessage: "held until the commit ends, nothing sent",
		},
	}, nil
}

func announceRefusal(refusal *opererr.Error) (*plugin.Response, error) {
	return plugin.OperatorErrorResponse(refusal), refusal
}

// refuseNonAnnouncement refuses update text that does more than announce. A
// withdrawal and an End-of-RIB have their own commit actions, and holding one
// here would send it in another order than the action states.
func refuseNonAnnouncement(name string, parsed *bgptypes.UpdateTextResult) *opererr.Error {
	var fix textbuf.Buffer
	if len(parsed.EORFamilies) > 0 {
		fix.Str("request commit eor ")
		command.WriteInvocationValue(&fix, name)
		return opererr.New("commit announce does not hold an End-of-RIB",
			"the marker closes the whole commit, so the action that ends the commit sends it", fix.String())
	}
	for i := range parsed.Groups {
		if len(parsed.Groups[i].Withdraw) > 0 {
			fix.Str("request commit withdraw ")
			command.WriteInvocationValue(&fix, name)
			fix.Str(" route <prefix>")
			return opererr.New("commit announce does not hold a withdrawal (del)",
				"a commit sends its withdrawals before its announcements, so a withdrawal is queued by its own action",
				fix.String())
		}
	}
	return nil
}

// commitListFix names the open commits, and freeCommitWhy says how to free one.
const (
	commitListFix = "request commit list"
	freeCommitWhy = "request commit end <name> sends one of the commits the list names, and request commit rollback <name> discards it"
)

// startRefusal states why one more commit was not opened.
func startRefusal(name string, cause error) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("commit ").Quoted(name).Str(" was not started: ").Err(cause)
	return opererr.Wrap(cause, problem.String(),
		"the number of open commits is bounded, so that commits nobody ends cannot exhaust the daemon's memory; "+freeCommitWhy,
		commitListFix)
}

// queueRefusal states why the commit did not take an operation.
func queueRefusal(name string, cause error) *opererr.Error {
	var problem, fix textbuf.Buffer
	problem.Str("commit ").Quoted(name).Str(" did not hold the route: ").Err(cause)
	switch {
	case errors.Is(cause, transaction.ErrCommitFull):
		return opererr.Wrap(cause, problem.String(),
			"the bound covers every open commit together, so that commits nobody ends cannot exhaust the daemon's memory; "+freeCommitWhy,
			commitListFix)
	case errors.Is(cause, transaction.ErrWithdrawOverlap):
		return opererr.Wrap(cause, problem.String(),
			"a commit sends its withdrawals before its announcements, so a peer both selectors name would keep the route; end this commit, then withdraw the route in a new one"+orSendNothing(name),
			endCommandOf(name))
	case errors.Is(cause, transaction.ErrWithdrawPath):
		return opererr.Wrap(cause, problem.String(),
			"withdraw names a prefix and no path identifier, so the announced path would still be sent; end this commit, then withdraw the path"+withPathCommand(cause)+orSendNothing(name),
			endCommandOf(name))
	case errors.Is(cause, transaction.ErrCommitClosed):
		fix.Str("request commit start ")
		command.WriteInvocationValue(&fix, name)
		return opererr.Wrap(cause, problem.String(),
			"another caller ended or rolled back the commit while this route was being added", fix.String())
	}
	return opererr.Wrap(cause, problem.String(),
		"the text needs an add section naming at least one route", commitGrammarOf(actionAnnounce))
}

// withPathCommand names the command that withdraws the held path cause refused a
// withdrawal for. It is empty when cause names no path.
func withPathCommand(cause error) string {
	var held transaction.WithdrawPathError
	if !errors.As(cause, &held) {
		return ""
	}
	var text textbuf.Buffer
	text.Str("path-information ").Int(int64(held.PathID)).Byte(' ').Str(sectionOf(held.Route.Family())).Str(" del ").Str(held.Route.String())
	return " with " + heldSend{peers: held.Selector, text: text.String()}.line()
}

// endCommandOf is the command that sends what the commit holds.
func endCommandOf(name string) string {
	var end textbuf.Buffer
	end.Str("request commit end ")
	command.WriteInvocationValue(&end, name)
	return end.String()
}

// orSendNothing ends a reason whose fix sends the commit with the way to send
// nothing.
func orSendNothing(name string) string {
	var other textbuf.Buffer
	other.Str(". To send nothing, discard the commit with request commit rollback ")
	command.WriteInvocationValue(&other, name)
	return other.String()
}

// releasedRoutes is what sending the held routes came to.
type releasedRoutes struct {
	withdrawalRows   []map[string]any
	announcementRows []map[string]any
	withdrawn        int
	announced        int
	eorSent          int
	report           bgptypes.PeerReport // What each peer took of the withdrawals and the End-of-RIB.
	failures         []string            // One sentence part per line or marker not carried in full.
	retries          []retryLine         // What to send again, for failures and for what the peers lost.
}

// dispatchGroups sends groups to peers through DispatchNLRIGroups, which is what
// `send bgp <peers> update text` runs: the origin's owner is offered each route,
// and a peer whose session is down has its routes queued for the session's
// establishment.
func dispatchGroups(ctx *plugindispatch.CommandContext, peers string, groups []bgptypes.NLRIGroup) (*plugin.Response, error) {
	sendCtx := *ctx
	sendCtx.Peer = peers
	sendCtx.Selectors = nil
	sendCtx.Meta = nil
	return update.DispatchNLRIGroups(&sendCtx, groups)
}

// releaseWithdrawals sends the held withdrawals, which are in family order, one
// family at a time. A family that fails does not stop the next one, because the
// commit is closed and nothing would send it later.
//
// The report states what became of each family at each peer, and its losses are
// what makes the commit fail. A send that asked no peer leaves no row, so its
// problems stand for the whole selector.
func releaseWithdrawals(ctx *plugindispatch.CommandContext, peers string, withdrawals []nlri.NLRI, sent *sentLines, released *releasedRoutes) {
	for start := 0; start < len(withdrawals); {
		fam := withdrawals[start].Family()
		end := start + 1
		for end < len(withdrawals) && withdrawals[end].Family() == fam {
			end++
		}
		routes := withdrawals[start:end]
		start = end

		before := released.report.Totals()
		resp, err := dispatchGroups(ctx, peers, []bgptypes.NLRIGroup{{Family: fam, Withdraw: routes, Report: &released.report}})
		withdrawn, warnings, problems := withdrawOutcome(resp, err)
		if err == nil && len(problems) > 0 {
			err = errCommitNotCarriedInFull
		}
		released.report.Close(routes, err)
		after := released.report.Totals()
		asked := after.Offered > before.Offered
		if asked {
			withdrawn = after.RoutesWithdrawn - before.RoutesWithdrawn
			if after.RoutesLost == before.RoutesLost {
				// Every route was sent, waits, or is not owed.
				warnings = append(warnings, problems...)
				problems = nil
			}
		}
		row := map[string]any{
			jsonKeyPeer:      peers,
			jsonKeyFamilies:  []string{fam.String()},
			jsonKeyRoutes:    withdrawalRows(routes),
			jsonKeyRoutesWdr: withdrawn,
		}
		if len(warnings) > 0 {
			row[jsonKeyWarnings] = warnings
		}
		if len(problems) > 0 {
			row[jsonKeyReasons] = problems
			var part textbuf.Buffer
			part.Str("withdraw from ").Str(peers).Str(" (").Str(textbuf.Join(problems, "; ")).Byte(')')
			released.failures = append(released.failures, part.String())
			if !asked {
				released.retries = append(released.retries, withdrawalRetries(peers, routes, sent)...)
			}
		}
		released.withdrawn += withdrawn
		released.withdrawalRows = append(released.withdrawalRows, row)
	}
	released.addWithdrawalRetries(sent)
}

// withdrawOutcome reads what DispatchNLRIGroups answered for a withdrawal. Its
// warnings are no shortfall: each names peers that hold no such route from Ze,
// or keep one the RIB selected. Its warning answer means nothing was withdrawn.
func withdrawOutcome(resp *plugin.Response, err error) (withdrawn int, warnings, problems []string) {
	if resp != nil {
		switch data := resp.Data.(type) {
		case *plugin.RouteResult:
			if data != nil {
				withdrawn = int(data.Withdrawn)
				warnings = data.Warnings
			}
		case plugin.Map:
			if message, ok := data[jsonKeyMessage].(string); ok {
				problems = append(problems, message)
			}
		}
	}
	if err != nil {
		problems = append(problems, err.Error())
	}
	return withdrawn, warnings, problems
}

// releaseAnnouncements sends the held lines in the order they were queued. A
// line that fails does not stop the ones after it, because the commit is closed
// and nothing would send them later.
func releaseAnnouncements(ctx *plugindispatch.CommandContext, sent *sentLines, released *releasedRoutes) {
	for i := range sent.lines {
		line := &sent.lines[i]
		resp, err := dispatchGroups(ctx, line.Selector, line.Groups)
		announced, problems := announceOutcome(resp, err)
		row := announcementRow(line)
		row[jsonKeyRoutesAnn] = announced
		if len(problems) > 0 {
			row[jsonKeyReasons] = problems
			var part textbuf.Buffer
			part.Str("announce to ").Str(line.Selector).Str(" (").Str(textbuf.Join(problems, "; ")).Byte(')')
			released.failures = append(released.failures, part.String())
			released.retries = append(released.retries, announcementRetry(sent, i))
		}
		released.announced += announced
		released.announcementRows = append(released.announcementRows, row)
	}
}

// announceOutcome reads what DispatchNLRIGroups answered: the routes announced,
// and why any of them was not. Its warning answer means nothing was sent.
func announceOutcome(resp *plugin.Response, err error) (announced int, problems []string) {
	if resp != nil {
		switch data := resp.Data.(type) {
		case *plugin.RouteResult:
			if data != nil {
				announced = int(data.Announced)
				problems = append(problems, data.Warnings...)
			}
		case plugin.Map:
			if message, ok := data[jsonKeyMessage].(string); ok {
				problems = append(problems, message)
			}
		}
	}
	if err != nil {
		return announced, append(problems, err.Error())
	}
	if announced == 0 && len(problems) == 0 {
		problems = append(problems, "no route was announced")
	}
	return announced, problems
}

// releaseEOR sends one End-of-RIB for each family to each selector the commit
// touched, after every route. A selector is skipped where every peer already
// gets the marker of the family. A peer that two other selectors name gets one
// marker for each: a selector lists addresses only, so names and patterns
// cannot be joined into one.
// RFC 4724 Section 2: the marker follows the routes it closes.
func releaseEOR(ctx *plugindispatch.CommandContext, bgpReactor bgptypes.BGPReactor, lines []transaction.Announcement, withdrawPeers string, withdrawals []nlri.NLRI, released *releasedRoutes) {
	selectors := make(map[family.Family][]string)
	add := func(fam family.Family, peers string) {
		if slices.Contains(selectors[fam], allPeersSelector) {
			return
		}
		if slices.Contains(selectors[fam], peers) {
			return
		}
		if peers == allPeersSelector {
			selectors[fam] = nil
		}
		selectors[fam] = append(selectors[fam], peers)
	}
	for _, n := range withdrawals {
		add(n.Family(), withdrawPeers)
	}
	for i := range lines {
		for j := range lines[i].Groups {
			add(lines[i].Groups[j].Family, lines[i].Selector)
		}
	}

	families := make([]family.Family, 0, len(selectors))
	for fam := range selectors {
		families = append(families, fam)
	}
	slices.SortFunc(families, func(a, b family.Family) int { return strings.Compare(a.String(), b.String()) })
	for _, fam := range families {
		for _, peers := range selectors[fam] {
			before := released.report.Totals()
			err := announceEOR(ctx, bgpReactor, peers, fam, released)
			released.eorSent += released.report.Totals().EORSent - before.EORSent
			if err == nil {
				continue
			}
			var part textbuf.Buffer
			part.Str("end-of-rib ").Str(fam.String()).Str(" to ").Str(peers).Str(" (").Err(err).Byte(')')
			released.failures = append(released.failures, part.String())
			released.retries = append(released.retries, eorRetry(peers, fam))
		}
	}
	released.addEORRetries()
}

// announceEOR sends one End-of-RIB to peers. The report states what became of
// it at each peer, and an error is one that asked no peer. A reactor that cannot
// fill the report is counted as one marker for the selector.
func announceEOR(ctx *plugindispatch.CommandContext, bgpReactor bgptypes.BGPReactor, peers string, fam family.Family, released *releasedRoutes) error {
	sel := selector.ParseDefault(peers)
	if inst := effectiveInstance(ctx); inst != "" {
		if reporter, ok := bgpReactor.(interface {
			AnnounceEORReportInInstance(string, *selector.Selector, uint16, uint8, plugin.Sender, *bgptypes.PeerReport) error
		}); ok {
			return reporter.AnnounceEORReportInInstance(inst, sel, uint16(fam.AFI), uint8(fam.SAFI), ctx.Sender, &released.report)
		}
		if ir, ok := bgpReactor.(interface {
			AnnounceEORInInstance(string, *selector.Selector, uint16, uint8, plugin.Sender) error
		}); ok {
			if err := ir.AnnounceEORInInstance(inst, sel, uint16(fam.AFI), uint8(fam.SAFI), ctx.Sender); err != nil {
				return err
			}
			released.eorSent++
			return nil
		}
	}
	if reporter, ok := bgpReactor.(bgptypes.EORReportReactor); ok {
		return reporter.AnnounceEORReport(sel, uint16(fam.AFI), uint8(fam.SAFI), ctx.Sender, &released.report)
	}
	if err := bgpReactor.AnnounceEOR(sel, uint16(fam.AFI), uint8(fam.SAFI), ctx.Sender); err != nil {
		return err
	}
	released.eorSent++
	return nil
}

// announcementRow is the row that names one held line: its peers, the text the
// operator typed, and the routes still held from it.
func announcementRow(line *transaction.Announcement) map[string]any {
	families := make([]string, 0, len(line.Groups))
	routes := make([]string, 0, len(line.Groups))
	for i := range line.Groups {
		group := &line.Groups[i]
		if name := group.Family.String(); !slices.Contains(families, name) {
			families = append(families, name)
		}
		for _, n := range group.Announce {
			routes = append(routes, n.String())
		}
	}
	return map[string]any{
		jsonKeyPeer:     line.Selector,
		jsonKeyFamilies: families,
		jsonKeyRoutes:   routes,
		jsonKeyUpdate:   line.Text,
	}
}

// announcementRows answers one row per held line, in send order.
func announcementRows(lines []transaction.Announcement) []map[string]any {
	rows := make([]map[string]any, 0, len(lines))
	for i := range lines {
		rows = append(rows, announcementRow(&lines[i]))
	}
	return rows
}

// heldFamilies names every family the commit touched, sorted.
func heldFamilies(lines []transaction.Announcement, withdrawals []nlri.NLRI) []string {
	var families []string
	for _, n := range withdrawals {
		families = append(families, n.Family().String())
	}
	for i := range lines {
		for j := range lines[i].Groups {
			families = append(families, lines[i].Groups[j].Family.String())
		}
	}
	slices.Sort(families)
	return slices.Compact(families)
}

// withdrawalRows names every route whose withdrawal is held.
func withdrawalRows(withdrawals []nlri.NLRI) []string {
	rows := make([]string, 0, len(withdrawals))
	for _, n := range withdrawals {
		rows = append(rows, n.String())
	}
	return rows
}

// endRefusal states why a commit judged for its end was not ended.
func endRefusal(name string, cause error) *opererr.Error {
	var problem, fix textbuf.Buffer
	problem.Str("commit ").Quoted(name)
	if errors.Is(cause, transaction.ErrCommitChanged) {
		problem.Str(" changed while it was being ended, and nothing was sent")
		fix.Str("request commit show ")
		command.WriteInvocationValue(&fix, name)
		return opererr.Wrap(cause, problem.String(),
			"another caller queued a route after this one was checked, so the commit stays open for review", fix.String())
	}
	problem.Str(" is no longer open")
	return opererr.Wrap(cause, problem.String(),
		"another caller ended or rolled it back first", "request commit list")
}
