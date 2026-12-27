// Design: docs/features/dns-resolver.md -- network-instance scoping on system name-server
// Design: docs/architecture/resolve.md -- VRF-scoped DNS dialing without fallback
// Design: docs/features/ai-first.md -- readiness probe scoping by network-instance
// Related: system.go -- extractNameServers
// Related: resolv.go -- Resolvers.WatchWithInstances
// Related: doctor.go -- checkDNSResolvers

package system

import (
	"encoding/json"
	"net"
	"testing"

	mdns "github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/network"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// TestNameServerNetworkInstanceExtraction proves extractNameServers reads and
// normalizes network-instance on system/name-server entries.
func TestNameServerNetworkInstanceExtraction(t *testing.T) {
	tree := config.NewTree()
	sys := tree.GetOrCreateContainer("system")

	defEntry := config.NewTree()
	defEntry.Set("source-address", "auto")
	sys.AddListEntry("name-server", "192.0.2.53", defEntry)

	explicitDef := config.NewTree()
	explicitDef.Set("source-address", "auto")
	explicitDef.Set("network-instance", "default")
	sys.AddListEntry("name-server", "198.51.100.53", explicitDef)

	vrfEntry := config.NewTree()
	vrfEntry.Set("source-address", "198.51.100.1")
	vrfEntry.Set("network-instance", "mgmt")
	sys.AddListEntry("name-server", "203.0.113.53", vrfEntry)

	got := extractNameServers(sys)
	require.Equal(t, []NameServer{
		{Address: "192.0.2.53", SourceAddress: "auto"},
		{Address: "198.51.100.53", SourceAddress: "auto"},
		{Address: "203.0.113.53", SourceAddress: "198.51.100.1", NetworkInstance: "mgmt"},
	}, got)
}

// TestResolversNetworkInstancePropagation proves WatchWithInstances delivers
// per-server VRF device names and increments snapshot sequence when a
// server's network-instance changes even if server IP and source stay identical.
func TestResolversNetworkInstancePropagation(t *testing.T) {
	var r Resolvers
	list := DefaultRouterDNSSource()

	type delivery struct {
		seq       uint64
		servers   []string
		instances []string
	}
	var seen []delivery
	stop := r.WatchWithInstances(func(snap *dnssource.Snapshot, instances []string) {
		servers := make([]string, len(snap.Router.Servers))
		for i, addr := range snap.Router.Servers {
			servers[i] = addr.String()
		}
		seen = append(seen, delivery{
			seq:       snap.Sequence,
			servers:   servers,
			instances: append([]string(nil), instances...),
		})
	})
	defer stop()

	require.NoError(t, r.Prepare([]NameServer{
		{Address: "192.0.2.53", SourceAddress: "auto", NetworkInstance: "mgmt"},
		{Address: "198.51.100.53", SourceAddress: "auto", NetworkInstance: "default"},
	}, list))
	assert.Equal(t, []string{"mgmt", ""}, r.ServerNetworkInstances())

	require.NoError(t, r.Configure("", []NameServer{
		{Address: "192.0.2.53", SourceAddress: "auto", NetworkInstance: "red"},
		{Address: "198.51.100.53", SourceAddress: "auto"},
	}, list))
	assert.Equal(t, []string{"red", ""}, r.ServerNetworkInstances())

	require.NoError(t, r.Configure("", []NameServer{
		{Address: "192.0.2.53", SourceAddress: "auto", NetworkInstance: "default"},
		{Address: "198.51.100.53", SourceAddress: "auto"},
	}, list))
	assert.Nil(t, r.ServerNetworkInstances())

	require.Len(t, seen, 4)
	assert.Equal(t, []string{"mgmt", ""}, seen[1].instances)
	assert.Equal(t, []string{"red", ""}, seen[2].instances)
	assert.Nil(t, seen[3].instances)
	assert.Greater(t, seen[2].seq, seen[1].seq)
	assert.Greater(t, seen[3].seq, seen[2].seq)
}

// TestDoctorNameServerNetworkInstanceProbe proves checkDNSResolvers probes
// named-instance entries through dnsResolverRespondsInInstance and that
// dnsEndpointRespondsInInstance fails closed when the VRF device is absent.
func TestDoctorNameServerNetworkInstanceProbe(t *testing.T) {
	previousDefault := dnsResolverResponds
	previousVRF := dnsResolverRespondsInInstance
	t.Cleanup(func() {
		dnsResolverResponds = previousDefault
		dnsResolverRespondsInInstance = previousVRF
	})

	var defaultCalls []string
	var vrfCalls []string
	dnsResolverResponds = func(addr string, _ network.SourceAddress) bool {
		defaultCalls = append(defaultCalls, addr)
		return false
	}
	dnsResolverRespondsInInstance = func(addr string, _ network.SourceAddress, instance string) bool {
		vrfCalls = append(vrfCalls, instance+":"+addr)
		return true
	}

	tree := config.NewTree()
	sys := tree.GetOrCreateContainer("system")
	e1 := config.NewTree()
	e1.Set("source-address", "auto")
	sys.AddListEntry("name-server", "192.0.2.53", e1)

	e2 := config.NewTree()
	e2.Set("source-address", "auto")
	e2.Set("network-instance", "mgmt")
	sys.AddListEntry("name-server", "198.51.100.53", e2)

	diags := checkDNSResolvers(diagnostic.DoctorCheckContext{Tree: tree})
	assert.Empty(t, diags)
	assert.Equal(t, []string{"192.0.2.53"}, defaultCalls)
	assert.Equal(t, []string{"mgmt:198.51.100.53"}, vrfCalls)

	// Start a local UDP DNS responder in default instance and prove probing
	// against an absent VRF device never falls back to default.
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	queries := make(chan struct{}, 2)
	srv := &mdns.Server{
		PacketConn: pc,
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, req *mdns.Msg) {
			queries <- struct{}{}
			msg := new(mdns.Msg)
			msg.SetReply(req)
			_ = w.WriteMsg(msg)
		}),
	}
	go srv.ActivateAndServe() //nolint:errcheck // stopped via cleanup
	t.Cleanup(func() { _ = srv.Shutdown() })

	assert.True(t, dnsEndpointRespondsInInstance(pc.LocalAddr().String(), network.SourceAddressAuto(), ""))
	assert.False(t, dnsEndpointRespondsInInstance(pc.LocalAddr().String(), network.SourceAddressAuto(), "vrf-nonexistent"))
	assert.Len(t, queries, 1, "absent VRF probe must not send packet to default-instance responder")
}

// TestInterfaceUsesNameServerNetworkInstance proves SupportsNetworkInstance on
// system/name-server splits source-address interface validation by instance.
func TestInterfaceUsesNameServerNetworkInstance(t *testing.T) {
	reg, err := ni.NewRegistry([]ni.Instance{
		{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth1"}},
		{Name: "red", TableID: 1002, Interfaces: []string{"eth2"}},
	})
	require.NoError(t, err)

	makeRoot := func(src, inst string) map[string]any {
		ns := map[string]any{"source-address": src}
		if inst != "" {
			ns["network-instance"] = inst
		}
		b, err := json.Marshal(map[string]any{
			"system": map[string]any{
				"name-server": map[string]any{"192.0.2.53": ns},
			},
			"interface": map[string]any{
				"ethernet": map[string]any{
					"eth0": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"192.0.2.1/24"}}}}},
					"eth1": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"198.51.100.1/24"}}}}},
					"eth2": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"203.0.113.1/24"}}}}},
				},
			},
		})
		require.NoError(t, err)
		var out map[string]any
		require.NoError(t, json.Unmarshal(b, &out))
		return out
	}

	require.NoError(t, ni.ValidateInterfaceUses(reg, makeRoot("198.51.100.1", "mgmt"), []string{"ethernet"}))
	require.NoError(t, ni.ValidateInterfaceUses(reg, makeRoot("192.0.2.1", "default"), []string{"ethernet"}))

	errDef := ni.ValidateInterfaceUses(reg, makeRoot("192.0.2.1", "mgmt"), []string{"ethernet"})
	require.Error(t, errDef)
	assert.Contains(t, errDef.Error(), "192.0.2.1")
	assert.Contains(t, errDef.Error(), "mgmt")

	errRed := ni.ValidateInterfaceUses(reg, makeRoot("203.0.113.1", "mgmt"), []string{"ethernet"})
	require.Error(t, errRed)
	assert.Contains(t, errRed.Error(), "203.0.113.1")
	assert.Contains(t, errRed.Error(), "red")
}
