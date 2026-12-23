//go:build linux

// Design: docs/architecture/iface/management.md -- The doctor compares the kernel with the applied config
// Related: doctor_instance.go -- the findings whose commands this file types
// Related: instance_kernel_linux_test.go -- the socket values and the rules on a kernel

package iface

import (
	"errors"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// commandMember is the one member of red in these tests.
const commandMember = "zedc0"

// commandConfig has red with table 1001 and commandMember.
func commandConfig(t *testing.T) *ifaceConfig {
	t.Helper()
	cfg := instancesConfig(t, instance("red", 1001, commandMember))
	cfg.Ethernet = nil
	cfg.Dummy = []ifaceEntry{{Name: commandMember}}
	return cfg
}

// typeFix does what fix tells the operator. The daemon does not run here, so its restart is
// the placement of a start.
func typeFix(t *testing.T, cfg *ifaceConfig, fix string) {
	t.Helper()
	line, restarts := strings.CutSuffix(fix, fixInstanceRestart)
	if line = strings.TrimSuffix(line, " && "); line != "" {
		vrftest.RunCommand(t, line)
	}
	if restarts {
		placeOnKernel(t, cfg, nil, nil)
	}
}

func fixesOf(findings []diagnostic.Diagnostic) []string {
	fixes := make([]string, 0, len(findings))
	for i := range findings {
		fixes = append(fixes, findings[i].Fix)
	}
	return fixes
}

func setLink(t *testing.T, change func(netlink.Link) error, name string) {
	t.Helper()
	link, err := netlink.LinkByName(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := change(link); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-25 -- each command that a finding on a network
// instance gives repairs, on a kernel, the state the finding is about: the check finds it,
// names the command, and finds nothing once the command ran. The kernel is changed here as
// another program would.
// PREVENTS: a command that iproute2 or the kernel refuses, one that repairs something else,
// and one that leaves the finding there.
//
// MUTATION: change any word of a command in doctor_instance.go, and its row is red. Leave
// "protocol kernel" out of the l3mdev one, and only the fix that is compared tells.
func TestIntegrationInstanceDoctorCommands(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	both := func(change func(t *testing.T, kernel InstanceBackend, v6 bool) error) func(*testing.T, InstanceBackend) {
		return func(t *testing.T, kernel InstanceBackend) {
			t.Helper()
			for _, v6 := range []bool{false, true} {
				if err := change(t, kernel, v6); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, tc := range []struct {
		name    string
		disturb func(t *testing.T, kernel InstanceBackend)
		fixes   []string
	}{
		{
			"the device is down",
			func(t *testing.T, _ InstanceBackend) { setLink(t, netlink.LinkSetDown, "red") },
			[]string{"ip link set dev red up"},
		},
		{
			"the mark is gone",
			func(t *testing.T, kernel InstanceBackend) {
				if err := kernel.MarkInstanceDevice("red", ""); err != nil {
					t.Fatal(err)
				}
			},
			[]string{"ip link set dev red alias " + instanceAlias},
		},
		{
			"the device is gone",
			func(t *testing.T, _ InstanceBackend) { setLink(t, netlink.LinkDel, "red") },
			[]string{fixInstanceRestart},
		},
		{
			"a dummy has the name",
			func(t *testing.T, _ InstanceBackend) {
				setLink(t, netlink.LinkDel, "red")
				vrftest.AddDummy(t, "red", nil)
			},
			[]string{"ip link delete red && " + fixInstanceRestart},
		},
		{
			"a VRF device of another program has the name",
			func(t *testing.T, _ InstanceBackend) {
				setLink(t, netlink.LinkDel, "red")
				vrftest.AddDevice(t, "red", 1005, "")
			},
			[]string{"ip link delete red && " + fixInstanceRestart, "ip link set dev " + commandMember + " master red"},
		},
		{
			"another VRF device has the table",
			func(t *testing.T, _ InstanceBackend) { vrftest.AddDevice(t, "zehand0", 1001, "") },
			[]string{"ip link delete zehand0"},
		},
		{
			"a device of an earlier run",
			func(t *testing.T, _ InstanceBackend) { vrftest.AddDevice(t, "zeold0", 1006, instanceAlias) },
			[]string{"ip link delete zeold0"},
		},
		{
			"a device of an earlier run with an interface",
			func(t *testing.T, _ InstanceBackend) {
				vrftest.AddDummy(t, "zedc1", vrftest.AddDevice(t, "zeold0", 1006, instanceAlias))
				setLink(t, netlink.LinkSetUp, "zedc1")
			},
			[]string{"ip link set dev zedc1 down && ip link delete zeold0"},
		},
		{
			"the member is out",
			func(t *testing.T, _ InstanceBackend) { setLink(t, netlink.LinkSetNoMaster, commandMember) },
			[]string{"ip link set dev " + commandMember + " master red"},
		},
		{
			"the member is out and down",
			func(t *testing.T, _ InstanceBackend) {
				setLink(t, netlink.LinkSetNoMaster, commandMember)
				setLink(t, netlink.LinkSetDown, commandMember)
			},
			[]string{"ip link set dev " + commandMember + " master red && ip link set dev " + commandMember + " up"},
		},
		{
			"an interface that no config puts there",
			func(t *testing.T, _ InstanceBackend) {
				red, err := netlink.LinkByName("red")
				if err != nil {
					t.Fatal(err)
				}
				vrftest.AddDummy(t, "zedc1", red)
			},
			[]string{"ip link set dev zedc1 nomaster"},
		},
		{
			"the unreachable default routes are gone",
			both(func(_ *testing.T, kernel InstanceBackend, v6 bool) error {
				return kernel.DeleteUnreachableDefault(1001, v6)
			}),
			[]string{
				"ip route replace unreachable default table 1001 metric 4278198272 protocol 253",
				"ip -6 route replace unreachable default table 1001 metric 4278198272 protocol 253",
			},
		},
		{
			"the l3mdev rules are gone",
			both(func(_ *testing.T, kernel InstanceBackend, v6 bool) error {
				return kernel.DeleteInstanceRule(L3mdevRule, v6)
			}),
			[]string{"ip rule add l3mdev pref 1000 protocol kernel", "ip -6 rule add l3mdev pref 1000 protocol kernel"},
		},
		{
			"the local rules are at 0",
			both(func(_ *testing.T, kernel InstanceBackend, v6 bool) error {
				if err := kernel.AddInstanceRule(LocalRule, v6); err != nil {
					return err
				}
				return kernel.DeleteInstanceRule(LocalRuleWithInstance, v6)
			}),
			[]string{
				"ip rule add pref 1001 table local protocol 253 && ip rule del pref 0 table 255 protocol 2",
				"ip -6 rule add pref 1001 table local protocol 253 && ip -6 rule del pref 0 table 255 protocol 2",
			},
		},
		{
			"the local rules are at both places",
			both(func(_ *testing.T, kernel InstanceBackend, v6 bool) error {
				return kernel.AddInstanceRule(LocalRule, v6)
			}),
			[]string{"ip rule del pref 0 table 255 protocol 2", "ip -6 rule del pref 0 table 255 protocol 2"},
		},
		{
			"a rule of another program",
			both(func(t *testing.T, _ InstanceBackend, v6 bool) error {
				addOperatorRule(t, v6, 500, 77, commandMember)
				return nil
			}),
			[]string{
				"ip rule del pref 500 iif " + commandMember + " table 77 protocol 4",
				"ip -6 rule del pref 500 iif " + commandMember + " table 77 protocol 4",
			},
		},
		{
			"a socket value is open",
			func(t *testing.T, _ InstanceBackend) {
				for _, key := range instanceSocketKeys {
					writeSocketValue(t, key, "1")
				}
			},
			[]string{"sysctl -w net.ipv4.raw_l3mdev_accept=0", "sysctl -w net.ipv4.tcp_l3mdev_accept=0", "sysctl -w net.ipv4.udp_l3mdev_accept=0"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withNetNS(t, func() {
				useSocketWriter(t, "")
				vrftest.AddDummy(t, commandMember, nil)
				cfg := commandConfig(t)
				placeOnKernel(t, cfg, nil, nil)
				useAsRunning(t, GetBackend(), cfg)
				if findings := checkInstances(diagnostic.DoctorCheckContext{}); len(findings) != 0 {
					t.Fatalf("findings before the change: %+v", findings)
				}

				tc.disturb(t, instanceKernelBackend(t))
				findings := checkInstances(diagnostic.DoctorCheckContext{})
				got, want := fixesOf(findings), slices.Clone(tc.fixes)
				slices.Sort(got)
				slices.Sort(want)
				if !slices.Equal(got, want) {
					t.Fatalf("the fixes of the findings\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
				}
				for _, fix := range tc.fixes {
					typeFix(t, cfg, fix)
				}
				if left := checkInstances(diagnostic.DoctorCheckContext{}); len(left) != 0 {
					t.Errorf("findings after the commands: %+v", left)
				}
			})
		})
	}
}

// fixOf answers the command that err ends with.
func fixOf(t *testing.T, err error) string {
	t.Helper()
	var refusal *opererr.Error
	if !errors.As(err, &refusal) {
		t.Fatalf("the error %v has no command for the operator", err)
	}
	return refusal.Fix()
}

// VALIDATES: each command of a refusal of placeInterfaces, for something of another program
// that is in the way, lets the same placement succeed. A refused placement leaves the rules
// and the devices as they were.
// PREVENTS: an operator who does what the error says and gets the error again.
//
// MUTATION: name the instance in place of the other device in foreignInstanceTable, or
// leave the input interface out of DeleteCommand, and the row is red.
func TestIntegrationPlacementRefusalCommands(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, tc := range []struct {
		name  string
		block func(t *testing.T)
		fix   string
	}{
		{"a dummy has the name", func(t *testing.T) { vrftest.AddDummy(t, "red", nil) }, "ip link delete red"},
		{"another VRF device has the table", func(t *testing.T) { vrftest.AddDevice(t, "zehand0", 1001, "") }, "ip link delete zehand0"},
		{
			"a rule for one interface in front of the local rule",
			func(t *testing.T) {
				// The kernel puts a new rule after the others of its priority, so the local
				// rule goes to 1001 and comes back behind that of the operator.
				kernel := instanceKernelBackend(t)
				for _, step := range []func() error{
					func() error { return kernel.AddInstanceRule(LocalRuleWithInstance, false) },
					func() error { return kernel.DeleteInstanceRule(LocalRule, false) },
					func() error {
						addOperatorRule(t, false, iprule.LocalPriority, unix.RT_TABLE_LOCAL, "zeun0")
						return nil
					},
					func() error { return kernel.AddInstanceRule(LocalRule, false) },
					func() error { return kernel.DeleteInstanceRule(LocalRuleWithInstance, false) },
				} {
					if err := step(); err != nil {
						t.Fatal(err)
					}
				}
			},
			"ip rule del priority 0 iif zeun0 protocol 4 lookup 255",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withNetNS(t, func() {
				useSocketWriter(t, "")
				vrftest.AddDummy(t, commandMember, nil)
				tc.block(t)
				before := rulesOf(t, false)
				cfg := commandConfig(t)
				_, err := placeInterfaces(cfg, nil, GetBackend(), nil)
				if err == nil {
					t.Fatal("the placement was not refused")
				}
				fix := fixOf(t, err)
				if fix != tc.fix {
					t.Fatalf("the command is %q, want %q", fix, tc.fix)
				}
				if after := rulesOf(t, false); !slices.Equal(after, before) {
					t.Errorf("the rules after the refusal\n  %+v\nwant\n  %+v", after, before)
				}
				vrftest.RunCommand(t, fix)
				placeOnKernel(t, cfg, nil, nil)
				if readTestLink(t, commandMember).MasterIndex != readTestLink(t, "red").Index {
					t.Error("the member is not in red after the command and a second placement")
				}
			})
		})
	}
}

// VALIDATES: each command that an undo gives, when it leaves an interface down or without
// an address, finishes that work: the interface is in the instance it was in, up, or with
// its address. The VLAN of refuseRaise is up in no other place, because it goes home before
// its parent is set up.
// PREVENTS: a router whose undo stopped half way, and whose operator is told a command that
// does not finish it.
//
// MUTATION: exchange the two commands of refuseRaise, and a message has the VLAN up in the
// default instance.
func TestIntegrationUndoCommands(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	t.Run("an interface stays down", func(t *testing.T) {
		withNetNS(t, func() {
			vrftest.AddDevice(t, "red", 1001, instanceAlias)
			vrftest.AddDummy(t, moveParent, nil)
			if err := GetBackend().CreateVLAN(VLANSpec{Parent: moveParent, VLANID: 100}); err != nil {
				t.Fatal(err)
			}
			setLink(t, netlink.LinkSetDown, moveVLAN)
			setLink(t, netlink.LinkSetDown, moveParent)
			watch := watchLinkMessages(t)
			vrftest.RunCommand(t, fixOf(t, refuseRaise(moveParent, moveVLAN, "red")))
			if readTestLink(t, moveVLAN).MasterIndex != readTestLink(t, "red").Index {
				t.Error("the VLAN is not in red")
			}
			if readTestLink(t, moveParent).Flags&net.FlagUp == 0 {
				t.Error("the parent is down")
			}
			if seen, outside := watch.upOutside(t, moveVLAN); seen == 0 || outside != 0 {
				t.Errorf("%d of %d link messages have the VLAN up in the default instance, want none of at least one", outside, seen)
			}
		})
	})
	for _, home := range []string{"", "red"} {
		t.Run("an address is lost, home "+home, func(t *testing.T) {
			withNetNS(t, func() {
				red := vrftest.AddDevice(t, "red", 1001, instanceAlias)
				master, want := red, 0
				if home != "" {
					master, want = nil, red.Attrs().Index
				}
				vrftest.AddDummy(t, commandMember, master)
				vrftest.RunCommand(t, fixOf(t, refuseAddresses(commandMember, "2001:db8:3::1/64", home)))
				if got := readTestLink(t, commandMember).MasterIndex; got != want {
					t.Errorf("the interface has master %d, want %d", got, want)
				}
				requireAddress(t, commandMember, "2001:db8:3::1/64")
			})
		})
	}
	t.Run("the device of the instance stays", func(t *testing.T) {
		withNetNS(t, func() {
			red := vrftest.AddDevice(t, "red", 1001, instanceAlias)
			vrftest.AddDummy(t, commandMember, red)
			kernel := instanceKernelBackend(t)
			state, err := readInstanceState(GetBackend(), kernel)
			if err != nil {
				t.Fatal(err)
			}
			p := &instancePlacer{backend: GetBackend(), kernel: kernel, state: state, moves: instanceMoves{held: []string{commandMember}}}
			vrftest.RunCommand(t, fixOf(t, p.requireEmpty("red")))
			if err := p.requireEmpty("red"); err != nil {
				t.Errorf("after the command the undo still refuses: %v", err)
			}
		})
	})
}
