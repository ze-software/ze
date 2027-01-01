package vppstub

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
)

// The expected answers are the Facts of docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md
// on VPP v26.06.

const (
	vppStubTestSPD      = uint32(1_000_000_000)
	vppStubTestOtherSPD = uint32(7)
	vppStubTestSA       = uint32(1_000_000_000)
	vppStubTestAllSAs   = uint32(math.MaxUint32)
)

// vppStubDumpRows sends a dump and decodes each of its rows.
func vppStubDumpRows[T any, PT interface {
	*T
	api.Message
	Unmarshal([]byte) error
}](t *testing.T, state *vppStubState, dump api.Message) []T {
	t.Helper()
	frames, err := vppStubNativeExchange(t, state, vppStubNativeRequest{message: dump, context: 7})
	if err != nil {
		t.Fatalf("%s: %v", dump.GetMessageName(), err)
	}
	rows := make([]T, len(frames))
	for i := range frames {
		row := PT(&rows[i])
		if frames[i].name != row.GetMessageName() {
			t.Fatalf("%s answered %s, want %s", dump.GetMessageName(), frames[i].name, row.GetMessageName())
		}
		if err := row.Unmarshal(frames[i].body); err != nil {
			t.Fatal(err)
		}
	}
	return rows
}

func vppStubWantRetval(t *testing.T, what string, got int32, want api.VPPApiError) {
	t.Helper()
	if got != int32(want) {
		t.Fatalf("%s: retval %d, want %d", what, got, int32(want))
	}
}

func vppStubSPDAddDel(t *testing.T, state *vppStubState, add bool, spdID uint32) int32 {
	t.Helper()
	return vppStubExchangeReply[ipsec.IpsecSpdAddDelReply](t, state, &ipsec.IpsecSpdAddDel{IsAdd: add, SpdID: spdID}, 1).Retval
}

func vppStubSAAddDel(t *testing.T, state *vppStubState, add bool) int32 {
	t.Helper()
	return vppStubExchangeReply[ipsec.IpsecSadEntryAddDelV3Reply](t, state, &ipsec.IpsecSadEntryAddDelV3{
		IsAdd: add,
		Entry: ipsec_types.IpsecSadEntryV3{SadID: vppStubTestSA, Spi: 1001},
	}, 2).Retval
}

func vppStubEntryAddDel(t *testing.T, state *vppStubState, add bool, entry *ipsec_types.IpsecSpdEntryV2) int32 {
	t.Helper()
	return vppStubExchangeReply[ipsec.IpsecSpdEntryAddDelV2Reply](t, state, &ipsec.IpsecSpdEntryAddDelV2{IsAdd: add, Entry: *entry}, 3).Retval
}

func vppStubBindSPD(t *testing.T, state *vppStubState, add bool, swIfIndex interface_types.InterfaceIndex, spdID uint32) int32 {
	t.Helper()
	return vppStubExchangeReply[ipsec.IpsecInterfaceAddDelSpdReply](t, state, &ipsec.IpsecInterfaceAddDelSpd{
		IsAdd: add, SwIfIndex: swIfIndex, SpdID: spdID,
	}, 4).Retval
}

// vppStubWantJudged asks each of the four features that make VPP judge packets.
func vppStubWantJudged(t *testing.T, state *vppStubState, swIfIndex interface_types.InterfaceIndex, want bool) {
	t.Helper()
	for _, asked := range []struct{ arc, feature string }{
		{"ip4-output", "ipsec4-output-feature"},
		{"ip6-output", "ipsec6-output-feature"},
		{"ip4-unicast", "ipsec4-input-feature"},
		{"ip6-unicast", "ipsec6-input-feature"},
	} {
		reply := vppStubExchangeReply[feature.FeatureIsEnabledReply](t, state, &feature.FeatureIsEnabled{
			ArcName: asked.arc, FeatureName: asked.feature, SwIfIndex: swIfIndex,
		}, 5)
		if reply.IsEnabled != want {
			t.Fatalf("interface %d: %s on %s = %t, want %t", swIfIndex, asked.feature, asked.arc, reply.IsEnabled, want)
		}
	}
}

// vppStubWantBindings checks the dump of the bindings, each as its interface and the pool
// place of its SPD.
func vppStubWantBindings(t *testing.T, state *vppStubState, dump *ipsec.IpsecSpdInterfaceDump, want ...ipsec.IpsecSpdInterfaceDetails) {
	t.Helper()
	got := vppStubDumpRows[ipsec.IpsecSpdInterfaceDetails](t, state, dump)
	if len(got) != len(want) {
		t.Fatalf("bindings = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("bindings = %+v, want %+v", got, want)
		}
	}
}

func vppStubWantSAs(t *testing.T, state *vppStubState, want int) {
	t.Helper()
	if got := len(vppStubDumpRows[ipsec.IpsecSaV5Details](t, state, &ipsec.IpsecSaV5Dump{SaID: vppStubTestAllSAs})); got != want {
		t.Fatalf("the stub holds %d SAs, want %d", got, want)
	}
}

func vppStubEntries(t *testing.T, state *vppStubState) []ipsec.IpsecSpdDetails {
	t.Helper()
	return vppStubDumpRows[ipsec.IpsecSpdDetails](t, state, &ipsec.IpsecSpdDump{SpdID: vppStubTestSPD, SaID: vppStubTestAllSAs})
}

func vppStubProtect(saID uint32) *ipsec_types.IpsecSpdEntryV2 {
	return &ipsec_types.IpsecSpdEntryV2{
		SpdID: vppStubTestSPD, Priority: 10, IsOutbound: true, SaID: saID,
		Policy: ipsec_types.IPSEC_API_SPD_ACTION_PROTECT,
	}
}

// vppStubFinal is the final DISCARD entry of one family, as Ze sends it.
func vppStubFinal(family ip_types.AddressFamily) *ipsec_types.IpsecSpdEntryV2 {
	first, last := ip_types.Address{Af: family}, ip_types.Address{Af: family}
	if family == ip_types.ADDRESS_IP4 {
		last.Un.SetIP4(ip_types.IP4Address{255, 255, 255, 255})
	} else {
		var every ip_types.IP6Address
		for i := range every {
			every[i] = 0xff
		}
		last.Un.SetIP6(every)
	}
	return &ipsec_types.IpsecSpdEntryV2{
		SpdID: vppStubTestSPD, Priority: math.MinInt32, IsOutbound: true,
		Policy:            ipsec_types.IPSEC_API_SPD_ACTION_DISCARD,
		LocalAddressStart: first, LocalAddressStop: last,
		RemoteAddressStart: first, RemoteAddressStop: last,
		LocalPortStop: math.MaxUint16, RemotePortStop: math.MaxUint16,
	}
}

// VALIDATES: an SPD number in use is refused with -116, an unknown one is not deleted
// (-6), and a deleted number is free at once.
// PREVENTS: a ze that makes its SPD twice passing on the stub and failing on VPP.
func TestVPPStubIPsecSPDNumbers(t *testing.T) {
	state := vppStubReadbackState(t)
	vppStubWantRetval(t, "delete of an unknown SPD", vppStubSPDAddDel(t, state, false, vppStubTestSPD), api.NO_SUCH_ENTRY)
	vppStubWantRetval(t, "first add", vppStubSPDAddDel(t, state, true, vppStubTestSPD), 0)
	vppStubWantRetval(t, "add of a number in use", vppStubSPDAddDel(t, state, true, vppStubTestSPD), api.ENTRY_ALREADY_EXISTS)
	vppStubWantRetval(t, "add of 0, an ordinary number", vppStubSPDAddDel(t, state, true, 0), 0)
	if held := vppStubDumpRows[ipsec.IpsecSpdsDetails](t, state, &ipsec.IpsecSpdsDump{}); len(held) != 2 {
		t.Fatalf("the stub holds %+v, want two SPDs", held)
	}
	vppStubWantRetval(t, "delete", vppStubSPDAddDel(t, state, false, vppStubTestSPD), 0)
	vppStubWantRetval(t, "add after the delete", vppStubSPDAddDel(t, state, true, vppStubTestSPD), 0)
}

// VALIDATES: an SA has one reference of its creator and one of each PROTECT entry. A number
// is refused with -116 while one is left, and a second delete takes the reference of the entry.
// PREVENTS: a ze that deletes an SA too early, or uses its number again, passing on the stub.
func TestVPPStubIPsecSAReferences(t *testing.T) {
	state := vppStubReadbackState(t)
	vppStubWantRetval(t, "delete of an unknown SA", vppStubSAAddDel(t, state, false), api.NO_SUCH_ENTRY)
	vppStubWantRetval(t, "first add", vppStubSAAddDel(t, state, true), 0)
	vppStubWantRetval(t, "add of a number in use", vppStubSAAddDel(t, state, true), api.ENTRY_ALREADY_EXISTS)
	vppStubWantRetval(t, "SPD", vppStubSPDAddDel(t, state, true, vppStubTestSPD), 0)
	vppStubWantRetval(t, "entry", vppStubEntryAddDel(t, state, true, vppStubProtect(vppStubTestSA)), 0)

	vppStubWantRetval(t, "delete by the creator", vppStubSAAddDel(t, state, false), 0)
	vppStubWantSAs(t, state, 1)
	vppStubWantRetval(t, "add while the entry holds the SA", vppStubSAAddDel(t, state, true), api.ENTRY_ALREADY_EXISTS)
	vppStubWantRetval(t, "delete of the entry", vppStubEntryAddDel(t, state, false, vppStubProtect(vppStubTestSA)), 0)
	vppStubWantSAs(t, state, 0)

	vppStubWantRetval(t, "add of the free number", vppStubSAAddDel(t, state, true), 0)
	vppStubWantRetval(t, "entry again", vppStubEntryAddDel(t, state, true, vppStubProtect(vppStubTestSA)), 0)
	vppStubWantRetval(t, "first delete", vppStubSAAddDel(t, state, false), 0)
	vppStubWantRetval(t, "second delete, which takes the reference of the entry", vppStubSAAddDel(t, state, false), 0)
	vppStubWantSAs(t, state, 0)
	vppStubWantRetval(t, "a new SA with that number", vppStubSAAddDel(t, state, true), 0)
	vppStubWantRetval(t, "delete of the entry of the old SA", vppStubEntryAddDel(t, state, false, vppStubProtect(vppStubTestSA)), 0)
	vppStubWantSAs(t, state, 1)
}

// VALIDATES: entries are compared by their whole content, so the final entries of IPv4 and
// IPv6 are two, the same entry goes in twice, and each delete takes one.
// PREVENTS: two entries of one rank that the stub holds as one.
func TestVPPStubIPsecEntriesByWholeContent(t *testing.T) {
	state := vppStubReadbackState(t)
	ipv4, ipv6 := vppStubFinal(ip_types.ADDRESS_IP4), vppStubFinal(ip_types.ADDRESS_IP6)
	vppStubWantRetval(t, "entry of an unknown SPD", vppStubEntryAddDel(t, state, true, ipv4), api.NO_SUCH_ENTRY)
	vppStubWantRetval(t, "SPD", vppStubSPDAddDel(t, state, true, vppStubTestSPD), 0)
	for _, entry := range []*ipsec_types.IpsecSpdEntryV2{ipv4, ipv6, ipv6} {
		vppStubWantRetval(t, "add", vppStubEntryAddDel(t, state, true, entry), 0)
	}
	if got := len(vppStubEntries(t, state)); got != 3 {
		t.Fatalf("the SPD holds %d entries, want 3", got)
	}
	held := vppStubDumpRows[ipsec.IpsecSpdsDetails](t, state, &ipsec.IpsecSpdsDump{})
	if len(held) != 1 || held[0].Npolicies != 3 {
		t.Fatalf("SPDs = %+v, want one with 3 entries", held)
	}
	other := *ipv6
	other.RemotePortStop = 500
	vppStubWantRetval(t, "delete with another port", vppStubEntryAddDel(t, state, false, &other), api.NO_SUCH_ENTRY)
	vppStubWantRetval(t, "first delete", vppStubEntryAddDel(t, state, false, ipv6), 0)
	vppStubWantRetval(t, "second delete", vppStubEntryAddDel(t, state, false, ipv6), 0)
	vppStubWantRetval(t, "third delete", vppStubEntryAddDel(t, state, false, ipv6), api.NO_SUCH_ENTRY)
	if got := len(vppStubEntries(t, state)); got != 1 {
		t.Fatalf("the SPD holds %d entries, want the IPv4 one", got)
	}
}

// VALIDATES: a PROTECT entry with an absent SA is refused with -11, a RESOLVE entry with -9,
// and neither goes in.
// PREVENTS: a ze that puts an entry in before its SA passing on the stub.
func TestVPPStubIPsecEntryRefusals(t *testing.T) {
	state := vppStubReadbackState(t)
	vppStubWantRetval(t, "SPD", vppStubSPDAddDel(t, state, true, vppStubTestSPD), 0)
	vppStubWantRetval(t, "PROTECT with an absent SA", vppStubEntryAddDel(t, state, true, vppStubProtect(vppStubTestSA)), api.SYSCALL_ERROR_1)
	resolve := vppStubProtect(vppStubTestSA)
	resolve.Policy = ipsec_types.IPSEC_API_SPD_ACTION_RESOLVE
	vppStubWantRetval(t, "RESOLVE", vppStubEntryAddDel(t, state, true, resolve), api.UNIMPLEMENTED)
	if got := len(vppStubEntries(t, state)); got != 0 {
		t.Fatalf("the SPD holds %d refused entries", got)
	}
}

// VALIDATES: the dump of entries answers "IPv4" for an IPv6 address whose first 12 octets
// are zero, and leaves the other addresses as they are.
// PREVENTS: a takeover that is never asked to put a lost address family back.
func TestVPPStubIPsecEntryDumpLosesTheFamily(t *testing.T) {
	state := vppStubReadbackState(t)
	vppStubWantRetval(t, "SPD", vppStubSPDAddDel(t, state, true, vppStubTestSPD), 0)
	vppStubWantRetval(t, "add", vppStubEntryAddDel(t, state, true, vppStubFinal(ip_types.ADDRESS_IP6)), 0)
	rows := vppStubEntries(t, state)
	if len(rows) != 1 {
		t.Fatalf("the SPD holds %d entries, want 1", len(rows))
	}
	entry := rows[0].Entry
	if entry.LocalAddressStart.Af != ip_types.ADDRESS_IP4 || entry.RemoteAddressStart.Af != ip_types.ADDRESS_IP4 {
		t.Fatalf("a range from :: reads back as %v and %v, want IPv4", entry.LocalAddressStart.Af, entry.RemoteAddressStart.Af)
	}
	if entry.LocalAddressStop.Af != ip_types.ADDRESS_IP6 || entry.RemoteAddressStop.Af != ip_types.ADDRESS_IP6 {
		t.Fatalf("a range to ffff:: reads back as %v and %v, want IPv6", entry.LocalAddressStop.Af, entry.RemoteAddressStop.Af)
	}

	short := ip_types.Address{Af: ip_types.ADDRESS_IP6}
	short.Un.SetIP6(ip_types.IP6Address{12: 192, 13: 0, 14: 2, 15: 9})
	dumped := vppStubAddressAsDumped(short)
	if dumped.Af != ip_types.ADDRESS_IP4 || dumped.Un.GetIP4() != (ip_types.IP4Address{192, 0, 2, 9}) {
		t.Fatalf("::192.0.2.9 reads back as %v %v, want IPv4 192.0.2.9", dumped.Af, dumped.Un.GetIP4())
	}
}

// VALIDATES: an interface takes one SPD, and a second bind answers -12, also for the same
// SPD. A bind turns the four IPsec features on and an unbind turns them off. An interface
// that VPP does not have answers -2. The dump names an SPD by its pool place.
// PREVENTS: the takeover test passing on a stub that lets a second SPD replace the first.
func TestVPPStubIPsecBindings(t *testing.T) {
	state := vppStubReadbackState(t)
	wan, lan := vppStubNativeCreate(t, state), vppStubNativeCreate(t, state)
	vppStubWantRetval(t, "bind of an unknown SPD", vppStubBindSPD(t, state, true, wan, vppStubTestSPD), api.NO_SUCH_ENTRY)
	vppStubWantRetval(t, "SPD", vppStubSPDAddDel(t, state, true, vppStubTestSPD), 0)
	vppStubWantRetval(t, "other SPD", vppStubSPDAddDel(t, state, true, vppStubTestOtherSPD), 0)
	vppStubWantJudged(t, state, wan, false)

	vppStubWantRetval(t, "bind", vppStubBindSPD(t, state, true, wan, vppStubTestSPD), 0)
	vppStubWantJudged(t, state, wan, true)
	vppStubWantJudged(t, state, lan, false)
	vppStubWantRetval(t, "bind of another SPD", vppStubBindSPD(t, state, true, wan, vppStubTestOtherSPD), api.SYSCALL_ERROR_2)
	vppStubWantRetval(t, "bind of the same SPD", vppStubBindSPD(t, state, true, wan, vppStubTestSPD), api.SYSCALL_ERROR_2)
	vppStubWantRetval(t, "bind of an absent interface", vppStubBindSPD(t, state, true, 999, vppStubTestSPD), api.INVALID_SW_IF_INDEX)
	vppStubWantRetval(t, "unbind of an absent interface", vppStubBindSPD(t, state, false, 999, vppStubTestSPD), api.INVALID_SW_IF_INDEX)

	vppStubWantRetval(t, "bind of the other interface", vppStubBindSPD(t, state, true, lan, vppStubTestOtherSPD), 0)
	onWAN := ipsec.IpsecSpdInterfaceDetails{SpdIndex: 0, SwIfIndex: wan}
	onLAN := ipsec.IpsecSpdInterfaceDetails{SpdIndex: 1, SwIfIndex: lan}
	vppStubWantBindings(t, state, &ipsec.IpsecSpdInterfaceDump{}, onWAN, onLAN)
	vppStubWantBindings(t, state, &ipsec.IpsecSpdInterfaceDump{SpdIndex: 1}, onWAN, onLAN)
	vppStubWantBindings(t, state, &ipsec.IpsecSpdInterfaceDump{SpdIndex: 1, SpdIndexValid: 1}, onLAN)

	vppStubWantRetval(t, "unbind", vppStubBindSPD(t, state, false, wan, vppStubTestSPD), 0)
	vppStubWantJudged(t, state, wan, false)
	vppStubWantBindings(t, state, &ipsec.IpsecSpdInterfaceDump{}, onLAN)
	vppStubWantRetval(t, "bind after the unbind", vppStubBindSPD(t, state, true, wan, vppStubTestOtherSPD), 0)
}

// VALIDATES: the delete of an SPD takes it off each interface, turns the features off and
// drops its entries, and the SA of a PROTECT entry keeps the reference of that entry.
// PREVENTS: a ze that leaves an SA behind with its SPD going unnoticed on the stub.
func TestVPPStubIPsecSPDDelete(t *testing.T) {
	state := vppStubReadbackState(t)
	first, second := vppStubNativeCreate(t, state), vppStubNativeCreate(t, state)
	vppStubWantRetval(t, "SPD", vppStubSPDAddDel(t, state, true, vppStubTestSPD), 0)
	vppStubWantRetval(t, "SA", vppStubSAAddDel(t, state, true), 0)
	vppStubWantRetval(t, "entry", vppStubEntryAddDel(t, state, true, vppStubProtect(vppStubTestSA)), 0)
	vppStubWantRetval(t, "first bind", vppStubBindSPD(t, state, true, first, vppStubTestSPD), 0)
	vppStubWantRetval(t, "second bind", vppStubBindSPD(t, state, true, second, vppStubTestSPD), 0)

	vppStubWantRetval(t, "delete", vppStubSPDAddDel(t, state, false, vppStubTestSPD), 0)
	vppStubWantJudged(t, state, first, false)
	vppStubWantJudged(t, state, second, false)
	vppStubWantBindings(t, state, &ipsec.IpsecSpdInterfaceDump{})
	vppStubWantRetval(t, "SA delete by the creator", vppStubSAAddDel(t, state, false), 0)
	vppStubWantSAs(t, state, 1)

	vppStubWantRetval(t, "new SPD", vppStubSPDAddDel(t, state, true, vppStubTestSPD), 0)
	if got := len(vppStubEntries(t, state)); got != 0 {
		t.Fatalf("the new SPD holds %d entries of the old one", got)
	}
}

// VALIDATES: a deleted interface leaves its binding. A new interface with that number is
// listed as bound, its features are off, and it takes no SPD until the old binding is gone.
// PREVENTS: a ze that trusts a listed binding passing on the stub.
func TestVPPStubIPsecDeadBinding(t *testing.T) {
	state := vppStubReadbackState(t)
	wan := vppStubNativeCreate(t, state)
	vppStubWantRetval(t, "SPD", vppStubSPDAddDel(t, state, true, vppStubTestSPD), 0)
	vppStubWantRetval(t, "bind", vppStubBindSPD(t, state, true, wan, vppStubTestSPD), 0)
	dead := ipsec.IpsecSpdInterfaceDetails{SpdIndex: 0, SwIfIndex: wan}

	vppStubReadbackCall(t, state, &interfaces.DeleteLoopback{SwIfIndex: wan})
	vppStubWantBindings(t, state, &ipsec.IpsecSpdInterfaceDump{}, dead)
	vppStubWantRetval(t, "unbind while no interface has the number", vppStubBindSPD(t, state, false, wan, vppStubTestSPD), api.INVALID_SW_IF_INDEX)

	if remade := vppStubNativeCreate(t, state); remade != wan {
		t.Fatalf("the new interface has the number %d, want %d again", remade, wan)
	}
	vppStubWantBindings(t, state, &ipsec.IpsecSpdInterfaceDump{}, dead)
	vppStubWantJudged(t, state, wan, false)
	vppStubWantRetval(t, "bind over the dead binding", vppStubBindSPD(t, state, true, wan, vppStubTestSPD), api.SYSCALL_ERROR_2)
	vppStubWantRetval(t, "unbind", vppStubBindSPD(t, state, false, wan, vppStubTestSPD), 0)
	vppStubWantRetval(t, "bind", vppStubBindSPD(t, state, true, wan, vppStubTestSPD), 0)
	vppStubWantJudged(t, state, wan, true)
}

// VALIDATES: the log of the stub says what it answered to each IPsec change.
// PREVENTS: a functional test that reads a refused bind as a bind.
func TestVPPStubIPsecLogsRetval(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "stub.jsonl")
	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup
	wan := vppStubNativeCreate(t, state)
	for range 2 {
		vppStubSPDAddDel(t, state, true, vppStubTestSPD)
		vppStubBindSPD(t, state, true, wan, vppStubTestSPD)
		vppStubSAAddDel(t, state, true)
		vppStubEntryAddDel(t, state, true, vppStubProtect(vppStubTestSA+1))
	}

	file, err := os.Open(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only evidence
	got := map[string][]float64{}
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		var line struct {
			Message string         `json:"msg"`
			Fields  map[string]any `json:"fields"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			t.Fatal(err)
		}
		if retval, ok := line.Fields[vppStubFieldRetval].(float64); ok {
			got[line.Message] = append(got[line.Message], retval)
		}
	}
	for message, want := range map[string][2]api.VPPApiError{
		"ipsec_spd_add_del":           {0, api.ENTRY_ALREADY_EXISTS},
		"ipsec_interface_add_del_spd": {0, api.SYSCALL_ERROR_2},
		"ipsec_sad_entry_add_del_v3":  {0, api.ENTRY_ALREADY_EXISTS},
		"ipsec_spd_entry_add_del_v2":  {api.SYSCALL_ERROR_1, api.SYSCALL_ERROR_1},
	} {
		if len(got[message]) != 2 || got[message][0] != float64(want[0]) || got[message][1] != float64(want[1]) {
			t.Errorf("%s logged retvals %v, want %v", message, got[message], want)
		}
	}
}
