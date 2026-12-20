// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_base64_events.go -- the registration of this check
// Related: exabgp_document.go -- how a member of an event is read

package fixture

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	base64EventsUsage = "usage: exabgp/base64-events <json-file> <consolidated-file> <text-file>"

	// The header and the body of each UPDATE the peer sends, as ExaBGP's
	// consolidated form writes a packet.
	base64PacketMarker = "0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF"
	base64IPv4Header   = base64PacketMarker + "003702"
	base64IPv4Body     = "0x000000184001010040020A02020000FDEA0000FE4C400304C000020100000007180A0A00"
	base64IPv6Header   = base64PacketMarker + "004702"
	base64IPv6Body     = "0x000000304001010040020602010000FDEA800E200002011020010DB800000000000000000000000100000000093020010DB80001"
	base64EORHeader    = base64PacketMarker + "001702"
	base64EORBody      = "0x00000000"
	base64OpenType     = "01"

	base64KeyHeader = "header"
	base64KeyBody   = "body"

	base64TextOpen = "neighbor 127.0.0.2 receive open version 4 asn 65002 "
	// base64TextUpdates is how many UPDATEs the peer sends, so how many pairs
	// of start and end lines the text form holds.
	base64TextUpdates     = 3
	base64TextUpdateStart = "neighbor 127.0.0.2 receive update start"
	base64TextUpdateEnd   = "neighbor 127.0.0.2 receive update end"
)

// base64TextLines are the whole lines the text form must hold.
var base64TextLines = []string{
	"neighbor 127.0.0.2 up",
	"neighbor 127.0.0.2 receive update announced 10.10.0.0/24 path-information 0.0.0.7 next-hop 192.0.2.1 origin igp as-path [ 65002 65100 ]",
	"neighbor 127.0.0.2 receive update announced 2001:db8:1::/48 path-information 0.0.0.9 next-hop 2001:db8::1 origin igp as-path [ 65002 ]",
	"neighbor 127.0.0.2 receive update route eor 1/1 (ipv4 unicast)",
}

// base64Event is one event as the script read it, and what it decodes to.
type base64Event struct {
	line     string
	document any
}

// base64Events holds the last event of each kind one JSON script read. A nil
// field is a kind that never arrived.
type base64Events struct {
	up   *base64Event
	open *base64Event
	ipv4 *base64Event
	ipv6 *base64Event
	eor  *base64Event
}

// base64EventsDriver implements `le test fixture exabgp/base64-events`. It reads
// each file once: the .ci runs it after the daemon and its scripts ended.
func base64EventsDriver(_ context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New(base64EventsUsage)
	}
	for index, judge := range []func(lines []string) error{
		judgeBase64Parsed,
		judgeBase64Consolidated,
		judgeBase64Text,
	} {
		lines, err := readExaBGPLines(args[index])
		if err != nil {
			return err
		}
		if err := judge(lines); err != nil {
			return fmt.Errorf("%s: %w; it holds %q", args[index], err, lines)
		}
	}
	var tb textbuf.Buffer
	return tb.Str("OK: base64 delivered exact ExaBGP JSON, text, and consolidated header/body events\n").StdOut()
}

// collectBase64Events decodes every line and keeps the events the checks read.
func collectBase64Events(lines []string) (base64Events, error) {
	var events base64Events
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		document, err := decodeExaBGPLine(line)
		if err != nil {
			return base64Events{}, err
		}
		event := &base64Event{line: line, document: document}
		switch {
		case exabgpMemberIs(document, eventState, exabgpKeyType):
			if !exabgpMemberIs(document, exabgpStateUp, exabgpKeyNeighbor, eventState) {
				continue
			}
			if !exabgpMemberIs(document, addrLoopbackSecond, exabgpKeyNeighbor, fieldAddress, exabgpKeyPeer) {
				return base64Events{}, fmt.Errorf("the up event is of another peer than %s: %s", addrLoopbackSecond, line)
			}
			events.up = event
		case exabgpMemberIs(document, exabgpKeyOpen, exabgpKeyType):
			events.open = event
		case exabgpMemberIs(document, eventUpdate, exabgpKeyType):
			events.keepUpdate(event)
		}
	}
	return events, nil
}

// keepUpdate files one UPDATE event. An End-of-RIB is its own message, and it
// announces nothing.
func (e *base64Events) keepUpdate(event *base64Event) {
	if _, found := exabgpMember(event.document, exabgpKeyNeighbor, fieldMessage, exabgpKeyEOR); found {
		e.eor = event
		return
	}
	if _, found := exabgpMember(event.document, exabgpUpdatePath(fieldAnnounce, exabgpFamilyIPv4)...); found {
		e.ipv4 = event
	}
	if _, found := exabgpMember(event.document, exabgpUpdatePath(fieldAnnounce, exabgpFamilyIPv6)...); found {
		e.ipv6 = event
	}
}

// exabgpUpdatePath answers the path of a member inside the UPDATE of an event.
func exabgpUpdatePath(names ...string) []string {
	return append([]string{exabgpKeyNeighbor, fieldMessage, eventUpdate}, names...)
}

// judgeBase64Events checks what both JSON forms must say.
func judgeBase64Events(lines []string) (base64Events, error) {
	events, err := collectBase64Events(lines)
	if err != nil {
		return base64Events{}, err
	}
	for _, kind := range []struct {
		name  string
		event *base64Event
	}{
		{"state up event", events.up},
		{"open event", events.open},
		{"IPv4 unicast UPDATE", events.ipv4},
		{"IPv6 unicast UPDATE", events.ipv6},
		{"IPv4 End-of-RIB", events.eor},
	} {
		if kind.event == nil {
			return base64Events{}, fmt.Errorf("no %s", kind.name)
		}
	}
	if !strings.HasPrefix(events.ipv4.line, "{ ") {
		return base64Events{}, errors.New("the IPv4 UPDATE does not open with ExaBGP's `{ `")
	}
	if !strings.HasSuffix(events.ipv4.line, " }") {
		return base64Events{}, errors.New("the IPv4 UPDATE does not close with ExaBGP's ` }`")
	}
	if _, found := exabgpMember(events.ipv4.document, exabgpKeyNeighbor, "negotiated"); !found {
		return base64Events{}, errors.New("the IPv4 UPDATE carries no negotiated block")
	}
	for _, kind := range []struct {
		name   string
		event  *base64Event
		checks []exabgpMemberCheck
	}{
		{"the open event", events.open, []exabgpMemberCheck{
			{"65002", []string{exabgpKeyNeighbor, exabgpKeyOpen, exabgpKeyASN}},
			{`"192.0.2.1"`, []string{exabgpKeyNeighbor, exabgpKeyOpen, "router_id"}},
		}},
		{"the IPv4 UPDATE", events.ipv4, []exabgpMemberCheck{
			{`{"element": "as-sequence", "value": [65002, 65100]}`, exabgpUpdatePath(exabgpKeyAttribute, fieldASPath, "0")},
			{`"igp"`, exabgpUpdatePath(exabgpKeyAttribute, pipeOrigin)},
			{`[{"nlri": "10.10.0.0/24", "path-information": "0.0.0.7"}]`, exabgpUpdatePath(fieldAnnounce, exabgpFamilyIPv4, addrTestNet1First)},
		}},
		{"the IPv6 UPDATE", events.ipv6, []exabgpMemberCheck{
			{`{"element": "as-sequence", "value": [65002]}`, exabgpUpdatePath(exabgpKeyAttribute, fieldASPath, "0")},
			{`[{"nlri": "2001:db8:1::/48", "path-information": "0.0.0.9"}]`, exabgpUpdatePath(fieldAnnounce, exabgpFamilyIPv6, "2001:db8::1")},
		}},
		{"the End-of-RIB", events.eor, []exabgpMemberCheck{
			{`{"afi": "ipv4", "safi": "unicast"}`, []string{exabgpKeyNeighbor, fieldMessage, exabgpKeyEOR}},
		}},
	} {
		if err := requireExaBGPMembers(kind.event.document, kind.checks); err != nil {
			return base64Events{}, fmt.Errorf("%s: %w", kind.name, err)
		}
	}
	return events, nil
}

// judgeBase64Parsed checks the parsed form, which carries no packet.
func judgeBase64Parsed(lines []string) error {
	events, err := judgeBase64Events(lines)
	if err != nil {
		return err
	}
	for _, event := range []*base64Event{events.open, events.ipv4, events.ipv6, events.eor} {
		for _, name := range []string{base64KeyHeader, base64KeyBody} {
			if _, found := exabgpMember(event.document, name); found {
				return fmt.Errorf("a parsed event carries a %s: %s", name, event.line)
			}
		}
	}
	return nil
}

// judgeBase64Consolidated checks the consolidated form: the same events, each
// with the octets of its packet. The OPEN is the test peer's own, so only its
// type and the presence of a body are known here.
func judgeBase64Consolidated(lines []string) error {
	events, err := judgeBase64Events(lines)
	if err != nil {
		return err
	}
	header, err := base64Text(events.open, base64KeyHeader)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(header, base64PacketMarker) {
		return fmt.Errorf("the OPEN header %q does not start with the marker", header)
	}
	if !strings.HasSuffix(header, base64OpenType) {
		return fmt.Errorf("the OPEN header %q is not of type %s", header, base64OpenType)
	}
	body, err := base64Text(events.open, base64KeyBody)
	if err != nil {
		return err
	}
	octets, isHex := strings.CutPrefix(body, "0x")
	if !isHex {
		return fmt.Errorf("the OPEN body %q is no hexadecimal text", body)
	}
	if octets == "" {
		return errors.New("the OPEN body is empty")
	}
	for _, want := range []struct {
		event        *base64Event
		header, body string
	}{
		{events.ipv4, base64IPv4Header, base64IPv4Body},
		{events.ipv6, base64IPv6Header, base64IPv6Body},
		{events.eor, base64EORHeader, base64EORBody},
	} {
		if !exabgpMemberIs(want.event.document, want.header, base64KeyHeader) {
			return fmt.Errorf("want the header %s in %s", want.header, want.event.line)
		}
		if !exabgpMemberIs(want.event.document, want.body, base64KeyBody) {
			return fmt.Errorf("want the body %s in %s", want.body, want.event.line)
		}
	}
	return nil
}

// base64Text answers a top-level text member of an event.
func base64Text(event *base64Event, name string) (string, error) {
	value, found := exabgpMember(event.document, name)
	if !found {
		return "", fmt.Errorf("no %s in %s", name, event.line)
	}
	text, isText := value.(string)
	if !isText {
		return "", fmt.Errorf("the %s is no text in %s", name, event.line)
	}
	return text, nil
}

// judgeBase64Text checks the text form: each wanted line whole, and one start
// and one end line for each UPDATE.
func judgeBase64Text(lines []string) error {
	for _, want := range base64TextLines {
		if !slices.Contains(lines, want) {
			return fmt.Errorf("no line %q", want)
		}
	}
	opened := slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, base64TextOpen) })
	if !opened {
		return fmt.Errorf("no line that starts with %q", base64TextOpen)
	}
	for _, want := range []string{base64TextUpdateStart, base64TextUpdateEnd} {
		count := 0
		for _, line := range lines {
			if line == want {
				count++
			}
		}
		if count != base64TextUpdates {
			return fmt.Errorf("%d lines %q, want %d", count, want, base64TextUpdates)
		}
	}
	return nil
}
