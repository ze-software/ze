package fixture

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
)

// TestEndOfRIBTableReader covers the verdicts of the neighbor that reads the table.
//
// VALIDATES: a table of three prefixes, one End-of-RIB and a later prefix pass, and a
// prefix that is announced again does not count twice.
// PREVENTS: a functional test that stays green when the End-of-RIB comes before the last
// prefix, comes twice or never comes. Method: a TCP
// connection carries the UPDATEs of each case.
func TestEndOfRIBTableReader(t *testing.T) {
	t.Parallel()
	prefix := func(last byte) []byte { return []byte{24, 10, 240, last} }
	fence := []byte{24, 10, 254, 11}
	announce := func(nlri []byte) *message.Update {
		return &message.Update{PathAttributes: []byte{0x40, 1, 1, 0}, NLRI: nlri}
	}
	withdraw := func(nlri []byte) *message.Update { return &message.Update{WithdrawnRoutes: nlri} }
	marker := &message.Update{}

	for _, test := range []struct {
		name    string
		updates []*message.Update
		refusal string // empty when the reader accepts the updates
	}{
		{
			name:    "the marker follows the table",
			updates: []*message.Update{announce(prefix(0)), announce(prefix(0)), announce(prefix(1)), announce(prefix(2)), marker, announce(fence)},
		},
		{
			name:    "the marker comes before the last prefix",
			updates: []*message.Update{announce(prefix(0)), announce(prefix(1)), marker, announce(prefix(2))},
			refusal: "after 2 of 3 prefixes",
		},
		{
			name:    "a withdrawn prefix is missing",
			updates: []*message.Update{announce(prefix(0)), announce(prefix(1)), withdraw(prefix(0)), announce(prefix(2)), marker},
			refusal: "after 2 of 3 prefixes",
		},
		{
			name:    "two markers",
			updates: []*message.Update{announce(prefix(0)), announce(prefix(1)), announce(prefix(2)), marker, marker},
			refusal: "a second End-of-RIB",
		},
		{
			name:    "no marker",
			updates: []*message.Update{announce(prefix(0)), announce(prefix(1)), announce(prefix(2))},
			refusal: "no End-of-RIB followed the table",
		},
		{
			name:    "a prefix that nobody sent",
			updates: []*message.Update{announce(prefix(9))},
			refusal: "which the first neighbor did not send",
		},
		{
			name:    "a prefix that is cut short",
			updates: []*message.Update{announce([]byte{24, 10})},
			refusal: "truncated prefix",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ze, neighbor := eorTableTestSession(t)
			defer neighbor.Close() //nolint:errcheck // both ends belong to this test
			go func() {
				defer ze.Close() //nolint:errcheck // both ends belong to this test
				for _, update := range test.updates {
					if _, err := ze.Write(message.PackTo(update, nil)); err != nil {
						return // The reader refused an earlier UPDATE and closed.
					}
				}
			}()

			reader := &eorTableReader{conn: neighbor, seen: make(map[string]bool),
				want: map[string]bool{string(prefix(0)): true, string(prefix(1)): true, string(prefix(2)): true}}
			err := reader.readPrefixes(3)
			if err == nil {
				err = reader.readMarker()
			}
			if err == nil {
				reader.want[string(fence)] = true
				err = reader.readFence(fence)
			}
			if test.refusal == "" {
				if err != nil {
					t.Fatalf("the reader refused a correct session: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("the reader accepted the session, want a refusal with %q", test.refusal)
			}
			if !strings.Contains(err.Error(), test.refusal) {
				t.Errorf("the reader refused with %q, want %q", err, test.refusal)
			}
		})
	}
}

// TestEndOfRIBTablePages covers how the first neighbor sends the table to a daemon that
// has to select it page by page.
//
// VALIDATES: the wait after each page is asked for exactly the prefixes sent so far, no
// later page leaves before it returns, and the pages hold the whole table.
// PREVENTS: a forked bgp-rib that gets the table at once and misses its delivery limit,
// and a table that lost a page. Method: the other end reads all the time, because a page
// is larger than the buffers of a connection can be. Each wait takes the UPDATEs that it
// expects and requires that no other one arrives.
func TestEndOfRIBTablePages(t *testing.T) {
	t.Parallel()
	first, ze := eorTableTestSession(t)
	defer first.Close() //nolint:errcheck // both ends belong to this test
	defer ze.Close()    //nolint:errcheck // both ends belong to this test

	want, _ := eorTableUpdates()
	if len(want) != eorTablePrefixes {
		t.Fatalf("the table has %d different prefixes, want %d", len(want), eorTablePrefixes)
	}
	reader := &eorTableReader{conn: ze, want: want, seen: make(map[string]bool)}
	arrived := make(chan struct{}, 2*eorTablePrefixes) // The reader never waits for this test.
	go func() {
		defer close(arrived)
		for {
			if _, err := reader.next(); err != nil {
				return // The test closed the connection, or the count below is short.
			}
			arrived <- struct{}{}
		}
	}()

	var counts []int
	taken := 0
	table, err := eorTableAnnounceSelected(first, func(count int) error {
		counts = append(counts, count)
		for ; taken < count; taken++ {
			if _, open := <-arrived; !open {
				return fmt.Errorf("the connection ended after %d UPDATEs, want %d", taken, count)
			}
		}
		select {
		case <-arrived:
			return fmt.Errorf("more than %d UPDATEs left before the wait returned", count)
		case <-time.After(20 * time.Millisecond):
			return nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(table) != eorTablePrefixes {
		t.Errorf("the first neighbor answers %d prefixes, want %d", len(table), eorTablePrefixes)
	}
	var wantCounts []int
	for count := eorTablePage; count <= eorTablePrefixes; count += eorTablePage {
		wantCounts = append(wantCounts, count)
	}
	if !slices.Equal(counts, wantCounts) {
		t.Errorf("the waits asked for %v prefixes, want %v", counts, wantCounts)
	}

	refused := errors.New("not selected")
	if _, err := eorTableAnnounceSelected(first, func(int) error { return refused }); !errors.Is(err, refused) {
		t.Errorf("a wait that failed ended with %v, want %v", err, refused)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	for range arrived { // Until the reader is done, so that reader.seen is complete.
	}
	if len(reader.seen) != eorTablePrefixes {
		t.Errorf("%d different prefixes arrived, want %d", len(reader.seen), eorTablePrefixes)
	}
}

// TestEndOfRIBTableStall covers which answer of `request quiesce` proves that Ze waited
// for the neighbor that stopped reading.
//
// VALIDATES: a timeout that names the neighbor is a proof, beside another failure too.
// PREVENTS: an early End-of-RIB that stays unseen, because the quiesce failed at once for
// a plugin that had missed an event and the neighbor read on.
func TestEndOfRIBTableStall(t *testing.T) {
	t.Parallel()
	const missed = "plugin-event-delivery: plugin bgp-rib: event application failed: context deadline exceeded"
	for _, test := range []struct {
		name    string
		answer  error
		refusal string // empty when the answer is a proof
	}{
		{name: "the neighbor is owed routes", answer: errors.New(eorTableQuiesceFailed + ": bgp-peer-sync\n" + eorTableWaitingFor + eorTableRIB + ")")},
		{name: "a plugin missed an event too", answer: errors.New(eorTableQuiesceFailed + ": bgp-peer-sync, plugin-event-delivery\n" + eorTableWaitingFor + eorTableRIB + ")\n" + missed)},
		{name: "a plugin missed an event", answer: errors.New(eorTableQuiesceFailed + ": plugin-event-delivery\n" + missed), refusal: "did not wait for the second neighbor"},
		{name: "another neighbor is owed routes", answer: errors.New(eorTableQuiesceFailed + ": bgp-peer-sync\npeer " + roleIncomingSource + ": " + eorTableOwnRoutesOwed), refusal: "did not wait for the second neighbor"},
		{name: "the quiesce ended", refusal: "fits into the buffers"},
		{name: "the command failed", answer: errors.New("connection refused"), refusal: "connection refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			answer, err := (&eorTableReader{}).stalled(test.answer)
			if test.refusal != "" {
				if err == nil {
					t.Fatalf("the stop was accepted, want a refusal with %q", test.refusal)
				}
				if !strings.Contains(err.Error(), test.refusal) {
					t.Errorf("the stop was refused with %q, want %q", err, test.refusal)
				}
				return
			}
			if err != nil {
				t.Fatalf("the stop was refused: %v", err)
			}
			if answer != test.answer.Error() {
				t.Errorf("the stop answers %q, want %q", answer, test.answer)
			}
		})
	}
}

// eorTableTestSession answers the two ends of a loopback TCP connection. A net.Pipe does
// not do: once its writer closed, it refuses the deadline that the reader sets, so the
// verdict on the last UPDATE would depend on which end is faster.
func eorTableTestSession(t *testing.T) (ze, neighbor net.Conn) {
	t.Helper()
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close() //nolint:errcheck // the listener serves this one connection
	var dialer net.Dialer
	neighbor, err = dialer.DialContext(t.Context(), "tcp4", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	ze, err = listener.Accept()
	if err != nil {
		neighbor.Close() //nolint:errcheck,gosec // the test already fails
		t.Fatal(err)
	}
	return ze, neighbor
}

// TestEndOfRIBTableIsNotPacked covers the size of the table on the wire.
//
// VALIDATES: no two UPDATEs of the table have equal path attributes.
// PREVENTS: a relayed table whose rest fits into the buffers of the connection, so that
// the order of the End-of-RIB cannot be judged.
// MUTATION: in eorTableUpdates, append eorTableCommunities without index.
func TestEndOfRIBTableIsNotPacked(t *testing.T) {
	t.Parallel()
	_, updates := eorTableUpdates()
	seen := make(map[string]bool, len(updates))
	for index, packed := range updates {
		update, err := message.UnpackUpdate(packed[message.HeaderLen:])
		if err != nil {
			t.Fatal(err)
		}
		attrs := string(update.PathAttributes)
		if seen[attrs] {
			t.Fatalf("UPDATE %d has the attributes of an earlier one", index)
		}
		seen[attrs] = true
	}
}

// TestEndOfRIBTableOwed covers the state that the sender has to be in while the second
// neighbor does not read.
//
// VALIDATES: ze waits for the report of the sender of the scene.
// PREVENTS: a relay test that is green because ze waits for bgp-rib, and one that judges
// the order of the marker when nothing was owed.
// MUTATION: compare with eorTableNotReported alone in owed.
func TestEndOfRIBTableOwed(t *testing.T) {
	t.Parallel()
	const reported = eorTableNeighborOwed + "forwarded routes are still queued for it"
	for _, test := range []struct {
		name, owner, answer string
		judged              bool
	}{
		{name: "bgp-rib not reported", owner: eorTableRIB, answer: eorTableWaitingFor + eorTableRIB + ")", judged: true},
		{name: "bgp-rib reported", owner: eorTableRIB, answer: reported},
		{name: "relay not reported", owner: eorTableRouteServer, answer: eorTableWaitingFor + eorTableRouteServer + ")", judged: true},
		{name: "relay reported", owner: eorTableRouteServer, answer: reported},
		{name: "waits for another plugin", owner: eorTableRouteServer, answer: eorTableWaitingFor + eorTableRIB + ")"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			scene := eorTableScene{sender: test.name, owner: test.owner}
			if err := scene.owed(test.answer); (err == nil) != test.judged {
				t.Errorf("owed answers %v, want judged %t", err, test.judged)
			}
		})
	}
}
