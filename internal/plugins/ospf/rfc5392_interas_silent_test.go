// RFC: standards/rfc/short/rfc5392.md -- Section 4, no Hello and no adjacency on an inter-AS link
// Design: docs/architecture/ospf/ospf-ext-2-traffic-engineering.md -- inter-AS TE links
// Related: rfc5392_interas_passive_test.go -- the same rule where the configuration is parsed
// Related: boot_count_hold_test.go -- sentByInterfaceBackend, which records what each link sends
//
// VALIDATES: a running OSPFv2 engine opens no socket on an inter-AS link, sends no Hello on it
// and forms no neighbor from a Hello offered on it. The block is there at the start, or a
// reload adds it to a link that was in use.
// PREVENTS: Hellos that reach the other AS, and an adjacency across the AS boundary.
package ospf

import (
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// The two links of these tests: one inside the AS, and one to another AS.
const (
	rfc5392Inside  = "backbone"
	rfc5392Outside = "exchange"
)

// rfc5392Ways are the two ways a link becomes an inter-AS link.
var rfc5392Ways = []struct {
	name   string
	reload bool
}{
	{name: "the block is there at the start"},
	{name: "a reload adds the block", reload: true},
}

// rfc5392Config answers a configuration with both links point-to-point, active and under
// traffic engineering. With interAS set, the outside link also carries an inter-as block.
func rfc5392Config(t *testing.T, interAS bool) ospfConfig {
	t.Helper()
	block := ""
	if interAS {
		block = `,"inter-as":{"remote-as":"65001","remote-asbr-ipv4":"203.0.113.9"}`
	}
	return parsedConfig(t, `{"ospf":{"router-id":"10.0.0.1","router-address":"10.0.0.1","opaque":true,`+
		`"areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{`+
		`"`+rfc5392Inside+`":{"area":"0","network-type":"point-to-point","traffic-engineering":{"enabled":true}},`+
		`"`+rfc5392Outside+`":{"area":"0","network-type":"point-to-point","traffic-engineering":{"enabled":true`+block+`}}}}}}`)
}

// rfc5392IfIndex is the index the system gives each link, whether OSPF opens it or not.
func rfc5392IfIndex(name string) int {
	if name == rfc5392Outside {
		return 12
	}
	return 11
}

// rfc5392Backend records what each link sends, and answers the fixed index of each link.
type rfc5392Backend struct{ sentByInterfaceBackend }

func (b *rfc5392Backend) OpenInterface(name string, drops transport.DropRecorder) (transport.InterfaceHandle, error) {
	handle, err := b.sentByInterfaceBackend.OpenInterface(name, drops)
	if err != nil {
		return nil, err
	}
	return &rfc5392Handle{InterfaceHandle: handle, ifindex: rfc5392IfIndex(name)}, nil
}

type rfc5392Handle struct {
	transport.InterfaceHandle
	ifindex int
}

func (h *rfc5392Handle) IfIndex() int { return h.ifindex }

// hellos counts the Hellos that have left on the link name.
func (b *rfc5392Backend) hellos(t *testing.T, name string) int {
	t.Helper()
	count := 0
	sent := b.packets(t, name)
	for i := range sent {
		if sent[i].Header.Type == packet.PacketTypeHello {
			count++
		}
	}
	return count
}

// hellosInThreeIntervals lets three Hello intervals pass, and answers how many Hellos left
// on each link in that time.
func (b *rfc5392Backend) hellosInThreeIntervals(t *testing.T) (inside, outside int) {
	t.Helper()
	insideBefore, outsideBefore := b.hellos(t, rfc5392Inside), b.hellos(t, rfc5392Outside)
	<-time.After(time.Duration(3*DefaultHelloInterval)*time.Second + time.Second)
	synctest.Wait()
	return b.hellos(t, rfc5392Inside) - insideBefore, b.hellos(t, rfc5392Outside) - outsideBefore
}

// openRFC5392Engine answers a running OSPFv2 engine and its backend. The caller MUST call
// shutdown on the engine once.
func openRFC5392Engine(t *testing.T, interAS bool) (*engine, *rfc5392Backend) {
	t.Helper()
	backend := &rfc5392Backend{}
	eng := newEngine(transport.New(backend))
	eng.setConfig(rfc5392Config(t, interAS))
	if err := eng.openInterfaces(); err != nil {
		eng.shutdown()
		t.Fatalf("openInterfaces: %v", err)
	}
	synctest.Wait()
	return eng, backend
}

// offerRFC5392Hello hands the receive path of the engine a Hello of the router at the far end
// of the link name. The Hello lists this router, as it does once the far end has heard it.
// At the start no kernel delivers it, because the link has no socket. A Ze that broke the rule
// would open that socket, and then get this packet.
func offerRFC5392Hello(t *testing.T, eng *engine, name string) {
	t.Helper()
	dispatchVirtualHello(t, eng, rfc5392IfIndex(name), ridOf("10.0.0.2"), types.BackboneArea,
		netip.MustParseAddr("10.0.0.2"), ridOf("10.0.0.1"))
	synctest.Wait()
}

// rfc5392HasNeighbor reports whether a neighbor on the link name is above state Down. The
// neighbor of a link that left the active state stays listed as Down.
func rfc5392HasNeighbor(t *testing.T, eng *engine, name string) bool {
	t.Helper()
	for _, row := range eng.neighborSnapshot() {
		snapshot, ok := row.(ospfneighbor.Snapshot)
		if !ok {
			t.Fatalf("neighbor row type = %T, want neighbor.Snapshot", row)
		}
		if snapshot.Interface == name {
			if snapshot.State != "down" {
				return true
			}
		}
	}
	return false
}

// TestRFC5392InterASInterfaceSendsNoHello runs an inter-AS link beside an ordinary one, and
// reads the sockets OSPF holds and the Hellos that leave. The ordinary link sends its three
// Hellos in the same time, so the time was long enough for one on the inter-AS link.
//
// RFC 5392 Section 4: "Hellos MUST NOT be exchanged over the inter-AS link, and
// consequently, an OSPF adjacency MUST NOT be formed."
//
// RFC requirement: RFC5392-4-1 positive -- an OSPFv2 engine holds no socket on a link with an
// inter-as block and sends no Hello on it in three Hello intervals, while an ordinary link of
// the same engine holds its socket and sends three. This is so when the block is there at the
// start, and when a reload adds it to a link that was sending Hellos.
func TestRFC5392InterASInterfaceSendsNoHello(t *testing.T) {
	for _, way := range rfc5392Ways {
		t.Run(way.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				eng, backend := openRFC5392Engine(t, !way.reload)
				defer eng.shutdown()
				if way.reload {
					if _, outside := backend.hellosInThreeIntervals(t); outside != 3 {
						t.Fatalf("before the reload the link sent %d Hellos in three intervals, want 3", outside)
					}
					eng.reconcile(rfc5392Config(t, true))
					synctest.Wait()
				}

				if !eng.transport.InterfaceOpen(rfc5392Inside) {
					t.Fatal("the ordinary link holds no socket")
				}
				if eng.transport.InterfaceOpen(rfc5392Outside) {
					t.Error("the inter-AS link holds a socket")
				}
				inside, outside := backend.hellosInThreeIntervals(t)
				if inside != 3 {
					t.Fatalf("the ordinary link sent %d Hellos in three intervals, want 3", inside)
				}
				if outside != 0 {
					t.Errorf("the inter-AS link sent %d Hellos in three intervals, want none", outside)
				}
			})
		})
	}
}

// TestRFC5392InterASHelloFormsNoNeighbor offers the receive path one Hello on each link, and
// reads the neighbors. After a reload this is the Hello the receive worker had already taken
// when the socket of the link closed.
//
// RFC 5392 Section 4: "Hellos MUST NOT be exchanged over the inter-AS link, and
// consequently, an OSPF adjacency MUST NOT be formed."
//
// RFC requirement: RFC5392-4-2 positive -- a Hello that lists this router, offered to an OSPFv2
// engine with the interface index of a link that has an inter-as block, leaves no neighbor
// above state Down on that link, while the same Hello on an ordinary link forms one. This is
// so when the block is there at the start, and when a reload adds it to a link that had a
// neighbor.
func TestRFC5392InterASHelloFormsNoNeighbor(t *testing.T) {
	for _, way := range rfc5392Ways {
		t.Run(way.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				eng, _ := openRFC5392Engine(t, !way.reload)
				defer eng.shutdown()
				if way.reload {
					offerRFC5392Hello(t, eng, rfc5392Outside)
					if !rfc5392HasNeighbor(t, eng, rfc5392Outside) {
						t.Fatal("before the reload the Hello formed no neighbor")
					}
					eng.reconcile(rfc5392Config(t, true))
					synctest.Wait()
				}

				offerRFC5392Hello(t, eng, rfc5392Inside)
				if !rfc5392HasNeighbor(t, eng, rfc5392Inside) {
					t.Fatal("the Hello on the ordinary link formed no neighbor")
				}
				offerRFC5392Hello(t, eng, rfc5392Outside)
				if rfc5392HasNeighbor(t, eng, rfc5392Outside) {
					t.Error("the Hello on the inter-AS link formed a neighbor")
				}
			})
		})
	}
}
