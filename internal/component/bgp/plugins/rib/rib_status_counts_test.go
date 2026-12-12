package rib

import (
	"net/netip"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
)

func TestRIBStatusCountsDestinationsPerOwner(t *testing.T) {
	r := newTestRIBManager(t)
	addr := netip.MustParseAddr("192.0.2.1")
	fam := family.IPv4Unicast
	in := storage.NewPeerRIB(addr.String())
	in.SetAddPath(fam, true)
	attrs := concatBytes(testWireOriginIGP, testWireNextHop)
	in.Insert(fam, attrs, []byte{0, 0, 0, 1, 24, 10, 0, 0})
	in.Insert(fam, attrs, []byte{0, 0, 0, 2, 24, 10, 0, 0})
	r.bgpPeers[1] = in
	r.peerMeta[1] = &peerMetadata{Address: addr}
	r.peerMeta[2] = &peerMetadata{Address: addr}
	r.peerUp[2] = true
	prefix := netip.MustParsePrefix("10.0.0.0/24")
	r.ribOut.Set(1, fam, ribOutKey{Prefix: prefix, PathID: 1}, ribOutEntry{})
	r.ribOut.Set(1, fam, ribOutKey{Prefix: prefix, PathID: 2}, ribOutEntry{})

	ownerRow := func(rows []map[string]any, owner string) map[string]any {
		for _, row := range rows {
			if row["owner"] == owner {
				return row
			}
		}
		require.Fail(t, "owner missing from route-counts-by-owner", "owner %q not in %v", owner, rows)
		return nil
	}

	plain := r.statusWithPrefixCounts(scopedTo(fam), false)
	plainOwners, isList := plain["route-counts-by-owner"].([]map[string]any)
	require.True(t, isList, "plain route-counts-by-owner is %T, want []map[string]any", plain["route-counts-by-owner"])
	require.Equal(t, map[string]any{"owner": "1", rowKeyAddress: addr.String(), "in": 2, "out": 2}, ownerRow(plainOwners, "1"))

	resultCode, status, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe(filterLimit, rowKeyFamily, fam.String(), pipeOpStatus)...)
	require.NoError(t, err)
	require.Equal(t, statusDone, resultCode)
	data, isMap := status.(map[string]any)
	require.True(t, isMap, "status answer is %T, want map[string]any", status)
	owners, isList := data["route-counts-by-owner"].([]map[string]any)
	require.True(t, isList, "status route-counts-by-owner is %T, want []map[string]any", data["route-counts-by-owner"])
	require.Equal(t, map[string]any{"owner": "1", rowKeyAddress: addr.String(), "in": 2, "out": 2, "accepted-prefixes": 1, "sent-prefixes": 1}, ownerRow(owners, "1"))
	require.Equal(t, map[string]any{"owner": "2", rowKeyAddress: addr.String(), "in": 0, "out": 0, "accepted-prefixes": 0, "sent-prefixes": 0}, ownerRow(owners, "2"))
}

func TestRIBStatusSelectedTableRevisionIsFamilyScoped(t *testing.T) {
	r := newTestRIBManager(t)
	v4 := family.IPv4Unicast
	v6 := family.IPv6Unicast
	prefix4 := netip.MustParsePrefix("203.0.113.0/24")
	prefix6 := netip.MustParsePrefix("2001:db8::/32")
	shard4 := r.bestPrev.familyShards(v4, true).shardFor(prefix4)
	shard6 := r.bestPrev.familyShards(v6, true).shardFor(prefix6)
	shard4.store.insert(prefix4, nil, bestPrevRecord{}, "")
	shard6.store.insert(prefix6, nil, bestPrevRecord{}, "")
	shard6.store.delete(prefix6, nil)

	scoped := r.statusWithPrefixCounts(scopedTo(v4), true)
	require.Equal(t, uint64(1), scoped["rib-entries"])
	require.Equal(t, uint64(1), scoped["table-version"])
	all := r.statusWithPrefixCounts(everyFamily, true)
	require.Equal(t, uint64(1), all["rib-entries"])
	require.Equal(t, uint64(3), all["table-version"])
}

// VALIDATES: Inline selected-record bytes follow the selected family and
// include the native record shape for families without CIDR storage.
func TestRIBStatusBytesCountSelectedRecordsByFamily(t *testing.T) {
	r := newTestRIBManager(t)
	cidr := family.IPv4Unicast
	native := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	prefix := netip.MustParsePrefix("203.0.113.0/24")
	key := []byte{5, 1, 24, 203, 0, 113}
	r.bestPrev.familyShards(cidr, true).shardFor(prefix).store.insert(prefix, nil, bestPrevRecord{}, "")
	nativeTable := r.bestPrev.familyShards(native, true)
	nativeTable.shards[0].store.insert(netip.Prefix{}, key, bestPrevRecord{}, string(key))

	wantCIDR := uint64(unsafe.Sizeof(bestPrevRecord{}))
	wantNative := uint64(unsafe.Sizeof(opaqueBestPrev{}))
	require.Equal(t, wantCIDR, r.statusWithPrefixCounts(scopedTo(cidr), true)["rib-record-bytes"])
	require.Equal(t, wantNative, r.statusWithPrefixCounts(scopedTo(native), true)["rib-record-bytes"])
	require.Equal(t, wantCIDR+wantNative, r.statusWithPrefixCounts(everyFamily, true)["rib-record-bytes"])
	require.Equal(t, uint64(0), r.statusWithPrefixCounts(scopedTo(family.IPv6Unicast), true)["rib-record-bytes"])
}
