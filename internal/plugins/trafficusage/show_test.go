// VALIDATES: the `show traffic-usage` RPC is registered with a handler, and the
// handler reports not-configured (rather than panicking) when the plugin is idle.
// PREVENTS: the command 404ing at dispatch; a nil-monitor panic on show.

package trafficusage

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

func TestShowTrafficUsageRegistered(t *testing.T) {
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		if r.WireMethod == "ze-trafficusage:show-traffic-usage" {
			assert.NotNil(t, r.Handler, "ze-trafficusage:show-traffic-usage must have a handler")
			return
		}
	}
	require.Fail(t, "ze-trafficusage:show-traffic-usage RPC is not registered")
}

func TestShowTrafficUsageNotConfigured(t *testing.T) {
	activeMonitor.Store(nil)
	resp, err := handleShowTrafficUsage(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
}

func TestShowTrafficUsage(t *testing.T) {
	fa := newFakeAttacher()
	fa.result = counts{
		ingressPort: map[portProto]uint64{{port: 443, proto: 6}: 1000},
		egressPort:  map[portProto]uint64{{port: 53, proto: 17}: 500},
		ingressIP:   map[netip.Addr]uint64{netip.MustParseAddr("10.0.0.1"): 2000},
		mapEntries:  map[string]int{"port_ingress": 1},
	}
	m := newMonitor(fa, stubResolver(map[string]int{"eth0": 10}))
	_ = m.Reconcile(&Config{Enabled: true, Interval: time.Second, Interfaces: ifcList(1024, true, "eth0")})
	activeMonitor.Store(m)
	defer activeMonitor.Store(nil)

	// No pipes -> named {"interfaces": [...]} envelope of interface maps.
	resp, err := handleShowTrafficUsage(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	envelope, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "data should be a named object envelope")
	list, ok := envelope[fieldInterfaces].([]plugin.Map)
	require.True(t, ok, "interfaces field should be a slice of interface maps")
	require.Len(t, list, 1)
	assert.Equal(t, "eth0", list[0]["interface"])
	assert.NotNil(t, list[0]["ingress-ports"])
	assert.NotNil(t, list[0]["ingress-ips"]) // present because track-ip populated them

	// | limit name filter -> single interface map.
	limitEth0 := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyName, "eth0"}},
	})
	resp, err = handleShowTrafficUsage(nil, limitEth0)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	one, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, "eth0", one["interface"])

	// unknown interface -> error naming the monitored interfaces.
	limitMissing := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyName, "missing"}},
	})
	resp, _ = handleShowTrafficUsage(nil, limitMissing)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "missing")
	assert.Contains(t, resp.Error, "traffic usage monitors the interfaces eth0")
}

// VALIDATES: show traffic usage types its | limit name key by the name kind
// and declares name as its default selector, so the dispatcher judges a word
// typed after it: one word is the interface, the word `name` included (the
// name kind takes any word), and two words are refused by the leftover-word
// refusal with the `| limit name` usage as the fix.
// PREVENTS: the handler reading or refusing a positional word itself (AC-9),
// and two words taken as one interface.
func TestShowTrafficUsageWordJudgedByDispatcher(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowTrafficUsage)
	require.Len(t, filters, 1)
	assert.Equal(t, map[string]string{limitKeyName: command.ValueKindName}, filters[0].KeyKinds)
	selector, declared := command.DefaultSelectorForCommand(cmdShowTrafficUsage)
	require.True(t, declared)
	key, isKey := selector.Key()
	assert.True(t, isKey)
	assert.Equal(t, limitKeyName, key)

	restore := command.ReplaceArgDefSourceForTest(func(string) ([]command.ArgDef, error) { return nil, nil })
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(restore) })
	require.NoError(t, command.RegisterCommandPath(cmdShowTrafficUsage))

	got, err := command.CanonicalLine("show traffic usage eth0")
	require.NoError(t, err)
	assert.Equal(t, "show traffic usage | limit name eth0", got)

	got, err = command.CanonicalLine("show traffic usage name")
	require.NoError(t, err)
	assert.Equal(t, "show traffic usage | limit name name", got)

	for _, tc := range []struct{ input, fix string }{
		{"show traffic usage name eth0", "show traffic usage | limit name name1"},
	} {
		_, err := command.CanonicalLine(tc.input)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%s: want an operator refusal, got %v", tc.input, err)
		assert.Equal(t, tc.fix, refusal.Fix(), tc.input)
		assert.Equal(t, "show traffic usage declares no argument or view that takes them; one word after it is the value of its default selector, never two or more", refusal.Why(), tc.input)
	}

	_, err = command.CanonicalLine("show traffic usage eth0 eth1")
	_, ok := errors.AsType[*opererr.Error](err)
	assert.True(t, ok, "two words: want an operator refusal, got %v", err)
}

// VALIDATES: AC-6 — show traffic usage renders canonical RFC 5952 IPv6
// addresses in ingress-ips / egress-ips, icmpv6 in ingress-ports, and
// ip6_ingress / ip6_egress in map-entries.
func TestShowTrafficUsageIPv6(t *testing.T) {
	fa := newFakeAttacher()
	fa.result = counts{
		ingressPort: map[portProto]uint64{{port: 0, proto: 58}: 640},
		egressPort:  map[portProto]uint64{{port: 53, proto: 17}: 320},
		ingressIP: map[netip.Addr]uint64{
			netip.MustParseAddr("10.0.0.1"):                                1000,
			netip.MustParseAddr("2001:0db8:0000:0000:0000:0000:0000:0001"): 4096,
		},
		egressIP: map[netip.Addr]uint64{
			netip.MustParseAddr("2001:0db8:0000:0000:0000:0000:0000:0002"): 2048,
		},
		mapEntries: map[string]int{
			"port_ingress": 1,
			"ip_ingress":   1,
			"ip6_ingress":  1,
			"ip6_egress":   1,
		},
	}
	m := newMonitor(fa, stubResolver(map[string]int{"eth0": 10}))
	_ = m.Reconcile(&Config{Enabled: true, Interval: time.Second, Interfaces: ifcList(1024, true, "eth0")})
	activeMonitor.Store(m)
	defer activeMonitor.Store(nil)

	limitEth0 := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyName, "eth0"}},
	})
	resp, err := handleShowTrafficUsage(nil, limitEth0)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	one, ok := resp.Data.(plugin.Map)
	require.True(t, ok)

	inPorts, ok := one["ingress-ports"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	assert.Contains(t, inPorts, plugin.Map{"port": 0, "protocol": "icmpv6", "bytes": uint64(640)})

	inIPs, ok := one["ingress-ips"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	assert.Contains(t, inIPs, plugin.Map{"ip": "10.0.0.1", "bytes": uint64(1000)})
	assert.Contains(t, inIPs, plugin.Map{"ip": "2001:db8::1", "bytes": uint64(4096)})

	outIPs, ok := one["egress-ips"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	assert.Contains(t, outIPs, plugin.Map{"ip": "2001:db8::2", "bytes": uint64(2048)})

	entries, ok := one["map-entries"].(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 1, entries["ip6_ingress"])
	assert.Equal(t, 1, entries["ip6_egress"])
}
