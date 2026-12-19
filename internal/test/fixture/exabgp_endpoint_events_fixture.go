// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_endpoint_events.go -- the registration of this check
// Related: exabgp_document.go -- how a member of an event is read

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	endpointEventsUsage  = "usage: exabgp/endpoint-events <events> <ack> <other-ack> <other-extra>"
	endpointEventsPrefix = "10.10.0.0/24"
	// endpointEventsShutdown is the line the wrapper writes when ze stops. It is
	// no event of a peer.
	endpointEventsShutdown = "shutdown"
)

// endpointEventsDriver implements `le test fixture exabgp/endpoint-events`.
//
// events holds what the first script read before it wrote a command, and MUST be
// the one UPDATE of its peer. Each ack file holds the first line that script
// read after its command: anything but done is an event that should not have
// reached it. otherExtra holds what the second script read afterwards.
func endpointEventsDriver(_ context.Context, args []string) error {
	if len(args) != 4 {
		return errors.New(endpointEventsUsage)
	}
	events, err := readExaBGPLines(args[0])
	if err != nil {
		return err
	}
	if err := judgeEndpointEvent(events); err != nil {
		return fmt.Errorf("%s: %w", args[0], err)
	}
	for _, path := range args[1:3] {
		lines, err := readExaBGPLines(path)
		if err != nil {
			return err
		}
		if err := judgeNeighborDone(lines); err != nil {
			return fmt.Errorf("%s: %w, it holds %q", path, err, lines)
		}
	}
	extra, err := readExaBGPLines(args[3])
	// The script creates this file after the marker the .ci waits for, so a
	// daemon that stopped it at once left none. No file is no event.
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := judgeEndpointExtra(extra); err != nil {
		return fmt.Errorf("%s: %w", args[3], err)
	}
	var tb textbuf.Buffer
	return tb.Str("OK: p1 received peerA UPDATE JSON with segmented AS_PATH; p2 received no events; both acks done\n").StdOut()
}

// judgeEndpointEvent checks the one event: an UPDATE with the peer's prefix and
// its AS_PATH in ExaBGP's segmented form.
func judgeEndpointEvent(lines []string) error {
	if len(lines) != 1 {
		return fmt.Errorf("%d lines, want one event: %q", len(lines), lines)
	}
	event, err := decodeExaBGPLine(lines[0])
	if err != nil {
		return err
	}
	if err := requireExaBGPMembers(event, []exabgpMemberCheck{
		{`"update"`, []string{exabgpKeyType}},
		{`"as-sequence"`, exabgpUpdatePath(exabgpKeyAttribute, fieldASPath, "0", "element")},
		{"[65002, 65100]", exabgpUpdatePath(exabgpKeyAttribute, fieldASPath, "0", fieldValue)},
	}); err != nil {
		return err
	}
	if !strings.Contains(lines[0], endpointEventsPrefix) {
		return fmt.Errorf("the update lacks %s: %s", endpointEventsPrefix, lines[0])
	}
	return nil
}

// judgeEndpointExtra refuses any line but the wrapper's own shutdown.
func judgeEndpointExtra(lines []string) error {
	for _, line := range lines {
		text := strings.TrimSpace(line)
		if text == "" {
			continue
		}
		word, _, _ := strings.Cut(text, " ")
		if word != endpointEventsShutdown {
			return fmt.Errorf("the script read an event of a peer it receives nothing from: %q", line)
		}
	}
	return nil
}
