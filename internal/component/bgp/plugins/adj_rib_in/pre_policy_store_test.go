// Design: docs/architecture/plugin/rib-storage-design.md -- opt-in pre-import routes.
package adj_rib_in

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var prePolicyTestPeer = importobserve.Session{
	Address:    netip.MustParseAddr("192.0.2.1"),
	Name:       "edge",
	Owner:      9,
	Connection: 12,
}

func prePolicyTestStore() *prePolicyStore {
	store := &prePolicyStore{}
	store.installConfig(prePolicyConfig{
		peers:    map[string]map[family.Family]bool{"edge": {family.IPv4Unicast: true}},
		maxPaths: 16,
		maxBytes: 4096,
	})
	return store
}

func prePolicyIPv4Body(withdrawn, announced, attrs []byte) []byte {
	var body []byte
	body = binary.BigEndian.AppendUint16(body, uint16(len(withdrawn)))
	body = append(body, withdrawn...)
	body = binary.BigEndian.AppendUint16(body, uint16(len(attrs)))
	body = append(body, attrs...)
	return append(body, announced...)
}

func prePolicyUpdate(t *testing.T, source importobserve.Session, body []byte) importobserve.Message {
	t.Helper()
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	return importobserve.Message{
		Session: source, Kind: importobserve.Update,
		Update: wireu.NewWireUpdate(body, encoding),
	}
}

func TestPrePolicyStoreOwnsOriginalPathsAndWithdraws(t *testing.T) {
	store := prePolicyTestStore()
	origin := []byte{0x40, 1, 1, 0} // IGP in the received UPDATE.
	first := []byte{24, 198, 51, 100}
	second := []byte{24, 203, 0, 113}
	wire := prePolicyIPv4Body(nil, append(append([]byte(nil), first...), second...), origin)
	store.observe(importobserve.Message{Session: prePolicyTestPeer, Kind: importobserve.Opened})
	store.observe(prePolicyUpdate(t, prePolicyTestPeer, wire))
	for i := range wire {
		wire[i] = 0xff // Recycled receive storage cannot rewrite retained paths.
	}
	store.observe(prePolicyUpdate(t, prePolicyTestPeer, prePolicyIPv4Body(first, nil, nil)))
	view, err := store.snapshot(&prePolicySelection{})
	require.NoError(t, err)
	require.Len(t, view.paths, 1)
	require.Equal(t, netip.MustParsePrefix("203.0.113.0/24"), view.paths[0].prefix)
	require.Equal(t, origin, view.paths[0].path.attributes)
}

func TestPrePolicySnapshotCompletenessNeedsOpenOrRefresh(t *testing.T) {
	store := prePolicyTestStore()
	eor := prePolicyUpdate(t, prePolicyTestPeer, []byte{0, 0, 0, 0})
	store.observe(eor) // Capture was enabled after the session opened.
	checkState := func(want string) {
		view, err := store.snapshot(&prePolicySelection{peerFilter: "edge", peerSel: selector.ParseDefault("edge"), family: family.IPv4Unicast})
		require.NoError(t, err)
		require.Len(t, view.coverage, 1)
		require.Equal(t, want, view.coverage[0]["status"])
	}
	checkState("awaiting-full-refresh")
	store.observe(importobserve.Message{Session: prePolicyTestPeer, Kind: importobserve.RefreshBegin, Family: family.IPv4Unicast})
	checkState("refreshing")
	store.observe(importobserve.Message{Session: prePolicyTestPeer, Kind: importobserve.RefreshEnd, Family: family.IPv4Unicast})
	checkState("complete")
}

func TestPrePolicyStoreCapAndConnectionFence(t *testing.T) {
	store := prePolicyTestStore()
	store.config.maxPaths = 1
	origin := []byte{0x40, 1, 1, 0}
	old := prePolicyTestPeer
	replace := old
	replace.Connection++
	store.observe(importobserve.Message{Session: replace, Kind: importobserve.Opened})
	store.observe(prePolicyUpdate(t, replace, prePolicyIPv4Body(nil, []byte{24, 203, 0, 113, 24, 198, 51, 100}, origin)))
	store.observe(prePolicyUpdate(t, replace, []byte{0, 0, 0, 0}))
	store.observe(prePolicyUpdate(t, old, prePolicyIPv4Body(nil, []byte{24, 192, 0, 2}, origin)))
	store.observe(importobserve.Message{Session: old, Kind: importobserve.Closed})
	view, err := store.snapshot(&prePolicySelection{})
	require.NoError(t, err)
	require.Len(t, view.paths, 1)
	require.Equal(t, "incomplete", view.coverage[0]["status"])
	require.Equal(t, replace.Connection, view.paths[0].peer.Connection)
	store.observe(importobserve.Message{Session: replace, Kind: importobserve.Closed})
	view, err = store.snapshot(&prePolicySelection{})
	require.NoError(t, err)
	require.Empty(t, view.paths)
	require.Equal(t, "no-observed-session", view.coverage[0]["status"])
}

func TestPrePolicyRouteViewFiltersAndDecodes(t *testing.T) {
	store := prePolicyTestStore()
	attrs := []byte{0x40, 1, 1, 0, 0x40, 3, 4, 192, 0, 2, 1}
	store.observe(prePolicyUpdate(t, prePolicyTestPeer, prePolicyIPv4Body(nil, []byte{24, 203, 0, 113, 24, 198, 51, 100}, attrs)))
	result, err := store.show("", []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{routeKeyPeer, "edge"}},
		{Name: pipeOpLimit, Args: []string{routeKeyFamily, "ipv4/unicast"}},
		{Name: pipeOpLimit, Args: []string{limitKeyExact, "203.0.113.4/24"}},
	})
	require.NoError(t, err)
	answer, ok := result.(map[string]any)
	require.True(t, ok)
	require.Equal(t, map[string]any{"prefix-count": 1, "path-count": 1}, answer["selection-totals"])
	coverage, ok := answer["coverage"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, false, coverage["complete"])
	require.Len(t, coverage["families"], 1)
	rows, ok := answer[routeKeyRoutes].([]map[string]any)
	require.True(t, ok)
	require.Len(t, rows, 1)
	require.Equal(t, "203.0.113.0/24", rows[0][routeKeyPrefix])
	require.Equal(t, "192.0.2.1", rows[0][routeKeyNextHop])
	require.Contains(t, rows[0], routeKeyAttributes)
	rowAttrs, ok := rows[0][routeKeyAttributes].(map[string]any)
	require.True(t, ok, "route attributes must decode as map[string]any")
	require.Equal(t, "192.0.2.1", rowAttrs[routeKeyAddress])
	require.Equal(t, "edge", rowAttrs[routeKeyPeer])
}

func TestPrePolicyRouteViewRefusesUnheldPeerAndDisabledStore(t *testing.T) {
	store := prePolicyTestStore()
	_, err := store.show("", []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{routeKeyPeer, "another"}}})
	require.ErrorContains(t, err, "no watched peer and family match")
	store.installConfig(prePolicyConfig{})
	_, err = store.show("", nil)
	require.ErrorContains(t, err, "pre-policy routes are disabled")
}

func TestPrePolicyRouteViewRefusesRepeatedPeerFilter(t *testing.T) {
	_, err := readPrePolicySelection("", []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{routeKeyPeer, "edge"}},
		{Name: pipeOpLimit, Args: []string{routeKeyPeer, "*"}},
	}, nil)
	require.ErrorContains(t, err, "use the pre-policy peer filter once")
}
