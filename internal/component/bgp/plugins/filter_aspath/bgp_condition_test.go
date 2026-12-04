package filter_aspath

import (
	"encoding/binary"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// testAttachmentBGP carries as-path and lets no filter set it, as a BGP peer
// chain carries it.
const testAttachmentBGP = "filter-aspath-test bgp import"

func init() {
	policy.MustRegisterAttachment("bgp", testAttachmentBGP, []policy.Field{policy.FieldASPath}, nil)
}

// testLists are the pure-data as-path-lists the parity cases judge:
// "private-64512" matches any path containing 64512, "from-65001" matches a
// path learned from 65001, and "empty" matches an empty path or the four-octet
// ASN 4200000000 alone.
func testLists() map[string]map[string]any {
	entry := func(regex string) map[string]any {
		return map[string]any{"regex": regex}
	}
	return map[string]map[string]any{
		"private-64512": {"entry": []any{entry("(^| )64512( |$)")}},
		"from-65001":    {"entry": []any{entry("^65001( |$)")}},
		"empty":         {"entry": []any{entry("^$"), entry("^4200000000$")}},
	}
}

// asPathAttr encodes path as a four-octet AS_PATH attribute (RFC 4271
// Section 4.3, RFC 6793): per segment its type, its ASN count, then each ASN
// in four octets.
func asPathAttr(path *attribute.ASPath) []byte {
	var value []byte
	for _, segment := range path.Segments {
		value = append(value, byte(segment.Type), byte(len(segment.ASNs)))
		for _, number := range segment.ASNs {
			value = binary.BigEndian.AppendUint32(value, number)
		}
	}
	return append([]byte{0x40, 2, byte(len(value))}, value...)
}

// bgpUpdate builds an UPDATE announcing 10.1.0.0/24 with attrs, received on
// a four-octet session.
func bgpUpdate(t *testing.T, attrs []byte) *wireu.WireUpdate {
	t.Helper()
	payload := []byte{0, 0}
	payload = binary.BigEndian.AppendUint16(payload, uint16(len(attrs)))
	payload = append(payload, attrs...)
	payload = append(payload, 24, 10, 1, 0)
	id, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(
		&capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001},
		&capability.EncodingCaps{ASN4: true}, bgpctx.DirectionRecv))
	if err != nil {
		t.Fatalf("register context: %v", err)
	}
	return wireu.NewWireUpdate(payload, id)
}

// matchChain compiles a one-member chain naming a statement whose as-path
// condition names list, or for "transit" a two-member chain denying
// private-64512 before accepting from-65001.
func matchChain(t *testing.T, list string) *policychain.Chain {
	t.Helper()
	var instances []policy.Instance
	var members []policychain.Member
	if list == "transit" {
		denyStmt := map[string]any{
			"rule": map[string]any{
				"r1": map[string]any{
					"when":   map[string]any{policy.FieldASPath.String(): "private-64512"},
					"action": "deny",
				},
			},
		}
		allowStmt := map[string]any{
			"default": "deny",
			"rule": map[string]any{
				"r1": map[string]any{
					"when":   map[string]any{policy.FieldASPath.String(): "from-65001"},
					"action": "accept",
				},
			},
		}
		instances = []policy.Instance{
			{Name: "deny-priv", Type: policy.StatementFilterType, Config: denyStmt},
			{Name: "allow-65001", Type: policy.StatementFilterType, Config: allowStmt},
		}
		members = []policychain.Member{{Name: "deny-priv"}, {Name: "allow-65001"}}
	} else {
		stmtCfg := map[string]any{
			"default": "deny",
			"rule": map[string]any{
				"r1": map[string]any{
					"when":   map[string]any{policy.FieldASPath.String(): list},
					"action": "accept",
				},
			},
		}
		instances = []policy.Instance{
			{Name: "m", Type: policy.StatementFilterType, Config: stmtCfg},
		}
		members = []policychain.Member{{Name: "m"}}
	}
	reg, err := policy.NewRegistry(instances...)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	for name, cfg := range testLists() {
		reg.AddData(filterTypeName, name, cfg)
	}
	chain, err := policychain.Compile(testAttachmentBGP, reg, members, policy.FinalAccept, policychain.Bases{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return chain
}

// TestBGPMatchASPathParity proves a match naming a pure-data as-path-list
// judges a BGP UPDATE across AS_SEQUENCE, AS_SET, AS_CONFED_SEQUENCE, empty
// paths, and 4-octet ASNs.
//
// VALIDATES: AS-path regex membership over BGP wire AS_PATH encodings.
// PREVENTS: Misreading AS_SET, confederation segments, empty paths, or 4-byte ASNs.
func TestBGPMatchASPathParity(t *testing.T) {
	seq := func(asns ...uint32) attribute.ASPathSegment {
		return attribute.ASPathSegment{Type: attribute.ASSequence, ASNs: asns}
	}
	set := func(asns ...uint32) attribute.ASPathSegment {
		return attribute.ASPathSegment{Type: attribute.ASSet, ASNs: asns}
	}
	cases := []struct {
		name     string
		list     string
		segments []attribute.ASPathSegment // nil: the UPDATE carries no AS_PATH
		action   sdk.FilterAction
	}{
		{"learned from 65001", "transit", []attribute.ASPathSegment{seq(65001, 65002)}, sdk.FilterAccept},
		{"through 64512", "transit", []attribute.ASPathSegment{seq(65001, 64512)}, sdk.FilterReject},
		{"64512 first", "transit", []attribute.ASPathSegment{seq(64512, 65001)}, sdk.FilterReject},
		{"no entry matches", "transit", []attribute.ASPathSegment{seq(65002)}, sdk.FilterReject},
		{"no as-path against transit", "transit", nil, sdk.FilterReject},
		{"as-set read flat", "transit", []attribute.ASPathSegment{set(65001, 65003)}, sdk.FilterAccept},
		{"64512 in a trailing as-set", "transit", []attribute.ASPathSegment{seq(65001), set(64512)}, sdk.FilterReject},
		{"confederation sequence read flat", "transit",
			[]attribute.ASPathSegment{{Type: attribute.ASConfedSequence, ASNs: []uint32{65001}}, seq(65009)}, sdk.FilterAccept},
		{"no as-path is the empty text", "empty", nil, sdk.FilterAccept},
		{"empty sequence is the empty text", "empty", []attribute.ASPathSegment{}, sdk.FilterAccept},
		{"four-octet asn", "empty", []attribute.ASPathSegment{seq(4200000000)}, sdk.FilterAccept},
		{"two hops against empty", "empty", []attribute.ASPathSegment{seq(4200000000, 65001)}, sdk.FilterReject},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var attrs []byte
			if tc.segments != nil {
				path := &attribute.ASPath{Segments: tc.segments}
				attrs = asPathAttr(path)
			}
			var view policyview.View
			view.Reset(bgpUpdate(t, attrs), policyview.Session{})
			defer view.Clear()
			outcome := matchChain(t, tc.list).Run(&view, new(policychain.RunSets))
			if outcome.Failed {
				t.Fatalf("chain failed the route: %+v", outcome)
			}
			want := policychain.OutcomeAccept
			if tc.action == sdk.FilterReject {
				want = policychain.OutcomeReject
			}
			if outcome.Action != want {
				t.Fatalf("BGP chain answered %+v, want %v", outcome, tc.action)
			}
		})
	}
}

// TestBGPMatchASPathMalformedFails proves an AS_PATH that does not decode
// fails the member rather than reading as an empty path.
//
// VALIDATES: Malformed AS_PATH attributes fail closed.
// PREVENTS: Treating corrupt AS_PATH wire bytes as an empty path.
func TestBGPMatchASPathMalformedFails(t *testing.T) {
	var view policyview.View
	view.Reset(bgpUpdate(t, []byte{0x40, 2, 6, 2, 2, 0, 0, 0xfd, 0xe9}), policyview.Session{})
	defer view.Clear()
	outcome := matchChain(t, "empty").Run(&view, new(policychain.RunSets))
	if !outcome.Failed {
		t.Fatalf("outcome = %+v, want the member failed", outcome)
	}
}

// TestBGPMatchASPathAllocatesNothing proves judging an UPDATE's AS path at a
// BGP chain allocates nothing per run once the view and sets are warm.
//
// VALIDATES: Zero hot-path allocations when matching AS-path bytes.
// PREVENTS: String conversion allocations during BGP AS-path matching.
func TestBGPMatchASPathAllocatesNothing(t *testing.T) {
	chain := matchChain(t, "transit")
	path := &attribute.ASPath{Segments: []attribute.ASPathSegment{
		{Type: attribute.ASSequence, ASNs: []uint32{65001, 65002, 4200000000}}}}
	update := bgpUpdate(t, asPathAttr(path))
	if _, err := update.Attrs(); err != nil { // the reactor indexed it at ingress
		t.Fatal(err)
	}
	var view policyview.View
	sets := new(policychain.RunSets)
	run := func() {
		view.Reset(update, policyview.Session{})
		if outcome := chain.Run(&view, sets); outcome.Action != policychain.OutcomeAccept {
			t.Fatalf("outcome = %+v, want accept", outcome)
		}
		view.Clear()
	}
	run()
	if allocs := testing.AllocsPerRun(100, run); allocs > regexPoolRaceOverhead {
		t.Fatalf("a run allocates %.1f times, want at most %d", allocs, regexPoolRaceOverhead)
	}
}
