// Design: docs/architecture/api/commands.md -- what an operator is told to send again after a named commit
// Overview: commit.go -- the commit actions
// Related: send.go -- the send bgp commands a commit stands for

package commit

import (
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/transaction"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// retryLinesMax bounds the entries a commit not carried in full prints.
	// The rest is counted.
	retryLinesMax = 8

	// retryRoutesMax bounds the routes one entry names. The rest is counted.
	retryRoutesMax = 64

	// retryLineOctetsMax bounds one printed line. A command past it is not
	// printed, because a command cut short would send something else.
	retryLineOctetsMax = 1024

	// retryPeersOctetsMax bounds the selector inside a sentence.
	retryPeersOctetsMax = 128

	// retryTailOctets is the room a list of routes leaves for its count.
	retryTailOctets = 32
)

// beforeLines is the position of the withdrawals: end sends them before the
// first announcement line.
const beforeLines = -1

// sentLines are the announcement lines of a commit in the order end sends them.
// NOT safe for concurrent use.
type sentLines struct {
	lines []transaction.Announcement
	last  map[string]int // Route key -> the last line that names it. Built when first asked.
}

// namedAfter reports whether a line sent after position names the route of n,
// under any path identifier and for any selector. Two selectors can name one
// peer, and only the peer table of the moment says whether they do.
func (s *sentLines) namedAfter(n nlri.NLRI, position int) bool {
	if s.last == nil {
		s.last = make(map[string]int)
		for i := range s.lines {
			for j := range s.lines[i].Groups {
				for _, held := range s.lines[i].Groups[j].Announce {
					s.last[transaction.RouteKey(held)] = i
				}
			}
		}
	}
	last, named := s.last[transaction.RouteKey(n)]
	return named && last > position
}

// retryLine is one entry about work a commit did not carry in full. The commit
// is closed by then, so no commit action can send it again.
type retryLine struct {
	line string // The command that sends it again, or "" when none may be printed.
	note string // What to know, or "".
}

// announcementRetry answers the command that sends line index again. It answers
// the routes and no command when a later line of the commit took or names one
// of the routes the text announces, because the command would undo that line.
func announcementRetry(sent *sentLines, index int) retryLine {
	line := &sent.lines[index]
	var routes []nlri.NLRI
	undoes := line.Taken > 0
	for i := range line.Groups {
		for _, n := range line.Groups[i].Announce {
			routes = append(routes, n)
			if sent.namedAfter(n, index) {
				undoes = true
			}
		}
	}
	if undoes {
		return undoingRetry(line.Selector, routes)
	}
	return commandRetry(announcementSend(line), routes)
}

// withdrawalRetries answers the commands that withdraw routes from peers again.
// The routes a line of the commit announces are named without a command: the
// line was sent after the withdrawal, and the command would undo it.
func withdrawalRetries(peers string, withdrawals []nlri.NLRI, sent *sentLines) []retryLine {
	var again, announced []nlri.NLRI
	for _, n := range withdrawals {
		if sent.namedAfter(n, beforeLines) {
			announced = append(announced, n)
			continue
		}
		again = append(again, n)
	}

	rest := len(again) - retryRoutesMax
	if rest > 0 {
		again = again[:retryRoutesMax]
	}
	var retries []retryLine
	for start := 0; start < len(again); {
		end := start + 1
		for end < len(again) && again[end].Family() == again[start].Family() {
			end++
		}
		retries = appendWithdrawalRetries(retries, peers, again[start:end])
		start = end
	}
	if rest > 0 {
		// On the first entry, so the cap on the entries never hides the count.
		var note textbuf.Buffer
		note.Int(int64(rest)).Str(" more routes were not withdrawn and are not named here")
		if retries[0].note != "" {
			note.Str("; ").Str(retries[0].note)
		}
		retries[0].note = note.String()
	}
	if len(announced) > 0 {
		retries = append(retries, undoingRetry(peers, announced))
	}
	return retries
}

// appendWithdrawalRetries appends the commands that withdraw routes, which are
// of one family. A command past retryLineOctetsMax is split in two halves, so
// the recursion is no deeper than the halvings of retryRoutesMax.
func appendWithdrawalRetries(retries []retryLine, peers string, routes []nlri.NLRI) []retryLine {
	send := withdrawalSends(peers, routes)[0]
	if len(routes) > 1 && len(send.line()) > retryLineOctetsMax {
		half := len(routes) / 2
		retries = appendWithdrawalRetries(retries, peers, routes[:half])
		return appendWithdrawalRetries(retries, peers, routes[half:])
	}
	return append(retries, commandRetry(send, routes))
}

// eorRetry answers the command that sends the End-of-RIB of fam to peers. The
// reactor queues no marker for a session that is down, so the send is refused
// when none of the peers has an established session for the family.
func eorRetry(peers string, fam family.Family) retryLine {
	line := heldSend{peers: peers, text: sectionOf(fam) + " eor"}.line()
	var note textbuf.Buffer
	if len(line) > retryLineOctetsMax {
		note.Str("the command that sends the end-of-rib of ").Str(fam.String()).Str(" to ").Str(clipped(peers)).
			Str(" is ").Int(int64(len(line))).Str(" characters long and is not printed")
		return retryLine{note: note.String()}
	}
	note.Str("an end-of-rib does not wait for a session, so send the one of ").Str(fam.String()).Str(" to ").Str(clipped(peers)).
		Str(" again once a session that carries the family is established")
	return retryLine{line: line, note: note.String()}
}

// commandRetry answers the command of send, or the routes it is for when the
// command is past retryLineOctetsMax.
func commandRetry(send heldSend, routes []nlri.NLRI) retryLine {
	line := send.line()
	if len(line) <= retryLineOctetsMax {
		return retryLine{line: line}
	}
	var note textbuf.Buffer
	note.Str("the command for these routes to ").Str(clipped(send.peers)).Str(" is ").Int(int64(len(line))).
		Str(" characters long and is not printed, so send them again from the text you typed:")
	return retryLine{note: withRoutes(&note, routes)}
}

// undoingRetry names routes that no command is printed for.
func undoingRetry(peers string, routes []nlri.NLRI) retryLine {
	var note textbuf.Buffer
	note.Str("no command is printed for these routes to ").Str(clipped(peers)).
		Str(", because it would undo a later line of the commit:")
	return retryLine{note: withRoutes(&note, routes)}
}

// withRoutes ends note with the routes, as many as retryRoutesMax and
// retryLineOctetsMax allow, and the count of the rest.
func withRoutes(note *textbuf.Buffer, routes []nlri.NLRI) string {
	named := 0
	for _, n := range routes[:min(len(routes), retryRoutesMax)] {
		name := n.String()
		if note.Len()+1+len(name) > retryLineOctetsMax-retryTailOctets {
			break
		}
		note.Byte(' ').Str(name)
		named++
	}
	if named < len(routes) {
		note.Str(" and ").Int(int64(len(routes) - named)).Str(" more")
	}
	return note.String()
}

// clipped shortens a selector for a sentence. It is never used in a command.
func clipped(peers string) string {
	if len(peers) <= retryPeersOctetsMax {
		return peers
	}
	return strings.ToValidUTF8(peers[:retryPeersOctetsMax], "") + "..."
}

// retryAdvice is what follows the sentence naming what was not carried in
// full: at most retryLinesMax entries, then a count of the rest. When an entry
// has no command, the advice ends with the one that shows what was sent.
func retryAdvice(retries []retryLine) string {
	var advice textbuf.Buffer
	withheld := false
	for i, retry := range retries {
		if i == retryLinesMax {
			advice.Byte('\n').Int(int64(len(retries) - i)).
				Str(" more lines were not carried in full and are not named here; before you send one again, check that no later line of the commit names its routes")
			break
		}
		if retry.note != "" {
			advice.Byte('\n').Str(retry.note)
		}
		if retry.line == "" {
			withheld = true
			continue
		}
		advice.Str("\nfix: ").Str(retry.line)
	}
	if withheld {
		advice.Str("\nfor the routes with no command, read what the peers were sent, then send only what is still wanted")
		advice.Str("\nfix: show rib bgp | advertised")
	}
	return advice.String()
}
