// VALIDATES: spec-ospf-ext-16 -- the RFC 4552 installer follows each adjacency. A Hello
// arriving through the engine's real receive path installs an outbound SA keyed on the
// neighbor's link-local before the neighbor state machine runs, the dead-interval expiry
// removes it, and an interface state machine restart removes every neighbor's.
// PREVENTS: the installer's neighbor methods being complete and uncalled, which leaves
// every unicast Database Description, Link State Request, Link State Update and
// acknowledgement this router sends with a policy that resolves no state, so the kernel
// drops it and the adjacency never passes ExStart.

package ospf

import (
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	ospfiface "github.com/ze-software/ze/internal/plugins/ospf/iface"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
	"github.com/ze-software/ze/internal/plugins/ospf/wire"
)

// ipsecNeighborLinkLocal is the neighbor's link-local, the source of the Hello it sends and
// the destination of every unicast packet this router answers with.
var ipsecNeighborLinkLocal = netip.MustParseAddr("fe80::2")

// ipsecV6Config is an IPv6-family config with ESP on eth0. deadInterval is the interface
// dead interval in seconds: 1 for a test that waits for the expiry, the default otherwise.
func ipsecV6Config(t *testing.T, deadInterval string) ospfConfig {
	t.Helper()
	leaves := `"area":"0","network-type":"point-to-point"`
	if deadInterval != "" {
		leaves += `,"dead-interval":"` + deadInterval + `"`
	}
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","address-family":{"ipv6":{"areas":{"area":{"0":{"area-id":"0"}}},`+
		`"interfaces":{"interface":{"eth0":{`+leaves+`,"ipsec":{"protocol":"esp","spi":256,"algorithm":"sha256","key":"`+hexKey(32)+`"}}}}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	if cfg.V6 == nil {
		t.Fatal("address-family ipv6 was not parsed into cfg.V6")
	}
	return *cfg.V6
}

// newIPsecV6Engine builds the IPv6-family engine the way register_multiaf.go spawns it: the
// real ospfv3 transport over an in-memory backend, and the RFC 4552 installer attached
// before any interface opens, with the kernel replaced by fakeDP. It opens eth0, which
// installs the interface's own states, and returns the engine and the fake.
func newIPsecV6Engine(t *testing.T, cfg ospfConfig) (*engine, *fakeDP) {
	t.Helper()
	fake := &fakeDP{}
	v6transport := ospfv3transport.New(&fakeV6Backend{})
	eng := newEngineWithCodecAF(v6transport, v6Codec{}, afIPv6Unicast)
	inst := newIPsecInstaller(nil, nil)
	inst.dpSource = func() (ipsecDataplane, error) { return fake, nil }
	inst.setTransportSource(v6transport.InterfaceSource)
	inst.setSocketProtector(func(string, dataplane.SocketIPsec) error { return nil }) // fakeV6Backend opens no socket
	eng.installIPsecHooks(inst)
	eng.setConfig(cfg)
	if err := eng.openInterfaces(); err != nil {
		t.Fatalf("openInterfaces: %v", err)
	}
	t.Cleanup(eng.shutdown)
	if _, ok := eng.ipsec.status("eth0"); !ok {
		t.Fatal("eth0 is not protected after openInterfaces")
	}
	if _, ok := fake.installedTo(ipsecNeighborLinkLocal); ok {
		t.Fatal("a neighbor SA exists before any Hello arrived")
	}
	return eng, fake
}

// helloFromNeighbor feeds one OSPFv3 Hello from the neighbor at fe80::2 through the engine's
// receive path, as the ospfv3 transport would deliver it. deadInterval MUST match the
// interface's, or the interface state machine drops the Hello before any neighbor exists.
func helloFromNeighbor(t *testing.T, eng *engine, deadInterval uint16) {
	t.Helper()
	ifindex := 0
	transport, isV3 := eng.transport.(*ospfv3transport.Transport)
	if !isV3 {
		t.Fatalf("engine transport is %T, not the OSPFv3 transport", eng.transport)
	}
	if _, index, ok := transport.InterfaceSource("eth0"); ok {
		ifindex = index
	}
	if ifindex == 0 {
		t.Fatal("eth0 has no ifindex")
	}
	dispatchHelloV6(t, eng, ifindex, ridOf("10.0.0.2"), types.BackboneArea, ipsecNeighborLinkLocal, ospfv3transport.AllSPFRouters, ospfv3packet.Hello{
		InterfaceID:        2,
		Priority:           1,
		Options:            ospfv3types.OptE | ospfv3types.OptV6 | ospfv3types.OptR,
		HelloInterval:      DefaultHelloInterval,
		RouterDeadInterval: deadInterval,
	})
}

// requireNeighborSA asserts the outbound SA keyed on the neighbor's link-local is installed.
func requireNeighborSA(t *testing.T, fake *fakeDP) {
	t.Helper()
	dir, ok := fake.installedTo(ipsecNeighborLinkLocal)
	if !ok {
		t.Fatalf("no SA installed with Dst %s after the neighbor's Hello", ipsecNeighborLinkLocal)
	}
	if dir != dataplane.SADirOut {
		t.Fatalf("neighbor SA Dir = %v, want out", dir)
	}
}

// waitNeighborSARemoved polls for the removal of the neighbor's SA, which the dead-interval
// expiry performs from the interface state machine's own goroutine.
func waitNeighborSARemoved(t *testing.T, fake *fakeDP) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if fake.removedTo(ipsecNeighborLinkLocal) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("SA with Dst %s was not removed", ipsecNeighborLinkLocal)
}

func TestIPsecNeighborSAFollowsHelloAndDeadInterval(t *testing.T) {
	// RFC 4552 §9: "the routing module must install the corresponding SPD/SAD entries
	// before starting these exchanges". The Hello that creates the neighbor installs its
	// outbound SA, keyed on the Hello's source, before the neighbor state machine can send
	// it a Database Description.
	eng, fake := newIPsecV6Engine(t, ipsecV6Config(t, "1"))
	helloFromNeighbor(t, eng, 1)
	requireNeighborSA(t, fake)

	// The interface's dead interval is 1 second. Nothing else arrives from the neighbor,
	// so the state machine drops it and the SA goes with it.
	waitNeighborSARemoved(t, fake)
	if _, ok := eng.ipsec.status("eth0"); !ok {
		t.Fatal("eth0 lost its own protection with the neighbor")
	}
}

func TestIPsecNeighborSAsClearedOnInterfaceRestart(t *testing.T) {
	cfg := ipsecV6Config(t, "")
	eng, fake := newIPsecV6Engine(t, cfg)
	helloFromNeighbor(t, eng, DefaultDeadInterval)
	requireNeighborSA(t, fake)

	// A changed dead interval restarts the interface state machine, which drops every
	// neighbor as one InterfaceDown while the interface's own protection stays installed.
	eng.reconcile(ipsecV6Config(t, "30"))
	if !fake.removedTo(ipsecNeighborLinkLocal) {
		t.Fatalf("SA with Dst %s survived the interface restart", ipsecNeighborLinkLocal)
	}
	if _, ok := eng.ipsec.status("eth0"); !ok {
		t.Fatal("eth0 lost its own protection on the restart")
	}
	if fake.removedTo(netip.MustParseAddr("fe80::1")) {
		t.Fatal("the interface's own inbound SA was removed by the restart")
	}
}

// TestIPsecPacketOfAClosedSocketIsDropped gives the engine one Hello from its receive queue,
// once with the socket it came in on open and once with that socket closed.
//
// VALIDATES: the Hello of the open socket makes a neighbor, and that of the closed one does
// nothing.
// PREVENTS: a clear packet that waited in the queue while the interface got its IPsec, and
// that OSPF then accepts (RFC 4552 Section 3).
func TestIPsecPacketOfAClosedSocketIsDropped(t *testing.T) {
	for _, closed := range []bool{false, true} {
		t.Run("closed "+strconv.FormatBool(closed), func(t *testing.T) {
			eng, fake := newIPsecV6Engine(t, ipsecV6Config(t, ""))
			transport, ok := eng.transport.(*ospfv3transport.Transport)
			if !ok {
				t.Fatalf("the engine has the transport %T, want the one of OSPFv3", eng.transport)
			}
			_, ifindex, ok := transport.InterfaceSource("eth0")
			if !ok {
				t.Fatal("eth0 is not open")
			}
			hello := ospfv3packet.Packet{
				Header: ospfv3packet.Header{
					Type: ospfv3packet.PacketTypeHello, RouterID: ospfv3types.RouterID(ridOf("10.0.0.2")), AreaID: ospfv3types.AreaID(types.BackboneArea),
				},
				Hello: &ospfv3packet.Hello{
					InterfaceID: 2, Priority: 1, Options: ospfv3types.OptE | ospfv3types.OptV6 | ospfv3types.OptR,
					HelloInterval: DefaultHelloInterval, RouterDeadInterval: DefaultDeadInterval,
				},
			}
			payload := make([]byte, hello.EncodedLen())
			hello.WriteTo(payload, 0)
			ospfv3packet.FinalizePacketChecksum(ipsecNeighborLinkLocal, ospfv3transport.AllSPFRouters, payload)

			socket := make(chan struct{})
			if closed {
				close(socket)
			}
			queue := make(chan wire.RawPacket, 1)
			queue <- wire.RawPacket{
				IfIndex: ifindex, Src: ipsecNeighborLinkLocal, Dst: ospfv3transport.AllSPFRouters, HopLimit: 1, Payload: payload, Closed: socket,
			}
			close(queue)
			eng.receivePackets(queue)

			if _, installed := fake.installedTo(ipsecNeighborLinkLocal); installed == closed {
				t.Fatalf("the engine took the Hello: %v, want %v", installed, !closed)
			}
		})
	}
}

// closingTransport runs during and after around the close of the engine's transport.
type closingTransport struct {
	*ospfv3transport.Transport
	during, after func()
}

func (c closingTransport) Close() {
	c.during()
	c.Transport.Close()
	c.after()
}

// TestIPsecShutdownTakesALateWarningBack makes the protection of eth0 fail while the
// transport closes, as a rescan that began before the close does.
//
// VALIDATES: the shutdown takes the warning of that failure back.
// PREVENTS: ze doctor that reports an interface as down for want of IPsec after OSPF is gone.
func TestIPsecShutdownTakesALateWarningBack(t *testing.T) {
	reports := &ipsecReports{recordedIssues: &recordedIssues{}}
	reports.queue = useIssuePublisher(t, reports)
	eng, v6transport, trace := newIPsecTraceEngine(t, ipsecV6Config(t, ""))
	eng.transport = closingTransport{v6transport, func() {
		trace.refuse(stepSA)
		if err := eng.ipsec.secure(1, "eth0"); err == nil {
			t.Error("eth0 is secured although the kernel refuses its SA")
		}
	}, func() {}}
	eng.shutdown()
	if got := reports.withCode(codeOSPFv3IPsecInterfaceDown); len(got) != 1 {
		t.Fatalf("raised %d warnings, want 1", len(got))
	}
	if got := reports.clears(); len(got) != 1 {
		t.Fatalf("the shutdown took back %q, want the one warning", got)
	}
}

// TestLateInterfaceUpStartsNothing reports eth0 open after the transport closed it, as an
// open that ends while the transport closes does.
//
// VALIDATES: the interface's runtime does not run.
// PREVENTS: Hello and inactivity tasks that nothing stops after the shutdown. The guard is
// the InterfaceOpen check in startInterfaceLocked.
func TestLateInterfaceUpStartsNothing(t *testing.T) {
	eng, v6transport, _ := newIPsecTraceEngine(t, ipsecV6Config(t, ""))
	eng.transport = closingTransport{v6transport, func() {}, func() { eng.onInterfaceUp(1, "eth0") }}
	if err := eng.openInterfaces(); err != nil {
		t.Fatalf("openInterfaces: %v", err)
	}
	state := func() ospfiface.State {
		eng.mu.Lock()
		defer eng.mu.Unlock()
		return eng.interfaces["eth0"].State()
	}
	if got := state(); got != ospfiface.StatePointToPoint {
		t.Fatalf("eth0 is in state %v, want point-to-point", got)
	}
	eng.shutdown()
	if got := state(); got != ospfiface.StateDown {
		t.Fatalf("eth0 is in state %v after the shutdown, want down", got)
	}
}
