// Design: docs/architecture/mpls/mpls-kernel.md -- targeted replay of label entries to one writer
package mplsfib

import (
	"encoding/json"
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/replay"
)

// syncBus delivers every Emit to the in-process subscribers synchronously, as
// the daemon's bus delivers to engine subscribers, so Apply's acknowledgement
// callback runs before Emit returns.
type syncBus struct {
	mu   sync.Mutex
	subs map[string][]func(any)
}

func (b *syncBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	handlers := append([]func(any){}, b.subs[namespace+"/"+eventType]...)
	b.mu.Unlock()
	for _, handler := range handlers {
		handler(payload)
	}
	return 0, nil
}

func (b *syncBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = make(map[string][]func(any))
	}
	b.subs[namespace+"/"+eventType] = append(b.subs[namespace+"/"+eventType], handler)
	return func() {}
}

// testWriter is a label writer as fib-kernel and fib-vpp are: it consumes and
// acknowledges only the batches that address the token it holds.
type testWriter struct {
	held     uint64
	consumed int
	refusal  error
}

func (w *testWriter) handle(batch *EntryBatch) {
	if !batch.Addresses(w.held) {
		return
	}
	w.consumed++
	batch.Acknowledge(w.refusal)
}

// TestApplyReplayTargetsOneWriter proves the replay answer reaches only the
// writer that asked, while an incremental batch reaches every writer.
//
// VALIDATES: AC-25 -- a batch carrying a token is consumed and acknowledged
// only by the writer holding it; a writer holding another token (or none, as
// fib-kernel) neither consumes nor acknowledges it.
// METHOD: two writers on one synchronous bus; Apply, then ApplyReplay with
// each writer's token, then a token nobody holds.
func TestApplyReplayTargetsOneWriter(t *testing.T) {
	bus := &syncBus{}
	kernel := &testWriter{}
	vpp := &testWriter{held: NewReplayToken()}
	t.Cleanup(EntryChange.Subscribe(bus, kernel.handle))
	t.Cleanup(EntryChange.Subscribe(bus, vpp.handle))
	entries := []Entry{{Action: ActionAdd, Op: OpPop, InLabel: 18000, Source: 2}}

	if err := Apply(bus, entries); err != nil {
		t.Fatalf("incremental Apply: %v", err)
	}
	if kernel.consumed != 1 || vpp.consumed != 1 {
		t.Fatalf("incremental batch consumed kernel=%d vpp=%d, want 1 and 1", kernel.consumed, vpp.consumed)
	}

	if err := ApplyReplay(bus, vpp.held, entries); err != nil {
		t.Fatalf("ApplyReplay to the asking writer: %v", err)
	}
	if kernel.consumed != 1 {
		t.Fatalf("kernel writer consumed a replay it did not ask for (consumed %d)", kernel.consumed)
	}
	if vpp.consumed != 2 {
		t.Fatalf("asking writer consumed %d batches, want 2", vpp.consumed)
	}

	vpp.refusal = errors.New("vpp refused")
	if err := ApplyReplay(bus, vpp.held, entries); !errors.Is(err, vpp.refusal) {
		t.Fatalf("ApplyReplay error = %v, want the asking writer's refusal", err)
	}

	stale := NewReplayToken()
	if err := ApplyReplay(bus, stale, entries); !errors.Is(err, errNoOwnerAcknowledgement) {
		t.Fatalf("ApplyReplay to a token no writer holds = %v, want errNoOwnerAcknowledgement", err)
	}
	if err := ApplyReplay(bus, 0, entries); err == nil {
		t.Fatal("ApplyReplay accepted the incremental token 0")
	}
}

// TestEntryBatchAddresses pins the three token cases of the shared replay
// vocabulary on the label batch.
func TestEntryBatchAddresses(t *testing.T) {
	held := NewReplayToken()
	cases := []struct {
		name     string
		replayID uint64
		token    uint64
		want     bool
	}{
		{"incremental reaches a writer with no request", 0, 0, true},
		{"incremental reaches a writer with a request", 0, held, true},
		{"broadcast reaches every writer", replay.Broadcast, 0, true},
		{"targeted reaches its writer", held, held, true},
		{"targeted skips a writer with no request", held, 0, false},
		{"targeted skips a writer with another request", held, held + 1, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			batch := &EntryBatch{ReplayID: c.replayID}
			if got := batch.Addresses(c.token); got != c.want {
				t.Fatalf("Addresses(%d) on ReplayID %d = %v, want %v", c.token, c.replayID, got, c.want)
			}
		})
	}
}

// TestReplayTokensAreDistinct proves the process-wide counter never hands
// out the incremental token, the broadcast token, or a token twice, also
// under concurrent writers.
//
// VALIDATES: AC-25 -- a fresh targeted token per writer open.
func TestReplayTokensAreDistinct(t *testing.T) {
	const writers, perWriter = 8, 64
	tokens := make(chan uint64, writers*perWriter)
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			for range perWriter {
				tokens <- NewReplayToken()
			}
		})
	}
	wg.Wait()
	close(tokens)

	seen := make(map[uint64]bool, writers*perWriter)
	for token := range tokens {
		if !replay.IsReplay(token) {
			t.Fatal("NewReplayToken returned the incremental token 0")
		}
		if token == replay.Broadcast {
			t.Fatal("NewReplayToken returned replay.Broadcast")
		}
		if seen[token] {
			t.Fatalf("NewReplayToken returned %d twice", token)
		}
		seen[token] = true
	}
	if len(seen) != writers*perWriter {
		t.Fatalf("got %d distinct tokens, want %d", len(seen), writers*perWriter)
	}
}

// TestReplayRequestHandle pins the wire identity of the request event.
func TestReplayRequestHandle(t *testing.T) {
	if ReplayRequest.Namespace() != Namespace || ReplayRequest.EventType() != "replay-request" {
		t.Fatalf("ReplayRequest is (%s, %s), want (%s, replay-request)",
			ReplayRequest.Namespace(), ReplayRequest.EventType(), Namespace)
	}
}

// TestWriterStoppedHandle pins the wire identity and signal delivery of
// (mpls-fib, writer-stopped).
//
// VALIDATES: AC-24 -- WriterStopped registers (mpls-fib, writer-stopped) as a
// no-payload signal and delivers synchronously to subscribers.
func TestWriterStoppedHandle(t *testing.T) {
	if WriterStopped.Namespace() != Namespace || WriterStopped.EventType() != EventWriterStopped {
		t.Fatalf("WriterStopped is (%s, %s), want (%s, %s)",
			WriterStopped.Namespace(), WriterStopped.EventType(), Namespace, EventWriterStopped)
	}
	bus := &syncBus{}
	calls := 0
	t.Cleanup(WriterStopped.Subscribe(bus, func() {
		calls++
	}))
	if _, err := WriterStopped.Emit(bus); err != nil {
		t.Fatalf("WriterStopped.Emit: %v", err)
	}
	if calls != 1 {
		t.Fatalf("WriterStopped calls = %d, want 1", calls)
	}
}

// TestLabelBindingJSONAndEventRegistration verifies JSON round-trip and bus
// registration for (mpls-fib, label-binding) and
// (mpls-fib, binding-replay-request).
//
// VALIDATES: AC-2, AC-9 -- LabelBindingBatch (add, withdraw, withdraw-peer)
// and BindingReplayRequest round-trip cleanly through JSON, register under the
// mpls-fib namespace as non-signal typed events and valid bus messages, and
// deliver synchronously through their typed handles.
// PREVENTS: forked LDP or sysrib failing JSON decode/encode or being refused by
// the bus message validator on Sends/Receives registration.
func TestLabelBindingJSONAndEventRegistration(t *testing.T) {
	if !LabelBindingAdd.Valid() || !LabelBindingWithdraw.Valid() || !LabelBindingWithdrawPeer.Valid() {
		t.Fatal("known LabelBindingAction constants must be valid")
	}
	if LabelBindingAction("").Valid() || LabelBindingAction("bogus").Valid() {
		t.Fatal("empty and unknown LabelBindingAction values must be invalid")
	}

	batch := &LabelBindingBatch{
		Bindings: []LabelBinding{
			{
				Action: LabelBindingAdd,
				FEC:    netip.MustParsePrefix("10.10.0.0/24"),
				PeerID: "192.0.2.1:0",
				NextHops: []netip.Addr{
					netip.MustParseAddr("192.0.2.1"),
					netip.MustParseAddr("198.51.100.1"),
				},
				Label: 16,
			},
			{
				Action: LabelBindingWithdraw,
				FEC:    netip.MustParsePrefix("10.20.0.0/24"),
				PeerID: "192.0.2.1:0",
			},
			{
				Action: LabelBindingWithdrawPeer,
				PeerID: "192.0.2.2:0",
			},
		},
	}

	wire, err := json.Marshal(batch)
	if err != nil {
		t.Fatalf("marshal LabelBindingBatch: %v", err)
	}
	if !strings.Contains(string(wire), `"action":"withdraw-peer"`) {
		t.Errorf("marshaled batch missing withdraw-peer action: %s", wire)
	}
	var decoded LabelBindingBatch
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatalf("unmarshal LabelBindingBatch: %v", err)
	}
	if len(decoded.Bindings) != 3 {
		t.Fatalf("decoded bindings = %d, want 3", len(decoded.Bindings))
	}
	gotAdd := decoded.Bindings[0]
	if gotAdd.Action != LabelBindingAdd ||
		gotAdd.FEC != netip.MustParsePrefix("10.10.0.0/24") ||
		gotAdd.PeerID != "192.0.2.1:0" ||
		gotAdd.Label != 16 ||
		!slices.Equal(gotAdd.NextHops, batch.Bindings[0].NextHops) {
		t.Errorf("decoded add binding = %+v, want %+v", gotAdd, batch.Bindings[0])
	}
	gotWithdraw := decoded.Bindings[1]
	if gotWithdraw.Action != LabelBindingWithdraw ||
		gotWithdraw.FEC != netip.MustParsePrefix("10.20.0.0/24") ||
		gotWithdraw.PeerID != "192.0.2.1:0" ||
		gotWithdraw.Label != 0 {
		t.Errorf("decoded withdraw binding = %+v, want %+v", gotWithdraw, batch.Bindings[1])
	}
	gotPeer := decoded.Bindings[2]
	if gotPeer.Action != LabelBindingWithdrawPeer ||
		gotPeer.FEC.IsValid() ||
		gotPeer.PeerID != "192.0.2.2:0" {
		t.Errorf("decoded withdraw-peer binding = %+v, want %+v", gotPeer, batch.Bindings[2])
	}

	req := &BindingReplayRequest{ReplayID: replay.Broadcast}
	reqWire, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal BindingReplayRequest: %v", err)
	}
	var decodedReq BindingReplayRequest
	if err := json.Unmarshal(reqWire, &decodedReq); err != nil {
		t.Fatalf("unmarshal BindingReplayRequest: %v", err)
	}
	if decodedReq.ReplayID != replay.Broadcast {
		t.Errorf("decoded ReplayID = %d, want %d", decodedReq.ReplayID, replay.Broadcast)
	}

	// Verify event registration in ValidEvents, bus message registry, and typeRegistry.
	if LabelBindingEvent.Namespace() != Namespace || LabelBindingEvent.EventType() != EventLabelBinding {
		t.Errorf("LabelBindingEvent = (%s, %s), want (%s, %s)",
			LabelBindingEvent.Namespace(), LabelBindingEvent.EventType(), Namespace, EventLabelBinding)
	}
	if BindingReplayRequestEvent.Namespace() != Namespace || BindingReplayRequestEvent.EventType() != EventBindingReplayRequest {
		t.Errorf("BindingReplayRequestEvent = (%s, %s), want (%s, %s)",
			BindingReplayRequestEvent.Namespace(), BindingReplayRequestEvent.EventType(), Namespace, EventBindingReplayRequest)
	}
	if !events.IsValidEvent(Namespace, EventLabelBinding) {
		t.Error("label-binding not registered in ValidEvents")
	}
	if !events.IsValidEvent(Namespace, EventBindingReplayRequest) {
		t.Error("binding-replay-request not registered in ValidEvents")
	}
	if !events.IsValidMessage(Namespace + ":" + EventLabelBinding) {
		t.Error("mpls-fib:label-binding not registered as valid bus message")
	}
	if !events.IsValidMessage(Namespace + ":" + EventBindingReplayRequest) {
		t.Error("mpls-fib:binding-replay-request not registered as valid bus message")
	}
	typ, isSignal := events.PayloadInfo(Namespace, EventLabelBinding)
	if isSignal || typ != reflect.TypeFor[*LabelBindingBatch]() {
		t.Errorf("label-binding PayloadInfo = (%v, %v), want (*LabelBindingBatch, false)", typ, isSignal)
	}
	reqTyp, reqSignal := events.PayloadInfo(Namespace, EventBindingReplayRequest)
	if reqSignal || reqTyp != reflect.TypeFor[*BindingReplayRequest]() {
		t.Errorf("binding-replay-request PayloadInfo = (%v, %v), want (*BindingReplayRequest, false)", reqTyp, reqSignal)
	}

	bus := &syncBus{}
	var gotBatch *LabelBindingBatch
	var gotReplay *BindingReplayRequest
	t.Cleanup(LabelBindingEvent.Subscribe(bus, func(b *LabelBindingBatch) {
		gotBatch = b
	}))
	t.Cleanup(BindingReplayRequestEvent.Subscribe(bus, func(r *BindingReplayRequest) {
		gotReplay = r
	}))
	if _, err := LabelBindingEvent.Emit(bus, batch); err != nil {
		t.Fatalf("LabelBindingEvent.Emit: %v", err)
	}
	if gotBatch != batch {
		t.Fatalf("LabelBindingEvent delivered %v, want emitted batch", gotBatch)
	}
	if _, err := BindingReplayRequestEvent.Emit(bus, req); err != nil {
		t.Fatalf("BindingReplayRequestEvent.Emit: %v", err)
	}
	if gotReplay != req {
		t.Fatalf("BindingReplayRequestEvent delivered %v, want emitted request", gotReplay)
	}
}

// TestSourceL3VPNIsDistinctAndAccepted verifies SourceL3VPN is distinct from
// existing protocol source IDs (1..5) and passes ValidateEntry on VRF OpPop and
// ActionRemoveLabelSource entries.
//
// VALIDATES: spec-vrf-8b Phase 1 -- SourceL3VPN == 6 and valid VRF OpPop / cleanup entries.
// PREVENTS: label-ownership collisions between L3VPN PE and LDP/RSVP-TE/OSPF/EPE.
func TestSourceL3VPNIsDistinctAndAccepted(t *testing.T) {
	if SourceL3VPN != 6 {
		t.Fatalf("SourceL3VPN = %d, want 6", SourceL3VPN)
	}
	v4Pop := Entry{
		Action:  ActionAdd,
		Op:      OpPop,
		InLabel: 100000,
		FEC:     netip.MustParsePrefix("0.0.0.0/0"),
		TableID: 1001,
		Source:  SourceL3VPN,
	}
	if err := ValidateEntry(&v4Pop); err != nil {
		t.Fatalf("ValidateEntry(v4Pop) = %v, want nil", err)
	}
	v6Pop := Entry{
		Action:  ActionAdd,
		Op:      OpPop,
		InLabel: 100001,
		FEC:     netip.MustParsePrefix("::/0"),
		TableID: 1001,
		Source:  SourceL3VPN,
	}
	if err := ValidateEntry(&v6Pop); err != nil {
		t.Fatalf("ValidateEntry(v6Pop) = %v, want nil", err)
	}
	cleanup := Entry{
		Action: ActionRemoveLabelSource,
		Source: SourceL3VPN,
	}
	if err := ValidateEntry(&cleanup); err != nil {
		t.Fatalf("ValidateEntry(cleanup) = %v, want nil", err)
	}
}
