// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- an interface keeps the IPsec its configuration names
// Related: instance.go -- reopenOutdated and disableUnused
// Related: ipsec_shared.go -- the SAs two interfaces share, and their reqid
// Related: config_ipsec.go -- shareInterfaceIPsec and validateSharedIPsec
package ospf

import (
	"errors"
	"net/netip"
	"slices"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/opererr"
)

func ipsecInterfaceOf(t *testing.T, cfg *ospfConfig, name string) *interfaceConfig {
	t.Helper()
	for i := range cfg.Interfaces {
		if cfg.Interfaces[i].Name == name {
			return &cfg.Interfaces[i]
		}
	}
	t.Fatalf("no interface %s in the config", name)
	return nil
}

// TestIPsecReloadReopensWhatTheTransportOpened reloads while the engine does not know yet
// that the transport opened the interface, as when the reload meets the first open.
//
// VALIDATES: the interface is opened again under the new block, or under none.
// PREVENTS: an interface that keeps the protection of the old configuration, or no
// protection at all, until Ze restarts (RFC 4552 Section 3).
func TestIPsecReloadReopensWhatTheTransportOpened(t *testing.T) {
	base := ipsecV6Config(t, "")
	block := *base.Interfaces[0].IPsec
	other := block
	other.AuthKey = hexKeyOf("7d", 32)
	for _, tc := range []struct {
		name     string
		from, to *ipsecInterfaceConfig
	}{
		{"block added", nil, &block},
		{"key changed", &block, &other},
		{"block removed", &block, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eng, transport, trace := newIPsecTraceEngine(t, withIPsec(base, tc.from))
			transport.OnInterfaceUp(func(int, string) {}) // the engine hears of the open too late
			if err := eng.openInterfaces(); err != nil {
				t.Fatalf("openInterfaces: %v", err)
			}
			trace.take()

			eng.reconcile(withIPsec(base, tc.to))
			steps := trace.take()
			if !slices.Contains(steps, stepClose) {
				t.Fatalf("the reload left the old socket open: %v", steps)
			}
			if got := slices.Contains(steps, stepRequire); got != (tc.to != nil) {
				t.Fatalf("the new socket requires IPsec: %v, want %v (%v)", got, tc.to != nil, steps)
			}
			if !transport.InterfaceOpen("eth0") {
				t.Fatal("OSPFv3 did not open eth0 again")
			}
			if left := eng.ipsec.outdated(); len(left) != 0 {
				t.Fatalf("%v still have the IPsec of the old configuration", left)
			}
		})
	}
}

// TestIPsecFailedInterfaceThatLeavesOSPF takes an interface out of use that never opened.
//
// VALIDATES: the warning goes away, and no rescan opens the interface.
// PREVENTS: a socket without IPsec on an interface OSPFv3 does not use, and a warning that
// nothing takes back.
func TestIPsecFailedInterfaceThatLeavesOSPF(t *testing.T) {
	for name, change := range map[string]func(*ospfConfig){
		"removed":  func(cfg *ospfConfig) { cfg.Interfaces = nil },
		"disabled": func(cfg *ospfConfig) { cfg.Interfaces[0].Enabled = false },
		"passive":  func(cfg *ospfConfig) { cfg.Interfaces[0].Passive = true },
	} {
		t.Run(name, func(t *testing.T) {
			reports := &ipsecReports{recordedIssues: &recordedIssues{}}
			reports.queue = useIssuePublisher(t, reports)
			cfg := ipsecV6Config(t, "")
			eng, transport, trace := newIPsecTraceEngine(t, cfg)
			trace.refuse(stepSA)
			if err := eng.openInterfaces(); err != nil {
				t.Fatalf("openInterfaces: %v", err)
			}

			next := cfg
			next.Interfaces = slices.Clone(cfg.Interfaces)
			change(&next)
			eng.reconcile(next)
			trace.refuse("")
			trace.take()
			transport.RescanInterfaces()
			if steps := trace.take(); len(steps) != 0 {
				t.Fatalf("the rescan still opens the interface: %v", steps)
			}
			if got := reports.clears(); len(got) != 1 {
				t.Fatalf("the warning was taken back %d times, want once: %q", len(got), got)
			}
		})
	}
}

// TestIPsecHoldsWhereTheFirstFamilyIsNotActive turns the family that has the block off on
// eth0, where a second family runs.
//
// VALIDATES: the second family keeps the block, and the checks of the block cover it.
// PREVENTS: OSPFv3 without IPsec after one family is disabled, and a bad config that is
// accepted because the block's own family is passive.
func TestIPsecHoldsWhereTheFirstFamilyIsNotActive(t *testing.T) {
	for name, change := range map[string]func(*interfaceConfig){
		"disabled": func(ic *interfaceConfig) { ic.Enabled = false },
		"passive":  func(ic *interfaceConfig) { ic.Passive = true },
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := parseOSPFConfig(ospfSec(ipsecFamiliesConfig("257")), nil)
			if err != nil {
				t.Fatalf("parseOSPFConfig: %v", err)
			}
			first := ipsecInterfaceOf(t, cfg.V6, "eth0")
			change(first)
			if err := validateConfig(cfg); err != nil {
				t.Fatalf("validateConfig: %v", err)
			}
			second := cfg.v6Families()[1].cfg
			if got := ipsecInterfaceOf(t, &second, "eth0").IPsec; got == nil || !ipsecEqual(got, first.IPsec) {
				t.Fatalf("the second family runs on eth0 with the ipsec block %+v", got)
			}

			clash := ipsecInterfaceOf(t, cfg.V6, "eth1")
			clash.IPsec.SPI, clash.IPsec.AuthKey = 256, hexKeyOf("7d", 32)
			if err := validateConfig(cfg); err == nil {
				t.Error("eth1 may use the SPI of eth0 with another key")
			}
			clash.IPsec.SPI = 257
			ipsecInterfaceOf(t, &cfg.V6Extra[0].cfg, "eth0").Authentication.KeyChain = "trailer"
			if err := validateSharedIPsec(cfg.v6Families()); !errors.Is(err, ErrIPsecMutualExclusion) {
				t.Errorf("a key chain beside the block got %v, want ErrIPsecMutualExclusion", err)
			}
		})
	}
}

// ipsecLink is one interface of an ipsecLinks installer.
type ipsecLink struct {
	local netip.Addr
	index int
}

// ipsecLinks returns an installer over shared for the links, and the requirement each
// interface's socket got.
func ipsecLinks(shared *sharedIPsecDataplane, links map[string]ipsecLink) (*ipsecInstaller, map[string]dataplane.SocketIPsec) {
	asked := make(map[string]dataplane.SocketIPsec)
	inst := newIPsecInstaller(nil, nil)
	inst.dpSource = shared.open
	inst.reqIDs = shared
	inst.setTransportSource(func(name string) (netip.Addr, int, bool) {
		link, ok := links[name]
		return link.local, link.index, ok
	})
	inst.setSocketProtector(func(name string, want dataplane.SocketIPsec) error {
		asked[name] = want
		return nil
	})
	return inst, asked
}

func ipsecOn(name string, spi uint32, key string) interfaceConfig {
	return interfaceConfig{Name: name, IPsec: &ipsecInterfaceConfig{SPI: spi, Protocol: ipsecProtoESP, AuthAlgo: ipsecAuthSHA256, AuthKey: key}}
}

// TestIPsecInterfacesShareOneSA gives two interfaces one ipsec block, and a third one a
// block of its own.
//
// VALIDATES: RFC 4552 Section 8, both open and require the one SA; an address that is this
// router's own on one link and a neighbor's on the other has a state for both; the SA stays
// until its last user is gone.
// PREVENTS: a reqid that two SPIs have, with which a packet under the SA of one interface
// would meet the requirement of another.
func TestIPsecInterfacesShareOneSA(t *testing.T) {
	own := netip.MustParseAddr("fe80::1")
	kernel, shared := newKernelStates()
	links := map[string]ipsecLink{
		"eth0": {own, 3}, "eth1": {netip.MustParseAddr("fe80::2"), 4},
		"eth2": {netip.MustParseAddr("fe80::3"), 3}, // eth2 comes when eth0 is gone, and gets its index
	}
	inst, asked := ipsecLinks(shared, links)
	inst.setConfig([]interfaceConfig{ipsecOn("eth0", 256, hexKey(32)), ipsecOn("eth1", 256, hexKey(32)), ipsecOn("eth2", 512, hexKey(32))})
	secure := func(name string) {
		t.Helper()
		if err := inst.secure(links[name].index, name); err != nil {
			t.Fatalf("secure %s: %v", name, err)
		}
	}
	secure("eth0")
	secure("eth1")
	if asked["eth0"] != asked["eth1"] {
		t.Fatalf("the sockets require %+v and %+v, want the one SA", asked["eth0"], asked["eth1"])
	}
	for _, policy := range kernel.pols {
		if policy.Role == dataplane.PolicyRoleOSPFCatchAll {
			if policy.ReqID != 0 {
				t.Errorf("catch-all policy of interface index %d has reqid %#x, want 0", policy.IfIndex, policy.ReqID)
			}
			continue
		}
		if policy.ReqID != asked["eth0"].ReqID {
			t.Errorf("a policy of interface index %d has reqid %#x, want %#x", policy.IfIndex, policy.ReqID, asked["eth0"].ReqID)
		}
	}
	if len(kernel.held) != 4 { // two groups and two link-locals
		t.Fatalf("the kernel holds %d SAs, want 4", len(kernel.held))
	}

	inst.onNeighborSeen("eth1", ridOf("10.0.0.2"), own)
	key := newSharedStateKey(256, own.AsSlice(), dataplane.ProtoESP)
	if dir := kernel.held[key].Dir; dir != ipsecSharedDir {
		t.Errorf("the SA to %s has direction %v, and it receives on eth0 and sends on eth1", own, dir)
	}

	inst.onInterfaceDown(3, "eth0")
	if _, ok := kernel.held[key]; !ok {
		t.Error("eth0 took the SA to eth1's neighbor away")
	}
	secure("eth2")
	if asked["eth2"].ReqID == asked["eth1"].ReqID {
		t.Fatalf("SPI 512 and SPI 256 have the one reqid %#x", asked["eth2"].ReqID)
	}
	inst.onInterfaceDown(4, "eth1")
	inst.onInterfaceDown(3, "eth2")
	if len(kernel.held) != 0 {
		t.Fatalf("%d SAs stay after the last interface is gone", len(kernel.held))
	}
}

// TestIPsecInterfacesSwapSPIs swaps the SPIs of two interfaces while two address families
// run on both, one engine after the other as v6EngineSet.apply does.
//
// VALIDATES: every interface opens in the first pass, under the new SPI and key.
// PREVENTS: an interface that stays down until the next rescan.
func TestIPsecInterfacesSwapSPIs(t *testing.T) {
	kernel, shared := newKernelStates()
	links := map[string]ipsecLink{"eth0": {netip.MustParseAddr("fe80::1"), 3}, "eth1": {netip.MustParseAddr("fe80::2"), 4}}
	first, _ := ipsecLinks(shared, links)
	second, _ := ipsecLinks(shared, links)
	key0, key1 := hexKey(32), hexKeyOf("7d", 32)
	for _, blocks := range [][]interfaceConfig{
		{ipsecOn("eth0", 256, key0), ipsecOn("eth1", 512, key1)},
		{ipsecOn("eth0", 512, key0), ipsecOn("eth1", 256, key1)},
	} {
		for _, inst := range []*ipsecInstaller{first, second} {
			for name, link := range links {
				inst.onInterfaceDown(link.index, name)
			}
			inst.setConfig(blocks)
			for name, link := range links {
				if err := inst.secure(link.index, name); err != nil {
					t.Fatalf("secure %s: %v", name, err)
				}
			}
		}
	}
	for name, want := range map[string]struct {
		spi uint32
		key string
	}{"eth0": {512, key0}, "eth1": {256, key1}} {
		sa, ok := kernel.held[newSharedStateKey(want.spi, links[name].local.AsSlice(), dataplane.ProtoESP)]
		block := ipsecOn(name, want.spi, want.key).IPsec
		if !ok || !slices.Equal(sa.AuthKey, block.authKeyBytes()) {
			t.Errorf("%s has no SA with its new SPI %d and key", name, want.spi)
		}
	}
	if len(kernel.held) != 6 {
		t.Errorf("the kernel holds %d SAs, want 6", len(kernel.held))
	}
}

// TestIPsecRefusesAnXFRMInterface puts an ipsec block on an interface the kernel applies
// none on, and on one whose type Ze cannot read.
//
// VALIDATES: the interface stays down before anything is installed, with the command that
// removes the block.
// PREVENTS: OSPFv3 that reports IPsec on an XFRM interface and accepts clear packets there.
func TestIPsecRefusesAnXFRMInterface(t *testing.T) {
	for _, tc := range []struct {
		name  string
		is    bool
		err   error
		cause error
		fix   string
	}{
		{"an XFRM interface", true, nil, errIPsecXFRMDevice, "delete ospf address-family ipv6 interfaces interface eth1 ipsec"},
		{"an unknown type", false, syscall.EPERM, syscall.EPERM, "ze doctor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inst, fake := testInstaller(t, netip.MustParseAddr("fe80::1"))
			inst.xfrmDevice = func(string) (bool, error) { return tc.is, tc.err }
			inst.setConfig([]interfaceConfig{espIface(256)})
			err := inst.secure(testIfIndex, "eth1")
			issue, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("secure answered %v, want an operator error", err)
			}
			if !errors.Is(err, tc.cause) {
				t.Errorf("the cause is lost: %v", err)
			}
			if issue.Fix() != tc.fix {
				t.Errorf("fix = %q, want %q", issue.Fix(), tc.fix)
			}
			if len(fake.sas) != 0 {
				t.Errorf("%d SAs installed, want none", len(fake.sas))
			}
		})
	}
}
