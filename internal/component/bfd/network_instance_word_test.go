// Design: docs/architecture/bfd.md -- the network instance of a session, as an operator writes and reads it
// Related: config.go -- keyNetworkInstance
// Related: bfd.go -- pluginService.Snapshot and SessionDetail

package bfd

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/clock"
)

// VALIDATES: spec-vrf-4d AC-1 and AC-2 -- `network-instance red` puts a session
// of each list in red, and an entry without the leaf is in default. The old word
// is refused, and the refusal lists the accepted words.
// PREVENTS: a session that runs in default because its instance was not read, and
// an old config that loads without the instance it names.
//
// MUTATION: read the leaf "vrf" in parseSingleHopSession or in
// parseMultiHopSession, and that list has its session in default. Give the
// grouping session-network-instance of ze-bfd-conf.yang the leaf vrf beside the
// new one, and the old word is accepted.
func TestBFDSessionNamesNetworkInstance(t *testing.T) {
	for _, list := range []string{"single-hop-session", "multi-hop-session"} {
		t.Run(list, func(t *testing.T) {
			instanceOf := func(leaf string) string {
				t.Helper()
				cfg, err := parseBFDConfigText(t, "bfd { "+list+" 192.0.2.7 { local 192.0.2.1; "+leaf+" } }")
				require.NoError(t, err)
				require.Len(t, cfg.sessions, 1)
				return cfg.sessions[0].vrf
			}
			require.Equal(t, "red", instanceOf("network-instance red;"))
			require.Equal(t, api.DefaultVRF, instanceOf(""))

			_, err := parseBFDConfigText(t, "bfd { "+list+" 192.0.2.7 { local 192.0.2.1; vrf red; } }")
			require.ErrorContains(t, err, "unknown field in "+list+": vrf (valid keys: ")
			require.ErrorContains(t, err, "network-instance")
		})
	}
}

// serviceWithSessions answers a service that holds requests, each on the loop of
// its instance and hop mode. No loop is started, so every session stays Down.
func serviceWithSessions(t *testing.T, requests ...api.SessionRequest) *pluginService {
	t.Helper()
	state := newRuntimeState()
	for i := range requests {
		req := requests[i]
		key := loopKey{vrf: req.VRF, mode: req.Mode}
		if state.loops[key] == nil {
			near, _ := transport.Pair(req.Mode, netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.7"))
			state.loops[key] = engine.NewLoop(near, clock.RealClock{})
		}
		_, err := state.loops[key].EnsureSession(req)
		require.NoError(t, err)
	}
	return &pluginService{state: state}
}

// sessionRow is what identifies a row of `show bfd`.
type sessionRow struct{ mode, instance, peer, link string }

func rowsOf(sessions []api.SessionState) []sessionRow {
	rows := make([]sessionRow, 0, len(sessions))
	for i := range sessions {
		rows = append(rows, sessionRow{sessions[i].Mode, sessions[i].VRF, sessions[i].Peer, sessions[i].Interface})
	}
	return rows
}

// VALIDATES: spec-vrf-4d AC-3 -- `show bfd` lists its rows by mode, then instance,
// then peer, whatever loop holds them.
// PREVENTS: rows that change places from one answer to the next, because the
// loops are kept in a map.
//
// MUTATION: drop the comparison of VRF from the sort of Snapshot, and the
// session of red to 192.0.2.7 comes before the one of blue to 192.0.2.9.
func TestSnapshotSortsByInstance(t *testing.T) {
	low, high := netip.MustParseAddr("192.0.2.7"), netip.MustParseAddr("192.0.2.9")
	local := netip.MustParseAddr("192.0.2.1")
	svc := serviceWithSessions(
		t,
		api.SessionRequest{Peer: low, Local: local, VRF: "red", Mode: api.SingleHop, Interface: "eth1"},
		api.SessionRequest{Peer: low, Local: local, VRF: "red", Mode: api.MultiHop},
		api.SessionRequest{Peer: high, Local: local, VRF: api.DefaultVRF, Mode: api.MultiHop},
		api.SessionRequest{Peer: high, Local: local, VRF: "blue", Mode: api.MultiHop},
		api.SessionRequest{Peer: low, Local: local, VRF: "blue", Mode: api.MultiHop},
	)
	require.Equal(t, []sessionRow{
		{"multi-hop", "blue", "192.0.2.7", ""},
		{"multi-hop", "blue", "192.0.2.9", ""},
		{"multi-hop", "default", "192.0.2.9", ""},
		{"multi-hop", "red", "192.0.2.7", ""},
		{"single-hop", "red", "192.0.2.7", "eth1"},
	}, rowsOf(svc.Snapshot()))
}

// VALIDATES: spec-vrf-4d AC-5 -- one peer address has a session on each of two
// links in default and one in red. The narrowed answer has the three, in the
// order of `show bfd`, and no session of another peer. The case of an IPv6
// address does not matter, and an address with no session answers none.
// PREVENTS: an answer with one of several sessions, chosen by the order of a map.
//
// MUTATION: make SessionDetail answer the first match only, and two of the rows
// are gone. Drop the comparison of Interface from the sort of Snapshot, and
// nothing puts eth0 before eth1.
func TestLimitAddressListsEachSession(t *testing.T) {
	peer, other := netip.MustParseAddr("fe80::b"), netip.MustParseAddr("fe80::c")
	local := netip.MustParseAddr("fe80::a")
	svc := serviceWithSessions(
		t,
		api.SessionRequest{Peer: peer, Local: local, VRF: "red", Mode: api.SingleHop, Interface: "eth2"},
		api.SessionRequest{Peer: peer, Local: local, VRF: api.DefaultVRF, Mode: api.SingleHop, Interface: "eth1"},
		api.SessionRequest{Peer: peer, Local: local, VRF: api.DefaultVRF, Mode: api.SingleHop, Interface: "eth0"},
		api.SessionRequest{Peer: other, Local: local, VRF: api.DefaultVRF, Mode: api.SingleHop, Interface: "eth0"},
	)
	want := []sessionRow{
		{"single-hop", "default", "fe80::b", "eth0"},
		{"single-hop", "default", "fe80::b", "eth1"},
		{"single-hop", "red", "fe80::b", "eth2"},
	}
	require.Equal(t, want, rowsOf(svc.SessionDetail("fe80::b")))
	require.Equal(t, want, rowsOf(svc.SessionDetail("FE80::B")))
	require.Empty(t, svc.SessionDetail("fe80::d"))
}
