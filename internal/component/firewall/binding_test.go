package firewall

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var errManyCards = errors.New("several devices have this MAC address")

// fakeInterfaces is the machine that a binding asks. On the kernel a name that is in no map is
// its own device, as one with no selector is. VPP does not have such an interface.
type fakeInterfaces struct {
	devices map[string]string
	refused map[string]error
	links   map[string]int
	linkErr error
	asked   map[string]int
	clock   time.Time
	step    time.Duration // How long each question takes.
}

func installInterfaces(t *testing.T) *fakeInterfaces {
	t.Helper()
	fake := &fakeInterfaces{
		devices: map[string]string{},
		refused: map[string]error{},
		links:   map[string]int{},
		asked:   map[string]int{},
		clock:   time.Unix(1000, 0),
	}
	previous := interfaceLookup
	forgetDeviceFindings()
	t.Cleanup(func() {
		interfaceLookup = previous
		forgetDeviceFindings()
	})
	interfaceLookup = deviceLookup{
		resolve: func(backend, name string) (string, error) {
			fake.asked[name]++
			fake.clock = fake.clock.Add(fake.step)
			if err := fake.refused[name]; err != nil {
				return "", err
			}
			if device, ok := fake.devices[name]; ok {
				return device, nil
			}
			if backend == backendVPP {
				return "", noCard(name)
			}
			return name, nil
		},
		linkIndex: func(device string) (int, error) {
			fake.clock = fake.clock.Add(fake.step)
			if fake.linkErr != nil {
				return 0, fake.linkErr
			}
			if index, ok := fake.links[device]; ok {
				return index, nil
			}
			return 0, noCard(device)
		},
		now: func() time.Time { return fake.clock },
	}
	return fake
}

// forgetDeviceFindings takes the findings of earlier passes off the report bus.
func forgetDeviceFindings() {
	deviceFindings.Lock()
	defer deviceFindings.Unlock()
	for name := range deviceFindings.raised {
		report.ClearWarning(reportSourceFirewall, codeDoctorFirewallInterfaceDevice, name)
	}
	deviceFindings.raised = nil
}

// deviceWarnings answers the findings that an operator sees now, by interface.
func deviceWarnings() map[string]report.Issue {
	found := make(map[string]report.Issue)
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == codeDoctorFirewallInterfaceDevice {
			found[warnings[i].Subject] = warnings[i]
		}
	}
	return found
}

// loadedInterfaces holds the interface backend of a test, by the name that it is registered as.
var loadedInterfaces = map[string]iface.Backend{}

// loadInterfaces makes backend the active interface backend, under name.
func loadInterfaces(t *testing.T, name string, backend iface.Backend) {
	t.Helper()
	if !slices.Contains(iface.RegisteredBackends(), name) {
		require.NoError(t, iface.RegisterBackend(name, func() (iface.Backend, error) { return loadedInterfaces[name], nil }))
	}
	loadedInterfaces[name] = backend
	require.NoError(t, iface.LoadBackend(name))
	t.Cleanup(func() { assert.NoError(t, iface.CloseBackend()) })
}

func noCard(name string) error { return fmt.Errorf("%s: %w", name, iface.ErrInterfaceNotFound) }

// keepingBackend holds the tables of the last Apply.
type keepingBackend struct {
	fakeBackend
	holds []Table
}

func (b *keepingBackend) Apply(desired []Table) error {
	b.holds = desired
	return nil
}

func ruleOn(table, name string) Table {
	return Table{
		Name: table, Family: FamilyInet, ConfiguredNames: true,
		Chains: []Chain{{Name: "input", IsBase: true, Type: ChainFilter, Hook: HookInput, Policy: PolicyAccept, Terms: []Term{{
			Name: "no-telnet", Matches: []Match{MatchInputInterface{Name: name}}, Actions: []Action{Drop{}},
		}}}},
	}
}

func fastPathOn(names ...string) Table {
	return Table{
		Name: "ze_fast", Family: FamilyInet, ConfiguredNames: true,
		Flowtables: []Flowtable{{Name: "fast", Hook: HookIngress, Devices: names}},
	}
}

// applied runs one pass over tables and answers what the backend holds then, by table name.
func applied(t *testing.T, backend *keepingBackend, tables ...Table) map[string]Table {
	t.Helper()
	_, err := ApplyTables("binding-test", tables)
	require.NoError(t, err)
	byName := make(map[string]Table, len(backend.holds))
	for _, table := range backend.holds {
		byName[table.Name] = table
	}
	return byName
}

func installKeeping(t *testing.T, name string) *keepingBackend {
	t.Helper()
	backend := &keepingBackend{}
	installBackend(t, name, backend)
	StoreLastApplied(nil)
	t.Cleanup(func() { StoreLastApplied(nil) })
	return backend
}

// VALIDATES: each answer of the resolver becomes the binding that the design gives it (AC-14
// included), the names of the operator stay in the table, and a table without the mark is
// written as it is.
// PREVENTS: a read error taken as a missing card, which opens what a rule closes, and a device
// name that is resolved a second time.
func TestTableIsBoundOnceForEachOwner(t *testing.T) {
	fake := installInterfaces(t)
	backend := installKeeping(t, backendKernel)
	fake.devices["uplink"] = "enp3s0"

	device := func(table Table, name string) string {
		t.Helper()
		_, bound := table.Binding[name]
		require.True(t, bound, "%s is not in the binding %v", name, table.Binding)
		answer, present := table.InterfaceDevice(name)
		assert.Equal(t, answer != "", present)
		return answer
	}

	raw := ruleOn("ze_owner", "uplink")
	raw.ConfiguredNames = false
	held := applied(t, backend, ruleOn("ze_web", "uplink"), ruleOn("ze_mail", "uplink"), ruleOn("ze_lan", "bridge"), raw)
	assert.Equal(t, "enp3s0", device(held["ze_web"], "uplink"))
	assert.Equal(t, "bridge", device(held["ze_lan"], "bridge"), "a name with no selector is its own device")
	assert.Equal(t, 1, fake.asked["uplink"], "a pass asks for each name once")
	assert.Nil(t, held["ze_owner"].Binding, "a table of devices is not bound")
	written := held["ze_owner"]
	assert.Equal(t, MatchInputInterface{Name: "uplink"}, written.OnDevices().Chains[0].Terms[0].Matches[0])
	assert.Equal(t, MatchInputInterface{Name: "uplink"}, held["ze_web"].Chains[0].Terms[0].Matches[0], "what an operator reads")
	assert.Nil(t, tableRegistry.owners["binding-test"][0].Binding, "the registry keeps the table unbound")

	fake.refused["uplink"] = errManyCards
	held = applied(t, backend, ruleOn("ze_web", "uplink"), ruleOn("ze_new", "uplink"))
	assert.Equal(t, "enp3s0", device(held["ze_web"], "uplink"), "a second card keeps the rule on the first")
	assert.Equal(t, "enp3s0", device(held["ze_new"], "uplink"), "from any running table")

	fake.refused["uplink"] = noCard("uplink")
	held = applied(t, backend, ruleOn("ze_web", "uplink"))
	assert.Empty(t, device(held["ze_web"], "uplink"))

	fake.refused["uplink"] = errManyCards
	held = applied(t, backend, ruleOn("ze_web", "uplink"))
	assert.Empty(t, device(held["ze_web"], "uplink"), "no running table has a device to keep")

	delete(fake.refused, "uplink")
	delete(fake.devices, "uplink")
	held = applied(t, backend, ruleOn("ze_web", "uplink"))
	assert.Equal(t, "uplink", device(held["ze_web"], "uplink"), "the commit took the selector away")
}

// VALIDATES: a rule on VPP keeps its port when VPP could not be read.
// PREVENTS: a NAT rule that loses its port for one slow answer of VPP.
func TestVPPKeepsThePortWhenItCannotBeRead(t *testing.T) {
	fake := installInterfaces(t)
	backend := installKeeping(t, backendVPP)
	fake.devices["uplink"] = "GigabitEthernet0/8/0"
	applied(t, backend, ruleOn("ze_web", "uplink"))
	fake.refused["uplink"] = errors.New("no answer")
	held := applied(t, backend, ruleOn("ze_web", "uplink"))
	assert.Equal(t, "GigabitEthernet0/8/0", held["ze_web"].Binding["uplink"].Name)
}

// VALIDATES: an interface that VPP does not have any more has no port, and the next one that
// VPP gives the same name to is not its port. The kernel takes the name for the device of an
// interface that lost its selector.
// PREVENTS: NAT for a deleted tunnel on the next tunnel that VPP calls ipip0.
func TestInterfaceThatIsGoneLosesItsDevice(t *testing.T) {
	for _, tc := range []struct{ backend, want string }{{backendVPP, ""}, {backendKernel, "branch"}} {
		t.Run(tc.backend, func(t *testing.T) {
			fake := installInterfaces(t)
			backend := installKeeping(t, tc.backend)
			fake.devices["branch"] = "ipip0"
			held := applied(t, backend, ruleOn("ze_web", "branch"))
			require.Equal(t, "ipip0", held["ze_web"].Binding["branch"].Name)
			delete(fake.devices, "branch")
			fake.devices["office"] = "ipip0"
			held = applied(t, backend, ruleOn("ze_web", "branch"))
			assert.Equal(t, tc.want, held["ze_web"].Binding["branch"].Name)
		})
	}
}

// vppPorts is VPP as its interface backend answers it. It embeds the nil interface: nothing
// here calls another method of it.
type vppPorts struct {
	iface.Backend
	names map[string]string // The name that VPP gives each interface, by the one of Ze.
	err   error
}

func (v *vppPorts) GetLink(name string) (*iface.InterfaceInfo, error) {
	if v.err != nil {
		return nil, v.err
	}
	port, ok := v.names[name]
	if !ok {
		return nil, noCard(name)
	}
	return &iface.InterfaceInfo{Name: port, OsName: port, Index: 4}, nil
}

func (v *vppPorts) Close() error { return nil }

// VALIDATES: what the VPP firewall learns for an interface with no selector: the name that VPP
// gives it, the real error when it is gone, was never made or cannot be read, and its own name
// when the interfaces that Ze manages are not those of VPP.
// PREVENTS: a deleted tunnel answered from the cache of the resolver, because VPP sends no event
// for what Ze deletes.
func TestVPPIsAskedForEachInterface(t *testing.T) {
	device, err := resolveDevice(backendVPP, "branch")
	require.NoError(t, err)
	assert.Equal(t, "branch", device, "no interface backend is loaded")

	ports := &vppPorts{names: map[string]string{"branch": "ipip0"}}
	loadInterfaces(t, backendVPP, ports)
	device, err = iface.ResolveDevice("branch")
	require.NoError(t, err)
	require.Equal(t, "ipip0", device, "the resolver has the interface in its cache now")

	device, err = resolveDevice(backendVPP, "branch")
	require.NoError(t, err)
	assert.Equal(t, "ipip0", device)
	_, err = resolveDevice(backendVPP, "office")
	assert.ErrorIs(t, err, iface.ErrInterfaceNotFound, "VPP has not made it yet")

	delete(ports.names, "branch")
	_, err = resolveDevice(backendVPP, "branch")
	assert.ErrorIs(t, err, iface.ErrInterfaceNotFound)

	ports.err = iface.ErrStaleInterfaceIndex
	_, err = resolveDevice(backendVPP, "branch")
	assert.ErrorIs(t, err, iface.ErrInterfaceNotFound, "another interface has its index")

	ports.err = errors.New("no answer")
	_, err = resolveDevice(backendVPP, "branch")
	require.Error(t, err)
	assert.NotErrorIs(t, err, iface.ErrInterfaceNotFound, "VPP could not be read")
}

// VALIDATES: an interface whose device cannot be told is one finding on the report bus, with the
// fix of its cause. It is raised once while it lasts, and goes when the device is known or no
// rule names the interface.
// PREVENTS: a rule that matches nothing while only the log says so.
func TestUnknownDeviceIsAFinding(t *testing.T) {
	fake := installInterfaces(t)
	backend := installKeeping(t, backendKernel)
	fake.devices["uplink"] = "enp3s0"
	applied(t, backend, ruleOn("ze_web", "uplink"))
	require.Empty(t, deviceWarnings())

	unread := errors.New("no answer")
	fake.refused["uplink"], fake.refused["office"] = unread, unread
	fake.linkErr = unread
	tables := []Table{ruleOn("ze_web", "uplink"), ruleOn("ze_mail", "uplink"), ruleOn("ze_lan", "office"), fastPathOn("isp")}
	applied(t, backend, tables...)
	found := deviceWarnings()
	require.Len(t, found, 3, "one for each interface")
	assert.Contains(t, found["uplink"].Message, "could not be read. Its firewall rules stay on the device that they had")
	assert.Contains(t, found["office"].Message, "could not be read. Its firewall rules match no packet")
	assert.Contains(t, found["isp"].Message, "whether the device of interface isp exists")
	assert.NotContains(t, found["uplink"].Message, "enp3s0")
	assert.Contains(t, found["uplink"].Fix, "ze show interface scan")

	applied(t, backend, tables...)
	assert.Equal(t, found["uplink"].Updated, deviceWarnings()["uplink"].Updated, "a finding that lasts is raised once")

	delete(fake.refused, "uplink")
	fake.linkErr = nil
	fake.links["isp"] = 7
	applied(t, backend, tables...)
	found = deviceWarnings()
	require.Len(t, found, 1, "uplink and isp are known")
	assert.Contains(t, found, "office")

	applied(t, backend, ruleOn("ze_web", "uplink"))
	assert.Empty(t, deviceWarnings(), "no rule names office")
}

// twoCards is a machine with two cards that have one MAC address.
type twoCards struct{ iface.Backend }

const sharedMAC = "a0:36:9f:12:34:56"

func (twoCards) ListInterfaces() ([]iface.InterfaceInfo, error) {
	return []iface.InterfaceInfo{
		{Name: "enp3s0", OsName: "enp3s0", Index: 2, MAC: sharedMAC},
		{Name: "enp4s0", OsName: "enp4s0", Index: 3, MAC: sharedMAC},
	}, nil
}

func (twoCards) Close() error { return nil }

// VALIDATES: each cause has its own text and its own fix.
// PREVENTS: an operator who looks at a mac match when the interfaces did not answer.
func TestEachCauseHasItsFix(t *testing.T) {
	loadInterfaces(t, "firewall-two-cards", twoCards{})
	t.Cleanup(iface.SetMACSelectorsForConsumerTest(map[string]string{"uplink": sharedMAC}))
	_, several := resolveDevice(backendKernel, "uplink")
	require.Error(t, several)

	for _, tc := range []struct {
		name       string
		err        error
		cause, fix string
	}{
		{"uplink", several, "several cards have the MAC address of its mac match", "set interface ethernet uplink mac match <mac-address>"},
		{"uplink.100", several, "several cards have the MAC address of its mac match", "set interface ethernet uplink mac match <mac-address>"},
		{"uplink", errors.New("no answer"), "the interfaces could not be read", "ze show interface scan, correct the failure"},
		{"uplink", errBindTimeSpent, "10 seconds", "ze show doctor"},
	} {
		cause, fix := doubtCause(tc.name, tc.err)
		assert.Contains(t, cause, tc.cause)
		assert.Contains(t, fix, tc.fix)
		assert.LessOrEqual(t, len(fix), report.FixMax)
	}
}

// VALIDATES: an older binding that reports after a newer one changes no finding, because passes
// report after they released the lock.
func TestOlderBindingReportsNothing(t *testing.T) {
	installInterfaces(t)
	older := newDeviceDoubts(map[string]deviceDoubt{"uplink": doubtDevice("uplink", "", errBindTimeSpent)}).taken()
	newDeviceDoubts(nil).taken().report()
	older.report()
	assert.Empty(t, deviceWarnings())
}

// VALIDATES: a flowtable device that went and came back with the index that it had is written.
// PREVENTS: a fast path that stays without its device on a kernel that does not put it back.
func TestDeviceBackWithItsIndexIsWritten(t *testing.T) {
	fake := installInterfaces(t)
	backend := installKeeping(t, backendKernel)
	fake.links["isp"] = 7
	applied(t, backend, fastPathOn("isp"))
	delete(fake.links, "isp")
	down := applied(t, backend, fastPathOn("isp"))["ze_fast"]
	require.Equal(t, BoundDevice{Name: "isp", Index: 7, Gone: true}, down.Binding["isp"])
	fake.links["isp"] = 7
	back := applied(t, backend, fastPathOn("isp"))["ze_fast"]
	assert.False(t, down.Equal(back))
	assert.Equal(t, []string{"isp"}, back.OnDevices().Flowtables[0].Devices)
}

// VALIDATES: a pass stops asking after 10 seconds, and the names that are left keep what runs.
// PREVENTS: a commit that waits for a dead dataplane once for each interface.
func TestBindingHasOneTimeBudget(t *testing.T) {
	fake := installInterfaces(t)
	backend := installKeeping(t, backendKernel)
	names := []string{"a-uplink", "b-uplink", "c-uplink"}
	tables := make([]Table, len(names))
	for i, name := range names {
		fake.devices[name] = "dev-" + name
		tables[i] = ruleOn("ze_"+name, name)
	}
	applied(t, backend, tables...)

	for _, name := range names {
		fake.devices[name] = "new-" + name
	}
	clear(fake.asked)
	fake.step = 6 * time.Second
	held := applied(t, backend, tables...)
	assert.Equal(t, "new-a-uplink", held["ze_a-uplink"].Binding["a-uplink"].Name)
	assert.Equal(t, "new-b-uplink", held["ze_b-uplink"].Binding["b-uplink"].Name)
	assert.Equal(t, "dev-c-uplink", held["ze_c-uplink"].Binding["c-uplink"].Name)
	assert.Zero(t, fake.asked["c-uplink"])
}

// VALIDATES: a flowtable holds the devices that exist, the loss of one is no difference, and
// its return is one. A table that is written while a device is gone forgets the index.
// PREVENTS: a flowtable that an older kernel refuses, and one that stays without a device that
// came back.
func TestFlowtableFollowsTheLifeOfADevice(t *testing.T) {
	fake := installInterfaces(t)
	backend := installKeeping(t, backendKernel)
	fake.devices["uplink"] = "enp3s0"
	fake.links = map[string]int{"enp3s0": 2}
	devices := func(table Table) []string { return table.OnDevices().Flowtables[0].Devices }

	start := applied(t, backend, fastPathOn("uplink", "isp"))["ze_fast"]
	assert.Equal(t, []string{"enp3s0"}, devices(start), "isp has no session yet")

	fake.links["isp"] = 7
	up := applied(t, backend, fastPathOn("uplink", "isp"))["ze_fast"]
	assert.Equal(t, []string{"enp3s0", "isp"}, devices(up))
	assert.False(t, start.Equal(up), "a device that appears is written")

	delete(fake.links, "isp")
	down := applied(t, backend, fastPathOn("uplink", "isp"))["ze_fast"]
	assert.True(t, up.Equal(down), "the loss of a device writes nothing")
	assert.Equal(t, []string{"enp3s0"}, devices(down), "a write for another reason leaves it out")

	fake.linkErr = errors.New("no answer")
	unread := applied(t, backend, fastPathOn("uplink", "isp"))["ze_fast"]
	assert.True(t, down.Equal(unread), "a question with no answer changes nothing")
	fake.linkErr = nil

	fake.links["isp"] = 8
	back := applied(t, backend, fastPathOn("uplink", "isp"))["ze_fast"]
	assert.False(t, down.Equal(back), "a new session is a new device")

	delete(fake.links, "isp")
	changed := fastPathOn("uplink", "isp")
	changed.Chains = ruleOn("", "uplink").Chains
	rewritten := applied(t, backend, changed)["ze_fast"]
	assert.Equal(t, BoundDevice{Name: "isp"}, rewritten.Binding["isp"], "the kernel got the table without isp")
	fake.links["isp"] = 8
	returned := applied(t, backend, changed)["ze_fast"]
	assert.False(t, rewritten.Equal(returned), "also with the index that it had")
}

// VALIDATES: two tables that differ in a device or in the index of a flowtable device alone are
// not equal, a clone and a merge keep the mark and the binding, and OnDevices leaves an absent
// card out of each list and writes each device once.
// PREVENTS: a second load that compares equal and writes nothing.
func TestTableEqualSeesTheBinding(t *testing.T) {
	bound := func(device BoundDevice) Table {
		table := ruleOn("ze_web", "uplink")
		table.Binding = map[string]BoundDevice{"uplink": device}
		return table
	}
	first := bound(BoundDevice{Name: "enp3s0", Index: 3})
	assert.False(t, first.Equal(bound(BoundDevice{Name: "enp4s0", Index: 3})))
	assert.False(t, first.Equal(bound(BoundDevice{Index: 3})), "a card that went")
	assert.False(t, first.Equal(bound(BoundDevice{Name: "enp3s0", Index: 4})))
	gone := bound(BoundDevice{Name: "enp3s0", Index: 3, Gone: true})
	assert.True(t, first.Equal(gone), "the kernel took the device out by itself")
	assert.True(t, gone.Equal(bound(BoundDevice{Name: "enp3s0", Index: 3, Gone: true})))
	assert.False(t, gone.Equal(first), "a device that is back is written, also with its index")

	clone := CloneTables([]Table{first})[0]
	assert.True(t, clone.ConfiguredNames)
	assert.Equal(t, first.Binding, clone.Binding)
	clone.Binding["uplink"] = BoundDevice{}
	assert.Equal(t, "enp3s0", first.Binding["uplink"].Name, "the clone has its own map")

	sets := Table{Name: "ze_web", Family: FamilyInet, Sets: []Set{{Name: "irr_v4_AS1", Type: SetTypeIPv4}}}
	for _, order := range [][]Table{{first, sets}, {sets, first}} {
		merged := mergeSameNameTables(order)
		require.Len(t, merged, 1)
		assert.True(t, merged[0].ConfiguredNames)
		assert.Equal(t, first.Binding, merged[0].Binding)
	}
}

// VALIDATES: every form of a table that names an interface is written with the device, an
// absent one never as its name or an empty name, and two names of one device once.
// PREVENTS: a rule on a missing card that matches another card, or what the router sends.
func TestOnDevicesWritesEveryForm(t *testing.T) {
	table := Table{
		Name: "ze_all", Family: FamilyInet, ConfiguredNames: true,
		Chains: []Chain{{Name: "input", Terms: []Term{{Matches: []Match{
			MatchInputInterface{Name: "uplink"}, MatchOutputInterface{Name: "uplink"},
			MatchInputInterface{Name: "printer"}, MatchOutputInterface{Name: "printer"},
			MatchInputInterface{Name: "ppp", Wildcard: true},
		}}}}},
		Sets: []Set{
			{Name: "pgi_lan", Type: SetTypeIfname, Elements: []SetElement{{Value: "printer"}, {Value: "uplink"}, {Value: "wan"}}},
			{Name: "pgp_web", Type: SetTypeInetService, Elements: []SetElement{{Value: "80"}}},
		},
		Flowtables: []Flowtable{{Name: "fast", Devices: []string{"uplink", "printer", "wan"}}},
		Topology:   &NetworkTopology{Instances: []NetworkInstanceTopology{{Name: "red", Members: []string{"printer", "uplink"}}}},
		Binding: map[string]BoundDevice{
			"uplink": {Name: "enp3s0", Index: 2}, "wan": {Name: "enp3s0", Index: 2}, "printer": {},
		},
	}
	on := table.OnDevices()
	assert.Equal(t, []Match{
		MatchInputInterface{Name: "enp3s0"}, MatchOutputInterface{Name: "enp3s0"},
		MatchInputInterface{Name: AbsentDevice}, MatchOutputInterface{Name: AbsentDevice},
		MatchInputInterface{Name: "ppp", Wildcard: true},
	}, on.Chains[0].Terms[0].Matches)
	assert.Equal(t, []SetElement{{Value: "enp3s0"}}, on.Sets[0].Elements)
	assert.Equal(t, []SetElement{{Value: "80"}}, on.Sets[1].Elements)
	assert.Equal(t, []string{"enp3s0"}, on.Flowtables[0].Devices)
	assert.Equal(t, []string{"enp3s0"}, on.Topology.Instances[0].Members)
	assert.Equal(t, MatchInputInterface{Name: "uplink"}, table.Chains[0].Terms[0].Matches[0], "the table itself stays")
}

// VALIDATES: a card of a network instance is in the binding of a table whose rules read the
// members, and in no other, so its change starts the counters of no other table again. The
// conntrack zones of the instances follow their members (A-13).
func TestMembersAreBoundWhereTheyAreRead(t *testing.T) {
	fake := installInterfaces(t)
	fake.devices["lan"] = "enp5s0"
	topology := &NetworkTopology{Instances: []NetworkInstanceTopology{{Name: "red", TableID: 1001, Members: []string{"lan"}}}}
	reads := ruleOn("ze_web", "uplink")
	reads.Topology = topology
	ports := ruleOn("ze_ports", "uplink")
	ports.Topology = topology
	ports.Chains[0].Terms[0].Matches = []Match{MatchProtocol{Protocol: "tcp"}}
	zones, err := BuildVRFConntrackTables(topology)
	require.NoError(t, err)

	tables := slices.Concat(zones, []Table{reads, ports})
	bindTables(tables, nil, backendKernel)
	assert.Equal(t, []SetElement{{Value: "red"}, {Value: "enp5s0"}}, tables[0].OnDevices().Sets[0].Elements)
	assert.Equal(t, "enp5s0", tables[1].Binding["lan"].Name)
	assert.Empty(t, tables[2].Binding)
}

// VALIDATES: AC-19 -- a live restore gives the backend bound tables, and the set that its undo
// writes holds the devices of before. uplink gets another card between the two.
func TestRestoredTablesAreBound(t *testing.T) {
	fake := installInterfaces(t)
	backend := &restoreRecordingBackend{}
	installBackend(t, backendKernel, backend)
	StoreLastApplied(nil)
	t.Cleanup(func() { StoreLastApplied(nil) })
	fake.devices["uplink"] = "enp3s0"
	_, err := ApplyTables("target", []Table{ruleOn("ze_before", "uplink")})
	require.NoError(t, err)
	fake.devices["uplink"] = "enp4s0"

	for _, tc := range []struct {
		name      string
		candidate bool
		running   string
		device    string
	}{{"undone", false, "ze_before", "enp3s0"}, {"taken", true, "ze_restored", "enp4s0"}} {
		t.Run(tc.name, func(t *testing.T) {
			restore, err := StageTableRestoreForBackend(t.Context(), []string{"target"}, backendKernel)
			require.NoError(t, err)
			require.NoError(t, restore.Prepare(t.Context(), map[string][]Table{"target": {ruleOn("ze_restored", "uplink")}}, ""))
			require.Len(t, backend.prepared, 1)
			assert.Equal(t, "enp4s0", backend.prepared[0].Binding["uplink"].Name)
			require.Len(t, backend.previous, 1)
			assert.Equal(t, "ze_before", backend.previous[0].Name)
			assert.Equal(t, "enp3s0", backend.previous[0].Binding["uplink"].Name, "what an undo writes")
			_, err = restore.Select(t.Context(), tc.candidate)
			require.NoError(t, err)
			require.NoError(t, restore.Settle())
			running := LastApplied()
			require.Len(t, running, 1)
			assert.Equal(t, tc.running, running[0].Name)
			assert.Equal(t, tc.device, running[0].Binding["uplink"].Name)
		})
	}
}

// VALIDATES: the interface names in a contributed section are devices, and those in the
// configuration are not.
func TestContributedTablesNameDevices(t *testing.T) {
	section := `{"firewall":{"table":{"guard":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":{"t":{"when":{"input-interface":"enp3s0"},"then":{"drop":{}}}}}}}}}}`
	contributed, err := parseContribution("bridge", json.RawMessage(section))
	require.NoError(t, err)
	require.Len(t, contributed, 1)
	assert.False(t, contributed[0].ConfiguredNames)

	cfg, err := parseConfigSections([]sdk.ConfigSection{{Root: ConfigRoot, Data: section}}, nil)
	require.NoError(t, err)
	require.Len(t, cfg.Tables, 1)
	assert.True(t, cfg.Tables[0].ConfiguredNames)
}

// VALIDATES: AC-13 -- a pattern that fits an interface with a selector, or its VLAN, is refused
// with the commands for an interface group. A pattern for sessions, and one over an interface
// that Linux calls by its name, pass.
func TestPatternOverASelectedInterfaceIsRefused(t *testing.T) {
	interfaces := `{"interface":{"backend":"kernel","ethernet":{
		"uplink":{"mac":{"match":"a0:36:9f:12:34:56"},"unit":{"0":{},"100":{"vlan-id":"100"}}},
		"office":{"os-name":"enp4s0"},
		"lab":{}}}}`
	verify := func(leaf, pattern string) error {
		rules := `{"firewall":{"backend":"kernel","table":{"web":{"family":"inet","chain":{"fwd":{"type":"filter","hook":"forward","priority":"0","policy":"accept","term":{"t":{"when":{"` +
			leaf + `":"` + pattern + `"},"then":{"drop":{}}}}}}}}}}`
		return VerifyConfig([]sdk.ConfigSection{{Root: configRootInterface, Data: interfaces}, {Root: ConfigRoot, Data: rules}})
	}
	for _, tc := range []struct{ leaf, pattern, names, group string }{
		{"input-interface", "up*", "uplink uplink.100", "up-interfaces"},
		{"output-interface", "uplink.*", "uplink.100", "uplink-interfaces"},
		{"input-interface", "off*", "office", "off-interfaces"},
	} {
		err := verify(tc.leaf, tc.pattern)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%s %q: %v", tc.leaf, tc.pattern, err)
		assert.Contains(t, refusal.Problem(), tc.leaf+` "`+tc.pattern+`"`)
		assert.Contains(t, refusal.Why(), "names that the system gives")
		assert.Equal(t, "set policy interface-group "+tc.group+" interface [ "+tc.names+
			" ], then set firewall table web chain fwd term t when "+tc.leaf+" @"+tc.group, refusal.Fix())
	}
	for _, pattern := range []string{"ppp*", "l2tp*", "lab*", "uplink"} {
		assert.NoError(t, verify("input-interface", pattern), pattern)
	}
}

// VALIDATES: a rule on a pattern that runs already refuses no commit that leaves it as it was.
// One that brings another such rule, or another interface that the pattern fits, is refused.
// PREVENTS: a router that started with such a rule and then refuses every commit.
// MUTATION: call refuseSelectedPatterns with nil in parseAndVerifyFirewallSections.
func TestPatternThatRunsRefusesNoOtherCommit(t *testing.T) {
	sections := func(ethernet, input, output string) []sdk.ConfigSection {
		return []sdk.ConfigSection{
			{Root: configRootInterface, Data: `{"interface":{"backend":"kernel","ethernet":{` + ethernet + `}}}`},
			{Root: ConfigRoot, Data: `{"firewall":{"backend":"kernel","table":{"web":{"family":"inet","chain":{` +
				`"fwd":{"type":"filter","hook":"forward","priority":"0","policy":"accept","term":{"t":{"when":{"input-interface":"` + input + `"},"then":{"drop":{}}}}},` +
				`"out":{"type":"filter","hook":"output","priority":"0","policy":"accept","term":{"u":{"when":{"output-interface":"` + output + `"},"then":{"drop":{}}}}}}}}}}`},
		}
	}
	const uplink = `"uplink":{"mac":{"match":"a0:36:9f:12:34:56"}}`
	running, err := parseConfigSections(sections(uplink, "up*", "lab"), nil)
	require.NoError(t, err)
	for _, tc := range []struct {
		name     string
		sections []sdk.ConfigSection
		refused  string
	}{
		{"another rule changes", sections(uplink, "up*", "office"), ""},
		{"the pattern is corrected", sections(uplink, "uplink", "lab"), ""},
		{"a second pattern comes", sections(uplink, "up*", "upl*"), `output-interface "upl*"`},
		{"the pattern changes", sections(uplink, "upl*", "lab"), `input-interface "upl*"`},
		{"it fits a second interface", sections(uplink+`,"upstairs":{"mac":{"match":"a0:36:9f:12:34:57"}}`, "up*", "lab"), `input-interface "up*"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseAndVerifyFirewallSections(tc.sections, running)
			if tc.refused == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.refused)
		})
	}
}

// VALIDATES: a start with a pattern that a commit refuses loads every rule, and an operator
// sees the rule, the interface and the fix. The finding goes with the next configuration.
// PREVENTS: a router that starts with no firewall at all for one rule that matches nothing.
func TestStartReportsAPatternOverASelectedInterface(t *testing.T) {
	applied := installReadbackBackend(t, backendKernel)
	start := func(pattern string) {
		t.Helper()
		var active atomic.Pointer[firewallConfig]
		require.NoError(t, configureAtStart([]sdk.ConfigSection{
			{Root: configRootInterface, Data: `{"interface":{"backend":"kernel","ethernet":{"uplink":{"mac":{"match":"a0:36:9f:12:34:56"}}}}}`},
			{Root: ConfigRoot, Data: `{"firewall":{"backend":"kernel","table":{"web":{"family":"inet","chain":{"fwd":{"type":"filter","hook":"forward","priority":"0","policy":"drop","term":{"t":{"when":{"input-interface":"` +
				pattern + `"},"then":{"drop":{}}}}}}}}}}`},
		}, &active, nil, slogutil.DiscardLogger()))
	}
	finding := func() *report.Issue {
		issues := report.Warnings()
		for i := range issues {
			if issues[i].Code == codeDoctorFirewallInterfacePattern {
				return &issues[i]
			}
		}
		return nil
	}
	t.Cleanup(func() {
		report.ClearWarning(reportSourceFirewall, codeDoctorFirewallInterfacePattern, patternSubject)
	})

	start("up*")
	require.Len(t, *applied, 1, "the start loads the table")
	found := finding()
	require.NotNil(t, found)
	assert.Contains(t, found.Message, "uplink")
	assert.Contains(t, found.Fix, "set policy interface-group up-interfaces interface [ uplink ]")

	start("ppp*")
	assert.Nil(t, finding())

	// The plugin starts again in the same daemon, after the firewall block went.
	start("up*")
	require.NotNil(t, finding())
	var active atomic.Pointer[firewallConfig]
	require.NoError(t, configureAtStart(nil, &active, nil, slogutil.DiscardLogger()))
	assert.Nil(t, finding(), "no rule runs")
}

// VALIDATES: the finding is there for a pattern that fits very many interfaces.
// PREVENTS: a report that is dropped in silence, because its text or its fix is too long.
func TestPatternReportFitsTheBus(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	var ethernet strings.Builder
	for i := range 200 {
		fmt.Fprintf(&ethernet, `,"up-%d":{"os-name":"enp%ds0"}`, i, i)
	}
	cfg, err := parseConfigSections([]sdk.ConfigSection{
		{Root: configRootInterface, Data: `{"interface":{"backend":"kernel","ethernet":{` + ethernet.String()[1:] + `}}}`},
		{Root: ConfigRoot, Data: `{"firewall":{"backend":"kernel","table":{"web":{"family":"inet","chain":{"fwd":{"type":"filter","hook":"forward","priority":"0","policy":"accept","term":{"t":{"when":{"input-interface":"up*"},"then":{"drop":{}}}}}}}}}}`},
	}, nil)
	require.NoError(t, err)
	require.Error(t, refuseSelectedPatterns(cfg, nil))
	reportSelectedPatterns(cfg, slogutil.DiscardLogger())
	found := report.Warnings()
	require.Len(t, found, 1)
	assert.Equal(t, codeDoctorFirewallInterfacePattern, found[0].Code)
	assert.Equal(t, "ze config validate", found[0].Fix)
}
