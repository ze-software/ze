// Design: docs/architecture/api/commands.md -- the send bgp commands a named commit stands for
// Related: send.go -- the code under test

package commit

import (
	"context"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/route"
	"github.com/ze-software/ze/internal/component/bgp/transaction"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// failingReactor passes every judgment and fails every send.
type failingReactor struct {
	*mockReactor
	err error
}

func (r *failingReactor) AnnounceNLRIBatch(context.Context, *selector.Selector, bgptypes.NLRIBatch, plugin.Sender) error {
	return r.err
}

func (r *failingReactor) WithdrawNLRIBatch(context.Context, *selector.Selector, bgptypes.NLRIBatch, plugin.Sender) error {
	return r.err
}

func (r *failingReactor) AnnounceEOR(*selector.Selector, uint16, uint8, plugin.Sender) error {
	return r.err
}

// wordAuthorizer refuses a command of more than 255 words, as TACACS+ does.
type wordAuthorizer struct{ asked int }

func (a *wordAuthorizer) Authorize(_, _, command string, _ bool) bool {
	a.asked++
	return len(strings.Fields(command)) <= 255
}

// VALIDATES: a commit of 300 withdrawals ends under an authorizer that refuses
// more than 255 words, is asked about 5 lines and not 300, and sends each route.
// PREVENTS: a commit that takes every withdrawal and can never end.
func TestCommitEndAsksAboutBoundedLines(t *testing.T) {
	reactor := newRecordingReactor()
	ctx := newTestContext(reactor)
	authorizer := &wordAuthorizer{}
	ctx.Dispatcher().SetAuthorizer(authorizer)
	ctx.Username = "operator"
	commitDone(t, ctx, "start", "held")
	for i := range 300 {
		commitDone(t, ctx, "withdraw", "held", "route", "10."+strconv.Itoa(i>>8)+"."+strconv.Itoa(i&0xff)+".0/24")
	}
	authorizer.asked = 0
	commitDone(t, ctx, "end", "held")
	assert.Equal(t, 5, authorizer.asked)
	assert.Len(t, reactor.sent, 300)
}

// VALIDATES: a caller who may not send the held routes may not discard them, and
// a peer that is gone does not keep the commit from being rolled back.
// PREVENTS: a caller allowed `request commit` alone discarding the commit of
// another, and a commit nobody can close.
func TestCommitRollbackNeedsTheSendAuthorizationAlone(t *testing.T) {
	reactor := newRecordingReactor()
	ctx := newTestContext(reactor)
	authorizer := &commandAuthorizer{}
	ctx.Dispatcher().SetAuthorizer(authorizer)
	ctx.Username = "operator"
	commitDone(t, ctx, "start", "held")
	commitDone(t, ctx, "withdraw", "held", "route", "10.0.0.0/24")
	commitDone(t, ctx, announceWords("held", "10.0.0.9", "10.1.0.0/24")...)

	for _, denied := range []string{"send bgp *", "send bgp 10.0.0.9"} {
		authorizer.denied = denied
		require.ErrorIs(t, commitRefused(t, ctx, "rollback", "held"), plugindispatch.ErrUnauthorized, denied)
	}
	assert.Equal(t, 1, commitDone(t, ctx, "show", "held")["withdrawals"])

	authorizer.denied = ""
	reactor.gone = "10.0.0.9"
	assert.Equal(t, 2, commitDone(t, ctx, "rollback", "held")[jsonKeyRoutesDiscarded])
	assert.Empty(t, reactor.sent)
}

// VALIDATES: a withdrawal the reactor held back is a warning on its row and no
// failure, and the commit answers done.
// PREVENTS: a commit reported as failed when nothing is left to send.
func TestCommitEndWarnsAboutAWithheldWithdrawal(t *testing.T) {
	ctx := newTestContext(&failingReactor{mockReactor: &mockReactor{}, err: route.ErrWithdrawWithheld})
	commitDone(t, ctx, "start", "held")
	commitDone(t, ctx, "withdraw", "held", "route", "10.0.0.0/24")
	rows, ok := commitDone(t, ctx, "end", "held")[jsonKeyWithdrawalResults].([]map[string]any)
	require.True(t, ok)
	require.Len(t, rows, 1)
	assert.Len(t, rows[0][jsonKeyWarnings], 1)
	assert.NotContains(t, rows[0], jsonKeyReasons)
}

// VALIDATES: a prefix with host bits is refused, the fix names the masked prefix
// and quotes a name that holds a space, and nothing is held.
// PREVENTS: a withdrawal that misses the announcement of the same route, and a
// fix that runs another command than the one it shows.
func TestCommitWithdrawRefusesHostBits(t *testing.T) {
	ctx := newTestContext(newRecordingReactor())
	commitDone(t, ctx, "start", "two words")
	refusal := commitRefused(t, ctx, "withdraw", "two words", "route", "10.0.0.1/24")
	var fix textbuf.Buffer
	fix.Str("request commit withdraw ")
	command.WriteInvocationValue(&fix, "two words")
	fix.Str(" route 10.0.0.0/24")
	assert.Equal(t, fix.String(), refusal.Fix())
	assert.NotContains(t, refusal.Fix(), "withdraw two words", "the name is quoted")
	assert.Equal(t, 0, commitDone(t, ctx, "show", "two words")["withdrawals"])
	assert.NotContains(t, commitRefused(t, ctx, "withdraw", "two words").Fix(), "withdraw two words")
	assert.NotContains(t, commitRefused(t, ctx, "announce", "two words", "peer", "*").Fix(), "announce two words")
}

// VALIDATES: the refusal of a plain withdrawal beside a held path names the
// command that withdraws that path, for each address family.
// PREVENTS: a printed command with placeholders, or one that names no IPv6 route.
func TestCommitWithdrawNamesTheHeldPath(t *testing.T) {
	for prefix, tail := range map[string]string{
		"10.0.0.0/24":   "path-information 7 nlri del 10.0.0.0/24",
		"2001:db8::/32": "path-information 7 mp ipv6/unicast del 2001:db8::/32",
	} {
		tx := transaction.NewTransaction("held", "*")
		parsed := netip.MustParsePrefix(prefix)
		fam := family.IPv4Unicast
		if parsed.Addr().Is6() {
			fam = family.IPv6Unicast
		}
		require.NoError(t, tx.QueueAnnounce(transaction.Announcement{Selector: "10.0.0.9", Text: "text",
			Groups: []bgptypes.NLRIGroup{{Family: fam, Announce: []nlri.NLRI{nlri.NewINET(fam, parsed, 7, true)}}}}))
		err := tx.QueueWithdraw(nlri.NewINET(fam, parsed, 0, false))
		require.ErrorIs(t, err, transaction.ErrWithdrawPath)
		assert.Contains(t, queueRefusal("held", err).Why(), "with send bgp 10.0.0.9 update text "+tail+". To send nothing")
	}
}

// VALIDATES: ending a commit that holds withdrawals alone is refused when its
// peers are gone, nothing is sent, the refusal names a command, and the commit
// keeps every withdrawal and ends once a peer is back.
// PREVENTS: withdrawals lost because the sender judged them after the commit
// was closed.
func TestCommitEndKeepsWithdrawalsWhenNoPeerIsLeft(t *testing.T) {
	for _, action := range []string{actionEnd, actionEOR} {
		t.Run(action, func(t *testing.T) {
			reactor := newRecordingReactor()
			ctx := newTestContext(reactor)
			commitDone(t, ctx, "start", "held")
			commitDone(t, ctx, "withdraw", "held", "route", "10.0.0.0/24")
			commitDone(t, ctx, "withdraw", "held", "route", "2001:db8::/32")

			reactor.gone = "*"
			refusal := commitRefused(t, ctx, action, "held")
			require.ErrorIs(t, refusal, route.ErrNoPeersMatch)
			assert.Equal(t, "request commit rollback held", refusal.Fix())
			assert.Empty(t, reactor.sent)
			assert.Equal(t, 2, commitDone(t, ctx, "show", "held")["withdrawals"])

			reactor.gone = ""
			commitDone(t, ctx, "end", "held")
			assert.Len(t, reactor.sent, 2)
		})
	}
}

// VALIDATES: a caller who may not send may not end a commit of withdrawals, the
// authorizer is asked about the line that withdraws each family, and the commit
// stays open.
// PREVENTS: a caller allowed `request commit` alone withdrawing routes.
func TestCommitEndOfWithdrawalsNeedsTheSendAuthorization(t *testing.T) {
	reactor := newRecordingReactor()
	ctx := newTestContext(reactor)
	authorizer := &commandAuthorizer{}
	ctx.Dispatcher().SetAuthorizer(authorizer)
	ctx.Username = "operator"
	commitDone(t, ctx, "start", "held")
	commitDone(t, ctx, "withdraw", "held", "route", "10.0.0.0/24")
	commitDone(t, ctx, "withdraw", "held", "route", "10.0.1.0/24")
	commitDone(t, ctx, "withdraw", "held", "route", "2001:db8::/32")

	authorizer.denied = "send bgp * update text mp ipv6/unicast del"
	require.ErrorIs(t, commitRefused(t, ctx, "end", "held"), plugindispatch.ErrUnauthorized)
	assert.Contains(t, authorizer.asked, "send bgp * update text nlri del 10.0.0.0/24 10.0.1.0/24")
	assert.Contains(t, authorizer.asked, "send bgp * update text mp ipv6/unicast del 2001:db8::/32")
	assert.Empty(t, reactor.sent)
	assert.Equal(t, 3, commitDone(t, ctx, "show", "held")["withdrawals"])
}

// endFailed ends commit held, whose sends fail, and answers the lines of the error.
func endFailed(t *testing.T, ctx *plugindispatch.CommandContext) []string {
	t.Helper()
	_, err := handleCommit(ctx, commitArgs(t, "end", "held"))
	require.ErrorIs(t, err, errCommitNotCarriedInFull)
	return strings.Split(err.Error(), "\n")
}

// VALIDATES: each line that failed is named with the command that sends it
// again. A line that lost a route to a later one is named with its other
// routes and no command, and the advice ends with the command that shows what
// was sent.
// PREVENTS: an error that leaves the operator with a closed commit and nothing
// to run, and a command that puts back what a later line changed.
func TestCommitFailureNamesTheCommandOfEachLine(t *testing.T) {
	ctx := newTestContext(&failingReactor{mockReactor: &mockReactor{}, err: errors.New("send refused")})
	commitDone(t, ctx, "start", "held")
	commitDone(t, ctx, "withdraw", "held", "route", "10.3.0.0/24")
	commitDone(t, ctx, "announce", "held", "peer", "10.0.0.9", "text", "nhop", "192.0.2.1", "nlri", "add", "10.1.0.0/24", "10.2.0.0/24")
	commitDone(t, ctx, announceWords("held", "10.0.0.9", "10.2.0.0/24")...)

	lines := endFailed(t, ctx)
	require.Len(t, lines, 6, "%q", lines)
	assert.Contains(t, lines[0], "announce to 10.0.0.9 (")
	assert.Contains(t, lines[0], "withdraw from * (send refused)")
	assert.Equal(t, "fix: send bgp * update text nlri del 10.3.0.0/24", lines[1])
	assert.Contains(t, lines[2], "no command is printed for these routes to 10.0.0.9")
	assert.Contains(t, lines[2], "10.1.0.0/24")
	assert.Equal(t, "fix: send bgp 10.0.0.9 update text nhop 192.0.2.1 nlri add 10.2.0.0/24", lines[3])
	assert.Contains(t, lines[4], "for the routes with no command")
	assert.Equal(t, "fix: show rib bgp | advertised", lines[5])
}

// VALIDATES: a route that a later line announces through another selector gets
// no command, neither for its failed announcement nor for its failed
// withdrawal, while the last line that names it and the routes no line names do.
// PREVENTS: a pasted command that undoes a later line at a peer both selectors
// name.
func TestCommitFailureOffersNoCommandThatUndoesALaterLine(t *testing.T) {
	ctx := newTestContext(&failingReactor{mockReactor: &mockReactor{}, err: errors.New("send refused")})
	commitDone(t, ctx, "start", "held")
	commitDone(t, ctx, "withdraw", "held", "route", "10.1.0.0/24")
	commitDone(t, ctx, "withdraw", "held", "route", "10.4.0.0/24")
	commitDone(t, ctx, announceWords("held", "10.0.0.8", "10.1.0.0/24")...)
	commitDone(t, ctx, announceWords("held", "10.0.0.9", "10.1.0.0/24")...)

	lines := endFailed(t, ctx)
	require.Len(t, lines, 7, "%q", lines)
	assert.Equal(t, "fix: send bgp * update text nlri del 10.4.0.0/24", lines[1])
	assert.Contains(t, lines[2], "no command is printed for these routes to *,")
	assert.Contains(t, lines[2], "10.1.0.0/24")
	assert.Contains(t, lines[3], "no command is printed for these routes to 10.0.0.8,")
	assert.Contains(t, lines[3], "10.1.0.0/24")
	assert.Equal(t, "fix: send bgp 10.0.0.9 update text nhop 192.0.2.1 nlri add 10.1.0.0/24", lines[4])
	assert.Contains(t, lines[5], "for the routes with no command")
	assert.Equal(t, "fix: show rib bgp | advertised", lines[6])
}

// VALIDATES: no printed line passes retryLineOctetsMax. Withdrawals past it are
// split into commands that together name every route once, and an announcement
// past it is named by its routes and no command.
// PREVENTS: a line no terminal or log takes whole, and a command cut short.
func TestCommitFailureBoundsTheLengthOfEachLine(t *testing.T) {
	var routes []nlri.NLRI
	var names []string
	for i := range retryRoutesMax {
		addr := netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0x11, 0x11, 0x22, 0x22, 0x33, 0x33, 0x44, 0x44, 0x55, 0x55, 0x66, byte(i + 1)})
		n := nlri.NewINET(family.IPv6Unicast, netip.PrefixFrom(addr, 128), 0, false)
		routes = append(routes, n)
		names = append(names, n.String())
	}

	const withdraw = "send bgp 10.0.0.9 update text mp ipv6/unicast del "
	var named []string
	retries := withdrawalRetries("10.0.0.9", routes, &sentLines{})
	require.Greater(t, len(retries), 1)
	for _, retry := range retries {
		assert.LessOrEqual(t, len(retry.line), retryLineOctetsMax)
		require.True(t, strings.HasPrefix(retry.line, withdraw), "%q", retry.line)
		named = append(named, strings.Fields(strings.TrimPrefix(retry.line, withdraw))...)
	}
	assert.Equal(t, names, named)

	peers := strings.Repeat("a", 2*retryLineOctetsMax)
	sent := sentLines{lines: []transaction.Announcement{{
		Selector: peers,
		Text:     "nhop 2001:db8::1 mp ipv6/unicast add " + strings.Join(names, " "),
		Groups:   []bgptypes.NLRIGroup{{Family: family.IPv6Unicast, Announce: routes}},
	}}}
	retry := announcementRetry(&sent, 0)
	assert.Empty(t, retry.line)
	assert.LessOrEqual(t, len(retry.note), retryLineOctetsMax)
	assert.Contains(t, retry.note, names[0])
	assert.True(t, strings.HasSuffix(retry.note, " more"), "%q", retry.note)
	assert.True(t, strings.HasSuffix(retryAdvice([]retryLine{retry}), "\nfix: show rib bgp | advertised"))
}

// VALIDATES: a withdrawal the caller may not send, or that no configured peer
// carries, is refused when it is typed and is not held. What the commit already
// held still ends.
// PREVENTS: the fault being met at end, where it keeps the whole commit from
// being sent.
func TestCommitWithdrawIsJudgedWhenTyped(t *testing.T) {
	reactor := newRecordingReactor()
	ctx := newTestContext(reactor)
	authorizer := &commandAuthorizer{}
	ctx.Dispatcher().SetAuthorizer(authorizer)
	ctx.Username = "operator"
	commitDone(t, ctx, "start", "held")
	commitDone(t, ctx, "withdraw", "held", "route", "10.0.0.0/24")

	authorizer.denied = "send bgp * update text mp ipv6/unicast del"
	refusal := commitRefused(t, ctx, "withdraw", "held", "route", "2001:db8::/32")
	require.ErrorIs(t, refusal, plugindispatch.ErrUnauthorized)
	assert.Contains(t, authorizer.asked, "send bgp * update text mp ipv6/unicast del 2001:db8::/32")
	authorizer.denied = ""

	reactor.gone = "*"
	refusal = commitRefused(t, ctx, "withdraw", "held", "route", "10.0.1.0/24")
	require.ErrorIs(t, refusal, route.ErrNoPeersMatch)
	assert.Equal(t, "request commit withdraw held route <prefix>", refusal.Fix())
	reactor.gone = ""

	assert.Equal(t, 1, commitDone(t, ctx, "show", "held")["withdrawals"])
	commitDone(t, ctx, "end", "held")
	require.Len(t, reactor.sent, 1)
	assert.Contains(t, reactor.sent[0], "10.0.0.0/24")
}

// racingLine is one line a goroutine queues while another ends the commit.
type racingLine struct {
	args command.ValidatedArgs
	sent string // What the reactor records when the line is sent.
	err  error
}

// VALIDATES: while other callers announce and withdraw, end sends every line
// that was answered as held and none that was refused. Beside a rollback,
// exactly one of the two takes the commit, and nothing is sent when it is the
// rollback.
// PREVENTS: a route answered as held and never sent, and a route sent after a
// rollback was answered.
func TestCommitEndRacesTheOtherActions(t *testing.T) {
	const rounds, perAction = 20, 8
	for round := range rounds {
		reactor := newRecordingReactor()
		ctx := newTestContext(reactor)
		commitDone(t, ctx, "start", "held")
		var lines []*racingLine
		for i := range perAction {
			announced := "10.1." + strconv.Itoa(i) + ".0/24"
			withdrawn := "10.2." + strconv.Itoa(i) + ".0/24"
			lines = append(lines,
				&racingLine{args: commitArgs(t, announceWords("held", "*", announced)...), sent: "announce * " + announced},
				&racingLine{args: commitArgs(t, "withdraw", "held", "route", withdrawn), sent: "withdraw * " + withdrawn})
		}
		endArgs := commitArgs(t, "end", "held")
		rollbackArgs := commitArgs(t, "rollback", "held")

		start := make(chan struct{})
		var callers sync.WaitGroup
		for _, line := range lines {
			callers.Go(func() {
				<-start
				_, line.err = handleCommit(&plugindispatch.CommandContext{Server: ctx.Server}, line.args)
			})
		}
		var endErr error
		callers.Go(func() {
			<-start
			for {
				_, endErr = handleCommit(&plugindispatch.CommandContext{Server: ctx.Server}, endArgs)
				// Each line changes the commit once, so this ends.
				if !errors.Is(endErr, transaction.ErrCommitChanged) {
					return
				}
			}
		})
		rollbackErr := transaction.ErrCommitNotFound
		if round%2 == 1 { // An even round has end alone, which then always wins.
			callers.Go(func() {
				<-start
				_, rollbackErr = handleCommit(&plugindispatch.CommandContext{Server: ctx.Server}, rollbackArgs)
			})
		}
		close(start)
		callers.Wait()

		var held []string
		for _, line := range lines {
			if line.err == nil {
				held = append(held, line.sent)
				continue
			}
			closed := errors.Is(line.err, transaction.ErrCommitClosed) || errors.Is(line.err, transaction.ErrCommitNotFound)
			require.True(t, closed, "round %d: %s refused with %v", round, line.sent, line.err)
		}
		if endErr == nil {
			require.ErrorIs(t, rollbackErr, transaction.ErrCommitNotFound, "round %d", round)
			require.ElementsMatch(t, held, reactor.sent, "round %d", round)
			continue
		}
		require.ErrorIs(t, endErr, transaction.ErrCommitNotFound, "round %d", round)
		require.NoError(t, rollbackErr, "round %d", round)
		require.Empty(t, reactor.sent, "round %d", round)
	}
}

// VALIDATES: at most retryLinesMax commands are named and the rest is counted,
// and one withdrawal command names at most retryRoutesMax routes.
// PREVENTS: an error as long as the commit.
func TestCommitFailureNamesABoundedNumberOfCommands(t *testing.T) {
	ctx := newTestContext(&failingReactor{mockReactor: &mockReactor{}, err: errors.New("send refused")})
	commitDone(t, ctx, "start", "held")
	for i := range retryLinesMax + 2 {
		commitDone(t, ctx, announceWords("held", "10.0.0.9", "10.1."+strconv.Itoa(i)+".0/24")...)
	}
	lines := endFailed(t, ctx)
	require.Len(t, lines, retryLinesMax+2, "%q", lines)
	assert.True(t, strings.HasPrefix(lines[len(lines)-1], "2 more lines"), "%q", lines[len(lines)-1])

	var withdrawals []nlri.NLRI
	for i := range retryRoutesMax + 3 {
		prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i), 0}), 24)
		withdrawals = append(withdrawals, nlri.NewINET(family.IPv4Unicast, prefix, 0, false))
	}
	retries := withdrawalRetries("*", withdrawals, &sentLines{})
	require.Len(t, retries, 1)
	assert.Equal(t, retryRoutesMax, strings.Count(retries[0].line, "/24"))
	assert.True(t, strings.HasPrefix(retries[0].note, "3 more routes"), "%q", retries[0].note)
}

// VALIDATES: each refusal of the bounds names the list of open commits and how
// to free one, and a withdrawal the commit cannot order names its end.
// PREVENTS: a refusal with no way out.
func TestCommitBoundRefusalsNameTheWayOut(t *testing.T) {
	ctx := newTestContext(newRecordingReactor())
	manager, ok := ctx.CommitManager().(*transaction.CommitManager)
	require.True(t, ok)
	for i := 0; ; i++ {
		if err := manager.Start("filler-"+strconv.Itoa(i), "*"); err != nil {
			require.ErrorIs(t, err, transaction.ErrTooManyCommits)
			break
		}
	}
	refusal := commitRefused(t, ctx, "start", "late")
	assert.Equal(t, "request commit list", refusal.Fix())
	assert.Contains(t, refusal.Why(), "request commit rollback <name>")

	full := queueRefusal("held", transaction.ErrCommitFull)
	assert.Equal(t, "request commit list", full.Fix())
	assert.Contains(t, full.Why(), "request commit rollback <name>")
	for _, cause := range []error{transaction.ErrWithdrawOverlap, transaction.ErrWithdrawPath} {
		refusal := queueRefusal("held", cause)
		assert.Equal(t, "request commit end held", refusal.Fix())
		assert.Contains(t, refusal.Why(), "To send nothing, discard the commit with request commit rollback held")
	}
}
