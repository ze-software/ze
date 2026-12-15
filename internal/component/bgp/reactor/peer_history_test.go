package reactor

import (
	"net/netip"
	"testing"
	"time"
)

func TestFSMHistoryAppendAndSnapshot(t *testing.T) {
	h := newFSMHistory()
	now := time.Now()

	h.append(FSMTransition{Timestamp: now, From: "IDLE", To: "CONNECT"})
	h.append(FSMTransition{Timestamp: now.Add(time.Second), From: "CONNECT", To: "OPENSENT"})
	h.append(FSMTransition{Timestamp: now.Add(2 * time.Second), From: "OPENSENT", To: "ESTABLISHED"})

	snap := h.snapshot()
	if len(snap) != 3 {
		t.Fatalf("count = %d, want 3", len(snap))
	}
	if snap[0].To != "ESTABLISHED" {
		t.Errorf("newest.To = %s, want ESTABLISHED", snap[0].To)
	}
	if snap[2].To != "CONNECT" {
		t.Errorf("oldest.To = %s, want CONNECT", snap[2].To)
	}
}

func TestFSMHistoryOverflow(t *testing.T) {
	h := newFSMHistory()
	for i := range peerHistoryCapacity + 5 {
		h.append(FSMTransition{From: "A", To: string(rune('a' + i%26))})
	}
	snap := h.snapshot()
	if len(snap) != peerHistoryCapacity {
		t.Fatalf("count = %d, want %d", len(snap), peerHistoryCapacity)
	}
}

func TestFSMHistoryEmpty(t *testing.T) {
	h := newFSMHistory()
	snap := h.snapshot()
	if snap == nil {
		t.Fatal("snapshot should be non-nil empty slice")
	}
	if len(snap) != 0 {
		t.Fatalf("count = %d, want 0", len(snap))
	}
}

func TestPeerFSMHistory(t *testing.T) {
	p := &Peer{history: newFSMHistory()}
	p.history.append(FSMTransition{From: "IDLE", To: "CONNECT"})
	p.history.append(FSMTransition{From: "CONNECT", To: "ESTABLISHED"})

	snap := p.fSMHistory()
	if len(snap) != 2 {
		t.Fatalf("count = %d, want 2", len(snap))
	}
	if snap[0].To != "ESTABLISHED" {
		t.Errorf("newest = %s, want ESTABLISHED", snap[0].To)
	}
}

func TestPeerFSMHistoryNil(t *testing.T) {
	p := &Peer{}
	snap := p.fSMHistory()
	if len(snap) != 0 {
		t.Fatalf("count = %d, want 0", len(snap))
	}
}

// TestPeerFSMHistoryKeyedByAddressAndPort configures two peers on one address
// with different ports and reads each one's FSM history.
//
// VALIDATES: Reactor.PeerFSMHistory answers each peer's own ring when two
// sessions share an address, because it is keyed by the peer's full identity,
// its address and port (PeerSettings.PeerKey), the key r.peers holds it under.
// PREVENTS: a lookup keyed by the address alone, which answered both callers
// with the ring of whichever same-address peer its walk met first, so one of
// the two peers showed the other's history in `show bgp peer | history`.
//
// MUTATION: make PeerFSMHistory walk r.peers and return the first peer whose
// Settings().Address equals key.Addr(); both lookups then answer the same
// peer, and one of the two reason assertions fails on every run.
func TestPeerFSMHistoryKeyedByAddressAndPort(t *testing.T) {
	r := New(&Config{})
	addr := netip.MustParseAddr("192.0.2.20")

	standard := NewPeerSettings(addr, 65000, 65001, 0x01020304)
	standard.Port = DefaultBGPPort
	custom := NewPeerSettings(addr, 65000, 65002, 0x01020304)
	custom.Port = 1179
	if err := r.AddPeer(standard); err != nil {
		t.Fatalf("add port-179 peer: %v", err)
	}
	if err := r.AddPeer(custom); err != nil {
		t.Fatalf("add port-1179 peer: %v", err)
	}

	r.mu.RLock()
	standardPeer := r.peers[standard.PeerKey()]
	customPeer := r.peers[custom.PeerKey()]
	r.mu.RUnlock()
	if standardPeer == nil || customPeer == nil {
		t.Fatalf("each peer must be stored under its own address:port key: 179=%v 1179=%v", standardPeer, customPeer)
	}
	if standardPeer == customPeer {
		t.Fatal("two ports on one address must be two peers")
	}

	standardPeer.history.append(FSMTransition{From: "IDLE", To: "CONNECT", Reason: "standard-port session"})
	customPeer.history.append(FSMTransition{From: "IDLE", To: "ACTIVE", Reason: "custom-port session"})
	customPeer.history.append(FSMTransition{From: "ACTIVE", To: "IDLE", Reason: "custom-port retry"})

	standardHistory, ok := r.PeerFSMHistory(standard.PeerKey())
	if !ok {
		t.Fatal("the port-179 peer must be found by its address and port")
	}
	if len(standardHistory) != 1 {
		t.Fatalf("port-179 history count = %d, want its own 1: %+v", len(standardHistory), standardHistory)
	}
	if got := standardHistory[0]; got.Reason != "standard-port session" || got.From != "IDLE" || got.To != "CONNECT" {
		t.Errorf("port-179 transition = %+v, want IDLE->CONNECT \"standard-port session\"", got)
	}

	customHistory, ok := r.PeerFSMHistory(custom.PeerKey())
	if !ok {
		t.Fatal("the port-1179 peer must be found by its address and port")
	}
	if len(customHistory) != 2 {
		t.Fatalf("port-1179 history count = %d, want its own 2: %+v", len(customHistory), customHistory)
	}
	if customHistory[0].Reason != "custom-port retry" {
		t.Errorf("port-1179 newest reason = %q, want %q", customHistory[0].Reason, "custom-port retry")
	}
	if customHistory[1].Reason != "custom-port session" {
		t.Errorf("port-1179 oldest reason = %q, want %q", customHistory[1].Reason, "custom-port session")
	}

	// A port no peer is configured on names no peer, even on a shared address.
	missing, ok := r.PeerFSMHistory(netip.AddrPortFrom(addr, 2179))
	if ok {
		t.Errorf("an address:port no peer holds must be reported as not found, got %+v", missing)
	}
}
