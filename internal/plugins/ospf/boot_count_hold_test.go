// Design: docs/architecture/ospf/ospf-12-auth.md -- which interfaces wait for the boot count, and for how long.
// Related: instance.go -- startInterfaceLocked, startHeldInterfaces and silentInterfaces, the waiting list.
// Related: gr_restarter.go -- originateUnplannedGraceLSAs and endRestart, the hold of an unplanned restart.
// Related: virtual_link.go -- receiveTargetLocked and virtualLinkTargetLocked, which refuse packets on a waiting interface.
// Related: boot_count_test.go -- the start, the reload and the warning, and the slow state client.
//
// VALIDATES: the interfaces that need no boot count wait no longer than the grace period of
// an unplanned restart; a waiting interface receives nothing; an interface that never sends
// waits for nothing and is never named as waiting.
// PREVENTS: a full disk that silences a whole OSPF instance for good, and a database
// exchange that starts before the Grace-LSA and ends the adjacency the restart wants to keep.
package ospf

import (
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	ospfiface "github.com/ze-software/ze/internal/plugins/ospf/iface"
	ospfpacket "github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// mixedConfig is a config whose broadcast eth0 signs with an extended-sequence chain and
// whose point-to-point eth1 has no authentication. lo0 only advertises its address.
const mixedConfig = `{"ospf":{"router-id":"10.0.0.1",` +
	`"areas":{"area":{"0":{"area-id":"0"}}},` +
	`"key-chains":{"kc1":{"name":"kc1","extended-sequence":true,"key":{"1":{"key-id":"1","algorithm":"hmac-sha-256","secret":"key"}}}},` +
	`"interfaces":{"interface":{` +
	`"lo0":{"area":"0","network-type":"loopback"},` +
	`"eth0":{"area":"0","network-type":"broadcast","hello-interval":1,"authentication":{"mode":"md5","key-chain":"kc1"}},` +
	`"eth1":{"area":"0","network-type":"point-to-point","hello-interval":1}}}}}`

// sentByInterfaceBackend is a fakeBackend that records what leaves on each interface. Safe
// for concurrent use.
type sentByInterfaceBackend struct {
	fakeBackend
	sentMu sync.Mutex
	sent   map[string][][]byte
	// onGraceLSA, when set, runs once, inside the send of the first Grace-LSA.
	onGraceLSA func()
}

// record keeps raw as sent on the interface name, and answers onGraceLSA when raw is the
// packet that runs it.
func (b *sentByInterfaceBackend) record(name string, raw []byte) func() {
	b.sentMu.Lock()
	defer b.sentMu.Unlock()
	if b.sent == nil {
		b.sent = map[string][][]byte{}
	}
	b.sent[name] = append(b.sent[name], slices.Clone(raw))
	if b.onGraceLSA == nil {
		return nil
	}
	// packets reports a packet that does not decode.
	decoded, err := ospfpacket.DecodePacket(slices.Clone(raw))
	if err != nil {
		return nil
	}
	if !carriesGraceLSA(decoded) {
		return nil
	}
	run := b.onGraceLSA
	b.onGraceLSA = nil
	return run
}

func (b *sentByInterfaceBackend) OpenInterface(name string, drops transport.DropRecorder) (transport.InterfaceHandle, error) {
	handle, err := b.fakeBackend.OpenInterface(name, drops)
	if err != nil {
		return nil, err
	}
	return &sentByInterfaceHandle{InterfaceHandle: handle, name: name, backend: b}, nil
}

// packets decodes what left on the interface name, in order.
func (b *sentByInterfaceBackend) packets(t *testing.T, name string) []ospfpacket.Packet {
	t.Helper()
	b.sentMu.Lock()
	raws := slices.Clone(b.sent[name])
	b.sentMu.Unlock()
	packets := make([]ospfpacket.Packet, 0, len(raws))
	for _, raw := range raws {
		decoded, err := ospfpacket.DecodePacket(raw)
		if err != nil {
			t.Fatalf("a packet sent on %s does not decode: %v", name, err)
		}
		packets = append(packets, decoded)
	}
	return packets
}

// requireNothingSent fails if a packet left on one of names.
func (b *sentByInterfaceBackend) requireNothingSent(t *testing.T, when string, names ...string) {
	t.Helper()
	for _, name := range names {
		if sent := b.packets(t, name); len(sent) != 0 {
			t.Fatalf("OSPF sent %d packets on %s %s, the first of type %d, want none", len(sent), name, when, sent[0].Header.Type)
		}
	}
}

type sentByInterfaceHandle struct {
	transport.InterfaceHandle
	name    string
	backend *sentByInterfaceBackend
}

func (h *sentByInterfaceHandle) Send(_ netip.Addr, raw []byte) error {
	if run := h.backend.record(h.name, raw); run != nil {
		run()
	}
	return nil
}

// openRecordedEngine answers an OSPFv2 engine that runs text over client, and the backend
// that records what it sends. With unplanned set it supports unplanned graceful restarts. The
// caller MUST call shutdown on the engine once.
func openRecordedEngine(t *testing.T, client *slowStateClient, text string, unplanned bool) (*engine, *sentByInterfaceBackend) {
	t.Helper()
	backend := &sentByInterfaceBackend{}
	eng := newEngine(transport.New(backend))
	eng.state = client
	eng.setConfig(parsedConfig(t, text))
	if unplanned {
		gr := grTestConfig()
		gr.RestarterSupport = grSupportPlannedAndUnplanned
		eng.gr.configure(gr)
	}
	addressedTopology(eng)
	if err := eng.openInterfaces(); err != nil {
		eng.shutdown()
		t.Fatalf("openInterfaces: %v", err)
	}
	return eng, backend
}

// deliverPeerHello hands the engine a Hello that router 10.0.0.2 sends on the interface name
// and that lists this router. It is signed with the sequence number sequence, or not at all
// when sequence is 0.
func deliverPeerHello(t *testing.T, eng *engine, backend *sentByInterfaceBackend, name string, sequence uint64) {
	t.Helper()
	source := netip.MustParseAddr("10.0.0.2")
	hello := ospfpacket.Hello{
		HelloInterval: uint16(bootCountHelloInterval / time.Second),
		DeadInterval:  uint32(DefaultDeadInterval),
		Options:       types.OptionE,
		Priority:      1,
		Neighbors:     []types.RouterID{ridOf("10.0.0.1")},
	}
	p := ospfpacket.Packet{
		Header: ospfpacket.Header{Type: ospfpacket.PacketTypeHello, RouterID: ridOf("10.0.0.2"), AreaID: types.BackboneArea},
		Hello:  &hello,
	}
	if sequence != 0 {
		p.Header.AuType = ospfpacket.AuTypeCryptographicESN
	}
	payload := make([]byte, p.EncodedLen())
	payload = payload[:p.WriteTo(payload, 0)]
	if sequence != 0 {
		signed, err := ospfpacket.Sign(payload, ospfpacket.AuTypeCryptographicESN,
			ospfpacket.AuthKey{KeyID: 1, Algorithm: ospfpacket.AuthHMACSHA256, Secret: []byte("key")}, sequence, source.As4())
		if err != nil {
			t.Fatalf("Sign: %v", err)
		}
		payload = signed
	}
	eng.dispatch.dispatch(transport.RawPacket{IfIndex: vlIfindex(t, &backend.fakeBackend, name), Src: source, Payload: payload})
	synctest.Wait()
}

// TestGraceEndStartsTheInterfacesThatSignNothing: an unplanned restart that cannot be
// announced, because the boot count is never saved, holds every interface until its grace
// period ends and no longer. The interface without authentication then sends Hellos, the
// signed one stays silent until the count arrives, and no Grace-LSA leaves for a restart that
// is over. The disk answers no other write either, so the one that clears the restart fact
// does not hold the interfaces back.
func TestGraceEndStartsTheInterfacesThatSignNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		client.putsWait = make(chan struct{})
		eng, backend := openRecordedEngine(t, client, mixedConfig, true)
		defer eng.shutdown()
		// Runs before the shutdown, which waits for the end of the restart and so for its write.
		defer close(client.putsWait)
		grace := time.Duration(grTestConfig().RestartInterval) * time.Second
		time.Sleep(grace - time.Nanosecond)
		synctest.Wait()
		if !eng.gr.inRestart() {
			t.Fatal("the restart ended before its grace period")
		}
		backend.requireNothingSent(t, "during the grace period", "eth0", "eth1")

		time.Sleep(time.Nanosecond + bootCountHelloInterval)
		synctest.Wait()
		if eng.gr.inRestart() {
			t.Fatal("the restart outlived its grace period")
		}
		if len(backend.packets(t, "eth1")) == 0 {
			t.Fatal("the interface without authentication stayed silent after the grace period")
		}
		backend.requireNothingSent(t, "with no saved boot count", "eth0")

		client.grants <- nil
		synctest.Wait()
		time.Sleep(bootCountHelloInterval)
		synctest.Wait()
		if len(backend.packets(t, "eth0")) == 0 {
			t.Fatal("the signed interface stayed silent after its boot count was saved")
		}
		for _, name := range []string{"eth0", "eth1"} {
			for _, sent := range backend.packets(t, name) {
				if sent.Header.Type != ospfpacket.PacketTypeHello {
					t.Fatalf("a packet of type %d left on %s after the restart ended, want Hellos only", sent.Header.Type, name)
				}
			}
		}
	})
}

// TestGraceLSASentAsTheRestartEndsIsFlushed: the restart ends while its Grace-LSAs leave,
// after the first interface got its own and before the second one did. No Grace-LSA below
// MaxAge stays in the database, where the refresh would send it again every 30 minutes for a
// router that does not restart. Both interfaces then send Hellos.
func TestGraceLSASentAsTheRestartEndsIsFlushed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		eng, backend := openRecordedEngine(t, client, mixedConfig, true)
		defer eng.shutdown()
		backend.sentMu.Lock()
		backend.onGraceLSA = func() { eng.gr.exitRestart(grExitGraceExpiry) }
		backend.sentMu.Unlock()
		client.grants <- nil
		synctest.Wait()
		if eng.gr.inRestart() {
			t.Fatal("the restart did not end during the send, so no Grace-LSA left")
		}
		for _, name := range []string{"eth0", "eth1"} {
			for _, lsa := range eng.lsdb.LinkLSAs(name) {
				if lsa.OpaqueType() != ospfpacket.GraceOpaqueType {
					continue
				}
				if !lsa.Header.Age.IsMaxAge() {
					t.Errorf("%s keeps a Grace-LSA of age %d after the restart ended", name, lsa.Header.Age.Age())
				}
			}
		}
		time.Sleep(bootCountHelloInterval)
		synctest.Wait()
		for _, name := range []string{"eth0", "eth1"} {
			if !slices.ContainsFunc(backend.packets(t, name), func(p ospfpacket.Packet) bool { return p.Hello != nil }) {
				t.Errorf("no Hello left on %s after the restart ended", name)
			}
		}
	})
}

// virtualLinkConfigText is a config whose transit area 0.0.0.1 has two interfaces: eth0
// signs with an extended-sequence chain and eth1 has no authentication.
const virtualLinkConfigText = `{"ospf":{"router-id":"10.0.0.1",` +
	`"areas":{"area":{"0":{"area-id":"0"},"0.0.0.1":{"area-id":"0.0.0.1","virtual-link":{"10.0.0.2":{}}}}},` +
	`"key-chains":{"kc1":{"name":"kc1","extended-sequence":true,"key":{"1":{"key-id":"1","algorithm":"hmac-sha-256","secret":"key"}}}},` +
	`"interfaces":{"interface":{` +
	`"lo0":{"area":"0","network-type":"loopback"},` +
	`"eth0":{"area":"0.0.0.1","network-type":"point-to-point","hello-interval":1,"authentication":{"mode":"md5","key-chain":"kc1"}},` +
	`"eth1":{"area":"0.0.0.1","network-type":"point-to-point","hello-interval":1}}}}}`

// TestWaitingInterfaceReceivesNoVirtualLinkPacket: a virtual link that is up over eth1 takes
// its neighbor's packets there, and none that arrive on eth0 while eth0 waits for its boot
// count. Once eth0 has started the link takes them there too, so what refused them is the wait.
func TestWaitingInterfaceReceivesNoVirtualLinkPacket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		eng, backend := openRecordedEngine(t, client, virtualLinkConfigText, false)
		defer eng.shutdown()
		transit, peer := vlArea(t, "0.0.0.1"), vlRID(t, "10.0.0.2")
		far := netip.MustParseAddr("192.0.2.2")
		eng.onVirtualLinksResolved([]ospfspf.VirtualNeighborResult{{
			TransitArea: transit, Neighbor: peer, Reachable: true, Cost: 10, Address: far,
			NextHops: []ospfspf.NextHop{{Addr: far, Interface: "eth1"}},
		}})
		link := virtualLinkName(virtualLinkKey{transit: transit, neighbor: peer})
		header := Header{RouterID: peer, AreaID: types.BackboneArea}
		requireLink := func(name string) {
			t.Helper()
			target, _, ok := eng.receiveTarget(vlIfindex(t, &backend.fakeBackend, name), header)
			if !ok {
				t.Fatalf("a virtual-link packet on %s was refused, want it taken for %s", name, link)
			}
			if target != link {
				t.Fatalf("a virtual-link packet on %s was taken for %s, want %s", name, target, link)
			}
		}
		requireLink("eth1")
		waiting := vlIfindex(t, &backend.fakeBackend, "eth0")
		if target, _, ok := eng.receiveTarget(waiting, header); ok {
			t.Fatalf("a virtual-link packet on the waiting eth0 was taken for %s", target)
		}
		if eng.acceptsArea(transport.RawPacket{IfIndex: waiting, Src: far}, header) {
			t.Fatal("the waiting eth0 accepts a backbone packet")
		}
		client.grants <- nil
		synctest.Wait()
		requireLink("eth0")
	})
}

// TestWaitingSignedInterfaceReceivesNothing: a neighbor that still lists this router makes
// no neighbor on an interface that waits for its boot count. The same Hello makes one once
// the interface has started, so what refused it is the wait.
func TestWaitingSignedInterfaceReceivesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		eng, backend := openRecordedEngine(t, client,
			strings.Replace(keyedConfig, `"broadcast"`, `"point-to-point"`, 1), false)
		defer eng.shutdown()
		deliverPeerHello(t, eng, backend, "eth0", 1)
		if rows := eng.neighborSnapshot(); len(rows) != 0 {
			t.Fatalf("a waiting interface has neighbors: %+v", rows)
		}
		backend.requireNothingSent(t, "while it waits", "eth0")
		client.grants <- nil
		synctest.Wait()
		deliverPeerHello(t, eng, backend, "eth0", 2)
		if rows := eng.neighborSnapshot(); len(rows) != 1 {
			t.Fatalf("the started interface has %d neighbors, want 1", len(rows))
		}
	})
}

// TestHelloDuringTheGraceHoldStartsNoExchange: an interface without authentication that
// waits for the Grace-LSAs of the instance answers no neighbor, so the first packet it
// sends is its Grace-LSA and not a Database Description.
func TestHelloDuringTheGraceHoldStartsNoExchange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		eng, backend := openRecordedEngine(t, client, mixedConfig, true)
		defer eng.shutdown()
		deliverPeerHello(t, eng, backend, "eth1", 0)
		if rows := eng.neighborSnapshot(); len(rows) != 0 {
			t.Fatalf("a waiting interface has neighbors: %+v", rows)
		}
		backend.requireNothingSent(t, "before the Grace-LSA", "eth1")
		client.grants <- nil
		synctest.Wait()
		deliverPeerHello(t, eng, backend, "eth1", 0)
		if rows := eng.neighborSnapshot(); len(rows) != 1 {
			t.Fatalf("the started interface has %d neighbors, want 1", len(rows))
		}
		sent := backend.packets(t, "eth1")
		if len(sent) == 0 {
			t.Fatal("nothing left on eth1 once the boot count was saved")
		}
		if !carriesGraceLSA(sent[0]) {
			t.Fatalf("the first packet on eth1 has type %d, want the Grace-LSA", sent[0].Header.Type)
		}
	})
}

// TestInterfacesThatNeverSendDoNotWait: under an area key chain, a loopback interface is up
// while eth0 waits for the boot count, and the warning names eth0 alone: the loopback, the
// passive and the disabled interface send nothing at any time.
func TestInterfacesThatNeverSendDoNotWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reports := &bootCountReports{}
		useIssuePublisher(t, reports)
		client := newSlowStateClient(t)
		eng, _ := openRecordedEngine(t, client, strings.Replace(keyedConfig, `"interface":{`,
			`"interface":{"lo0":{"area":"0","network-type":"loopback"},"eth1":{"area":"0","passive":true},"eth2":{"area":"0","enabled":false},`, 1), false)
		defer eng.shutdown()
		time.Sleep(bootCountReportAfter)
		synctest.Wait()
		eng.mu.Lock()
		loopback := eng.interfaces["lo0"].State()
		eng.mu.Unlock()
		if loopback != ospfiface.StateLoopback {
			t.Errorf("the loopback interface is in state %s while eth0 waits, want %s", loopback, ospfiface.StateLoopback)
		}
		reports.requireOnlyRaise(t, "nothing on eth0, so")
	})
}

// TestGraceHoldWarningNamesEveryWaitingInterface: while the Grace-LSAs wait for the count,
// the warning names the interface without authentication too, and says how long that one
// waits. It does not name the loopback interface, which never sends.
func TestGraceHoldWarningNamesEveryWaitingInterface(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reports := &bootCountReports{}
		useIssuePublisher(t, reports)
		client := newSlowStateClient(t)
		eng, _ := openRecordedEngine(t, client, mixedConfig, true)
		defer eng.shutdown()
		time.Sleep(bootCountReportAfter)
		synctest.Wait()
		reports.requireOnlyRaise(t, "nothing on eth0, eth1, so", "until the grace period ends")
	})
}

// TestOnlyAnExtendedSequenceWaitsAtItsWrap: an interface whose low word is used up waits for
// another boot count when its chain signs with the extended sequence, and not when it signs
// with the 32-bit one, which asks for none.
func TestOnlyAnExtendedSequenceWaitsAtItsWrap(t *testing.T) {
	store := newAuthStore()
	cfg := extendedSequenceCfg()
	store.configure(cfg)
	store.sendSeq["eth0"] = ^uint32(0)
	if got := store.heldBackInterfaces(); !slices.Equal(got, []string{"eth0"}) {
		t.Fatalf("held back with the extended sequence = %v, want eth0", got)
	}
	cfg.KeyChains[0].ExtendedSequence = false
	store.configure(cfg)
	if got := store.heldBackInterfaces(); len(got) != 0 {
		t.Fatalf("held back with the 32-bit sequence = %v, want none", got)
	}
}
