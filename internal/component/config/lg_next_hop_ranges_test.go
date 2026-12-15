package config

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
)

var registerLGLiveSourceOnce sync.Once

const lgTestLiveSourceNode = "lg-test-live-src"

func ensureLGLiveTestSource(t *testing.T) {
	t.Helper()
	var regErr error
	registerLGLiveSourceOnce.Do(func() {
		regErr = policygroup.RegisterSource(lgTestLiveSourceNode, func(string, map[string]any) ([]netip.Prefix, error) {
			return nil, errors.New("static LG reader must never invoke a live source")
		})
	})
	if regErr != nil {
		t.Fatalf("register test live source: %v", regErr)
	}
}

// lgRangesTree builds a tree whose environment.looking-glass block holds the
// given next-hop-range entries, in order, as key then name. enabled is written
// as the `enabled` leaf when it is not empty.
func lgRangesTree(enabled string, keyThenName ...string) *Tree {
	tree := NewTree()
	lg := tree.GetOrCreateContainer("environment").GetOrCreateContainer("looking-glass")
	if enabled != "" {
		lg.Set("enabled", enabled)
	}
	for i := 0; i+1 < len(keyThenName); i += 2 {
		entry := NewTree()
		if keyThenName[i+1] != "" {
			entry.Set("name", keyThenName[i+1])
		}
		lg.AddListEntry("next-hop-range", keyThenName[i], entry)
	}
	return tree
}

// addLGAddressGroup adds a policy address-group entry with optional cidr
// members and optional invert flag to tree.
func addLGAddressGroup(tree *Tree, name string, invert bool, cidrs ...string) {
	entry := NewTree()
	for _, member := range cidrs {
		entry.AddMultiValueMember("cidr", member)
	}
	if invert {
		entry.Set("invert", "yes")
	}
	tree.GetOrCreateContainer("policy").AddListEntry("address-group", name, entry)
}

// lgRangesFix answers the fix line of the operator error err holds.
func lgRangesFix(t *testing.T, err error) string {
	t.Helper()
	var operator *opererr.Error
	if !errors.As(err, &operator) {
		t.Fatalf("error is %T (%v), want an operator error with a fix line", err, err)
	}
	return operator.Fix()
}

// TestExtractLGNextHopRangesIgnoresEnabled asks whether the named ranges are
// read when the block does not say `enabled true`, which is the config of a
// looking glass started from ze.looking-glass.enabled or ze.looking-glass.listen
// (AC-15). It reads the same list under each value of the leaf.
//
// PREVENTS: an `enabled` gate on the extraction, which would start that
// looking glass with no names.
func TestExtractLGNextHopRangesIgnoresEnabled(t *testing.T) {
	want := map[netip.Prefix]string{
		netip.MustParsePrefix("198.51.100.0/24"):   "ixp-lan-a",
		netip.MustParsePrefix("2001:db8:100::/64"): "ixp-lan-a",
	}
	for _, enabled := range []string{"", "false", "true"} {
		t.Run("enabled="+enabled, func(t *testing.T) {
			tree := lgRangesTree(enabled, "198.51.100.0/24", "ixp-lan-a", "2001:db8:100::/64", "ixp-lan-a")
			got, err := ExtractLGNextHopRanges(tree)
			if err != nil {
				t.Fatalf("extract: %v", err)
			}
			if len(got) != len(want) {
				t.Fatalf("ranges = %v, want %v", got, want)
			}
			for prefix, name := range want {
				if got[prefix] != name {
					t.Errorf("range %s is named %q, want %q", prefix, got[prefix], name)
				}
			}
		})
	}
}

// TestExtractLGNextHopRangesNoList asks what a config that names no range
// answers: no range and no error, for a nil tree, a tree with no block and a
// block with no entry.
func TestExtractLGNextHopRangesNoList(t *testing.T) {
	for name, tree := range map[string]*Tree{
		"nil tree":        nil,
		"no block":        NewTree(),
		"block, no entry": lgRangesTree("true"),
	} {
		got, err := ExtractLGNextHopRanges(tree)
		if err != nil {
			t.Errorf("%s: error %v, want none", name, err)
		}
		if len(got) != 0 {
			t.Errorf("%s: ranges %v, want none", name, got)
		}
	}
}

// TestExtractLGNextHopRangesRefusesOneRangeTwice asks whether two distinct
// entries that expand to one canonical range are refused with both entries,
// the shared canonical prefix, and the line to remove (AC-11, AC-20).
//
// PREVENTS: a name that depends on the order of the entries when a group and
// a literal, or a bare host and its /32, expand to the same canonical prefix.
func TestExtractLGNextHopRangesRefusesOneRangeTwice(t *testing.T) {
	t.Run("group and literal", func(t *testing.T) {
		tree := lgRangesTree("", "@ix", "IX", "192.0.2.0/24", "Other")
		addLGAddressGroup(tree, "ix", false, "192.0.2.0/24", "2001:db8:ff::/64")

		_, err := ExtractLGNextHopRanges(tree)
		if err == nil {
			t.Fatal("two distinct entries expanding to 192.0.2.0/24 were accepted")
		}
		for _, want := range []string{"next-hop-range @ix", "next-hop-range 192.0.2.0/24", "192.0.2.0/24"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal does not name %q: %v", want, err)
			}
		}
		if fix, want := lgRangesFix(t, err), "delete environment looking-glass next-hop-range 192.0.2.0/24"; fix != want {
			t.Errorf("fix = %q, want %q", fix, want)
		}
	})

	t.Run("bare host and /32", func(t *testing.T) {
		tree := lgRangesTree("", "198.51.100.1", "rs1-bare", "198.51.100.1/32", "rs1-cidr")
		_, err := ExtractLGNextHopRanges(tree)
		if err == nil {
			t.Fatal("bare host and /32 for 198.51.100.1/32 were accepted")
		}
		for _, want := range []string{"next-hop-range 198.51.100.1", "next-hop-range 198.51.100.1/32"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal does not name %q: %v", want, err)
			}
		}
		if fix, want := lgRangesFix(t, err), "delete environment looking-glass next-hop-range 198.51.100.1/32"; fix != want {
			t.Errorf("fix = %q, want %q", fix, want)
		}
	})

	t.Run("duplicate inside one group resolves once", func(t *testing.T) {
		tree := lgRangesTree("", "@ix", "IX")
		addLGAddressGroup(tree, "ix", false, "192.0.2.0/24", "192.0.2.0/24", "192.0.2.1", "192.0.2.1/32")
		got, err := ExtractLGNextHopRanges(tree)
		if err != nil {
			t.Fatalf("duplicate members inside one group were refused: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("expanded %d ranges, want 2: %v", len(got), got)
		}
		if got[netip.MustParsePrefix("192.0.2.0/24")] != "IX" {
			t.Errorf("192.0.2.0/24 label = %q, want IX", got[netip.MustParsePrefix("192.0.2.0/24")])
		}
		if got[netip.MustParsePrefix("192.0.2.1/32")] != "IX" {
			t.Errorf("192.0.2.1/32 label = %q, want IX", got[netip.MustParsePrefix("192.0.2.1/32")])
		}
	})
}

// TestExtractLGNextHopRangesAcceptsNestedRanges asks whether distinct
// canonical prefixes commit, nested ones included (AC-13, permitted survivors).
func TestExtractLGNextHopRangesAcceptsNestedRanges(t *testing.T) {
	tree := lgRangesTree("", "198.51.100.0/24", "ixp-lan", "198.51.100.0/25", "ixp-lan-low", "198.51.100.200/32", "rs1",
		"203.0.113.0/24", "transit")
	got, err := ExtractLGNextHopRanges(tree)
	if err != nil {
		t.Fatalf("nested ranges were refused: %v", err)
	}
	for prefix, name := range map[string]string{
		"198.51.100.0/24": "ixp-lan", "198.51.100.0/25": "ixp-lan-low", "198.51.100.200/32": "rs1",
		"203.0.113.0/24": "transit",
	} {
		if got[netip.MustParsePrefix(prefix)] != name {
			t.Errorf("range %s is named %q, want %q", prefix, got[netip.MustParsePrefix(prefix)], name)
		}
	}
}

// TestExtractLGNextHopRangesRefusesHostBits validates AC-13: explicit prefixes
// with host bits are refused with the path, offending value, and exact rename
// repair command that preserves the entry's `name` child, while bare hosts
// normalize to /32 and /128.
//
// PREVENTS: silently masking host bits on next-hop-range keys.
func TestExtractLGNextHopRangesRefusesHostBits(t *testing.T) {
	for _, tc := range []struct {
		written string
		network string
	}{
		{"203.0.113.9/24", "203.0.113.0/24"},
		{"198.51.100.1/24", "198.51.100.0/24"},
		{"2001:db8::7/64", "2001:db8::/64"},
	} {
		t.Run(tc.written, func(t *testing.T) {
			tree := lgRangesTree("", tc.written, "transit")
			_, err := ExtractLGNextHopRanges(tree)
			if err == nil {
				t.Fatalf("%s was accepted, want host-bit refusal", tc.written)
			}
			for _, want := range []string{"environment looking-glass next-hop-range", tc.written, tc.network} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal does not contain %q: %v", want, err)
				}
			}
			wantFix := "rename environment looking-glass next-hop-range " + tc.written + " to " + tc.network
			if fix := lgRangesFix(t, err); fix != wantFix {
				t.Errorf("fix = %q, want %q", fix, wantFix)
			}
		})
	}

	t.Run("bare hosts normalize", func(t *testing.T) {
		tree := lgRangesTree("", "198.51.100.7", "v4-host", "2001:db8::7", "v6-host")
		got, err := ExtractLGNextHopRanges(tree)
		if err != nil {
			t.Fatalf("bare hosts refused: %v", err)
		}
		if got[netip.MustParsePrefix("198.51.100.7/32")] != "v4-host" {
			t.Errorf("198.51.100.7/32 = %q, want v4-host", got[netip.MustParsePrefix("198.51.100.7/32")])
		}
		if got[netip.MustParsePrefix("2001:db8::7/128")] != "v6-host" {
			t.Errorf("2001:db8::7/128 = %q, want v6-host", got[netip.MustParsePrefix("2001:db8::7/128")])
		}
	})
}

// TestExtractLGNextHopRangesCountBoundary asks where the list ends: 256
// entries are read and 257 are refused, with a fix that removes the entry
// past the bound. This reader is the layer that enforces the bound, because
// the schema walk does not reach the environment section.
func TestExtractLGNextHopRangesCountBoundary(t *testing.T) {
	build := func(count int) *Tree {
		entries := make([]string, 0, 2*count)
		for i := range count {
			entries = append(entries, "10."+strconv.Itoa(i/256)+"."+strconv.Itoa(i%256)+".0/24", "range-"+strconv.Itoa(i))
		}
		return lgRangesTree("", entries...)
	}

	got, err := ExtractLGNextHopRanges(build(LGNextHopRangesMax))
	if err != nil {
		t.Fatalf("%d entries were refused: %v", LGNextHopRangesMax, err)
	}
	if len(got) != LGNextHopRangesMax {
		t.Fatalf("read %d ranges, want %d", len(got), LGNextHopRangesMax)
	}

	_, err = ExtractLGNextHopRanges(build(LGNextHopRangesMax + 1))
	if err == nil {
		t.Fatalf("%d entries were accepted", LGNextHopRangesMax+1)
	}
	// Entry 257 is 10.1.0.0/24: index 256.
	if fix, want := lgRangesFix(t, err), "delete environment looking-glass next-hop-range 10.1.0.0/24"; fix != want {
		t.Errorf("fix = %q, want %q", fix, want)
	}
}

// TestExtractLGNextHopRangesPrefixLengthBoundary asks which prefix lengths and
// bare hosts the reader takes: /32 and /128 are the last valid prefix lengths,
// /33 and /129 are refused, and bare hosts normalize to /32 and /128 (AC-13).
func TestExtractLGNextHopRangesPrefixLengthBoundary(t *testing.T) {
	for key, valid := range map[string]bool{
		"198.51.100.7/32":     true,
		"198.51.100.7/33":     false,
		"2001:db8:100::7/128": true,
		"2001:db8:100::7/129": false,
		"198.51.100.0":        true,
		"2001:db8:100::7":     true,
		"not-an-address":      false,
	} {
		got, err := ExtractLGNextHopRanges(lgRangesTree("", key, "rs1"))
		if valid && err != nil {
			t.Errorf("%s was refused: %v", key, err)
		}
		if !valid && err == nil {
			t.Errorf("%s was accepted", key)
		}
		if valid && len(got) != 1 {
			t.Errorf("%s expanded to %d ranges, want 1", key, len(got))
		}
	}
}

// TestExtractLGNextHopRangesRefusesEntryWithoutName asks whether an entry with
// no name (name length 0) is refused, with the line that names it.
func TestExtractLGNextHopRangesRefusesEntryWithoutName(t *testing.T) {
	_, err := ExtractLGNextHopRanges(lgRangesTree("", "198.51.100.0/24", ""))
	if err == nil {
		t.Fatal("an entry with no name was accepted")
	}
	if fix, want := lgRangesFix(t, err), "set environment looking-glass next-hop-range 198.51.100.0/24 name <name>"; fix != want {
		t.Errorf("fix = %q, want %q", fix, want)
	}
}

// TestExtractLGNextHopRangesRefusesMappedRange asks whether a range written
// IPv4-mapped is refused, naming the IPv4 range to write, alone, beside the
// IPv4 range of the same addresses, or expanded from an address group.
//
// PREVENTS: ::ffff:198.51.100.0/120 stored as an IPv6 range, which names no
// next hop (the looking glass unmaps the address it looks up) and is not seen
// as a second entry for 198.51.100.0/24.
func TestExtractLGNextHopRangesRefusesMappedRange(t *testing.T) {
	const mapped = "::ffff:198.51.100.0/120"
	const fix = "delete environment looking-glass next-hop-range " + mapped

	for what, tree := range map[string]*Tree{
		"alone":                 lgRangesTree("", mapped, "ixp-lan-a"),
		"beside the IPv4 range": lgRangesTree("", "198.51.100.0/24", "ixp-lan-a", mapped, "ixp-lan-b"),
	} {
		_, err := ExtractLGNextHopRanges(tree)
		if err == nil {
			t.Fatalf("%s: the mapped range was accepted", what)
		}
		if !strings.Contains(err.Error(), "198.51.100.0/24") {
			t.Errorf("%s: the refusal does not name the IPv4 range to write: %v", what, err)
		}
		if got := lgRangesFix(t, err); got != fix {
			t.Errorf("%s: fix = %q, want %q", what, got, fix)
		}
	}

	// Shorter than the 96 bits every mapped address shares: refused, and no
	// IPv4 range stands for it.
	_, err := ExtractLGNextHopRanges(lgRangesTree("", "::ffff:0:0/90", "all-mapped"))
	if err == nil {
		t.Fatal("::ffff:0:0/90 was accepted")
	}
	if got, want := lgRangesFix(t, err), "delete environment looking-glass next-hop-range ::ffff:0:0/90"; got != want {
		t.Errorf("fix = %q, want %q", got, want)
	}

	// IPv4-mapped prefix expanded from a policy address-group is also refused.
	groupTree := lgRangesTree("", "@mapped", "ixp-mapped")
	addLGAddressGroup(groupTree, "mapped", false, mapped)
	_, err = ExtractLGNextHopRanges(groupTree)
	if err == nil {
		t.Fatal("address-group containing mapped range was accepted")
	}
	if !strings.Contains(err.Error(), "198.51.100.0/24") {
		t.Errorf("group mapped refusal does not name IPv4 range: %v", err)
	}
	if got, want := lgRangesFix(t, err), "delete environment looking-glass next-hop-range @mapped"; got != want {
		t.Errorf("group mapped fix = %q, want %q", got, want)
	}

	// The IPv6 range beside the mapped block is no mapped range.
	if _, err := ExtractLGNextHopRanges(lgRangesTree("", "::fffe:0:0/96", "not-mapped")); err != nil {
		t.Errorf("::fffe:0:0/96 was refused: %v", err)
	}
}

// TestLGNextHopRangeGroup validates AC-11 and invert yes: a next-hop-range key
// naming a policy address-group expands every member in both families under
// that entry's label, including complemented prefixes when `invert yes` is set.
//
// PREVENTS: ignoring @group keys, dropping one address family, or skipping
// `invert yes` complement expansion.
func TestLGNextHopRangeGroup(t *testing.T) {
	t.Run("dual-family group beside literal", func(t *testing.T) {
		tree := lgRangesTree("", "@ix", "IX", "198.51.100.0/24", "Transit")
		addLGAddressGroup(tree, "ix", false, "192.0.2.0/24", "2001:db8:ff::/64")

		got, err := ExtractLGNextHopRanges(tree)
		if err != nil {
			t.Fatalf("extract: %v", err)
		}
		want := map[netip.Prefix]string{
			netip.MustParsePrefix("192.0.2.0/24"):     "IX",
			netip.MustParsePrefix("2001:db8:ff::/64"): "IX",
			netip.MustParsePrefix("198.51.100.0/24"):  "Transit",
		}
		if len(got) != len(want) {
			t.Fatalf("got %d ranges (%v), want %d (%v)", len(got), got, len(want), want)
		}
		for prefix, label := range want {
			if got[prefix] != label {
				t.Errorf("range %s = %q, want %q", prefix, got[prefix], label)
			}
		}
	})

	t.Run("invert yes complements represented family", func(t *testing.T) {
		tree := lgRangesTree("", "@not-ix", "Outside")
		addLGAddressGroup(tree, "not-ix", true, "192.0.2.0/24")

		got, err := ExtractLGNextHopRanges(tree)
		if err != nil {
			t.Fatalf("extract inverted group: %v", err)
		}
		if len(got) == 0 {
			t.Fatal("inverted group produced zero ranges")
		}
		excluded := netip.MustParseAddr("192.0.2.5")
		included := netip.MustParseAddr("198.51.100.5")
		foundIncluded := false
		for prefix, label := range got {
			if label != "Outside" {
				t.Errorf("complement prefix %s labeled %q, want Outside", prefix, label)
			}
			if prefix.Contains(excluded) {
				t.Errorf("complement prefix %s contains excluded address %s", prefix, excluded)
			}
			if prefix.Contains(included) {
				foundIncluded = true
			}
		}
		if !foundIncluded {
			t.Errorf("no complement prefix covers %s", included)
		}
	})
}

// TestLGNextHopRangeUnknownGroup validates AC-12 and AC-18: unknown,
// wrong-kind, broken, and live-source address groups are refused by
// ExtractLGNextHopRanges, while ValidateLGNextHopRanges leaves missing,
// wrong-kind, and broken definitions to the whole-tree reference walk and
// refuses valid live-source groups directly.
//
// PREVENTS: turning an unknown group into an empty label set or preempting the
// whole-tree reference walk's left-out definition cause.
func TestLGNextHopRangeUnknownGroup(t *testing.T) {
	ensureLGLiveTestSource(t)

	t.Run("missing group", func(t *testing.T) {
		tree := lgRangesTree("", "@missing", "X")
		_, err := ExtractLGNextHopRanges(tree)
		if err == nil {
			t.Fatal("missing group was accepted")
		}
		if !strings.Contains(err.Error(), "missing") {
			t.Errorf("refusal does not name missing group: %v", err)
		}
		if err := ValidateLGNextHopRanges(tree); err != nil {
			t.Errorf("ValidateLGNextHopRanges preempted reference walk on missing group: %v", err)
		}
	})

	t.Run("wrong-kind port group", func(t *testing.T) {
		tree := lgRangesTree("", "@webports", "Web")
		pg := NewTree()
		pg.AddMultiValueMember("port", "80")
		tree.GetOrCreateContainer("policy").AddListEntry("port-group", "webports", pg)

		_, err := ExtractLGNextHopRanges(tree)
		if err == nil {
			t.Fatal("port-group reference was accepted as address-group")
		}
		if !strings.Contains(err.Error(), "webports") {
			t.Errorf("refusal does not name wrong-kind group: %v", err)
		}
		if err := ValidateLGNextHopRanges(tree); err != nil {
			t.Errorf("ValidateLGNextHopRanges preempted reference walk on wrong-kind group: %v", err)
		}
	})

	t.Run("broken definition deferred to reference walk", func(t *testing.T) {
		tree := lgRangesTree("", "@broken", "Broken")
		addLGAddressGroup(tree, "broken", false, "198.51.100.7/24")

		if _, err := ExtractLGNextHopRanges(tree); err == nil {
			t.Fatal("broken group definition was accepted by ExtractLGNextHopRanges")
		}
		if err := ValidateLGNextHopRanges(tree); err != nil {
			t.Errorf("ValidateLGNextHopRanges preempted Pass-0 definition exclusion: %v", err)
		}
	})

	t.Run("live-source group refused", func(t *testing.T) {
		tree := lgRangesTree("", "@live", "Live")
		live := NewTree()
		live.Set(lgTestLiveSourceNode, "active")
		tree.GetOrCreateContainer("policy").AddListEntry("address-group", "live", live)

		for label, err := range map[string]error{
			"ExtractLGNextHopRanges":  func() error { _, e := ExtractLGNextHopRanges(tree); return e }(),
			"ValidateLGNextHopRanges": ValidateLGNextHopRanges(tree),
		} {
			if err == nil {
				t.Fatalf("%s accepted live-source group", label)
			}
			for _, want := range []string{"@live", lgTestLiveSourceNode} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%s refusal missing %q: %v", label, want, err)
				}
			}
		}
	})
}

// TestLGNextHopRangeBoundCountsResolved validates the independent 256 bounds
// on written keys and expanded ranges (including complemented prefixes from
// `invert yes`).
//
// PREVENTS: counting only written entries and allowing one @group to expand
// past LGNextHopRangesMax, or allowing 257 written entries when some expand to
// zero ranges.
func TestLGNextHopRangeBoundCountsResolved(t *testing.T) {
	t.Run("256 expanded ranges ok, 257 refused", func(t *testing.T) {
		buildGroup := func(count int) *Tree {
			tree := lgRangesTree("", "@big", "Big")
			cidrs := make([]string, 0, count)
			for i := range count {
				cidrs = append(cidrs, "10."+strconv.Itoa(i/256)+"."+strconv.Itoa(i%256)+".0/24")
			}
			addLGAddressGroup(tree, "big", false, cidrs...)
			return tree
		}

		got, err := ExtractLGNextHopRanges(buildGroup(LGNextHopRangesMax))
		if err != nil {
			t.Fatalf("%d expanded ranges were refused: %v", LGNextHopRangesMax, err)
		}
		if len(got) != LGNextHopRangesMax {
			t.Fatalf("got %d expanded ranges, want %d", len(got), LGNextHopRangesMax)
		}

		_, err = ExtractLGNextHopRanges(buildGroup(LGNextHopRangesMax + 1))
		if err == nil {
			t.Fatalf("%d expanded ranges were accepted", LGNextHopRangesMax+1)
		}
		if fix, want := lgRangesFix(t, err), "delete environment looking-glass next-hop-range @big"; fix != want {
			t.Errorf("fix = %q, want %q", fix, want)
		}
	})

	t.Run("257 written keys refused even with zero-expansion nobody group", func(t *testing.T) {
		entries := make([]string, 0, 2*(LGNextHopRangesMax+1))
		for i := range LGNextHopRangesMax {
			entries = append(entries, "10."+strconv.Itoa(i/256)+"."+strconv.Itoa(i%256)+".0/24", "range-"+strconv.Itoa(i))
		}
		entries = append(entries, "@quarantine", "Q")
		tree := lgRangesTree("", entries...)
		addLGAddressGroup(tree, "quarantine", false, "none")

		_, err := ExtractLGNextHopRanges(tree)
		if err == nil {
			t.Fatal("257 written keys with @quarantine were accepted")
		}
		if fix, want := lgRangesFix(t, err), "delete environment looking-glass next-hop-range @quarantine"; fix != want {
			t.Errorf("fix = %q, want %q", fix, want)
		}
	})

	t.Run("invert yes complement past 256 refused", func(t *testing.T) {
		tree := lgRangesTree("", "@many-v6", "Many")
		// Three scattered /128 exclusions produce >256 complement prefixes.
		addLGAddressGroup(tree, "many-v6", true,
			"2001:db8:1::1/128",
			"2001:db8:2::1/128",
			"2001:db8:3::1/128",
		)
		_, err := ExtractLGNextHopRanges(tree)
		if err == nil {
			t.Fatal("inverted group expanding past 256 ranges was accepted")
		}
		if fix, want := lgRangesFix(t, err), "delete environment looking-glass next-hop-range @many-v6"; fix != want {
			t.Errorf("fix = %q, want %q", fix, want)
		}
	})
}

// TestLGNextHopRangeEmptyNobodyAndComplement validates AC-16 and AC-17:
// empty groups beside populated keys contribute zero ranges, only-empty lists
// fail, literal `none` as a key fails, and explicit nobody (`cidr [ none ]`)
// or `EmptyComplements` (`cidr [ 0.0.0.0/0 ]; invert yes;`) contribute zero
// labels cleanly without failing open.
func TestLGNextHopRangeEmptyNobodyAndComplement(t *testing.T) {
	t.Run("literal none key refused", func(t *testing.T) {
		tree := lgRangesTree("", "none", "Nobody")
		_, err := ExtractLGNextHopRanges(tree)
		if err == nil {
			t.Fatal("literal none key was accepted")
		}
		if fix, want := lgRangesFix(t, err), "delete environment looking-glass next-hop-range none"; fix != want {
			t.Errorf("fix = %q, want %q", fix, want)
		}
	})

	t.Run("empty group alone refused", func(t *testing.T) {
		tree := lgRangesTree("", "@standby", "Standby")
		addLGAddressGroup(tree, "standby", false)
		_, err := ExtractLGNextHopRanges(tree)
		if err == nil {
			t.Fatal("sole empty group was accepted")
		}
		if !strings.Contains(err.Error(), "@standby") {
			t.Errorf("refusal does not name @standby: %v", err)
		}
	})

	t.Run("empty group beside populated key contributes zero ranges", func(t *testing.T) {
		tree := lgRangesTree("", "@standby", "Standby", "192.0.2.0/24", "IX")
		addLGAddressGroup(tree, "standby", false)
		got, err := ExtractLGNextHopRanges(tree)
		if err != nil {
			t.Fatalf("empty group beside populated key refused: %v", err)
		}
		if len(got) != 1 || got[netip.MustParsePrefix("192.0.2.0/24")] != "IX" {
			t.Fatalf("got %v, want only 192.0.2.0/24 -> IX", got)
		}
	})

	t.Run("quarantine cidr none contributes zero labels cleanly", func(t *testing.T) {
		tree := lgRangesTree("", "@quarantine", "Quarantine")
		addLGAddressGroup(tree, "quarantine", false, "none")
		got, err := ExtractLGNextHopRanges(tree)
		if err != nil {
			t.Fatalf("@quarantine refused: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got %v, want zero ranges", got)
		}
	})

	t.Run("empty group beside quarantine succeeds with zero labels", func(t *testing.T) {
		tree := lgRangesTree("", "@standby", "Standby", "@quarantine", "Quarantine")
		addLGAddressGroup(tree, "standby", false)
		addLGAddressGroup(tree, "quarantine", false, "none")
		got, err := ExtractLGNextHopRanges(tree)
		if err != nil {
			t.Fatalf("[@standby, @quarantine] refused: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got %v, want zero ranges", got)
		}
	})

	t.Run("EmptyComplements contributes zero labels cleanly", func(t *testing.T) {
		tree := lgRangesTree("", "@empty-cover", "EmptyCover")
		addLGAddressGroup(tree, "empty-cover", true, "0.0.0.0/0")
		got, err := ExtractLGNextHopRanges(tree)
		if err != nil {
			t.Fatalf("EmptyComplements group refused: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got %v, want zero ranges", got)
		}
	})
}

// TestLGNextHopRangeSchemaBoundaries asks what the schema and extractor take
// when the list is written in a config file: the parser enforces the name
// length and pattern (1 to 64 characters), while policy:address-member carries
// malformed tokens through parse to ExtractLGNextHopRanges / reference
// validation.
func TestLGNextHopRangeSchemaBoundaries(t *testing.T) {
	config := func(prefix, name string) string {
		return "environment {\n\tlooking-glass {\n\t\tnext-hop-range " + prefix + " {\n\t\t\tname " + name + "\n\t\t}\n\t}\n}\n"
	}
	name64 := strings.Repeat("a", 64)
	for _, tt := range []struct {
		what, prefix, name string
		parseValid         bool
		extractValid       bool
	}{
		{"IPv4 length 32", "198.51.100.7/32", "rs1", true, true},
		{"IPv4 length 33", "198.51.100.7/33", "rs1", true, false},
		{"IPv6 length 128", "2001:db8:100::7/128", "rs1", true, true},
		{"IPv6 length 129", "2001:db8:100::7/129", "rs1", true, false},
		{"name of 64 characters", "198.51.100.0/24", name64, true, true},
		{"name of 65 characters", "198.51.100.0/24", name64 + "a", false, false},
		{"name starting with a dash", "198.51.100.0/24", "-lan", false, false},
		// The looking glass is a public page and shows the name as written,
		// so the pattern is what keeps markup and a space out of it.
		{"name holding a less-than sign", "198.51.100.0/24", "lan<b", false, false},
		{"name holding a space", "198.51.100.0/24", `"ixp lan"`, false, false},
		{"name holding a slash", "198.51.100.0/24", "ixp/lan", false, false},
		{"name of letters, digits, dot, underscore and dash", "198.51.100.0/24", "ixp_lan-1.a", true, true},
	} {
		t.Run(tt.what, func(t *testing.T) {
			tree, err := ParseTreeForValidation(config(tt.prefix, tt.name))
			if !tt.parseValid {
				if err == nil {
					t.Fatalf("the parser accepted next-hop-range %s name %s", tt.prefix, tt.name)
				}
				return
			}
			if err != nil {
				t.Fatalf("the parser refused next-hop-range %s name %s: %v", tt.prefix, tt.name, err)
			}
			ranges, err := ExtractLGNextHopRanges(tree)
			if !tt.extractValid {
				if err == nil {
					t.Fatalf("ExtractLGNextHopRanges accepted next-hop-range %s name %s", tt.prefix, tt.name)
				}
				return
			}
			if err != nil {
				t.Fatalf("extract: %v", err)
			}
			if got := ranges[netip.MustParsePrefix(tt.prefix)]; got != tt.name {
				t.Errorf("range %s is named %q, want %q", tt.prefix, got, tt.name)
			}
		})
	}

	t.Run("address-group key parses and extracts", func(t *testing.T) {
		input := "policy {\n\taddress-group ix {\n\t\tcidr [ 192.0.2.0/24 2001:db8:ff::/64 ]\n\t}\n}\n" +
			config("@ix", "IX")
		tree, err := ParseTreeForValidation(input)
		if err != nil {
			t.Fatalf("parse @ix config: %v", err)
		}
		ranges, err := ExtractLGNextHopRanges(tree)
		if err != nil {
			t.Fatalf("extract @ix: %v", err)
		}
		if ranges[netip.MustParsePrefix("192.0.2.0/24")] != "IX" {
			t.Errorf("192.0.2.0/24 = %q, want IX", ranges[netip.MustParsePrefix("192.0.2.0/24")])
		}
		if ranges[netip.MustParsePrefix("2001:db8:ff::/64")] != "IX" {
			t.Errorf("2001:db8:ff::/64 = %q, want IX", ranges[netip.MustParsePrefix("2001:db8:ff::/64")])
		}
	})
}
