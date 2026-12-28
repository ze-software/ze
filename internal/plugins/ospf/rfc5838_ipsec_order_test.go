// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- the order that keeps clear packets out
// Related: ipsec_install.go -- secure, and engine.reconcile (instance.go), which reopens a changed interface
// Related: ipsec_failure.go -- what the operator is told
// Related: ipsec_shared.go -- the kernel entries two instances share
package ospf

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/opererr"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
)

// The steps ipsecTrace records.
const (
	stepOpen      = "open"      // the socket is created
	stepRequire   = "require"   // the socket requires IPsec
	stepSA        = "sa"        // a kernel SA is added
	stepPolicy    = "policy"    // a kernel policy is added
	stepJoin      = "join"      // the socket joins ff02::5
	stepClose     = "close"     // the socket is closed
	stepPolicyDel = "policy-"   // a kernel policy is deleted
	stepSADel     = "sa-"       // a kernel SA is deleted
	stepDataplane = "dataplane" // the kernel's IPsec is reached
)

// ipsecTrace is the socket and the kernel IPsec of one engine. It records every step in
// one list, and refuses the step fail names. Safe for concurrent use.
type ipsecTrace struct {
	mu       sync.Mutex
	steps    []string
	fail     string
	sas      int
	policies int
}

func (r *ipsecTrace) step(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail == name {
		return syscall.EPERM
	}
	r.steps = append(r.steps, name)
	switch name {
	case stepSA:
		r.sas++
	case stepSADel:
		r.sas--
	case stepPolicy:
		r.policies++
	case stepPolicyDel:
		r.policies--
	}
	return nil
}

func (r *ipsecTrace) refuse(step string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail = step
}

// take returns the steps since the last take, with repeats of one step folded into it.
func (r *ipsecTrace) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	steps := slices.Compact(r.steps)
	r.steps = nil
	return steps
}

func (r *ipsecTrace) installed() (sas, policies int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sas, r.policies
}

func (r *ipsecTrace) InstallSA(dataplane.SAParams) error          { return r.step(stepSA) }
func (r *ipsecTrace) RemoveSA(uint32, net.IP, uint8) error        { return r.step(stepSADel) }
func (r *ipsecTrace) InstallPolicy(dataplane.SPParams) error      { return r.step(stepPolicy) }
func (r *ipsecTrace) RemovePolicyParams(dataplane.SPParams) error { return r.step(stepPolicyDel) }
func (r *ipsecTrace) ListSAs(uint32) ([]dataplane.SAInfo, error) {
	return nil, dataplane.ErrNotSupported
}
func (r *ipsecTrace) ListPolicies() ([]dataplane.PolicyInfo, error) {
	return nil, dataplane.ErrNotSupported
}
func (r *ipsecTrace) requireSocket(string, dataplane.SocketIPsec) error { return r.step(stepRequire) }

type ipsecTraceBackend struct {
	fakeV6Backend
	trace *ipsecTrace
}

type ipsecTraceHandle struct {
	ospfv3transport.InterfaceHandle
	trace *ipsecTrace
}

func (b *ipsecTraceBackend) OpenInterface(name string, drops ospfv3transport.DropRecorder) (ospfv3transport.InterfaceHandle, error) {
	handle, err := b.fakeV6Backend.OpenInterface(name, drops)
	if err != nil {
		return nil, err
	}
	return &ipsecTraceHandle{InterfaceHandle: handle, trace: b.trace}, b.trace.step(stepOpen)
}

func (h *ipsecTraceHandle) JoinAllSPFRouters() error {
	if err := h.trace.step(stepJoin); err != nil {
		return err
	}
	return h.InterfaceHandle.JoinAllSPFRouters()
}

func (h *ipsecTraceHandle) Close() error {
	if err := h.trace.step(stepClose); err != nil {
		return err
	}
	return h.InterfaceHandle.Close()
}

// newIPsecTraceEngine builds an IPv6-family engine over a trace, with cfg set and no
// interface open yet.
func newIPsecTraceEngine(t *testing.T, cfg ospfConfig) (*engine, *ospfv3transport.Transport, *ipsecTrace) {
	t.Helper()
	trace := &ipsecTrace{}
	transport := ospfv3transport.New(&ipsecTraceBackend{trace: trace})
	eng := newEngineWithCodecAF(transport, v6Codec{}, afIPv6Unicast)
	inst := newIPsecInstaller(nil, nil)
	inst.dpSource = func() (ipsecDataplane, error) {
		trace.mu.Lock()
		defer trace.mu.Unlock()
		if trace.fail == stepDataplane {
			return nil, syscall.EPERM
		}
		return trace, nil
	}
	inst.setTransportSource(transport.InterfaceSource)
	inst.setSocketProtector(trace.requireSocket)
	eng.installIPsecHooks(inst)
	eng.setConfig(cfg)
	t.Cleanup(eng.shutdown)
	return eng, transport, trace
}

// withIPsec returns cfg with block on its one interface.
func withIPsec(cfg ospfConfig, block *ipsecInterfaceConfig) ospfConfig {
	cfg.Interfaces = slices.Clone(cfg.Interfaces)
	cfg.Interfaces[0].IPsec = block
	return cfg
}

// TestIPsecChangeClosesTheSocketFirst reloads the engine with another ipsec block and reads
// the order in which the socket and the kernel's IPsec changed.
//
// VALIDATES: the old socket is closed before its protection is taken away, and the new one
// requires IPsec before it can receive a Hello.
// PREVENTS: a moment in a key change in which the router accepts clear OSPF (RFC 4552
// Section 3).
func TestIPsecChangeClosesTheSocketFirst(t *testing.T) {
	base := ipsecV6Config(t, "")
	block := *base.Interfaces[0].IPsec
	newSPI, newKey := block, block
	newSPI.SPI = 512
	newKey.AuthKey = hexKeyOf("7d", 32)

	taken := []string{stepClose, stepPolicyDel, stepSADel, stepPolicyDel}
	secured := []string{stepOpen, stepRequire, stepPolicy, stepSA, stepPolicy, stepJoin}
	for _, tc := range []struct {
		name     string
		from, to *ipsecInterfaceConfig
		want     []string
	}{
		{"new SPI", &block, &newSPI, slices.Concat(taken, secured)},
		{"new key", &block, &newKey, slices.Concat(taken, secured)},
		{"block added", nil, &block, slices.Concat([]string{stepClose}, secured)},
		{"block removed", &block, nil, slices.Concat(taken, []string{stepOpen, stepJoin})},
		{"no change", &block, &block, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eng, transport, trace := newIPsecTraceEngine(t, withIPsec(base, tc.from))
			if err := eng.openInterfaces(); err != nil {
				t.Fatalf("openInterfaces: %v", err)
			}
			if tc.from != nil {
				if got := trace.take(); !slices.Equal(got, secured) {
					t.Fatalf("first open took the steps %v, want %v", got, secured)
				}
			}
			trace.take()

			eng.reconcile(withIPsec(base, tc.to))
			if got := trace.take(); !slices.Equal(got, tc.want) {
				t.Fatalf("the reload took the steps %v, want %v", got, tc.want)
			}
			if !transport.InterfaceOpen("eth0") {
				t.Fatal("OSPFv3 did not open eth0 again")
			}
		})
	}
}

// ipsecReports keeps the raises and the clears OSPF sends to the daemon. Safe for
// concurrent use.
type ipsecReports struct {
	*recordedIssues
	mu      sync.Mutex
	cleared []string
}

func (r *ipsecReports) ClearIssue(_ context.Context, code, subject string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cleared = append(r.cleared, code+" "+subject)
	return nil
}

func (r *ipsecReports) clears() []string {
	r.queue.Flush()
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.cleared)
}

// TestIPsecFailedInstallKeepsTheInterfaceDown makes each step of the protection fail, at
// the first open and at a key change, and then lets it work.
//
// VALIDATES: the interface does not open and joins no group, nothing stays in the kernel,
// the operator gets one error with the interface, the cause and the fix, and the next
// rescan opens the interface and takes the warning back.
// PREVENTS: an interface with an ipsec block that runs OSPF without IPsec (RFC 4552
// Section 3), and an error every 30 seconds for one lasting fault.
func TestIPsecFailedInstallKeepsTheInterfaceDown(t *testing.T) {
	const subject = "eth0 address-family ipv6-unicast"
	for _, step := range []string{stepDataplane, stepRequire, stepSA, stepPolicy} {
		for _, when := range []string{"at the first open", "at a key change"} {
			t.Run(step+" "+when, func(t *testing.T) {
				reports := &ipsecReports{recordedIssues: &recordedIssues{}}
				reports.queue = useIssuePublisher(t, reports)
				cfg := ipsecV6Config(t, "")
				eng, transport, trace := newIPsecTraceEngine(t, cfg)
				sink := warnSinkFor(eng.ipsec)

				if when == "at a key change" {
					if err := eng.openInterfaces(); err != nil {
						t.Fatalf("openInterfaces: %v", err)
					}
					if !transport.InterfaceOpen("eth0") {
						t.Fatal("eth0 did not open before the key change")
					}
					block := *cfg.Interfaces[0].IPsec
					block.SPI = 512
					cfg = withIPsec(cfg, &block)
					trace.take()
				}
				trace.refuse(step)
				if when == "at a key change" {
					eng.reconcile(cfg)
				} else if err := eng.openInterfaces(); err != nil {
					t.Fatalf("openInterfaces: %v", err)
				}
				transport.RescanInterfaces() // fails the same way

				if transport.InterfaceOpen("eth0") {
					t.Fatal("OSPFv3 runs on eth0 although its IPsec is not installed")
				}
				if steps := trace.take(); slices.Contains(steps, stepJoin) {
					t.Fatalf("eth0 joined ff02::5 without IPsec: %v", steps)
				}
				if step != stepDataplane { // an unreachable kernel cannot be cleaned
					if sas, policies := trace.installed(); sas != 0 || policies != 0 {
						t.Fatalf("%d SAs and %d policies stay in the kernel, want none", sas, policies)
					}
				}
				raised := reports.withCode(codeOSPFv3IPsecInterfaceDown)
				if len(raised) != 1 {
					t.Fatalf("raised %d warnings for one lasting fault, want 1: %+v", len(raised), raised)
				}
				if raised[0].Subject != subject {
					t.Errorf("subject = %q, want %q", raised[0].Subject, subject)
				}
				for _, part := range []string{"eth0", syscall.EPERM.Error()} {
					if !strings.Contains(raised[0].Message, part) {
						t.Errorf("the warning lacks %q: %s", part, raised[0].Message)
					}
				}
				if raised[0].Fix != "ze doctor" {
					t.Errorf("fix = %q, want ze doctor", raised[0].Fix)
				}
				if got := strings.Count(sink.String(), "level=ERROR"); got != 1 {
					t.Errorf("%d ERROR lines for one lasting fault, want 1:\n%s", got, sink.String())
				}
				if strings.Contains(sink.String(), hexKey(32)) {
					t.Fatal("the error prints the interface's key")
				}

				trace.refuse("")
				transport.RescanInterfaces()
				if !transport.InterfaceOpen("eth0") {
					t.Fatal("eth0 stays down after the fault is gone")
				}
				if _, ok := eng.ipsec.status("eth0"); !ok {
					t.Fatal("eth0 opened without IPsec")
				}
				if got := reports.clears(); !slices.Equal(got, []string{codeOSPFv3IPsecInterfaceDown + " " + subject}) {
					t.Fatalf("cleared %q, want the one warning", got)
				}
			})
		}
	}
}

// TestIPsecInterfaceDownErrorNamesTheFix reads the error secure gives the transport.
func TestIPsecInterfaceDownErrorNamesTheFix(t *testing.T) {
	inst, _ := testInstaller(t, netip.MustParseAddr("fe80::1"))
	inst.setSocketProtector(func(string, dataplane.SocketIPsec) error { return syscall.EPERM })
	inst.setConfig([]interfaceConfig{espIface(256)})
	err := inst.secure(testIfIndex, "eth1")
	issue, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("secure answered %v, want an operator error", err)
	}
	if want := "OSPFv3 stays down on interface eth1, because its IPsec could not be set up"; issue.Problem() != want {
		t.Errorf("problem = %q, want %q", issue.Problem(), want)
	}
	if issue.Fix() != "ze doctor" {
		t.Errorf("fix = %q, want ze doctor", issue.Fix())
	}
	if !errors.Is(err, syscall.EPERM) {
		t.Errorf("the error lost the kernel's answer: %v", err)
	}
}

// kernelStates answers as the kernel does for SAs: a second one with the same identity is
// refused, and so is the delete of one it does not hold. It knows a policy by its selector
// (ipsec_leftover_test.go).
type kernelStates struct {
	fakeDP
	held     map[sharedStateKey]dataplane.SAParams
	policies []dataplane.PolicyInfo
}

func (k *kernelStates) InstallSA(p dataplane.SAParams) error {
	key := newSharedStateKey(p.SPI, p.Dst, p.Proto)
	if _, dup := k.held[key]; dup {
		return syscall.EEXIST
	}
	k.held[key] = p
	return nil
}

func (k *kernelStates) RemoveSA(spi uint32, dst net.IP, proto uint8) error {
	key := newSharedStateKey(spi, dst, proto)
	if _, ok := k.held[key]; !ok {
		return syscall.ESRCH
	}
	delete(k.held, key)
	return nil
}

func newKernelStates() (*kernelStates, *sharedIPsecDataplane) {
	kernel := &kernelStates{held: make(map[sharedStateKey]dataplane.SAParams)}
	return kernel, newSharedIPsecDataplane(func() (ipsecDataplane, error) { return kernel, nil })
}

// TestSharedIPsecKeepsWhatAnotherInstanceUses runs two instances on one interface.
//
// VALIDATES: both install the one SA and the one policy, and the kernel keeps them until
// the second instance is gone.
// PREVENTS: a second address family that never opens, because the kernel holds the SA
// already, and one family's stop that takes the other's protection away.
func TestSharedIPsecKeepsWhatAnotherInstanceUses(t *testing.T) {
	kernel, shared := newKernelStates()
	block := *espIface(256).IPsec
	sa := buildIPsecSA(testIfIndex, ospfv3transport.AllSPFRouters, ipsecSharedDir, block)
	policy := buildIPsecPolicies(testIfIndex, block)[1]
	for instance := range 2 {
		if err := shared.InstallSA(buildIPsecSA(testIfIndex, ospfv3transport.AllSPFRouters, ipsecSharedDir, block)); err != nil {
			t.Fatalf("instance %d installs the SA: %v", instance, err)
		}
		if err := shared.InstallPolicy(buildIPsecPolicies(testIfIndex, block)[1]); err != nil {
			t.Fatalf("instance %d installs the policy: %v", instance, err)
		}
	}
	for _, want := range []struct{ sas, policiesGone int }{{1, 0}, {0, 1}} {
		if err := shared.RemoveSA(sa.SPI, sa.Dst, sa.Proto); err != nil {
			t.Fatalf("remove the SA: %v", err)
		}
		if err := shared.RemovePolicyParams(policy); err != nil {
			t.Fatalf("remove the policy: %v", err)
		}
		if len(kernel.held) != want.sas || len(kernel.removedPols) != want.policiesGone {
			t.Fatalf("the kernel holds %d SAs and deleted %d policies, want %d and %d",
				len(kernel.held), len(kernel.removedPols), want.sas, want.policiesGone)
		}
	}
}

// TestSharedIPsecReplacesAnSA checks the three ways an SA meets one with its identity.
//
// VALIDATES: a new key replaces the old one, an SA that an earlier Ze left is replaced, and
// another interface's SA is not.
// PREVENTS: an interface that stays down after Ze was killed, until somebody deletes the
// old SA by hand.
func TestSharedIPsecReplacesAnSA(t *testing.T) {
	oldBlock := *espIface(256).IPsec
	newBlock := oldBlock
	newBlock.AuthKey = hexKeyOf("7d", 32)
	build := func(ifindex int, block ipsecInterfaceConfig) dataplane.SAParams {
		return buildIPsecSA(ifindex, ospfv3transport.AllSPFRouters, ipsecSharedDir, block)
	}
	key := newSharedStateKey(256, ospfv3transport.AllSPFRouters.AsSlice(), dataplane.ProtoESP)

	t.Run("new key", func(t *testing.T) {
		kernel, shared := newKernelStates()
		if err := shared.InstallSA(build(testIfIndex, oldBlock)); err != nil {
			t.Fatal(err)
		}
		if err := shared.InstallSA(build(testIfIndex, newBlock)); err != nil {
			t.Fatal(err)
		}
		if got := kernel.held[key].AuthKey; !slices.Equal(got, newBlock.authKeyBytes()) {
			t.Fatal("the kernel still holds the old key")
		}
	})
	t.Run("left by an earlier Ze", func(t *testing.T) {
		kernel, shared := newKernelStates()
		kernel.held[key] = build(testIfIndex, oldBlock)
		if err := shared.InstallSA(build(testIfIndex, newBlock)); err != nil {
			t.Fatal(err)
		}
		if got := kernel.held[key].AuthKey; !slices.Equal(got, newBlock.authKeyBytes()) {
			t.Fatal("the kernel still holds the SA of the earlier Ze")
		}
	})
}

// ipsecFamiliesConfig is an OSPFv3 config with an ESP block on eth0, and on eth1 under spi,
// in the default address family, and with the IPv4-unicast family on eth0 and eth2.
func ipsecFamiliesConfig(spi string) string {
	block := func(spi string) string {
		return `"ipsec":{"protocol":"esp","spi":` + spi + `,"algorithm":"sha256","key":"` + hexKey(32) + `"}`
	}
	area := `"areas":{"area":{"0":{"area-id":"0"}}}`
	return `{"ospf":{"router-id":"10.0.0.1","address-family":{` +
		`"ipv6":{` + area + `,"interfaces":{"interface":{"eth0":{"area":"0",` + block("256") + `},"eth1":{"area":"0",` + block(spi) + `}}}},` +
		`"ipv4-unicast":{"instance-id":64,` + area + `,"interfaces":{"interface":{"eth0":{"area":"0"},"eth2":{"area":"0"}}}}}}}`
}

// TestIPsecCoversEveryAddressFamilyOnTheInterface checks what the engine of a second
// address family is given for an interface whose ipsec block is in the default family.
//
// VALIDATES: RFC 5838 Section 4, the second family gets the same block on the shared
// interface, and none on an interface of its own.
// PREVENTS: a second OSPF socket on a protected interface that accepts clear packets.
func TestIPsecCoversEveryAddressFamilyOnTheInterface(t *testing.T) {
	cfg, err := parseOSPFConfig(ospfSec(ipsecFamiliesConfig("257")), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	if err := validateConfig(cfg); err != nil {
		t.Fatalf("validateConfig: %v", err)
	}
	families := cfg.v6Families()
	if len(families) != 2 {
		t.Fatalf("%d address families, want 2", len(families))
	}
	want := families[0].cfg.Interfaces[0].IPsec
	if want == nil {
		t.Fatal("the default family lost its ipsec block")
	}
	// RFC requirement: RFC5838-4-1 positive -- the IPv4-unicast family is given the SPI, the algorithm and the key that the IPv6-unicast family has on the interface they share
	for _, ic := range families[1].cfg.Interfaces {
		if ic.Name == "eth2" {
			if ic.IPsec != nil {
				t.Error("eth2 got an ipsec block that no family configures there")
			}
			continue
		}
		if !ipsecEqual(ic.IPsec, want) {
			t.Errorf("%s of the second family has the ipsec block %+v, want the default family's", ic.Name, ic.IPsec)
		}
	}
	for _, ic := range cfg.V6Extra[0].cfg.Interfaces {
		if ic.IPsec != nil {
			t.Errorf("the parsed config of %s changed", ic.Name)
		}
	}
}

// TestIPsecSecondSAForAnotherFamilyIsRefused gives another address family an ipsec block of
// its own on an interface that has one.
//
// VALIDATES: RFC 5838 Section 4, the config is refused, and the same config without the
// second block is accepted.
// PREVENTS: two OSPFv3 instances on one interface with two SAs, which the kernel cannot
// tell apart by the Instance ID.
func TestIPsecSecondSAForAnotherFamilyIsRefused(t *testing.T) {
	block := func(spi string) string {
		return `,"ipsec":{"protocol":"esp","spi":` + spi + `,"algorithm":"sha256","key":"` + hexKey(32) + `"}`
	}
	validate := func(t *testing.T, family, instance, own string) error {
		t.Helper()
		area := `"areas":{"area":{"0":{"area-id":"0"}}}`
		cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","address-family":{`+
			`"ipv6":{`+area+`,"interfaces":{"interface":{"eth0":{"area":"0"`+block("256")+`}}}},`+
			`"`+family+`":{"instance-id":`+instance+`,`+area+`,"interfaces":{"interface":{"eth0":{"area":"0"`+own+`}}}}}}}`), nil)
		if err != nil {
			t.Fatalf("parseOSPFConfig: %v", err)
		}
		return validateConfig(cfg)
	}
	// RFC requirement: RFC5838-4-1 negative -- an ipsec block with another SPI under the IPv6-multicast, IPv4-unicast or IPv4-multicast family is refused, on an interface that has a block under IPv6 unicast
	for _, tc := range []struct{ family, instance string }{
		{"ipv6-multicast", "32"}, {"ipv4-unicast", "64"}, {"ipv4-multicast", "96"},
	} {
		t.Run(tc.family, func(t *testing.T) {
			if err := validate(t, tc.family, tc.instance, ""); err != nil {
				t.Fatalf("the config without a second block is refused: %v", err)
			}
			issue, ok := errors.AsType[*opererr.Error](validate(t, tc.family, tc.instance, block("512")))
			if !ok {
				t.Fatal("the config with a second block is accepted, or refused without a fix")
			}
			if want := "OSPFv3 interface eth0 has an ipsec block under address-family " + tc.family; issue.Problem() != want {
				t.Errorf("problem = %q, want %q", issue.Problem(), want)
			}
			if want := "delete ospf address-family " + tc.family + " interfaces interface eth0 ipsec"; issue.Fix() != want {
				t.Errorf("fix = %q, want %q", issue.Fix(), want)
			}
		})
	}
}

// TestIPsecOneSPIOnTwoInterfacesIsRefused checks the config the kernel cannot hold.
func TestIPsecOneSPIOnTwoInterfacesIsRefused(t *testing.T) {
	cfg, err := parseOSPFConfig(ospfSec(ipsecFamiliesConfig("256")), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	// RFC 4552 Section 8 lets two interfaces share an SA, which takes two equal blocks.
	if err := validateConfig(cfg); err != nil {
		t.Fatalf("two interfaces with one ipsec block are refused: %v", err)
	}
	ipsecInterfaceOf(t, cfg.V6, "eth1").IPsec.AuthKey = hexKeyOf("7d", 32)
	issue, ok := errors.AsType[*opererr.Error](validateConfig(cfg))
	if !ok {
		t.Fatal("one SPI with two keys is accepted, so one interface would use the wrong key")
	}
	for _, name := range []string{"eth0", "eth1", "256"} {
		if !strings.Contains(issue.Problem(), name) {
			t.Errorf("the refusal does not name %s: %s", name, issue.Problem())
		}
	}
	if !strings.HasSuffix(issue.Fix(), " ipsec spi 257") {
		t.Errorf("fix = %q, want a set command with the free SPI 257", issue.Fix())
	}
}
