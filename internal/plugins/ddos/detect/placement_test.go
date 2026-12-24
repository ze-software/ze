package detect

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/trafficstat"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/instanceroutes"
)

// The devices of the placement tests. The two VRF devices have the names of their
// instances.
const (
	instanceRed  = "red"
	instanceBlue = "blue"
	cardMain     = "eth0"
	cardRed      = "eth1"
	cardBlue     = "eth2"
	masterRed    = 10
	masterBlue   = 11
	masterBridge = 20
)

// The victims of the placement tests: an address of the default instance and of red, and
// one of red alone.
var inBoth, inRed = netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")

// placementBackend has inBoth in the default instance and in red, and inRed in red alone.
func placementBackend() *instanceroutes.Backend {
	return &instanceroutes.Backend{
		Local: map[string][]netip.Addr{networkinstance.DefaultName: {inBoth}, instanceRed: {inBoth, inRed}},
		Fail:  map[string]error{},
		Links: map[string]iface.InterfaceInfo{
			cardMain:     {Index: 2},
			cardRed:      {Index: 3, MasterIndex: masterRed},
			cardBlue:     {Index: 4, MasterIndex: masterBlue},
			instanceRed:  {Index: masterRed, Type: vrfnet.LinkKindVRF},
			instanceBlue: {Index: masterBlue, Type: vrfnet.LinkKindVRF},
		},
		Interfaces: map[string][]string{instanceRed: {cardRed}, instanceBlue: {cardBlue}},
	}
}

// VALIDATES: spec-vrf-4a AC-12 -- the instance the attacked device is in decides the
// direction, and it alone is asked. An address of red is a forwarded host for an attack
// that comes in on a card of the main table or of blue. A device whose counter can hold the
// packets of two instances is not placed, and every instance is asked in order.
// PREVENTS: an attack on a forwarded host that counts as local, because another instance
// has the address on an interface: the FlowSpec responder then announces nothing.
//
// MUTATION: classifyDirection: remove the call of instanceOfDevice. The first four rows go
// red. instanceOfDevice: remove the test of a VRF device, of the master, or of the VLANs,
// and the row that names it goes red.
func TestDDoSDirectionFollowsTheAttackedDevice(t *testing.T) {
	const (
		selected   = "uplink"
		device     = "eth3"
		bridgePort = "eth4"
		vlanParent = "eth5"
		redParent  = "eth6"
		notJoined  = "eth7"
	)
	backend := placementBackend()
	backend.Links[device] = iface.InterfaceInfo{Index: 5, MasterIndex: masterRed}
	backend.Links[bridgePort] = iface.InterfaceInfo{Index: 6, MasterIndex: masterBridge}
	backend.Links[vlanParent] = iface.InterfaceInfo{Index: 7}
	backend.Links[vlanParent+".100"] = iface.InterfaceInfo{Index: 8, MasterIndex: masterRed}
	backend.Links[redParent] = iface.InterfaceInfo{Index: 9, MasterIndex: masterRed}
	backend.Links[notJoined] = iface.InterfaceInfo{Index: 12}
	backend.Interfaces[instanceRed] = []string{cardRed, selected, vlanParent + ".100", redParent, notJoined, "absent0"}
	instanceroutes.Load(t, backend, instanceBlue, instanceRed)
	t.Cleanup(iface.SetResolverMappingForConsumerTest(map[string]string{selected: device}))

	d := &detector{lastRates: []trafficstat.InterfaceEntry{
		{Name: vlanParent + ".100"}, {Name: redParent + ".200"},
	}}
	const main = networkinstance.DefaultName
	everyOne := []string{main, instanceBlue, instanceRed}
	for _, tc := range []struct {
		name      string
		device    string
		victim    netip.Addr
		direction ddosevent.Direction
		instance  string
		asked     []string
	}{
		{"card of the main table", cardMain, inRed, ddosevent.DirectionRemote, "", []string{main}},
		{"card of blue", cardBlue, inBoth, ddosevent.DirectionRemote, "", []string{instanceBlue}},
		{"card of red, address in both", cardRed, inBoth, ddosevent.DirectionLocal, instanceRed, []string{instanceRed}},
		{"card of red with a selector", device, inBoth, ddosevent.DirectionLocal, instanceRed, []string{instanceRed}},
		{"card of the main table, own address", cardMain, inBoth, ddosevent.DirectionLocal, "", []string{main}},
		{"VRF device", instanceRed, inBoth, ddosevent.DirectionLocal, instanceRed, []string{instanceRed}},
		{"port of a bridge", bridgePort, inRed, ddosevent.DirectionLocal, instanceRed, everyOne},
		{"parent of a VLAN in red", vlanParent, inRed, ddosevent.DirectionLocal, instanceRed, everyOne},
		{"card of red under a VLAN of main", redParent, inBoth, ddosevent.DirectionLocal, "", []string{main}},
		{"member the kernel has elsewhere", notJoined, inRed, ddosevent.DirectionLocal, instanceRed, everyOne},
		{"device that is gone", "eth9", inRed, ddosevent.DirectionLocal, instanceRed, everyOne},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend.Asked = nil
			direction, instance := d.classifyDirection(tc.device, netip.PrefixFrom(tc.victim, tc.victim.BitLen()))
			if direction != tc.direction || instance != tc.instance {
				t.Errorf("%s on %s = %s in %q, want %s in %q", tc.victim, tc.device, direction, instance, tc.direction, tc.instance)
			}
			if !slices.Equal(backend.Asked, tc.asked) {
				t.Errorf("asked %v, want %v", backend.Asked, tc.asked)
			}
		})
	}
}

// VALIDATES: a PPPoE client in red sends and receives through a card of the main table, so
// the counter of that card holds packets of red too, and every instance is asked. A card of
// red is still placed.
// PREVENTS: an attack on the address of a PPPoE client in red that counts as forwarded.
//
// MUTATION: instanceOfDevice: remove the test of encapsulated.
func TestDDoSDirectionOfACardThatCarriesPPPoE(t *testing.T) {
	const client = "isp1"
	backend := placementBackend()
	backend.Links[client] = iface.InterfaceInfo{Index: 5, MasterIndex: masterRed}
	backend.Interfaces[instanceRed] = []string{cardRed, client}
	instanceroutes.Load(t, backend, instanceBlue, instanceRed)
	t.Cleanup(iface.SetPPPoEClientsForConsumerTest(client))

	d := &detector{}
	for device, asked := range map[string][]string{
		cardMain: {networkinstance.DefaultName, instanceBlue, instanceRed},
		cardRed:  {instanceRed},
	} {
		backend.Asked = nil
		direction, instance := d.classifyDirection(device, netip.PrefixFrom(inRed, inRed.BitLen()))
		if direction != ddosevent.DirectionLocal || instance != instanceRed {
			t.Errorf("on %s = %s in %q, want local in red", device, direction, instance)
		}
		if !slices.Equal(backend.Asked, asked) {
			t.Errorf("on %s asked %v, want %v", device, backend.Asked, asked)
		}
	}
}

// VALIDATES: with no named instance the detector asks the default one, once, and does not
// read the attacked device.
// PREVENTS: more kernel requests during an attack on a router that has no instance.
//
// MUTATION: classifyDirection: call instanceOfDevice without the test of len(named).
func TestDDoSDirectionWithoutInstances(t *testing.T) {
	backend := placementBackend()
	instanceroutes.Load(t, backend)
	d := &detector{}
	for victim, want := range map[netip.Addr]ddosevent.Direction{
		inBoth: ddosevent.DirectionLocal, inRed: ddosevent.DirectionRemote,
	} {
		backend.Asked = nil
		direction, instance := d.classifyDirection(cardMain, netip.PrefixFrom(victim, victim.BitLen()))
		if direction != want || instance != "" {
			t.Errorf("%s = %s in %q, want %s", victim, direction, instance, want)
		}
		if !slices.Equal(backend.Asked, []string{networkinstance.DefaultName}) {
			t.Errorf("%s: asked %v, want the default instance once", victim, backend.Asked)
		}
	}
	if backend.LinkReads != 0 {
		t.Errorf("%d devices were read, want none", backend.LinkReads)
	}
}

// VALIDATES: the read of a placed instance that fails is reported with the name of the
// instance, and the victim counts as remote.
// PREVENTS: a failed read taken for "not local" without a word.
//
// MUTATION: directionIn: remove the call of reportDirectionFallback.
func TestDDoSDirectionReportsAFailedReadOfThePlacedInstance(t *testing.T) {
	backend := placementBackend()
	backend.Fail[instanceRed] = errors.New("table unread")
	instanceroutes.Load(t, backend, instanceBlue, instanceRed)
	message := raisedDirectionFallback(t, cardRed, inRed)
	if !strings.Contains(message, "network instance red: table unread") {
		t.Errorf("the report does not name the instance: %q", message)
	}
}

// VALIDATES: with no interface backend the report gives that error once, and not again for
// each network instance.
// PREVENTS: a report that repeats one cause for every instance until the text is cut.
//
// MUTATION: classifyDirection: remove the test of iface.ErrNoBackendLoaded.
func TestDDoSDirectionWithoutABackendIsReportedOnce(t *testing.T) {
	registry, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: instanceBlue, TableID: 1002}, {Name: instanceRed, TableID: 1001},
	})
	if err != nil {
		t.Fatal(err)
	}
	previous := networkinstance.GetRegistry()
	networkinstance.SetRegistry(registry)
	t.Cleanup(func() { networkinstance.SetRegistry(previous) })
	if iface.GetBackend() != nil {
		t.Fatal("an earlier test left an interface backend loaded")
	}

	message := raisedDirectionFallback(t, cardMain, inRed)
	if !strings.Contains(message, iface.ErrNoBackendLoaded.Problem()) {
		t.Errorf("the report does not give the cause: %q", message)
	}
	if strings.Contains(message, "network instance") {
		t.Errorf("the report repeats the cause for an instance: %q", message)
	}
}

// raisedDirectionFallback classifies the victim of an attack on device, checks that it is
// remote, and answers the one report about the read that failed.
func raisedDirectionFallback(t *testing.T, device string, victim netip.Addr) string {
	t.Helper()
	publisher := &detectStubPublisher{}
	queue := issuequeue.Start(publisher)
	t.Cleanup(queue.Stop)
	d := &detector{}
	d.setIssueQueue(queue)
	if direction, instance := d.classifyDirection(device, netip.PrefixFrom(victim, victim.BitLen())); direction != ddosevent.DirectionRemote || instance != "" {
		t.Errorf("%s = %s in %q, want remote", victim, direction, instance)
	}
	queue.Flush()
	raised := publisher.raisedByCode(codeDoctorDDoSDetectDirectionFallback)
	if len(raised) != 1 {
		t.Fatalf("%d reports for a read that failed, want 1", len(raised))
	}
	return raised[0].Message
}
