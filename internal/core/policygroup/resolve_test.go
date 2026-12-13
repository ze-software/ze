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
