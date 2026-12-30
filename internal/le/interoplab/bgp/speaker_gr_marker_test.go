// Design: docs/architecture/testing/interop.md -- the source and the sink of the restart marker scenarios.
// Related: speaker_gr_marker.go -- both speakers.
package bgp

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// grMarkerTestPair answers two ends of one loopback TCP connection.
func grMarkerTestPair(t *testing.T) (speaker, router net.Conn) {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close() //nolint:errcheck // the test owns the socket
	speaker, err = (&net.Dialer{}).DialContext(t.Context(), "tcp4", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	router, err = listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = speaker.Close()
		_ = router.Close()
	})
	return speaker, router
}

// grMarkerTestEstablish plays the router side of the OPEN exchange, and answers the
// body of the speaker's OPEN.
func grMarkerTestEstablish(t *testing.T, router net.Conn, deadline time.Time) []byte {
	t.Helper()
	if _, err := router.Write(append(grMarkerTestOpen(0x01, 0x2c, 0, 1, 1, 0), speakerKeepalive()...)); err != nil {
		t.Fatal(err)
	}
	kind, body := grMarkerTestRead(t, router, deadline)
	if kind != bgpOpen {
		t.Fatalf("the speaker starts with a message of type %d, want its OPEN", kind)
	}
	return body
}

func grMarkerTestRead(t *testing.T, router net.Conn, deadline time.Time) (byte, []byte) {
	t.Helper()
	for time.Now().Before(deadline) {
		kind, body, idle, err := readSpeakerMessage(router, deadline)
		if err != nil {
			t.Fatal(err)
		}
		if !idle {
			return kind, body
		}
	}
	t.Fatal("the speaker sent nothing more")
	return 0, nil
}

// grMarkerTestTableOf reads UPDATEs until the End-of-RIB and answers their prefixes.
func grMarkerTestTableOf(t *testing.T, router net.Conn, deadline time.Time) map[netip.Prefix]bool {
	t.Helper()
	got := make(map[netip.Prefix]bool)
	for {
		kind, body := grMarkerTestRead(t, router, deadline)
		if kind != bgpUpdate {
			continue
		}
		if grMarkerIsEOR(body) {
			return got
		}
		update, err := parsedEmptyMPUpdate(body)
		if err != nil {
			t.Fatal(err)
		}
		prefixes, err := grMarkerSection(update.nlri)
		if err != nil {
			t.Fatal(err)
		}
		for _, prefix := range prefixes {
			got[prefix] = true
		}
	}
}

// TestGRMarkerSourceSessions runs two sessions of the source over loopback TCP.
// VALIDATES: the source announces 3,000 prefixes and then its End-of-RIB. After SIGUSR2
// the next session has one prefix less, and SIGUSR1 adds the fence to a running session.
// Its OPEN lists IPv4 unicast in code 64 with both bits clear.
// PREVENTS: a source that Ze does not wait for, and a dropped prefix that Ze would
// withdraw itself because it left during a session.
func TestGRMarkerSourceSessions(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	orders := make(chan os.Signal, 2)
	source := &grMarkerSource{options: speakerOptions{asn: 65004, routerID: "172.30.0.10"}, orders: orders}
	dropped := grMarkerTable(true)
	if len(dropped) != grMarkerPrefixes-1 {
		t.Fatalf("the table without the dropped prefix has %d prefixes, want %d", len(dropped), grMarkerPrefixes-1)
	}
	if slices.Contains(dropped, grMarkerPrefix(grMarkerDroppedIndex)) {
		t.Fatal("the dropped prefix is still in the table")
	}

	session := func(want []netip.Prefix, after func(net.Conn)) {
		connection, router := grMarkerTestPair(t)
		ended := make(chan error, 1)
		go func() { ended <- source.session(ctx, connection) }()
		flags, err := grMarkerOpenFlags(grMarkerTestEstablish(t, router, deadline))
		if err != nil {
			t.Fatal(err)
		}
		if flags != (grMarkerRestartFlags{}) {
			t.Fatalf("the OPEN of the source has %+v, want both bits clear", flags)
		}
		if err := requireGRMarkerPrefixes("the source announced", grMarkerTestTableOf(t, router, deadline), want); err != nil {
			t.Fatal(err)
		}
		after(router)
		if err := router.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-ended; err == nil {
			t.Fatal("the source does not say why its session ended")
		}
	}
	session(grMarkerTable(false), func(net.Conn) {})
	orders <- syscall.SIGUSR2
	session(dropped, func(router net.Conn) {
		orders <- syscall.SIGUSR1
		for {
			kind, body := grMarkerTestRead(t, router, deadline)
			if kind != bgpUpdate {
				continue
			}
			lines, err := grMarkerSinkLines(body)
			if err != nil {
				t.Fatal(err)
			}
			if lines != "announce 10.80.0.0/24 65004\n" {
				t.Fatalf("the source sent %q after SIGUSR1, want the fence", lines)
			}
			return
		}
	})
}

// TestGRMarkerSinkSession runs one session of the sink over loopback TCP.
// VALIDATES: the sink records its session, and each event in the order of the wire.
// PREVENTS: a record that says nothing of a withdrawal, and a sink that would accept a
// second session after the first one was lost.
func TestGRMarkerSinkSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	connection, router := grMarkerTestPair(t)
	var record bytes.Buffer
	type outcome struct {
		established bool
		err         error
	}
	ended := make(chan outcome, 1)
	go func() {
		established, err := grMarkerSinkSession(ctx, speakerOptions{asn: 65006, routerID: "172.30.0.11"}, connection, &record)
		ended <- outcome{established, err}
	}()
	grMarkerTestEstablish(t, router, deadline)
	grMarkerTestTableOf(t, router, deadline) // the End-of-RIB of the sink, which is up now
	frames := slices.Concat(grMarkerTestAnnounce(grMarkerPrefix(0), grMarkerPrefix(1)), speakerEOR(),
		speakerMessage(bgpUpdate, []byte{0, 4, 24, 10, 64, 1, 0, 0}))
	if _, err := router.Write(frames); err != nil {
		t.Fatal(err)
	}
	if err := router.Close(); err != nil {
		t.Fatal(err)
	}
	got := <-ended
	if !got.established {
		t.Fatalf("the sink had no session: %v", got.err)
	}
	if got.err == nil {
		t.Fatal("the sink does not say why its session ended")
	}
	const want = "established\nannounce 10.64.0.0/24 65001\nannounce 10.64.1.0/24 65001\nend-of-rib\nwithdraw 10.64.1.0/24\n"
	if record.String() != want {
		t.Fatalf("the sink recorded %q, want %q", record.String(), want)
	}
}

// TestGRMarkerSinkRefusesWhatItCannotRecord feeds the sink UPDATEs it has no line for.
// VALIDATES: an UPDATE that the sink cannot read ends the run with an error.
// PREVENTS: an event that is left out of the record in silence.
func TestGRMarkerSinkRefusesWhatItCannotRecord(t *testing.T) {
	for name, body := range map[string][]byte{
		"no AS_PATH":         {0, 0, 0, 0, 24, 10, 64, 0},
		"a truncated prefix": {0, 0, 0, 0, 24, 10},
		"a prefix too long":  {0, 2, 33, 10, 0, 0},
		"an AS_SET":          {0, 0, 0, 9, 0x40, 2, 6, 1, 1, 0, 0, 0xfd, 0xec, 24, 10, 64, 0},
		"a short body":       {0, 0},
	} {
		if lines, err := grMarkerSinkLines(body); err == nil {
			t.Errorf("%s: recorded %q", name, strings.TrimSpace(lines))
		}
	}
}
