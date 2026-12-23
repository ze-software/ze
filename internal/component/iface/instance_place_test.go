package iface

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var errInstanceWrite = errors.New("injected failure")

const (
	kernelVRF       = "vrf"
	protocolKernel  = 2 // RTPROT_KERNEL
	protocolForeign = 4 // RTPROT_STATIC, a rule that an operator added
)

var instanceRuleNames = map[InstanceRule]string{
	LocalRule: "local@0", LocalRuleWithInstance: "local@1001", L3mdevRule: "l3mdev@1000",
}

// instanceKernel is a kernel with VRF devices, and the event bus with the sysctl plugin
// behind it. It keeps the contract of InstanceBackend, and logs a write only when it
// changes something. fail decides which write fails: n counts from 1.
//
// What the kernel does by itself after a write is not in the log: a VLAN follows its parent
// down and up, one that was down before included, and a running device goes down and up when
// it joins or leaves a VRF device, after its master changed.
type instanceKernel struct {
	*fakeBackend
	t *testing.T

	tables   map[string]uint32 // the VRF devices
	defaults map[string]bool   // "1001 v4"
	rules    [2][]InstalledRule
	sysctls  map[string]string
	asked    map[string]bool // the sysctl keys with a default of Ze
	// l3mdevAdded says that the kernel added the l3mdev rules. It does it once.
	l3mdevAdded bool
	nextVRF     int
	// guarded holds the devices that go from one instance to another. One that is up in the
	// default instance, or in a table with no unreachable default route, fails the test.
	guarded map[string]bool
	// watch runs after each change of a master or a state, those of the kernel included.
	watch func()
	// deferred makes a VLAN follow its parent only at flush, as Linux 7.3 does in a work
	// item. pending holds the VLANs with such an item. It reads the parent when it runs, and
	// an explicit change of the VLAN cancels it.
	deferred bool
	pending  map[string]bool
	// v6Absent is a kernel with ipv6.disable=1.
	v6Absent bool
	// routes are those over each device that Ze did not make (held_routes_test.go).
	routes map[string][]string

	log   []string
	reads int
	fail  func(n int, write string) bool
	// partial makes a failing delete of a rule delete it before it fails.
	partial bool
	// sysctlRefused makes the kernel keep its value.
	sysctlRefused bool
	readErr       error
}

func newInstanceKernel(t *testing.T, links ...fakeIface) *instanceKernel {
	t.Helper()
	k := &instanceKernel{
		fakeBackend: &fakeBackend{ifaces: map[string]fakeIface{}, addrs: map[string][]string{}},
		t:           t, tables: map[string]uint32{}, defaults: map[string]bool{},
		sysctls: map[string]string{}, asked: map[string]bool{}, pending: map[string]bool{}, nextVRF: 100,
	}
	for _, link := range links {
		k.ifaces[link.name] = link
	}
	for i := range k.rules {
		k.rules[i] = []InstalledRule{{Rule: LocalRule, Protocol: protocolKernel}}
	}
	for _, key := range instanceSocketKeys {
		k.sysctls[key] = "1"
	}
	bus, read, held := GetEventBus(), readInstanceSocket, instanceSocketsHeld.Load()
	SetEventBus(k)
	readInstanceSocket = func(key string) (string, error) { return k.sysctls[key], nil }
	instanceSocketsHeld.Store(false)
	t.Cleanup(func() {
		SetEventBus(bus)
		readInstanceSocket = read
		instanceSocketsHeld.Store(held)
	})
	return k
}

// addVRF puts a VRF device in the kernel that is there before the test starts.
func (k *instanceKernel) addVRF(name string, table uint32, alias, state string) {
	k.nextVRF++
	k.tables[name] = table
	k.ifaces[name] = fakeIface{name: name, linkType: kernelVRF, alias: alias, index: k.nextVRF, state: state}
}

// nameOf answers the device with this index, or "" for none.
func (k *instanceKernel) nameOf(index int) string {
	for name := range k.ifaces {
		if k.ifaces[name].index == index {
			return name
		}
	}
	return ""
}

// guard watches the devices that are in an instance now, and that cfg puts in another one
// or in another table.
func (k *instanceKernel) guard(cfg *ifaceConfig) {
	k.t.Helper()
	infos, err := k.fakeBackend.ListInterfaces()
	if err != nil {
		k.t.Fatal(err)
	}
	k.guarded = map[string]bool{}
	for _, member := range cfg.instanceMembers(cfg.bindDevices(infos)) {
		master := k.nameOf(k.ifaces[member.Device].masterIndex)
		if table, inVRF := k.tables[master]; inVRF && (master != member.Instance || table != member.Table) {
			k.guarded[member.Device] = true
		}
	}
}

func (k *instanceKernel) checkGuarded() {
	k.t.Helper()
	if k.watch != nil {
		k.watch()
	}
	for _, name := range slices.Sorted(maps.Keys(k.guarded)) {
		link, present := k.ifaces[name]
		if !present || link.state != LinkStateUp {
			continue
		}
		if link.masterIndex == 0 {
			k.t.Errorf("%s is up in the default instance after %v", name, k.log)
			continue
		}
		table := k.tables[k.nameOf(link.masterIndex)]
		for _, v6 := range []bool{false, true} {
			if key := defaultKey(table, v6); !k.defaults[key] && (!v6 || !k.v6Absent) {
				k.t.Errorf("%s is up with no unreachable default route %s after %v", name, key, k.log)
			}
		}
	}
}

func (k *instanceKernel) setMaster(name string, index int) {
	link := k.ifaces[name]
	link.masterIndex = index
	k.ifaces[name] = link
	k.checkGuarded()
	if link.state != LinkStateUp {
		return
	}
	k.follow(name, LinkStateDown)
	k.follow(name, LinkStateUp)
}

// follow gives a device its state, and does what the kernel does then: the IPv6 addresses
// go when it goes down, and each VLAN over it follows.
func (k *instanceKernel) follow(name, state string) {
	link := k.ifaces[name]
	if link.state == state {
		return
	}
	link.state = state
	k.ifaces[name] = link
	delete(k.pending, name)
	if state == LinkStateDown {
		k.dropRoutes(name)
		k.addrs[name] = slices.DeleteFunc(slices.Clone(k.addrs[name]), func(address string) bool {
			prefix, err := netip.ParsePrefix(address)
			return err == nil && prefix.Addr().Is6()
		})
	}
	k.checkGuarded()
	for _, vlan := range slices.Sorted(maps.Keys(k.ifaces)) {
		over := k.ifaces[vlan]
		if over.linkType != linkTypeVLAN || over.parentIndex != link.index {
			continue
		}
		if over.loose {
			continue
		}
		if k.deferred {
			k.pending[vlan] = true
			continue
		}
		k.follow(vlan, state)
	}
}

// flush runs the work items that deferred left.
func (k *instanceKernel) flush() {
	for len(k.pending) > 0 {
		vlan := slices.Sorted(maps.Keys(k.pending))[0]
		delete(k.pending, vlan)
		if k.ifaces[vlan].loose {
			continue
		}
		k.follow(vlan, k.ifaces[k.nameOf(k.ifaces[vlan].parentIndex)].state)
	}
}

func (k *instanceKernel) write(parts ...string) error {
	entry := strings.Join(parts, " ")
	k.log = append(k.log, entry)
	if k.fail != nil && k.fail(len(k.log), entry) {
		return fmt.Errorf("%s: %w", entry, errInstanceWrite)
	}
	return nil
}

func familyOf(v6 bool) (int, string) {
	if v6 {
		return 1, "v6"
	}
	return 0, "v4"
}

func defaultKey(table uint32, v6 bool) string {
	_, family := familyOf(v6)
	return fmt.Sprintf("%d %s", table, family)
}

func (k *instanceKernel) holds(family int, rule InstanceRule) bool {
	return slices.ContainsFunc(k.rules[family], func(r InstalledRule) bool { return r.Rule == rule })
}

func (k *instanceKernel) ListInterfaces() ([]InterfaceInfo, error) {
	k.reads++
	return k.fakeBackend.ListInterfaces()
}

func (k *instanceKernel) ListInstanceDevices() ([]InstanceDevice, error) {
	k.reads++
	if k.readErr != nil {
		return nil, k.readErr
	}
	var devices []InstanceDevice
	for _, name := range slices.Sorted(maps.Keys(k.tables)) {
		link := k.ifaces[name]
		devices = append(devices, InstanceDevice{Name: name, Index: link.index, Alias: link.alias, Table: k.tables[name]})
	}
	return devices, nil
}

func (k *instanceKernel) CreateInstanceDevice(name string, table uint32, alias string) error {
	if _, taken := k.ifaces[name]; taken {
		return fmt.Errorf("create %s: the name is taken", name)
	}
	for other, held := range k.tables {
		if held == table {
			return fmt.Errorf("create %s: %s has table %d", name, other, table)
		}
	}
	if err := k.write("create", name, fmt.Sprint(table), alias); err != nil {
		return err
	}
	k.addVRF(name, table, alias, LinkStateDown)
	if !k.l3mdevAdded {
		k.l3mdevAdded = true
		for i := range k.rules {
			k.rules[i] = append(k.rules[i], InstalledRule{Rule: L3mdevRule, Protocol: protocolKernel})
		}
	}
	return nil
}

func (k *instanceKernel) MarkInstanceDevice(name, alias string) error {
	if err := k.write("mark", name, fmt.Sprintf("%q", alias)); err != nil {
		return err
	}
	link := k.ifaces[name]
	link.alias = alias
	k.ifaces[name] = link
	return nil
}

// dropVLANs deletes the VLANs over the device with this index, as Linux does when that
// device goes (vlan_device_event, NETDEV_UNREGISTER). An index of 0 is no device.
func (k *instanceKernel) dropVLANs(parent int) {
	if parent == 0 {
		return
	}
	for _, vlan := range slices.Sorted(maps.Keys(k.ifaces)) {
		link := k.ifaces[vlan]
		if link.linkType != linkTypeVLAN || link.parentIndex != parent {
			continue
		}
		k.dropRoutes(vlan)
		delete(k.ifaces, vlan)
		delete(k.addrs, vlan)
		delete(k.pending, vlan)
	}
}

func (k *instanceKernel) DeleteInterface(name string) error {
	if err := k.write("delete", name); err != nil {
		return err
	}
	index := k.ifaces[name].index
	k.dropVLANs(index)
	k.dropVLANs(k.ifaces[name].peerIndex)
	delete(k.ifaces, name)
	delete(k.tables, name)
	for _, member := range slices.Sorted(maps.Keys(k.ifaces)) {
		if k.ifaces[member].masterIndex == index {
			k.setMaster(member, 0)
		}
	}
	return nil
}

func (k *instanceKernel) JoinInstance(member, instance string) error {
	link, present := k.ifaces[member]
	if !present {
		return fmt.Errorf("join %s: %w", member, ErrInterfaceNotFound)
	}
	device, made := k.ifaces[instance]
	if !made {
		return fmt.Errorf("join %s: no device %s", member, instance)
	}
	if link.masterIndex == device.index {
		return nil
	}
	if link.masterIndex != 0 {
		return fmt.Errorf("join %s: it has another master", member)
	}
	if err := k.write("join", member, instance); err != nil {
		return err
	}
	k.setMaster(member, device.index)
	return nil
}

func (k *instanceKernel) LeaveInstance(member string) error {
	link, present := k.ifaces[member]
	if !present {
		return fmt.Errorf("leave %s: %w", member, ErrInterfaceNotFound)
	}
	if link.masterIndex == 0 {
		return nil
	}
	if err := k.write("leave", member); err != nil {
		return err
	}
	k.setMaster(member, 0)
	return nil
}

func (k *instanceKernel) SetVLANLoose(vlan string, loose bool) error {
	link, present := k.ifaces[vlan]
	if !present {
		return fmt.Errorf("bind %s: %w", vlan, ErrInterfaceNotFound)
	}
	if link.linkType != linkTypeVLAN {
		return fmt.Errorf("bind %s: it is no VLAN", vlan)
	}
	if link.loose == loose {
		return nil
	}
	verb := "tight"
	if loose {
		verb = "loose"
	}
	if err := k.write(verb, vlan); err != nil {
		return err
	}
	link.loose = loose
	k.ifaces[vlan] = link
	return nil
}

func (k *instanceKernel) CreatorIn(instanceOf func(string) string) DeviceCreator {
	return &askingCreator{DeviceCreator: k.fakeBackend, instanceOf: instanceOf}
}

func (k *instanceKernel) SetAdminUp(name string) error { return k.setState("up", name, LinkStateUp) }

func (k *instanceKernel) SetAdminDown(name string) error {
	return k.setState("down", name, LinkStateDown)
}

func (k *instanceKernel) setState(verb, name, state string) error {
	link, present := k.ifaces[name]
	if !present {
		return fmt.Errorf("set %s %s: link not found", verb, name) // As the kernel backend: no ErrInterfaceNotFound.
	}
	if link.linkType == linkTypeVLAN && state == LinkStateUp && k.ifaces[k.nameOf(link.parentIndex)].state != LinkStateUp {
		return fmt.Errorf("set up %s: network is down", name)
	}
	if err := k.write(verb, name); err != nil {
		return err
	}
	k.follow(name, state)
	return nil
}

func (k *instanceKernel) ReplaceUnreachableDefault(table uint32, v6 bool) error {
	key := defaultKey(table, v6)
	if k.defaults[key] {
		return nil
	}
	if v6 && k.v6Absent {
		return fmt.Errorf("default %s: address family not supported", key)
	}
	if err := k.write("default", key); err != nil {
		return err
	}
	k.defaults[key] = true
	return nil
}

func (k *instanceKernel) DeleteUnreachableDefault(table uint32, v6 bool) error {
	key := defaultKey(table, v6)
	if !k.defaults[key] {
		return nil
	}
	if err := k.write("undefault", key); err != nil {
		return err
	}
	delete(k.defaults, key)
	k.checkGuarded()
	return nil
}

func (k *instanceKernel) HasUnreachableDefault(table uint32, v6 bool) (bool, error) {
	k.reads++
	if v6 && k.v6Absent {
		return false, ErrAddressFamilyAbsent
	}
	return k.defaults[defaultKey(table, v6)], nil
}

func (k *instanceKernel) InstanceRules(v6 bool) ([]InstalledRule, error) {
	k.reads++
	if v6 && k.v6Absent {
		return nil, fmt.Errorf("read the rules: %w", ErrAddressFamilyAbsent)
	}
	family, _ := familyOf(v6)
	return slices.Clone(k.rules[family]), nil
}

// isRuleOf reports whether the backend takes held for rule. At 1001 only the one with the
// protocol of Ze is, and at 1000 only the one with that of the kernel.
func isRuleOf(rule InstanceRule, held InstalledRule) bool {
	if held.Rule != rule {
		return false
	}
	switch rule {
	case LocalRuleWithInstance:
		return held.Protocol == uint8(rtproto.Iface)
	case L3mdevRule:
		return held.Protocol == protocolKernel
	case LocalRule, InstanceRuleUnspecified:
	}
	return true
}

func (k *instanceKernel) AddInstanceRule(rule InstanceRule, v6 bool) error {
	family, name := familyOf(v6)
	if v6 && k.v6Absent {
		return fmt.Errorf("add %s: address family not supported", instanceRuleNames[rule])
	}
	if slices.ContainsFunc(k.rules[family], func(r InstalledRule) bool { return isRuleOf(rule, r) }) {
		return nil
	}
	if err := k.write("add", instanceRuleNames[rule], name); err != nil {
		return err
	}
	protocol := uint8(protocolKernel)
	if rule == LocalRuleWithInstance {
		protocol = uint8(rtproto.Iface)
	}
	k.rules[family] = append(k.rules[family], InstalledRule{Rule: rule, Protocol: protocol})
	return nil
}

// DeleteInstanceRule refuses to delete a local rule while the other is not there, and
// deletes at 1001 only the rule of Ze.
func (k *instanceKernel) DeleteInstanceRule(rule InstanceRule, v6 bool) error {
	family, name := familyOf(v6)
	unwanted := func(r InstalledRule) bool { return isRuleOf(rule, r) }
	if !slices.ContainsFunc(k.rules[family], unwanted) {
		return nil
	}
	other := map[InstanceRule]InstanceRule{LocalRule: LocalRuleWithInstance, LocalRuleWithInstance: LocalRule}[rule]
	if other != InstanceRuleUnspecified && !k.holds(family, other) {
		return fmt.Errorf("delete %s %s: it is the only rule of the local table", instanceRuleNames[rule], name)
	}
	err := k.write("del", instanceRuleNames[rule], name)
	if err == nil || k.partial {
		k.rules[family] = slices.DeleteFunc(k.rules[family], unwanted)
	}
	if !k.holds(family, LocalRule) && !k.holds(family, LocalRuleWithInstance) {
		k.t.Errorf("no rule of the local table for %s after %v", name, k.log)
	}
	return err
}

func (k *instanceKernel) AddRouteInTable(_, _, _ string, _ int, _ rtproto.Proto, _ uint32) error {
	return nil
}

func (k *instanceKernel) RemoveRouteInTable(_, _, _ string, _ int, _ rtproto.Proto, _ uint32) error {
	return nil
}

func (k *instanceKernel) ListRoutesInTable(_, _ string, _ uint32) ([]RouteInfo, error) {
	return nil, nil
}

// Emit is the sysctl plugin: it writes while the event is delivered. A failure stands for
// a bus that refuses the event.
func (k *instanceKernel) Emit(_, event string, payload any) (int, error) {
	text, isText := payload.(string)
	if !isText {
		k.t.Fatalf("payload of %s is %T", event, payload)
	}
	var fields map[string]string
	if err := json.Unmarshal([]byte(text), &fields); err != nil {
		k.t.Fatal(err)
	}
	switch event {
	case sysctlevents.EventDefault:
		if err := k.write("sysctl", fields["key"], fields["value"]); err != nil {
			return 0, err
		}
		// The plugin writes no default that it holds already.
		if !k.sysctlRefused && !k.asked[fields["key"]] {
			k.sysctls[fields["key"]] = fields["value"]
		}
		k.asked[fields["key"]] = true
	case sysctlevents.EventClearSourceDefaults:
		if err := k.write("sysctl clear", fields["source"]); err != nil {
			return 0, err
		}
		for key := range k.sysctls {
			if fields["source"] == instanceSocketSource(key) {
				k.sysctls[key] = "1"
				delete(k.asked, key)
			}
		}
	default:
		k.t.Fatalf("unexpected event %s", event)
	}
	return 0, nil
}

func (k *instanceKernel) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

// snapshot is what the kernel holds, without the indexes, which a device made again changes.
func (k *instanceKernel) snapshot() string {
	names := map[int]string{0: "-"}
	for name := range k.ifaces {
		names[k.ifaces[name].index] = name
	}
	var lines []string
	for name, link := range k.ifaces {
		lines = append(lines, fmt.Sprintf("link %s %s table %d alias %q in %s", name, link.state, k.tables[name], link.alias, names[link.masterIndex]))
	}
	for key := range k.defaults {
		lines = append(lines, "default "+key)
	}
	for i := range k.rules {
		for _, rule := range k.rules[i] {
			lines = append(lines, fmt.Sprintf("rule %d %s %d", i, instanceRuleNames[rule.Rule], rule.Protocol))
		}
	}
	for key, value := range k.sysctls {
		lines = append(lines, key+"="+value)
	}
	slices.Sort(lines)
	return strings.Join(append(lines, fmt.Sprintf("held %v", instanceSocketsHeld.Load())), "\n")
}

// askingCreator answers what CreatorIn was given.
type askingCreator struct {
	DeviceCreator
	instanceOf func(string) string
}

var (
	_ InstanceBackend = (*instanceKernel)(nil)
	_ Backend         = (*instanceKernel)(nil)
)

// instancesConfig is a config with eth0, its VLAN 100 and dum0, and the given instances.
func instancesConfig(t *testing.T, instances ...networkinstance.Instance) *ifaceConfig {
	t.Helper()
	registry, err := networkinstance.NewRegistry(instances)
	if err != nil {
		t.Fatal(err)
	}
	return &ifaceConfig{
		Ethernet:  []ifaceEntry{{Name: "eth0", Units: []unitEntry{{Label: "100", VLANID: 100}}}},
		Dummy:     []ifaceEntry{{Name: "dum0"}},
		Instances: registry,
	}
}

func instance(name string, table uint32, interfaces ...string) networkinstance.Instance {
	return networkinstance.Instance{Name: name, TableID: table, Interfaces: interfaces}
}

func instanceLinks() []fakeIface {
	return []fakeIface{
		{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp},
		{name: "eth0.100", linkType: "vlan", index: 3, parentIndex: 2, state: LinkStateUp},
		{name: "dum0", linkType: "dummy", index: 4, state: LinkStateUp},
	}
}

// place runs placeInterfaces and fails the test on an error.
func (k *instanceKernel) place(cfg, previous *ifaceConfig, journal *sdk.Journal) []unplacedMember {
	k.t.Helper()
	unplaced, err := placeInterfaces(cfg, previous, k, journal)
	if err != nil {
		k.t.Fatalf("placeInterfaces: %v\nwrites: %v", err, k.log)
	}
	return unplaced
}

func checkInstanceLog(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("writes:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// instanceStep is one change of the instances, from a kernel that start answers.
type instanceStep struct {
	name  string
	start func(t *testing.T) (k *instanceKernel, cfg, previous *ifaceConfig)
	want  []string
}

// placed answers a kernel that placeInterfaces brought to previous, and cfg after it.
func placed(previous, cfg func(t *testing.T) *ifaceConfig) func(*testing.T) (*instanceKernel, *ifaceConfig, *ifaceConfig) {
	return func(t *testing.T) (*instanceKernel, *ifaceConfig, *ifaceConfig) {
		k := newInstanceKernel(t, instanceLinks()...)
		before := previous(t)
		k.place(before, nil, nil)
		k.log = nil
		return k, cfg(t), before
	}
}

func withInstances(instances ...networkinstance.Instance) func(t *testing.T) *ifaceConfig {
	return func(t *testing.T) *ifaceConfig { return instancesConfig(t, instances...) }
}

func instanceSteps() []instanceStep {
	red, blue := instance("red", 1001, "eth0", "dum0"), instance("blue", 1002, "eth0.100")
	return []instanceStep{
		{
			name: "first instances", start: placed(withInstances(), withInstances(red, blue)),
			want: []string{
				"sysctl net.ipv4.raw_l3mdev_accept 0",
				"sysctl net.ipv4.tcp_l3mdev_accept 0",
				"sysctl net.ipv4.udp_l3mdev_accept 0",
				"add local@1001 v4", "add local@1001 v6",
				"del local@0 v4", "del local@0 v6",
				"create blue 1002 ze:owned:instance", "create red 1001 ze:owned:instance",
				"default 1002 v4", "default 1002 v6", "up blue",
				"default 1001 v4", "default 1001 v6", "up red",
				"join dum0 red", "join eth0 red", "join eth0.100 blue",
			},
		},
		{
			name: "last instances", start: placed(withInstances(red, blue), withInstances()),
			want: []string{
				"add local@0 v4", "add local@0 v6",
				"leave eth0.100", "leave eth0", "leave dum0",
				"down blue", "undefault 1002 v4", "undefault 1002 v6", "delete blue",
				"down red", "undefault 1001 v4", "undefault 1001 v6", "delete red",
				"del l3mdev@1000 v4", "del l3mdev@1000 v6",
				"del local@1001 v4", "del local@1001 v6",
				"sysctl clear interface-network-instance:net.ipv4.raw_l3mdev_accept",
				"sysctl clear interface-network-instance:net.ipv4.tcp_l3mdev_accept",
				"sysctl clear interface-network-instance:net.ipv4.udp_l3mdev_accept",
			},
		},
		{
			name: "another table", start: placed(withInstances(red, blue), withInstances(instance("red", 1003, "eth0", "dum0"), blue)),
			want: []string{
				"down eth0", "down dum0", "leave eth0", "leave dum0",
				"down red", "undefault 1001 v4", "undefault 1001 v6", "delete red",
				"create red 1003 ze:owned:instance", "default 1003 v4", "default 1003 v6", "up red",
				"join dum0 red", "join eth0 red", "up dum0", "up eth0",
			},
		},
		{
			name: "another name", start: placed(withInstances(blue), withInstances(instance("green", 1002, "eth0.100"))),
			want: []string{
				"down eth0.100", "leave eth0.100",
				"down blue", "undefault 1002 v4", "undefault 1002 v6", "delete blue",
				"create green 1002 ze:owned:instance", "default 1002 v4", "default 1002 v6", "up green",
				"join eth0.100 green", "up eth0.100",
			},
		},
		{
			name: "two tables exchanged",
			start: placed(withInstances(instance("red", 1001, "eth0"), blue),
				withInstances(instance("red", 1002, "eth0"), instance("blue", 1001, "eth0.100"))),
			want: []string{
				"down eth0.100", "down eth0", "leave eth0.100", "leave eth0",
				"down blue", "undefault 1002 v4", "undefault 1002 v6", "delete blue",
				"down red", "undefault 1001 v4", "undefault 1001 v6", "delete red",
				"create blue 1001 ze:owned:instance", "create red 1002 ze:owned:instance",
				"default 1001 v4", "default 1001 v6", "up blue",
				"default 1002 v4", "default 1002 v6", "up red",
				"join eth0 red", "join eth0.100 blue", "up eth0", "up eth0.100",
			},
		},
		{
			name:  "one member moves and one leaves",
			start: placed(withInstances(red, blue), withInstances(instance("red", 1001, "eth0.100"), instance("blue", 1002, "eth0"))),
			want: []string{
				"down eth0.100", "down eth0", "leave eth0.100", "leave eth0", "leave dum0",
				"join eth0 blue", "join eth0.100 red", "up eth0", "up eth0.100",
			},
		},
		{
			name:  "a VLAN moves and its parent leaves",
			start: placed(withInstances(instance("red", 1001, "eth0", "eth0.100")), withInstances(blue)),
			want: []string{
				"down eth0.100", "down eth0", "leave eth0.100", "leave eth0",
				"down red", "undefault 1001 v4", "undefault 1001 v6", "delete red",
				"create blue 1002 ze:owned:instance", "default 1002 v4", "default 1002 v6", "up blue",
				"join eth0.100 blue", "up eth0", "up eth0.100",
			},
		},
		{
			name:  "a VLAN moves and its parent joins",
			start: placed(withInstances(blue), withInstances(instance("red", 1001, "eth0"), instance("green", 1003, "eth0.100"))),
			want: []string{
				"down eth0.100", "down eth0", "leave eth0.100",
				"down blue", "undefault 1002 v4", "undefault 1002 v6", "delete blue",
				"create green 1003 ze:owned:instance", "create red 1001 ze:owned:instance",
				"default 1003 v4", "default 1003 v6", "up green",
				"default 1001 v4", "default 1001 v6", "up red",
				"join eth0 red", "join eth0.100 green", "up eth0", "up eth0.100",
			},
		},
		{
			name: "adopted device",
			start: func(t *testing.T) (*instanceKernel, *ifaceConfig, *ifaceConfig) {
				k := newInstanceKernel(t, instanceLinks()...)
				k.addVRF("red", 1001, "", LinkStateDown)
				return k, instancesConfig(t, instance("red", 1001, "dum0")), nil
			},
			want: []string{
				"sysctl net.ipv4.raw_l3mdev_accept 0",
				"sysctl net.ipv4.tcp_l3mdev_accept 0",
				"sysctl net.ipv4.udp_l3mdev_accept 0",
				"add local@1001 v4", "add local@1001 v6",
				"del local@0 v4", "del local@0 v6",
				`mark red "ze:owned:instance"`,
				"add l3mdev@1000 v4", "add l3mdev@1000 v6",
				"default 1001 v4", "default 1001 v6", "up red",
				"join dum0 red",
			},
		},
	}
}

// VALIDATES: the order of the kernel writes for each change of the instances, that a
// second run writes nothing, and that the journal of the caller undoes all of it.
// PREVENTS: a VRF device before the socket values, a device up before its default route,
// a member up while it is between two instances, and a table that two devices ask for.
//
// MUTATION: swap two calls of instancePlacer.run, or drop lower or raiseMembers, and the
// order differs. Drop the applyBackendStep at the end of placeInterfaces, and the state
// after Rollback differs. Lower only the devices of between in planMoves, and the two steps
// in which a VLAN moves with its parent have eth0.100 up in the default instance.
func TestInstanceStepsOrderAndUndo(t *testing.T) {
	inBothKernels(t, func(t *testing.T, step instanceStep, deferred bool) {
		t.Run("order", func(t *testing.T) {
			k, cfg, previous := step.start(t)
			k.deferred = deferred
			k.guard(cfg)
			before := k.snapshot()
			journal := sdk.NewJournal()
			if unplaced := k.place(cfg, previous, journal); len(unplaced) != 0 {
				t.Errorf("left out %+v", unplaced)
			}
			checkInstanceLog(t, k.log, step.want)

			k.log = nil
			k.place(cfg, cfg, nil)
			checkInstanceLog(t, k.log, nil)

			if journal.Len() != 1 {
				t.Errorf("the journal of the caller has %d entries, want 1", journal.Len())
			}
			if errs := journal.Rollback(); len(errs) != 0 {
				t.Errorf("rollback: %v", errs)
			}
			k.flush()
			if after := k.snapshot(); after != before {
				t.Errorf("after the rollback:\n%s\nwant:\n%s", after, before)
			}
		})
	})
}

// inBothKernels runs test for each step, with a kernel whose VLANs follow their parent at
// once, and with one that does it later.
func inBothKernels(t *testing.T, test func(t *testing.T, step instanceStep, deferred bool)) {
	t.Helper()
	for _, step := range instanceSteps() {
		for _, deferred := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/deferred=%v", step.name, deferred), func(t *testing.T) { test(t, step, deferred) })
		}
	}
}

// VALIDATES: a failure of any one write brings the kernel back to where it was, also when
// a delete of a rule fails after it deleted one.
// PREVENTS: an apply that failed and left a part behind, which the engine does not undo.
//
// MUTATION: replace p.undoAll() by nil in placeInterfaces, or drop the undo of a rule, a
// default route, a mark, a deleted device or a member that left, and the state differs for
// the writes after it. TestInstanceUndoOrder has the undo that no end state shows.
func TestInstanceFailureUndoesEachStep(t *testing.T) {
	inBothKernels(t, func(t *testing.T, step instanceStep, deferred bool) {
		for n := range step.want {
			for _, partial := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/partial=%v", step.want[n], partial), func(t *testing.T) {
					k, cfg, previous := step.start(t)
					k.deferred = deferred
					k.guard(cfg)
					before := k.snapshot()
					k.partial = partial
					k.fail = func(write int, _ string) bool { return write == n+1 }
					journal := sdk.NewJournal()
					_, err := placeInterfaces(cfg, previous, k, journal)
					if !errors.Is(err, errInstanceWrite) {
						t.Fatalf("error = %v, want the injected one", err)
					}
					k.flush()
					if after := k.snapshot(); after != before {
						t.Errorf("after the failure:\n%s\nwant:\n%s\nwrites: %v", after, before, k.log)
					}
					if journal.Len() != 0 {
						t.Errorf("the journal of the caller has %d entries after a failure, want 0", journal.Len())
					}
				})
			}
		}
	})
}

// VALIDATES: an undo of which one write fails each time leaves no device that moves between
// two instances up in the default one, or in a table with no unreachable default route. The
// guard of instanceKernel looks after each change.
// PREVENTS: a failed undo that lets the next one open the hole, because the journal goes on.
//
// MUTATION: set the device up in raiseAtHome with no question, drop the call of lowerBefore
// in the undo of a join, or answer nil from requireEmpty. Drop the default routes or the
// question for the table in reopenDevice.
func TestInstanceUndoThatFails(t *testing.T) {
	inBothKernels(t, func(t *testing.T, step instanceStep, deferred bool) {
		// first is the write that fails, and len(step.want) a rollback after success. again
		// fails each time in the undo. The answer is the writes of the undo.
		run := func(first int, again string) []string {
			k, cfg, previous := step.start(t)
			k.deferred = deferred
			k.guard(cfg)
			undoing := false
			k.fail = func(write int, what string) bool {
				if write == first+1 {
					undoing = true
					return true
				}
				return undoing && what == again
			}
			journal := sdk.NewJournal()
			_, err := placeInterfaces(cfg, previous, k, journal)
			if first < len(step.want) {
				if !errors.Is(err, errInstanceWrite) {
					t.Fatalf("error = %v, want the injected one", err)
				}
				k.flush()
				return k.log[first+1:]
			}
			if err != nil {
				t.Fatal(err)
			}
			k.fail = func(_ int, what string) bool { return what == again }
			journal.Rollback()
			k.flush()
			return k.log[first:]
		}
		for first := range len(step.want) + 1 {
			undo := slices.Clone(run(first, ""))
			slices.Sort(undo)
			for _, again := range slices.Compact(undo) {
				run(first, again)
			}
		}
	})
}

// VALIDATES: a VLAN that was down is down after the run, after its undo and after a failure
// of any write, although the kernel sets it up with its parent.
// PREVENTS: a VLAN that the operator set down and that carries packets after a commit about
// its parent.
//
// MUTATION: drop quietVLANs at the end of raiseMembers or its undo in releaseMembers. Drop
// SetAdminUp in quietVLAN, and the kernel that defers sets it up afterwards.
func TestInstanceVLANStaysDown(t *testing.T) {
	links := func() []fakeIface {
		links := instanceLinks()
		links[1].state = LinkStateDown
		return links
	}
	red := instance("red", 1001, "eth0")
	for _, tc := range []struct {
		name          string
		previous, cfg func(t *testing.T) *ifaceConfig
	}{
		{"its parent joins", withInstances(), withInstances(red)},
		{"its parent leaves", withInstances(red), withInstances()},
		{"the table of its parent changes", withInstances(red), withInstances(instance("red", 1003, "eth0"))},
		{"it moves and its parent leaves", withInstances(instance("red", 1001, "eth0", "eth0.100")), withInstances(instance("blue", 1002, "eth0.100"))},
	} {
		for _, deferred := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/deferred=%v", tc.name, deferred), func(t *testing.T) {
				// run fails at the write failing, or at none for 0, and answers the count of writes.
				run := func(failing int) int {
					k := newInstanceKernel(t, links()...)
					k.deferred = deferred
					previous, cfg := tc.previous(t), tc.cfg(t)
					k.place(previous, nil, nil)
					k.flush()
					if state := k.ifaces["eth0.100"].state; state != LinkStateDown {
						t.Fatalf("the VLAN is %s before the change", state)
					}
					k.guard(cfg)
					before := k.snapshot()
					k.log = nil
					k.fail = func(write int, _ string) bool { return write == failing }
					journal := sdk.NewJournal()
					_, err := placeInterfaces(cfg, previous, k, journal)
					count := len(k.log)
					k.flush()
					if failing == 0 {
						if err != nil {
							t.Fatal(err)
						}
						if state := k.ifaces["eth0.100"].state; state != LinkStateDown {
							t.Errorf("the VLAN is %s after the change", state)
						}
						if errs := journal.Rollback(); len(errs) != 0 {
							t.Errorf("rollback: %v", errs)
						}
						k.flush()
					} else if !errors.Is(err, errInstanceWrite) {
						t.Fatalf("error = %v, want the injected one", err)
					}
					if after := k.snapshot(); after != before {
						t.Errorf("failure at %d: after the undo:\n%s\nwant:\n%s\nwrites: %v", failing, after, before, k.log)
					}
					return count
				}
				for failing := range run(0) {
					run(failing + 1)
				}
			})
		}
	}
}

// VALIDATES: an unreachable default route that an adopted device had stays when the run is
// undone, and Ze does not write it again.
// PREVENTS: a failed commit that takes the route of an operator away.
//
// MUTATION: drop the test of held in openDevice, and the undo deletes the route.
func TestInstanceUndoKeepsTheDefaultRoute(t *testing.T) {
	k := newInstanceKernel(t, instanceLinks()...)
	k.addVRF("red", 1001, "", LinkStateUp)
	k.defaults[defaultKey(1001, false)] = true
	before := k.snapshot()
	k.fail = func(_ int, write string) bool { return write == "join dum0 red" }
	if _, err := placeInterfaces(instancesConfig(t, instance("red", 1001, "dum0")), nil, k, nil); !errors.Is(err, errInstanceWrite) {
		t.Fatalf("error = %v, want the injected one", err)
	}
	if after := k.snapshot(); after != before {
		t.Errorf("after the failure:\n%s\nwant:\n%s", after, before)
	}
}

// VALIDATES: a VRF device of somebody else with the table of an instance is refused before
// the first write, by its name. One of Ze that no instance has any more is deleted instead.
// PREVENTS: the interfaces of a hand-made device and those of an instance in one table.
//
// MUTATION: drop the loop over wanted at the end of plan. Drop upUnder from deleteFix, and eth8
// would run in the default instance once the operator typed the command.
func TestInstanceTableOfAForeignDevice(t *testing.T) {
	red := instance("red", 1001, "dum0")
	for _, alias := range []string{"", "customer"} {
		k := newInstanceKernel(t, instanceLinks()...)
		k.addVRF("cust", 1001, alias, LinkStateUp)
		_, err := placeInterfaces(instancesConfig(t, red), nil, k, nil)
		var refusal *opererr.Error
		if !errors.As(err, &refusal) {
			t.Fatalf("alias %q: error = %v, want one for the operator", alias, err)
		}
		if !strings.Contains(refusal.Problem(), "network instance red: the VRF device cust has its table 1001") {
			t.Errorf("problem = %q", refusal.Problem())
		}
		if refusal.Fix() != "ip link delete cust" {
			t.Errorf("fix = %q", refusal.Fix())
		}
		checkInstanceLog(t, k.log, nil)
	}
	k := newInstanceKernel(t, instanceLinks()...)
	k.addVRF("cust", 1001, "", LinkStateUp)
	k.ifaces["eth8"] = fakeIface{name: "eth8", linkType: zeTypeEthernet, index: 60, masterIndex: k.ifaces["cust"].index, state: LinkStateUp}
	_, err := placeInterfaces(instancesConfig(t, red), nil, k, nil)
	var refusal *opererr.Error
	if want := "ip link set dev eth8 down && ip link delete cust"; !errors.As(err, &refusal) || refusal.Fix() != want {
		t.Errorf("error = %v, want the command %q", err, want)
	}

	k = newInstanceKernel(t, instanceLinks()...)
	k.addVRF("old", 1001, instanceAlias, LinkStateUp)
	k.place(instancesConfig(t, red), nil, nil)
	if _, there := k.tables["old"]; there || k.tables["red"] != 1001 {
		t.Errorf("VRF devices = %v, want only red with table 1001", k.tables)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-24 -- with ipv6.disable=1 a start with no
// instance raises no warning, and an instance comes and goes with IPv4 only.
//
// MUTATION: drop the test of ErrAddressFamilyAbsent in readInstanceState, and the start
// warns. Use instanceRuleFamilies in place of families in any step, and the fake refuses it.
func TestInstanceWithoutIPv6(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	k := newInstanceKernel(t, instanceLinks()...)
	k.v6Absent = true
	k.rules[1] = nil
	k.l3mdevAdded = true // So Ze adds the rule, which the kernel does only once.
	none, red := instancesConfig(t), instancesConfig(t, instance("red", 1001, "dum0"))
	k.place(none, nil, nil)
	if raised := report.Warnings(); len(raised) != 0 {
		t.Errorf("warnings = %+v, want none", raised)
	}
	checkInstanceLog(t, k.log, nil)
	before := k.snapshot()

	k.place(red, none, nil)
	if !k.holds(0, L3mdevRule) || !k.defaults[defaultKey(1001, false)] {
		t.Error("the instance lacks its IPv4 rule or its IPv4 default route")
	}
	k.place(none, red, nil)
	if after := k.snapshot(); after != before {
		t.Errorf("after the last instance:\n%s\nwant:\n%s", after, before)
	}
}

// VALIDATES: an l3mdev rule of another program is no rule of Ze: an instance gets one of its
// own beside it, and the foreign one stays when the last instance goes.
// PREVENTS: an instance with no l3mdev rule once the other program takes its rule away.
//
// MUTATION: answer true for L3mdevRule in countsForZe, and Ze adds none.
func TestForeignL3mdevRule(t *testing.T) {
	k := newInstanceKernel(t, instanceLinks()...)
	foreign := InstalledRule{Rule: L3mdevRule, Protocol: protocolForeign}
	own := InstalledRule{Rule: L3mdevRule, Protocol: protocolKernel}
	k.l3mdevAdded = true
	for i := range k.rules {
		k.rules[i] = append(k.rules[i], foreign)
	}
	none, red := instancesConfig(t), instancesConfig(t, instance("red", 1001, "dum0"))
	k.place(red, nil, nil)
	for family := range k.rules {
		if !slices.Contains(k.rules[family], own) {
			t.Errorf("family %d has no l3mdev rule of Ze: %+v", family, k.rules[family])
		}
	}
	k.place(none, red, nil)
	for family := range k.rules {
		if slices.Contains(k.rules[family], own) || !slices.Contains(k.rules[family], foreign) {
			t.Errorf("family %d after the last instance: %+v, want the foreign rule alone", family, k.rules[family])
		}
	}
}

// VALIDATES: the undo sets a member down before it takes it out, and up only after it is
// back in its old instance, whose device has its default routes by then.
// PREVENTS: a member that runs in the default instance during an undo.
//
// MUTATION: drop the undo of raiseMembers and that of lowerBefore, and the first line goes.
// The end state is the same, so only this order shows it.
func TestInstanceUndoOrder(t *testing.T) {
	blue := instance("blue", 1002, "eth0.100")
	k, cfg, previous := placed(withInstances(blue), withInstances(instance("green", 1002, "eth0.100")))(t)
	journal := sdk.NewJournal()
	k.place(cfg, previous, journal)
	k.log = nil
	if errs := journal.Rollback(); len(errs) != 0 {
		t.Fatalf("rollback: %v", errs)
	}
	checkInstanceLog(t, k.log, []string{
		"down eth0.100", "leave eth0.100",
		"down green", "undefault 1002 v6", "undefault 1002 v4", "delete green",
		"create blue 1002 ze:owned:instance", "default 1002 v6", "default 1002 v4", "up blue",
		"join eth0.100 blue", "up eth0.100",
	})
}

// VALIDATES: a rule of the local table is there for both families whatever two writes
// fail, the second one in the undo of the first.
// PREVENTS: a router that no longer reaches its own addresses. instanceKernel fails the
// test at the write that takes the last one away.
//
// MUTATION: drop the AddInstanceRule of dropLocalRule. The fake then refuses the delete in
// an undo whose add failed, and the undo reports a second error that this test counts.
func TestLocalRuleMovesInOneStep(t *testing.T) {
	for _, step := range instanceSteps()[:2] {
		for first := range step.want {
			for second := first + 1; second < first+1+len(step.want); second++ {
				k, cfg, previous := step.start(t)
				k.fail = func(write int, _ string) bool { return write == first+1 || write == second+1 }
				if _, err := placeInterfaces(cfg, previous, k, nil); err == nil {
					t.Fatalf("%s: no error for a failure at write %d", step.name, first+1)
				} else if strings.Contains(err.Error(), "only rule of the local table") {
					t.Errorf("%s: failures at %d and %d: the undo asks for the delete of the last local rule: %v", step.name, first+1, second+1, err)
				}
				for family := range k.rules {
					if !k.holds(family, LocalRule) && !k.holds(family, LocalRuleWithInstance) {
						t.Errorf("%s: failures at %d and %d leave family %d with no local rule", step.name, first+1, second+1, family)
					}
				}
			}
		}
	}
}

// VALIDATES: the l3mdev rules are there for the instance that comes after the last one
// went, although the kernel adds them only once. They stay while another VRF device is
// there that is not Ze's.
//
// MUTATION: drop the AddInstanceRule(L3mdevRule) of makeDevices, and the second part
// fails. Drop the comparison of the devices in closeInstances, and the last part fails.
func TestL3mdevRuleReturns(t *testing.T) {
	k := newInstanceKernel(t, instanceLinks()...)
	none, red := instancesConfig(t), instancesConfig(t, instance("red", 1001, "dum0"))
	k.place(red, nil, nil)
	k.place(none, red, nil)
	if k.holds(0, L3mdevRule) || k.holds(1, L3mdevRule) {
		t.Fatal("an l3mdev rule is there after the last instance went")
	}
	k.place(red, none, nil)
	if !k.holds(0, L3mdevRule) || !k.holds(1, L3mdevRule) {
		t.Error("the second first instance has no l3mdev rule")
	}

	k.addVRF("hand", 77, "", LinkStateUp)
	k.place(none, red, nil)
	if !k.holds(0, L3mdevRule) || !k.holds(1, L3mdevRule) {
		t.Error("the VRF device of an operator lost its l3mdev rule")
	}
}

// VALIDATES: which device with the name of an instance Ze takes over, and that a refusal
// names it and writes nothing.
// PREVENTS: Ze deleting or using a device that somebody else made.
//
// MUTATION: turn the default case of plan into an adoption, or drop the check of links for
// a name that is no VRF device, and a refusal goes away.
func TestInstanceDeviceAdoption(t *testing.T) {
	tests := []struct {
		name  string
		found func(k *instanceKernel)
		held  string // a part of the refusal; empty when the device is taken over
	}{
		{"right table and no alias", func(k *instanceKernel) { k.addVRF("red", 1001, "", LinkStateUp) }, ""},
		{"right table and the mark", func(k *instanceKernel) { k.addVRF("red", 1001, instanceAlias, LinkStateUp) }, ""},
		{"another table and the mark", func(k *instanceKernel) { k.addVRF("red", 1009, instanceAlias, LinkStateUp) }, ""},
		{"another table and no alias", func(k *instanceKernel) { k.addVRF("red", 1009, "", LinkStateUp) }, "table 1009 and no alias"},
		{"the alias of somebody", func(k *instanceKernel) { k.addVRF("red", 1001, "customer", LinkStateUp) }, `the alias "customer"`},
		{"another kind", func(k *instanceKernel) {
			k.ifaces["red"] = fakeIface{name: "red", linkType: "dummy", index: 50}
		}, "a device of type dummy"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k := newInstanceKernel(t, instanceLinks()...)
			tt.found(k)
			_, err := placeInterfaces(instancesConfig(t, instance("red", 1001, "dum0")), nil, k, nil)
			if tt.held == "" {
				if err != nil {
					t.Fatal(err)
				}
				if got := k.ifaces["red"]; got.alias != instanceAlias || k.tables["red"] != 1001 {
					t.Errorf("device = %+v with table %d", got, k.tables["red"])
				}
				return
			}
			var refusal *opererr.Error
			if !errors.As(err, &refusal) {
				t.Fatalf("error = %v, want one for the operator", err)
			}
			if !strings.Contains(refusal.Problem(), tt.held) {
				t.Errorf("problem = %q, want it to say %q", refusal.Problem(), tt.held)
			}
			if refusal.Fix() != "ip link delete red" {
				t.Errorf("fix = %q", refusal.Fix())
			}
			checkInstanceLog(t, k.log, nil)
		})
	}
}

// VALIDATES: a start deletes what a crash left of an instance that is no longer in the
// config, and leaves the VRF device, the member and the rule of somebody else. With an
// instance, Ze puts its own local rule at 1001 beside the one of somebody else.
// PREVENTS: a router with no rule of the local table once the other program takes its
// rule away.
//
// MUTATION: count every rule at 1001 in readInstanceState, and the start with only a
// foreign rule writes, and the one with an instance adds no rule of Ze. Drop the isInstanceOfZe test of releaseMembers or of plan,
// and the device or the member of the operator changes.
func TestInstanceLeftoversAtStart(t *testing.T) {
	foreign := func(k *instanceKernel) {
		k.addVRF("hand", 77, "", LinkStateUp)
		dummy := k.ifaces["dum0"]
		dummy.masterIndex = k.ifaces["hand"].index
		k.ifaces["dum0"] = dummy
		for i := range k.rules {
			k.rules[i] = append(k.rules[i], InstalledRule{Rule: LocalRuleWithInstance, Protocol: protocolForeign})
		}
	}
	t.Run("nothing of Ze", func(t *testing.T) {
		k := newInstanceKernel(t, instanceLinks()...)
		foreign(k)
		k.place(instancesConfig(t), nil, nil)
		checkInstanceLog(t, k.log, nil)
	})
	t.Run("an instance of Ze", func(t *testing.T) {
		k := newInstanceKernel(t, instanceLinks()...)
		k.place(instancesConfig(t, instance("red", 1001, "eth0")), nil, nil)
		instanceSocketsHeld.Store(false) // Another process holds nothing.
		foreign(k)
		k.log = nil
		k.place(instancesConfig(t), nil, nil)
		checkInstanceLog(t, k.log, []string{
			"add local@0 v4", "add local@0 v6", "leave eth0",
			"down red", "undefault 1001 v4", "undefault 1001 v6", "delete red",
			"del local@1001 v4", "del local@1001 v6",
		})
		if !k.holds(0, LocalRuleWithInstance) || !k.holds(1, LocalRuleWithInstance) {
			t.Error("the rule of somebody else at 1001 went")
		}
		if k.ifaces["dum0"].masterIndex != k.ifaces["hand"].index {
			t.Error("the member of the operator's VRF device left it")
		}
	})
	t.Run("an instance beside the rule of somebody else", func(t *testing.T) {
		k := newInstanceKernel(t, instanceLinks()...)
		foreign(k)
		k.place(instancesConfig(t, instance("red", 1001, "eth0")), nil, nil)
		for family := range k.rules {
			own := InstalledRule{Rule: LocalRuleWithInstance, Protocol: uint8(rtproto.Iface)}
			if !slices.Contains(k.rules[family], own) {
				t.Errorf("family %d has no local rule of Ze at 1001: %+v", family, k.rules[family])
			}
			if k.holds(family, LocalRule) {
				t.Errorf("family %d still has the local rule at 0", family)
			}
		}
	})
	t.Run("only the rule of Ze", func(t *testing.T) {
		k := newInstanceKernel(t, instanceLinks()...)
		for i := range k.rules {
			k.rules[i] = []InstalledRule{{Rule: LocalRuleWithInstance, Protocol: uint8(rtproto.Iface)}}
		}
		k.place(instancesConfig(t), nil, nil)
		checkInstanceLog(t, k.log, []string{
			"add local@0 v4", "add local@0 v6", "del local@1001 v4", "del local@1001 v6",
		})
	})
}

// VALIDATES: a member with no device is answered with its reason, the rest of the instance
// is made, and only one that no apply can make is no failure.
// PREVENTS: a missing network card that refuses the whole config, and a member that stays
// in the default instance in silence.
//
// MUTATION: drop leaveOut of joinMembers for the port, or the Created test of absent, and
// the list differs. Drop the Disabled test, and dum2 is in it.
func TestInstanceMemberLeftOut(t *testing.T) {
	links := append(instanceLinks(),
		fakeIface{name: "br0", linkType: "bridge", index: 20, state: LinkStateUp},
		fakeIface{name: "eth2", linkType: zeTypeEthernet, index: 21, masterIndex: 20, state: LinkStateUp})
	k := newInstanceKernel(t, links...)
	cfg := instancesConfig(t, instance("red", 1001, "dum0", "dum1", "dum2", "eth1", "eth1.7", "eth2", "ppp0"))
	cfg.Ethernet = append(cfg.Ethernet,
		ifaceEntry{Name: "eth1", Units: []unitEntry{{Label: "7", VLANID: 7}}}, ifaceEntry{Name: "eth2"})
	cfg.Dummy = append(cfg.Dummy, ifaceEntry{Name: "dum1"}, ifaceEntry{Name: "dum2", Disable: true})
	cfg.PPPoEClient = []pppoeClientEntry{{Name: "ppp0", SourceInterface: "eth0"}}

	got := map[string]unplacedReason{}
	for _, member := range k.place(cfg, nil, nil) {
		if member.Instance != "red" {
			t.Errorf("%s is said to be of instance %q", member.Name, member.Instance)
		}
		got[member.Name] = member.Reason
		if err := member.refusal(); (err == nil) != (member.Reason == unplacedOwed) {
			t.Errorf("refusal of %s = %v", member.Name, err)
		}
	}
	want := map[string]unplacedReason{
		"dum1": unplacedUncreated, "eth1": unplacedOwed, "eth1.7": unplacedOwed, "eth2": unplacedPort, "ppp0": unplacedOwed,
	}
	if !maps.Equal(got, want) {
		t.Errorf("left out %v, want %v", got, want)
	}
	if k.ifaces["dum0"].masterIndex != k.ifaces["red"].index {
		t.Error("the member that has a device is not in its instance")
	}
}

// VALIDATES: a device that goes away during the run is no failure.
//
// MUTATION: make unlessAbsent answer err, and the change fails.
func TestInstanceMemberGoesDuringTheRun(t *testing.T) {
	red := instance("red", 1001, "eth0", "dum0")
	k, cfg, previous := placed(withInstances(red), withInstances(instance("red", 1003, "eth0", "dum0")))(t)
	k.fail = func(_ int, write string) bool {
		if write == "down dum0" {
			delete(k.ifaces, "dum0")
			return true
		}
		return false
	}
	unplaced := k.place(cfg, previous, nil)
	if len(unplaced) != 1 || unplaced[0].Name != "dum0" || unplaced[0].Reason != unplacedUncreated {
		t.Errorf("left out %+v, want dum0", unplaced)
	}
}

// VALIDATES: with no named instance before and after, nothing is read and nothing is
// written, and a start only reads.
//
// MUTATION: drop the first return of placeInterfaces, and reads is not 0.
func TestNoInstanceTouchesNothing(t *testing.T) {
	k := newInstanceKernel(t, instanceLinks()...)
	journal := sdk.NewJournal()
	k.place(instancesConfig(t), instancesConfig(t), journal)
	k.place(&ifaceConfig{}, &ifaceConfig{}, journal)
	if k.reads != 0 {
		t.Errorf("%d reads of the kernel, want 0", k.reads)
	}
	k.place(instancesConfig(t), nil, journal)
	checkInstanceLog(t, k.log, nil)
	if journal.Len() != 0 {
		t.Errorf("the journal has %d entries, want 0", journal.Len())
	}
}

// VALIDATES: a start with no instance goes on when it cannot look for leftovers, and says
// so. A config with an instance fails.
//
// MUTATION: drop reportInstancesUnread, and no warning is raised. Drop the test around it,
// and the start fails.
func TestInstanceStateUnread(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	k := newInstanceKernel(t, instanceLinks()...)
	k.readErr = errInstanceWrite
	k.place(instancesConfig(t), nil, nil)
	raised := slices.ContainsFunc(report.Warnings(), func(issue report.Issue) bool {
		return issue.Code == codeDoctorIfaceStateUnread && issue.Subject == subjectInstancesUnread
	})
	if !raised {
		t.Errorf("no warning among %+v", report.Warnings())
	}
	_, err := placeInterfaces(instancesConfig(t, instance("red", 1001, "dum0")), nil, k, nil)
	if !errors.Is(err, errInstanceWrite) {
		t.Errorf("error = %v, want the failed read", err)
	}
	checkInstanceLog(t, k.log, nil)
}

// VALIDATES: a backend that can hold no instance refuses a config that names one, and
// passes one that does not.
//
// MUTATION: make refuseInstances answer nil, and the first part passes in silence.
func TestInstanceNeedsTheCapability(t *testing.T) {
	plain := &fakeBackend{ifaces: map[string]fakeIface{}}
	cfg := instancesConfig(t, instance("red", 1001, "dum0"))
	_, err := placeInterfaces(cfg, nil, plain, nil)
	var refusal *opererr.Error
	if !errors.As(err, &refusal) || refusal.Fix() != "delete network instance red" {
		t.Errorf("error = %v, want a refusal that names the instance", err)
	}
	if _, err := cfg.instanceCreator(nil, plain); !errors.As(err, &refusal) {
		t.Errorf("creator error = %v, want a refusal", err)
	}
	for _, previous := range []*ifaceConfig{nil, cfg} {
		if _, err := placeInterfaces(instancesConfig(t), previous, plain, nil); err != nil {
			t.Errorf("a config with no instance: %v", err)
		}
	}
}

// VALIDATES: nothing runs after a socket value that does not hold, the message says what,
// why and the fix, and the values are withdrawn.
//
// MUTATION: drop checkInstanceSockets at the end of holdInstanceSockets, and the instance
// is made.
func TestSocketValueThatDoesNotHold(t *testing.T) {
	k := newInstanceKernel(t, instanceLinks()...)
	k.sysctlRefused = true
	_, err := placeInterfaces(instancesConfig(t, instance("red", 1001, "dum0")), nil, k, nil)
	var refusal *opererr.Error
	if !errors.As(err, &refusal) {
		t.Fatalf("error = %v, want one for the operator", err)
	}
	if !strings.Contains(refusal.Problem(), "net.ipv4.raw_l3mdev_accept at 0, and the kernel holds 1") {
		t.Errorf("problem = %q", refusal.Problem())
	}
	if refusal.Why() != instanceSocketWhy {
		t.Errorf("why = %q", refusal.Why())
	}
	if refusal.Fix() != "set sysctl setting net.ipv4.raw_l3mdev_accept value 0" {
		t.Errorf("fix = %q", refusal.Fix())
	}
	checkInstanceLog(t, k.log, []string{
		"sysctl net.ipv4.raw_l3mdev_accept 0", "sysctl net.ipv4.tcp_l3mdev_accept 0", "sysctl net.ipv4.udp_l3mdev_accept 0",
		"sysctl clear interface-network-instance:net.ipv4.raw_l3mdev_accept",
		"sysctl clear interface-network-instance:net.ipv4.tcp_l3mdev_accept",
		"sysctl clear interface-network-instance:net.ipv4.udp_l3mdev_accept",
	})
	if instanceSocketsHeld.Load() {
		t.Error("the values are still said to be held")
	}
}

// VALIDATES: a runtime write that opens a socket value is refused while an instance is
// there, and only then. A value that another program opened is written again, and the
// others are not withdrawn for it.
//
// MUTATION: drop the Load of guardInstanceSocket, and the write with no instance is
// refused. Drop the withdrawal in repairInstanceSockets, and the value stays open. Drop the
// test of the value there, and the log has the two other keys.
func TestSocketValuesGuarded(t *testing.T) {
	const key = "net.ipv4.tcp_l3mdev_accept"
	k := newInstanceKernel(t, instanceLinks()...)
	if err := guardInstanceSocket(key, "1"); err != nil {
		t.Errorf("with no instance: %v", err)
	}
	red := instancesConfig(t, instance("red", 1001, "dum0"))
	k.place(red, nil, nil)
	for _, open := range []string{key, "net/ipv4/tcp_l3mdev_accept"} {
		var refusal *opererr.Error
		if err := guardInstanceSocket(open, "1"); !errors.As(err, &refusal) {
			t.Errorf("%s 1: error = %v, want a refusal", open, err)
		}
	}
	if err := guardInstanceSocket(key, "0"); err != nil {
		t.Errorf("0 is refused: %v", err)
	}
	if err := guardInstanceSocket("net.ipv4.ip_forward", "1"); err != nil {
		t.Errorf("another key is refused: %v", err)
	}

	k.sysctls[key] = "1"
	k.log = nil
	k.place(red, red, nil)
	checkInstanceLog(t, k.log, []string{
		"sysctl clear interface-network-instance:net.ipv4.tcp_l3mdev_accept", "sysctl net.ipv4.tcp_l3mdev_accept 0",
	})

	k.place(instancesConfig(t), red, nil)
	if err := guardInstanceSocket(key, "1"); err != nil {
		t.Errorf("after the last instance: %v", err)
	}
}

// VALIDATES: a repair or a withdrawal of the socket values that fails leaves each of them
// asked for, and the message for a key that cannot be read does not send the operator to
// read it again.
//
// MUTATION: drop the second askInstanceSocket of repairInstanceSockets, or the loop over
// the withdrawn keys in releaseInstanceSockets, and a value is 1. Put `sysctl` and the key
// in the fix of refuseUnreadSocket.
func TestSocketValuesAfterAFailure(t *testing.T) {
	const key = "net.ipv4.tcp_l3mdev_accept"
	red := instancesConfig(t, instance("red", 1001, "dum0"))
	for _, repair := range []bool{false, true} {
		k := newInstanceKernel(t, instanceLinks()...)
		k.place(red, nil, nil)
		k.log = nil
		if repair {
			k.sysctls[key] = "1"
		}
		k.fail = func(write int, _ string) bool { return write == 2 }
		var err error
		if repair {
			_, err = placeInterfaces(red, red, k, nil)
		} else {
			err = releaseInstanceSockets()
		}
		if !errors.Is(err, errInstanceWrite) {
			t.Errorf("error = %v, want the injected one", err)
		}
		for _, held := range instanceSocketKeys {
			if !k.asked[held] || k.sysctls[held] != instanceSocketClosed {
				t.Errorf("%s = %s, asked for: %v, after %v", held, k.sysctls[held], k.asked[held], k.log)
			}
		}
		if !instanceSocketsHeld.Load() {
			t.Error("the values are said not to be held")
		}
	}

	newInstanceKernel(t, instanceLinks()...)
	readInstanceSocket = func(string) (string, error) { return "", errInstanceWrite }
	var refusal *opererr.Error
	if err := holdInstanceSockets(); !errors.As(err, &refusal) || !errors.Is(err, errInstanceWrite) {
		t.Fatalf("error = %v, want one for the operator with the failed read", err)
	}
	if want := "ls -l /proc/sys/net/ipv4/raw_l3mdev_accept; zgrep NET_L3_MASTER_DEV /proc/config.gz"; refusal.Fix() != want {
		t.Errorf("fix = %q, want %q", refusal.Fix(), want)
	}
}

// VALIDATES: the instance of each device is found by its kernel name, for a card bound by
// os-name, its VLAN and each end of a veth, and the creator answers for the config it was
// made from.
//
// MUTATION: use the interface name instead of unitOSName(device, u) in interfaceDevices,
// and lan1.7 has no instance. Drop the peer of a veth, and it counts as not made by Ze.
func TestInstanceMembersByKernelDevice(t *testing.T) {
	k := newInstanceKernel(t, fakeIface{name: "lan1", linkType: zeTypeEthernet, index: 2, state: LinkStateUp})
	cfg := instancesConfig(t, instance("red", 1001, "uplink", "peer0"), instance("blue", 1002, "uplink.7", "veth0"))
	cfg.Ethernet = []ifaceEntry{{Name: "uplink", OSName: "lan1", Units: []unitEntry{{Label: "7", VLANID: 7}}}}
	cfg.Veth = []vethEntry{{ifaceEntry: ifaceEntry{Name: "veth0"}, Peer: "peer0"}}
	infos, err := k.ListInterfaces()
	if err != nil {
		t.Fatal(err)
	}
	devices := cfg.bindDevices(infos)
	want := []instanceMember{
		{Name: "uplink", Device: "lan1", Instance: "red", Table: 1001},
		{Name: "uplink.7", Device: "lan1.7", Instance: "blue", Table: 1002, Created: true},
		{Name: "peer0", Device: "peer0", Instance: "red", Table: 1001, Created: true},
		{Name: "veth0", Device: "veth0", Instance: "blue", Table: 1002, Created: true},
	}
	if got := cfg.instanceMembers(devices); !slices.Equal(got, want) {
		t.Errorf("members = %+v\nwant %+v", got, want)
	}

	creator, err := cfg.instanceCreator(devices, k)
	if err != nil {
		t.Fatal(err)
	}
	asking, placing := creator.(*askingCreator)
	if !placing {
		t.Fatalf("creator is %T, want the one of CreatorIn", creator)
	}
	for device, name := range map[string]string{"lan1.7": "blue", "peer0": "red", "veth0": "blue", "dum0": ""} {
		if got := asking.instanceOf(device); got != name {
			t.Errorf("instance of %s = %q, want %q", device, got, name)
		}
	}
	creator, err = instancesConfig(t).instanceCreator(nil, k)
	if err != nil {
		t.Fatal(err)
	}
	if creator != DeviceCreator(k) {
		t.Errorf("creator with no instance is %T, want the backend itself", creator)
	}
}

// VALIDATES: the `network` section answers its instances, and a delivery without it is
// told apart from one with no instance.
//
// MUTATION: answer true at the end of parseInstances, and the first case fails.
func TestParseInstances(t *testing.T) {
	const interfaceSection = `{"interface": {}}`
	tests := []struct {
		name      string
		sections  []sdk.ConfigSection
		delivered bool
		wantErr   bool
		want      []string
	}{
		{name: "no section", sections: []sdk.ConfigSection{{Root: "interface", Data: interfaceSection}}},
		{name: "empty", sections: []sdk.ConfigSection{{Root: "network", Data: `{}`}}, delivered: true},
		{name: "one", sections: []sdk.ConfigSection{
			{Root: "interface", Data: interfaceSection},
			{Root: "network", Data: `{"network": {"instance": {"red": {"table": "1001", "interface": ["eth0"]}}}}`},
		}, delivered: true, want: []string{"red"}},
		{name: "malformed", sections: []sdk.ConfigSection{{Root: "network", Data: `{`}}, delivered: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instances, delivered, err := parseInstances(tt.sections)
			if delivered != tt.delivered || (err != nil) != tt.wantErr {
				t.Fatalf("delivered = %v, error = %v", delivered, err)
			}
			var names []string
			for _, named := range instances.Named() {
				names = append(names, named.Name)
			}
			slices.SortFunc(names, cmp.Compare[string])
			if !slices.Equal(names, tt.want) {
				t.Errorf("instances = %v, want %v", names, tt.want)
			}
		})
	}
}
