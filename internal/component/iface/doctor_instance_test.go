package iface

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var errInstanceRead = errors.New("injected read failure")

const tableLocal = 255 // RT_TABLE_LOCAL

// doctorKernel is instanceKernel with the priority and the table of each rule, and with a
// failure of the reads that instanceKernel has none for.
type doctorKernel struct {
	*instanceKernel
	ruleErr    map[bool]error // by v6
	defaultErr error
}

func (k *doctorKernel) InstanceRules(v6 bool) ([]InstalledRule, error) {
	if err := k.ruleErr[v6]; err != nil {
		return nil, err
	}
	rules, err := k.instanceKernel.InstanceRules(v6)
	for i := range rules {
		switch rules[i].Rule {
		case InstanceRuleUnspecified: // The test gave it its priority.
		case LocalRule:
			rules[i].Priority, rules[i].Table = iprule.LocalPriority, tableLocal
		case LocalRuleWithInstance:
			rules[i].Priority, rules[i].Table = iprule.LocalPriorityWithInstance, tableLocal
		case L3mdevRule:
			rules[i].Priority = iprule.L3mdevPriority
		}
	}
	slices.SortStableFunc(rules, func(a, b InstalledRule) int { return cmp.Compare(a.Priority, b.Priority) })
	return rules, err
}

func (k *doctorKernel) HasUnreachableDefault(table uint32, v6 bool) (bool, error) {
	if k.defaultErr != nil {
		return false, k.defaultErr
	}
	return k.instanceKernel.HasUnreachableDefault(table, v6)
}

// edit changes a device of the kernel as another program does.
func (k *doctorKernel) edit(name string, change func(link *fakeIface)) {
	k.t.Helper()
	link, present := k.ifaces[name]
	if !present {
		k.t.Fatalf("the kernel has no device %s to change", name)
	}
	change(&link)
	k.ifaces[name] = link
}

// move gives a device the master with that name, or none for "".
func (k *doctorKernel) move(name, master string) {
	k.t.Helper()
	k.edit(name, func(link *fakeIface) { link.masterIndex = k.ifaces[master].index })
}

func (k *doctorKernel) remove(name string) {
	k.t.Helper()
	if err := k.DeleteInterface(name); err != nil {
		k.t.Fatal(err)
	}
}

func (k *doctorKernel) dropRule(v6 bool, rule InstanceRule) {
	family, _ := familyOf(v6)
	k.rules[family] = slices.DeleteFunc(k.rules[family], func(held InstalledRule) bool { return held.Rule == rule })
}

func (k *doctorKernel) addRules(v6 bool, rules ...InstalledRule) {
	family, _ := familyOf(v6)
	k.rules[family] = append(k.rules[family], rules...)
}

// useAsRunning makes backend and cfg those of the process for the length of the test.
func useAsRunning(t *testing.T, backend Backend, cfg *ifaceConfig) {
	t.Helper()
	backendsMu.Lock()
	previous := loadActiveBackend()
	storeActiveBackendLocked(backend, "")
	backendsMu.Unlock()
	running := runningConfig.Load()
	runningConfig.Store(cfg)
	t.Cleanup(func() {
		runningConfig.Store(running)
		backendsMu.Lock()
		storeExactActiveBackendLocked(previous)
		backendsMu.Unlock()
	})
}

// newDoctorKernel answers a kernel that placeInterfaces brought to cfg, with the links of
// instanceLinks and the given ones, behind the running config cfg.
func newDoctorKernel(t *testing.T, cfg *ifaceConfig, links ...fakeIface) *doctorKernel {
	t.Helper()
	k := &doctorKernel{
		instanceKernel: newInstanceKernel(t, append(instanceLinks(), links...)...),
		ruleErr:        map[bool]error{},
	}
	k.place(cfg, nil, nil)
	useAsRunning(t, k, cfg)
	return k
}

type doctorFinding struct {
	code     string
	severity diagnostic.Severity
	says     string // a part of the message
	fix      string
}

func deviceError(says, fix string) []doctorFinding {
	return []doctorFinding{{codeDoctorInstanceDevice, diagnostic.SeverityError, says, fix}}
}

func memberError(says, fix string) []doctorFinding {
	return []doctorFinding{{codeDoctorInstanceMember, diagnostic.SeverityError, says, fix}}
}

func memberWarning(says, fix string) []doctorFinding {
	return []doctorFinding{{codeDoctorInstanceMember, diagnostic.SeverityWarning, says, fix}}
}

func rulesError(says, fix string) []doctorFinding {
	return []doctorFinding{{codeDoctorInstanceRules, diagnostic.SeverityError, says, fix}}
}

func rulesWarning(says, fix string) doctorFinding {
	return doctorFinding{codeDoctorInstanceRules, diagnostic.SeverityWarning, says, fix}
}

// doctorCase is one state of the kernel and every finding on it.
type doctorCase struct {
	name string
	// config is redAndBlue when it is nil.
	config func(t *testing.T) *ifaceConfig
	links  []fakeIface
	change func(k *doctorKernel)
	want   []doctorFinding
}

func redAndBlue(t *testing.T) *ifaceConfig {
	t.Helper()
	return instancesConfig(t, instance("red", 1001, "eth0", "dum0"), instance("blue", 1002, "eth0.100"))
}

// run checks each finding, that no other one comes, and that the check writes nothing.
func (c *doctorCase) run(t *testing.T) {
	t.Helper()
	configure := c.config
	if configure == nil {
		configure = redAndBlue
	}
	k := newDoctorKernel(t, configure(t), c.links...)
	if c.change != nil {
		c.change(k)
	}
	before := k.snapshot()
	k.log = nil
	got := checkInstances(diagnostic.DoctorCheckContext{})
	checkInstanceLog(t, k.log, nil)
	if after := k.snapshot(); after != before {
		t.Errorf("the check changed the kernel to:\n%s\nfrom:\n%s", after, before)
	}
	if len(got) != len(c.want) {
		t.Fatalf("%d findings, want %d:\n%+v", len(got), len(c.want), got)
	}
	for i, want := range c.want {
		if got[i].Code != want.code || got[i].Severity != want.severity {
			t.Errorf("finding %d is %s %s, want %s %s", i, got[i].Severity, got[i].Code, want.severity, want.code)
		}
		if !strings.Contains(got[i].Message, want.says) {
			t.Errorf("finding %d says %q, want %q in it", i, got[i].Message, want.says)
		}
		if got[i].Fix != want.fix {
			t.Errorf("fix %d = %q\nwant %q", i, got[i].Fix, want.fix)
		}
	}
}

func instanceDeviceCases() []doctorCase {
	cases := []doctorCase{
		{name: "healthy"},
		{
			name: "device deleted", change: func(k *doctorKernel) { k.remove("red") },
			want: deviceError("its VRF device is missing, so these interfaces are not in it: dum0, eth0", "ze request restart"),
		},
		{
			name: "name held by a dummy",
			change: func(k *doctorKernel) {
				k.remove("red")
				k.ifaces["red"] = fakeIface{name: "red", linkType: "dummy", index: 50, state: LinkStateUp}
			},
			want: deviceError("a device of type dummy has the name", "ip link delete red && ze request restart"),
		},
		{
			name: "another table", change: func(k *doctorKernel) { k.tables["red"] = 1009 },
			want: deviceError("has table 1009 and the config says 1001", "ze request restart"),
		},
		{
			name: "another table and no mark",
			change: func(k *doctorKernel) {
				k.tables["red"] = 1009
				k.edit("red", func(link *fakeIface) { link.alias = "" })
			},
			want: deviceError("The command first sets down dum0, eth0, which would run in the default instance",
				"ip link set dev dum0 down && ip link set dev eth0 down && ip link delete red && ze request restart"),
		},
		{
			name: "no mark", change: func(k *doctorKernel) { k.edit("red", func(link *fakeIface) { link.alias = "" }) },
			want: deviceError("does not carry the mark of Ze", "ip link set dev red alias ze:owned:instance"),
		},
		{
			name: "device down", change: func(k *doctorKernel) { k.edit("red", func(link *fakeIface) { link.state = LinkStateDown }) },
			want: deviceError("its VRF device is down", "ip link set dev red up"),
		},
		{
			name: "a hand-made device with the table of an instance", change: func(k *doctorKernel) { k.addVRF("cust", 1001, "", LinkStateUp) },
			want: deviceError("network instance red: the VRF device cust, which Ze did not make, has table 1001 too", "ip link delete cust"),
		},
	}
	left := []doctorFinding{{
		codeDoctorInstanceDevice, diagnostic.SeverityWarning,
		"network instance old: the kernel still holds its device", "ip link delete old",
	}}
	leave := func(k *doctorKernel) { k.addVRF("old", 1003, instanceAlias, LinkStateUp) }
	inside := func(k *doctorKernel) {
		leave(k)
		k.ifaces["eth8"] = fakeIface{name: "eth8", linkType: zeTypeEthernet, index: 60, masterIndex: k.ifaces["old"].index, state: LinkStateUp}
		k.ifaces["eth9"] = fakeIface{name: "eth9", linkType: zeTypeEthernet, index: 61, masterIndex: k.ifaces["old"].index, state: LinkStateDown}
	}
	return append(cases,
		doctorCase{name: "device of a deleted instance with interfaces", change: inside, want: []doctorFinding{{
			codeDoctorInstanceDevice, diagnostic.SeverityWarning,
			"The command first sets down eth8, which would run", "ip link set dev eth8 down && ip link delete old",
		}}},
		doctorCase{name: "device of a deleted instance", change: leave, want: left},
		doctorCase{name: "device of the last instance", config: withInstances(), change: leave, want: left},
	)
}

func instanceMemberCases() []doctorCase {
	// inRed is a config where red holds the interface that add configures.
	inRed := func(name string, add func(cfg *ifaceConfig)) func(t *testing.T) *ifaceConfig {
		return func(t *testing.T) *ifaceConfig {
			cfg := instancesConfig(t, instance("red", 1001, name))
			add(cfg)
			return cfg
		}
	}
	return []doctorCase{
		{
			name: "member in the default instance", change: func(k *doctorKernel) { k.move("eth0", "") },
			want: memberError(`interface "eth0" is in the default instance`, "ip link set dev eth0 master red"),
		},
		{
			name: "member in another instance", change: func(k *doctorKernel) { k.move("dum0", "blue") },
			want: memberError(`interface "dum0" is under the device "blue"`, "ip link set dev dum0 master red"),
		},
		{
			name: "member is a port of a bridge", links: []fakeIface{{name: "br0", linkType: "bridge", index: 20, state: LinkStateUp}},
			change: func(k *doctorKernel) { k.move("dum0", "br0") },
			want:   memberError(`is under the device "br0"`, "ip link set dev dum0 master red"),
		},
		{
			name: "member out and down",
			change: func(k *doctorKernel) {
				k.move("dum0", "")
				k.edit("dum0", func(link *fakeIface) { link.state = LinkStateDown })
			},
			want: memberError("is in the default instance", "ip link set dev dum0 master red && ip link set dev dum0 up"),
		},
		{
			name: "no network card",
			config: inRed("eth3", func(cfg *ifaceConfig) {
				cfg.Ethernet = append(cfg.Ethernet, ifaceEntry{Name: "eth3"})
			}),
			want: memberWarning(`interface "eth3" is not in it yet`, "ze show interface"),
		},
		{
			name: "VLAN over no network card",
			config: inRed("eth3.7", func(cfg *ifaceConfig) {
				cfg.Ethernet = append(cfg.Ethernet, ifaceEntry{Name: "eth3", Units: []unitEntry{{Label: "7", VLANID: 7}}})
			}),
			want: memberWarning(`interface "eth3.7" is not in it yet`, "ze show interface"),
		},
		{
			name: "no PPPoE session",
			config: inRed("ppp0", func(cfg *ifaceConfig) {
				cfg.PPPoEClient = []pppoeClientEntry{{Name: "ppp0", SourceInterface: "eth0"}}
			}),
			want: memberWarning(`interface "ppp0" is not in it yet`, "ze show interface"),
		},
		{
			name: "device that Ze made is gone", change: func(k *doctorKernel) { k.remove("dum0") },
			want: memberError("the device that Ze made for the interface is gone", "ze request restart"),
		},
		{
			name: "disabled and absent",
			config: inRed("dum2", func(cfg *ifaceConfig) {
				cfg.Dummy = append(cfg.Dummy, ifaceEntry{Name: "dum2", Disable: true})
			}),
		},
		{
			name: "interface that the config does not put there", links: []fakeIface{{name: "eth5", linkType: zeTypeEthernet, index: 25, state: LinkStateUp}},
			change: func(k *doctorKernel) { k.move("eth5", "red") },
			want:   memberError(`network instance red: the kernel has interface "eth5" in it`, "ip link set dev eth5 nomaster"),
		},
		{
			name: "name that a shell acts on", links: []fakeIface{{name: "a;b'c", linkType: zeTypeEthernet, index: 25, state: LinkStateUp}},
			change: func(k *doctorKernel) { k.move("a;b'c", "red") },
			want:   memberError(`"a;b'c"`, `ip link set dev 'a;b'\''c' nomaster`),
		},
	}
}

// instancePolicyCases has a VRF device cust, made by hand, with an interface that a policy
// route names.
func instancePolicyCases() []doctorCase {
	eth1 := fakeIface{name: "eth1", linkType: zeTypeEthernet, index: 21, state: LinkStateUp}
	eth9 := fakeIface{name: "eth9", linkType: zeTypeEthernet, index: 29, state: LinkStateUp}
	names := func(policy string, entry ifaceEntry) func(t *testing.T) *ifaceConfig {
		return func(t *testing.T) *ifaceConfig {
			cfg := instancesConfig(t)
			cfg.Ethernet = append(cfg.Ethernet, entry)
			cfg.PolicyNames = []policyInterface{{Policy: "steer", Name: policy}}
			return cfg
		}
	}
	hold := func(table uint32, alias string, members ...string) func(k *doctorKernel) {
		return func(k *doctorKernel) {
			k.addVRF("cust", table, alias, LinkStateUp)
			for _, member := range members {
				k.move(member, "cust")
			}
		}
	}
	const takeOver, takeOut = "set network instance cust table 1005; set network instance cust interface eth1", "ip link set dev eth1 nomaster"
	says := `policy route steer acts on interface "eth1" only for the packets that table 1005 has no route for`
	exact := names("eth1", ifaceEntry{Name: "eth1"})
	return []doctorCase{
		{
			name: "policy names the interface", config: exact, links: []fakeIface{eth1}, change: hold(1005, "", "eth1"),
			want: memberWarning(says, takeOver),
		},
		{
			name: "policy names a pattern", config: names("eth*", ifaceEntry{Name: "eth1"}), links: []fakeIface{eth1}, change: hold(1005, "", "eth1"),
			want: memberWarning(says, takeOver),
		},
		{
			name: "policy names an entry with os-name", config: names("uplink", ifaceEntry{Name: "uplink", OSName: "eth1"}), links: []fakeIface{eth1},
			change: hold(1005, "", "eth1"),
			want: memberWarning(`acts on interface "uplink"`,
				"set network instance cust table 1005; set network instance cust interface uplink"),
		},
		{
			name: "policy names another interface", config: names("eth0", ifaceEntry{Name: "eth1"}), links: []fakeIface{eth1}, change: hold(1005, "", "eth1"),
		},
		{
			name: "every interface of the device goes with it", config: exact, links: []fakeIface{eth1}, change: hold(1005, "", "eth1", "dum0"),
			want: memberWarning(says, "set network instance cust table 1005; set network instance cust interface dum0; set network instance cust interface eth1"),
		},
		{
			name: "the device holds an interface that is not configured", config: exact, links: []fakeIface{eth1, eth9}, change: hold(1005, "", "eth1", "eth9"),
			want: memberWarning(says, takeOut),
		},
		{
			name: "the device has the alias of somebody", config: exact, links: []fakeIface{eth1}, change: hold(1005, "customer", "eth1"),
			want: memberWarning(says, takeOut),
		},
		{
			name: "no instance can have the table", config: exact, links: []fakeIface{eth1}, change: hold(77, "", "eth1"),
			want: memberWarning("table 77", takeOut),
		},
	}
}

// instanceFamilyCases are the findings that IPv4 and IPv6 each have.
func instanceFamilyCases(v6 bool) []doctorCase {
	ip, family := "ip ", "IPv4"
	if v6 {
		ip, family = "ip -6 ", "IPv6"
	}
	addLocal := ip + "rule add pref 1001 table local protocol 253"
	deleteKernels := ip + "rule del pref 0 table 255 protocol 2"
	atZero := InstalledRule{Rule: LocalRule, Protocol: protocolKernel}
	foreign := InstalledRule{Priority: 500, Table: 50, Protocol: protocolForeign}
	narrow := foreign
	narrow.InputInterface, narrow.Mark, narrow.Mask = "dum0", 16, 255
	unmarked := foreign
	unmarked.Mask = 255
	marked := unmarked
	marked.Mark = 5
	ofPolicy, ofIface := foreign, foreign
	ofPolicy.Protocol, ofIface.Protocol = uint8(rtproto.PolicyRoute), uint8(rtproto.Iface)
	showBoth := ip + "-details rule show priority 500"
	add := func(rules ...InstalledRule) func(k *doctorKernel) {
		return func(k *doctorKernel) { k.addRules(v6, rules...) }
	}
	cases := []doctorCase{
		{
			name: "no unreachable default", change: func(k *doctorKernel) { delete(k.defaults, defaultKey(1001, v6)) },
			want: deviceError("table 1001 has no unreachable default route for "+family,
				ip+"route replace unreachable default table 1001 metric 4278198272 protocol 253"),
		},
		{
			name: "no l3mdev rule", change: func(k *doctorKernel) { k.dropRule(v6, L3mdevRule) },
			want: rulesError("the "+family+" routing rule l3mdev at 1000 is missing", ip+"rule add l3mdev pref 1000 protocol kernel"),
		},
		{
			name: "l3mdev rule of another program",
			change: func(k *doctorKernel) {
				k.dropRule(v6, L3mdevRule)
				k.addRules(v6, InstalledRule{Rule: L3mdevRule, Protocol: protocolForeign})
			},
		},
		{
			name: "no local rule", change: func(k *doctorKernel) { k.dropRule(v6, LocalRuleWithInstance) },
			want: rulesError("the "+family+" routing rule of the local table is missing at 1001", addLocal),
		},
		{
			name: "local rule at 0 only",
			change: func(k *doctorKernel) {
				k.dropRule(v6, LocalRuleWithInstance)
				k.addRules(v6, atZero)
			},
			want: rulesError("is at 0 and not at 1001", addLocal+" && "+deleteKernels),
		},
		{
			name: "local rule at both", change: add(atZero),
			want: rulesError("is at 0, so", deleteKernels),
		},
		{
			name: "two local rules at 0", change: add(atZero, InstalledRule{Rule: LocalRule, Protocol: protocolForeign}),
			want: rulesError("is at 0, so", deleteKernels+" && "+ip+"rule del pref 0 table 255 protocol 4"),
		},
		{
			name: "local rule of another program",
			change: func(k *doctorKernel) {
				k.dropRule(v6, LocalRuleWithInstance)
				k.addRules(v6, InstalledRule{Rule: LocalRuleWithInstance, Protocol: protocolForeign})
			},
		},
		{
			name: "rule of another program before local delivery", change: add(foreign),
			want: []doctorFinding{rulesWarning("the "+family+" routing rule at 500 is not one of Ze", ip+"rule del pref 500 table 50 protocol 4")},
		},
		{
			name: "rule with each selector", change: add(narrow),
			want: []doctorFinding{rulesWarning("at 500", ip+"rule del pref 500 iif dum0 fwmark 16/255 table 50 protocol 4")},
		},
		{
			name: "the kernel would delete another rule", change: add(narrow, foreign),
			want: []doctorFinding{
				rulesWarning("at 500", ip+"rule del pref 500 iif dum0 fwmark 16/255 table 50 protocol 4"),
				rulesWarning("at 500", showBoth),
			},
		},
		{
			name: "the kernel does not compare the mark 0", change: add(marked, unmarked),
			want: []doctorFinding{
				rulesWarning("at 500", ip+"rule del pref 500 fwmark 5/255 table 50 protocol 4"),
				rulesWarning("at 500", showBoth),
			},
		},
		{name: "rules of Ze", change: add(ofPolicy, ofIface)},
		{name: "rule of another program after local delivery", change: add(InstalledRule{Priority: 1500, Table: 50, Protocol: protocolForeign})},
	}
	for i := range cases {
		cases[i].name = family + " " + cases[i].name
	}
	return cases
}

func instanceBehindCases() []doctorCase {
	rules := []InstalledRule{
		{Priority: 1010, Table: 60}, {Priority: 1011, Table: 60}, {Priority: 1100, Table: 60},
		{Priority: 1200, Table: 60, InputInterface: "eth0"}, {Priority: 1300, Table: 60, InputInterface: "cust"},
		{Priority: 20000, Table: 60}, {Priority: 30000, Table: 60},
	}
	behind := func(alias string) func(k *doctorKernel) {
		return func(k *doctorKernel) {
			k.addVRF("cust", 1005, alias, LinkStateUp)
			k.addRules(false, rules...)
			k.addRules(true, InstalledRule{Priority: 1100, Table: 60})
		}
	}
	info := func(fix string) []doctorFinding {
		return []doctorFinding{{
			codeDoctorInstanceRules, diagnostic.SeverityInfo,
			"only when table 1005 has no route: 1010 (IPv4), 1100 (IPv4), 1300 (IPv4), 20000 (IPv4), 1100 (IPv6). ", fix,
		}}
	}
	return []doctorCase{
		{name: "rules behind a hand-made device", change: behind(""), want: info("set network instance cust table 1005")},
		{name: "rules behind a device with an alias", change: behind("customer"), want: info("ip -details link show type vrf")},
		{name: "a hand-made device and no l3mdev rule", config: withInstances(), change: behind("")},
	}
}

func instanceSocketCases() []doctorCase {
	var cases []doctorCase
	for _, key := range instanceSocketKeys {
		cases = append(cases, doctorCase{
			name: key, change: func(k *doctorKernel) { k.sysctls[key] = "1" },
			want: []doctorFinding{{codeDoctorInstanceSockets, diagnostic.SeverityError, "the kernel setting " + key + " is 1", "sysctl -w " + key + "=0"}},
		})
	}
	return cases
}

// VALIDATES: each thing another program can change after an apply gives one finding with
// its code, its severity and the command that puts it back, and gives no second one. A
// kernel that is as Ze made it gives none. The check writes nothing.
// PREVENTS: a doctor that calls a broken instance healthy, a finding on a state that works,
// and a fix that breaks more: one that deletes the only local rule, deletes the rule of
// another owner, or takes the other interfaces out of a device made by hand.
//
// MUTATION, each with the cases that go red:
// judgeDevice: `!found` (device deleted), `taken` (name held by a dummy), the comparison of
// the tables (another table), either `!ofZe` (no mark), AdminStateDown (device down).
// judgeDevices: instanceWithTable (the table of an instance), the last add (deleted
// instance). judgeMembers: the second loop (does not put there). judgeMember: Disabled,
// Created, `fix +=` (out and down), the last add (the first three members).
// judgePolicies: the test of target.Device (another interface), matches (a pattern).
// configureForeign: Alias, ValidateTableID, `!known` (each a take-over instead of nomaster).
// judgeLocalRule: the loop over the rules (two at 0). deleteFits: the Mark, Mask or
// InputInterface block (the kernel would delete another rule, does not compare the mark).
// judgeForeignRules: IsZe or Iface (rules of Ze). actsBehind: InputInterface (1200 is
// listed). judgeRules: `!held[L3mdevRule]` (no l3mdev rule). judgeSockets (each key).
// shellWord answering its argument (a shell acts on).
func TestInstanceDoctorChecks(t *testing.T) {
	cases := slices.Concat(instanceDeviceCases(), instanceMemberCases(), instancePolicyCases(),
		instanceFamilyCases(false), instanceFamilyCases(true), instanceBehindCases(), instanceSocketCases())
	for i := range cases {
		t.Run(cases[i].name, cases[i].run)
	}
}

// VALIDATES: a part of the kernel that gives no answer is a warning that says so, for that
// part only. Each case also breaks what the failed read would have shown, so an answer about
// it is a wrong one, and the IPv4 case breaks IPv6 too, which is still judged.
// PREVENTS: a failed read that reads as "missing", whose fix then changes a healthy router.
//
// MUTATION: drop the `devicesErr == nil` test of checkInstances, the `c.links != nil` test,
// the `continue` after unread in judgeRules, judgeUnreachableDefaults or judgeSockets, and
// the case of that part has an error beside the warning.
func TestInstanceDoctorUnread(t *testing.T) {
	red := withInstances(instance("red", 1001, "dum0"))
	unread := func(code, what, fix string) doctorFinding {
		return doctorFinding{code, diagnostic.SeverityWarning, "Ze cannot read " + what, fix}
	}
	const key = "net.ipv4.tcp_l3mdev_accept"
	cases := []doctorCase{
		{
			name: "VRF devices", config: red,
			change: func(k *doctorKernel) {
				k.remove("red")
				k.readErr = errInstanceRead
			},
			want: []doctorFinding{unread(codeDoctorInstanceDevice, "the VRF devices", "ip -details link show type vrf")},
		},
		{
			name: "interfaces", config: red,
			change: func(k *doctorKernel) {
				k.move("dum0", "")
				k.listErr = errInstanceRead
			},
			want: []doctorFinding{unread(codeDoctorInstanceMember, "the interfaces", "ip -details link show")},
		},
		{
			name: "IPv4 rules", config: red,
			change: func(k *doctorKernel) {
				k.dropRule(false, L3mdevRule)
				k.dropRule(true, L3mdevRule)
				k.ruleErr[false] = errInstanceRead
			},
			want: append([]doctorFinding{unread(codeDoctorInstanceRules, "the IPv4 routing rules", "ip rule show")},
				rulesError("the IPv6 routing rule l3mdev", "ip -6 rule add l3mdev pref 1000 protocol kernel")...),
		},
		{
			name: "unreachable default", config: red,
			change: func(k *doctorKernel) {
				clear(k.defaults)
				k.defaultErr = errInstanceRead
			},
			want: []doctorFinding{
				unread(codeDoctorInstanceDevice, "the unreachable IPv4 default route of network instance red", "ip route show table 1001"),
				unread(codeDoctorInstanceDevice, "the unreachable IPv6 default route of network instance red", "ip -6 route show table 1001"),
			},
		},
		{
			name: "socket setting", config: red,
			change: func(k *doctorKernel) {
				readInstanceSocket = func(asked string) (string, error) { // newInstanceKernel puts it back.
					if asked == key {
						return "1", errInstanceRead
					}
					return k.sysctls[asked], nil
				}
			},
			want: []doctorFinding{unread(codeDoctorInstanceSockets, "the setting "+key, "sysctl "+key)},
		},
	}
	for i := range cases {
		t.Run(cases[i].name, cases[i].run)
	}
}

// VALIDATES: a kernel that runs without IPv6 gives no finding on IPv6.
// PREVENTS: a warning and two commands that the kernel refuses, for each instance of a
// router with ipv6.disable=1.
//
// MUTATION: drop the test of ErrAddressFamilyAbsent in readFamilies, and the rules give a
// warning and the default route an error.
func TestInstanceDoctorWithoutIPv6(t *testing.T) {
	c := doctorCase{change: func(k *doctorKernel) {
		k.v6Absent = true
		k.rules[1] = nil
		delete(k.defaults, defaultKey(1001, true))
		delete(k.defaults, defaultKey(1002, true))
	}}
	c.run(t)
}

// VALIDATES: on a router with no named instance and no VRF device the check asks the kernel
// one question and says nothing.
//
// MUTATION: drop the return after ListInstanceDevices, and there are three more reads.
func TestInstanceDoctorWithNoInstance(t *testing.T) {
	k := newDoctorKernel(t, instancesConfig(t))
	k.reads = 0
	if got := checkInstances(diagnostic.DoctorCheckContext{}); len(got) != 0 {
		t.Errorf("findings: %+v", got)
	}
	if k.reads != 1 {
		t.Errorf("%d reads of the kernel, want 1", k.reads)
	}
}

// VALIDATES: a process that cannot check the instances says so when the config has one, and
// says nothing when it has none.
// PREVENTS: a silent doctor on a daemon whose interface component applied no config.
//
// MUTATION: answer nil from instancesNotApplied, or drop its test of the list. Drop the
// `!capable` block, and the last part panics; drop the count in it, and it warns for nothing.
func TestInstanceDoctorCannotCheck(t *testing.T) {
	plain := &fakeBackend{ifaces: map[string]fakeIface{}}
	saved := func(names ...string) *config.Tree {
		tree := config.NewTree()
		network := tree.GetOrCreateContainer(networkinstance.ConfigRoot)
		for _, name := range names {
			network.AddListEntry(networkinstance.InstanceListKey, name, config.NewTree())
		}
		return tree
	}
	tests := []struct {
		name    string
		running *ifaceConfig
		ctx     diagnostic.DoctorCheckContext
		fix     string // empty when no finding comes
	}{
		{name: "nothing applied, no config"},
		{name: "nothing applied, a config with no network", ctx: diagnostic.DoctorCheckContext{Tree: config.NewTree()}},
		{name: "nothing applied, no instance", ctx: diagnostic.DoctorCheckContext{Tree: saved()}},
		{name: "nothing applied, an instance", ctx: diagnostic.DoctorCheckContext{Tree: saved("red")}, fix: "ze show warnings"},
		{name: "a backend with no instances, none configured", running: instancesConfig(t)},
		{name: "a backend with no instances, one configured", running: redAndBlue(t), fix: "ze show interface"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useAsRunning(t, plain, tt.running)
			got := checkInstances(tt.ctx)
			if tt.fix == "" {
				if len(got) != 0 {
					t.Errorf("findings: %+v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("%d findings, want 1: %+v", len(got), got)
			}
			if got[0].Code != codeDoctorInstanceDevice || got[0].Severity != diagnostic.SeverityWarning || got[0].Fix != tt.fix {
				t.Errorf("finding = %+v, want a warning with fix %q", got[0], tt.fix)
			}
		})
	}
}

// VALIDATES: the running config is the one applied last, and the one before it once a
// failed apply is undone, which is an apply of the old config.
//
// MUTATION: drop the Store of setResolverConfig, and it stays nil.
func TestRunningConfigFollowsTheApply(t *testing.T) {
	backend := &fakeBackend{ifaces: map[string]fakeIface{}}
	useAsRunning(t, backend, nil)
	t.Cleanup(func() { setResolverConfig(&ifaceConfig{}) }) // Before useAsRunning restores runningConfig.
	first := &ifaceConfig{Dummy: []ifaceEntry{{Name: "dum0"}}}
	second := &ifaceConfig{Dummy: []ifaceEntry{{Name: "dum0"}, {Name: "dum1"}}}
	for _, step := range []struct{ applied, previous *ifaceConfig }{{first, nil}, {second, first}, {first, second}} {
		if errs := applyAndPublish(step.applied, step.previous, backend); len(errs) != 0 {
			t.Fatal(errs)
		}
		if runningConfig.Load() != step.applied {
			t.Error("the running config is not the one applied last")
		}
	}
}

// VALIDATES: the interfaces of each policy route are read from the delivered section, sorted
// by policy, and a delivery without the section names none.
//
// MUTATION: drop "/route" from the path in policyInterfaces, or the test of the root.
func TestPolicyInterfaces(t *testing.T) {
	const section = `{"policy": {"route": {"steer": {"interface": ["eth1", "dum*"]}, "guest": {"interface": ["eth0"]}, "empty": {}}}}`
	got, err := policyInterfaces([]sdk.ConfigSection{
		{Root: "interface", Data: `{`}, // Not this reader's to parse.
		{Root: configRootPolicy, Data: section},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []policyInterface{{Policy: "guest", Name: "eth0"}, {Policy: "steer", Name: "eth1"}, {Policy: "steer", Name: "dum*"}}
	if !slices.Equal(got, want) {
		t.Errorf("interfaces = %+v, want %+v", got, want)
	}
	if got, err = policyInterfaces([]sdk.ConfigSection{{Root: configRootPolicy, Data: " "}}); err != nil || len(got) != 0 {
		t.Errorf("an empty section: %+v, error %v", got, err)
	}
	if _, err = policyInterfaces([]sdk.ConfigSection{{Root: configRootPolicy, Data: `{`}}); err == nil {
		t.Error("a malformed section gives no error")
	}
}
