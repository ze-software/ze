// VALIDATES: MRT peer-filter policy address-group resolution, CIDR containment,
// fail-closed empty/none/empty-complement handling, non-address and host-bits
// refusal, InProcessConfigVerifier parity, and transaction rollback (AC-8,
// AC-13, AC-14, AC-15, AC-16, AC-17, AC-18).
// PREVENTS: MRT peer-filter failing open on none/EmptyComplements, silently
// dropping malformed addresses, ignoring policy-only reloads, or leaving a
// failed transaction's filter installed on rollback.
package mrt

import (
	"encoding/json"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	mrtfmt "github.com/ze-software/ze/internal/mrt"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const mrtTestLiveSourceNode = "mrt-test-live-source"

var registerMRTLiveSourceOnce sync.Once

func ensureMRTLiveSourceRegistered(t *testing.T) {
	t.Helper()
	var regErr error
	registerMRTLiveSourceOnce.Do(func() {
		regErr = policygroup.RegisterSource(mrtTestLiveSourceNode, func(string, map[string]any) ([]netip.Prefix, error) {
			return []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}, nil
		})
	})
	if regErr != nil {
		t.Fatalf("RegisterSource(%q): %v", mrtTestLiveSourceNode, regErr)
	}
}

func mrtTestSections(mrtJSON, policyJSON string) []sdk.ConfigSection {
	var out []sdk.ConfigSection
	if mrtJSON != "" {
		out = append(out, sdk.ConfigSection{Root: configRoot, Data: mrtJSON})
	}
	if policyJSON != "" {
		out = append(out, sdk.ConfigSection{Root: policy.RootName, Data: policyJSON})
	}
	return out
}

func mrtKeepaliveFrame() []byte {
	return []byte{
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0x00, 0x13, 0x04,
	}
}

func mrtPeerInfo(addr, local string) *plugin.PeerInfo {
	return &plugin.PeerInfo{
		Address:      netip.MustParseAddr(addr),
		LocalAddress: netip.MustParseAddr(local),
		PeerAS:       rpc.RemoteASOf(65001),
		LocalAS:      65002,
	}
}

func readMRTFileCounts(t *testing.T, path string) (messages, stateChanges int) {
	t.Helper()
	h := &mrtfmt.Handler{
		OnMessage: func(_ mrtfmt.Header, _ uint32, _ *mrtfmt.MessageRecord) error {
			messages++
			return nil
		},
		OnStateChange: func(_ mrtfmt.Header, _ uint32, _ *mrtfmt.StateChangeRecord) error {
			stateChanges++
			return nil
		},
	}
	if err := mrtfmt.ReadFile(path, h); err != nil {
		t.Fatalf("ReadFile(%q): %v", path, err)
	}
	return messages, stateChanges
}

func TestMRTPeerFilterContainment(t *testing.T) {
	policyJSON := `{"policy":{"address-group":{
		"upstreams":{"cidr":["192.0.2.0/30","2001:db8::/64"]},
		"inverted":{"cidr":["192.0.2.0/30"],"invert":"yes"}
	}}}`

	t.Run("cidr bare host group and both directions", func(t *testing.T) {
		// Policy delivered after MRT must still resolve regardless of section order.
		mrtJSON := `{"mrt":{"updates":{"file":"/tmp/u","interval":"60"},"peer-filter":["@upstreams","198.51.100.1","2001:db8:1::1"]}}`
		cfg, present, err := parseMRTSections(mrtTestSections(mrtJSON, policyJSON))
		if err != nil {
			t.Fatalf("parseMRTSections: %v", err)
		}
		if !present {
			t.Fatal("expected mrt section present")
		}
		if !cfg.PeerFilterSet {
			t.Fatal("PeerFilterSet = false, want true")
		}
		c := New(cfg, slogutil.DiscardLogger())

		inside := []string{"192.0.2.1", "192.0.2.2", "2001:db8::42", "198.51.100.1", "2001:db8:1::1"}
		for _, ip := range inside {
			p := peerAt(ip)
			if !c.shouldRecord(p, false) {
				t.Errorf("received from %s dropped, want recorded", ip)
			}
			if !c.shouldRecord(p, true) {
				t.Errorf("sent to %s dropped, want recorded", ip)
			}
		}

		outside := []string{"192.0.2.4", "198.51.100.2", "2001:db8:1::2", "2001:db8:2::1"}
		for _, ip := range outside {
			p := peerAt(ip)
			if c.shouldRecord(p, false) {
				t.Errorf("received from outside peer %s recorded, want dropped", ip)
			}
			if c.shouldRecord(p, true) {
				t.Errorf("sent to outside peer %s recorded, want dropped", ip)
			}
		}
	})

	t.Run("invert yes complement", func(t *testing.T) {
		// Single-element leaf-list delivered as JSON string by Tree.ToPluginMap.
		mrtJSON := `{"mrt":{"peer-filter":"@inverted"}}`
		cfg, _, err := parseMRTSections([]sdk.ConfigSection{
			{Root: policy.RootName, Data: policyJSON},
			{Root: configRoot, Data: mrtJSON},
		})
		if err != nil {
			t.Fatalf("parseMRTSections(invert): %v", err)
		}
		c := New(cfg, slogutil.DiscardLogger())
		if c.shouldRecord(peerAt("192.0.2.1"), false) {
			t.Error("peer inside inverted IPv4 group should not be recorded")
		}
		if !c.shouldRecord(peerAt("198.51.100.5"), false) {
			t.Error("IPv4 peer outside inverted group should be recorded")
		}
		if c.shouldRecord(peerAt("2001:db8::1"), false) {
			t.Error("IPv6 peer should not match IPv4-only inverted group")
		}
	})

	t.Run("overlapping prefixes write once and state changes bypass filter", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "all.mrt")
		mrtJSON := `{"mrt":{"all":{"file":"` + path + `"},"peer-filter":["@upstreams","192.0.2.0/24","192.0.2.1"]}}`
		cfg, _, err := parseMRTSections(mrtTestSections(mrtJSON, policyJSON))
		if err != nil {
			t.Fatalf("parseMRTSections(overlap): %v", err)
		}
		c := New(cfg, slogutil.DiscardLogger())
		c.Start(nil)

		frame := mrtKeepaliveFrame()
		insidePeer := mrtPeerInfo("192.0.2.1", "192.0.2.2")
		outsidePeer := mrtPeerInfo("198.51.100.9", "198.51.100.1")

		// Covered by three overlapping prefixes: must write exactly once per direction.
		c.OnBGPMessage(insidePeer, msgtype.TypeKEEPALIVE, false, frame)
		c.OnBGPMessage(insidePeer, msgtype.TypeKEEPALIVE, true, frame)
		// Outside peer: message must be dropped, state change must still be written.
		c.OnBGPMessage(outsidePeer, msgtype.TypeKEEPALIVE, false, frame)
		c.onPeerEstablished(outsidePeer)
		c.onPeerClosed(outsidePeer)
		c.Stop()

		msgs, states := readMRTFileCounts(t, path)
		if msgs != 2 {
			t.Errorf("message record count = %d, want 2 (once per direction, no overlap duplicates)", msgs)
		}
		if states != 2 {
			t.Errorf("state change record count = %d, want 2 (written for every peer regardless of peer-filter)", states)
		}
	})

	t.Run("zoned link-local IPv6 and IPv4-mapped IPv6 normalization", func(t *testing.T) {
		normPolicy := `{"policy":{"address-group":{"links":{"cidr":["fe80::/64","192.0.2.0/24"]}}}}`
		cfg, _, err := parseMRTSections(mrtTestSections(`{"mrt":{"peer-filter":["@links"]}}`, normPolicy))
		if err != nil {
			t.Fatalf("parseMRTSections(normalized peers): %v", err)
		}
		c := New(cfg, slogutil.DiscardLogger())

		zonedInside := peerAt("fe80::1%eth0")
		if !c.shouldRecord(zonedInside, false) || !c.shouldRecord(zonedInside, true) {
			t.Errorf("zoned link-local peer %s should match fe80::/64", zonedInside.Address)
		}
		zonedOutside := peerAt("fe80:1::1%eth0")
		if c.shouldRecord(zonedOutside, false) || c.shouldRecord(zonedOutside, true) {
			t.Errorf("zoned link-local peer %s outside fe80::/64 should not match", zonedOutside.Address)
		}

		mappedInside := peerAt("::ffff:192.0.2.1")
		if !c.shouldRecord(mappedInside, false) || !c.shouldRecord(mappedInside, true) {
			t.Error("IPv4-mapped IPv6 peer ::ffff:192.0.2.1 should match 192.0.2.0/24")
		}
		mappedOutside := peerAt("::ffff:198.51.100.1")
		if c.shouldRecord(mappedOutside, false) || c.shouldRecord(mappedOutside, true) {
			t.Error("IPv4-mapped IPv6 peer ::ffff:198.51.100.1 outside 192.0.2.0/24 should not match")
		}

		invalidPeer := &plugin.PeerInfo{}
		if c.shouldRecord(invalidPeer, false) {
			t.Error("invalid zero peer address should not match an active peer-filter")
		}
	})
}

func TestMRTPeerFilterEmptyGroup(t *testing.T) {
	emptyStandbyPolicy := `{"policy":{"address-group":{"standby":{}}}}`
	populatedStandbyPolicy := `{"policy":{"address-group":{"standby":{"cidr":["198.51.100.0/24"]}}}}`

	t.Run("sole empty group refused", func(t *testing.T) {
		mrtJSON := `{"mrt":{"peer-filter":["@standby"]}}`
		if _, _, err := parseMRTSections(mrtTestSections(mrtJSON, emptyStandbyPolicy)); err == nil {
			t.Fatal("expected sole empty @standby to be refused")
		}
	})

	t.Run("empty group beside literal accepted and updates on policy edit", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "updates.mrt")
		mrtJSON := `{"mrt":{"updates":{"file":"` + path + `"},"peer-filter":["@standby","192.0.2.1"]}}`

		var active atomic.Pointer[Component]
		rt := &mrtRuntime{log: slogutil.DiscardLogger(), active: &active}
		tx := newMRTConfigTx(rt)

		if err := tx.Configure(mrtTestSections(mrtJSON, emptyStandbyPolicy)); err != nil {
			t.Fatalf("Configure with empty @standby beside literal: %v", err)
		}
		defer func() {
			if comp := active.Swap(nil); comp != nil {
				comp.Stop()
			}
		}()

		comp := active.Load()
		if comp == nil {
			t.Fatal("expected active component after Configure")
		}
		if !comp.shouldRecord(peerAt("192.0.2.1"), false) {
			t.Error("literal 192.0.2.1 should match while @standby is empty")
		}
		if comp.shouldRecord(peerAt("198.51.100.7"), false) {
			t.Error("198.51.100.7 should not match while @standby is empty")
		}

		// Edit only @standby to add 198.51.100.0/24.
		if err := tx.Verify(mrtTestSections(mrtJSON, populatedStandbyPolicy)); err != nil {
			t.Fatalf("Verify after populating @standby: %v", err)
		}
		if err := tx.Apply(); err != nil {
			t.Fatalf("Apply after populating @standby: %v", err)
		}

		updated := active.Load()
		if !updated.shouldRecord(peerAt("192.0.2.1"), false) {
			t.Error("literal 192.0.2.1 should still match after @standby populated")
		}
		if !updated.shouldRecord(peerAt("198.51.100.7"), false) {
			t.Error("198.51.100.7 should match after @standby populated")
		}
	})

	t.Run("emptying sole group on reload refused and keeps previous filter", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "updates.mrt")
		mrtJSON := `{"mrt":{"updates":{"file":"` + path + `"},"peer-filter":["@standby"]}}`

		var active atomic.Pointer[Component]
		rt := &mrtRuntime{log: slogutil.DiscardLogger(), active: &active}
		tx := newMRTConfigTx(rt)

		if err := tx.Configure(mrtTestSections(mrtJSON, populatedStandbyPolicy)); err != nil {
			t.Fatalf("Configure: %v", err)
		}
		defer func() {
			if comp := active.Swap(nil); comp != nil {
				comp.Stop()
			}
		}()

		if err := tx.Verify(mrtTestSections(mrtJSON, emptyStandbyPolicy)); err == nil {
			t.Fatal("Verify accepted emptying sole @standby group")
		}
		if !active.Load().shouldRecord(peerAt("198.51.100.7"), false) {
			t.Error("refused empty-group reload did not preserve old peer-filter selection")
		}
	})
}

func TestMRTPeerFilterEmptyComplementMatchesZeroPeers(t *testing.T) {
	policyJSON := `{"policy":{"address-group":{
		"quarantine":{"cidr":["none"]},
		"standby":{},
		"empty-cover":{"cidr":["0.0.0.0/0"],"invert":"yes"}
	}}}`

	zeroPeerCases := []struct {
		name    string
		mrtJSON string
	}{
		{name: "literal none list", mrtJSON: `{"mrt":{"peer-filter":["none"]}}`},
		{name: "literal none scalar", mrtJSON: `{"mrt":{"peer-filter":"none"}}`},
		{name: "quarantine nobody group", mrtJSON: `{"mrt":{"peer-filter":["@quarantine"]}}`},
		{name: "empty standby beside quarantine", mrtJSON: `{"mrt":{"peer-filter":["@standby","@quarantine"]}}`},
		{name: "empty complement group", mrtJSON: `{"mrt":{"peer-filter":["@empty-cover"]}}`},
	}

	for _, tc := range zeroPeerCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, present, err := parseMRTSections(mrtTestSections(tc.mrtJSON, policyJSON))
			if err != nil {
				t.Fatalf("parseMRTSections: %v", err)
			}
			if !present {
				t.Fatal("expected mrt section present")
			}
			if !cfg.PeerFilterSet {
				t.Fatal("PeerFilterSet = false, want true (must never fail open)")
			}
			if len(cfg.PeerFilterPrefixes) != 0 {
				t.Fatalf("PeerFilterPrefixes = %v, want empty", cfg.PeerFilterPrefixes)
			}

			path := filepath.Join(t.TempDir(), "all.mrt")
			cfg.AllPath = path
			c := New(cfg, slogutil.DiscardLogger())
			c.Start(nil)

			v4 := mrtPeerInfo("192.0.2.1", "192.0.2.2")
			v6 := mrtPeerInfo("2001:db8::1", "2001:db8::2")
			frame := mrtKeepaliveFrame()
			c.OnBGPMessage(v4, msgtype.TypeKEEPALIVE, false, frame)
			c.OnBGPMessage(v4, msgtype.TypeKEEPALIVE, true, frame)
			c.OnBGPMessage(v6, msgtype.TypeKEEPALIVE, false, frame)
			c.OnBGPMessage(v6, msgtype.TypeKEEPALIVE, true, frame)
			c.onPeerEstablished(v4)
			c.Stop()

			msgs, states := readMRTFileCounts(t, path)
			if msgs != 0 {
				t.Errorf("recorded %d BGP messages, want 0 (filter failed open)", msgs)
			}
			if states != 1 {
				t.Errorf("recorded %d state changes, want 1 (state changes are independent of peer-filter)", states)
			}
		})
	}

	t.Run("absent peer-filter still matches all peers", func(t *testing.T) {
		cfg, _, err := parseMRTSections(mrtTestSections(`{"mrt":{"updates":{"file":"/tmp/u"}}}`, policyJSON))
		if err != nil {
			t.Fatalf("parseMRTSections: %v", err)
		}
		if cfg.PeerFilterSet {
			t.Fatal("PeerFilterSet = true when peer-filter is absent")
		}
		c := New(cfg, slogutil.DiscardLogger())
		if !c.shouldRecord(peerAt("192.0.2.1"), false) || !c.shouldRecord(peerAt("2001:db8::1"), true) {
			t.Error("absent peer-filter must record all peers")
		}
	})

	t.Run("mixed literal none and written empty list refused", func(t *testing.T) {
		if _, _, err := parseMRTSections(mrtTestSections(`{"mrt":{"peer-filter":["none","192.0.2.1"]}}`, policyJSON)); err == nil {
			t.Fatal("expected none beside literal to be refused")
		}
		if _, _, err := parseMRTSections(mrtTestSections(`{"mrt":{"peer-filter":[]}}`, policyJSON)); err == nil {
			t.Fatal("expected written empty peer-filter list to be refused")
		}
	})
}

func TestMRTPeerFilterRefusesNonAddress(t *testing.T) {
	t.Run("refuses non-address", func(t *testing.T) {
		if _, err := ParseConfig(json.RawMessage(`{"peer-filter":["not-an-address"]}`)); err == nil {
			t.Fatal("ParseConfig accepted non-address peer-filter")
		}
		if _, err := ParseConfig(json.RawMessage(`{"peer-filter":"not-an-address"}`)); err == nil {
			t.Fatal("ParseConfig accepted scalar non-address peer-filter")
		}
		if _, err := ParseConfig(json.RawMessage(`{"peer-filter":[123]}`)); err == nil {
			t.Fatal("ParseConfig accepted non-string peer-filter element")
		}
	})

	t.Run("refuses host bits with canonical network repair", func(t *testing.T) {
		_, errV4 := ParseConfig(json.RawMessage(`{"peer-filter":["198.51.100.7/24"]}`))
		if errV4 == nil {
			t.Fatal("ParseConfig accepted IPv4 prefix with host bits 198.51.100.7/24")
		}
		if !strings.Contains(errV4.Error(), "198.51.100.0/24") {
			t.Errorf("IPv4 host-bits error missing canonical repair 198.51.100.0/24: %v", errV4)
		}

		_, errV6 := ParseConfig(json.RawMessage(`{"peer-filter":["2001:db8::7/64"]}`))
		if errV6 == nil {
			t.Fatal("ParseConfig accepted IPv6 prefix with host bits 2001:db8::7/64")
		}
		if !strings.Contains(errV6.Error(), "2001:db8::/64") {
			t.Errorf("IPv6 host-bits error missing canonical repair 2001:db8::/64: %v", errV6)
		}
	})

	t.Run("accepts canonical networks and normalizes bare hosts", func(t *testing.T) {
		cfg, err := ParseConfig(json.RawMessage(`{"peer-filter":["198.51.100.0/24","2001:db8::/64","192.0.2.7","2001:db8:1::7"]}`))
		if err != nil {
			t.Fatalf("ParseConfig(canonical + bare hosts): %v", err)
		}
		want := []netip.Prefix{
			netip.MustParsePrefix("198.51.100.0/24"),
			netip.MustParsePrefix("192.0.2.7/32"),
			netip.MustParsePrefix("2001:db8::/64"),
			netip.MustParsePrefix("2001:db8:1::7/128"),
		}
		if len(cfg.PeerFilterPrefixes) != len(want) {
			t.Fatalf("PeerFilterPrefixes = %v, want %v", cfg.PeerFilterPrefixes, want)
		}
		for i := range want {
			if cfg.PeerFilterPrefixes[i] != want[i] {
				t.Errorf("PeerFilterPrefixes[%d] = %v, want %v", i, cfg.PeerFilterPrefixes[i], want[i])
			}
		}
	})

	t.Run("direct New fails closed on invalid peer-filter", func(t *testing.T) {
		c := New(Config{PeerFilter: []string{"not-an-address", "10.0.0.1"}}, slogutil.DiscardLogger())
		if c.shouldRecord(peerAt("10.0.0.1"), false) {
			t.Error("New silently dropped malformed entry instead of failing closed")
		}
		if c.shouldRecord(peerAt("10.0.0.2"), false) {
			t.Error("New failed open on malformed peer-filter")
		}
	})
}

func TestMRTInProcessConfigVerifier(t *testing.T) {
	ensureMRTLiveSourceRegistered(t)

	reg := registry.Lookup("mrt")
	if reg == nil {
		t.Fatal("mrt plugin not registered")
	}
	if reg.InProcessConfigVerifier == nil {
		t.Fatal("mrt must register InProcessConfigVerifier so ze config validate checks peer-filter")
	}
	verify := reg.InProcessConfigVerifier

	policyJSON := `{"policy":{
		"address-group":{
			"upstreams":{"cidr":["192.0.2.0/30"]},
			"standby":{},
			"live":{"` + mrtTestLiveSourceNode + `":"https://example.invalid/feed"}
		},
		"port-group":{
			"bgp-ports":{"port":["179"]}
		}
	}}`

	// Valid @group in both section orders and with Tree.ToPluginMap string-encoded leaves.
	validMRT := `{"mrt":{"updates":{"file":"/tmp/u","interval":"60"},"extended-timestamp":"true","peer-filter":"@upstreams"}}`
	if err := verify([]sdk.ConfigSection{
		{Root: configRoot, Data: validMRT},
		{Root: policy.RootName, Data: policyJSON},
	}); err != nil {
		t.Fatalf("verifier refused valid @upstreams (mrt before policy): %v", err)
	}
	if err := verify([]sdk.ConfigSection{
		{Root: policy.RootName, Data: policyJSON},
		{Root: configRoot, Data: validMRT},
	}); err != nil {
		t.Fatalf("verifier refused valid @upstreams (policy before mrt): %v", err)
	}

	// Policy-only delivery without mrt is accepted as a no-op.
	if err := verify([]sdk.ConfigSection{{Root: policy.RootName, Data: policyJSON}}); err != nil {
		t.Fatalf("verifier refused policy-only delivery without mrt: %v", err)
	}

	// Refusal cases: unknown, undelivered policy, empty policy root, empty group,
	// wrong-kind group, live-source group, non-address, host bits.
	refusals := []struct {
		name     string
		sections []sdk.ConfigSection
	}{
		{
			name:     "unknown group with delivered policy",
			sections: mrtTestSections(`{"mrt":{"peer-filter":["@missing"]}}`, policyJSON),
		},
		{
			name:     "group with absent policy delivery",
			sections: mrtTestSections(`{"mrt":{"peer-filter":["@upstreams"]}}`, ""),
		},
		{
			name:     "group with empty policy root",
			sections: mrtTestSections(`{"mrt":{"peer-filter":["@upstreams"]}}`, `{}`),
		},
		{
			name:     "sole empty group",
			sections: mrtTestSections(`{"mrt":{"peer-filter":["@standby"]}}`, policyJSON),
		},
		{
			name:     "wrong-kind port group",
			sections: mrtTestSections(`{"mrt":{"peer-filter":["@bgp-ports"]}}`, policyJSON),
		},
		{
			name:     "live-source group",
			sections: mrtTestSections(`{"mrt":{"peer-filter":["@live"]}}`, policyJSON),
		},
		{
			name:     "non-address literal",
			sections: mrtTestSections(`{"mrt":{"peer-filter":["not-an-address"]}}`, policyJSON),
		},
		{
			name:     "host bits literal",
			sections: mrtTestSections(`{"mrt":{"peer-filter":["198.51.100.7/24"]}}`, policyJSON),
		},
	}

	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			if err := verify(tc.sections); err == nil {
				t.Fatalf("InProcessConfigVerifier accepted %s", tc.name)
			}
		})
	}
}

func TestMRTPeerFilterTransactionRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "updates.mrt")
	mrtJSON := `{"mrt":{"updates":{"file":"` + path + `"},"peer-filter":["@upstreams"]}}`
	policyV1 := `{"policy":{"address-group":{"upstreams":{"cidr":["192.0.2.0/30"]}}}}`
	policyV2 := `{"policy":{"address-group":{"upstreams":{"cidr":["198.51.100.0/30"]}}}}`
	policyNone := `{"policy":{"address-group":{"upstreams":{"cidr":["none"]}}}}`

	var active atomic.Pointer[Component]
	rt := &mrtRuntime{log: slogutil.DiscardLogger(), active: &active}
	tx := newMRTConfigTx(rt)

	if err := tx.Configure(mrtTestSections(mrtJSON, policyV1)); err != nil {
		t.Fatalf("Configure(v1): %v", err)
	}
	defer func() {
		if comp := active.Swap(nil); comp != nil {
			comp.Stop()
		}
	}()

	if !active.Load().shouldRecord(peerAt("192.0.2.1"), false) {
		t.Fatal("v1 should record 192.0.2.1")
	}
	if active.Load().shouldRecord(peerAt("198.51.100.1"), false) {
		t.Fatal("v1 should not record 198.51.100.1")
	}

	// Reload 1: policy-only edit delivered with both mrt and policy sections,
	// then rolled back after Apply succeeds (simulating a later plugin failing apply).
	if err := tx.Verify(mrtTestSections(mrtJSON, policyV2)); err != nil {
		t.Fatalf("Verify(v2): %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("Apply(v2): %v", err)
	}
	if active.Load().shouldRecord(peerAt("192.0.2.1"), false) {
		t.Fatal("v2 should not record 192.0.2.1")
	}
	if !active.Load().shouldRecord(peerAt("198.51.100.1"), false) {
		t.Fatal("v2 should record 198.51.100.1")
	}

	if err := tx.Rollback(); err != nil {
		t.Fatalf("Rollback(v2 -> v1): %v", err)
	}
	if !active.Load().shouldRecord(peerAt("192.0.2.1"), false) {
		t.Fatal("after rollback, active component must restore v1 and record 192.0.2.1")
	}
	if active.Load().shouldRecord(peerAt("198.51.100.1"), false) {
		t.Fatal("after rollback, active component must not retain v2's 198.51.100.1")
	}

	// Reload 2: policy-only section delivered without repeating mrt section,
	// switching @upstreams to cidr [ none ], then rolling back to v1.
	if err := tx.Verify([]sdk.ConfigSection{{Root: policy.RootName, Data: policyNone}}); err != nil {
		t.Fatalf("Verify(policy-only none): %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("Apply(policy-only none): %v", err)
	}
	if active.Load().shouldRecord(peerAt("192.0.2.1"), false) {
		t.Fatal("policy-only none must fail closed and record zero peers")
	}

	if err := tx.Rollback(); err != nil {
		t.Fatalf("Rollback(none -> v1): %v", err)
	}
	if !active.Load().shouldRecord(peerAt("192.0.2.1"), false) {
		t.Fatal("rollback from none must restore v1 filter for 192.0.2.1")
	}
}
