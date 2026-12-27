// Design: docs/architecture/exabgp-bridge.md -- the batch is the unit a script writes
// Overview: bridge_command.go -- Translator.Line, which states the RouteKey this file nets on
// Related: bridge.go and internal/plugins/exabgp/bridgerun/script.go -- the two runners that read batches
//
// One write by an API script is one batch. ExaBGP reads its processes once per
// reactor cycle and holds what that read returned in its outgoing RIB, where the
// commands cancel each other before anything is encoded
// (src/exabgp/reactor/api/processes.py `received`, src/exabgp/rib/outgoing.py).
// A script that writes four lines in one write therefore reads back the frames
// of ONE netted set, not four.
//
// This file is that unit for ze, written once and read by both runners.

package bridge

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"
)

// batchReadSize is the byte count one read of a script's pipe takes.
//
// It is ze's `bufio` default. The number decides how many lines can share a
// batch, and a larger one only widens the window in which two writes a script
// made separately are read together.
const batchReadSize = 4096

// batchLineMax bounds one command line.
//
// A line is carried between reads until its newline arrives, so the carry is
// what has to be bounded rather than the read. The bound is far above any
// command an ExaBGP script writes: the longest in the ported qa/api corpus is a
// flow route of about 200 bytes. A line that passes it is REFUSED by name and
// its bytes are dropped up to the next newline, never truncated into a shorter
// line that would parse as a different command.
const batchLineMax = 64 * 1024

// BatchQueueDepth bounds the batches a reader may run ahead of its dispatcher.
//
// The depth is what buys the decoupling: while it has room, a read never waits
// for the wire, so two writes a script made separately stay two batches. A full
// queue BLOCKS the reader, which is the correct behavior when a script writes
// faster than ze can send -- the alternative is dropping commands, and a
// dropped announce is a prefix that never reaches the peer. A blocked reader
// falls back to ExaBGP's own shape, where the reactor reads once per cycle and
// does its wire work between reads.
const BatchQueueDepth = 64

// batchEmptyReadMax bounds a reader that answers zero bytes and no error.
//
// io.Reader discourages that answer and a pipe never gives it, but a caller
// looping on Next would spin against a reader that did. `bufio.Scanner` bounds
// the same case at the same count and answers io.ErrNoProgress, so this one
// does too.
const batchEmptyReadMax = 100

// ErrLineTooLong reports a command line longer than batchLineMax.
var ErrLineTooLong = errors.New("exabgp api line too long")

// BatchReader cuts a script's byte stream into batches: one read is one batch.
//
// It replaces a bufio.Scanner, which answers one line at a time and so cannot
// say which lines arrived together. What arrived together is the whole question
// the netting asks.
//
// A read that ends inside a line carries the partial line into the next batch.
// That carry is why a batch is "the complete lines of one read" rather than
// "the bytes of one read".
//
// NOT safe for concurrent use: one reader goroutine owns it.
type BatchReader struct {
	r    io.Reader
	buf  []byte
	tail []byte
	// dropping is set while a line past batchLineMax is being discarded, so its
	// remaining bytes never become a line of their own.
	dropping bool
}

// NewBatchReader reads batches from one script's stdout.
func NewBatchReader(r io.Reader) *BatchReader {
	return &BatchReader{r: r, buf: make([]byte, batchReadSize)}
}

// Next answers the complete lines of one read.
//
// It answers io.EOF once the stream ends, after answering any final line that
// carried no newline. An EMPTY batch is answered for a read that completed no
// line, so a caller loops on the error rather than on the line count.
func (b *BatchReader) Next() ([]string, error) {
	for range batchEmptyReadMax {
		n, err := b.r.Read(b.buf)
		if n > 0 {
			return b.cut(b.buf[:n]), nil
		}
		if err == nil {
			continue
		}
		if !errors.Is(err, io.EOF) {
			return nil, err
		}
		// The stream ended. A trailing line with no newline is still a command
		// the script wrote, so it is answered before the EOF is.
		if len(b.tail) > 0 && !b.dropping {
			last := scriptLineText(b.tail)
			b.tail = b.tail[:0]
			return []string{last}, nil
		}
		return nil, io.EOF
	}
	return nil, io.ErrNoProgress
}

// cut splits one read into complete lines, carrying the rest.
//
// The loop is bounded by len(chunk), which is at most batchReadSize.
func (b *BatchReader) cut(chunk []byte) []string {
	var lines []string
	for len(chunk) > 0 {
		nl := bytes.IndexByte(chunk, '\n')
		if nl < 0 {
			b.carry(chunk)
			return lines
		}

		b.carry(chunk[:nl])
		if b.dropping {
			// The refused line ends at this newline. Its bytes are gone and the
			// next line starts clean. The reset belongs HERE rather than at the
			// top of the loop, because carry can refuse the line in this very
			// iteration and this newline is then already the one that ends it.
			b.dropping = false
		} else {
			lines = append(lines, scriptLineText(b.tail))
			b.tail = b.tail[:0]
		}
		chunk = chunk[nl+1:]
	}
	return lines
}

// carry appends to the partial line held between reads, and refuses one that
// passes batchLineMax.
func (b *BatchReader) carry(part []byte) {
	if b.dropping {
		return
	}
	if len(b.tail)+len(part) > batchLineMax {
		b.dropping = true
		b.tail = b.tail[:0]
		slog.Warn("exabgp-bridge line refused", "error", ErrLineTooLong, "bytes", batchLineMax)
		return
	}
	b.tail = append(b.tail, part...)
}

// scriptLineText is the text of one line a script wrote, read as UTF-8 as
// ExaBGP reads it: "Each helper gets an incremental UTF-8 decoder, so a
// character cut by a read is completed by the next, and an octet which is not
// UTF-8 reads as U+FFFD rather than stopping the helper" (2f909aa14,
// Processes._decoded, reactor/api/processes.py at f9bfb853b, which decodes with
// `codecs.getincrementaldecoder('utf-8')('replace')`).
//
// A character cut by a read is completed already: the line is cut at a newline
// octet, which no multi-octet UTF-8 character holds, so its octets are joined
// in the tail before the line is decoded. An octet that is not UTF-8 becomes
// U+FFFD, one for each maximal subpart of an ill-formed sequence, as Python's
// `replace` handler writes it (Unicode Standard, Section 3.9, "U+FFFD
// Substitution of Maximal Subparts"); Go's utf8 package substitutes one per
// octet, which a truncated sequence would turn into two replacements.
//
// The line is otherwise kept, so the script is not stopped and the other
// commands of its read still run.
func scriptLineText(line []byte) string {
	if utf8.Valid(line) {
		return string(line)
	}
	var text strings.Builder
	text.Grow(len(line) + 2*utf8.UTFMax)
	// Bounded by len(line): each pass consumes at least one octet.
	for len(line) > 0 {
		character, width := utf8.DecodeRune(line)
		if character == utf8.RuneError && width <= 1 {
			width = maximalSubpart(line)
		}
		text.WriteRune(character)
		line = line[width:]
	}
	return text.String()
}

// maximalSubpart answers the octet count of the ill-formed UTF-8 sequence that
// starts line: the lead octet and the continuation octets that still match a
// well-formed sequence (Unicode Standard, Table 3-7), at least one.
func maximalSubpart(line []byte) int {
	second, length := utf8SecondOctetRange(line[0])
	if length == 0 {
		return 1
	}
	if len(line) < 2 {
		return 1
	}
	if line[1] < second[0] {
		return 1
	}
	if line[1] > second[1] {
		return 1
	}
	count := 2
	for count < length && count < len(line) && line[count] >= 0x80 && line[count] <= 0xBF {
		count++
	}
	return count
}

// utf8SecondOctetRange answers, for a lead octet, the range its second octet
// takes in a well-formed sequence and the sequence's octet count, or a count
// of zero for an octet that starts none (Unicode Standard, Table 3-7).
func utf8SecondOctetRange(lead byte) ([2]byte, int) {
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		return [2]byte{0x80, 0xBF}, 2
	case lead == 0xE0:
		return [2]byte{0xA0, 0xBF}, 3
	case lead == 0xED:
		return [2]byte{0x80, 0x9F}, 3
	case lead >= 0xE1 && lead <= 0xEF:
		return [2]byte{0x80, 0xBF}, 3
	case lead == 0xF0:
		return [2]byte{0x90, 0xBF}, 4
	case lead >= 0xF1 && lead <= 0xF3:
		return [2]byte{0x80, 0xBF}, 4
	case lead == 0xF4:
		return [2]byte{0x80, 0x8F}, 4
	}
	return [2]byte{}, 0
}

// BatchLine is one line a script wrote and what the translator made of it.
type BatchLine struct {
	// Text is the line as the script wrote it.
	Text string
	// Translation is what the translator answered for Text.
	Translation Translation
	// Err is the translator's refusal. Translation is zero when it is set.
	Err error
	// Version is the API version the script was held to once this line was
	// read (ScriptVersion.Detect), set by the runner for every line it
	// answers. A refusal's reason is written in its form (AckMode.WriteError):
	// ExaBGP answers a line before it reads the next, so a later line of the
	// same batch that decides the version does not move this one's answer.
	Version APIVersion
	// Reply is the line a local action answers before its done or error, set
	// by the runner that performed the action (APIVersionRequest.Answer). It
	// is written whatever the ack state, as ExaBGP writes it with
	// processes.write and only the marker with answer_done_sync.
	Reply []byte
}

// BatchDispatch is one command of a netted batch, with the index of the line
// that produced it so the runner answers that line.
type BatchDispatch struct {
	// Line indexes the BatchLine slice Net was given.
	Line int
	// Command is the ze command to dispatch.
	Command Command
}

// dispatchSelector answers the peer selector for one dispatched command of
// line: cmd.Selector when the command carries a per-partition selector, and
// line.Translation.Selector otherwise.
func dispatchSelector(line BatchLine, cmd Command) string {
	if cmd.Selector != "" {
		return cmd.Selector
	}
	return line.Translation.Selector
}

// Net cancels the commands one batch takes back, and orders what survives.
//
// Three rules, and each is ExaBGP's own.
//
// A route is withdrawn at most ONCE per batch, however many times the script
// wrote the line. Upstream queues a withdrawal in a dict keyed by the NLRI
// index, so the second write replaces the first rather than adding to it.
//
// A withdrawal cancels an announce of the same route EARLIER in the batch, and
// an announce cancels nothing. Upstream states both directions where it queues:
// _del_from_rib_impl pops a queued announce of the same route index, and
// _update_rib says an announce does not cancel a pending withdrawal, so a
// withdraw followed by an announce is sent as both
// (src/exabgp/rib/outgoing.py, upstream exa-networks/exabgp). A batch of
// `withdraw X` then `announce X` therefore puts both on the wire, and a batch of
// `announce X` then `withdraw X` dispatches the withdrawal alone: the announce
// never reaches ze, and the withdrawal still does, because the route may stand
// from an earlier batch.
//
// Withdrawals dispatch before announces, whatever order the script wrote them
// in: "Generate Updates for pending withdraws before announces (preserves
// semantic ordering)" (same file). api-fast batch 2 is the recording of it.
//
// Every command that carries no route keeps its write order and dispatches
// after the routes. An End-of-RIB is one of these: it names no route, so it
// cancels nothing and nothing cancels it.
//
// A `clear adj-rib out` (Command.WithdrawsAdjRIBOut) is the fourth rule, and
// it splits the batch. Upstream's OutgoingRIB.withdraw pops every route queued
// for the peer, so a route written for the clear's peers earlier in the same
// batch never reaches the wire: Net cancels it (adjRIBOutClearCovers). And
// what the script wrote after the clear is queued after it, so the three rules
// above net each run between clears on its own, and the clear dispatches where
// it was written: an announce after it is not withdrawn by it.
//
// The walk is linear in the number of commands, which one read bounds, times
// the number of clears in that read.
func Net(lines []BatchLine) []BatchDispatch {
	all := make([]BatchDispatch, 0, len(lines))
	for i := range lines {
		if !lines[i].dispatchable() {
			continue
		}
		for _, command := range lines[i].Translation.Commands {
			all = append(all, BatchDispatch{Line: i, Command: command})
		}
	}

	canceled := make([]bool, len(all))
	netted := make([]BatchDispatch, 0, len(all))
	start := 0
	for i := range all {
		if !all[i].Command.WithdrawsAdjRIBOut {
			continue
		}
		clearSelector := dispatchSelector(lines[all[i].Line], all[i].Command)
		for earlier := range i {
			if !all[earlier].Command.Key.Route() {
				continue
			}
			if adjRIBOutClearCovers(clearSelector, dispatchSelector(lines[all[earlier].Line], all[earlier].Command)) {
				canceled[earlier] = true
			}
		}
		netted = netRun(netted, lines, all[start:i], canceled[start:i])
		netted = append(netted, all[i])
		start = i + 1
	}
	return netRun(netted, lines, all[start:], canceled[start:])
}

// netRun applies the withdrawal rules of Net to one run of commands with no
// adj-rib-out clear among them, and appends what survives to netted in the
// order Net states. canceled marks the commands already canceled, and netRun
// adds to it.
//
// Each command's selector and watchdog travel with its route identity so a
// withdrawal for peer B never cancels an announcement or withdrawal for peer A,
// and a plain withdrawal never cancels a watchdog-owned announcement. When a
// narrow withdrawal overlaps an earlier wider announcement (for example
// `announce *` followed by `withdraw 10.0.0.1`), netRun flushes the earlier
// segment first so the withdrawal dispatches after the wider announcement.
func netRun(netted []BatchDispatch, lines []BatchLine, run []BatchDispatch, canceled []bool) []BatchDispatch {
	segStart := 0
	// announced holds, for each route this segment has announced and not yet
	// had withdrawn on all its peers, the entry indices that announced it.
	announced := make(map[routeIdentity][]int)
	// withdrawn holds, for each route this segment has already queued a
	// withdrawal for, the selectors of those surviving withdrawals so a
	// repeated withdrawal covered by an earlier one is dropped.
	withdrawn := make(map[routeIdentity][]string)
	for i := range run {
		key := run[i].Command.Key
		if !key.Route() || canceled[i] {
			continue
		}
		id := key.identity(run[i].Command.Watchdog)
		sel := dispatchSelector(lines[run[i].Line], run[i].Command)
		if !key.Withdraw {
			announced[id] = append(announced[id], i)
			continue
		}

		needsBarrier := false
		remaining := announced[id][:0]
		for _, earlier := range announced[id] {
			earlierSel := dispatchSelector(lines[run[earlier].Line], run[earlier].Command)
			if adjRIBOutClearCovers(sel, earlierSel) {
				canceled[earlier] = true
				continue
			}
			if selectorsOverlap(sel, earlierSel) {
				needsBarrier = true
			}
			remaining = append(remaining, earlier)
		}
		if len(remaining) == 0 {
			delete(announced, id)
		} else {
			announced[id] = remaining
		}

		if needsBarrier {
			netted = appendNetSegment(netted, run[segStart:i], canceled[segStart:i])
			segStart = i
			clear(announced)
			clear(withdrawn)
		}

		if selectorCoveredByAny(withdrawn[id], sel) {
			// Upstream queues a withdrawal in a dict keyed by the NLRI index, so a
			// repeat REPLACES rather than adds (_del_from_rib_impl,
			// src/exabgp/rib/outgoing.py, upstream exa-networks/exabgp): two
			// `withdraw X` lines for the same peer in one read put one
			// MP_UNREACH_NLRI on the wire, whatever announces of X stand between
			// them. Canceling the LATER one keeps that count of one and leaves the
			// withdrawal where the script first wrote it. api-flow is the recording.
			canceled[i] = true
			continue
		}
		withdrawn[id] = append(withdrawn[id], sel)
	}

	return appendNetSegment(netted, run[segStart:], canceled[segStart:])
}

// appendNetSegment appends the surviving commands of one barrier-free segment
// in ExaBGP's dispatch order: withdrawals, then announcements, then non-routes.
func appendNetSegment(netted, segment []BatchDispatch, canceled []bool) []BatchDispatch {
	for _, wanted := range [3]func(RouteKey) bool{isWithdraw, isAnnounce, isNotRoute} {
		for i := range segment {
			if canceled[i] {
				continue
			}
			if !wanted(segment[i].Command.Key) {
				continue
			}
			netted = append(netted, segment[i])
		}
	}
	return netted
}

// selectorCoveredByAny reports whether any selector in earlier covers sel.
func selectorCoveredByAny(earlier []string, sel string) bool {
	for _, prior := range earlier {
		if adjRIBOutClearCovers(prior, sel) {
			return true
		}
	}
	return false
}

// selectorsOverlap reports whether selectors a and b share at least one peer.
func selectorsOverlap(a, b string) bool {
	if a == bridgeEveryPeer {
		return true
	}
	if b == bridgeEveryPeer {
		return true
	}
	for left := range strings.SplitSeq(a, ",") {
		for right := range strings.SplitSeq(b, ",") {
			if left == right {
				return true
			}
		}
	}
	return false
}

// adjRIBOutClearCovers reports whether a `clear adj-rib out` for clear reaches
// every peer a route command for route was aimed at, so canceling the route
// takes nothing from a peer the clear leaves alone. `*` covers every selector;
// otherwise each address of route must be one of clear's. A route aimed wider
// than the clear is kept: it reaches the wire and the clear withdraws it from
// the cleared peers, which leaves the same end state ExaBGP reaches.
func adjRIBOutClearCovers(clear, route string) bool {
	if clear == bridgeEveryPeer {
		return true
	}
	cleared := strings.Split(clear, ",")
	for named := range strings.SplitSeq(route, ",") {
		if !slices.Contains(cleared, named) {
			return false
		}
	}
	return true
}

func isWithdraw(k RouteKey) bool { return k.Route() && k.Withdraw }
func isAnnounce(k RouteKey) bool { return k.Route() && !k.Withdraw }
func isNotRoute(k RouteKey) bool { return !k.Route() }

// dispatchable reports whether this line carries commands for ze's dispatcher.
//
// A refused line (a selector that names no session among them) and a line the
// bridge answers itself each carry none. They are still ANSWERED, in write order, by
// the runner's own second pass.
func (l BatchLine) dispatchable() bool {
	if l.Err != nil {
		return false
	}
	if l.Translation.Local != LocalNone {
		return false
	}
	return !l.Translation.Nothing()
}

// BatchAnswer is the outcome of one line's dispatch.
//
// The zero value is the success a line reaches by dispatching without a
// refusal, which is what every line of an ordinary batch reaches.
type BatchAnswer struct {
	// Failed says ze's dispatcher refused a command of this line. Error carries
	// the reason it gave.
	Failed bool
	Error  string
}

// AnswerBatch writes one answer for each line of a batch, in the order the
// script wrote them.
//
// The order matters twice. A script blocks on `done` for each line it wrote, so
// a line answered out of turn answers the wrong write. And the ack-control
// words move the AckMode as they are read, so `disable-ack` in the middle of a
// batch must silence the lines that FOLLOW it and no others.
//
// Every answer here comes after the batch's flush, because `done` means the
// command is done and a route is not done until it is on the wire
// (docs/architecture/exabgp-bridge.md).
//
// answers MUST hold one entry for each line.
func AnswerBatch(w io.Writer, ack *AckMode, lines []BatchLine, answers []BatchAnswer) {
	for i := range lines {
		switch {
		case lines[i].Err != nil:
			// A line refused before ze saw it: a command the helper's API
			// version does not know (ErrUnknownCommand), or one the
			// translator could not read. ExaBGP answers the first with the
			// marker alone (API.process) and the second with its parser's
			// reason (announce_route's "Could not parse route"); Ze gives the
			// reason to both, so the operator reads why
			// (docs/exabgp/exabgp-differences.md).
			ack.WriteError(w, lines[i].Version, lines[i].Err.Error())
		case lines[i].Translation.Local != LocalNone:
			writeReply(w, lines[i].Reply)
			if answers[i].Failed {
				ack.WriteErrorMarker(w)
				continue
			}
			ack.AnswerLocal(w, lines[i].Translation.Local)
		case lines[i].Translation.Nothing():
			// A blank line and a comment carry no command and owe no answer.
		case answers[i].Failed:
			ack.WriteError(w, lines[i].Version, answers[i].Error)
		default:
			ack.WriteAck(w)
		}
	}
}

// BatchSelectors answers the peer selectors a batch's route lines addressed,
// each once, in the order the batch first reached them.
//
// One flush per selector is what a batch owes: the flush drains a peer's
// forward pool, so a batch that announced to two neighbors and flushed one
// would ack the second before its routes reached the wire.
func BatchSelectors(lines []BatchLine, netted []BatchDispatch) []string {
	selectors := make([]string, 0, 2)
	for _, dispatch := range netted {
		line := lines[dispatch.Line]
		if !line.Translation.Route {
			continue
		}
		sel := dispatchSelector(line, dispatch.Command)
		if slices.Contains(selectors, sel) {
			continue
		}
		selectors = append(selectors, sel)
	}
	return selectors
}

// writeReply writes a local action's answer line, which owes no ack state.
func writeReply(w io.Writer, reply []byte) {
	if len(reply) == 0 {
		return
	}
	// refuse-by-default: guards Bridge.Run -- broken stdin pipe means the ExaBGP script exited; Bridge.Run reaps the child exit
	if _, err := w.Write(reply); err != nil {
		slog.Debug("bridge: write reply failed", "error", err)
	}
}
