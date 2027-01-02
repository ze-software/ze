package iface

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// ruleKernel is a kernel in which each creation sets the device up, one that the creator of a
// config makes after it joined its instance. It looks at every device of the two configs of a
// commit after each change.
type ruleKernel struct {
	*joiningKernel
	// allowed holds the places each device may be up in, and the only addresses that it may have
	// there.
	allowed map[string]map[instancePlace][]string
	last    int
}

func newRuleKernel(t *testing.T, links ...fakeIface) *ruleKernel {
	t.Helper()
	k := &ruleKernel{joiningKernel: newJoiningKernel(t, links...), last: 5000}
	k.watch = k.check
	return k
}

// expect takes the places from the configs before and after a commit. A port of a bridge or a
// bond has no place of its own, so it MUST NOT be up in the default instance. A device that
// neither the running config nor Ze knows is where it is now.
func (k *ruleKernel) expect(running, candidate *ifaceConfig) {
	infos, err := k.fakeBackend.ListInterfaces()
	require.NoError(k.t, err)
	k.allowed = map[string]map[instancePlace][]string{}
	for _, cfg := range []*ifaceConfig{running, candidate} {
		for _, member := range cfg.instanceMembers(cfg.bindDevices(infos)) {
			k.allowed[member.Device] = map[instancePlace][]string{}
		}
	}
	for _, cfg := range []*ifaceConfig{running, candidate} {
		devices := cfg.bindDevices(infos)
		layout, kept := cfg.instanceLayout(devices), cfg.configuredDevices(devices)
		addresses, _, _ := cfg.desiredState(devices)
		ports := rulePorts(cfg)
		for device, places := range k.allowed {
			_, present := k.ifaces[device]
			place := layout.places[device]
			switch {
			case slices.Contains(ports, device):
			case place != (instancePlace{}) || kept[device]:
				places[place] = append(places[place], addresses[device]...)
			case cfg == running && present:
				places[instancePlace{}] = nil
			}
		}
	}
}

// rulePorts answers the ports of the bridges and bonds of cfg. In these tests an interface has
// the name of its device.
func rulePorts(cfg *ifaceConfig) []string {
	var ports []string
	for i := range cfg.Bridge {
		ports = append(ports, cfg.Bridge[i].Members...)
	}
	for i := range cfg.Bond {
		ports = append(ports, cfg.Bond[i].Members...)
	}
	return ports
}

func (k *ruleKernel) check() {
	k.t.Helper()
	for _, device := range slices.Sorted(maps.Keys(k.allowed)) {
		link, present := k.ifaces[device]
		if !present {
			continue
		}
		if link.state != LinkStateUp {
			continue
		}
		var place instancePlace
		if master := k.nameOf(link.masterIndex); link.masterIndex != 0 && master != "" {
			table, inVRF := k.tables[master]
			if !inVRF {
				continue // A port of a bridge or a bond.
			}
			place = instancePlace{Instance: master, Table: table}
		}
		addresses, may := k.allowed[device][place]
		if !may {
			k.t.Errorf("%s is up in %+v after:\n  %s", device, place, strings.Join(k.log, "\n  "))
			continue
		}
		for _, address := range k.addrs[device] {
			if !slices.Contains(addresses, address) {
				k.t.Errorf("%s is up in %+v with %s after:\n  %s", device, place, address, strings.Join(k.log, "\n  "))
			}
		}
	}
}

func (k *ruleKernel) made(name, instance string, create func() error) error {
	if _, exists := k.ifaces[name]; exists {
		return fmt.Errorf("create %s: %w", name, ErrInterfaceExists)
	}
	if err := k.write("make", name, "in", instance); err != nil {
		return err
	}
	holder, there := k.ifaces[instance]
	if instance != "" && !there {
		return fmt.Errorf("create %s: no device %s", name, instance)
	}
	if err := create(); err != nil {
		return err
	}
	k.last++
	link := k.ifaces[name]
	if parent := k.nameOf(link.parentIndex); link.linkType == linkTypeVLAN && k.ifaces[parent].state != LinkStateUp {
		delete(k.ifaces, name)
		return fmt.Errorf("create %s: %s is down", name, parent)
	}
	link.index, link.masterIndex, link.state = k.last, holder.index, LinkStateUp
	if link.linkType == TypeBond {
		link.state = LinkStateDown // Its caller sets it up once it has its ports.
	}
	k.ifaces[name] = link
	k.check()
	return nil
}

// makePair makes both ends of a veth at once, as the kernel does.
func (k *ruleKernel) makePair(name, instance, peer, peerInstance string) error {
	places := map[string]string{name: instance, peer: peerInstance}
	for end, in := range places {
		if _, exists := k.ifaces[end]; exists {
			return fmt.Errorf("create %s: %w", end, ErrInterfaceExists)
		}
		if _, there := k.ifaces[in]; in != "" && !there {
			return fmt.Errorf("create %s: no device %s", end, in)
		}
	}
	if err := k.write("make", name, "in", instance, "and", peer, "in", peerInstance); err != nil {
		return err
	}
	indexes := map[string]int{name: k.last + 1, peer: k.last + 2}
	k.last += 2
	k.ifaces[name] = fakeIface{name: name, linkType: "veth", index: indexes[name], peerIndex: indexes[peer], masterIndex: k.ifaces[instance].index, state: LinkStateUp}
	k.ifaces[peer] = fakeIface{name: peer, linkType: "veth", index: indexes[peer], peerIndex: indexes[name], masterIndex: k.ifaces[peerInstance].index, state: LinkStateUp}
	k.check()
	return nil
}

func (k *ruleKernel) CreateVeth(name, peer string) error { return k.makePair(name, "", peer, "") }

// ruleCreator makes each device in the instance of the config.
type ruleCreator struct {
	*ruleKernel
	instanceOf func(string) string
}

func (c *ruleCreator) CreateVeth(name, peer string) error {
	return c.makePair(name, c.instanceOf(name), peer, c.instanceOf(peer))
}

func (k *ruleKernel) CreatorIn(instanceOf func(string) string) DeviceCreator {
	return &ruleCreator{ruleKernel: k, instanceOf: instanceOf}
}

func (k *ruleKernel) CreateDummy(name string) error {
	return k.made(name, "", func() error { return k.fakeBackend.CreateDummy(name) })
}

func (k *ruleKernel) CreateTunnel(spec TunnelSpec) error {
	return k.made(spec.Name, "", func() error { return k.fakeBackend.CreateTunnel(spec) })
}

func (k *ruleKernel) CreateBridge(name string) error {
	return k.made(name, "", func() error { return k.fakeBackend.CreateBridge(name) })
}

func (k *ruleKernel) CreateVLAN(spec VLANSpec) error {
	return k.made(vlanName(spec), "", func() error { return k.fakeBackend.CreateVLAN(spec) })
}

func (k *ruleKernel) CreateBond(spec BondSpec) error {
	return k.made(spec.Name, "", func() error { return k.fakeBackend.CreateBond(spec) })
}

func vlanName(spec VLANSpec) string { return fmt.Sprintf("%s.%d", spec.Parent, spec.VLANID) }

func (k *ruleKernel) DeleteInterface(name string) error {
	if _, exists := k.ifaces[name]; !exists {
		return fmt.Errorf("delete %s: %w", name, ErrInterfaceNotFound)
	}
	peer := ""
	if index := k.ifaces[name].peerIndex; index != 0 {
		peer = k.nameOf(index)
	}
	if err := k.joiningKernel.DeleteInterface(name); err != nil {
		return err
	}
	delete(k.addrs, name)
	if peer != "" {
		delete(k.ifaces, peer)
		delete(k.addrs, peer)
	}
	return nil
}

func (k *ruleKernel) AddAddress(device, cidr string) error {
	if slices.Contains(k.addrs[device], cidr) {
		return fmt.Errorf("add %s to %s: %w", cidr, device, errStrict)
	}
	if err := k.joiningKernel.AddAddress(device, cidr); err != nil {
		return err
	}
	k.check()
	return nil
}

func (k *ruleKernel) RemoveAddress(device, cidr string) error {
	if !slices.Contains(k.addrs[device], cidr) {
		return fmt.Errorf("remove %s from %s: %w", cidr, device, errStrict)
	}
	if err := k.write("unaddress", device, cidr); err != nil {
		return err
	}
	if err := k.fakeBackend.RemoveAddress(device, cidr); err != nil {
		return err
	}
	if !k.hasIPv4(device) {
		k.dropRoutes(device)
	}
	return nil
}

// ListInterfaces reports the VLAN ID, as the kernel backend does.
func (k *ruleKernel) ListInterfaces() ([]InterfaceInfo, error) {
	infos, err := k.joiningKernel.ListInterfaces()
	for i := range infos {
		if infos[i].Type == linkTypeVLAN {
			infos[i].VlanID = k.vlans[infos[i].Name].VLANID
		}
	}
	return infos, err
}

func (k *ruleKernel) BridgeAddPort(bridge, port string) error {
	if err := k.write("port", port, bridge); err != nil {
		return err
	}
	if err := k.fakeBackend.BridgeAddPort(bridge, port); err != nil {
		return err
	}
	k.check()
	return nil
}

// BondAddMember takes the port down first, and the bond sets it up.
func (k *ruleKernel) BondAddMember(bond, port string, _ BondSpec) error {
	holder, there := k.ifaces[bond]
	if _, present := k.ifaces[port]; !there || !present {
		return fmt.Errorf("enslave %s to %s: %w", port, bond, ErrInterfaceNotFound)
	}
	if err := k.write("enslave", port, bond); err != nil {
		return err
	}
	k.follow(port, LinkStateDown)
	k.setMaster(port, holder.index)
	k.follow(port, LinkStateUp)
	return nil
}

// BondDelMember frees the port first, and then the bond takes it down.
func (k *ruleKernel) BondDelMember(port string) error {
	if err := k.write("release", port); err != nil {
		return err
	}
	link := k.ifaces[port]
	link.masterIndex = 0
	k.ifaces[port] = link
	k.check()
	k.follow(port, LinkStateDown)
	return nil
}

func (k *ruleKernel) BridgeDelPort(port string) error {
	if err := k.write("unport", port); err != nil {
		return err
	}
	if err := k.fakeBackend.BridgeDelPort(port); err != nil {
		return err
	}
	k.check()
	return nil
}

// state is what the kernel holds of the interfaces: their place, their state and their
// addresses in order.
func (k *ruleKernel) state() map[string]string {
	held := map[string]string{}
	for name, link := range k.ifaces {
		held[name] = fmt.Sprintf("%s in %q table %d %v", link.state, k.nameOf(link.masterIndex), k.tables[name], k.addrs[name])
		if link.loose {
			held[name] += " loose"
		}
	}
	return held
}

func (c *ruleCreator) CreateDummy(name string) error {
	return c.made(name, c.instanceOf(name), func() error { return c.fakeBackend.CreateDummy(name) })
}

func (c *ruleCreator) CreateTunnel(spec TunnelSpec) error {
	return c.made(spec.Name, c.instanceOf(spec.Name), func() error { return c.fakeBackend.CreateTunnel(spec) })
}

func (c *ruleCreator) CreateBridge(name string) error {
	return c.made(name, c.instanceOf(name), func() error { return c.fakeBackend.CreateBridge(name) })
}

func (c *ruleCreator) CreateBond(spec BondSpec) error {
	return c.made(spec.Name, c.instanceOf(spec.Name), func() error { return c.fakeBackend.CreateBond(spec) })
}

func (c *ruleCreator) CreateVLAN(spec VLANSpec) error {
	return c.made(vlanName(spec), c.instanceOf(vlanName(spec)), func() error { return c.fakeBackend.CreateVLAN(spec) })
}

// commitRun applies the operations of one commit as OnConfigOperationApply does, and undoes
// them as the executor does: one by one, the last first.
type commitRun struct {
	k                  *ruleKernel
	running, candidate *ifaceConfig
	journals           map[string]*sdk.Journal
	// holds has the commit once its first operation runs.
	holds commitHolds
	// hand is a VLAN that somebody put in red by hand, or "".
	hand string
	// sessions are the PPPoE clients that run. Each has its device in the kernel.
	sessions map[string]*PPPoEClient
	mu       sync.Mutex
	// live makes each operation use the loaded backend, for a commit that changes it.
	live bool
}

func (r *commitRun) backend() Backend {
	if r.live {
		return GetBackend()
	}
	return r.k
}

// release ends the sessions that next has in another instance, as the engine does before it
// moves a device (releaseDeparted). The device of a session goes with it.
func (r *commitRun) release(next *ifaceConfig) error {
	before := maps.Clone(r.sessions)
	err := stopMovedPPPoEClients(next, r.sessions, &r.mu, loggerPtr.Load(), r.holds["tx-instance"].onPendingSession(loggerPtr.Load()))
	for name := range before {
		if r.sessions[name] == nil {
			r.dropSession(name)
		}
	}
	return err
}

func (r *commitRun) dropSession(name string) {
	delete(r.sessions, name)
	delete(r.k.ifaces, name)
	delete(r.k.addrs, name)
}

// addStrangers puts in the kernel what no apply makes: the device of each PPPoE session of the
// running config, up with the address of the session, and the VLAN hand in red.
func (r *commitRun) addStrangers() {
	k := r.k
	r.sessions = map[string]*PPPoEClient{}
	for i := range r.running.PPPoEClient {
		entry := &r.running.PPPoEClient[i]
		place := r.running.instanceOf(entry.Name)
		r.sessions[entry.Name] = NewPPPoEClient(pppoeConfigIn(place, entry), nil, loggerPtr.Load())
		k.ifaces[entry.Name] = fakeIface{name: entry.Name, linkType: "ppp", index: 80 + i, masterIndex: k.ifaces[place.Instance].index, state: LinkStateUp}
		k.addrs[entry.Name] = []string{ruleSessionAddress}
		k.allowed[entry.Name][place] = append(k.allowed[entry.Name][place], ruleSessionAddress)
	}
	if r.hand == "" {
		return
	}
	k.ensureMaps()
	red := k.ifaces["red"]
	k.ifaces[r.hand] = fakeIface{name: r.hand, linkType: linkTypeVLAN, index: 70, parentIndex: k.ifaces["eth0"].index, masterIndex: red.index, state: LinkStateUp}
	k.vlans[r.hand] = VLANSpec{Parent: "eth0", VLANID: 7}
	k.allowed[r.hand] = map[instancePlace][]string{{Instance: "red", Table: k.tables["red"]}: nil}
}

// judged answers before and now without the devices that no undo brings back: that of a PPPoE
// session, which its client makes again, and with outside true the VLAN hand, when the undo had
// only the configs to go by. It then has to be down, and loose.
func (r *commitRun) judged(before, now map[string]string, outside bool) (want, got map[string]string) {
	want, got = maps.Clone(before), maps.Clone(now)
	for i := range r.running.PPPoEClient {
		delete(want, r.running.PPPoEClient[i].Name)
		delete(got, r.running.PPPoEClient[i].Name)
	}
	link, present := r.k.ifaces[r.hand]
	if !outside || !present || link.masterIndex != 0 {
		return want, got
	}
	assert.Equal(r.k.t, LinkStateDown, link.state, r.hand)
	assert.True(r.k.t, link.loose, r.hand)
	delete(want, r.hand)
	delete(got, r.hand)
	return want, got
}

// open is what the engine does before each operation.
func (r *commitRun) open(origin tx.ReloadOrigin) *commitHold {
	if r.holds == nil {
		r.holds = commitHolds{}
	}
	return r.holds.open("tx-instance", origin, r.candidate, r.running)
}

func (r *commitRun) apply(op *tx.ConfigOperation) error {
	var journal *sdk.Journal
	origin, err := originOf(op)
	if err != nil {
		return err
	}
	r.open(origin)
	//exhaustive:ignore
	switch op.Type {
	case operationConfigureIfaces:
		journal, err = r.configure(origin)
	case operationPlaceInterfaces:
		if err := r.release(r.candidate); err != nil {
			return err
		}
		journal, err = applyPlaceInterfaces(origin, r.candidate, r.running, r.backend())
	default:
		journal, err = applyResourceOperation(op, r.candidate, r.running, r.backend())
	}
	if err != nil {
		return err
	}
	r.journals[operationJournalKey("tx-instance", op.ID)] = journal
	return nil
}

func (r *commitRun) configure(origin tx.ReloadOrigin) (*sdk.Journal, error) {
	b := r.backend()
	if r.candidate.changesBackend(r.running) {
		var err error
		if b, _, err = backendFor(r.candidate, r.running); err != nil {
			return nil, err
		}
	}
	undo, err := newConfigUndo(r.candidate, r.running, b)
	if err != nil {
		return nil, err
	}
	if err := r.release(r.candidate); err != nil {
		return nil, err
	}
	hold := r.open(origin)
	journal := sdk.NewJournal()
	var takeBack func()
	err = journal.Record(
		func() error {
			var errs []error
			takeBack, errs = applyFor(hold, b)
			return errors.Join(errs...)
		},
		func() error {
			takeBack()
			if err := r.release(r.running); err != nil {
				return err
			}
			if err := undo.run(otherOperations{journals: r.journals, txID: "tx-instance"}, r.running); err != nil {
				return err
			}
			return undo.raise()
		},
	)
	return journal, err
}

// commit applies ops up to the first one that fails, and undoes them all.
func (r *commitRun) commit(ops []tx.ConfigOperation) []error {
	done := r.applyAll(ops)
	r.k.fail = nil
	return r.undo(done)
}

// applyAll applies ops up to the first one that fails, and answers the keys of the others.
func (r *commitRun) applyAll(ops []tx.ConfigOperation) []string {
	var done []string
	for i := range ops {
		if err := r.apply(&ops[i]); err != nil {
			break
		}
		done = append(done, operationJournalKey("tx-instance", ops[i].ID))
	}
	return done
}

// undo ends the reload too, as the engine does once every undo has run.
func (r *commitRun) undo(done []string) []error {
	var errs []error
	for _, key := range slices.Backward(done) {
		journal := r.journals[key]
		delete(r.journals, key)
		if journal != nil {
			errs = append(errs, journal.Rollback()...)
		}
	}
	r.holds.end("tx-instance", false, r.backend())
	return errs
}

const (
	ruleDum0 = `"dum0":{"unit":{"default":{"ipv4":{"address":["10.0.0.1/24","10.0.0.2/24"]}}}}`
	ruleEth0 = `"unit":{"default":{"ipv4":{"address":"10.1.0.1/24"}}`
	ruleGRE  = `"encapsulation":{"gre":{"local":{"ip":"192.0.2.1"},"remote":{"ip":"198.51.100.1"}}}`

	// ruleSmall has a dummy and a network card. ruleFull adds each kind of member that a
	// commit makes: one with an operation of its own, a VLAN, and two tunnels.
	ruleSmall = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"ethernet":{"eth0":{` + ruleEth0 + `}}}}}`
	ruleFull  = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"dum5":{"unit":{"default":{"ipv4":{"address":"10.5.0.1/24"}}}}},` +
		`"ethernet":{"eth0":{` + ruleEth0 + `,"200":{"vlan-id":"200","ipv4":{"address":"10.2.0.1/24"}}}}},` +
		`"tunnel":{"tun0":{` + ruleGRE + `,"unit":{"default":{"ipv4":{"address":"10.3.0.1/24"}}}},` +
		`"tun1":{"encapsulation":{"gre":{"local":{"ip":"192.0.2.1"},"remote":{"ip":"198.51.100.2"}}}}}}}`
	ruleNoCard = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `}}}`
	rulePort   = `{"interface":{"backend":"test","dummy":{"dum0":{}},"bridge":{"br0":{"member":["dum0"]}}}}`
	ruleNoPort = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"bridge":{"br0":{}}}}`
	ruleMoved  = `{"interface":{"backend":"test","dummy":{"dum0":{"unit":{"default":{"ipv4":{"address":"10.9.0.1/24"}}}}}}}`

	// ruleBond has a bond with two ports and a VLAN over it. ruleBondCard has a card that
	// ruleBondPort gives to the bond.
	ruleNoBond = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"ethernet":{"eth1":{},"eth2":{}}}}`
	ruleBond   = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"ethernet":{"eth1":{},"eth2":{}},` +
		`"bond":{"bond0":{"member":["eth1","eth2"],"unit":{"default":{"ipv4":{"address":"10.7.0.1/24"}},` +
		`"100":{"vlan-id":"100","ipv4":{"address":"10.8.0.1/24"}}}}}}}`
	ruleBondCard = `{"interface":{"backend":"test","ethernet":{"eth1":{"unit":{"default":{"ipv4":{"address":"10.6.0.1/24"}}}},"eth2":{}},` +
		`"bond":{"bond0":{"member":["eth2"]}}}}`
	ruleBondPort = `{"interface":{"backend":"test","ethernet":{"eth1":{},"eth2":{}},"bond":{"bond0":{"member":["eth1","eth2"]}}}}`

	// ruleVeth has a veth pair, and rulePPPoE a PPPoE client whose session has
	// ruleSessionAddress.
	ruleVeth  = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"veth":{"ve0":{"peer":"ve1","unit":{"default":{"ipv4":{"address":"10.4.0.1/24"}}}}}}}`
	rulePPPoE = `{"interface":{"backend":"test","ethernet":{"eth0":{}},"pppoe-client":{"wan0":{"source-interface":"eth0",` +
		`"authentication":{"username":"user","password":"pass"}}}}}`
	ruleSessionAddress = "100.64.0.9/32"

	ruleVLAN = `{"interface":{"backend":"test","ethernet":{"eth0":{` + ruleEth0 + `,"200":{"vlan-id":"200","ipv4":{"address":"10.2.0.1/24"}}}}},` +
		`"bridge":{"br0":{}}}}`
	ruleVLANPort = `{"interface":{"backend":"test","ethernet":{"eth0":{` + ruleEth0 + `,"200":{"vlan-id":"200"}}}},` +
		`"bridge":{"br0":{"member":["eth0.200"]}}}}`
)

func ruleInstance(name, table string, interfaces ...string) string {
	quoted := `"` + strings.Join(interfaces, `","`) + `"`
	return fmt.Sprintf(`{"network":{"instance":{%q:{"table":%q,"interface":[%s]}}}}`, name, table, quoted)
}

// ruleHandChange is the commit in which cust7, a VLAN over eth0 that somebody put in red by
// hand, loses its instance.
const ruleHandChange = "a card goes under a VLAN of somebody else"

// ruleChanges are the commits of the plans in apply-ordering.md.
func ruleChanges() map[string]instanceChange {
	full := []string{"dum0", "dum5", "eth0", "eth0.200", "tun0", "tun1"}
	red, small := ruleInstance("red", "1001", full...), ruleInstance("red", "1001", "dum0", "eth0")
	bond := []string{"bond0", "bond0.100", "dum0"}
	dum0, eth1 := ruleInstance("red", "1001", "dum0"), ruleInstance("red", "1001", "eth1")
	bothEnds, oneEnd := ruleInstance("red", "1001", "dum0", "ve0", "ve1"), ruleInstance("red", "1001", "ve0")
	cardAndVLAN, vlan := ruleInstance("red", "1001", "eth0", "eth0.200"), ruleInstance("red", "1001", "eth0.200")
	return map[string]instanceChange{
		"a new instance with new members":      {active: ruleSmall, candidate: ruleFull, from: networkNone, to: red},
		"new members of an instance":           {active: ruleSmall, candidate: ruleFull, from: small, to: red},
		"the last instance and its members go": {active: ruleFull, candidate: ruleSmall, from: red, to: networkNone},
		"the members go, the instance stays":   {active: ruleFull, candidate: ruleSmall, from: red, to: small},
		"another table":                        {active: ruleFull, candidate: ruleFull, from: red, to: ruleInstance("red", "1002", full...)},
		"to another instance, some go":         {active: ruleFull, candidate: ruleSmall, from: red, to: ruleInstance("blue", "1005", "dum0", "eth0")},
		"from another instance, some new":      {active: ruleSmall, candidate: ruleFull, from: ruleInstance("blue", "1005", "dum0", "eth0"), to: red},
		"a port joins a new instance":          {active: rulePort, candidate: ruleNoPort, from: networkNone, to: ruleInstance("red", "1001", "dum0")},
		"a member becomes a port":              {active: ruleNoPort, candidate: rulePort, from: ruleInstance("red", "1001", "dum0"), to: networkNone},
		"a card nobody configured":             {active: ruleNoCard, candidate: ruleSmall, from: networkNone, to: small},
		"a card goes from the config":          {active: ruleSmall, candidate: ruleNoCard, from: small, to: networkNone},
		"another address in an instance":       {active: ruleNoCard, candidate: ruleMoved, from: networkNone, to: dum0},
		"a bridge goes, and its port joins":    {active: rulePort, candidate: ruleNoCard, from: networkNone, to: dum0},
		"a member becomes a port of a new one": {active: ruleNoCard, candidate: rulePort, from: dum0, to: networkNone},
		"a bond goes with its VLAN":            {active: ruleBond, candidate: ruleNoBond, from: ruleInstance("red", "1001", bond...), to: networkNone},
		"a bond goes under its VLAN":           {active: ruleBond, candidate: ruleNoBond, from: ruleInstance("red", "1001", "bond0.100"), to: networkNone},
		"a bond to another instance":           {active: ruleBond, candidate: ruleBond, from: ruleInstance("red", "1001", bond...), to: ruleInstance("blue", "1005", bond...)},
		"a card becomes a port of a bond":      {active: ruleBondCard, candidate: ruleBondPort, from: eth1, to: networkNone},
		"a port of a bond joins an instance":   {active: ruleBondPort, candidate: ruleBondCard, from: networkNone, to: eth1},
		"a VLAN becomes a port, its card goes": {active: ruleVLAN, candidate: ruleVLANPort, from: cardAndVLAN, to: networkNone},
		"a port over a card joins with it":     {active: ruleVLANPort, candidate: ruleVLAN, from: networkNone, to: cardAndVLAN},
		"a VLAN becomes a port":                {active: ruleVLAN, candidate: ruleVLANPort, from: vlan, to: networkNone},
		"a VLAN that is a port joins":          {active: ruleVLANPort, candidate: ruleVLAN, from: networkNone, to: vlan},
		"a member goes to the default":         {active: ruleNoCard, candidate: ruleMoved, from: dum0, to: networkNone},
		ruleHandChange:                         {active: ruleVLAN, candidate: ruleVLAN, from: cardAndVLAN, to: ruleInstance("blue", "1005", "eth0.200")},
		"a veth pair comes":                    {active: ruleNoCard, candidate: ruleVeth, from: networkNone, to: bothEnds},
		"a veth pair goes":                     {active: ruleVeth, candidate: ruleNoCard, from: bothEnds, to: networkNone},
		"one end of a veth moves":              {active: ruleVeth, candidate: ruleVeth, from: oneEnd, to: ruleInstance("blue", "1005", "ve0")},
		"a cross-connect comes":                {active: ruleNoCard, candidate: ruleCross, from: networkNone, to: ruleCrossIn("red", "blue")},
		"a cross-connect goes":                 {active: ruleCross, candidate: ruleNoCard, from: ruleCrossIn("red", "blue"), to: networkNone},
		"the ports change their instances":     {active: ruleCross, candidate: ruleCross, from: ruleCrossIn("red", "blue"), to: ruleCrossIn("blue", "red")},
		"a PPPoE client moves":                 {active: rulePPPoE, candidate: rulePPPoE, from: ruleInstance("red", "1001", "wan0"), to: ruleInstance("blue", "1005", "wan0")},
	}
}

// startRule answers a kernel that runs the active side of change, ready to commit the other.
func startRule(t *testing.T, change *instanceChange) *commitRun {
	t.Helper()
	hand := ""
	if *change == ruleChanges()[ruleHandChange] {
		hand = "cust7"
	}
	k := newRuleKernel(t,
		fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp},
		fakeIface{name: "eth1", linkType: zeTypeEthernet, index: 3, state: LinkStateUp},
		fakeIface{name: "eth2", linkType: zeTypeEthernet, index: 4, state: LinkStateUp})
	useAsRunning(t, k, nil)
	t.Cleanup(func() { setResolverConfig(&ifaceConfig{}) }) // Before useAsRunning restores runningConfig.
	r := &commitRun{k: k, hand: hand, journals: map[string]*sdk.Journal{}}
	r.running, r.candidate = parsedConfig(t, change.active, change.from), parsedConfig(t, change.candidate, change.to)
	require.Empty(t, applyAndPublish(r.running, nil, k))
	k.expect(r.running, r.candidate)
	r.addStrangers()
	if hand != "" { // Only what the verify read says that somebody put the VLAN in red.
		require.NoError(t, r.candidate.readHeld(r.running))
	}
	k.log = nil
	return r
}

// VALIDATES: no interface that the running or the new config puts in a network instance is up
// outside it at any moment, in a commit, in a commit that fails at any write and in its undo.
// In the default instance, where one of the configs can have it, it has the addresses of that
// config only. After the undo each interface is where it was, with its state and addresses.
// PREVENTS: packets of one instance that leave with the routes of another.
//
// MUTATION, each with the commit that shows it:
//   - drop u.clear() from configUndo.run: "a new instance with new members";
//   - drop the DeleteInterface of a VLAN from clear: the same, eth0.200 goes up with eth0;
//   - drop the RemoveAddress from clear: "a port joins a new instance";
//   - drop retired from between in planMoves, or the retired test of raiseMembers: "to another
//     instance, some go", tun0 is up in the default instance;
//   - drop dropped from planMoves: the same, eth0.200 goes up with eth0;
//   - drop remakeDeleted from releaseMembers: the same, eth0.200 is not back when the
//     configure operation fails itself;
//   - give recreateManagedInterface b as its creator in remakeInterface: the same, when the
//     deletion of tun1 fails, tun0 is made in the default instance;
//   - drop undo.raise(): "a card nobody configured", eth0 stays down;
//   - drop p.ports from between in planMoves, or the test of waits from raiseMembers: "a member
//     becomes a port", dum0 is up in the default instance;
//   - drop lowerPort from releaseRemovedBridgeMembers: "a port joins a new instance", and from
//     releaseRemovedBondMembers: "a port of a bond joins an instance";
//   - drop the SetAdminDown from removeBridge: "a bridge goes, and its port joins", and drop
//     restorePorts there: the same, dum0 stays down when the deletion of br0 fails;
//   - drop the loop over u.previous from clear: "a member goes to the default", dum0 is in red
//     with 10.9.0.1/24;
//   - drop loosened from planMoves: ruleHandChange, cust7 goes up with eth0 in the default
//     instance. Drop the undo of SetVLANLoose, and cust7 is loose after the undo;
//   - drop stopPPPoEClient from stopMovedPPPoEClients: "a PPPoE client moves", wan0 is up in
//     blue with the address it had in red.
func TestMemberIsNeverUpOutsideItsInstance(t *testing.T) {
	for name, change := range ruleChanges() {
		t.Run(name, func(t *testing.T) {
			r := startRule(t, &change)
			before := r.k.state()
			ops := change.plan(t)
			for i := range ops {
				require.NoError(t, r.apply(&ops[i]), "%s after %v", ops[i].ID, r.k.log)
			}
			writes := len(r.k.log)

			t.Run("a later operation fails", func(t *testing.T) {
				r := startRule(t, &change)
				assert.Empty(t, r.commit(ops))
				want, got := r.judged(before, r.k.state(), false)
				assert.Equal(t, want, got)
				assert.Empty(t, r.journals)
			})
			for n := 1; n <= writes; n++ {
				t.Run(fmt.Sprintf("write %d fails", n), func(t *testing.T) {
					r := startRule(t, &change)
					r.k.fail = func(at int, _ string) bool { return at == n }
					assert.Empty(t, r.commit(ops))
					// The undo of two address operations gives the addresses back the other way
					// round, so their order is compared above only.
					want, got := r.judged(before, r.k.state(), false)
					assert.Equal(t, sortedState(want), sortedState(got), "%v", r.k.log)
				})
			}
		})
	}
}

// sortedState answers state with the words of each entry sorted.
func sortedState(state map[string]string) map[string]string {
	sorted := make(map[string]string, len(state))
	for name, entry := range state {
		words := strings.Fields(strings.NewReplacer("[", " ", "]", " ").Replace(entry))
		slices.Sort(words)
		sorted[name] = strings.Join(words, " ")
	}
	return sorted
}

// VALIDATES: the same for a section apply, which has no operation beside it: the undo brings
// each interface back, and it never runs outside its instance.
// PREVENTS: a rule that holds only for a commit with a plan.
//
// MUTATION: drop u.clear() from configUndo.run, and in "a port joins a new instance" dum0
// takes the addresses of red into the default instance. Drop clearAddresses from
// releaseMembers, and in "another address in an instance" dum0 is not back as it was.
func TestSectionApplyKeepsMembersInside(t *testing.T) {
	for name, change := range ruleChanges() {
		t.Run(name, func(t *testing.T) {
			r := startRule(t, &change)
			before := r.k.state()
			journal, err := r.configure(tx.ReloadOrigin{})
			require.NoError(t, err)
			assert.Empty(t, journal.Rollback())
			want, got := r.judged(before, r.k.state(), true)
			assert.Equal(t, want, got)
		})
	}
}

// VALIDATES: the same for the first apply after a start, which has no config before it: the
// kernel holds what Ze left, and nobody says what that was. An apply that fails at any write
// gives the kernel back what it held.
// PREVENTS: an interface of an instance that runs in the default one because its config was
// edited while Ze was down.
//
// MUTATION, each with the commit that shows it:
//   - drop the VLANs that made does not know from drops: "the last instance and its members
//     go", eth0.200 goes up with eth0;
//   - drop rebuildVLAN from remakeDeleted: the same, eth0.200 is not back;
//   - drop the ports from between in planMoves: "a member becomes a port";
//   - drop the test of journal.Len() where applyConfigPass asks for the port moves: "a VLAN
//     becomes a port", eth0.200 stays down;
//   - drop releaseLeft from applyConfigPass: "a port joins a new instance" fails. Drop lowerPort
//     from it, and there dum0 is up in the default instance.
func TestStartKeepsMembersInside(t *testing.T) {
	start := func(t *testing.T, change *instanceChange) *commitRun {
		t.Helper()
		r := startRule(t, change)
		instanceSocketsHeld.Store(false)
		for i := range r.running.PPPoEClient { // The device ended with the process.
			r.dropSession(r.running.PPPoEClient[i].Name)
		}
		return r
	}
	for name, change := range ruleChanges() {
		t.Run(name, func(t *testing.T) {
			r := start(t, &change)
			before := sortedState(r.k.state())
			errs, deferred := applyConfigPass(r.candidate, nil, r.k)
			require.False(t, deferred)
			require.Empty(t, errs, "%v", r.k.log)
			for device, place := range r.candidate.instanceLayout(nil).places {
				if r.candidate.isPPPoEClient(device) {
					continue // It comes with its session.
				}
				assert.Equal(t, place.Instance, r.k.instanceOf(device), device)
				assert.Equal(t, LinkStateUp, r.k.ifaces[device].state, device)
			}
			for _, port := range rulePorts(r.candidate) {
				assert.Equal(t, LinkStateUp, r.k.ifaces[port].state, port)
			}
			writes := len(r.k.log)
			for n := 1; n <= writes; n++ {
				t.Run(fmt.Sprintf("write %d fails", n), func(t *testing.T) {
					r := start(t, &change)
					r.k.fail = func(at int, _ string) bool { return at == n }
					errs, _ := applyConfigPass(r.candidate, nil, r.k)
					assert.NotEmpty(t, errs)
					assert.Equal(t, before, sortedState(r.k.state()), "%v", r.k.log)
				})
			}
		})
	}
}

// VALIDATES: the same for an undo of which any one write fails. When the undo reports no error,
// each interface is where it was, with its state and addresses.
// PREVENTS: an undo that goes on after a failure and takes a member out while it is up.
//
// MUTATION: call undoPlacement in configUndo.run after a clear that failed too, and in "a card
// nobody configured" eth0 is up in the default instance with the address of red. In ruleHandChange,
// drop the question of tightenAtHome, and cust7 goes up with eth0 in the default instance. Drop
// strays from touched, and cust7 is down, or loose, in red with no error. Drop the test of home
// from heldLink.giveBack, and cust7 is up in the default instance.
func TestUndoThatFailsKeepsMembersInside(t *testing.T) {
	for name, change := range ruleChanges() {
		t.Run(name, func(t *testing.T) {
			r := startRule(t, &change) // First: the plan binds the network cards on its kernel.
			ops := change.plan(t)
			before := sortedState(r.k.state())
			done := r.applyAll(ops)
			require.Len(t, done, len(ops))
			applied := len(r.k.log)
			require.Empty(t, r.undo(done))
			undone := len(r.k.log) - applied

			for n := 1; n <= undone; n++ {
				t.Run(fmt.Sprintf("write %d of the undo fails", n), func(t *testing.T) {
					r := startRule(t, &change)
					done := r.applyAll(ops)
					require.Len(t, r.k.log, applied)
					r.k.fail = func(at int, _ string) bool { return at == applied+n }
					if errs := r.undo(done); len(errs) == 0 {
						want, got := r.judged(before, sortedState(r.k.state()), true)
						assert.Equal(t, want, got, "%v", r.k.log)
					}
				})
			}
		})
	}
}

// VALIDATES: an undo of configure-interfaces that brings the previous config back forgets the
// other operations of its transaction only. One that fails leaves them their undo.
// PREVENTS: an address that goes and comes back after the rollback, and an undo that is lost.
//
// MUTATION: drop others.drop(), and "tx1" keeps its journal. Call it before the error of
// applyAndPublish is answered, and the second part has none.
func TestConfigUndoForgetsTheOtherOperations(t *testing.T) {
	newJournals := func() map[string]*sdk.Journal {
		return map[string]*sdk.Journal{
			operationJournalKey("tx1", "a"): sdk.NewJournal(), operationJournalKey("tx1", "b"): sdk.NewJournal(),
			operationJournalKey("tx10", "a"): sdk.NewJournal(),
		}
	}
	b := &fakeBackend{ifaces: map[string]fakeIface{}, createDummyErr: map[string]error{}}
	useAsRunning(t, b, nil)
	t.Cleanup(func() { setResolverConfig(&ifaceConfig{}) })
	previous := &ifaceConfig{Dummy: []ifaceEntry{{Name: "dum0"}}}
	undo, err := newConfigUndo(&ifaceConfig{}, previous, b)
	require.NoError(t, err)

	journals := newJournals()
	require.NoError(t, undo.run(otherOperations{journals: journals, txID: "tx1"}, previous))
	assert.Equal(t, []string{operationJournalKey("tx10", "a")}, slices.Collect(maps.Keys(journals)))

	delete(b.ifaces, "dum0")
	b.createDummyErr["dum0"] = errInstanceWrite
	journals = newJournals()
	require.Error(t, undo.run(otherOperations{journals: journals, txID: "tx1"}, previous))
	assert.Len(t, journals, 3)
}

// VALIDATES: the undo of remove-interface accepts an interface that is there already only
// when it is of the same kind and in the same instance.
// PREVENTS: a rollback that is reported as complete with another device in the place of the
// interface.
//
// MUTATION: compare found only, without now == before, and the last two cases have no error.
func TestRemovedInterfaceIsBackAsItWas(t *testing.T) {
	red := instance("red", 1001, "dum0")
	for _, tc := range []struct {
		name string
		back fakeIface
		in   string
		want int
	}{
		{"as it was", fakeIface{linkType: "dummy"}, "red", 0},
		{"another kind", fakeIface{linkType: "bridge"}, "red", 1},
		{"the default instance", fakeIface{linkType: "dummy"}, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newJoiningKernel(t, instanceLinks()...)
			cfg := instancesConfig(t, red)
			k.place(cfg, nil, nil)
			op := ifaceInterfaceOperation(operationRemoveInterface, "dum0", TypeDummy)
			creator, err := operationCreator(&op, instancesConfig(t), cfg, k)
			require.NoError(t, err)
			journal, err := applyIfaceOperation(&op, k, creator)
			require.NoError(t, err)

			tc.back.name, tc.back.index = "dum0", 40
			tc.back.masterIndex = k.ifaces[tc.in].index
			k.ifaces["dum0"] = tc.back
			assert.Len(t, journal.Rollback(), tc.want)
		})
	}
}

// VALIDATES: a commit that changes the backend and has a named instance is refused before
// anything is applied, and so is an instance on a backend that can hold none.
// PREVENTS: an instance that is made with the backend that goes, in a commit that then fails.
//
// MUTATION: drop the test of running.Backend, and "a new backend" passes. Drop the one of
// vppBackendName, and "vpp" passes.
func TestInstanceWithANewBackendRefused(t *testing.T) {
	red, none := instance("red", 1001, "dum0"), []networkinstance.Instance{}
	for _, tc := range []struct {
		name             string
		backend, running string
		instances        []networkinstance.Instance
		fix              string
	}{
		{"the same backend", "kernel", "kernel", []networkinstance.Instance{red}, ""},
		{"a new backend", "kernel", "vpp", []networkinstance.Instance{red}, "set interface backend kernel"},
		{"a new backend, no instance", "kernel", "vpp", none, ""},
		{"vpp", "vpp", "vpp", []networkinstance.Instance{red}, ""},
		{"kernel to vpp", "vpp", "kernel", []networkinstance.Instance{red}, "set interface backend vpp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := instancesConfig(t, tc.instances...)
			cfg.Backend = tc.backend
			err := cfg.refuseInstanceBackend(&ifaceConfig{Backend: tc.running})
			if tc.fix == "" {
				require.NoError(t, err)
				return
			}
			var refusal *opererr.Error
			require.ErrorAs(t, err, &refusal)
			assert.Equal(t, tc.fix, refusal.Fix())
		})
	}
	cfg := instancesConfig(t, red)
	cfg.Backend = kernelBackendName
	require.NoError(t, cfg.refuseInstanceBackend(nil), "nothing runs")
}

// VALIDATES: `ze config validate` judges a config that has a `network` section and no
// `interface` section. One with no named instance is accepted on every platform.
// PREVENTS: a config that validates, and that the commit refuses.
//
// MUTATION: answer nil without an interface section in verifyIfaceConfig, and the instance
// with no table passes.
func TestVerifyWithoutAnInterfaceSection(t *testing.T) {
	section := func(data string) []sdk.ConfigSection {
		return []sdk.ConfigSection{{Root: networkinstance.ConfigRoot, Data: data}}
	}
	require.NoError(t, verifyIfaceConfig(section(networkNone)))
	require.NoError(t, verifyIfaceConfig([]sdk.ConfigSection{{Root: configRootPolicy, Data: "{}"}}))
	require.Error(t, verifyIfaceConfig(section(`{"network":{"instance":{"red":{}}}}`)))

	onVPP := append(section(networkRed), sdk.ConfigSection{Root: configRootInterface, Data: `{"interface":{"backend":"vpp"}}`})
	require.NoError(t, verifyIfaceConfig(onVPP))
}

// VALIDATES: after a failed apply the bond counts are those of the config that still runs:
// during the apply, after it, and when the reload has ended.
// PREVENTS: a bond that is reported as degraded for members that only the failed config had.
//
// MUTATION: drop setResolverConfig from the failure of applyOrRepublish, and the count is 2
// at the end of the reload.
func TestFailedApplyRestoresTheBondCounts(t *testing.T) {
	isolateMetricObjects(t)
	b := &fakeBackend{ifaces: map[string]fakeIface{}, createDummyErr: map[string]error{"dum0": errInstanceWrite}}
	useAsRunning(t, b, nil)
	t.Cleanup(func() {
		setResolverConfig(&ifaceConfig{})
	})
	bond := func(members ...string) []bondEntry {
		return []bondEntry{{Name: "bond0", Members: members}}
	}
	running := &ifaceConfig{Bond: bond("eth1")}
	failing := &ifaceConfig{Bond: bond("eth1", "eth2"), Dummy: []ifaceEntry{{Name: "dum0"}}}
	configured := func() (float64, bool) {
		t.Helper()
		count, known := scrapeSubjects(t)[membersLine("bond0", memberConfigured)]
		return count, known
	}
	settleMetricObjects(running)
	require.NotEmpty(t, applyOrRepublish(failing, running, running, b))
	count, known := configured()
	assert.True(t, known)
	assert.InDelta(t, 1, count, 0)
	settleMetricObjects(runningConfig.Load())
	count, known = configured()
	assert.True(t, known)
	assert.InDelta(t, 1, count, 0)

	require.NotEmpty(t, applyOrRepublish(failing, nil, nil, b))
	settleMetricObjects(runningConfig.Load())
	_, known = configured()
	assert.False(t, known)
}
