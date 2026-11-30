package rib

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const prePolicyDestination = "192.0.2.9"

// prePolicySentAttrs is ORIGIN IGP, AS_PATH [65000 65000] and NEXT_HOP
// 10.0.0.1; prePolicyInputAttrs is the same route before a prepend.
var (
	prePolicySentAttrs = []byte{
		0x40, 0x01, 0x01, 0x00,
		0x40, 0x02, 0x0a, 0x02, 0x02, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe8,
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01,
	}
	prePolicyInputAttrs = []byte{
		0x40, 0x01, 0x01, 0x00,
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe8,
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01,
	}
	// Two /24s sharing one section: 10.77.1.0/24 and 10.77.2.0/24.
	prePolicyNLRI = []byte{24, 10, 77, 1, 24, 10, 77, 2}
)

// sendPrePolicy feeds one sent UPDATE carrying input to r, over the
// structured transport or the JSON one.
func sendPrePolicy(t *testing.T, r *RIBManager, structured bool, message uint64, input wireu.PrePolicyInput) {
	t.Helper()
	if structured {
		encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
		if err != nil {
			t.Fatal(err)
		}
		body := append([]byte{0, 0, 0, byte(len(prePolicySentAttrs))}, prePolicySentAttrs...)
		body = append(body, prePolicyNLRI...)
		update := wireu.NewWireUpdate(body, encoding)
		attributes, err := update.Attrs()
		if err != nil {
			t.Fatal(err)
		}
		r.handleSentStructured(&rpc.StructuredEvent{PeerOwner: 1, PeerAddress: prePolicyDestination, MessageID: message,
			Meta: map[string]any{"config-static": true},
			RawMessage: &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, MessageID: message, WireUpdate: update,
				AttrsWire: attributes, SourceLocal: true, PrePolicy: input}})
		return
	}
	r.handleSent(&Event{PeerOwner: 1,
		Message:       &MessageInfo{Type: rpc.EventKindSent, ID: message},
		Peer:          mustMarshal(t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: prePolicyDestination, AS: 65001}}),
		RawAttributes: hex.EncodeToString(prePolicySentAttrs),
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: hex.EncodeToString(prePolicyNLRI)},
		FamilyOps:     map[family.Family][]FamilyOperation{family.IPv4Unicast: {{Action: routeaction.Add, NextHop: "10.0.0.1"}}},
		RouteMeta:     map[string]any{"config-static": true, bgptypes.SourceLocalMeta: true},
		PrePolicy:     input})
}

func prePolicyEntries(t *testing.T, r *RIBManager) []ribOutEntry {
	t.Helper()
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	var entries []ribOutEntry
	for _, entry := range r.ribOut[1][family.IPv4Unicast] {
		entries = append(entries, entry)
	}
	if len(entries) != 2 {
		t.Fatalf("stored %d entries, want 2", len(entries))
	}
	return entries
}

// TestRefreshReplaysPrePolicyAttributes stores sent UPDATEs with each input
// shape through both sent handlers and reads the input back from Adj-RIB-Out.
//
// VALIDATES: AC-3, R-4 -- an equal input shares the sent handle with no second
// reference; a distinct nonempty input is interned once with one reference per
// entry; an empty input holds no handle; a nil metadata map stays nil while
// the sent view still answers show; replacement and withdrawal return the pool
// to its baseline.
// PREVENTS: a refresh judging sent bytes as input, or a pool leak on churn.
func TestRefreshReplaysPrePolicyAttributes(t *testing.T) {
	distinct := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: prePolicyInputAttrs}
	shared := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: false}
	empty := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: []byte{}}
	for _, structured := range []bool{true, false} {
		name := "json"
		if structured {
			name = "structured"
		}
		t.Run(name, func(t *testing.T) {
			r := newTestRIBManager(t)
			baseline := pool.RibOut.Metrics().LiveSlots

			sendPrePolicy(t, r, structured, 10, distinct)
			entries := prePolicyEntries(t, r)
			for _, entry := range entries {
				if entry.InputKind != ribOutInputDistinct || !entry.InputHandle.IsValid() {
					t.Fatalf("distinct input stored as kind %d handle %v", entry.InputKind, entry.InputHandle)
				}
				if entry.InputHandle != entries[0].InputHandle {
					t.Fatal("one section's input was interned twice")
				}
				got, ok := entry.prePolicyAttributes()
				if !ok || !bytes.Equal(got, prePolicyInputAttrs) {
					t.Fatalf("input % x (%v), want % x", got, ok, prePolicyInputAttrs)
				}
				if entry.InputRail != wireu.PrePolicyRailAnnounce || !entry.InputASN4 || entry.InputMPNextHop != "" {
					t.Fatalf("input facts rail %v asn4 %v mp %q", entry.InputRail, entry.InputASN4, entry.InputMPNextHop)
				}
				if entry.InputMeta != nil {
					t.Fatalf("control-only metadata built a snapshot %v", entry.InputMeta)
				}
				route := reconstructRoute(entry, family.IPv4Unicast, ribOutKey{})
				if len(route.ASPath) != 2 {
					t.Fatalf("the sent view lost its prepend: %v", route.ASPath)
				}
			}
			if live := pool.RibOut.Metrics().LiveSlots; live != baseline+2 {
				t.Fatalf("live slots %d, want baseline %d + sent + input", live, baseline)
			}

			// Replacing both entries with an equal input frees the distinct one.
			sendPrePolicy(t, r, structured, 11, shared)
			for _, entry := range prePolicyEntries(t, r) {
				if entry.InputKind != ribOutInputSharesSent || entry.InputHandle.IsValid() || entry.InputASN4 {
					t.Fatalf("shared input stored as kind %d handle %v asn4 %v", entry.InputKind, entry.InputHandle, entry.InputASN4)
				}
				got, ok := entry.prePolicyAttributes()
				if !ok || !bytes.Equal(got, prePolicySentAttrs) {
					t.Fatalf("shared input % x (%v), want the sent block", got, ok)
				}
			}
			if live := pool.RibOut.Metrics().LiveSlots; live != baseline+1 {
				t.Fatalf("live slots %d after replacement, want baseline %d + sent", live, baseline)
			}

			sendPrePolicy(t, r, structured, 12, empty)
			for _, entry := range prePolicyEntries(t, r) {
				got, ok := entry.prePolicyAttributes()
				if entry.InputKind != ribOutInputEmpty || entry.InputHandle.IsValid() || !ok || got == nil || len(got) != 0 {
					t.Fatalf("empty input stored as kind %d handle %v read % x %v", entry.InputKind, entry.InputHandle, got, ok)
				}
			}

			sendPrePolicy(t, r, structured, 13, distinct)
			r.peerMu.Lock()
			r.removeSentNLRIs(1, family.IPv4Unicast, prePolicyNLRI, false)
			r.peerMu.Unlock()
			if live := pool.RibOut.Metrics().LiveSlots; live != baseline {
				t.Fatalf("live slots %d after withdrawal, want baseline %d", live, baseline)
			}
		})
	}
}

// TestUnrecordedSentInputIsNotTheSentView stores a sent UPDATE with no input.
//
// VALIDATES: an entry whose writer recorded no input answers no input, never
// its sent bytes.
// PREVENTS: a refresh treating post-policy bytes as the export input.
func TestUnrecordedSentInputIsNotTheSentView(t *testing.T) {
	for _, structured := range []bool{true, false} {
		r := newTestRIBManager(t)
		sendPrePolicy(t, r, structured, 20, wireu.PrePolicyInput{})
		for _, entry := range prePolicyEntries(t, r) {
			if _, ok := entry.prePolicyAttributes(); ok || entry.InputKind != ribOutInputUnrecorded {
				t.Fatalf("structured=%v: unrecorded input answered kind %d", structured, entry.InputKind)
			}
		}
	}
}
