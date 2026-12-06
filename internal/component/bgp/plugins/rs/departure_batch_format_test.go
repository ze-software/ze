// Design: docs/architecture/plugin/rib-storage-design.md -- route-server peer-down departure command batching and formatting.
// Related: server_handlers.go, departure_alloc_test.go.

package rs

import (
	"encoding/hex"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/cmd/update"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
)

// TestBuildDepartureCommandsDeterministicAndParses verifies that
// buildDepartureCommands emits deterministic, parser-valid batched withdrawal
// commands across IPv4 unicast, IPv6 unicast, ADD-PATH unicast, and opaque
// wire families, including multi-batch splits above withdrawalBatchSize.
//
// VALIDATES: buildDepartureCommands produces exact, sorted, parseable commands
// without dropping or reordering routes across families and batch boundaries.
// PREVENTS: malformed withdrawal text/hex commands or nondeterministic batch
// output after removing per-route prefix string allocation and pre-sizing buffers.
func TestBuildDepartureCommandsDeterministicAndParses(t *testing.T) {
	linkState := family.Family{AFI: family.AFIBGPLS, SAFI: family.SAFIBGPLinkState}
	entries := make(map[withdrawalKey]withdrawalEntry, withdrawalBatchSize+5)

	// 502 IPv4 unicast prefixes (splits into 2 batches: 500 + 2).
	for i := range withdrawalBatchSize + 2 {
		p := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24)
		wk := withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: p}
		entries[wk] = withdrawalEntry{owner: 1, generation: 7}
	}

	// 2 IPv6 unicast prefixes (1 batch).
	v6a := netip.MustParsePrefix("2001:db8:1::/48")
	v6b := netip.MustParsePrefix("2001:db8:2::/48")
	entries[withdrawalKey{owner: 1, fam: family.IPv6Unicast, prefix: v6b}] = withdrawalEntry{owner: 1, generation: 7}
	entries[withdrawalKey{owner: 1, fam: family.IPv6Unicast, prefix: v6a}] = withdrawalEntry{owner: 1, generation: 7}

	// 1 ADD-PATH IPv4 unicast route (1 hex addpath batch).
	apPrefix := netip.MustParsePrefix("10.0.0.0/8")
	entries[withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: apPrefix, pathID: 2, addPath: true}] = withdrawalEntry{owner: 1, generation: 7}

	// 1 opaque Link-State route (1 hex batch).
	entries[withdrawalKey{owner: 1, fam: linkState, nlriStr: bgplsNLRIUnknown, wireForm: true}] = withdrawalEntry{owner: 1, generation: 7}

	first := buildDepartureCommands(entries)
	second := buildDepartureCommands(entries)
	require.Equal(t, first, second, "buildDepartureCommands must be deterministic across map iteration order")
	require.Len(t, first, 5)

	// Group sort order by family string: bgp-ls/bgp-ls, ipv4/unicast (text, then hex addpath), ipv6/unicast.
	require.Equal(t, "update hex nlri bgp-ls/bgp-ls del "+bgplsNLRIUnknown, first[0].command)
	require.True(t, strings.HasPrefix(first[1].command, "update text nlri del prefix "))
	require.True(t, strings.HasPrefix(first[2].command, "update text nlri del prefix "))
	require.Equal(t, "update hex nlri ipv4/unicast addpath del 00000002080a", first[3].command)
	require.Equal(t, "update text mp ipv6/unicast del prefix 2001:db8:1::/48 del prefix 2001:db8:2::/48", first[4].command)

	// Verify every emitted text command parses cleanly through ParseUpdateText.
	totalV4 := 0
	for _, idx := range []int{1, 2} {
		fields := strings.Fields(first[idx].command)
		require.Equal(t, []string{"update", "text"}, fields[:2])
		parsed, err := update.ParseUpdateText(fields[2:])
		require.NoError(t, err)
		require.Len(t, parsed.Groups, 1)
		require.Equal(t, family.IPv4Unicast, parsed.Groups[0].Family)
		require.Empty(t, parsed.Groups[0].Announce)
		totalV4 += len(parsed.Groups[0].Withdraw)
	}
	require.Equal(t, withdrawalBatchSize+2, totalV4)

	v6Fields := strings.Fields(first[4].command)
	parsedV6, err := update.ParseUpdateText(v6Fields[2:])
	require.NoError(t, err)
	require.Len(t, parsedV6.Groups, 1)
	require.Equal(t, family.IPv6Unicast, parsedV6.Groups[0].Family)
	require.Len(t, parsedV6.Groups[0].Withdraw, 2)

	// Verify hex commands parse cleanly through ParseUpdateWire.
	apFields := strings.Fields(first[3].command)
	parsedAP, err := update.ParseUpdateWire(apFields[2:], plugin.WireEncodingHex)
	require.NoError(t, err)
	require.Len(t, parsedAP.Groups, 1)
	require.Len(t, parsedAP.Groups[0].Withdraw, 1)
	require.Equal(t, "00000002080a", hex.EncodeToString(parsedAP.Groups[0].Withdraw[0].Bytes()))
}

// TestBuildDepartureCommandsAvoidsPerRouteStringAlloc verifies that building a
// full 500-prefix IPv4 unicast departure batch does not allocate a string per
// route or repeatedly grow its formatting buffer.
//
// VALIDATES: buildDepartureCommands allocates O(1) objects per batch instead of
// O(N) per-route prefix strings plus repeated buffer growth copies.
// PREVENTS: regression back to per-prefix string formatting before sorting or
// un-sized textbuf.Buffer resets on peer-down departure batches.
func TestBuildDepartureCommandsAvoidsPerRouteStringAlloc(t *testing.T) {
	entries := make(map[withdrawalKey]withdrawalEntry, withdrawalBatchSize)
	for i := range withdrawalBatchSize {
		p := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24)
		wk := withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: p}
		entries[wk] = withdrawalEntry{owner: 1, generation: 1}
	}

	allocs := testing.AllocsPerRun(10, func() {
		cmds := buildDepartureCommands(entries)
		if len(cmds) != 1 {
			t.Fatalf("got %d commands, want 1", len(cmds))
		}
	})
	// Previously ~520 allocs (500 prefix strings + 7 buffer growths + map/slices).
	// With withdrawalItem + pre-sized Reset, this stays under 30 allocs total.
	require.Less(t, allocs, float64(50), "buildDepartureCommands should not allocate per route")
}
