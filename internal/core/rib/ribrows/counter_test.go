package ribrows

import (
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: the Envelope keys are the json tags of Routes, in their order.
// PREVENTS: a counter completed under another key than the whole answer's.
func TestEnvelopeKeysAreTheRoutesTags(t *testing.T) {
	var tags []string
	for field := range reflect.TypeFor[Routes[struct{}]]().Fields() {
		tags = append(tags, field.Tag.Get("json"))
	}
	keys := []string{EnvelopeRoutes, EnvelopeRoutesTotal, EnvelopePrefixesTotal, EnvelopeRoutesSelected}
	if !slices.Equal(tags, keys) {
		t.Fatalf("the json tags of Routes are %q, and the envelope keys %q", tags, keys)
	}
}

// Goal: one counting rule whatever order the rows arrive in. Method: feed two
// prefixes whose rows interleave, as a walk of one peer at a time yields them,
// to the counter and, as a whole answer, to RoutesOf.
//
// VALIDATES: spec-show-rib-5-bgp-rib C-10, R-9 -- prefixes-total counts the
// distinct (family, prefix) pairs.
// PREVENTS: a prefix sent by two peers counted once per peer.
func TestCounterCountsDistinctPrefixes(t *testing.T) {
	prefixes := []string{"192.0.2.0/24", "198.51.100.0/24", "192.0.2.0/24"}
	var counter Counter
	var rows []Row[struct{}]
	for i, prefix := range prefixes {
		selection := SelectionNotSelected
		if i < 2 {
			selection = SelectionSelected
		}
		counter.Count([]byte("ipv4/unicast"), []byte(prefix), selection)
		rows = append(rows, Row[struct{}]{
			Prefix: netip.MustParsePrefix(prefix), Family: family.IPv4Unicast, Selected: i < 2,
		})
	}
	whole := RoutesOf(rows)
	distinct, named := counter.PrefixesTotal()
	selected, stated := counter.RoutesSelected()
	if !named || !stated {
		t.Fatalf("every row names its prefix and its selection, and the counter answers named=%t stated=%t", named, stated)
	}
	if counter.RoutesTotal() != 3 || distinct != 2 || selected != 2 {
		t.Fatalf("the counter answers %d routes, %d prefixes, %d selected, want 3, 2, 2", counter.RoutesTotal(), distinct, selected)
	}
	if whole.RoutesTotal != 3 || whole.PrefixesTotal != 2 || whole.RoutesSelected != 2 {
		t.Fatalf("RoutesOf answers %d routes, %d prefixes, %d selected, want 3, 2, 2", whole.RoutesTotal, whole.PrefixesTotal, whole.RoutesSelected)
	}

	// One prefix text in another family is another prefix.
	counter.Count([]byte("ipv4/multicast"), []byte("192.0.2.0/24"), SelectionUnspecified)
	if distinct, _ := counter.PrefixesTotal(); distinct != 3 {
		t.Fatalf("a prefix of a second family answers %d prefixes, want 3", distinct)
	}
	if _, stated := counter.RoutesSelected(); stated {
		t.Fatal("a row that states no selection leaves a selected count, and the count cannot be known")
	}
	counter.Count([]byte("ipv4/unicast"), nil, SelectionSelected)
	if _, named := counter.PrefixesTotal(); named {
		t.Fatal("a row that names no prefix leaves a prefix count, and the count cannot be known")
	}
}
