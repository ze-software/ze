package iface

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// tunnelLockoutBackend is lockoutBackend with the outer addresses of its tunnels.
type tunnelLockoutBackend struct {
	*lockoutBackend
	tunnels map[string]TunnelInfo
}

func (b *tunnelLockoutBackend) GetTunnelInfo(name string) (TunnelInfo, error) {
	tunnel, known := b.tunnels[name]
	if !known {
		return TunnelInfo{}, errors.New("tunnel info: no such device")
	}
	return tunnel, nil
}

// loadTunnelLockoutBackend loads the router of loadLockoutBackend with the given links added.
// The session of 198.51.100.7 leaves by the device route, and the far end 203.0.113.1 of the
// tunnels is reached by eth0.
func loadTunnelLockoutBackend(t *testing.T, route string, links ...fakeIface) *tunnelLockoutBackend {
	t.Helper()
	b := &tunnelLockoutBackend{lockoutBackend: loadLockoutBackend(t), tunnels: make(map[string]TunnelInfo)}
	for _, link := range links {
		b.ifaces[link.name] = link
	}
	b.routes["198.51.100.7"] = map[string]any{"interface": route}
	b.routes["203.0.113.1"] = map[string]any{"interface": "eth0"}
	name := "test-tunnel-" + t.Name()
	require.NoError(t, RegisterBackend(name, func() (Backend, error) { return b, nil }))
	require.NoError(t, LoadBackend(name))
	return b
}

func lockoutError(origin sourceaccess.CommitOrigin, members ...string) error {
	return sourceaccess.CheckCommitLockout(origin, lockoutConfig(plainCards()), lockoutConfig(plainCards(), members...))
}

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- a commit that moves the interface which
// holds the address the session is connected to is refused, although the answers leave by
// another one. The same commit passes for a session to another address, and for one whose
// transport cannot tell its address.
// PREVENTS: a session to the management address of a dummy that is cut when the dummy moves.
// MUTATION: drop the deviceHoldsAddress loop of refuseSessionInterfaceMove (first two cases);
// return true from deviceHoldsAddress for an invalid address (last case).
func TestLockoutChecksTheLocalAddress(t *testing.T) {
	const moved = `interface "eth1", which holds `
	for name, tc := range map[string]struct {
		local   string
		refusal string
	}{
		"address of the interface":    {local: "10.255.0.1:22", refusal: moved + "10.255.0.1, the address"},
		"link-local address":          {local: "[fe80::1%eth1]:22", refusal: moved + "fe80::1%eth1, the address"},
		"address of another":          {local: "192.0.2.1:22"},
		"link-local on another":       {local: "[fe80::1%eth0]:22"},
		"address that is not carried": {},
	} {
		t.Run(name, func(t *testing.T) {
			b := loadLockoutBackend(t)
			b.addrs = map[string][]string{"eth0": {"192.0.2.1/24"}, "eth1": {"10.255.0.1/32", "fe80::1/64"}}
			origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:50000", false, true)
			err := lockoutError(origin.WithLocalAddr(tc.local), "eth1")
			if tc.refusal == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.refusal)
			assert.Contains(t, err.Error(), "network instance red")
			assert.Contains(t, err.Error(), "fix: run commit confirmed <seconds>")
		})
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- for a session inside a tunnel, a commit that
// moves the interface of the outer packets is refused: by the route to the far end, by the
// device the tunnel is bound to, by the outer local address, through a second tunnel, and
// below a VLAN. A commit that moves another interface passes.
// PREVENTS: a session inside a tunnel that is cut when the interface below it moves.
// MUTATION: return path after its first device in sessionPath (every refusal); take the
// first peer in wireguardEndpoint (WireGuard); drop the below branch (bound); drop the
// deviceHoldsAddress loop (outer local address).
func TestLockoutChecksTheOuterInterfaceOfATunnel(t *testing.T) {
	far := netip.MustParseAddr("203.0.113.1")
	wg := fakeIface{name: "wg0", linkType: "wireguard", index: 10}
	gre := fakeIface{name: "gre1", linkType: "gre", index: 11}
	peers := WireguardSpec{Name: "wg0", Peers: []WireguardPeerSpec{
		{EndpointIP: "192.0.2.99", AllowedIPs: []string{"0.0.0.0/0"}},
		{EndpointIP: "203.0.113.1", AllowedIPs: []string{"198.51.100.0/24"}},
	}}
	for name, tc := range map[string]struct {
		route string
		links []fakeIface
		setup func(*tunnelLockoutBackend)
		moves string // the interface that carries the tunnel
		other string // one that does not
	}{
		"WireGuard": {route: "wg0", links: []fakeIface{wg}, moves: "eth0", other: "eth1",
			setup: func(b *tunnelLockoutBackend) {
				b.wgHeld = map[string]WireguardSpec{"wg0": peers}
				b.routes["192.0.2.99"] = map[string]any{"interface": "eth1"}
			}},
		"GRE": {route: "gre1", links: []fakeIface{gre}, moves: "eth0", other: "eth1",
			setup: func(b *tunnelLockoutBackend) { b.tunnels["gre1"] = TunnelInfo{Remote: far} }},
		"bound GRE": {route: "gre1", links: []fakeIface{{name: "gre1", linkType: "gre", index: 11, parentIndex: 3}},
			moves: "eth1", other: "eth0",
			setup: func(b *tunnelLockoutBackend) { b.tunnels["gre1"] = TunnelInfo{Remote: far} }},
		"outer local address": {route: "gre1", links: []fakeIface{gre}, moves: "eth1",
			setup: func(b *tunnelLockoutBackend) {
				b.tunnels["gre1"] = TunnelInfo{Local: netip.MustParseAddr("10.255.0.1"), Remote: far}
				b.addrs = map[string][]string{"eth1": {"10.255.0.1/32"}}
			}},
		"WireGuard in GRE": {route: "wg0", links: []fakeIface{wg, gre}, moves: "eth1", other: "eth0",
			setup: func(b *tunnelLockoutBackend) {
				b.wgHeld = map[string]WireguardSpec{"wg0": peers}
				b.routes["203.0.113.1"] = map[string]any{"interface": "gre1"}
				b.routes["192.0.2.50"] = map[string]any{"interface": "eth1"}
				b.tunnels["gre1"] = TunnelInfo{Remote: netip.MustParseAddr("192.0.2.50")}
			}},
		"VLAN on GRE": {route: "tap0.5", moves: "eth0", other: "eth1",
			links: []fakeIface{
				{name: "tap0.5", linkType: "vlan", index: 12, parentIndex: 13},
				{name: "tap0", linkType: "gretap", index: 13},
			},
			setup: func(b *tunnelLockoutBackend) { b.tunnels["tap0"] = TunnelInfo{Remote: far} }},
	} {
		t.Run(name, func(t *testing.T) {
			b := loadTunnelLockoutBackend(t, tc.route, tc.links...)
			tc.setup(b)
			origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:50000", false, true)
			err := lockoutError(origin, tc.moves)
			require.Error(t, err)
			assert.Contains(t, err.Error(), `interface "`+tc.moves+`", which carries your own session`)
			if tc.other != "" {
				require.NoError(t, lockoutError(origin, tc.other))
			}
		})
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- when Ze cannot find where the outer packets
// of a tunnel leave, a commit that moves any interface is refused and says why.
// PREVENTS: an unknown far end that counts as "another interface".
// MUTATION: return path with no error in place of any one error of sessionPath, tunnelOuter
// or wireguardEndpoint.
func TestLockoutRefusesWhenTheOuterInterfaceIsUnknown(t *testing.T) {
	const wgCause = "WireGuard interface wg0: "
	for name, tc := range map[string]struct {
		link  fakeIface
		setup func(*tunnelLockoutBackend)
		cause string
	}{
		"XFRM": {link: fakeIface{name: "xfrm0", linkType: "xfrm", index: 10}, cause: "the far end of IPsec interface xfrm0 is not known"},
		"peers that cannot be read": {link: fakeIface{name: "wg0", linkType: "wireguard", index: 10}, cause: "netlink is gone",
			setup: func(b *tunnelLockoutBackend) {
				b.getWireguardErr = map[string]error{"wg0": errors.New("netlink is gone")}
			}},
		"address of no peer": {link: fakeIface{name: "wg0", linkType: "wireguard", index: 10},
			cause: wgCause + "no peer is allowed address 198.51.100.7"},
		"peer with no endpoint": {link: fakeIface{name: "wg0", linkType: "wireguard", index: 10}, cause: "has no endpoint",
			setup: func(b *tunnelLockoutBackend) {
				b.wgHeld = map[string]WireguardSpec{"wg0": {Peers: []WireguardPeerSpec{{AllowedIPs: []string{"0.0.0.0/0"}}}}}
			}},
		"tunnel with no far end": {link: fakeIface{name: "gre1", linkType: "gre", index: 10}, cause: "tunnel gre1 has no fixed far end",
			setup: func(b *tunnelLockoutBackend) { b.tunnels["gre1"] = TunnelInfo{FlowBased: true} }},
		"far end with no route": {link: fakeIface{name: "gre1", linkType: "gre", index: 10}, cause: "outer packets of tunnel gre1",
			setup: func(b *tunnelLockoutBackend) {
				b.tunnels["gre1"] = TunnelInfo{Remote: netip.MustParseAddr("192.0.2.77")}
			}},
		"tunnel over itself": {link: fakeIface{name: "gre1", linkType: "gre", index: 10}, cause: "go round in a circle",
			setup: func(b *tunnelLockoutBackend) {
				b.tunnels["gre1"] = TunnelInfo{Remote: netip.MustParseAddr("198.51.100.7")}
			}},
	} {
		t.Run(name, func(t *testing.T) {
			b := loadTunnelLockoutBackend(t, tc.link.name, tc.link)
			if tc.setup != nil {
				tc.setup(b)
			}
			origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:50000", false, true)
			err := lockoutError(origin, "eth1")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.cause)
			assert.Contains(t, err.Error(), "it does not know which interface carries this session")
		})
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- with no interface backend loaded the check
// loads one and judges the commit, and a commit with no instance loads none.
// PREVENTS: a router with no interface block that refuses every commit of an instance, and
// one with no instance that loads a backend for each commit.
// MUTATION: remove the ensureLockoutBackend call (second commit), or move it above the
// ContainsFunc return (first commit), in refuseSessionInterfaceMove.
func TestLockoutLoadsABackendWhenNoneIsLoaded(t *testing.T) {
	b := loadLockoutBackend(t)
	name := ActiveBackendName()
	require.NoError(t, CloseBackend())
	loads := 0
	ensureLockoutBackend = func() error {
		loads++
		return LoadBackend(name)
	}
	t.Cleanup(func() { ensureLockoutBackend = EnsureBackend })

	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:50000", false, true)
	require.NoError(t, lockoutError(origin))
	assert.Zero(t, loads)

	require.NoError(t, lockoutError(origin, "eth1"))
	assert.Equal(t, 1, loads)
	assert.Equal(t, 1, b.listings)
}
