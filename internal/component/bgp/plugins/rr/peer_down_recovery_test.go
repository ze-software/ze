// Design: docs/guide/route-reflection.md -- departure withdrawal under ze's Path Identifier
// RFC: standards/rfc/short/rfc7911.md -- Section 2, a re-advertised route carries the speaker's own Path Identifier

package rr

import (
	"context"
	"encoding/hex"
	"net"
	"slices"
	"testing"
	"time"

	"encoding/json"
	"fmt"

	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpn"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// peerDownRequest is one request the route reflector sent on a peer down, as
// the engine's DirectBridge received it.
type peerDownRequest struct {
	owner, session uint64
	selector       string
	command        string
	meta           map[string]any
}

// newPeerDownReflector returns a route reflector wired to a DirectBridge that
// records every UpdateRouteSel request it is sent.
func newPeerDownReflector(t *testing.T, original peerIdentity) (*routeReflector, chan peerDownRequest) {
	t.Helper()
	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	p := sdk.NewWithConn("rr-down-test", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { _ = p.Close() })
	requests := make(chan peerDownRequest, 4)
	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if result, handled, err := rrFixtureLeaseRPC(method, params); handled {
			return result, err
		}
		var input rpc.UpdateRouteInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		if method != rpc.MethodUpdateRoute {
			return nil, fmt.Errorf("unexpected departure RPC %s", method)
		}
		requests <- peerDownRequest{selector: input.PeerSelector, command: input.Command, meta: input.Meta, owner: input.DestinationOwner, session: input.DestinationSession}
		return json.Marshal(rpc.UpdateRouteOutput{Withdrawn: 2})
	})
	bridge.SetReady()
	rr := &routeReflector{plugin: p, peers: make(map[peerIdentity]*peerState), withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
	rrFixtureStart(t, rr, original, 70, 7, 141)
	rrFixtureStart(t, rr, rrOriginalFixture(t, "192.0.2.2", 702, 42), 0, 7, 142)
	t.Cleanup(rr.stopDepartures)
	return rr, requests
}

// TestPeerDownIsSourceOwnedRecovery takes down an ADD-PATH source that holds
// two paths of one prefix, in unicast and in VPNv4.
//
// VALIDATES: the departure goes to the engine as a source-DOWN recovery: the
// request carries meta recovery-source naming the departed peer, excludes that
// peer, names both paths under the source's own identifiers, and the down's
// departure worker sent it before it stopped (stopDepartures).
// PREVENTS: a plain withdrawal, which the engine writes with the source's
// Path Identifier as given. ze re-advertised each path to an ADD-PATH
// destination under its own identifier, so that destination kept both paths.
// RFC 7911 Section 2: "A BGP speaker that re-advertises a route MUST generate
// its own Path Identifier to be associated with the re-advertised route."
// Only the engine's recovery maps the source's identifier to the destination's.
func TestPeerDownIsSourceOwnedRecovery(t *testing.T) {
	const source = "192.0.2.1"
	path11 := []byte{0, 0, 0, 11, 8, 10}
	path12 := []byte{0, 0, 0, 12, 8, 10}
	vpn11 := rrVPNRoute(vpn.IPv4VPN, true, 11, 1, 10, 0x000641)
	vpn12 := rrVPNRoute(vpn.IPv4VPN, true, 12, 1, 10, 0x000641)
	tests := []struct {
		name     string
		announce func(t *testing.T, rr *routeReflector)
		command  string
	}{
		{
			name: "ipv4/unicast",
			announce: func(t *testing.T, rr *routeReflector) {
				t.Helper()
				origin := []byte{0x40, 1, 1, 0}
				rrOriginalWire(t, rr, rrOriginalFixture(t, source, 701, 41), 70, 80, rrAddPathUpdate(t, nil, origin, append(append([]byte{}, path11...), path12...)))
			},
			command: "update hex nlri ipv4/unicast addpath del " + hex.EncodeToString(path11) + " del " + hex.EncodeToString(path12),
		},
		{
			name: "ipv4/mpls-vpn",
			announce: func(t *testing.T, rr *routeReflector) {
				t.Helper()
				rrApplyVPN(t, rr, vpn.IPv4VPN, true, 14, append(append([]byte{}, vpn11...), vpn12...))
			},
			command: "update hex nlri " + vpn.IPv4VPN.String() + " addpath del " + hex.EncodeToString(vpn11) + " del " + hex.EncodeToString(vpn12),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr, requests := newPeerDownReflector(t, rrOriginalFixture(t, "192.0.2.1", 701, 41))
			tt.announce(t, rr)
			rr.handleStateDown(rrOriginalFixture(t, source, 701, 41), 7)
			var got peerDownRequest
			select {
			case got = <-requests:
			case <-time.After(5 * time.Second):
				t.Fatal("peer-down sent no request")
			}
			rr.stopDepartures()
			if got.command != tt.command {
				t.Fatalf("peer-down command = %q, want %q", got.command, tt.command)
			}
			if want := "192.0.2.2"; got.selector != want {
				t.Fatalf("peer-down selector = %q, want %q", got.selector, want)
			}
			if got.owner != 702 || got.session != 142 {
				t.Fatalf("departure lost captured destination: %+v", got)
			}
			if got.meta["recovery-source"] != source {
				t.Fatalf("peer-down meta = %v, want recovery-source %s: a plain withdrawal names the source's Path Identifiers to every destination", got.meta, source)
			}
			if got.meta["recovery-generation"] != "7" {
				t.Fatalf("peer-down meta = %v, want recovery-generation 7: the departure names the session its down ended", got.meta)
			}
			select {
			case extra := <-requests:
				t.Fatalf("peer-down sent a second request %+v, want one", extra)
			default:
			}
		})
	}
}

// TestPeerDownSkipsRetainedFamilies takes down an ADD-PATH source holding two
// unicast paths and two VPNv4 paths while an in-process bgp-gr owner retains
// one of the two families for that source, as bgp-gr's bgp-gr/retention
// event delivered ahead of the DOWN says.
//
// VALIDATES: the retained family's routes reach the engine as no departure at
// all, the other family's routes still do, and a retention verdict for a
// different peer suppresses nothing.
// PREVENTS: a GR or LLGR source's routes withdrawn from every destination at
// the DOWN, during the restart window. RFC 4724 Section 4.2: "it MUST
// retain the routes received from the peer for all the address families that
// were previously received in the Graceful Restart Capability".
// The engine's recovery withdraws each destination's own copy, so a retained
// route sent as a departure is really withdrawn at an ADD-PATH destination.
func TestPeerDownSkipsRetainedFamilies(t *testing.T) {
	const source = "192.0.2.1"
	const other = "192.0.2.2"
	path11 := []byte{0, 0, 0, 11, 8, 10}
	path12 := []byte{0, 0, 0, 12, 8, 10}
	vpn11 := rrVPNRoute(vpn.IPv4VPN, true, 11, 1, 10, 0x000641)
	vpn12 := rrVPNRoute(vpn.IPv4VPN, true, 12, 1, 10, 0x000641)
	unicastCommand := "update hex nlri ipv4/unicast addpath del " + hex.EncodeToString(path11) + " del " + hex.EncodeToString(path12)
	vpnCommand := "update hex nlri " + vpn.IPv4VPN.String() + " addpath del " + hex.EncodeToString(vpn11) + " del " + hex.EncodeToString(vpn12)
	tests := []struct {
		name                              string
		retainedPeer                      string
		retainedOwner, retainedConnection uint64
		retainedFam                       family.Family
		wantCommands                      []string
	}{
		{name: "retained unicast", retainedPeer: source, retainedOwner: 701, retainedConnection: 41, retainedFam: family.IPv4Unicast, wantCommands: []string{vpnCommand}},
		{name: "retained vpn", retainedPeer: source, retainedOwner: 701, retainedConnection: 41, retainedFam: vpn.IPv4VPN, wantCommands: []string{unicastCommand}},
		{name: "another peer retained", retainedPeer: other, retainedOwner: 702, retainedConnection: 42, retainedFam: family.IPv4Unicast, wantCommands: []string{unicastCommand, vpnCommand}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr, requests := newPeerDownReflector(t, rrOriginalFixture(t, "192.0.2.1", 701, 41))
			mustDispatchText(t, rr, "peer "+source+" remote as 65001 state up peer-owner 701 connection-id 41 session-generation 7 destination-session 141 reason attached is-ibgp true rr-client true")
			mustDispatchText(t, rr, "peer "+other+" remote as 65002 state up peer-owner 702 connection-id 42 session-generation 7 destination-session 142 reason attached is-ibgp true rr-client true")
			// bgp-gr's verdict reaches bgp-rr as the bgp-gr/retention event,
			// through the same event handler the DOWN arrives on, before it.
			mustDispatchText(t, rr, retentionEvent(t, tt.retainedPeer, tt.retainedOwner, tt.retainedConnection, tt.retainedFam))
			origin := []byte{0x40, 1, 1, 0}
			rrOriginalWire(t, rr, rrOriginalFixture(t, source, 701, 41), 70, 80, rrAddPathUpdate(t, nil, origin, append(append([]byte{}, path11...), path12...)))
			rrApplyVPN(t, rr, vpn.IPv4VPN, true, 14, append(append([]byte{}, vpn11...), vpn12...))
			rr.handleStateDown(rrOriginalFixture(t, source, 701, 41), 7)

			rr.stopDepartures()
			close(requests)
			var got []string
			for request := range requests {
				if request.meta["recovery-source"] != source {
					t.Fatalf("peer-down meta = %v, want recovery-source %s", request.meta, source)
				}
				got = append(got, request.command)
			}
			slices.Sort(got)
			wantCommands := slices.Clone(tt.wantCommands)
			slices.Sort(wantCommands)
			if !slices.Equal(got, wantCommands) {
				t.Fatalf("peer-down commands = %q, want %q", got, wantCommands)
			}
		})
	}
}

// retentionEvent renders bgp-gr's verdict retaining fam for peer as the
// enveloped bgp-gr/retention event bgp-rr's event handler receives.
func retentionEvent(t *testing.T, peer string, owner, connection uint64, fams ...family.Family) string {
	t.Helper()
	payload, err := retention.Encode(owner, connection, peer, fams)
	if err != nil {
		t.Fatal(err)
	}
	return `{"namespace":"` + retention.Namespace + `","event":"` + retention.EventType + `","payload":` + payload + `}`
}

// TestRetentionVerdictConsumedPerDown proves bgp-rr decides each DOWN from the
// verdict bgp-gr emitted for that DOWN and clears it: a second DOWN with no
// new verdict retains nothing, and a verdict recorded for one peer survives
// another peer's DOWN.
// PREVENTS: R-10, a stale verdict from an earlier DOWN kept at a later one,
// which would keep routes RFC 4724 Section 4.2 no longer covers.
func TestRetentionVerdictConsumedPerDown(t *testing.T) {
	const source = "192.0.2.1"
	const other = "192.0.2.2"
	path11 := []byte{0, 0, 0, 11, 8, 10}
	unicastCommand := "update hex nlri ipv4/unicast addpath del " + hex.EncodeToString(path11)
	origin := []byte{0x40, 1, 1, 0}

	rr, requests := newPeerDownReflector(t, rrOriginalFixture(t, "192.0.2.1", 701, 41))
	mustDispatchText(t, rr, "peer "+source+" remote as 65001 state up peer-owner 701 connection-id 41 session-generation 7 destination-session 141 reason attached is-ibgp true rr-client true")
	mustDispatchText(t, rr, "peer "+other+" remote as 65002 state up peer-owner 702 connection-id 42 session-generation 7 destination-session 142 reason attached is-ibgp true rr-client true")
	mustDispatchText(t, rr, retentionEvent(t, source, 701, 41, family.IPv4Unicast))
	mustDispatchText(t, rr, retentionEvent(t, other, 702, 42, family.IPv4Unicast))
	rrOriginalWire(t, rr, rrOriginalFixture(t, source, 701, 41), 70, 80, rrAddPathUpdate(t, nil, origin, path11))
	rr.handleStateDown(rrOriginalFixture(t, source, 701, 41), 7)
	rrFixtureStart(t, rr, rrOriginalFixture(t, source, 701, 44), 71, 8, 144)
	rrOriginalWire(t, rr, rrOriginalFixture(t, source, 701, 44), 71, 81, rrAddPathUpdate(t, nil, origin, path11))
	rr.handleStateDown(rrOriginalFixture(t, source, 701, 44), 8)
	if retained, err := rr.retained.Take(702, 42); err != nil || !retained[family.IPv4Unicast] {
		t.Fatal("another peer's DOWN consumed this peer's verdict")
	}
	rr.stopDepartures()
	close(requests)
	var got []string
	for request := range requests {
		got = append(got, request.command)
	}
	if !slices.Equal(got, []string{unicastCommand}) {
		t.Fatalf("peer-down commands = %q, want only the second DOWN's %q", got, unicastCommand)
	}
}
