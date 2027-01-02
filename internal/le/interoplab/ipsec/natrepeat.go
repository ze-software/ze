// Design: docs/architecture/testing/interop.md -- the request strongSwan repeats from a new NAT port.
// Related: natport.go -- natPortEstablish and natRebind, the topology and the move this checker drives.
// Related: unprotected_response.go -- swanIKESPIPairs, the SPI pair this checker compares.
// Related: checkers.go -- the scenario table that names checkRealNATRebindRepeatedRequestZeResponder.
// RFC: standards/rfc/short/rfc7296.md -- RFC7296-2.11-2, where a response goes.
package ipsec

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// natHoldTarget ends the rule that drops Ze's answers to the first public port. The
// two counting rules carry no target, so they come first and count every packet
// whether or not the drop is in place.
const natHoldTarget = " -j DROP"

// natKeepaliveOctets is the IPv4 length of one NAT keepalive: a 20-octet IP header, an
// 8-octet UDP header and the single 0xFF octet of RFC 3948 Section 2.3. Ze sends one
// toward strongSwan's first public port every 20 seconds, so a packet count alone
// cannot tell a keepalive from an IKE message. No packet counted here is shorter.
const natKeepaliveOctets = 29

const (
	// heldRequestWait bounds the wait for charon's first repeat. charon sends a DPD
	// request dpd_delay (5 s) after the last arrival and repeats it 4 s later.
	heldRequestWait = 60 * time.Second
	// repeatAnswerWait bounds the wait for the answer after the move. charon repeats the
	// request about 11, 24 and 47 s after it first sent it, and gives up at about 165 s,
	// so the bound admits two repeats and ends while charon still holds the SA.
	repeatAnswerWait = 60 * time.Second
)

// swanGivesUp is the line charon logs when a request ran out of repeats.
const swanGivesUp = "giving up after"

// swanRepeatPattern reads the line charon logs for each repeat of a request: which
// repeat it is, then the Message ID.
var swanRepeatPattern = regexp.MustCompile(`retransmit (\d+) of request with message ID (\d+)`)

// checkRealNATRebindRepeatedRequestZeResponder proves RFC 7296 Section 2.11 against
// strongSwan: an implementation "MUST respond to the address and port from which the
// request was received."
//
// Method: strongSwan sits behind the port translation with MOBIKE off. The box drops Ze's
// answer to one DPD request at the first public port, then maps strongSwan to the second.
// charon repeats the stored request, with the same Message ID, from there. A repeat moves
// no endpoint, so Ze still stores the first port, and only the source of the repeat tells
// Ze where to answer. ze.conf keeps Ze's own DPD out of the window, so an IKE message from
// Ze to either public port is an answer to strongSwan.
//
// Red: without the fix Ze sends the cached answer to the stored endpoint, so the box
// counts it at the first port and assertion 6 fails at the first repeat after the move.
//
// Each assertion is numbered, so a red run names which one failed.
func checkRealNATRebindRepeatedRequestZeResponder(ctx context.Context, lab *scenarioLab) error {
	fail := func(assertion int, cause error) error {
		return fmt.Errorf("scenario real-nat-rebind-repeated-request-ze-responder assertion %d: %w", assertion, cause)
	}

	// Assertion 1. The tunnel is up through the first public port and carries traffic.
	if err := lab.natPortEstablish(ctx, false); err != nil {
		return fail(1, err)
	}
	if _, err := lab.waitZeOutboundEncap(ctx, natFirstPort); err != nil {
		return fail(1, err)
	}
	if err := lab.natPortTransportTraffic(ctx); err != nil {
		return fail(1, err)
	}
	pair, err := lab.onlySwanIKEPair(ctx)
	if err != nil {
		return fail(1, err)
	}

	// Assertion 2. The box drops Ze's answer to request N, and charon repeats N.
	id, err := lab.holdOneAnswer(ctx)
	if err != nil {
		return fail(2, err)
	}

	// Assertion 3. The box maps strongSwan to the second public port. The counters are
	// read after the move, and the drop goes last, so an answer to the first port is
	// counted from here on.
	if err := lab.natRebind(ctx); err != nil {
		return fail(3, err)
	}
	firstBefore, secondBefore, err := lab.natAnswerCounters(ctx)
	if err != nil {
		return fail(3, err)
	}
	logs, err := lab.logs(ctx, swanPeer)
	if err != nil {
		return fail(3, err)
	}
	repeatsBefore := repeatsOf(logs, id)
	if err := lab.natLiftAnswers(ctx); err != nil {
		return fail(3, err)
	}

	// Assertion 4. charon repeats request N, and the outcome is known: it read the answer,
	// or Ze sent the answer to the first port. The log is read before the counters, so an
	// answer charon read is already counted.
	outcome, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: repeatAnswerWait, Interval: time.Second, Description: "the answer to the request charon repeats from the new port",
	}, func(probe context.Context) (repeatOutcome, error) {
		current, err := lab.logs(probe, swanPeer)
		if err != nil {
			return repeatOutcome{}, err
		}
		first, second, err := lab.natAnswerCounters(probe)
		if err != nil {
			return repeatOutcome{}, err
		}
		return readRepeatOutcome(current, id, repeatsBefore, first.since(firstBefore), second.since(secondBefore)), nil
	}, repeatOutcome.settled)
	if err != nil {
		return fail(4, err)
	}

	// Assertion 5. The repeat did leave the box from the second port.
	listing, err := lab.natFlowListing(ctx)
	if err != nil {
		return fail(5, err)
	}
	mapped, err := conntrackMapping(listing, natSecondPort)
	if err != nil {
		return fail(5, err)
	}
	if mapped == "" {
		return fail(5, interoplab.WithSearchedOutput(
			fmt.Errorf("the NAT box does not map strongSwan's UDP 4500 to port %d, so the repeat did not come from there", natSecondPort), listing))
	}

	// Assertion 6. The answer went to the second port, and none to the first.
	if err := outcome.verdict(); err != nil {
		return fail(6, err)
	}

	// Assertion 7. The same IKE SA goes on and carries traffic.
	if err := lab.requireSameIKESA(ctx, pair); err != nil {
		return fail(7, err)
	}
	return nil
}

// holdOneAnswer makes the box drop what Ze sends to the first public port until charon
// repeats a request, and answers that request's Message ID. It refuses a repeat the drop
// does not explain: one of another exchange, one charon read an answer to, or one Ze sent
// no answer to. The drop stays in place: the caller MUST call natLiftAnswers after.
func (l *scenarioLab) holdOneAnswer(ctx context.Context) (string, error) {
	logs, err := l.logs(ctx, swanPeer)
	if err != nil {
		return "", err
	}
	mark := len(swanRepeatPattern.FindAllString(logs, -1))
	if err := l.natHoldAnswers(ctx); err != nil {
		return "", err
	}
	logs, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: heldRequestWait, Interval: time.Second, Description: "charon repeating a request whose answer the NAT box dropped",
	}, func(probe context.Context) (string, error) {
		return l.logs(probe, swanPeer)
	}, func(current string) bool {
		return heldRequestID(current, mark) != ""
	})
	if err != nil {
		return "", err
	}
	id := heldRequestID(logs, mark)
	if !strings.Contains(logs, swanInformationalLine("generating", "request", id)) {
		return "", interoplab.WithSearchedOutput(
			fmt.Errorf("charon repeated request %s, which is not an INFORMATIONAL request it generated", id), logs)
	}
	if strings.Contains(logs, swanInformationalLine("parsed", "response", id)) {
		return "", interoplab.WithSearchedOutput(
			fmt.Errorf("charon read the answer to request %s, so the NAT box did not drop it", id), logs)
	}
	held, _, err := l.natAnswerCounters(ctx)
	if err != nil {
		return "", err
	}
	if !held.carriesIKE() {
		return "", fmt.Errorf("ze sent no answer to request %s toward port %d (%s), so the drop is not why charon repeats it",
			id, natFirstPort, held)
	}
	return id, nil
}

// requireSameIKESA requires the IKE SA of pair to go on. charon's next new DPD request
// moves the stored endpoint, and Ze then rekeys the transport Child SA onto the second
// port, so the Child SPIs change and only the IKE SPIs are compared.
func (l *scenarioLab) requireSameIKESA(ctx context.Context, pair ikeSPIPair) error {
	if _, err := l.waitZeOutboundEncap(ctx, natSecondPort); err != nil {
		return err
	}
	if err := l.natPortTransportTraffic(ctx); err != nil {
		return err
	}
	after, err := l.onlySwanIKEPair(ctx)
	if err != nil {
		return err
	}
	if after != pair {
		return fmt.Errorf("the IKE SPIs changed from %s/%s to %s/%s, so the IKE SA was set up again",
			pair.initiator, pair.responder, after.initiator, after.responder)
	}
	logs, err := l.logs(ctx, swanPeer)
	if err != nil {
		return err
	}
	if strings.Contains(logs, swanGivesUp) {
		return interoplab.WithSearchedOutput(errors.New("charon gave up on a request"), logs)
	}
	return nil
}

// onlySwanIKEPair reads the SPI pair of strongSwan's IKE SA with Ze, and refuses a
// listing that holds none or more than one.
func (l *scenarioLab) onlySwanIKEPair(ctx context.Context) (ikeSPIPair, error) {
	listing, err := l.listSAs(ctx)
	if err != nil {
		return ikeSPIPair{}, err
	}
	pairs := swanIKESPIPairs(listing)
	if len(pairs) != 1 {
		return ikeSPIPair{}, interoplab.WithSearchedOutput(
			fmt.Errorf("want one IKE SA on strongSwan, swanctl lists %d", len(pairs)), listing)
	}
	return pairs[0], nil
}

// natAnswerRule is the iptables rule on the NAT box for what Ze sends to one of
// strongSwan's public ports. It sits in the raw table, ahead of connection tracking: a
// filter rule sees the datagram after the box rewrote its destination, when both public
// ports read as 4500.
func natAnswerRule(action string, port uint16, target string) string {
	var rule textbuf.Buffer
	rule.Str("iptables -t raw ").Str(action).Str(" PREROUTING -s ").Str(zeIP).Str(" -d ").Str(swanPublicIP).
		Str(" -p udp --dport ").Int(int64(port)).Str(target)
	return rule.String()
}

// natHoldAnswers counts what Ze sends to each public port and drops what it sends to the
// first one. The drop also takes ESP, so the caller MUST NOT run traffic before
// natLiftAnswers.
func (l *scenarioLab) natHoldAnswers(ctx context.Context) error {
	script := strings.Join([]string{
		natAnswerRule("-A", natFirstPort, ""),
		natAnswerRule("-A", natSecondPort, ""),
		natAnswerRule("-A", natFirstPort, natHoldTarget),
	}, " && ")
	if output, err := l.exec(ctx, natPeer, "sh", "-c", script); err != nil {
		return fmt.Errorf("count and drop ze's answers on the NAT box: %w: %s", err, output)
	}
	return nil
}

// natLiftAnswers removes the drop and keeps the counters. It MUST be called after
// natHoldAnswers.
func (l *scenarioLab) natLiftAnswers(ctx context.Context) error {
	if output, err := l.exec(ctx, natPeer, "sh", "-c", natAnswerRule("-D", natFirstPort, natHoldTarget)); err != nil {
		return fmt.Errorf("let ze's answers pass the NAT box again: %w: %s", err, output)
	}
	return nil
}

// natAnswerCounters reads the two counters natHoldAnswers installed: the first public
// port's, then the second's.
func (l *scenarioLab) natAnswerCounters(ctx context.Context) (first, second natPortCounter, err error) {
	listing, err := l.exec(ctx, natPeer, iptablesCommand, "-t", "raw", "-L", "PREROUTING", "-v", "-x", "-n")
	if err != nil {
		return natPortCounter{}, natPortCounter{}, fmt.Errorf("read the NAT box's counters: %w", err)
	}
	first, err = parseNATPortCounter(listing, natFirstPort)
	if err != nil {
		return natPortCounter{}, natPortCounter{}, err
	}
	second, err = parseNATPortCounter(listing, natSecondPort)
	if err != nil {
		return natPortCounter{}, natPortCounter{}, err
	}
	return first, second, nil
}

// natPortCounter is what one counting rule saw.
type natPortCounter struct {
	packets uint64
	octets  uint64
}

// parseNATPortCounter reads the counting rule of port out of an `iptables -L -v -x -n`
// listing. The drop rule names the same port and is not the counter: it goes away once
// the answers pass. A listing without the counting rule is an error, never a zero.
func parseNATPortCounter(listing string, port uint16) (natPortCounter, error) {
	var tb textbuf.Buffer
	// String drains the buffer, so it is read once, here.
	want := tb.Str("dpt:").Int(int64(port)).String()
	for line := range strings.SplitSeq(listing, "\n") {
		if !strings.HasSuffix(strings.TrimSpace(line), want) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			return natPortCounter{}, fmt.Errorf("the NAT box's counter for port %d is unreadable: %q", port, line)
		}
		if strings.HasSuffix(natHoldTarget, fields[2]) {
			continue
		}
		packets, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return natPortCounter{}, fmt.Errorf("the NAT box's packet count for port %d: %w", port, err)
		}
		octets, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return natPortCounter{}, fmt.Errorf("the NAT box's octet count for port %d: %w", port, err)
		}
		return natPortCounter{packets: packets, octets: octets}, nil
	}
	return natPortCounter{}, interoplab.WithSearchedOutput(
		fmt.Errorf("the NAT box counts nothing for port %d", port), listing)
}

// since answers what the rule saw after before was read.
func (c natPortCounter) since(before natPortCounter) natPortCounter {
	return natPortCounter{packets: c.packets - before.packets, octets: c.octets - before.octets}
}

// carriesIKE reports whether the rule saw anything but NAT keepalives. No ESP runs while
// the checker reads it, so what is longer than a keepalive is an IKE message.
func (c natPortCounter) carriesIKE() bool {
	return c.octets > c.packets*natKeepaliveOctets
}

func (c natPortCounter) String() string {
	var tb textbuf.Buffer
	return tb.Uint(c.packets).Str(" packets, ").Uint(c.octets).Str(" octets").String()
}

// swanInformationalLine is the start of charon's line for one INFORMATIONAL message. Each
// direction has its own Message IDs, so the kind, request or response, is part of the
// match.
func swanInformationalLine(verb, kind, id string) string {
	var tb textbuf.Buffer
	return tb.Str(verb).Str(" INFORMATIONAL ").Str(kind).Byte(' ').Str(id).Str(" [").String()
}

// heldRequestID answers the Message ID of the first repeat charon logged after mark
// repeats, or "" when it logged none.
func heldRequestID(logs string, mark int) string {
	repeats := swanRepeatPattern.FindAllStringSubmatch(logs, -1)
	if len(repeats) <= mark {
		return ""
	}
	return repeats[mark][2]
}

// repeatsOf counts the repeats of request id that charon logged.
func repeatsOf(logs, id string) int {
	count := 0
	for _, repeat := range swanRepeatPattern.FindAllStringSubmatch(logs, -1) {
		if repeat[2] == id {
			count++
		}
	}
	return count
}

// repeatOutcome is one reading of what became of the repeated request after the move.
type repeatOutcome struct {
	id       string
	repeats  int  // how often charon repeated the request
	answered bool // charon read the answer
	gaveUp   bool // charon ran out of repeats
	first    natPortCounter
	second   natPortCounter
}

// readRepeatOutcome reads charon's log for request id, beside what the box counted
// toward each public port since the move.
func readRepeatOutcome(logs, id string, repeatsBefore int, first, second natPortCounter) repeatOutcome {
	return repeatOutcome{
		id:       id,
		repeats:  repeatsOf(logs, id) - repeatsBefore,
		answered: strings.Contains(logs, swanInformationalLine("parsed", "response", id)),
		gaveUp:   strings.Contains(logs, swanGivesUp),
		first:    first,
		second:   second,
	}
}

// settled reports whether the verdict is known. An answer at the first port counts only
// once charon repeated the request from the second.
func (o repeatOutcome) settled() bool {
	if o.answered {
		return true
	}
	if o.gaveUp {
		return true
	}
	return o.repeats > 0 && o.first.carriesIKE()
}

// verdict answers nil when the answer went to the second port alone.
func (o repeatOutcome) verdict() error {
	if o.first.carriesIKE() {
		return fmt.Errorf("ze answered request %s at port %d, which strongSwan left, and the repeat came from port %d: a response goes to the port its request came from (RFC 7296 Section 2.11): %s",
			o.id, natFirstPort, natSecondPort, o)
	}
	if o.gaveUp {
		return fmt.Errorf("charon gave up on request %s: %s", o.id, o)
	}
	if !o.answered {
		return fmt.Errorf("charon read no answer to request %s: %s", o.id, o)
	}
	if !o.second.carriesIKE() {
		return fmt.Errorf("charon read the answer to request %s, and the NAT box counted none toward port %d: %s", o.id, natSecondPort, o)
	}
	return nil
}

func (o repeatOutcome) String() string {
	var tb textbuf.Buffer
	return tb.Str("request ").Str(o.id).Str(", repeats after the move ").Int(int64(o.repeats)).
		Str(", answer read ").Str(strconv.FormatBool(o.answered)).
		Str(", gave up ").Str(strconv.FormatBool(o.gaveUp)).
		Str("; from ze to port ").Int(int64(natFirstPort)).Str(": ").Str(o.first.String()).
		Str("; to port ").Int(int64(natSecondPort)).Str(": ").Str(o.second.String()).String()
}
