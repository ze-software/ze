package firewall

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// makeTable builds a minimal valid Table for tests that only care about
// the field under test. Callers mutate the returned struct in place.
func makeTable(family TableFamily) Table {
	return Table{
		Name:   "ze_wan",
		Family: family,
		Chains: []Chain{{
			Name:   "c",
			IsBase: true,
			Type:   ChainFilter,
			Hook:   HookInput,
			Policy: PolicyAccept,
			Terms: []Term{{
				Name:    "t",
				Actions: []Action{Accept{}},
			}},
		}},
	}
}

// VALIDATES: ISSUE #1 -- MatchICMPType in an ip6 or arp table rejects
// because the type number is ICMPv4-specific. MatchICMPType in ip or
// inet accepts. Same split for MatchICMPv6Type.
// PREVENTS: operator using `icmp-type echo-request` (value 8) in an
// ip6 table, which would match ICMPv6 type 8 = "packet too big".
func TestValidateICMPTypeFamily(t *testing.T) {
	tests := []struct {
		name    string
		match   Match
		family  TableFamily
		wantErr string // empty = must accept
	}{
		{"icmp in ip", MatchICMPType{Type: 8}, FamilyIP, ""},
		{"icmp in inet", MatchICMPType{Type: 8}, FamilyInet, ""},
		{"icmp in ip6 rejects", MatchICMPType{Type: 8}, FamilyIP6, "icmp-type is valid only in family ip or inet"},
		{"icmp in arp rejects", MatchICMPType{Type: 8}, FamilyARP, "icmp-type is valid only in family ip or inet"},
		{"icmp6 in ip6", MatchICMPv6Type{Type: 128}, FamilyIP6, ""},
		{"icmp6 in inet", MatchICMPv6Type{Type: 128}, FamilyInet, ""},
		{"icmp6 in ip rejects", MatchICMPv6Type{Type: 128}, FamilyIP, "icmpv6-type is valid only in family ip6 or inet"},
		{"icmp6 in bridge rejects", MatchICMPv6Type{Type: 128}, FamilyBridge, "icmpv6-type is valid only in family ip6 or inet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(tt.family)
			tbl.Chains[0].Terms[0].Matches = []Match{tt.match}
			err := ValidateTables([]Table{tbl})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected accept, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

// TestValidateMatchIPv6HopLimitBelow proves the hop-limit floor GTSM builds
// for an IPv6 peer is refused where it would read the wrong byte or match
// nothing, and accepted at both ends of its range.
//
// VALIDATES: floor 0 refused; floors 1 and 255 accepted in ip6 and inet; the
// match refused in an ip table, where offset 7 is the IPv4 protocol byte's
// neighbor rather than a hop limit.
// PREVENTS: a GTSM listen-port term built from an unset floor, which would be
// a rule that never fires and protects nothing.
func TestValidateMatchIPv6HopLimitBelow(t *testing.T) {
	tests := []struct {
		name    string
		floor   uint8
		family  TableFamily
		wantErr string // empty = must accept
	}{
		{"floor 1 in inet", 1, FamilyInet, ""},
		{"floor 255 in inet", 255, FamilyInet, ""},
		{"floor 255 in ip6", 255, FamilyIP6, ""},
		{"floor 0 refused", 0, FamilyInet, "hop-limit-below floor is 0"},
		{"ip table refused", 255, FamilyIP, "hop-limit-below match is IPv6-only"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(tt.family)
			tbl.Chains[0].Terms[0].Matches = []Match{MatchIPv6HopLimitBelow{Floor: tt.floor}}
			err := ValidateTables([]Table{tbl})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected accept, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

// VALIDATES: ISSUE #2 -- an empty interface name (e.g. from
// `input-interface "*"` which strips to Name="" + Wildcard=true) is
// rejected at verify so `ze config validate` surfaces it offline.
func TestValidateEmptyInterfaceName(t *testing.T) {
	tests := []struct {
		name  string
		match Match
	}{
		{"input exact", MatchInputInterface{Name: ""}},
		{"input wildcard", MatchInputInterface{Name: "", Wildcard: true}},
		{"output exact", MatchOutputInterface{Name: ""}},
		{"output wildcard", MatchOutputInterface{Name: "", Wildcard: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(FamilyInet)
			tbl.Chains[0].Terms[0].Matches = []Match{tt.match}
			err := ValidateTables([]Table{tbl})
			if err == nil || !strings.Contains(err.Error(), "must not be empty") {
				t.Fatalf("expected empty-name rejection, got %v", err)
			}
		})
	}
}

// VALIDATES: NOTE #6 -- an interface name longer than IFNAMSIZ-1 (15)
// is rejected at verify. The kernel stores names in a 16-byte register;
// 16-byte or longer names would silently never match.
// PREVENTS: operator writing `input-interface "wan-very-long-name"` and
// wondering why no traffic ever hits the rule.
func TestValidateLongInterfaceName(t *testing.T) {
	tbl := makeTable(FamilyInet)
	tbl.Chains[0].Terms[0].Matches = []Match{
		MatchInputInterface{Name: "exceeds-15-chars-yes"},
	}
	err := ValidateTables([]Table{tbl})
	if err == nil || !strings.Contains(err.Error(), "15-byte kernel limit") {
		t.Fatalf("expected length rejection, got %v", err)
	}
	// Exactly 15 characters is allowed.
	tbl.Chains[0].Terms[0].Matches = []Match{
		MatchInputInterface{Name: "exactly15chars!"}, // 15 runes, 15 bytes
	}
	if err := ValidateTables([]Table{tbl}); err != nil {
		t.Fatalf("15-char name must accept, got %v", err)
	}
}

// VALIDATES: NOTE #3 -- more than maxPortRanges comma-list entries
// rejects at parse with a clear message.
func TestParsePortSpecCapExceeded(t *testing.T) {
	parts := make([]string, maxPortRanges+1)
	for i := range parts {
		parts[i] = "1" // same port repeated; point is the count, not validity
	}
	spec := strings.Join(parts, ",")
	_, err := ParsePortSpec(spec)
	if err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("expected cap rejection, got %v", err)
	}
	// Exactly the cap is allowed (each "1" being a distinct entry, but
	// the adjacency check will fire before we hit the cap message --
	// instead, use distinct values spaced two apart to exercise the
	// cap boundary without tripping the overlap check).
	distinct := make([]string, maxPortRanges)
	for i := range distinct {
		distinct[i] = itoa(i*2 + 1)
	}
	if _, err := ParsePortSpec(strings.Join(distinct, ",")); err != nil {
		t.Fatalf("%d-entry spec must accept, got %v", maxPortRanges, err)
	}
}

// VALIDATES: NOTE #4 -- overlapping or adjacent ranges are rejected at
// parse with a message naming both ranges. Nftables would refuse the
// anonymous interval set at flush; surfacing the conflict at verify is
// a better UX.
func TestParsePortSpecOverlapAndAdjacency(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{"overlap", "1-10,5-15", "overlaps"},
		{"duplicate single", "22,22", "overlaps"},
		{"duplicate range", "10-20,10-20", "overlaps"},
		{"adjacent", "1-10,11-20", "adjacent"},
		{"contains", "1-100,50", "overlaps"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParsePortSpec(tt.spec)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q in error, got %v", tt.want, err)
			}
		})
	}
}

// VALIDATES: NOTE #5 -- the snapshot stored by StoreLastApplied is
// independent of the caller's backing array. Mutating a Ranges slice on
// the source config after Store must not alter what LastApplied() later
// returns. Contract for readers (`returned slice is immutable`) is
// enforced separately by convention; this test covers the other
// direction -- writers cannot corrupt the snapshot through aliasing.
func TestStoreLastAppliedRangesIndependent(t *testing.T) {
	src := []Table{{
		Name:   "ze_test",
		Family: FamilyInet,
		Chains: []Chain{{
			Name: "c",
			Terms: []Term{{
				Name: "t",
				Matches: []Match{MatchDestinationPort{
					Ranges: []PortRange{{Lo: 80, Hi: 80}, {Lo: 443, Hi: 443}},
				}},
				Actions: []Action{Accept{}},
			}},
		}},
	}}
	StoreLastApplied(src)
	t.Cleanup(func() { StoreLastApplied(nil) })

	// Mutate the Ranges slice we passed to Store. Before the accessor
	// was taught to clone Ranges, this mutation propagated into the
	// stored snapshot via the shared backing array.
	srcMatch, ok := src[0].Chains[0].Terms[0].Matches[0].(MatchDestinationPort)
	if !ok {
		t.Fatalf("source match type = %T, want MatchDestinationPort", src[0].Chains[0].Terms[0].Matches[0])
	}
	srcMatch.Ranges[0] = PortRange{Lo: 9999, Hi: 9999}

	snap := LastApplied()
	m, ok := snap[0].Chains[0].Terms[0].Matches[0].(MatchDestinationPort)
	if !ok {
		t.Fatalf("snap match type = %T, want MatchDestinationPort", snap[0].Chains[0].Terms[0].Matches[0])
	}
	if m.Ranges[0].Lo != 80 || m.Ranges[0].Hi != 80 {
		t.Fatalf("snap Ranges[0] = %+v, want {80 80}; accessor did not clone the Ranges slice", m.Ranges[0])
	}
}

// VALIDATES: gap-4 -- base chain priority outside [-400, 400] rejects
// at verify with a message naming the valid range. The kernel would
// silently clamp values beyond its reserved regions, so a 500 ends up
// in a hook order the operator did not ask for; surfacing it offline
// is the cheaper diagnostic.
// PREVENTS: operator writing `priority 500` expecting a late evaluator
// and finding rules fire earlier than intended.
func TestValidateChainPriorityRange(t *testing.T) {
	tests := []struct {
		name     string
		priority int32
		ok       bool
	}{
		{"min valid", -400, true},
		{"max valid", 400, true},
		{"zero", 0, true},
		{"just below min", -401, false},
		{"just above max", 401, false},
		{"far below", -500, false},
		{"far above", 500, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(FamilyInet)
			tbl.Chains[0].Priority = tt.priority
			err := ValidateTables([]Table{tbl})
			if tt.ok {
				if err != nil {
					t.Fatalf("priority %d must accept, got %v", tt.priority, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "out of range") {
				t.Fatalf("priority %d must reject with out-of-range message, got %v",
					tt.priority, err)
			}
		})
	}
}

// VALIDATES: gap-4 -- non-base (regular) chains ignore priority range
// because the field is only meaningful for base chains. A regular chain
// with Priority=5000 is harmless (the leaf is unused) and must verify.
func TestValidateChainPriorityIgnoredOnRegularChain(t *testing.T) {
	tbl := makeTable(FamilyInet)
	tbl.Chains[0].IsBase = false
	tbl.Chains[0].Type = 0
	tbl.Chains[0].Hook = 0
	tbl.Chains[0].Policy = 0
	tbl.Chains[0].Priority = 9999
	if err := ValidateTables([]Table{tbl}); err != nil {
		t.Fatalf("regular chain with Priority=9999 must accept, got %v", err)
	}
}

// VALIDATES: review-1 -- MatchInSet where the field and the set's
// element type disagree rejects at verify. Previously the mismatch
// reached the lowering layer (lowerMatchInSet) at Apply; now `ze
// config validate` surfaces it before the daemon ever starts.
// PREVENTS: operator configuring `source-address "@voip-ports"`
// where voip-ports is an inet_service set and getting a
// "firewall config apply" error on the next reload.
func TestValidateSetFieldMatch(t *testing.T) {
	tests := []struct {
		name    string
		field   SetFieldType
		setType SetType
		wantErr string
	}{
		{"src addr + ipv4 set ok", SetFieldSourceAddr, SetTypeIPv4, ""},
		{"src addr + ipv6 set ok", SetFieldSourceAddr, SetTypeIPv6, ""},
		{"src addr + inet-service set rejects", SetFieldSourceAddr, SetTypeInetService, "expects an ipv4/ipv6 set"},
		{"src addr + mark set rejects", SetFieldSourceAddr, SetTypeMark, "expects an ipv4/ipv6 set"},
		{"dst addr + ifname set rejects", SetFieldDestAddr, SetTypeIfname, "expects an ipv4/ipv6 set"},
		{"src port + inet-service set ok", SetFieldSourcePort, SetTypeInetService, ""},
		{"src port + ipv4 set rejects", SetFieldSourcePort, SetTypeIPv4, "expects an inet-service set"},
		{"dst port + mark set rejects", SetFieldDestPort, SetTypeMark, "expects an inet-service set"},
		{"src addr + unknown set type stays diagnostic", SetFieldSourceAddr, SetType(99), "set type is unknown(99)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(FamilyInet)
			tbl.Sets = []Set{{Name: "s", Type: tt.setType}}
			tbl.Chains[0].Terms[0].Matches = []Match{
				MatchInSet{SetName: "s", MatchField: tt.field},
			}
			err := ValidateTables([]Table{tbl})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected accept, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

// VALIDATES: review-4 -- MatchInSet address-field must have a set
// whose element family matches the parent table family (inet accepts
// both, ip rejects ipv6 sets, ip6 rejects ipv4 sets). Without this
// gate, `source-address "@ipv4set"` in an ip6 table would lower to
// Payload(Network,12,4) and read the middle of the IPv6 source addr.
// PREVENTS: silent cross-family misfires; `ze config validate`
// catches them before reload.
func TestValidateSetFamilyCompat(t *testing.T) {
	tests := []struct {
		name    string
		family  TableFamily
		setType SetType
		wantErr string
	}{
		{"inet + ipv4 set ok", FamilyInet, SetTypeIPv4, ""},
		{"inet + ipv6 set ok", FamilyInet, SetTypeIPv6, ""},
		{"ip + ipv4 set ok", FamilyIP, SetTypeIPv4, ""},
		{"ip + ipv6 set rejects", FamilyIP, SetTypeIPv6, "invalid in family ip"},
		{"ip6 + ipv6 set ok", FamilyIP6, SetTypeIPv6, ""},
		{"ip6 + ipv4 set rejects", FamilyIP6, SetTypeIPv4, "invalid in family ip6"},
		{"unset family rejects before compatibility", familyUnknown, SetTypeIPv4, "invalid family 0"},
		{"unknown family rejects before compatibility", TableFamily(99), SetTypeIPv4, "invalid family 99"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(tt.family)
			tbl.Sets = []Set{{Name: "s", Type: tt.setType}}
			tbl.Chains[0].Terms[0].Matches = []Match{
				MatchInSet{SetName: "s", MatchField: SetFieldSourceAddr},
			}
			err := ValidateTables([]Table{tbl})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected accept, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

// VALIDATES: review-3 -- an unknown SetFieldType rejects at verify.
// The set of valid fields is finite; a future enum addition that
// bypasses validateSetFieldMatch should reject loudly rather than
// silently accept.
func TestValidateUnknownSetField(t *testing.T) {
	tbl := makeTable(FamilyInet)
	tbl.Sets = []Set{{Name: "s", Type: SetTypeIPv4}}
	tbl.Chains[0].Terms[0].Matches = []Match{
		MatchInSet{SetName: "s", MatchField: SetFieldType(99)},
	}
	err := ValidateTables([]Table{tbl})
	if err == nil || !strings.Contains(err.Error(), "unknown set field") {
		t.Fatalf("expected unknown-field rejection, got %v", err)
	}
}

// VALIDATES: gap-2 -- MatchDSCP in an ip6/arp/bridge/netdev table
// rejects at verify. DSCP lives in the IPv4 TOS byte; lowering reads
// offset 1 of the network header, which in IPv6 is the low nibble of
// the traffic-class byte plus the high nibble of flow-label. In arp/
// bridge/netdev the payload is not even IP. Before this guard, the
// rule was accepted and silently misfired.
// PREVENTS: an operator writing `when { dscp ef; }` in an `ip6` table
// and wondering why matching traffic is never classified.
func TestValidateDSCPMatchFamily(t *testing.T) {
	tests := []struct {
		name    string
		family  TableFamily
		wantErr string // empty = accept
	}{
		{"ip accepts", FamilyIP, ""},
		{"inet accepts", FamilyInet, ""},
		{"ip6 rejects", FamilyIP6, "dscp match is IPv4-only"},
		{"arp rejects", FamilyARP, "dscp match is IPv4-only"},
		{"bridge rejects", FamilyBridge, "dscp match is IPv4-only"},
		{"netdev rejects", FamilyNetdev, "dscp match is IPv4-only"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(tt.family)
			tbl.Chains[0].Terms[0].Matches = []Match{MatchDSCP{Value: 46}}
			err := ValidateTables([]Table{tbl})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected accept, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

// VALIDATES: gap-3 -- SetDSCP is permitted in `inet` tables (not only
// `ip`). An inet chain sees both address families, so lowerTerm
// (internal/plugins/firewall/nft/lower_linux.go) programs the term as one
// rule per family there, each writing its own header layout. Before this
// was allowed, an `inet` table with a `then { dscp-set ... }` action
// rejected at verify.
// PREVENTS: operator being forced to duplicate filter rules into a
// second ip-only table just to reclassify DSCP.
func TestValidateSetDSCPInet(t *testing.T) {
	tests := []struct {
		name    string
		family  TableFamily
		wantErr string // empty = accept
	}{
		{"ip accepts", FamilyIP, ""},
		{"inet accepts", FamilyInet, ""},
		{"ip6 rejects", FamilyIP6, "dscp-set is IPv4-only"},
		{"arp rejects", FamilyARP, "dscp-set is IPv4-only"},
		{"bridge rejects", FamilyBridge, "dscp-set is IPv4-only"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(tt.family)
			tbl.Chains[0].Terms[0].Actions = []Action{SetDSCP{Value: 34}}
			err := ValidateTables([]Table{tbl})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected accept, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

// VALIDATES: SetTCPMSS family restrictions: ip, ip6, inet accept;
// arp, bridge, netdev reject.
func TestValidateSetTCPMSSFamily(t *testing.T) {
	tests := []struct {
		name    string
		family  TableFamily
		wantErr string
	}{
		{"ip accepts", FamilyIP, ""},
		{"ip6 accepts", FamilyIP6, ""},
		{"inet accepts", FamilyInet, ""},
		{"arp rejects", FamilyARP, "tcp-mss-set requires family ip, ip6, or inet"},
		{"bridge rejects", FamilyBridge, "tcp-mss-set requires family ip, ip6, or inet"},
		{"netdev rejects", FamilyNetdev, "tcp-mss-set requires family ip, ip6, or inet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(tt.family)
			tbl.Chains[0].Terms[0].Actions = []Action{SetTCPMSS{Size: 1400}}
			err := ValidateTables([]Table{tbl})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected accept, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

// itoa is a tiny, allocation-free uint -> decimal helper used by the
// cap boundary test. strconv import would be the only other consumer,
// not worth it here.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [6]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// VALIDATES: AC-1 -- a match whose set another registry owner supplies passes
// the set-reference guard. The owners meet only at ApplyAll, so at verify the
// name is absent from the table's own Sets and the match's ProvidedType is the
// only thing that says the set will exist.
// PREVENTS: the firewall guide's IRR workflow being unusable, which is what
// `match references unknown set "irr_v4_AS13335"` made it.
func TestValidateTablesAcceptsIRRTermMatch(t *testing.T) {
	tbl := makeTable(FamilyInet)
	tbl.Chains[0].Terms[0].Matches = []Match{
		MatchInSet{SetName: "irr_v4_AS13335", MatchField: SetFieldSourceAddr, ProvidedType: SetTypeIPv4},
	}
	if err := ValidateTables([]Table{tbl}); err != nil {
		t.Fatalf("a provided set must validate, got %v", err)
	}

	tbl.Chains[0].Terms[0].Matches = []Match{
		MatchInSet{SetName: "irr_v6_AS13335", MatchField: SetFieldDestAddr, ProvidedType: SetTypeIPv6},
	}
	if err := ValidateTables([]Table{tbl}); err != nil {
		t.Fatalf("a provided ipv6 set must validate, got %v", err)
	}
}

// VALIDATES: AC-4 -- a set name no owner declares is still refused, INCLUDING
// one an operator spelled to look like an IRR set. Only the config parser sets
// ProvidedType, and only for the four IRR leaves, so `source-address
// "@irr_v4_AS13335"` reaches validation with ProvidedType unset.
// PREVENTS: the fix degrading the guard into a name-prefix exemption. Under an
// exemption keyed on the set name, the second half of this test would pass an
// unresolvable match to the backend, where a missing set aborts the reconcile
// for every owner.
func TestValidateTablesStillRefusesUnknownSet(t *testing.T) {
	tbl := makeTable(FamilyInet)
	tbl.Chains[0].Terms[0].Matches = []Match{
		MatchInSet{SetName: "typo_set", MatchField: SetFieldSourceAddr},
	}
	err := ValidateTables([]Table{tbl})
	if err == nil || !strings.Contains(err.Error(), `match references unknown set "typo_set"`) {
		t.Fatalf("an undeclared set must be refused, got %v", err)
	}

	// A hand-written MatchInSet carrying an IRR-looking set name with ProvidedType
	// unset must still be refused by ValidateTables (no name-prefix exemption), and
	// expandProvidedTermV6 must leave it untwinned.
	irrLookalike := makeTable(FamilyInet)
	irrLookalike.Chains[0].Terms[0].Matches = []Match{
		MatchInSet{SetName: "irr_v4_AS13335", MatchField: SetFieldSourceAddr},
	}
	if twin := expandProvidedTermV6(irrLookalike.Chains[0].Terms[0]); twin != nil {
		t.Fatalf("a hand-written set name must not be expanded to a v6 twin, got %+v", twin)
	}
	err = ValidateTables([]Table{irrLookalike})
	if err == nil || !strings.Contains(err.Error(), `match references unknown set "irr_v4_AS13335"`) {
		t.Fatalf("a hand-written set name in the IRR namespace must still be refused, got %v", err)
	}

	// Via ParseFirewallConfig, an unknown @irr_v4_AS13335 reference is refused
	// immediately by policy group resolution.
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"t":{"when":{"source-address":"@irr_v4_AS13335"},"then":{"drop":""}}}}}}}}}`
	if _, perr := ParseFirewallConfig(data, policygroup.FromSection(map[string]any{})); perr == nil {
		t.Fatal("ParseFirewallConfig accepted unknown @irr_v4_AS13335 group")
	}
}

// VALIDATES: AC-5 -- the set-type agreement check still runs, for a declared
// set and for a provided one alike. The provided match carries the element type
// its owner will supply, so the family and field checks read a real type rather
// than skipping.
// PREVENTS: ProvidedType turning into a blanket accept that lets an ipv4 set
// lower against an IPv6 header at IPv4 offsets.
func TestValidateTablesStillRefusesSetTypeMismatch(t *testing.T) {
	tbl := makeTable(FamilyInet)
	tbl.Sets = []Set{{Name: "ports", Type: SetTypeInetService}}
	tbl.Chains[0].Terms[0].Matches = []Match{
		MatchInSet{SetName: "ports", MatchField: SetFieldSourceAddr},
	}
	err := ValidateTables([]Table{tbl})
	if err == nil || !strings.Contains(err.Error(), "expects an ipv4/ipv6 set") {
		t.Fatalf("a field/type disagreement must be refused, got %v", err)
	}

	tbl = makeTable(FamilyIP6)
	tbl.Chains[0].Terms[0].Matches = []Match{
		MatchInSet{SetName: "irr_v4_AS13335", MatchField: SetFieldSourceAddr, ProvidedType: SetTypeIPv4},
	}
	err = ValidateTables([]Table{tbl})
	if err == nil || !strings.Contains(err.Error(), "is invalid in family ip6") {
		t.Fatalf("a provided ipv4 set in an ip6 table must be refused, got %v", err)
	}

	tbl = makeTable(FamilyInet)
	tbl.Chains[0].Terms[0].Matches = []Match{
		MatchInSet{SetName: "irr_v4_AS13335", MatchField: SetFieldSourcePort, ProvidedType: SetTypeIPv4},
	}
	err = ValidateTables([]Table{tbl})
	if err == nil || !strings.Contains(err.Error(), "expects an inet-service set") {
		t.Fatalf("a provided address set behind a port field must be refused, got %v", err)
	}
}

// TestValidateRefusesQuotedDestinationOutsideIPv4 is AC-8 of the
// quoted-destination spec and its boundary rows. The match reads a 4-octet
// IPv4 address at a fixed offset inside a quoted IPv4 header. So a table
// family where no nfproto guard is emitted, an unspecified address, and an
// IPv6 address are each refused. A valid IPv4 address is accepted in `ip` and
// `inet`.
func TestValidateRefusesQuotedDestinationOutsideIPv4(t *testing.T) {
	tests := []struct {
		name    string
		family  TableFamily
		addr    netip.Addr
		wantErr string // empty = accept
	}{
		{"ip accepts", FamilyIP, netip.MustParseAddr("192.0.2.2"), ""},
		{"inet accepts", FamilyInet, netip.MustParseAddr("192.0.2.2"), ""},
		{"last valid address accepts", FamilyInet, netip.MustParseAddr("255.255.255.254"), ""},
		{"ip6 rejects", FamilyIP6, netip.MustParseAddr("192.0.2.2"), "icmp-quoted-destination match is IPv4-only"},
		{"arp rejects", FamilyARP, netip.MustParseAddr("192.0.2.2"), "icmp-quoted-destination match is IPv4-only"},
		{"zero address rejects", FamilyInet, netip.Addr{}, "icmp-quoted-destination names no IPv4 address"},
		{"unspecified address rejects", FamilyInet, netip.MustParseAddr("0.0.0.0"), "icmp-quoted-destination names no IPv4 address"},
		{"ipv6 address rejects", FamilyInet, netip.MustParseAddr("2001:db8::1"), "icmp-quoted-destination names no IPv4 address"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(tt.family)
			tbl.Chains[0].Terms[0].Matches = []Match{MatchICMPErrorQuotedDestination{Addr: tt.addr}}
			err := ValidateTables([]Table{tbl})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected accept, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

// TestValidateRefusesARPAndNDMatchesOutsideTheirFamily checks the three
// daemon-only matches VRRP's address owner uses. Each reads a fixed offset
// that means something else in another family, so a table of the wrong family
// is refused, and so is a value that names nothing: the zero opcode, a zero or
// unspecified address, and an address of the other IP version.
func TestValidateRefusesARPAndNDMatchesOutsideTheirFamily(t *testing.T) {
	v4 := netip.MustParseAddr("192.0.2.1")
	v6 := netip.MustParseAddr("2001:db8::1")
	tests := []struct {
		name    string
		family  TableFamily
		match   Match
		wantErr string // empty = accept
	}{
		{"arp op reply in arp accepts", FamilyARP, MatchARPOperation{Operation: ARPOperationReply}, ""},
		{"arp op request in arp accepts", FamilyARP, MatchARPOperation{Operation: ARPOperationRequest}, ""},
		{"arp op in inet rejects", FamilyInet, MatchARPOperation{Operation: ARPOperationReply}, "arp-operation match is valid only in family arp"},
		{"arp op zero rejects", FamilyARP, MatchARPOperation{}, "arp-operation names no opcode"},
		{"arp op three rejects", FamilyARP, MatchARPOperation{Operation: 3}, "arp-operation names no opcode"},
		{"arp sender in arp accepts", FamilyARP, MatchARPSenderAddress{Addr: v4}, ""},
		{"arp sender in ip rejects", FamilyIP, MatchARPSenderAddress{Addr: v4}, "arp-sender-address match is valid only in family arp"},
		{"arp sender zero rejects", FamilyARP, MatchARPSenderAddress{}, "arp-sender-address names no IPv4 address"},
		{"arp sender unspecified rejects", FamilyARP, MatchARPSenderAddress{Addr: netip.IPv4Unspecified()}, "arp-sender-address names no IPv4 address"},
		{"arp sender ipv6 rejects", FamilyARP, MatchARPSenderAddress{Addr: v6}, "arp-sender-address names no IPv4 address"},
		{"nd target in ip6 accepts", FamilyIP6, MatchNDTargetAddress{Addr: v6}, ""},
		{"nd target in inet accepts", FamilyInet, MatchNDTargetAddress{Addr: v6}, ""},
		{"nd target in ip rejects", FamilyIP, MatchNDTargetAddress{Addr: v6}, "nd-target-address match is valid only in family ip6 or inet"},
		{"nd target in arp rejects", FamilyARP, MatchNDTargetAddress{Addr: v6}, "nd-target-address match is valid only in family ip6 or inet"},
		{"nd target zero rejects", FamilyIP6, MatchNDTargetAddress{}, "nd-target-address names no IPv6 address"},
		{"nd target unspecified rejects", FamilyIP6, MatchNDTargetAddress{Addr: netip.IPv6Unspecified()}, "nd-target-address names no IPv6 address"},
		{"nd target ipv4 rejects", FamilyIP6, MatchNDTargetAddress{Addr: v4}, "nd-target-address names no IPv6 address"},
		{"nd target v4-mapped rejects", FamilyIP6, MatchNDTargetAddress{Addr: netip.AddrFrom16(v4.As16())}, "nd-target-address names no IPv6 address"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(tt.family)
			tbl.Chains[0].Terms[0].Matches = []Match{tt.match}
			err := ValidateTables([]Table{tbl})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected accept, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

// VALIDATES: AC-4 and AC-6 of spec-home-cpe-9. verify accepts
// tcp-mss-clamp-to-pmtu exactly where nft_rt_validate (net/netfilter/nft_rt.c)
// accepts NFT_RT_TCPMSS: families ip, ip6 and inet, base chains at forward,
// output and postrouting, and regular chains that only such base chains
// reach. Every refusal names the table, the chain, the term, the hook found
// and the fix.
// PREVENTS: a ruleset verify accepted and the kernel then refuses at commit
// with a netlink error, most easily through a regular chain jumped to or
// gone to from prerouting or input (R-1).
func TestValidateClampToPMTUHook(t *testing.T) {
	clamp := Term{Name: "clamp", Actions: []Action{ClampTCPMSSToPMTU{}}}
	base := func(name string, hook ChainHook, terms ...Term) Chain {
		return Chain{Name: name, IsBase: true, Type: ChainFilter, Hook: hook, Policy: PolicyAccept, Terms: terms}
	}
	regular := func(name string, terms ...Term) Chain {
		return Chain{Name: name, Terms: terms}
	}
	enter := func(action Action) Term {
		return Term{Name: "enter", Actions: []Action{action}}
	}
	tests := []struct {
		name    string
		family  TableFamily
		chains  []Chain
		wantErr []string
	}{
		{"forward accepts", FamilyInet, []Chain{base("fwd", HookForward, clamp)}, nil},
		{"output accepts", FamilyIP, []Chain{base("out", HookOutput, clamp)}, nil},
		{"postrouting accepts", FamilyIP6, []Chain{base("post", HookPostrouting, clamp)}, nil},
		{"prerouting refuses", FamilyInet, []Chain{base("pre", HookPrerouting, clamp)},
			[]string{`table "wan"`, `chain "pre"`, `term "clamp"`, "hook prerouting", "move the term to a chain with hook forward or postrouting"}},
		{"input refuses", FamilyInet, []Chain{base("in", HookInput, clamp)},
			[]string{`chain "in"`, "hook input"}},
		{"ingress refuses", FamilyInet, []Chain{base("ing", HookIngress, clamp)},
			[]string{`chain "ing"`, "hook ingress"}},
		{"regular from forward accepts", FamilyInet,
			[]Chain{base("fwd", HookForward, enter(Jump{Target: "mss"})), regular("mss", clamp)}, nil},
		{"regular reached by nobody accepts", FamilyInet,
			[]Chain{base("fwd", HookForward), regular("mss", clamp)}, nil},
		{"regular jumped from prerouting refuses", FamilyInet,
			[]Chain{base("pre", HookPrerouting, enter(Jump{Target: "mss"})), regular("mss", clamp)},
			[]string{`chain "mss"`, `term "clamp"`, "hook prerouting", `base chain "pre"`, "move the term"}},
		{"regular gone to from input refuses", FamilyInet,
			[]Chain{base("in", HookInput, enter(Goto{Target: "mss"})), regular("mss", clamp)},
			[]string{`chain "mss"`, "hook input", `base chain "in"`}},
		{"regular two jumps from prerouting refuses", FamilyInet,
			[]Chain{
				base("fwd", HookForward, enter(Jump{Target: "mid"})),
				base("pre", HookPrerouting, enter(Jump{Target: "mid"})),
				regular("mid", enter(Jump{Target: "mss"})),
				regular("mss", clamp),
			},
			[]string{`chain "mss"`, "hook prerouting", `base chain "pre"`}},
		{"jump cycle terminates", FamilyInet,
			[]Chain{
				base("pre", HookPrerouting, enter(Jump{Target: "a"})),
				regular("a", enter(Jump{Target: "b"})),
				regular("b", enter(Jump{Target: "a"})),
				base("fwd", HookForward, enter(Jump{Target: "mss"})),
				regular("mss", clamp),
			}, nil},
		{"arp refuses", FamilyARP, []Chain{base("fwd", HookForward, clamp)},
			[]string{"tcp-mss-clamp-to-pmtu requires family ip, ip6, or inet"}},
		{"bridge refuses", FamilyBridge, []Chain{base("fwd", HookForward, clamp)},
			[]string{"tcp-mss-clamp-to-pmtu requires family ip, ip6, or inet"}},
		{"netdev refuses", FamilyNetdev, []Chain{base("fwd", HookForward, clamp)},
			[]string{"tcp-mss-clamp-to-pmtu requires family ip, ip6, or inet"}},
		{"with tcp-mss-set refuses", FamilyInet,
			[]Chain{base("fwd", HookForward, Term{Name: "clamp", Actions: []Action{SetTCPMSS{Size: 1400}, ClampTCPMSSToPMTU{}}})},
			[]string{"tcp-mss-set", "tcp-mss-clamp-to-pmtu", "cannot be combined"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := Table{Name: "ze_wan", Family: tt.family, Chains: tt.chains}
			err := ValidateTables([]Table{tbl})
			if len(tt.wantErr) == 0 {
				if err != nil {
					t.Fatalf("expected accept, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected a refusal naming %q, got nil", tt.wantErr)
			}
			for _, want := range tt.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

// VALIDATES: AC-12 -- in a table of family arp every match whose lowering
// reads the IP header or the transport header behind it is refused at verify,
// naming the leaf and "family arp carries no IP header". The same match in an
// ip table is accepted, so the refusal comes from the family and not the match.
// PREVENTS: a literal source-address in an arp table lowered at IPv4 offsets
// 12 and 16, which compares bytes of the ARP header and fires on packets the
// operator never named.
func TestValidateARPFamilyRefusesIPHeaderMatches(t *testing.T) {
	irrSource := irrSetMatch("AS65000", false, true)
	irrDest := irrSetMatch("AS-EXAMPLE", true, false)
	tests := []struct {
		name  string
		match Match
		leaf  string
	}{
		{"source-address", MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}, "source-address"},
		{"destination-address", MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")}}, "destination-address"},
		{"source-port", MatchSourcePort{Ranges: []PortRange{{Lo: 53, Hi: 53}}}, "source-port"},
		{"destination-port", MatchDestinationPort{Ranges: []PortRange{{Lo: 22, Hi: 22}}}, "destination-port"},
		{"protocol", MatchProtocol{Protocol: "tcp"}, "protocol"},
		{"connection-state", MatchConnState{States: ConnStateEstablished}, "connection-state"},
		{"connection-mark", MatchConnMark{Value: 1, Mask: 0xffffffff}, "connection-mark"},
		{"tcp-flags", MatchTCPFlags{Flags: TCPFlagSYN, Mask: TCPFlagSYN}, "tcp-flags"},
		{"address set", MatchInSet{SetName: "v4", MatchField: SetFieldSourceAddr}, "source-address set"},
		{"port set", MatchInSet{SetName: "ports", MatchField: SetFieldDestPort}, "destination-port set"},
		{"irr source", irrSource, "source-asn or source-as-set"},
		{"irr destination", irrDest, "destination-asn or destination-as-set"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, family := range []TableFamily{FamilyARP, FamilyIP} {
				tbl := makeTable(family)
				tbl.Sets = []Set{
					{Name: "v4", Type: SetTypeIPv4},
					{Name: "ports", Type: SetTypeInetService},
				}
				tbl.Chains[0].Terms[0].Matches = []Match{tt.match}
				err := ValidateTables([]Table{tbl})
				if family == FamilyIP {
					if err != nil {
						t.Fatalf("family ip: expected accept, got %v", err)
					}
					continue
				}
				if err == nil {
					t.Fatalf("family arp: expected refusal, got nil")
				}
				for _, want := range []string{tt.leaf + " match", "family arp carries no IP header"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("family arp: error %q does not contain %q", err, want)
					}
				}
			}
		})
	}
}

// VALIDATES: AC-12 -- the arp guard refuses only what reads the IP header: a
// match on packet metadata (input-interface, mark) stays accepted in a table
// of family arp, so VRRP's owner filter and an operator's interface rule keep
// working there.
// PREVENTS: the guard widened into a refusal of every match in family arp.
func TestValidateARPFamilyAcceptsMetadataMatches(t *testing.T) {
	tests := []struct {
		name  string
		match Match
	}{
		{"input-interface", MatchInputInterface{Name: "eth0"}},
		{"input-interface wildcard", MatchInputInterface{Name: "eth", Wildcard: true}},
		{"mark", MatchMark{Value: 1, Mask: 0xffffffff}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tbl := makeTable(FamilyARP)
			tbl.Chains[0].Terms[0].Matches = []Match{tt.match}
			if err := ValidateTables([]Table{tbl}); err != nil {
				t.Fatalf("family arp: expected accept, got %v", err)
			}
		})
	}
}

// VALIDATES: expandProvidedTermV6 produces the IPv6 twin of an IRR provided-set
// term and v6TwinName separates "no twin" from an empty suffix.
// PREVENTS: dropping IPv6 twin expansion for IRR leaves or twinning a bare
// prefix with no group name.
func TestExpandProvidedTermV6TwinsIRRTermAndChecksPrefixBounds(t *testing.T) {
	matches, err := parseWhenBlock(map[string]any{"source-asn": "65001"})
	if err != nil {
		t.Fatalf("parseWhenBlock(source-asn): %v", err)
	}
	twin := expandProvidedTermV6(Term{Name: "permit-asn", Matches: matches, Actions: []Action{Accept{}}})
	if twin == nil {
		t.Fatal("expandProvidedTermV6 returned nil for IRR term")
	}
	if twin.Name != "permit-asn_v6" {
		t.Errorf("twin name = %q, want permit-asn_v6", twin.Name)
	}
	if len(twin.Matches) != 1 {
		t.Fatalf("twin matches len = %d, want 1", len(twin.Matches))
	}
	inSet, ok := twin.Matches[0].(MatchInSet)
	if !ok {
		t.Fatalf("twin match = %T, want MatchInSet", twin.Matches[0])
	}
	if inSet.SetName != irrV6Prefix+"AS65001" || inSet.ProvidedType != SetTypeIPv6 {
		t.Errorf("twin match = %+v, want SetName=%s ProvidedType=IPv6", inSet, irrV6Prefix+"AS65001")
	}

	name, ok := v6TwinName(irrV4Prefix + "AS1")
	if !ok || name != irrV6Prefix+"AS1" {
		t.Errorf("v6TwinName(irr_v4_AS1) = (%q, %v), want (%sAS1, true)", name, ok, irrV6Prefix)
	}
	if _, ok := v6TwinName("ports"); ok {
		t.Error("v6TwinName(ports) = true, want false")
	}
	if _, ok := v6TwinName(irrV4Prefix); ok {
		t.Error("v6TwinName(bare prefix) = true, want false")
	}

	// ProvidedType gates expansion, not the set name prefix: a hand-written
	// `@irr_v4_*` address match carries ProvidedType == 0 and is never twinned.
	handMatches, err := parseWhenBlock(map[string]any{"source-address": "@" + irrV4Prefix + "AS65001"})
	if err != nil {
		t.Fatalf("parseWhenBlock(hand-written @irr_v4_*): %v", err)
	}
	if len(handMatches) != 1 {
		t.Fatalf("handMatches len = %d, want 1", len(handMatches))
	}
	handSet, ok := handMatches[0].(MatchInSet)
	if !ok {
		t.Fatalf("handMatches[0] = %T, want MatchInSet", handMatches[0])
	}
	if handSet.ProvidedType != SetType(0) {
		t.Errorf("hand-written set ProvidedType = %v, want 0", handSet.ProvidedType)
	}
	if handTwin := expandProvidedTermV6(Term{Name: "hand", Matches: handMatches}); handTwin != nil {
		t.Errorf("expandProvidedTermV6(hand-written @irr_v4_*) = %+v, want nil", handTwin)
	}
}

func marshalFirewallJSON(t *testing.T, tables map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"firewall": map[string]any{
			"table": tables,
		},
	})
	if err != nil {
		t.Fatalf("marshal firewall JSON: %v", err)
	}
	return string(b)
}

func marshalPolicyJSON(t *testing.T, addrGroups map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"policy": map[string]any{
			"address-group": addrGroups,
		},
	})
	if err != nil {
		t.Fatalf("marshal policy JSON: %v", err)
	}
	return string(b)
}

func verifyFirewallAndPolicy(t *testing.T, tables, addrGroups map[string]any) error {
	t.Helper()
	return VerifyConfig([]sdk.ConfigSection{
		{Root: "policy", Data: marshalPolicyJSON(t, addrGroups)},
		{Root: "firewall", Data: marshalFirewallJSON(t, tables)},
	})
}

func dynamicGroupMap(family string, timeout, size int) map[string]any {
	return map[string]any{
		"dynamic": map[string]any{
			"family":  family,
			"timeout": strconv.Itoa(timeout),
			"size":    strconv.Itoa(size),
		},
	}
}

func makeFilterTableMap(family string, chains map[string]any) map[string]any {
	return map[string]any{
		"family": family,
		"chain":  chains,
	}
}

func makeBaseChainMap(chainType, hook, policy string, terms map[string]any, order []string) map[string]any { //nolint:unparam // helper supports arbitrary chain policies
	m := map[string]any{
		"type":   chainType,
		"hook":   hook,
		"policy": policy,
		"term":   terms,
	}
	if len(order) > 0 {
		m[configorder.OrderKey("term")] = order
	}
	return m
}

// VALIDATES: AC-4, AC-5, AC-6, AC-11, bounds (timeout 1..86400, size 1..65536),
// writer-present enforcement, reserved _ze_dyn_ chain prefix refusal, allowed
// and refused companion actions, and jump stack depth 16 accepted / 17 refused.
// PREVENTS: invalid dynamic group configs, unsafe companion actions, or deep
// helper chains reaching the kernel Apply.
func TestDynamicGroupValidation(t *testing.T) {
	baseGroups := map[string]any{
		"recent4":   dynamicGroupMap("ipv4", 60, 4096),
		"recent6":   dynamicGroupMap("ipv6", 60, 4096),
		"static_g":  map[string]any{"cidr": []string{"192.0.2.0/24"}},
		"nobody_g":  map[string]any{"cidr": "none"},
		"empty_g":   map[string]any{},
		"standby_g": dynamicGroupMap("ipv4", 120, 1024),
	}

	// AC-4 & AC-5: unknown, literal, none, cidr, cidr[none], placeholder targets refused.
	for _, tc := range []struct {
		name   string
		target string
		want   string
	}{
		{"AC-4 unknown target", "@missing", "missing"},
		{"AC-5 literal IP target", "192.0.2.1", "dynamic"},
		{"AC-5 literal none target", "none", "dynamic"},
		{"AC-5 cidr target", "@static_g", "cidr"},
		{"AC-5 cidr none target", "@nobody_g", "cidr"},
		{"AC-5 placeholder target", "@empty_g", "placeholder"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tables := map[string]any{
				"edge": makeFilterTableMap("inet", map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", map[string]any{
						"learn": map[string]any{
							"when": map[string]any{"protocol": "udp"},
							"then": map[string]any{
								"add-to-group": map[string]any{"group": tc.target, "field": "source"},
								"accept":       "",
							},
						},
					}, []string{"learn"}),
				}),
			}
			err := verifyFirewallAndPolicy(t, tables, baseGroups)
			if err == nil {
				t.Fatalf("expected error for target %q, got nil", tc.target)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}

	// AC-6: family mismatch between table/rule and dynamic group.
	for _, tc := range []struct {
		name        string
		tableFamily string
		group       string
		want        []string
	}{
		{"ip table targeting ipv6 dynamic", "ip", "@recent6", []string{"IPv4", "IPv6", "recent6"}},
		{"ip6 table targeting ipv4 dynamic", "ip6", "@recent4", []string{"IPv6", "IPv4", "recent4"}},
		{"arp table targeting ipv4 dynamic", "arp", "@recent4", []string{"arp", "recent4"}},
	} {
		t.Run("AC-6/"+tc.name, func(t *testing.T) {
			tables := map[string]any{
				"edge": makeFilterTableMap(tc.tableFamily, map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", map[string]any{
						"learn": map[string]any{
							"then": map[string]any{
								"add-to-group": map[string]any{"group": tc.group, "field": "source"},
								"accept":       "",
							},
						},
					}, []string{"learn"}),
				}),
			}
			err := verifyFirewallAndPolicy(t, tables, baseGroups)
			if err == nil {
				t.Fatalf("expected family mismatch refusal for %s", tc.name)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error = %q, missing %q", err.Error(), w)
				}
			}
		})
	}

	// Writer-present check: read-only table referencing @recent4 without any writer is refused.
	t.Run("writer-present check refused when no writer", func(t *testing.T) {
		tables := map[string]any{
			"edge": makeFilterTableMap("inet", map[string]any{
				"in": makeBaseChainMap("filter", "input", "accept", map[string]any{
					"match_only": map[string]any{
						"when": map[string]any{"source-address": "@recent4"},
						"then": map[string]any{"drop": ""},
					},
				}, []string{"match_only"}),
			}),
		}
		err := verifyFirewallAndPolicy(t, tables, baseGroups)
		if err == nil || !strings.Contains(err.Error(), "no add-to-group writer") {
			t.Fatalf("expected writer-present refusal, got %v", err)
		}
	})

	// Reserved _ze_dyn_ operator chain prefix is refused.
	t.Run("reserved _ze_dyn_ chain name refused", func(t *testing.T) {
		tables := map[string]any{
			"edge": makeFilterTableMap("inet", map[string]any{
				"_ze_dyn_custom": makeBaseChainMap("filter", "input", "accept", map[string]any{
					"ok": map[string]any{"then": map[string]any{"accept": ""}},
				}, []string{"ok"}),
			}),
		}
		err := verifyFirewallAndPolicy(t, tables, baseGroups)
		if err == nil || !strings.Contains(err.Error(), DynamicHelperChainPrefix) {
			t.Fatalf("expected _ze_dyn_ prefix refusal, got %v", err)
		}
	})

	// Bounds: timeout (0/1/86400/86401) and size (0/1/65536/65537).
	for _, tc := range []struct {
		name    string
		timeout int
		size    int
		wantErr bool
	}{
		{"timeout 0 refused", 0, 100, true},
		{"timeout 1 accepted", 1, 100, false},
		{"timeout 86400 accepted", 86400, 100, false},
		{"timeout 86401 refused", 86401, 100, true},
		{"size 0 refused", 60, 0, true},
		{"size 1 accepted", 60, 1, false},
		{"size 65536 accepted", 60, 65536, false},
		{"size 65537 refused", 60, 65537, true},
	} {
		t.Run("bounds/"+tc.name, func(t *testing.T) {
			groups := map[string]any{
				"bounded": dynamicGroupMap("ipv4", tc.timeout, tc.size),
			}
			tables := map[string]any{
				"edge": makeFilterTableMap("inet", map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", map[string]any{
						"learn": map[string]any{
							"then": map[string]any{
								"add-to-group": map[string]any{"group": "@bounded", "field": "source"},
								"accept":       "",
							},
						},
					}, []string{"learn"}),
				}),
			}
			err := verifyFirewallAndPolicy(t, tables, groups)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("expected accept for %s, got %v", tc.name, err)
			}
		})
	}

	// AC-11: allowed companion actions alongside add-to-group.
	for _, tc := range []struct {
		name string
		then map[string]any
	}{
		{"accept", map[string]any{"add-to-group": map[string]any{"group": "@recent4", "field": "source"}, "accept": ""}},
		{"drop", map[string]any{"add-to-group": map[string]any{"group": "@recent4", "field": "source"}, "drop": ""}},
		{"reject", map[string]any{"add-to-group": map[string]any{"group": "@recent4", "field": "source"}, "reject": ""}},
		{"fall-through", map[string]any{"add-to-group": map[string]any{"group": "@recent4", "field": "destination"}}},
		{"modifiers + accept", map[string]any{
			"add-to-group":        map[string]any{"group": "@recent4", "field": "source"},
			"log":                 map[string]any{"prefix": "dyn:"},
			"mark-set":            map[string]any{"value": "0x10"},
			"connection-mark-set": map[string]any{"value": "0x20"},
			"dscp-set":            "ef",
			"counter":             "",
			"accept":              "",
		}},
	} {
		t.Run("AC-11/allowed/"+tc.name, func(t *testing.T) {
			tables := map[string]any{
				"edge": makeFilterTableMap("inet", map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", map[string]any{
						"learn": map[string]any{
							"when": map[string]any{"protocol": "udp"},
							"then": tc.then,
						},
					}, []string{"learn"}),
				}),
			}
			if err := verifyFirewallAndPolicy(t, tables, baseGroups); err != nil {
				t.Fatalf("allowed companion %s failed: %v", tc.name, err)
			}
		})
	}

	// AC-11: refused companion actions and non-filter chains.
	for _, tc := range []struct {
		name      string
		chainType string
		hook      string
		then      map[string]any
		want      string
	}{
		{
			name:      "limit-rate refused",
			chainType: "filter",
			hook:      "input",
			then: map[string]any{
				"add-to-group": map[string]any{"group": "@recent4", "field": "source"},
				"limit-rate":   map[string]any{"rate": "10/second"},
				"accept":       "",
			},
			want: "preceding chain",
		},
		{
			name:      "return refused",
			chainType: "filter",
			hook:      "input",
			then: map[string]any{
				"add-to-group": map[string]any{"group": "@recent4", "field": "source"},
				"return":       "",
			},
			want: "separate terms",
		},
		{
			name:      "jump refused",
			chainType: "filter",
			hook:      "input",
			then: map[string]any{
				"add-to-group": map[string]any{"group": "@recent4", "field": "source"},
				"jump":         "other",
			},
			want: "separate terms",
		},
		{
			name:      "goto refused",
			chainType: "filter",
			hook:      "input",
			then: map[string]any{
				"add-to-group": map[string]any{"group": "@recent4", "field": "source"},
				"goto":         "other",
			},
			want: "separate terms",
		},
		{
			name:      "snat refused",
			chainType: "filter",
			hook:      "input",
			then: map[string]any{
				"add-to-group": map[string]any{"group": "@recent4", "field": "source"},
				"snat":         map[string]any{"to": "192.0.2.1"},
			},
			want: "filter chain",
		},
		{
			name:      "notrack refused",
			chainType: "filter",
			hook:      "input",
			then: map[string]any{
				"add-to-group": map[string]any{"group": "@recent4", "field": "source"},
				"notrack":      "",
			},
			want: "filter chain",
		},
		{
			name:      "nat chain refused",
			chainType: "nat",
			hook:      "postrouting",
			then: map[string]any{
				"add-to-group": map[string]any{"group": "@recent4", "field": "source"},
				"accept":       "",
			},
			want: "filter chain",
		},
	} {
		t.Run("AC-11/refused/"+tc.name, func(t *testing.T) {
			tables := map[string]any{
				"edge": makeFilterTableMap("inet", map[string]any{
					"in":    makeBaseChainMap(tc.chainType, tc.hook, "accept", map[string]any{"t1": map[string]any{"then": tc.then}}, []string{"t1"}),
					"other": map[string]any{"term": map[string]any{"ok": map[string]any{"then": map[string]any{"accept": ""}}}, "term__order": []string{"ok"}},
				}),
			}
			err := verifyFirewallAndPolicy(t, tables, baseGroups)
			if err == nil {
				t.Fatalf("expected refusal for %s, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, missing %q", err.Error(), tc.want)
			}
		})
	}

	// Jump depth boundary: 16 hops accepted, 17 hops refused before apply.
	buildJumpChainTable := func(userHops int, withAddToGroup bool) Table {
		chains := make([]Chain, 0, userHops+2)
		for i := range userHops {
			next := "c" + strconv.Itoa(i+1)
			c := Chain{
				Name:   "c" + strconv.Itoa(i),
				IsBase: i == 0,
				Terms:  []Term{{Name: "j", Actions: []Action{Jump{Target: next}}}},
			}
			if i == 0 {
				c.Type = ChainFilter
				c.Hook = HookInput
				c.Policy = PolicyAccept
			}
			chains = append(chains, c)
		}
		leafChain := Chain{
			Name: "c" + strconv.Itoa(userHops),
			Terms: []Term{{
				Name:    "end",
				Actions: []Action{Accept{}},
			}},
		}
		var sets []Set
		if withAddToGroup {
			sets = []Set{{
				Name:      "pg4_recent",
				Type:      SetTypeIPv4,
				Flags:     SetFlagDynamic | SetFlagTimeout,
				Size:      1024,
				Timeout:   60,
				GroupName: "recent",
			}}
			leafChain.Terms = []Term{{
				Name:            "learn",
				Actions:         []Action{Jump{Target: "_ze_dyn_leaf_act"}},
				SuppressCounter: true,
			}}
			chains = append(chains, leafChain, Chain{
				Name: "_ze_dyn_leaf_act",
				Terms: []Term{
					{Name: "_add", Actions: []Action{AddToGroup{Group: "recent", SetName: "pg4_recent", Family: FamilyIP, Field: DynamicFieldSource, Timeout: 60}}, SuppressCounter: true},
					{Name: "learn", Actions: []Action{Accept{}}},
				},
			})
		} else {
			chains = append(chains, leafChain)
		}
		return Table{Name: "ze_depth", Family: FamilyInet, Chains: chains, Sets: sets}
	}

	t.Run("jump depth 16 accepted", func(t *testing.T) {
		// Base chain + 14 user hops + 1 synthetic _ze_dyn_ helper jump = 16 stack frames (15 hops).
		tbl := buildJumpChainTable(14, true)
		if err := ValidateTables([]Table{tbl}); err != nil {
			t.Fatalf("depth 16 should be accepted, got %v", err)
		}
	})
	t.Run("jump depth 17 refused", func(t *testing.T) {
		// Base chain + 15 user hops + 1 synthetic _ze_dyn_ helper jump = 17 stack frames (16 hops).
		tbl := buildJumpChainTable(15, true)
		err := ValidateTables([]Table{tbl})
		if err == nil {
			t.Fatal("depth 17 must be refused before apply")
		}
		if !strings.Contains(err.Error(), "16") || !strings.Contains(err.Error(), "17") {
			t.Errorf("depth 17 error = %q, want mention of 16 and 17", err.Error())
		}
	})

	// Mixed dynamic + literal + placeholder + multiple dynamic groups helper synthesis check.
	t.Run("mixed dynamic match helper synthesis and SuppressCounter", func(t *testing.T) {
		tables, err := ParseFirewallConfig(marshalFirewallJSON(t, map[string]any{
			"edge": makeFilterTableMap("inet", map[string]any{
				"detect": makeBaseChainMap("filter", "input", "accept", map[string]any{
					"learn1": map[string]any{
						"when": map[string]any{"protocol": "udp"},
						"then": map[string]any{
							"add-to-group": map[string]any{"group": "@recent4", "field": "source"},
							"accept":       "",
						},
					},
					"learn2": map[string]any{
						"when": map[string]any{"protocol": "tcp"},
						"then": map[string]any{
							"add-to-group": map[string]any{"group": "@standby_g", "field": "source"},
							"accept":       "",
						},
					},
				}, []string{"learn1", "learn2"}),
				"filter": makeBaseChainMap("filter", "forward", "accept", map[string]any{
					"mixed": map[string]any{
						"when": map[string]any{
							"source-address": []string{"@recent4", "@standby_g", "@empty_g", "10.0.0.0/8"},
						},
						"then": map[string]any{"drop": ""},
					},
				}, []string{"mixed"}),
			}),
		}), policygroup.FromSection(map[string]any{"address-group": baseGroups}))
		if err != nil {
			t.Fatalf("ParseFirewallConfig mixed dynamic: %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables mixed dynamic: %v", err)
		}
		tbl := tables[0]
		if countOperatorChains(tbl.Chains) != 2 {
			t.Fatalf("operator chains = %d, want 2", countOperatorChains(tbl.Chains))
		}
		// Operator chain "filter" has 1 term ("mixed") jumping to a _ze_dyn_ src chain with SuppressCounter=true.
		var filterChain *Chain
		for i := range tbl.Chains {
			if tbl.Chains[i].Name == "filter" {
				filterChain = &tbl.Chains[i]
			}
		}
		if filterChain == nil || len(filterChain.Terms) != 1 {
			t.Fatalf("filter chain terms = %+v, want 1", filterChain)
		}
		if !filterChain.Terms[0].SuppressCounter {
			t.Error("operator dispatch jump rule must set SuppressCounter=true")
		}
		// Count non-suppressed rules across helper chains for "mixed": must be exactly 1.
		counted := 0
		for _, ch := range tbl.Chains {
			if !IsDynamicHelperChain(ch.Name) {
				continue
			}
			for _, term := range ch.Terms {
				if term.Name == "mixed" && !term.SuppressCounter {
					counted++
				}
			}
		}
		if counted != 1 {
			t.Errorf("counted action rules for 'mixed' = %d, want 1", counted)
		}
	})
}

// VALIDATES: AC-12 (Decision 13) -- invert yes on any dynamic address group
// (standalone, beside a literal, or as add-to-group target) is refused via
// firewall VerifyConfig with an *opererr.Error naming the group, Linux
// NFT_LOOKUP_F_INV empty-set behavior, and the fix, while invert yes on cidr
// remains valid.
// PREVENTS: inverted dynamic sets reaching kernel lowering.
func TestDynamicInvertRefused(t *testing.T) {
	dynInv := dynamicGroupMap("ipv4", 60, 4096)
	dynInv["invert"] = "yes"
	groups := map[string]any{
		"dyn_inv":  dynInv,
		"cidr_inv": map[string]any{"cidr": []string{"10.0.0.0/8"}, "invert": "yes"},
	}

	for _, tc := range []struct {
		name   string
		tables map[string]any
	}{
		{
			name: "standalone match",
			tables: map[string]any{
				"edge": makeFilterTableMap("inet", map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", map[string]any{
						"m": map[string]any{
							"when": map[string]any{"source-address": "@dyn_inv"},
							"then": map[string]any{"drop": ""},
						},
					}, []string{"m"}),
				}),
			},
		},
		{
			name: "beside literal",
			tables: map[string]any{
				"edge": makeFilterTableMap("inet", map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", map[string]any{
						"m": map[string]any{
							"when": map[string]any{"source-address": []string{"@dyn_inv", "192.0.2.0/24"}},
							"then": map[string]any{"drop": ""},
						},
					}, []string{"m"}),
				}),
			},
		},
		{
			name: "add-to-group target",
			tables: map[string]any{
				"edge": makeFilterTableMap("inet", map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", map[string]any{
						"w": map[string]any{
							"then": map[string]any{
								"add-to-group": map[string]any{"group": "@dyn_inv", "field": "source"},
								"accept":       "",
							},
						},
					}, []string{"w"}),
				}),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyFirewallAndPolicy(t, tc.tables, groups)
			if err == nil {
				t.Fatalf("expected Decision 13 refusal for %s", tc.name)
			}
			opErr, isOp := errors.AsType[*opererr.Error](err)
			if !isOp {
				t.Fatalf("expected *opererr.Error (wrapped or direct), got %T: %v", err, err)
			}
			for _, want := range []string{"dyn_inv", "NFT_LOOKUP_F_INV", "invert"} {
				if !strings.Contains(opErr.Error(), want) {
					t.Errorf("refusal missing %q: %s", want, opErr.Error())
				}
			}
		})
	}

	// invert yes on cidr remains valid.
	cidrTables := map[string]any{
		"edge": makeFilterTableMap("inet", map[string]any{
			"in": makeBaseChainMap("filter", "input", "accept", map[string]any{
				"m": map[string]any{
					"when": map[string]any{"source-address": "@cidr_inv"},
					"then": map[string]any{"drop": ""},
				},
			}, []string{"m"}),
		}),
	}
	if err := verifyFirewallAndPolicy(t, cidrTables, groups); err != nil {
		t.Fatalf("invert yes on cidr must remain valid, got %v", err)
	}
}

// VALIDATES: AC-14 (Decision 14) -- referencing the same dynamic address group
// from two firewall tables (match+match, match+write, write+write) is refused
// with an *opererr.Error naming the group, both conflicting tables, Linux's
// table-scoped set limit, and the single-inet-table fix; multiple chains in one
// table and distinct dynamic groups in two tables are accepted.
// PREVENTS: cross-table dynamic group references failing silently or splitting
// kernel state across two tables.
func TestDynamicSingleTableEnforced(t *testing.T) {
	groups := map[string]any{
		"shared":  dynamicGroupMap("ipv4", 60, 4096),
		"other_a": dynamicGroupMap("ipv4", 60, 1024),
		"other_b": dynamicGroupMap("ipv4", 60, 1024),
	}

	writeTerm := func(group string) map[string]any {
		return map[string]any{
			"w": map[string]any{
				"when": map[string]any{"protocol": "udp"},
				"then": map[string]any{
					"add-to-group": map[string]any{"group": "@" + group, "field": "source"},
					"accept":       "",
				},
			},
		}
	}
	matchTerm := func(group string) map[string]any {
		return map[string]any{
			"m": map[string]any{
				"when": map[string]any{"source-address": "@" + group},
				"then": map[string]any{"drop": ""},
			},
		}
	}

	for _, tc := range []struct {
		name   string
		tables map[string]any
	}{
		{
			name: "write+write across two tables",
			tables: map[string]any{
				"t1": makeFilterTableMap("inet", map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", writeTerm("shared"), []string{"w"}),
				}),
				"t2": makeFilterTableMap("inet", map[string]any{
					"fwd": makeBaseChainMap("filter", "forward", "accept", writeTerm("shared"), []string{"w"}),
				}),
			},
		},
		{
			name: "write+match across two tables",
			tables: map[string]any{
				"t1": makeFilterTableMap("inet", map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", writeTerm("shared"), []string{"w"}),
				}),
				"t2": makeFilterTableMap("inet", map[string]any{
					"fwd": makeBaseChainMap("filter", "forward", "accept", matchTerm("shared"), []string{"m"}),
				}),
			},
		},
		{
			name: "match+match across two tables",
			tables: map[string]any{
				"t1": makeFilterTableMap("inet", map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", matchTerm("shared"), []string{"m"}),
				}),
				"t2": makeFilterTableMap("inet", map[string]any{
					"fwd": makeBaseChainMap("filter", "forward", "accept", matchTerm("shared"), []string{"m"}),
				}),
			},
		},
	} {
		t.Run("refused/"+tc.name, func(t *testing.T) {
			err := verifyFirewallAndPolicy(t, tc.tables, groups)
			if err == nil {
				t.Fatalf("expected Decision 14 refusal for %s", tc.name)
			}
			opErr, isOp := errors.AsType[*opererr.Error](err)
			if !isOp {
				t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
			}
			for _, want := range []string{"shared", "t1", "t2", "one", "inet"} {
				if !strings.Contains(opErr.Error(), want) {
					t.Errorf("refusal missing %q: %s", want, opErr.Error())
				}
			}
		})
	}

	// Multiple chains (writer A, read-only B, writer C) in ONE inet table accepted.
	t.Run("accepted/multiple chains in one inet table", func(t *testing.T) {
		tables := map[string]any{
			"edge": makeFilterTableMap("inet", map[string]any{
				"detect_a": makeBaseChainMap("filter", "input", "accept", writeTerm("shared"), []string{"w"}),
				"filter_b": makeBaseChainMap("filter", "forward", "accept", matchTerm("shared"), []string{"m"}),
				"detect_c": makeBaseChainMap("filter", "output", "accept", writeTerm("shared"), []string{"w"}),
			}),
		}
		if err := verifyFirewallAndPolicy(t, tables, groups); err != nil {
			t.Fatalf("multiple chains in one inet table should succeed, got %v", err)
		}
	})

	// Distinct dynamic groups in two tables accepted.
	t.Run("accepted/distinct dynamic groups in two tables", func(t *testing.T) {
		tables := map[string]any{
			"t1": makeFilterTableMap("inet", map[string]any{
				"in": makeBaseChainMap("filter", "input", "accept", writeTerm("other_a"), []string{"w"}),
			}),
			"t2": makeFilterTableMap("inet", map[string]any{
				"fwd": makeBaseChainMap("filter", "forward", "accept", writeTerm("other_b"), []string{"w"}),
			}),
		}
		if err := verifyFirewallAndPolicy(t, tables, groups); err != nil {
			t.Fatalf("distinct dynamic groups in two tables should succeed, got %v", err)
		}
	})
}

// VALIDATES: multi-alternative dynamic match helper dispatch refuses Return and
// Goto (which would change control-flow semantics inside a jumped _ze_dyn_
// helper chain), while permitting Accept, Drop, Limit, and Jump; and
// ValidateTables enforces the same invariant directly on _ze_dyn_ helper chains.
// PREVENTS: silent miscompilation where return/goto inside a jumped _ze_dyn_
// helper chain falls through to subsequent terms in the operator chain.
func TestDynamicMultiBranchDispatchRefusesReturnAndGoto(t *testing.T) {
	groups := map[string]any{
		"recent4":   dynamicGroupMap("ipv4", 60, 1024),
		"standby_g": dynamicGroupMap("ipv4", 60, 1024),
	}
	buildTables := func(thenMap map[string]any) map[string]any {
		return map[string]any{
			"edge": makeFilterTableMap("inet", map[string]any{
				"detect": makeBaseChainMap("filter", "input", "accept", map[string]any{
					"w1": map[string]any{
						"when": map[string]any{"protocol": "udp"},
						"then": map[string]any{
							"add-to-group": map[string]any{"group": "@recent4", "field": "source"},
							"accept":       "",
						},
					},
					"w2": map[string]any{
						"when": map[string]any{"protocol": "tcp"},
						"then": map[string]any{
							"add-to-group": map[string]any{"group": "@standby_g", "field": "source"},
							"accept":       "",
						},
					},
				}, []string{"w1", "w2"}),
				"sub": map[string]any{
					"term": map[string]any{
						"mixed": map[string]any{
							"when": map[string]any{
								"source-address": []string{"@recent4", "@standby_g"},
							},
							"then": thenMap,
						},
					},
				},
				"target": map[string]any{
					"term": map[string]any{
						"ok": map[string]any{
							"then": map[string]any{"accept": ""},
						},
					},
				},
			}),
		}
	}

	for _, tc := range []struct {
		name    string
		thenMap map[string]any
		wantErr string
	}{
		{name: "return refused", thenMap: map[string]any{"return": ""}, wantErr: "return"},
		{name: "goto refused", thenMap: map[string]any{"goto": "target"}, wantErr: "goto"},
		{name: "accept allowed", thenMap: map[string]any{"accept": ""}},
		{name: "drop allowed", thenMap: map[string]any{"drop": ""}},
		{name: "limit-rate allowed", thenMap: map[string]any{"limit-rate": "10/second", "accept": ""}},
		{name: "jump allowed", thenMap: map[string]any{"jump": "target"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyFirewallAndPolicy(t, buildTables(tc.thenMap), groups)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error mentioning %q, got nil", tc.wantErr)
				}
				if _, isOp := errors.AsType[*opererr.Error](err); !isOp {
					t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("error %q does not mention %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected acceptance for %s, got %v", tc.name, err)
			}
		})
	}

	// Direct ValidateTables guard on synthetic _ze_dyn_ helper chains.
	t.Run("ValidateTables refuses return in helper chain", func(t *testing.T) {
		tbl := Table{
			Name:   "ze_edge",
			Family: FamilyInet,
			Chains: []Chain{
				{
					Name:   "in",
					IsBase: true,
					Type:   ChainFilter,
					Hook:   HookInput,
					Policy: PolicyAccept,
					Terms:  []Term{{Name: "t", Actions: []Action{Jump{Target: "_ze_dyn_abc_act"}}}},
				},
				{
					Name:  "_ze_dyn_abc_act",
					Terms: []Term{{Name: "t", Actions: []Action{Return{}}}},
				},
			},
		}
		if err := ValidateTables([]Table{tbl}); err == nil {
			t.Fatal("ValidateTables must refuse Return inside _ze_dyn_ helper chain")
		}
	})
	t.Run("ValidateTables refuses goto to operator chain in helper chain", func(t *testing.T) {
		tbl := Table{
			Name:   "ze_edge",
			Family: FamilyInet,
			Chains: []Chain{
				{
					Name:   "in",
					IsBase: true,
					Type:   ChainFilter,
					Hook:   HookInput,
					Policy: PolicyAccept,
					Terms:  []Term{{Name: "t", Actions: []Action{Jump{Target: "_ze_dyn_abc_act"}}}},
				},
				{
					Name:  "target",
					Terms: []Term{{Name: "ok", Actions: []Action{Accept{}}}},
				},
				{
					Name:  "_ze_dyn_abc_act",
					Terms: []Term{{Name: "t", Actions: []Action{Goto{Target: "target"}}}},
				},
			},
		}
		if err := ValidateTables([]Table{tbl}); err == nil {
			t.Fatal("ValidateTables must refuse Goto to operator chain inside _ze_dyn_ helper chain")
		}
	})
}

// VALIDATES: when a term has no source-address or destination-address leaf, a
// family-restricted match (icmpv6-type or icmp-type) conflicting with
// add-to-group's dynamic group family returns a clear *opererr.Error naming
// both families with no empty leaf name.
// PREVENTS: broken error formatting with an empty leaf name on family conflict.
func TestDynamicAddToGroupICMPFamilyConflictError(t *testing.T) {
	groups := map[string]any{
		"recent4": dynamicGroupMap("ipv4", 60, 1024),
		"recent6": dynamicGroupMap("ipv6", 60, 1024),
	}
	for _, tc := range []struct {
		name  string
		when  map[string]any
		group string
	}{
		{
			name:  "icmpv6-type with ipv4 add-to-group",
			when:  map[string]any{"icmpv6-type": "echo-request"},
			group: "@recent4",
		},
		{
			name:  "icmp-type with ipv6 add-to-group",
			when:  map[string]any{"icmp-type": "echo-request"},
			group: "@recent6",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tables := map[string]any{
				"edge": makeFilterTableMap("inet", map[string]any{
					"in": makeBaseChainMap("filter", "input", "accept", map[string]any{
						"learn": map[string]any{
							"when": tc.when,
							"then": map[string]any{
								"add-to-group": map[string]any{"group": tc.group, "field": "source"},
								"accept":       "",
							},
						},
					}, []string{"learn"}),
				}),
			}
			err := verifyFirewallAndPolicy(t, tables, groups)
			if err == nil {
				t.Fatalf("expected family conflict error for %s, got nil", tc.name)
			}
			opErr, isOp := errors.AsType[*opererr.Error](err)
			if !isOp {
				t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
			}
			msg := opErr.Error()
			if strings.Contains(msg, "  ") {
				t.Errorf("error has empty leaf placeholder double-space: %q", msg)
			}
			for _, want := range []string{"add-to-group", "IPv4", "IPv6"} {
				if !strings.Contains(msg, want) {
					t.Errorf("error %q missing %q", msg, want)
				}
			}
		})
	}
}

// VALIDATES: Linux nft_socket_validate hook enforcement for socket-transparent:
// accepted on prerouting, input, and output base chains, on unreferenced
// regular chains, and on regular chains reached only from prerouting, input, or
// output; refused on forward, postrouting, ingress, and egress base chains and
// on regular chains reached via jump or goto from disallowed hooks (including
// multi-hop and cyclic graphs), returning an *opererr.Error naming table,
// chain, term, offending hook, allowed hooks, and concrete fix.
// PREVENTS: socket-transparent rules on forward or postrouting passing verify
// and failing at kernel apply.
func TestValidateSocketTransparentHooks(t *testing.T) {
	makeBaseTable := func(hook ChainHook) []Table {
		return []Table{{
			Name:   "ze_intercept",
			Family: FamilyInet,
			Chains: []Chain{{
				Name:   "c1",
				IsBase: true,
				Type:   ChainFilter,
				Hook:   hook,
				Policy: PolicyAccept,
				Terms: []Term{{
					Name:    "sock",
					Matches: []Match{MatchSocketTransparent{}},
					Actions: []Action{Accept{}},
				}},
			}},
		}}
	}

	for _, hook := range []ChainHook{HookPrerouting, HookInput, HookOutput} {
		t.Run("base_allowed_"+hook.String(), func(t *testing.T) {
			if err := ValidateTables(makeBaseTable(hook)); err != nil {
				t.Fatalf("expected socket-transparent on hook %s to pass, got: %v", hook, err)
			}
		})
	}

	for _, hook := range []ChainHook{HookForward, HookPostrouting, HookIngress, HookEgress} {
		t.Run("base_refused_"+hook.String(), func(t *testing.T) {
			err := ValidateTables(makeBaseTable(hook))
			opErr := requireOperErr(t, err)
			msg := opErr.Error()
			for _, want := range []string{"intercept", "c1", "sock", hook.String(), "prerouting, input, or output", "edit firewall table intercept chain c1 term sock"} {
				if !strings.Contains(msg, want) {
					t.Errorf("error %q missing %q", msg, want)
				}
			}
		})
	}

	t.Run("unreferenced_regular_chain_allowed", func(t *testing.T) {
		tables := []Table{{
			Name:   "ze_intercept",
			Family: FamilyInet,
			Chains: []Chain{{
				Name:   "unused_helper",
				IsBase: false,
				Terms: []Term{{
					Name:    "sock",
					Matches: []Match{MatchSocketTransparent{}},
					Actions: []Action{Accept{}},
				}},
			}},
		}}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("expected unreferenced regular chain with socket-transparent to pass, got: %v", err)
		}
	})

	t.Run("regular_chain_reached_only_from_allowed_hooks_accepted", func(t *testing.T) {
		tables := []Table{{
			Name:   "ze_intercept",
			Family: FamilyInet,
			Chains: []Chain{
				{
					Name:   "pre",
					IsBase: true,
					Type:   ChainFilter,
					Hook:   HookPrerouting,
					Policy: PolicyAccept,
					Terms:  []Term{{Name: "j1", Actions: []Action{Jump{Target: "helper"}}}},
				},
				{
					Name:   "in",
					IsBase: true,
					Type:   ChainFilter,
					Hook:   HookInput,
					Policy: PolicyAccept,
					Terms:  []Term{{Name: "j2", Actions: []Action{Goto{Target: "helper"}}}},
				},
				{
					Name:   "out",
					IsBase: true,
					Type:   ChainFilter,
					Hook:   HookOutput,
					Policy: PolicyAccept,
					Terms:  []Term{{Name: "j3", Actions: []Action{Jump{Target: "mid"}}}},
				},
				{
					Name:   "mid",
					IsBase: false,
					Terms:  []Term{{Name: "j4", Actions: []Action{Goto{Target: "helper"}}}},
				},
				{
					Name:   "helper",
					IsBase: false,
					Terms: []Term{{
						Name:    "sock",
						Matches: []Match{MatchSocketTransparent{}},
						Actions: []Action{Accept{}},
					}},
				},
			},
		}}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("expected regular chain reached only from prerouting/input/output to pass, got: %v", err)
		}
	})

	for _, tc := range []struct {
		name   string
		hook   ChainHook
		action Action
	}{
		{"jump_from_forward", HookForward, Jump{Target: "mid"}},
		{"goto_from_forward", HookForward, Goto{Target: "mid"}},
		{"jump_from_postrouting", HookPostrouting, Jump{Target: "mid"}},
		{"goto_from_postrouting", HookPostrouting, Goto{Target: "mid"}},
	} {
		t.Run("regular_chain_refused_"+tc.name, func(t *testing.T) {
			tables := []Table{{
				Name:   "ze_intercept",
				Family: FamilyInet,
				Chains: []Chain{
					{
						Name:   "pre",
						IsBase: true,
						Type:   ChainFilter,
						Hook:   HookPrerouting,
						Policy: PolicyAccept,
						Terms:  []Term{{Name: "j_ok", Actions: []Action{Jump{Target: "helper"}}}},
					},
					{
						Name:   "bad_base",
						IsBase: true,
						Type:   ChainFilter,
						Hook:   tc.hook,
						Policy: PolicyAccept,
						Terms:  []Term{{Name: "j_bad", Actions: []Action{tc.action}}},
					},
					{
						Name:   "mid",
						IsBase: false,
						Terms: []Term{
							{Name: "loop", Actions: []Action{Jump{Target: "mid"}}},
							{Name: "to_helper", Actions: []Action{Goto{Target: "helper"}}},
						},
					},
					{
						Name:   "helper",
						IsBase: false,
						Terms: []Term{{
							Name:    "sock",
							Matches: []Match{MatchSocketTransparent{}},
							Actions: []Action{Accept{}},
						}},
					},
				},
			}}
			err := ValidateTables(tables)
			opErr := requireOperErr(t, err)
			msg := opErr.Error()
			for _, want := range []string{
				"intercept",
				"helper",
				"sock",
				"bad_base",
				tc.hook.String(),
				"prerouting, input, or output",
				"edit firewall table intercept chain helper term sock",
			} {
				if !strings.Contains(msg, want) {
					t.Errorf("error %q missing %q", msg, want)
				}
			}
		})
	}
}

// VALIDATES: AC-2, AC-4 -- validateMatch checks MatchTCPFlags invariants:
// refuses (Flags == 0 && Mask == 0) and (Mask != 0 && Flags&^Mask != 0) with
// *opererr.Error while keeping (Flags != 0 && Mask == 0), (Flags == 0 &&
// Mask != 0), and (Flags&^Mask == 0) valid.
// PREVENTS: empty TCP flag predicates matching every packet or unsatisfiable
// flag bits outside mask reaching backends.
func TestValidateMatchTCPFlags(t *testing.T) {
	valid := []struct {
		name  string
		match MatchTCPFlags
	}{
		{"shorthand mask zero", MatchTCPFlags{Flags: TCPFlagSYN, Mask: 0}},
		{"exact mask", MatchTCPFlags{Flags: TCPFlagSYN | TCPFlagACK, Mask: TCPFlagSYN | TCPFlagACK}},
		{"subset flags under mask", MatchTCPFlags{Flags: TCPFlagSYN, Mask: TCPFlagSYN | TCPFlagRST}},
		{"none under mask", MatchTCPFlags{Flags: 0, Mask: TCPFlagSYN | TCPFlagRST}},
	}
	for _, tc := range valid {
		t.Run("valid_"+tc.name, func(t *testing.T) {
			tbl := makeTable(FamilyInet)
			tbl.Chains[0].Terms[0].Matches = []Match{tc.match}
			if err := ValidateTables([]Table{tbl}); err != nil {
				t.Fatalf("expected valid, got %v", err)
			}
		})
	}

	invalid := []struct {
		name  string
		match MatchTCPFlags
		want  string
	}{
		{"both zero", MatchTCPFlags{Flags: 0, Mask: 0}, "empty flags and mask"},
		{"flags outside mask", MatchTCPFlags{Flags: TCPFlagSYN | TCPFlagACK, Mask: TCPFlagSYN}, "bits outside its mask"},
	}
	for _, tc := range invalid {
		t.Run("invalid_"+tc.name, func(t *testing.T) {
			tbl := makeTable(FamilyInet)
			tbl.Name = "ze_edge"
			tbl.Chains[0].Terms[0].Matches = []Match{tc.match}
			err := ValidateTables([]Table{tbl})
			opErr := requireOperErr(t, err)
			msg := opErr.Error()
			if !strings.Contains(msg, tc.want) {
				t.Errorf("error %q missing %q", msg, tc.want)
			}
			if !strings.Contains(msg, "edge") || strings.Contains(msg, "ze_edge") {
				t.Errorf("error %q should name bare table edge without ze_ prefix", msg)
			}
		})
	}
}
