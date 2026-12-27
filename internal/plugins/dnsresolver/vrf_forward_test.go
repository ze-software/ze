// Design: docs/architecture/dns/lan-resolver.md -- VRF-scoped forward server source resolution and dialing
// Design: docs/architecture/config/yang-config-design.md -- per-instance ListenerCandidate resolution
// Related: config.go -- parseListener, parseForward, parseUpstream
// Related: register_interface_use.go -- dnsResolverListenerCandidatesFromTree
// Related: forward.go -- exchangeInDevice, exchangeWireInDevice

package dnsresolver

import (
	"encoding/binary"
	"encoding/json"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/network"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// TestDNSResolverForwardNetworkInstanceConfig verifies network-instance
// extraction on listeners and forward servers, ListenerCandidate population,
// per-instance source-address listener filtering, and cross-VRF refusal of
// source-listener.
func TestDNSResolverForwardNetworkInstanceConfig(t *testing.T) {
	baseJSON := func(listeners, server string) string {
		return `{"service":{"dns-resolver":{"enabled":"true",` +
			`"listener":{` + listeners + `},` +
			`"allow-from":["127.0.0.0/8"],` +
			`"forward":{"server":[` + server + `]}}}}`
	}

	// Same IPv4 family listeners in different instances are unambiguous inside
	// each forward server's own network-instance.
	listeners := `"lan":{"ip":"127.0.0.1"},"mgmt_lan":{"ip":"127.0.0.2","network-instance":"mgmt"}`
	cfg, err := parseConfig(baseJSON(listeners, `{"ip":"192.0.2.53","source-address":"listener","network-instance":"mgmt"}`))
	require.NoError(t, err)
	require.Len(t, cfg.Listeners, 2)
	assert.Empty(t, cfg.Listeners[0].NetworkInstance)
	assert.Equal(t, "mgmt", cfg.Listeners[1].NetworkInstance)
	require.Len(t, cfg.Forward, 1)
	assert.NoError(t, cfg.Forward[0].SourceErr)
	assert.Equal(t, "mgmt", cfg.Forward[0].NetworkInstance)
	assert.Equal(t, netip.MustParseAddr("127.0.0.2"), cfg.Forward[0].Source.Addr())

	// Explicit "default" normalizes to empty device and selects default listener.
	cfgDef, err := parseConfig(baseJSON(listeners, `{"ip":"192.0.2.53","source-address":"listener","network-instance":"default"}`))
	require.NoError(t, err)
	require.Len(t, cfgDef.Forward, 1)
	assert.NoError(t, cfgDef.Forward[0].SourceErr)
	assert.Empty(t, cfgDef.Forward[0].NetworkInstance)
	assert.Equal(t, netip.MustParseAddr("127.0.0.1"), cfgDef.Forward[0].Source.Addr())

	// source-listener naming a listener in another network-instance is refused.
	cfgCross, err := parseConfig(baseJSON(listeners, `{"ip":"192.0.2.53","source-listener":"lan","network-instance":"mgmt"}`))
	require.NoError(t, err)
	require.Len(t, cfgCross.Forward, 1)
	require.ErrorContains(t, cfgCross.Forward[0].SourceErr, "source-listener")
	assert.False(t, cfgCross.Forward[0].usable())

	// source-listener naming a listener in the same network-instance succeeds.
	cfgSame, err := parseConfig(baseJSON(listeners, `{"ip":"192.0.2.53","source-listener":"mgmt_lan","network-instance":"mgmt"}`))
	require.NoError(t, err)
	require.Len(t, cfgSame.Forward, 1)
	assert.NoError(t, cfgSame.Forward[0].SourceErr)
	assert.Equal(t, netip.MustParseAddr("127.0.0.2"), cfgSame.Forward[0].Source.Addr())

	// Tree candidate reader preserves ListenerCandidate.NetworkInstance.
	root := config.NewTree()
	res := root.GetOrCreateContainer(configRootService).GetOrCreateContainer("dns-resolver")
	l1 := config.NewTree()
	l1.Set("ip", "127.0.0.1")
	res.AddListEntry("listener", "lan", l1)
	l2 := config.NewTree()
	l2.Set("ip", "127.0.0.2")
	l2.Set("network-instance", "mgmt")
	res.AddListEntry("listener", "mgmt_lan", l2)

	cands := dnsResolverListenerCandidatesFromTree(root)
	assert.Equal(t, []config.ListenerCandidate{
		{Name: "lan", IP: "127.0.0.1"},
		{Name: "mgmt_lan", IP: "127.0.0.2", NetworkInstance: "mgmt"},
	}, cands)
}

// TestInterfaceUsesDNSResolverForwardNetworkInstance verifies
// SupportsNetworkInstance on service/dns-resolver/forward/server source-address
// permits instance-local IPs and rejects mismatched instances.
func TestInterfaceUsesDNSResolverForwardNetworkInstance(t *testing.T) {
	reg, err := ni.NewRegistry([]ni.Instance{
		{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth1"}},
		{Name: "red", TableID: 1002, Interfaces: []string{"eth2"}},
	})
	require.NoError(t, err)

	makeRoot := func(src, inst string) map[string]any {
		srv := map[string]any{
			"ip":             "192.0.2.53",
			"source-address": src,
		}
		if inst != "" {
			srv["network-instance"] = inst
		}
		b, err := json.Marshal(map[string]any{
			"service": map[string]any{
				"dns-resolver": map[string]any{
					"enabled": "true",
					"forward": map[string]any{
						"server": map[string]any{"192.0.2.53": srv},
					},
				},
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

// TestDNSResolverExchangeInDeviceNoFallback starts local UDP and TCP DNS
// responders and proves exchangeInDevice dials normally for default/"" while
// failing without contacting default when a named VRF device is absent.
func TestDNSResolverExchangeInDeviceNoFallback(t *testing.T) {
	var udpCount atomic.Int32
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	udpAddr := netip.MustParseAddrPort(pc.LocalAddr().String())
	udpSrv := &dns.Server{
		PacketConn: pc,
		Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
			udpCount.Add(1)
			msg := new(dns.Msg)
			msg.SetReply(req)
			_ = w.WriteMsg(msg)
		}),
	}
	go udpSrv.ActivateAndServe() //nolint:errcheck // stopped via cleanup
	t.Cleanup(func() { _ = udpSrv.Shutdown() })

	var tcpCount atomic.Int32
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	tcpAddr := netip.MustParseAddrPort(ln.Addr().String())
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			tcpCount.Add(1)
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				var lenBuf [2]byte
				if _, err := c.Read(lenBuf[:]); err != nil {
					return
				}
				n := int(binary.BigEndian.Uint16(lenBuf[:]))
				body := make([]byte, n)
				if _, err := c.Read(body); err != nil {
					return
				}
				req := new(dns.Msg)
				if err := req.Unpack(body); err != nil {
					return
				}
				resp := new(dns.Msg)
				resp.SetReply(req)
				wire, err := resp.Pack()
				if err != nil {
					return
				}
				binary.BigEndian.PutUint16(lenBuf[:], uint16(len(wire)))
				_, _ = c.Write(append(lenBuf[:], wire...))
			}(conn)
		}
	}()

	src := network.SourceAddressAuto()
	deadline := time.Now().Add(2 * time.Second)
	query := upstreamQuery(dns.Question{Name: "vrf-test.example.", Qtype: dns.TypeA, Qclass: dns.ClassINET}, dns.Id())

	_, err = exchangeInDevice(networkUDP, udpAddr, src, "default", query, deadline)
	require.NoError(t, err)
	assert.Equal(t, int32(1), udpCount.Load())

	_, err = exchangeInDevice(networkUDP, udpAddr, src, "vrf-nonexistent", query, deadline)
	require.Error(t, err)
	assert.Equal(t, int32(1), udpCount.Load(), "UDP absent VRF must not fall back to default")

	_, err = exchangeInDevice(networkTCP, tcpAddr, src, "default", query, deadline)
	require.NoError(t, err)
	assert.Equal(t, int32(1), tcpCount.Load())

	_, err = exchangeInDevice(networkTCP, tcpAddr, src, "vrf-nonexistent", query, deadline)
	require.Error(t, err)
	assert.Equal(t, int32(1), tcpCount.Load(), "TCP absent VRF must not fall back to default")
}
