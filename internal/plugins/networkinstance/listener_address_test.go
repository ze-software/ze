// Design: docs/architecture/cli/command-namespacing.md -- a listener entry is judged in the instance it names

package networkinstance

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// Two listener services of this test binary alone. probeOpen opens its sockets
// in the instance an entry names, and probeClosed in the default one only.
const (
	probeOpen   = "probe-open"
	probeClosed = "probe-closed"
)

func init() {
	config.RegisterListenerInstances(probeOpen)
	for _, service := range []string{probeOpen, probeClosed} {
		if err := config.RegisterServiceBlock(service, service); err != nil {
			panic("BUG: " + err.Error())
		}
		if err := config.RegisterServiceBlock(service+"/server[*]", service+" listener"); err != nil {
			panic("BUG: " + err.Error())
		}
	}
}

// useProbeListeners adds the two services to the schema, on a host that takes a
// named instance.
func useProbeListeners(t *testing.T) {
	t.Helper()
	registerKernelBackend(t)
	t.Cleanup(config.SetSchemaOSForTest("linux"))
	const service = ` {
        leaf enabled { type boolean; default false; }
        list server {
            key "name";
            ze:listener;
            uses zt:listener-name;
            uses zt:listener {
                refine ip { default "127.0.0.1"; }
                refine port { default 7001; }
            }
        }
    }
`
	t.Cleanup(yangtest.UseModule(t, "ze-probe-listener-conf.yang", `module ze-probe-listener-conf {
    yang-version 1.1;
    namespace "urn:ze:probe:listener";
    prefix probe;
    import ze-extensions { prefix ze; }
    import ze-types { prefix zt; }
    container `+probeOpen+service+`    container `+probeClosed+service+"}"))
}

// probeInstances gives red the interface d0, blue the interface d2, and leaves d1
// in the default instance. d0 and d1 both have 10.0.0.1. No interface has
// 192.0.2.99.
const probeInstances = `
    dummy d0 { unit 0 { ipv4 { address [ 192.0.2.1/24 10.0.0.1/24 ]; } ipv6 { address [ 2001:db8::1/64 ]; } } }
    dummy d1 { unit 0 { ipv4 { address [ 198.51.100.1/24 10.0.0.1/24 ]; } } }
    dummy d2 { unit 0 { ipv4 { address [ 203.0.113.1/24 ]; } } }
}
network {
    instance red { table 1001; interface [ d0 ]; }
    instance blue { table 1002; interface [ d2 ]; }
}
`

// probeEntry is one listener entry, main, of a probe service.
type probeEntry struct {
	service, enabled, leaves string
}

// judgeProbeEntry answers what refuseListenerAddresses says of a config with
// probeInstances, the interface backend given, and entry.
func judgeProbeEntry(t *testing.T, backend string, entry probeEntry) []config.TreeFailure {
	t.Helper()
	tree, err := config.ParseTreeForValidation("interface { backend " + backend + ";" + probeInstances +
		entry.service + " { enabled " + entry.enabled + "; server main { " + entry.leaves + " } }")
	require.NoError(t, err)
	return refuseListenerAddresses(tree)
}

// wantProbeRefusal compares the one failure of entry main with the three texts.
// An empty problem means that the entry is accepted.
func wantProbeRefusal(t *testing.T, failures []config.TreeFailure, service, problem, why, fix string) {
	t.Helper()
	if problem == "" {
		require.Empty(t, failures)
		return
	}
	require.Len(t, failures, 1, "one entry has one refusal at a time")
	assert.Equal(t, service+"/server[main]", failures[0].BlockPath)
	coded, ok := errors.AsType[*config.CodedError](failures[0].Err)
	require.True(t, ok, "want a refusal with a code, got %v", failures[0].Err)
	assert.Equal(t, codeConfigNetworkInstance, coded.Code)
	refusal, ok := errors.AsType[*opererr.Error](failures[0].Err)
	require.True(t, ok, "want an operator refusal, got %v", failures[0].Err)
	assert.Equal(t, problem, refusal.Problem())
	assert.Equal(t, why, refusal.Why())
	assert.Equal(t, fix, refusal.Fix())
}

// VALIDATES: spec-vrf-management-listeners AC-12: the address of a listener entry
// is judged in the instance the entry names. Held there, it is accepted. Held only
// by another instance, it is refused with the entry, the interface, the instance
// that has it and the fix. Held nowhere, it is accepted. A start leaves out that
// entry alone, and the strict loads refuse the config.
// PREVENTS: a management listener in a VRF refused for the address of that VRF,
// and a listener that waits for an address its instance never has.
//
// MUTATION: in listenerJudge.refuse ask addressesOf for the default instance, and
// "held in its instance" is refused. Drop the test of Holders, and "held in both"
// is refused. Drop the test of Enabled, and "disabled service" is refused. Drop
// the test of OpensInInstances in refuse, and "service of the default instance
// only, named" gets a second refusal. Remove the registration of refuseListenerAddresses, and every door
// accepts the config. Leave BlockPath out, and the start refuses the whole text.
func TestListenAddressJudgedInItsInstance(t *testing.T) {
	const (
		inRed     = `is only on interface "d0", which belongs to network instance red`
		inBlue    = `is only on interface "d2", which belongs to network instance blue`
		inDefault = `is only on interface "d1", which belongs to network instance default`
		open      = "probe-open server main"
		closed    = "probe-closed server main"
	)
	answersOnly := func(instance string) string {
		return "a listener in network instance " + instance + " answers only on the addresses of that instance"
	}
	for _, tc := range []struct {
		name  string
		entry probeEntry
		// problem is empty when the entry is accepted.
		problem, why, fix string
	}{
		{name: "held in its instance", entry: probeEntry{probeOpen, "true", "ip 192.0.2.1; port 22; network-instance red;"}},
		{name: "IPv6 held in its instance", entry: probeEntry{probeOpen, "true", "ip 2001:db8::1; port 22; network-instance red;"}},
		{name: "held in both", entry: probeEntry{probeOpen, "true", "ip 10.0.0.1; port 22; network-instance red;"}},
		{name: "held in both, default", entry: probeEntry{probeOpen, "true", "ip 10.0.0.1; port 22;"}},
		{name: "held nowhere", entry: probeEntry{probeOpen, "true", "ip 192.0.2.99; port 22; network-instance red;"}},
		{name: "held nowhere, default", entry: probeEntry{probeOpen, "true", "ip 192.0.2.99; port 22;"}},
		{name: "wildcard", entry: probeEntry{probeOpen, "true", "ip 0.0.0.0; port 22; network-instance red;"}},
		{name: "held in the default instance", entry: probeEntry{probeOpen, "true", "ip 198.51.100.1; port 22;"}},
		{
			name:    "named entry, address of the default instance",
			entry:   probeEntry{probeOpen, "true", "ip 198.51.100.1; port 22; network-instance red;"},
			problem: open + " ip: address 198.51.100.1 " + inDefault,
			why:     answersOnly("red"), fix: "delete " + open + " network-instance",
		},
		{
			name:    "named entry, address of another named instance",
			entry:   probeEntry{probeOpen, "true", "ip 203.0.113.1; port 22; network-instance red;"},
			problem: open + " ip: address 203.0.113.1 " + inBlue,
			why:     answersOnly("red"), fix: "set " + open + " network-instance blue",
		},
		{
			name:    "named entry, disabled service",
			entry:   probeEntry{probeOpen, "false", "ip 203.0.113.1; port 22; network-instance red;"},
			problem: open + " ip: address 203.0.113.1 " + inBlue,
			why:     answersOnly("red"), fix: "set " + open + " network-instance blue",
		},
		{
			name:    "entry of the default instance, address of a named one",
			entry:   probeEntry{probeOpen, "true", "ip 192.0.2.1; port 22;"},
			problem: open + " ip: address 192.0.2.1 " + inRed,
			why:     answersOnly("default"), fix: "set " + open + " network-instance red",
		},
		{
			name:    "service of the default instance only",
			entry:   probeEntry{probeClosed, "true", "ip 192.0.2.1; port 22; network-instance default;"},
			problem: closed + " ip: address 192.0.2.1 " + inRed,
			why:     "a listen address works in the default network instance only",
			fix:     "delete network instance red interface d0",
		},
		{
			name:    "port 0",
			entry:   probeEntry{probeClosed, "true", "ip 192.0.2.1; port 0;"},
			problem: closed + " ip: address 192.0.2.1 " + inRed,
			why:     "a listen address works in the default network instance only",
			fix:     "delete network instance red interface d0",
		},
		{name: "disabled service", entry: probeEntry{probeClosed, "false", "ip 192.0.2.1; port 22;"}},
		// Another check has the refusal of these two.
		{name: "service of the default instance only, named", entry: probeEntry{probeClosed, "true", "ip 198.51.100.1; port 22; network-instance red;"}},
		{name: "unknown instance", entry: probeEntry{probeOpen, "true", "ip 198.51.100.1; port 22; network-instance green;"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useProbeListeners(t)
			wantProbeRefusal(t, judgeProbeEntry(t, "kernel", tc.entry), tc.entry.service, tc.problem, tc.why, tc.fix)
		})
	}

	const text = `interface {
    backend kernel;
    dummy d0 { unit 0 { ipv4 { address [ 192.0.2.1/24 ]; } } }
    dummy d1 { unit 0 { ipv4 { address [ 198.51.100.1/24 ]; } } }
}
network { instance red { table 1001; interface [ d0 ]; } }
probe-open { enabled true;
    server good { ip 192.0.2.1; port 22; network-instance red; }
    server main { ip 198.51.100.1; port 22; network-instance red; }
}`
	t.Run("start", func(t *testing.T) {
		useProbeListeners(t)
		result, err := config.LoadConfigForStart(text, "test.conf", nil)
		require.NoError(t, err)
		require.Len(t, result.ExcludedBlocks, 1)
		assert.Equal(t, "probe-open/server[main]", result.ExcludedBlocks[0].Path)
		require.ErrorContains(t, result.ExcludedBlocks[0].Cause, "address 198.51.100.1 "+inDefault)
		held := result.Tree.GetContainer(probeOpen)
		require.NotNil(t, held)
		assert.Equal(t, []string{"good"}, held.ListKeys("server"))
	})
	for _, door := range []string{"LoadConfig", "ReadConfig"} {
		t.Run(door, func(t *testing.T) {
			useProbeListeners(t)
			_, err := configDoors[door](text, "test.conf", nil)
			require.ErrorIs(t, err, config.ErrCustomValidation)
			require.ErrorContains(t, err, open+" ip: address 198.51.100.1 "+inDefault)
		})
	}
}

// VALIDATES: spec-vrf-management-listeners, a loopback address in a named
// instance: refused, also as the default address of the list, with port 0 and on a
// disabled service. The default instance has the loopback addresses, and a
// wildcard is accepted in a named instance.
// PREVENTS: a listener that Linux refuses at bind with "cannot assign requested
// address", and that never opens.
//
// MUTATION: in listenerJudge.refuse remove the test of IsLoopback, and every
// refused case is accepted, because no interface of the config has the address.
// Move it above the test of the instance, and "default instance" is refused.
func TestLoopbackRefusedInInstance(t *testing.T) {
	const (
		path   = "probe-open server main"
		absent = " is a loopback address, and network instance red has none"
		why    = `the loopback addresses are in the default network instance only, so Linux refuses this listener with "cannot assign requested address"`
		fix4   = "set " + path + " ip 0.0.0.0, or delete " + path + " network-instance"
		fix6   = "set " + path + " ip ::, or delete " + path + " network-instance"
	)
	for _, tc := range []struct {
		name  string
		entry probeEntry
		// address is empty when the entry is accepted.
		address, fix string
	}{
		{"IPv4", probeEntry{probeOpen, "true", "ip 127.0.0.1; port 22; network-instance red;"}, "127.0.0.1", fix4},
		{"another IPv4", probeEntry{probeOpen, "true", "ip 127.0.0.53; port 22; network-instance red;"}, "127.0.0.53", fix4},
		{"IPv6", probeEntry{probeOpen, "true", "ip ::1; port 22; network-instance red;"}, "::1", fix6},
		{"default address", probeEntry{probeOpen, "true", "port 22; network-instance red;"}, "127.0.0.1", fix4},
		{"port 0", probeEntry{probeOpen, "true", "ip 127.0.0.1; port 0; network-instance red;"}, "127.0.0.1", fix4},
		{"disabled service", probeEntry{probeOpen, "false", "ip 127.0.0.1; port 22; network-instance red;"}, "127.0.0.1", fix4},
		{"wildcard", probeEntry{probeOpen, "true", "ip ::; port 22; network-instance red;"}, "", ""},
		{"default instance", probeEntry{probeOpen, "true", "ip 127.0.0.1; port 22;"}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useProbeListeners(t)
			problem := ""
			if tc.address != "" {
				problem = path + " ip: " + tc.address + absent
			}
			wantProbeRefusal(t, judgeProbeEntry(t, "kernel", tc.entry), probeOpen, problem, why, tc.fix)
		})
	}

	// AC-13 effective loopback: a service whose configuration clamps every
	// listener to 127.0.0.1 (such as MCP without bind-remote true or web with
	// insecure true) is refused in a named instance even when the entry writes
	// 0.0.0.0, and accepted when the clamp is off or in the default instance.
	t.Run("effective loopback clamp", func(t *testing.T) {
		useProbeListeners(t)
		clamped := true
		config.RegisterListenerLoopbackClamp(probeOpen, func(*config.Tree) (bool, string, string) {
			if !clamped {
				return false, "", ""
			}
			return true, probeOpen + " serves 127.0.0.1 only without bind-remote true", "set " + probeOpen + " bind-remote true"
		})
		t.Cleanup(func() { config.RegisterListenerLoopbackClamp(probeOpen, nil) })

		// Wildcard in named instance is refused while clamped.
		wantProbeRefusal(t,
			judgeProbeEntry(t, "kernel", probeEntry{probeOpen, "true", "ip 0.0.0.0; port 8080; network-instance red;"}),
			probeOpen,
			path+": "+probeOpen+" serves 127.0.0.1 only without bind-remote true, and network instance red has no loopback address",
			why,
			"set "+probeOpen+" bind-remote true, or delete "+path+" network-instance",
		)

		// Default instance stays accepted while clamped.
		wantProbeRefusal(t,
			judgeProbeEntry(t, "kernel", probeEntry{probeOpen, "true", "ip 0.0.0.0; port 8080;"}),
			probeOpen, "", "", "",
		)

		// Start-time single-entry exclusion of an only clamped entry drops the
		// whole service so it does not fall back to the empty-list default.
		const startText = "interface { backend kernel;" + probeInstances +
			probeOpen + " { enabled true; server main { ip 0.0.0.0; port 8080; network-instance red; } }"
		startRes, err := config.LoadConfigForStart(startText, "test.conf", nil)
		require.NoError(t, err)
		require.NotEmpty(t, startRes.ExcludedBlocks)
		assert.Nil(t, startRes.Tree.GetContainer(probeOpen), "only clamped entry dropped must keep service down")

		// Lifting the clamp accepts the wildcard entry in red.
		clamped = false
		wantProbeRefusal(t,
			judgeProbeEntry(t, "kernel", probeEntry{probeOpen, "true", "ip 0.0.0.0; port 8080; network-instance red;"}),
			probeOpen, "", "", "",
		)
	})
}

// VALIDATES: spec-vrf-management-listeners, `interface backend vpp`: a listener in
// a named instance is refused, and the fix names the leaf. A listener of the
// default instance is not, and neither is one on the kernel data plane.
// PREVENTS: a listener that waits for a VRF device that VPP never makes.
//
// MUTATION: in listenerJudge.refuse remove the test of vpp, and "named instance"
// is accepted. Move it above the test of the instance, and "default instance" is
// refused. Put it after the test of the loopback, and "loopback" gets the other
// refusal.
func TestListenerVPPRefusesInstance(t *testing.T) {
	const path = "probe-open server main"
	for _, tc := range []struct {
		name, backend, leaves string
		refused               bool
	}{
		{"named instance", "vpp", "ip 0.0.0.0; port 22; network-instance red;", true},
		{"loopback", "vpp", "ip 127.0.0.1; port 22; network-instance red;", true},
		{"default instance", "vpp", "ip 0.0.0.0; port 22; network-instance default;", false},
		{"no leaf", "vpp", "ip 0.0.0.0; port 22;", false},
		{"kernel", "kernel", "ip 0.0.0.0; port 22; network-instance red;", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useProbeListeners(t)
			problem := ""
			if tc.refused {
				problem = path + ": a listener cannot be in network instance red with interface backend vpp"
			}
			failures := judgeProbeEntry(t, tc.backend, probeEntry{probeOpen, "true", tc.leaves})
			wantProbeRefusal(t, failures, probeOpen, problem,
				"on VPP a named-instance host listener needs fib kernel so Linux VRF routes and rules mirror the instance",
				"delete "+path+" network-instance, or set fib kernel")
		})
	}
}
