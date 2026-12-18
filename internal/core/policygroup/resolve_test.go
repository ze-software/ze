// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: resolve.go -- address groups in policy

package policygroup

import (
	"encoding/json"
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

func fixtureGroups() map[string]any {
	return map[string]any{
		"noc":        map[string]any{"cidr": []string{"198.51.100.0/24", "2001:db8:100::/48", "192.0.2.7"}},
		"quarantine": map[string]any{"cidr": "none"},
		"standby":    map[string]any{},
		"spare":      map[string]any{"cidr": []string{}},
		"r":          map[string]any{"fixture-src": "live"},
		"failed":     map[string]any{"fixture-src": "missing"},
	}
}

func section(groups map[string]any) Lookup {
	return FromSection(map[string]any{"address-group": groups})
}

func registry(groups map[string]any) Lookup {
	return FromLookupData(func(kind, name string) (map[string]any, bool) {
		if kind != "address-group" {
			return nil, false
		}
		group, ok := groups[name].(map[string]any)
		return group, ok
	})
}

func resolved(t *testing.T, lookup Lookup, members ...string) Resolution {
	t.Helper()
	got, err := Resolve("from", members, lookup)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func refused(t *testing.T, lookup Lookup, members []string, words ...string) {
	t.Helper()
	got, err := Resolve("from", members, lookup)
	if err == nil || !reflect.DeepEqual(got, Resolution{}) {
		t.Fatalf("%v: want refusal without partial result, got %+v, %v", members, got, err)
	}
	for _, word := range words {
		if !strings.Contains(err.Error(), word) {
			t.Errorf("%v: missing %q in %v", members, word, err)
		}
	}
}

func checkFamilies(t *testing.T, lookup Lookup) {
	t.Helper()
	got := resolved(t, lookup, "@noc", "192.0.2.0/24")
	v4 := []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("192.0.2.7/32"), netip.MustParsePrefix("192.0.2.0/24")}
	v6 := []netip.Prefix{netip.MustParsePrefix("2001:db8:100::/48")}
	if !slices.Equal(got.IPv4, v4) || !slices.Equal(got.IPv6, v6) {
		t.Fatalf("family expansion %+v", got)
	}
	if len(got.Values) != 2 || got.Values[0].Token != "@noc" || got.Values[0].Kind != "group" ||
		!slices.Equal(got.Values[0].IPv4, v4[:2]) || !slices.Equal(got.Values[0].IPv6, v6) ||
		got.Values[1].Kind != "literal" || !slices.Equal(got.Values[1].IPv4, v4[2:]) {
		t.Fatalf("token expansion %+v", got.Values)
	}
}

// VALIDATES: each family expands in written order.
// PREVENTS: merging a host with a later encompassing prefix.
func TestResolvePerFamily(t *testing.T) {
	checkFamilies(t, section(fixtureGroups()))
}

// VALIDATES: the plugin JSON shape and the registry give the same entries.
// PREVENTS: losing members during delivery.
func TestResolveFromDecodedSection(t *testing.T) {
	data, err := json.Marshal(map[string]any{"address-group": fixtureGroups()})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	checkFamilies(t, FromSection(decoded))
}

// VALIDATES: the registry lookup receives the list kind and name.
// PREVENTS: a second definition registry.
func TestResolveFromLookupData(t *testing.T) {
	checkFamilies(t, registry(fixtureGroups()))
}

// VALIDATES: a lookup miss fails the whole list.
// PREVENTS: silently ignoring an unknown group.
func TestResolveUnknownNameIsError(t *testing.T) {
	refused(t, section(fixtureGroups()), []string{"@noc", "@missing"}, "set policy address-group missing cidr <prefix>, or delete from @missing")
}

// VALIDATES: only the sole none token denotes literal nobody.
// PREVENTS: conflating explicit nobody and a missing list.
func TestResolveNone(t *testing.T) {
	lookup := section(fixtureGroups())
	got := resolved(t, lookup, "none")
	if !got.LiteralNone || len(got.IPv4)+len(got.IPv6) != 0 || got.Values[0].Kind != "literal-none" {
		t.Fatalf("literal nobody %+v", got)
	}
	refused(t, lookup, []string{"@noc", "none"}, "none")
	refused(t, lookup, nil, "from is an empty list")
}

// VALIDATES: groups holding none remain identifiable even beside placeholders.
// PREVENTS: refusing such a list as entirely empty.
func TestResolveNamesNobodyGroup(t *testing.T) {
	got := resolved(t, section(fixtureGroups()), "@standby", "@quarantine")
	if got.LiteralNone || len(got.IPv4)+len(got.IPv6) != 0 || !slices.Equal(got.NobodyGroups, []string{"quarantine"}) || got.Values[1].Kind != "group-none" {
		t.Fatalf("named nobody %+v", got)
	}
}

// VALIDATES: a placeholder has its own contribution.
// PREVENTS: a literal being assigned to a preceding empty key.
func TestResolveNamesEmptyGroup(t *testing.T) {
	got := resolved(t, section(fixtureGroups()), "@standby", "10.0.0.0/8")
	if !slices.Equal(got.EmptyGroups, []string{"standby"}) || got.Values[0].Kind != "empty-group" || !slices.Equal(got.IPv4, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}) {
		t.Fatalf("placeholder %+v", got)
	}
}

// VALIDATES: all empty groups appear in one refusal.
// PREVENTS: accepting a restriction that has no member.
func TestResolveOnlyEmptyIsError(t *testing.T) {
	refused(t, section(fixtureGroups()), []string{"@standby", "@spare"}, "names only empty address groups", "@standby", "@spare")
}

// VALIDATES: missing input is distinct from an unknown group.
// PREVENTS: prescribing a policy change to fix a delivery problem.
func TestResolveAbsentSectionIsError(t *testing.T) {
	refused(t, FromSection(nil), []string{"@noc"}, "policy section was not delivered", "declare policy")
}

func init() {
	if err := RegisterSource("fixture-src", fixtureResolver); err != nil {
		panic("BUG: policygroup fixture: " + err.Error())
	}
	if err := RegisterPacketSetSource("fixture-dyn", fixturePacketSetParser); err != nil {
		panic("BUG: policygroup packet-set fixture: " + err.Error())
	}
}

func fixturePacketSetParser(_, name string, group map[string]any) (PacketSetSpec, error) {
	cfg, ok := group["fixture-dyn"].(map[string]any)
	if !ok {
		return PacketSetSpec{}, errors.New("fixture-dyn requires a config map")
	}
	fam, _ := cfg["family"].(string)
	if fam != "ipv4" && fam != "ipv6" {
		return PacketSetSpec{}, errors.New("fixture-dyn requires ipv4 or ipv6 family")
	}
	return PacketSetSpec{
		Name:    name,
		Source:  "fixture-dyn",
		Family:  fam,
		Size:    4096,
		Timeout: 60,
	}, nil
}

func fixtureResolver(_ string, group map[string]any) ([]netip.Prefix, error) {
	if group["fixture-src"] == "missing" {
		return nil, errors.New("nothing stored")
	}
	return []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}, nil
}

// VALIDATES: a live source supplies members only to a live reader.
// PREVENTS: freezing a dynamic answer in a static projection.
func TestMemberSourceRegistry(t *testing.T) {
	lookup := section(fixtureGroups())
	got := resolved(t, lookup, "@r")
	if !slices.Equal(got.IPv4, []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}) {
		t.Fatalf("live group %+v", got)
	}
	if _, err := ResolveStatic("from", []string{"@failed"}, lookup); err == nil || !strings.Contains(err.Error(), "fixture-src") || strings.Contains(err.Error(), "nothing stored") {
		t.Fatalf("static resolution reached resolver: %v", err)
	}
}

// VALIDATES: registration rejects duplicate nodes.
// PREVENTS: link order deciding which resolver runs.
func TestMemberSourceDuplicateRefused(t *testing.T) {
	if err := RegisterSource("fixture-src", fixtureResolver); err == nil || !strings.Contains(err.Error(), "fixture-src") {
		t.Fatalf("duplicate registration: %v", err)
	}
}

// VALIDATES: a source error names the group and underlying cause.
// PREVENTS: interpreting unavailable data as nobody.
func TestMemberSourceErrorIsResolutionError(t *testing.T) {
	refused(t, section(fixtureGroups()), []string{"@failed"}, "failed", "nothing stored")
}

// VALIDATES: inversion applies per represented family before adding siblings.
// PREVENTS: missing families becoming universal, or full coverage becoming a placeholder.
func TestAddressGroupInversion(t *testing.T) {
	groups := map[string]any{
		"outside": map[string]any{"invert": "yes", "cidr": []string{"0.0.0.0/2", "64.0.0.0/2", "0.0.0.0/3", "::/0"}},
		"full":    map[string]any{"invert": "yes", "cidr": "0.0.0.0/0"},
		"high":    map[string]any{"invert": "yes", "cidr": "::/1"},
	}
	got := resolved(t, section(groups), "@outside", "10.0.0.1")
	if !reflect.DeepEqual(got, resolved(t, registry(groups), "@outside", "10.0.0.1")) ||
		!slices.Equal(got.IPv4, []netip.Prefix{netip.MustParsePrefix("128.0.0.0/1"), netip.MustParsePrefix("10.0.0.1/32")}) ||
		len(got.IPv6) != 0 || !got.Values[0].HasIPv6 || !got.Values[0].Inverted {
		t.Fatalf("inverted %+v", got)
	}
	full := resolved(t, section(groups), "@full")
	if !slices.Equal(full.EmptyComplements, []string{"full"}) || full.Values[0].HasIPv6 || !full.Values[0].HasIPv4 || len(full.IPv4)+len(full.IPv6) != 0 {
		t.Fatalf("empty complement %+v", full)
	}
	high := resolved(t, section(groups), "@high")
	if !slices.Equal(high.IPv6, []netip.Prefix{netip.MustParsePrefix("8000::/1")}) || len(high.IPv4) != 0 {
		t.Fatalf("IPv6 complement %+v", high)
	}
	for _, group := range []map[string]any{
		{"invert": "yes"},
		{"invert": "yes", "cidr": "none"},
		{"cidr": "10.0.0.1", "fixture-src": "live"},
		{"cidr": "@noc"},
		{"cidr": []string{"10.0.0.0/8", "10.0.0.1/24"}},
	} {
		groups["bad"] = group
		refused(t, section(groups), []string{"@bad"}, "bad")
	}
}

// VALIDATES: Decision 13 refuses invert yes on any packet-set (dynamic) address
// group with an opererr naming the group, the Linux NFT_LOOKUP_F_INV empty-set
// limit, and the fix, while preserving invert yes on cidr and stored sources.
// PREVENTS: an empty dynamic kernel set inverting to match every packet.
func TestDynamicInvertRefused(t *testing.T) {
	groups := map[string]any{
		"dyn_inv": map[string]any{
			"fixture-dyn": map[string]any{"family": "ipv4"},
			"invert":      "yes",
		},
		"dyn_ok": map[string]any{
			"fixture-dyn": map[string]any{"family": "ipv4"},
			"invert":      "no",
		},
		"cidr_inv": map[string]any{
			"cidr":   []string{"10.0.0.0/8"},
			"invert": "yes",
		},
		"stored_inv": map[string]any{
			"fixture-src": "live",
			"invert":      "yes",
		},
	}

	dynInv, ok := groups["dyn_inv"].(map[string]any)
	if !ok {
		t.Fatal("dyn_inv fixture not a map")
	}
	dynOk, ok := groups["dyn_ok"].(map[string]any)
	if !ok {
		t.Fatal("dyn_ok fixture not a map")
	}
	_, err := Source("dyn_inv", dynInv)
	if err == nil {
		t.Fatal("expected refusal for invert yes on dynamic group")
	}
	opErr, isOp := errors.AsType[*opererr.Error](err)
	if !isOp {
		t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
	}
	for _, want := range []string{"dyn_inv", "NFT_LOOKUP_F_INV", "set->nelems > 0", "invert", "cidr"} {
		if !strings.Contains(opErr.Error(), want) {
			t.Errorf("refusal missing %q: %s", want, opErr.Error())
		}
	}

	if _, _, err := ParsePacketSet("dyn_inv", dynInv); err == nil {
		t.Fatal("ParsePacketSet must refuse invert yes on dynamic group")
	}
	if _, err := ResolveWithPacketSets("source-address", []string{"@dyn_inv"}, section(groups)); err == nil {
		t.Fatal("ResolveWithPacketSets must refuse invert yes on dynamic group")
	}

	if node, err := Source("dyn_ok", dynOk); err != nil || node != "fixture-dyn" {
		t.Fatalf("dyn_ok Source = (%q, %v), want (fixture-dyn, nil)", node, err)
	}
	if got := resolved(t, section(groups), "@cidr_inv"); len(got.IPv4) == 0 {
		t.Fatalf("cidr invert yes should still work, got %+v", got)
	}
	if got := resolved(t, section(groups), "@stored_inv"); len(got.IPv4) == 0 {
		t.Fatalf("stored source invert yes should still work, got %+v", got)
	}
}

// VALIDATES: ResolveWithPacketSets returns ordinary prefixes, stored-feed
// dependencies, and deduplicated packet-set descriptors while prefixes-only
// Resolve and ResolveStatic refuse packet-set groups.
// PREVENTS: leaking packet-set groups into prefixes-only readers or treating
// packet-set sources as stored feeds.
func TestPacketSetResolution(t *testing.T) {
	groups := fixtureGroups()
	groups["recent"] = map[string]any{"fixture-dyn": map[string]any{"family": "ipv4"}}
	groups["recent6"] = map[string]any{"fixture-dyn": map[string]any{"family": "ipv6"}}
	lookup := section(groups)

	if !IsPacketSetSource("fixture-dyn") {
		t.Fatal("expected fixture-dyn to be a packet-set source")
	}
	if IsPacketSetSource("fixture-src") || IsPacketSetSource("cidr") || IsPacketSetSource("") {
		t.Fatal("non-packet-set sources must not report IsPacketSetSource=true")
	}

	recentMap, ok := groups["recent"].(map[string]any)
	if !ok {
		t.Fatal("recent fixture not a map")
	}
	node, sourced, err := IsSourced("recent", recentMap)
	if err != nil || node != "fixture-dyn" || sourced {
		t.Fatalf("IsSourced(recent) = (%q, %v, %v), want (fixture-dyn, false, nil)", node, sourced, err)
	}

	spec, isPS, err := ParsePacketSet("recent", recentMap)
	if err != nil || !isPS || spec.Name != "recent" || spec.Family != "ipv4" || spec.Size != 4096 || spec.Timeout != 60 {
		t.Fatalf("ParsePacketSet(recent) = (%+v, %v, %v)", spec, isPS, err)
	}

	// Prefixes-only Resolve and ResolveStatic must refuse packet-set groups.
	refused(t, lookup, []string{"@recent"}, "recent", "fixture-dyn")
	if _, err := ResolveStatic("from", []string{"@recent"}, lookup); err == nil || !strings.Contains(err.Error(), "recent") {
		t.Fatalf("ResolveStatic must refuse packet-set group, got %v", err)
	}

	// Capable reader gets prefixes, stored dependencies, and deduplicated packet sets.
	res, err := ResolveWithPacketSets("source-address", []string{"@recent", "@recent", "@r", "@standby", "10.0.0.0/8", "@recent6"}, lookup)
	if err != nil {
		t.Fatalf("ResolveWithPacketSets: %v", err)
	}
	wantV4 := []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("10.0.0.0/8")}
	if !slices.Equal(res.Resolution.IPv4, wantV4) {
		t.Fatalf("IPv4 = %v, want %v", res.Resolution.IPv4, wantV4)
	}
	if !slices.Equal(res.StoredDependencies, []string{"r"}) {
		t.Fatalf("StoredDependencies = %v, want [r]", res.StoredDependencies)
	}
	if len(res.PacketSets) != 2 || res.PacketSets[0].Name != "recent" || res.PacketSets[1].Name != "recent6" {
		t.Fatalf("PacketSets = %+v, want [recent, recent6]", res.PacketSets)
	}
	if !slices.Equal(res.Resolution.EmptyGroups, []string{"standby"}) {
		t.Fatalf("EmptyGroups = %v, want [standby]", res.Resolution.EmptyGroups)
	}

	// Exclusivity between dynamic and cidr or stored source is enforced.
	for _, mixed := range []map[string]any{
		{"cidr": "10.0.0.1", "fixture-dyn": map[string]any{"family": "ipv4"}},
		{"fixture-src": "live", "fixture-dyn": map[string]any{"family": "ipv4"}},
	} {
		if _, err := Source("clash", mixed); err == nil || !strings.Contains(err.Error(), "has both") {
			t.Fatalf("expected exclusivity refusal for %+v, got %v", mixed, err)
		}
	}
}
