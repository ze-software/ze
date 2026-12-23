// Design: docs/features/interfaces.md -- Interface-kind registry: cross-connect
// Related: register_kind_cross_connect.go -- parseCrossConnect

package iface

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: spec-vrf-3-linux-instances AC-15: the pair has one `mtu`, a unit of a port
// can have a `vlan-id` and `disable`, and no port or pair has a setting that Ze ignores.
// PREVENTS: a `disable`, `mac` or `mtu` that the config accepts on a port and that does
// nothing.
//
// MUTATION: add `uses interface-l2` to the list port in ze-iface-conf.yang, and the
// refused cases of the port load. Remove `leaf mtu` from the entry, and the accepted
// config is refused.
func TestCrossConnectLeaves(t *testing.T) {
	registerKernelBackend(t)
	load := func(entry, port string) error {
		_, err := config.LoadConfig("interface { backend kernel; cross-connect rb { "+entry+" port rb-red { "+port+" } port rb-blue { } } }", "test.conf", nil)
		return err
	}
	require.NoError(t, load("mtu 9000;", "unit 0 { disable; } unit 100 { vlan-id 100; ipv4 { address [ 192.0.2.1/30 ]; } }"))
	for name, tc := range map[string]struct{ entry, port, leaf string }{
		"disable on the pair": {entry: "disable;", leaf: "disable"},
		"mac on the pair":     {entry: "mac { address 02:00:00:00:00:01; }", leaf: "mac"},
		"disable on a port":   {port: "disable;", leaf: "disable"},
		"mac on a port":       {port: "mac { address 02:00:00:00:00:01; }", leaf: "mac"},
		"mtu on a port":       {port: "mtu 9000;", leaf: "mtu"},
	} {
		t.Run(name, func(t *testing.T) {
			err := load(tc.entry, tc.port)
			require.ErrorContains(t, err, "unknown field")
			assert.ErrorContains(t, err, tc.leaf)
		})
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-15: a disabled unit of a port gets no address
// and no VLAN. The port stays, because the other end needs it.
// PREVENTS: the address of a disabled unit on a port.
//
// MUTATION: drop the test of Disable from addIfaceAddrs in desiredState, and rb-red has
// 192.0.2.1/30 and rb-red.100 is managed.
func TestDisabledUnitOfACrossConnectPort(t *testing.T) {
	cfg, err := parseIfaceConfig(crossConnectSection(`{"port":{
		"rb-red":{"unit":{"0":{"disable":"","ipv4":{"address":"192.0.2.1/30"}},"100":{"disable":"","vlan-id":"100","ipv4":{"address":"198.51.100.1/30"}}}},
		"rb-blue":{}}}`))
	require.NoError(t, err)
	addrs, managed, _ := cfg.desiredState(nil)
	assert.Equal(t, map[string]bool{"rb-red": true, "rb-blue": true}, managed)
	assert.Empty(t, addrs["rb-red"])
	assert.Empty(t, addrs["rb-red.100"])
}

// VALIDATES: spec-vrf-3-linux-instances AC-15: both ports and the VLAN over one of them
// get the MTU of the pair.
// PREVENTS: a pair with two MTU values, which loses the packets that one port cannot carry.
//
// MUTATION: drop port.MTU from parseCrossConnect, and no port has 9000.
func TestCrossConnectMTUReachesBothPorts(t *testing.T) {
	text := strings.Replace(ruleCross, `"x":{`, `"x":{"mtu":"9000",`, 1)
	r := startRule(t, &instanceChange{active: text, candidate: text, from: networkNone, to: networkNone})
	for _, device := range []string{"pa", "pb", "pa.100"} {
		require.Contains(t, r.k.ifaces, device)
		assert.Equal(t, 9000, r.k.ifaces[device].mtu, device)
	}
}

// VALIDATES: an mtu that is no number is refused with the command that repairs it.
// PREVENTS: a wrong value that becomes 0, which means that no MTU is set.
//
// MUTATION: ignore the error of strconv.Atoi in parseCrossConnect.
func TestCrossConnectMTUThatIsNoNumber(t *testing.T) {
	_, err := parseIfaceConfig(crossConnectSection(`{"mtu":"big","port":{"rb-red":{},"rb-blue":{}}}`))
	assertBondOperErr(t, err, `interface cross-connect rb: mtu "big" is not a number`, "set interface cross-connect rb mtu 1500")
}

// VALIDATES: a port is refused as the member of a bond, as a veth end is.
// PREVENTS: a commit that fails when the kernel refuses the member.
//
// MUTATION: drop HasName from the kind, and the config is accepted.
func TestCrossConnectPortIsNoBondMember(t *testing.T) {
	err := verifyIfaceConfig(gateSection(`{"interface":{"backend":"kernel","cross-connect":{"rb":{"port":{"rb-red":{},"rb-blue":{}}}},"bond":{"bond0":{"member":["rb-red"]}}}}`))
	assertBondOperErr(t, err, "interface bond bond0 member rb-red", "cross-connect", "delete interface bond bond0 member rb-red")
}
