package iface

import (
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/network"
)

// useOwedAddresses gives the test empty records of what is owed, and empties
// them again at its end.
func useOwedAddresses(t *testing.T) {
	t.Helper()
	clearOwedApply(t)
	addressesOwed.startEnded()
	t.Cleanup(func() {
		addressesOwed.mu.Lock()
		addressesOwed.commit, addressesOwed.deferred, addressesOwed.withheld = nil, nil, nil
		addressesOwed.started = false
		addressesOwed.mu.Unlock()
	})
}

func isOwed(addr string) bool { return network.AddressOwed(netip.MustParseAddr(addr)) }

// backendProbe runs seen inside CreateDummy, so a test reads the state in the
// middle of an apply.
type backendProbe struct {
	*fakeBackend
	seen func()
}

func (b *backendProbe) CreateDummy(name string) error {
	b.seen()
	return b.fakeBackend.CreateDummy(name)
}

// TestOwedAddressesFollowTheApply follows one address of a VPP config through
// the applies that bring it. It asks through network.AddressOwed, as BGP does,
// so it also checks that this component registered the answer.
//
// VALIDATES: spec-bgp-netns AC-12 -- an address is owed while its apply runs,
// is deferred or failed after VPP connected, and again after a VPP restart. It
// is settled when the apply ended well.
// PREVENTS: BGP that refuses to start because VPP is still starting, and BGP
// that waits for an address whose apply is over.
//
// MUTATION: drop followOwedApply from payOwedApply and the paid apply still
// owes. Drop it from oweFullApply and the restart owes nothing. Drop applying
// from applyConfig and the first check fails.
func TestOwedAddressesFollowTheApply(t *testing.T) {
	const address = "10.0.0.1"
	useBootID(t)
	useOwedAddresses(t)
	fb := setupFakeBackendForTest(t)
	cfg := testConfigWithAddresses()
	var active atomic.Pointer[ifaceConfig]
	active.Store(cfg)
	require.False(t, isOwed(address), "no configuration is accepted yet")

	fb.createDummyErr = map[string]error{"dum0": errFakeNotReady}
	require.Empty(t, applyConfig(cfg, nil, fb))
	require.True(t, isOwed(address), "VPP is not connected, so the apply is deferred")
	assert.False(t, isOwed("10.0.0.9"), "no interface has this address")

	reconcileOnVPPConnected(&active)
	require.True(t, isOwed(address), "VPP refused the apply again")

	fb.createDummyErr = map[string]error{"dum0": errors.New("out of memory")}
	reconcileOnVPPConnected(&active)
	require.True(t, isOwed(address), "the apply failed, and the next connection tries it again")

	fb.createDummyErr = nil
	reconcileOnVPPConnected(&active)
	require.False(t, applyIsOwed())
	require.False(t, isOwed(address), "the apply ended well")

	oweFullApply(cfg)
	require.True(t, isOwed(address), "VPP restarted and lost every interface")
}

// TestAddressIsOwedWhileItsApplyRuns checks the time between the start of an
// apply and its end, on a backend that is connected.
//
// VALIDATES: spec-bgp-netns AC-12 -- the address is owed before the backend
// has it, and settled at the end, whether the apply went well or not.
//
// MUTATION: drop begin from applying and the probe sees nothing owed.
func TestAddressIsOwedWhileItsApplyRuns(t *testing.T) {
	useBootID(t)
	for name, failure := range map[string]error{"ends well": nil, "is refused": errors.New("out of memory")} {
		t.Run(name, func(t *testing.T) {
			useOwedAddresses(t)
			fb := setupFakeBackendForTest(t)
			fb.createDummyErr = map[string]error{"dum0": failure}
			var during bool
			probe := &backendProbe{fakeBackend: fb, seen: func() { during = isOwed("10.0.0.1") }}

			errs := applyConfig(testConfigWithAddresses(), nil, probe)

			require.Equal(t, failure != nil, len(errs) > 0)
			assert.True(t, during, "the apply was running")
			assert.False(t, isOwed("10.0.0.1"), "the apply is over, and nothing is left to retry")
		})
	}
}

// TestAddressIsOwedFromTheStartOfItsCommit checks the operations of a commit
// that run before its interfaces are configured.
//
// VALIDATES: spec-bgp-netns AC-12 -- a commit owes its addresses from its first
// operation until it is over, and the end of an older commit takes nothing from
// a newer one.
// PREVENTS: a reload refused because BGP adds its peer before the operation
// that makes the interface.
//
// MUTATION: drop begin from commitHolds.open and the first check fails. Drop
// the test of superseded from commitHolds.end and the second one fails.
func TestAddressIsOwedFromTheStartOfItsCommit(t *testing.T) {
	useBootID(t)
	useOwedAddresses(t)
	fb := setupFakeBackendForTest(t)
	next, running := testConfigWithAddresses(), &ifaceConfig{Backend: vppBackendName}
	origin := tx.ReloadOrigin{Cause: tx.ReloadApplies}
	holds := commitHolds{}

	require.NotNil(t, holds.open("older", origin, next, running))
	require.True(t, isOwed("10.0.0.1"))
	require.NotNil(t, holds.open("newer", origin, next, running))
	holds.end("older", true, fb)
	require.True(t, isOwed("10.0.0.1"), "the newer commit still runs")
	holds.end("newer", false, fb)
	require.False(t, isOwed("10.0.0.1"), "the commit was refused")
}

// TestOwedAddressesOfAConfig checks which addresses of a config an apply owes.
//
// VALIDATES: spec-bgp-netns AC-12 -- an address of an enabled unit in the
// default instance is owed with the VPP backend. The kernel backend owes
// nothing, and a zone has to name the interface.
// PREVENTS: BGP that waits for an address it can never bind.
//
// MUTATION: drop the test of Backend from owedBy, and "kernel backend" fails.
// Drop inDefault, and "in an instance" fails.
func TestOwedAddressesOfAConfig(t *testing.T) {
	const linkLocal = "fe80::1"
	config := func(change func(*ifaceConfig)) *ifaceConfig {
		cfg := testConfigWithAddresses()
		cfg.Dummy[0].Units[0].Addresses = []string{linkLocal + "/64"}
		change(cfg)
		return cfg
	}
	unchanged := func(*ifaceConfig) {}
	tests := map[string]struct {
		cfg  *ifaceConfig
		addr string
		want bool
	}{
		"no config":           {addr: linkLocal},
		"vpp backend":         {cfg: config(unchanged), addr: linkLocal, want: true},
		"zone of the owner":   {cfg: config(unchanged), addr: linkLocal + "%dum0", want: true},
		"zone of another one": {cfg: config(unchanged), addr: linkLocal + "%eth0"},
		"kernel backend":      {cfg: config(func(cfg *ifaceConfig) { cfg.Backend = "netlink" }), addr: linkLocal},
		"disabled unit":       {cfg: config(func(cfg *ifaceConfig) { cfg.Dummy[0].Units[0].Disable = true }), addr: linkLocal},
		"in an instance": {cfg: config(func(cfg *ifaceConfig) {
			cfg.Instances = instancesConfig(t, instance("red", 1001, "dum0")).Instances
		}), addr: linkLocal},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var owed owedAddresses
			owed.begin(test.cfg)
			assert.Equal(t, test.want, owed.owes(netip.MustParseAddr(test.addr)))
		})
	}
}

// TestWithdrawnInterfaceOwesNothing checks an interface whose addresses will
// not reach Ze's Linux, beside one whose addresses will.
//
// VALIDATES: spec-bgp-netns AC-12 -- the address of an interface with no Linux
// side is no longer owed, and that of another interface still is.
//
// MUTATION: delete from one map only in withdraw, and a check fails.
func TestWithdrawnInterfaceOwesNothing(t *testing.T) {
	useOwedAddresses(t)
	cfg := testConfigWithAddresses()
	cfg.Dummy = append(cfg.Dummy, ifaceEntry{Name: "dum1", Units: []unitEntry{{Label: "default", Addresses: []string{"10.0.1.1/24"}}}})
	addressesOwed.begin(cfg)
	oweFullApply(cfg)

	addressesOwed.withdraw("dum0")

	assert.False(t, isOwed("10.0.0.1"))
	assert.True(t, isOwed("10.0.1.1"))
}

// TestStartWithholdsWhatACommitWithdraws checks the same interface with no Linux
// side while Ze starts and once it runs.
//
// VALIDATES: spec-bgp-netns AC-25 -- the start of Ze, whose interfaces are
// applied before BGP opens its listeners, still owes the address, so BGP runs with
// its other peers. When every plugin is ready the address is owed no longer, so a
// commit that adds a neighbor on it is refused.
// PREVENTS: a router whose BGP does not start because one port has no Linux side.
//
// MUTATION: drop the test of started from withdraw and the first check fails. Drop
// withheld from startEnded and the second one fails.
func TestStartWithholdsWhatACommitWithdraws(t *testing.T) {
	useOwedAddresses(t)
	addressesOwed.mu.Lock()
	addressesOwed.started = false
	addressesOwed.mu.Unlock()
	cfg := testConfigWithAddresses()

	applied := addressesOwed.applying(cfg)
	addressesOwed.withdraw("dum0")
	applied()
	assert.True(t, isOwed("10.0.0.1"), "BGP has not opened its listeners")

	addressesOwed.startEnded()
	assert.False(t, isOwed("10.0.0.1"), "Ze runs, and nothing will bring the address")

	applied = addressesOwed.applying(cfg)
	addressesOwed.withdraw("dum0")
	applied()
	assert.False(t, isOwed("10.0.0.1"), "a commit brings no address to an interface with no Linux side")
}

// TestOwedAddressesInInstance checks that per-instance owed address tracking
// isolates default and named network instances via network.AddressOwedInInstance.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-40 -- an address owed on a member
// of red answers true only for red, never for default or blue, and withdrawing
// that interface clears only red.
// PREVENTS: cross-VRF owed-address bleed between overlapping customer IPs.
func TestOwedAddressesInInstance(t *testing.T) {
	useOwedAddresses(t)
	cfg := &ifaceConfig{
		Backend: vppBackendName,
		Dummy: []ifaceEntry{
			{Name: "dum0", Units: []unitEntry{{Label: "default", Addresses: []string{"192.0.2.1/24"}}}},
			{Name: "dum1", Units: []unitEntry{{Label: "default", Addresses: []string{"192.0.2.1/24", "198.51.100.1/24"}}}},
			{Name: "dum2", Units: []unitEntry{{Label: "default", Addresses: []string{"203.0.113.1/24"}}}},
		},
		Instances: instancesConfig(t, instance("red", 1001, "dum1"), instance("blue", 1002, "dum2")).Instances,
	}

	shared := netip.MustParseAddr("192.0.2.1")
	redOnly := netip.MustParseAddr("198.51.100.1")
	blueOnly := netip.MustParseAddr("203.0.113.1")

	addressesOwed.begin(cfg)
	assert.True(t, network.AddressOwed(shared))
	assert.True(t, network.AddressOwedInInstance("", shared))
	assert.True(t, network.AddressOwedInInstance("default", shared))
	assert.True(t, network.AddressOwedInInstance("red", shared))
	assert.False(t, network.AddressOwedInInstance("blue", shared))

	assert.False(t, network.AddressOwed(redOnly))
	assert.True(t, network.AddressOwedInInstance("red", redOnly))
	assert.False(t, network.AddressOwedInInstance("blue", redOnly))

	assert.False(t, network.AddressOwed(blueOnly))
	assert.False(t, network.AddressOwedInInstance("red", blueOnly))
	assert.True(t, network.AddressOwedInInstance("blue", blueOnly))
	assert.False(t, network.AddressOwedInInstance("unknown", shared))

	addressesOwed.withdraw("dum1")
	assert.True(t, network.AddressOwed(shared), "withdrawing dum1 in red must keep dum0 in default owed")
	assert.False(t, network.AddressOwedInInstance("red", shared))
	assert.False(t, network.AddressOwedInInstance("red", redOnly))
	assert.True(t, network.AddressOwedInInstance("blue", blueOnly))

	addressesOwed.end()
	assert.False(t, network.AddressOwed(shared))
	assert.False(t, network.AddressOwedInInstance("blue", blueOnly))
}
