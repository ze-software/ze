// VALIDATES: MRT record gating — New() precomputes the peer set and direction
// filter from config, and shouldRecord honors direction (received/sent/both)
// and peer-filter membership.
// PREVENTS: MRT dumps capturing the wrong direction or peers the operator
// explicitly excluded (or dropping peers they wanted).
package mrt

import (
	"bytes"
	"net/netip"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/pkg/plugin/rpc"

	"github.com/ze-software/ze/internal/component/plugin"
	mrtfmt "github.com/ze-software/ze/internal/mrt"
)

func peerAt(addr string) *plugin.PeerInfo {
	return &plugin.PeerInfo{Address: netip.MustParseAddr(addr)}
}

func TestShouldRecordBothDirectionsNoFilter(t *testing.T) {
	c := New(Config{}, nil)
	p := peerAt("10.0.0.1")
	if !c.shouldRecord(p, true) || !c.shouldRecord(p, false) {
		t.Error("default config should record both sent and received")
	}
}

func TestShouldRecordReceivedOnly(t *testing.T) {
	c := New(Config{Direction: "received"}, nil)
	p := peerAt("10.0.0.1")
	if c.shouldRecord(p, true) {
		t.Error("received-only recorded a sent message")
	}
	if !c.shouldRecord(p, false) {
		t.Error("received-only dropped a received message")
	}
}

func TestShouldRecordSentOnly(t *testing.T) {
	c := New(Config{Direction: "sent"}, nil)
	p := peerAt("10.0.0.1")
	if !c.shouldRecord(p, true) {
		t.Error("sent-only dropped a sent message")
	}
	if c.shouldRecord(p, false) {
		t.Error("sent-only recorded a received message")
	}
}

func TestShouldRecordPeerFilter(t *testing.T) {
	c := New(Config{PeerFilter: []string{"10.0.0.1", "2001:db8::1"}}, nil)
	if !c.shouldRecord(peerAt("10.0.0.1"), false) {
		t.Error("filtered-in IPv4 peer dropped")
	}
	if !c.shouldRecord(peerAt("2001:db8::1"), false) {
		t.Error("filtered-in IPv6 peer dropped")
	}
	if c.shouldRecord(peerAt("10.0.0.99"), false) {
		t.Error("peer outside the filter was recorded")
	}
}

func TestShouldRecordDirectionAndPeerCombined(t *testing.T) {
	c := New(Config{Direction: "received", PeerFilter: []string{"10.0.0.1"}}, nil)
	// Right peer, wrong direction → dropped.
	if c.shouldRecord(peerAt("10.0.0.1"), true) {
		t.Error("combined filter recorded a sent message from the allowed peer")
	}
	// Right peer, right direction → kept.
	if !c.shouldRecord(peerAt("10.0.0.1"), false) {
		t.Error("combined filter dropped an allowed received message")
	}
	// Wrong peer, right direction → dropped.
	if c.shouldRecord(peerAt("10.0.0.2"), false) {
		t.Error("combined filter recorded a disallowed peer")
	}
}

func TestOneBGPMessagePerBGP4MPRecord(t *testing.T) {
	// RFC requirement: RFC6396-4.4.2-2 positive -- a BGP4MP_MESSAGE record encapsulates
	// exactly one complete original BGP message [SHALL]. Three consecutive calls
	// (KEEPALIVE, differently sized UPDATE, KEEPALIVE) become exactly three
	// records with byte-identical payloads and exact independent length boundaries.
	c := New(Config{}, nil)
	path := filepath.Join(t.TempDir(), "all.mrt")
	c.allMsgs = newAsyncWriter(mrtfmt.NewWriter(path), c.logger)

	peer := &plugin.PeerInfo{
		Address:      netip.MustParseAddr("192.0.2.1"),
		LocalAddress: netip.MustParseAddr("192.0.2.2"),
		PeerAS:       rpc.RemoteASOf(65001),
		LocalAS:      65002,
	}
	// A single well-formed 19-byte BGP KEEPALIVE: 16-byte marker + length 19 + type 4.
	bgpMsg := []byte{
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0x00, 0x13, 0x04,
	}
	update := append(bytes.Clone(bgpMsg[:16]), 0, 27, 2, 0, 0, 0, 0, 24, 10, 0, 0)
	c.OnBGPMessage(peer, msgtype.TypeKEEPALIVE, false, bgpMsg)
	c.OnBGPMessage(peer, msgtype.TypeUPDATE, false, update)
	c.OnBGPMessage(peer, msgtype.TypeKEEPALIVE, false, bgpMsg)
	if err := c.allMsgs.Close(); err != nil {
		t.Fatalf("close all writer: %v", err)
	}

	var messages [][]byte
	h := &mrtfmt.Handler{
		OnMessage: func(_ mrtfmt.Header, _ uint32, m *mrtfmt.MessageRecord) error {
			messages = append(messages, bytes.Clone(m.BGPMessage.Bytes))
			return nil
		},
	}
	if err := mrtfmt.ReadFile(path, h); err != nil {
		t.Fatalf("read back dump: %v", err)
	}

	if len(messages) != 3 {
		t.Fatalf("BGP4MP MESSAGE record count = %d, want exactly 3", len(messages))
	}
	for i, want := range [][]byte{bgpMsg, update, bgpMsg} {
		if !bytes.Equal(messages[i], want) {
			t.Errorf("record %d = % x, want exactly % x", i, messages[i], want)
		}
	}
}

// TestNewIgnoresMalformedPeerFilter proves a malformed entry in peer-filter is
// refused at ParseConfig and fails closed in New (recording zero peers rather
// than silently dropping the bad entry or opening the filter).
func TestNewIgnoresMalformedPeerFilter(t *testing.T) {
	if _, err := ParseConfig([]byte(`{"peer-filter":["not-an-ip","10.0.0.1"]}`)); err == nil {
		t.Fatal("ParseConfig accepted malformed peer-filter entry")
	}
	c := New(Config{PeerFilter: []string{"not-an-ip", "10.0.0.1"}}, nil)
	if c.shouldRecord(peerAt("10.0.0.1"), false) {
		t.Error("malformed peer-filter must fail closed rather than silently skipping the bad entry")
	}
	if c.shouldRecord(peerAt("10.0.0.2"), false) {
		t.Error("malformed peer-filter must not record non-members")
	}
}
