//go:build linux

// Design: docs/architecture/iface/management.md -- the kernel is brought to the network instances of a config
// Related: instance_moves_linux_test.go -- linkWatch, and the placement of a VLAN alone
// Related: instance_undo_test.go -- the same commits on a fake kernel, with each failure

package iface

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	kernelCard = "zelc0"
	kernelVLAN = "zelc0.100"

	// kernelRoot is a card with a VLAN, each with an address of both families.
	kernelRoot = `{"interface":{"backend":"kernel","ethernet":{"zelc0":{"unit":{` +
		`"default":{"ipv4":{"address":"10.1.0.1/24"},"ipv6":{"address":"2001:db8:1::1/64"}},` +
		`"100":{"vlan-id":"100","ipv4":{"address":"10.2.0.1/24"},"ipv6":{"address":"2001:db8:2::1/64"}}}}}}}`
)

var kernelAddresses = map[string][]string{
	kernelCard: {"10.1.0.1/24", "2001:db8:1::1/64"},
	kernelVLAN: {"10.2.0.1/24", "2001:db8:2::1/64"},
}

// socketWriter is an event bus that writes the socket values to the kernel, as the sysctl
// component does. That component imports the plugin server, which imports this package.
type socketWriter struct {
	collectingBus
	t      *testing.T
	before map[string]string
	// deaf is a key whose write is lost.
	deaf string
}

func socketPath(key string) string { return "/proc/sys/" + strings.ReplaceAll(key, ".", "/") }

func readSocketValue(t *testing.T, key string) string {
	t.Helper()
	value, err := os.ReadFile(socketPath(key))
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("this kernel has no %s (CONFIG_NET_L3_MASTER_DEV)", key)
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(value))
}

func writeSocketValue(t *testing.T, key, value string) {
	t.Helper()
	if err := os.WriteFile(socketPath(key), []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (b *socketWriter) Emit(namespace, event string, payload any) (int, error) {
	b.t.Helper()
	count, err := b.collectingBus.Emit(namespace, event, payload)
	if err != nil {
		return count, err
	}
	text, isText := payload.(string)
	if namespace == sysctlevents.Namespace && isText {
		err = b.write(event, text)
	}
	return count, err
}

func (b *socketWriter) write(event, text string) error {
	b.t.Helper()
	var fields struct{ Value, Source string }
	if err := json.Unmarshal([]byte(text), &fields); err != nil {
		return err
	}
	key, ofSockets := strings.CutPrefix(fields.Source, sourceInstanceSockets+":")
	if !ofSockets {
		return nil // A default of another part of the component.
	}
	if key == b.deaf {
		return nil
	}
	switch event {
	case sysctlevents.EventDefault:
		b.before[key] = readSocketValue(b.t, key)
		writeSocketValue(b.t, key, fields.Value)
	case sysctlevents.EventClearSourceDefaults:
		writeSocketValue(b.t, key, b.before[key])
	}
	return nil
}

// useSocketWriter gives the component a bus that writes the socket values until the test
// ends, and a process that holds none of them.
func useSocketWriter(t *testing.T, deaf string) {
	t.Helper()
	bus, held := GetEventBus(), instanceSocketsHeld.Load()
	SetEventBus(&socketWriter{t: t, before: map[string]string{}, deaf: deaf})
	instanceSocketsHeld.Store(false)
	t.Cleanup(func() {
		SetEventBus(bus)
		instanceSocketsHeld.Store(held)
	})
}

func expectSocketValues(t *testing.T, when, want string) {
	t.Helper()
	for _, key := range instanceSocketKeys {
		if got := readSocketValue(t, key); got != want {
			t.Errorf("%s: %s is %s, want %s", when, key, got, want)
		}
	}
}

// openSocketValues sets each value to 1, and skips the test on a kernel that has none.
func openSocketValues(t *testing.T) {
	t.Helper()
	for _, key := range instanceSocketKeys {
		readSocketValue(t, key)
		writeSocketValue(t, key, "1")
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-1 -- the kernel takes the three socket values,
// and each one is 0 while an instance needs it. One that another program changed is written
// again, and all go back to what they were. A write that is lost stops the placement before
// it makes a VRF device, and the error names the key and the value of the kernel.
// PREVENTS: an instance whose packets a socket of the default instance receives.
//
// MUTATION: return nil from checkInstanceSockets, and the lost write is accepted. Drop
// repairInstanceSockets from holdInstanceSockets, and the changed value is an error.
func TestIntegrationInstanceSockets(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	t.Run("held and given back", func(t *testing.T) {
		withNetNS(t, func() {
			useSocketWriter(t, "")
			openSocketValues(t)
			if err := holdInstanceSockets(); err != nil {
				t.Fatal(err)
			}
			expectSocketValues(t, "held", "0")
			writeSocketValue(t, instanceSocketKeys[2], "1")
			if err := holdInstanceSockets(); err != nil {
				t.Fatal(err)
			}
			expectSocketValues(t, "held again", "0")
			if err := releaseInstanceSockets(); err != nil {
				t.Fatal(err)
			}
			expectSocketValues(t, "released", "1")
		})
	})
	t.Run("a write that is lost", func(t *testing.T) {
		withNetNS(t, func() {
			useSocketWriter(t, instanceSocketKeys[0])
			openSocketValues(t)
			_, err := placeInterfaces(instancesConfig(t, instance("red", 1001)), nil, GetBackend(), nil)
			if err == nil {
				t.Fatal("the placement accepted a value that the kernel does not hold")
			}
			if want := instanceSocketKeys[0] + " at 0, and the kernel holds 1"; !strings.Contains(err.Error(), want) {
				t.Errorf("the error %q does not say %q", err, want)
			}
			requireNoLink(t, "red")
			expectRules(t, "after the refusal", false)
			expectSocketValues(t, "after the refusal", "1")
		})
	})
}

func instanceKernelBackend(t *testing.T) InstanceBackend {
	t.Helper()
	kernel, capable := GetBackend().(InstanceBackend)
	if !capable {
		t.Fatal("the kernel backend holds no network instance")
	}
	return kernel
}

func rulesOf(t *testing.T, v6 bool) []InstalledRule {
	t.Helper()
	rules, err := instanceKernelBackend(t).InstanceRules(v6)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// expectRules checks how many of the rules of a named instance each family has. They are
// there once with an instance, and without one only the local rule at 0 is.
func expectRules(t *testing.T, when string, withInstance bool) {
	t.Helper()
	want := map[InstanceRule]int{LocalRule: 1}
	if withInstance {
		want = map[InstanceRule]int{LocalRuleWithInstance: 1, L3mdevRule: 1}
	}
	for _, v6 := range []bool{false, true} {
		got := map[InstanceRule]int{}
		rules := rulesOf(t, v6)
		for i := range rules {
			got[rules[i].Rule]++
		}
		for _, rule := range []InstanceRule{LocalRule, LocalRuleWithInstance, L3mdevRule} {
			if got[rule] != want[rule] {
				t.Errorf("%s, v6=%v: %d rules of kind %d, want %d", when, v6, got[rule], rule, want[rule])
			}
		}
	}
}

// ruleWatch follows the rules of the local table in the messages of the kernel.
type ruleWatch struct {
	socket *nl.NetlinkSocket
	// local counts the rules that take every packet to the local table, by address family.
	local map[uint8]int
}

// watchRules MUST be called while each family has the local rule of the kernel alone.
func watchRules(t *testing.T) *ruleWatch {
	t.Helper()
	expectRules(t, "before the watch", false)
	socket, err := nl.Subscribe(unix.NETLINK_ROUTE, unix.RTNLGRP_IPV4_RULE, unix.RTNLGRP_IPV6_RULE)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(socket.Close)
	if err := socket.SetReceiveTimeout(&unix.Timeval{Sec: 10}); err != nil { // Only a lost message takes it.
		t.Fatal(err)
	}
	return &ruleWatch{socket: socket, local: map[uint8]int{unix.AF_INET: 1, unix.AF_INET6: 1}}
}

// expectLocalRule reads the messages since the last call, and fails when a family was
// without a rule of the local table after one of them. A rule made here ends the read,
// because the kernel sends the messages in order.
func (w *ruleWatch) expectLocalRule(t *testing.T, when string) {
	t.Helper()
	const markerPriority = 32000
	marker := netlink.NewRule()
	marker.Family, marker.Priority, marker.Table = netlink.FAMILY_V4, markerPriority, 99
	if err := netlink.RuleAdd(marker); err != nil {
		t.Fatal(err)
	}
	for ended := false; !ended; {
		messages, _, err := w.socket.Receive()
		if err != nil {
			t.Fatalf("%s: the message about the last rule did not come: %v", when, err)
		}
		for i := range messages {
			added := messages[i].Header.Type == unix.RTM_NEWRULE
			priority := w.count(t, when, added, messages[i].Data)
			if added && priority == markerPriority {
				ended = true
			}
		}
	}
	if err := netlink.RuleDel(marker); err != nil {
		t.Fatal(err)
	}
}

// count reads one rule message, and answers the priority of its rule.
func (w *ruleWatch) count(t *testing.T, when string, added bool, data []byte) uint32 {
	t.Helper()
	// struct fib_rule_hdr of include/uapi/linux/fib_rules.h: the family is byte 0 and the
	// table byte 4. The attributes come after its 12 bytes.
	const header = 12
	if len(data) < header {
		t.Fatalf("%s: a rule message of %d bytes", when, len(data))
	}
	attributes, err := nl.ParseRouteAttr(data[header:])
	if err != nil {
		t.Fatal(err)
	}
	priority, selective := uint32(0), false
	for _, attribute := range attributes {
		switch attribute.Attr.Type {
		case unix.FRA_PRIORITY:
			priority = binary.NativeEndian.Uint32(attribute.Value)
		case unix.FRA_IIFNAME:
			selective = true
		}
	}
	family, ofLocalTable := data[0], data[4] == unix.RT_TABLE_LOCAL && !selective
	switch {
	case !ofLocalTable:
	case added:
		w.local[family]++
	default:
		w.local[family]--
		if w.local[family] == 0 {
			t.Errorf("%s: family %d was without a rule of the local table after the delete at %d", when, family, priority)
		}
	}
	return priority
}

// expectPlaces reads the messages since the last call, and fails for each one that has a
// device up in a place that allowed does not give it. "" is the default instance. A device
// that allowed does not name is not looked at.
//
// Each device needs a message, but for those of still: the step leaves them where they are.
// The kernel sends a message for each change of a device, so none proves that nothing
// happened to it. When there is one, the device is in its place in it, also when it is down.
func (w *linkWatch) expectPlaces(t *testing.T, when string, allowed map[string][]string, still ...string) {
	t.Helper()
	seen := map[string]int{}
	w.each(t, func(update *netlink.LinkUpdate) {
		attributes := update.Attrs()
		if update.Header.Type == unix.RTM_DELLINK {
			return
		}
		if update.Type() == "vrf" {
			w.instances[attributes.Index] = attributes.Name
			return
		}
		places, watched := allowed[attributes.Name]
		if !watched {
			return
		}
		seen[attributes.Name]++
		if attributes.Flags&net.FlagUp == 0 && !slices.Contains(still, attributes.Name) {
			return
		}
		place := ""
		if attributes.MasterIndex != 0 {
			name, known := w.instances[attributes.MasterIndex]
			if !known {
				name = fmt.Sprintf("the device with index %d", attributes.MasterIndex)
			}
			place = name
		}
		if !slices.Contains(places, place) {
			t.Errorf("%s: %s is in %q with the flags %v, and may be in %q only", when, attributes.Name, place, attributes.Flags, places)
		}
	})
	for device := range allowed {
		if slices.Contains(still, device) {
			continue
		}
		if seen[device] == 0 {
			t.Errorf("%s: no link message about %s, so nothing was proven", when, device)
		}
	}
}

// networkOf answers the network section that holds these instances.
func networkOf(t *testing.T, instances []networkinstance.Instance) string {
	t.Helper()
	if len(instances) == 0 {
		return networkNone
	}
	named := map[string]any{}
	for i := range instances {
		named[instances[i].Name] = map[string]any{"table": fmt.Sprint(instances[i].TableID), "interface": instances[i].Interfaces}
	}
	text, err := json.Marshal(map[string]any{"network": map[string]any{"instance": named}})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// kernelCommit applies one commit to the kernel, in the order of the planner.
type kernelCommit struct {
	running, candidate *ifaceConfig
	journals           map[string]*sdk.Journal
	holds              commitHolds
	done               []string
}

// commitOnKernel changes the instances of kernelRoot. A kernel with no VRF driver skips the
// test.
func commitOnKernel(t *testing.T, from, to []networkinstance.Instance) *kernelCommit {
	t.Helper()
	change := instanceChange{active: kernelRoot, candidate: kernelRoot, from: networkOf(t, from), to: networkOf(t, to)}
	c := &kernelCommit{
		running: parsedConfig(t, change.active, change.from), candidate: parsedConfig(t, change.candidate, change.to),
		journals: map[string]*sdk.Journal{}, holds: commitHolds{},
	}
	if err := c.candidate.readHeld(c.running); err != nil { // The verify of a commit does it.
		t.Fatal(err)
	}
	ops := change.plan(t)
	for i := range ops {
		journal, err := c.apply(&ops[i])
		if errors.Is(err, unix.EOPNOTSUPP) {
			t.Skipf("this kernel has no VRF driver: %v", err)
		}
		if err != nil {
			t.Fatalf("%s: %v", ops[i].Type, err)
		}
		key := operationJournalKey("tx-instance", ops[i].ID)
		c.journals[key] = journal
		c.done = append(c.done, key)
	}
	return c
}

func (c *kernelCommit) apply(op *tx.ConfigOperation) (*sdk.Journal, error) {
	hold := c.holds.open("tx-instance", tx.ReloadOrigin{}, c.candidate, c.running)
	//exhaustive:ignore
	switch op.Type {
	case operationPlaceInterfaces:
		return applyPlaceInterfaces(tx.ReloadOrigin{}, c.candidate, c.running, GetBackend())
	case operationConfigureIfaces:
		undo, err := newConfigUndo(c.candidate, c.running, GetBackend())
		if err != nil {
			return nil, err
		}
		journal := sdk.NewJournal()
		var takeBack func()
		err = journal.Record(
			func() error {
				var errs []error
				takeBack, errs = applyFor(hold, GetBackend())
				return errors.Join(errs...)
			},
			func() error {
				takeBack()
				if err := undo.run(otherOperations{journals: c.journals, txID: "tx-instance"}, c.running); err != nil {
					return err
				}
				return undo.raise()
			},
		)
		return journal, err
	default:
		return applyResourceOperation(op, c.candidate, c.running, GetBackend())
	}
}

// undo takes the commit back, the last operation first.
func (c *kernelCommit) undo(t *testing.T) {
	t.Helper()
	for _, key := range slices.Backward(c.done) {
		journal := c.journals[key]
		delete(c.journals, key)
		if journal == nil {
			continue
		}
		if errs := journal.Rollback(); len(errs) != 0 {
			t.Fatalf("undo of %s: %v", key, errors.Join(errs...))
		}
	}
	c.holds.end("tx-instance", false, GetBackend())
}

// startOnKernel makes the card, and applies kernelRoot with no instance as a start does.
func startOnKernel(t *testing.T) {
	t.Helper()
	useSocketWriter(t, "")
	running := runningConfig.Load()
	t.Cleanup(func() { setResolverConfig(running) })
	vrftest.AddDummy(t, kernelCard, nil)
	if errs := applyConfig(parsedConfig(t, kernelRoot, networkNone), nil, GetBackend()); len(errs) != 0 {
		t.Fatalf("the first apply: %v", errors.Join(errs...))
	}
}

// expectOnKernel checks the whole result of a commit: the devices of the instances and what
// each needs, the rules, and that the card and its VLAN are up in their places with every
// address the config gives them, and with the routes of the table they are in.
func expectOnKernel(t *testing.T, when string, instances []networkinstance.Instance) {
	t.Helper()
	devices, err := instanceKernelBackend(t).ListInstanceDevices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != len(instances) {
		t.Errorf("%s: the kernel has the VRF devices %+v, want %d", when, devices, len(instances))
	}
	homes := map[string]InstanceDevice{}
	for i := range instances {
		want := &instances[i]
		at := slices.IndexFunc(devices, func(device InstanceDevice) bool { return device.Name == want.Name })
		if at < 0 {
			t.Errorf("%s: there is no VRF device %s", when, want.Name)
			continue
		}
		if devices[at].Table != want.TableID || devices[at].Alias != instanceAlias {
			t.Errorf("%s: the VRF device is %+v, want table %d and the mark of Ze", when, devices[at], want.TableID)
		}
		requireLinkUp(t, want.Name)
		expectUnreachableDefaults(t, when, want.TableID, true)
		for _, name := range want.Interfaces {
			homes[name] = devices[at]
		}
	}
	expectRules(t, when, len(instances) > 0)
	for device, addresses := range kernelAddresses {
		requireLinkUp(t, device)
		home, inside := homes[device]
		if !inside {
			home.Table = unix.RT_TABLE_MAIN
		}
		if got := readTestLink(t, device).MasterIndex; got != home.Index {
			t.Errorf("%s: %s has the master %d, want %d", when, device, got, home.Index)
		}
		for _, address := range addresses {
			requireAddress(t, device, address)
			_, prefix, err := net.ParseCIDR(address)
			if err != nil {
				t.Fatal(err)
			}
			if !routeHeld(t, &netlink.Route{Table: int(home.Table), Dst: prefix}) {
				t.Errorf("%s: table %d has no route to %s, the network of %s", when, home.Table, prefix, device)
			}
		}
	}
}

func expectUnreachableDefaults(t *testing.T, when string, table uint32, want bool) {
	t.Helper()
	for _, v6 := range []bool{false, true} {
		got, err := instanceKernelBackend(t).HasUnreachableDefault(table, v6)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s, v6=%v: table %d has the unreachable default route: %v, want %v", when, v6, table, got, want)
		}
	}
}

// routeHeld reports whether the kernel has a route with the table and the destination of
// want, and with its type, metric and protocol where want names them.
func routeHeld(t *testing.T, want *netlink.Route) bool {
	t.Helper()
	family := netlink.FAMILY_V6
	if want.Dst.IP.To4() != nil {
		family = netlink.FAMILY_V4
	}
	routes, err := netlink.RouteListFiltered(family, &netlink.Route{Table: want.Table}, netlink.RT_FILTER_TABLE)
	if err != nil {
		t.Fatal(err)
	}
	ones, _ := want.Dst.Mask.Size()
	return slices.ContainsFunc(routes, func(route netlink.Route) bool {
		sameDestination := route.Dst == nil && ones == 0
		if route.Dst != nil {
			sameDestination = route.Dst.String() == want.Dst.String()
		}
		return sameDestination &&
			(want.Type == 0 || route.Type == want.Type) &&
			(want.Priority == 0 || route.Priority == want.Priority) &&
			(want.Protocol == 0 || route.Protocol == want.Protocol)
	})
}

// addUnreachable adds an unreachable route of the operator, and answers it.
func addUnreachable(t *testing.T, table uint32, destination string, metric int) *netlink.Route {
	t.Helper()
	_, prefix, err := net.ParseCIDR(destination)
	if err != nil {
		t.Fatal(err)
	}
	route := &netlink.Route{Table: int(table), Dst: prefix, Type: unix.RTN_UNREACHABLE, Protocol: unix.RTPROT_STATIC, Priority: metric}
	if err := netlink.RouteAdd(route); err != nil {
		t.Fatalf("add unreachable %s to table %d: %v", destination, table, err)
	}
	return route
}

// VALIDATES: spec-vrf-3-linux-instances AC-1, AC-2, AC-3, AC-11 -- the life of an instance
// with a card and a VLAN over it, on the kernel: it comes, gets another table, loses the
// VLAN, and goes. After each commit the two are up in their places with every address of
// both families, and with their routes in the table of that place. The VRF device, its
// unreachable default routes and the rules are there for as long as the instance is. The
// l3mdev rule goes with it, and the local rule is back at 0. The unreachable routes that the
// operator put in the table stay.
// Method: at every link message of the kernel the two are up only where one of the two
// configs of that commit has them. After every rule message each family has a rule of the
// local table.
// PREVENTS: a kernel that does not do what the fake one of instance_place_test.go does, an
// IPv6 address that is lost because the interface moved while it was up, and a moment in
// which the router does not reach its own addresses.
//
// MUTATION: return from applyConfigPass before it adds the addresses, and the IPv6 ones are
// gone after "another table". Call removeLocalRule before addLocalRule in run, and a family
// is without the local rule. Drop the DeleteUnreachableDefault of deleteDevices, and table
// 1001 still has the default routes. Drop the l3mdev part of closeInstances, and the rule is
// there after the last commit.
func TestIntegrationInstanceLife(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		links := watchLinkMessages(t)
		rules := watchRules(t)
		startOnKernel(t)
		expectOnKernel(t, "the start", nil)
		links.expectPlaces(t, "the start", map[string][]string{kernelCard: {""}, kernelVLAN: {""}})

		var ofOperator []*netlink.Route
		var from []networkinstance.Instance
		for _, step := range []struct {
			name    string
			to      []networkinstance.Instance
			allowed map[string][]string
			left    uint32 // The table that the instance no longer has.
		}{
			{
				name:    "the instance comes",
				to:      []networkinstance.Instance{instance("red", 1001, kernelCard, kernelVLAN)},
				allowed: map[string][]string{kernelCard: {"", "red"}, kernelVLAN: {"", "red"}},
			},
			{
				name:    "another table",
				to:      []networkinstance.Instance{instance("red", 1002, kernelCard, kernelVLAN)},
				allowed: map[string][]string{kernelCard: {"red"}, kernelVLAN: {"red"}},
				left:    1001,
			},
			{
				name:    "the VLAN leaves",
				to:      []networkinstance.Instance{instance("red", 1002, kernelCard)},
				allowed: map[string][]string{kernelVLAN: {"", "red"}},
			},
			{
				name:    "the instance goes",
				allowed: map[string][]string{kernelCard: {"", "red"}},
				left:    1002,
			},
		} {
			if len(step.to) == 0 {
				ofOperator = append(ofOperator,
					addUnreachable(t, 1002, "203.0.113.0/24", 100), addUnreachable(t, 1002, "0.0.0.0/0", 100),
					addUnreachable(t, 1002, "2001:db8:9::/64", 100), addUnreachable(t, 1002, "::/0", 100))
			}
			commitOnKernel(t, from, step.to)
			expectOnKernel(t, step.name, step.to)
			links.expectPlaces(t, step.name, step.allowed)
			rules.expectLocalRule(t, step.name)
			if step.left != 0 {
				expectUnreachableDefaults(t, step.name, step.left, false)
			}
			from = step.to
		}
		for _, route := range ofOperator {
			if !routeHeld(t, route) {
				t.Errorf("the unreachable route of the operator to %s is gone with the instance", route.Dst)
			}
		}
	})
}

// VALIDATES: an unreachable default route at the metric of Ze that the operator wrote
// stays when the instance goes. Ze deletes the one with its own protocol alone.
// PREVENTS: a route of the operator that is lost with an instance that never wrote it.
//
// MUTATION: leave the protocol out of unreachableDefault, and the delete takes the route of
// the operator.
func TestIntegrationUnreachableDefaultOfTheOperator(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		useSocketWriter(t, "")
		metric := int(iprule.UnreachableDefaultMetric)
		routes := []*netlink.Route{addUnreachable(t, 1001, "0.0.0.0/0", metric), addUnreachable(t, 1001, "::/0", metric)}
		with, without := instancesConfig(t, instance("red", 1001)), instancesConfig(t)
		placeOnKernel(t, with, nil, nil)
		placeOnKernel(t, without, with, nil)
		requireNoLink(t, "red")
		for _, route := range routes {
			if !routeHeld(t, route) {
				t.Errorf("the unreachable default route %s of the operator is gone", route.Dst)
			}
		}
	})
}

// VALIDATES: spec-vrf-3-linux-instances AC-1 -- a VLAN and its parent that change instance
// in one commit are up only where one of the two configs has them, over the whole commit
// and over its undo: the removal of the addresses, the placement and the apply. After each
// one both are up in their places with their addresses.
// Method: read each link message of the kernel. When only the parent moves, Linux 7.3 and
// later need not send one about the VLAN: the kernel takes the parent down and up in one
// request, and looks at the VLAN after it (vlan_dev_work). An older kernel sets the VLAN
// down and up, in its instance. TestIntegrationVLANNeverRunsBetweenInstances has the
// placement alone, with a VLAN that is down too.
// PREVENTS: an apply that sets a parent up before its VLAN is in its instance, which a test
// of the placement does not see.
//
// MUTATION: skip the loop over p.moves.lowered in releaseMembers, and "the two change
// places" has a message with the VLAN up and no master. Have releaseMembers call LeaveInstance
// for each VLAN over a device of leaving too, and "the parent leaves" has the VLAN out of blue.
func TestIntegrationCommitMovesParentAndVLAN(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	parentOut := []networkinstance.Instance{instance("blue", 1002, kernelVLAN)}
	parentIn := []networkinstance.Instance{instance("blue", 1002, kernelVLAN), instance("red", 1001, kernelCard)}
	swapped := []networkinstance.Instance{instance("blue", 1002, kernelCard), instance("red", 1001, kernelVLAN)}
	for _, tc := range []struct {
		name     string
		from, to []networkinstance.Instance
		allowed  map[string][]string
		still    []string
	}{
		{"the parent joins", parentOut, parentIn, map[string][]string{kernelCard: {"", "red"}, kernelVLAN: {"blue"}}, []string{kernelVLAN}},
		{"the parent leaves", parentIn, parentOut, map[string][]string{kernelCard: {"", "red"}, kernelVLAN: {"blue"}}, []string{kernelVLAN}},
		{"the two change places", parentIn, swapped, map[string][]string{kernelCard: {"red", "blue"}, kernelVLAN: {"red", "blue"}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withNetNS(t, func() {
				links := watchLinkMessages(t)
				rules := watchRules(t)
				startOnKernel(t)
				commitOnKernel(t, nil, tc.from)
				expectOnKernel(t, "before", tc.from)
				links.expectPlaces(t, "before", map[string][]string{kernelCard: {"", "red"}, kernelVLAN: {"", "blue"}})

				commit := commitOnKernel(t, tc.from, tc.to)
				expectOnKernel(t, "the commit", tc.to)
				links.expectPlaces(t, "the commit", tc.allowed, tc.still...)
				commit.undo(t)
				expectOnKernel(t, "the undo", tc.from)
				links.expectPlaces(t, "the undo", tc.allowed, tc.still...)
				rules.expectLocalRule(t, "the commit and its undo")
			})
		})
	}
}

// VALIDATES: a start that finds an instance of an earlier run, which the config no longer
// has, takes its members out. One that the config has in the default instance is up there.
// One that the config does not have is down, and no message of the kernel has it up outside
// the instance. TestDeletedInstanceDeviceNetNS shows that the kernel alone would leave it up.
// PREVENTS: a card nobody configures that runs in the default instance after a crash.
//
// MUTATION: raise the devices of retired too in raiseMembers, and the card is up. Skip the
// loop over p.moves.lowered in releaseMembers, and a message has it up in the default
// instance.
func TestIntegrationLeftoverInstanceAtStart(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		useSocketWriter(t, "")
		links := watchLinkMessages(t)
		red := vrftest.AddDevice(t, "red", 1001, instanceAlias)
		vrftest.AddDummy(t, "zeld0", red, "10.3.0.1/24")
		vrftest.AddDummy(t, "zeld1", red, "10.4.0.1/24")
		cfg := instancesConfig(t)
		cfg.Ethernet = nil
		cfg.Dummy = []ifaceEntry{{Name: "zeld1", Units: []unitEntry{{Label: "0", Addresses: []string{"10.4.0.1/24"}}}}}

		placeOnKernel(t, cfg, nil, nil)
		links.expectPlaces(t, "the start", map[string][]string{"zeld0": {"red"}, "zeld1": {"red", ""}})
		requireNoLink(t, "red")
		stray, kept := readTestLink(t, "zeld0"), readTestLink(t, "zeld1")
		if stray.MasterIndex != 0 || stray.Flags&net.FlagUp != 0 {
			t.Errorf("the card that no config has: master %d, flags %v, want it down with no master", stray.MasterIndex, stray.Flags)
		}
		requireNoAddress(t, "zeld0", "10.3.0.1/24")
		if kept.MasterIndex != 0 || kept.Flags&net.FlagUp == 0 {
			t.Errorf("the interface of the default instance: master %d, flags %v, want it up with no master", kept.MasterIndex, kept.Flags)
		}
		requireAddress(t, "zeld1", "10.4.0.1/24")
	})
}

// addOperatorRule adds a rule with the protocol of a static one for the packets of input,
// or for every packet when that is empty.
func addOperatorRule(t *testing.T, v6 bool, priority, table int, input string) {
	t.Helper()
	rule := netlink.NewRule()
	rule.Family = netlink.FAMILY_V4
	if v6 {
		rule.Family = netlink.FAMILY_V6
	}
	rule.Priority, rule.Table, rule.IifName, rule.Protocol = priority, table, input, unix.RTPROT_STATIC
	if err := netlink.RuleAdd(rule); err != nil {
		t.Fatalf("add a rule at %d: %v", priority, err)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-11 -- the undo of the first instance leaves the
// rules as they were, with two rules of the operator in front of those of Ze: one for a
// single interface before every other, and one that does the same as the local rule of Ze at
// 1001. One that the operator adds at 0 while the instance is there stays. Each family has a
// rule of the local table all the time.
// PREVENTS: an undo that deletes the rule of the operator in the place of its own, and a
// router that no longer finds its own addresses after a refused commit.
//
// MUTATION: leave the protocol out of the delete of iprule.Local at 1001, and the rules
// after the undo are not those before it: the kernel takes the first one at 1001.
func TestIntegrationUndoBesideOperatorRules(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		useSocketWriter(t, "")
		watch := watchRules(t)
		before := map[bool][]InstalledRule{}
		for _, v6 := range []bool{false, true} {
			addOperatorRule(t, v6, 500, 77, "zeun0")
			addOperatorRule(t, v6, iprule.LocalPriorityWithInstance, unix.RT_TABLE_LOCAL, "")
			before[v6] = rulesOf(t, v6)
		}
		journal := sdk.NewJournal()
		placeOnKernel(t, instancesConfig(t, instance("red", 1001)), instancesConfig(t), journal)
		for _, v6 := range []bool{false, true} {
			own, atStart := 0, 0
			rules := rulesOf(t, v6)
			for i := range rules {
				switch {
				case rules[i].Rule == LocalRule:
					atStart++
				case rules[i].Rule == LocalRuleWithInstance && countsForZe(&rules[i]):
					own++
				}
			}
			if own != 1 || atStart != 0 {
				t.Errorf("v6=%v: with an instance Ze has %d local rules at 1001 and %d are at 0, want 1 and 0", v6, own, atStart)
			}
			addOperatorRule(t, v6, iprule.LocalPriority, unix.RT_TABLE_LOCAL, "zeun0")
		}
		if errs := journal.Rollback(); len(errs) != 0 {
			t.Fatalf("the undo: %v", errors.Join(errs...))
		}
		watch.expectLocalRule(t, "the placement and its undo")
		requireNoLink(t, "red")
		for _, v6 := range []bool{false, true} {
			rules := rulesOf(t, v6)
			added := slices.IndexFunc(rules, func(rule InstalledRule) bool {
				return rule.Priority == iprule.LocalPriority && rule.InputInterface == "zeun0"
			})
			if added < 0 {
				t.Fatalf("v6=%v: the rule that the operator added at 0 is gone", v6)
			}
			if after := slices.Delete(rules, added, added+1); !slices.Equal(after, before[v6]) {
				t.Errorf("v6=%v: the rules after the undo\n  %+v\nwant\n  %+v", v6, after, before[v6])
			}
		}
	})
}
