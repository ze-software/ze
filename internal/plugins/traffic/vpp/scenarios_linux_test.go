// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- config changes on a VPP that keeps its state.
// Related: restart_linux_test.go -- restartChannel, the VPP these tests drive
// Related: restart_vpp_linux_test.go -- what VPP v26.06 answers and does with a packet

//go:build linux

package trafficvpp

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/classify"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
	"github.com/ze-software/ze/internal/component/traffic"
)

const (
	protocolICMP = 1
	protocolTCP  = 6
	protocolUDP  = 17
	dscpEF       = 46

	webPolicer = "ze/eth0/web"
	dnsPolicer = "ze/eth0/dns"
)

func matchClass(name string, kind traffic.FilterType, value uint32) traffic.TrafficClass {
	return traffic.TrafficClass{
		Name: name, Rate: 1_000_000, Filters: []traffic.TrafficFilter{{Type: kind, Value: value}},
	}
}

func qosOf(kind traffic.QdiscType, classes ...traffic.TrafficClass) traffic.InterfaceQoS {
	return traffic.InterfaceQoS{Qdisc: traffic.Qdisc{Type: kind, Classes: classes}}
}

func eth0Of(classes ...traffic.TrafficClass) map[string]traffic.InterfaceQoS {
	return map[string]traffic.InterfaceQoS{"eth0": qosOf(traffic.QdiscHTB, classes...)}
}

// mustApply applies desired and refuses a run in which VPP used memory it had
// given back.
func mustApply(t *testing.T, b *backend, ch *restartChannel, desired map[string]traffic.InterfaceQoS) {
	t.Helper()
	if err := applyWithOpsLocked(b, newGovppOps(ch), desired); err != nil {
		t.Fatalf("apply: %v", err)
	}
	mustFreeNothingInUse(t, ch)
}

func mustFreeNothingInUse(t *testing.T, ch *restartChannel) {
	t.Helper()
	if len(ch.freed) != 0 {
		t.Fatalf("VPP was told to free what packets still reach: %v", ch.freed)
	}
}

// ipFrame is an Ethernet frame with tags VLAN tags in front of an IP header.
// family is 0 for IPv4 and 1 for IPv6.
func ipFrame(tags, family int, protocol, dscp uint8) []byte {
	frame := make([]byte, 64)
	for i := range ethernetHeaderOctets + vlanTagOctets*tags {
		frame[i] = 0xa5
	}
	header := frame[ethernetHeaderOctets+vlanTagOctets*tags:]
	if family == 1 {
		header[0] = 0x60 | dscp>>2
		header[1] = dscp << 6
		header[6] = protocol
		return frame
	}
	header[0] = 0x45
	header[1] = dscp << 2
	header[9] = protocol
	return frame
}

// mustPolice checks which policer VPP sends an arriving packet to, in both IP
// versions. want is "" for a packet no policer takes.
func mustPolice(t *testing.T, ch *restartChannel, swIfIndex interface_types.InterfaceIndex, tags int, protocol, dscp uint8, want string) {
	t.Helper()
	for family, version := range []string{"IPv4", "IPv6"} {
		got := ch.policerFor(swIfIndex, family, ipFrame(tags, family, protocol, dscp))
		if got != want {
			t.Errorf("%s packet with protocol %d and dscp %d on interface %d goes to policer %q, want %q",
				version, protocol, dscp, swIfIndex, got, want)
		}
	}
}

func eth0Policers(ch *restartChannel) []string {
	var names []string
	for name := range ch.policers {
		if strings.HasPrefix(name, "ze/eth0/") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func mustHoldTables(t *testing.T, ch *restartChannel, want int) {
	t.Helper()
	if len(ch.tables) != want {
		t.Errorf("VPP holds %d classify tables, want %d: %v", len(ch.tables), want, ch.tables)
	}
}

// addForeignTable puts a classify table of another owner in the IPv4 slot of an
// interface and answers its index.
func addForeignTable(ch *restartChannel, swIfIndex interface_types.InterfaceIndex) uint32 {
	const table = 900
	mask := make([]byte, classifyMaskLen)
	ch.tables[table] = map[string]uint32{string(mask): ch.policers["operator/eth1"].index}
	ch.masks[table] = mask
	ch.nexts[table] = noTable
	ch.classify[swIfIndex] = [2]uint32{table, noTable}
	ch.steer(swIfIndex, 0, true)
	return table
}

// VALIDATES: a TBF class is created and changed on VPP v26.06.
// PREVENTS: an excess rate or burst in a one-rate policer, which VPP refuses.
func TestScenarioTBFCreatedAndChanged(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	class := traffic.TrafficClass{Name: "c1", Rate: 1_000_000}
	mustApply(t, b, ch, map[string]traffic.InterfaceQoS{"eth0": qosOf(traffic.QdiscTBF, class)})
	class.Rate = 2_000_000
	mustApply(t, b, ch, map[string]traffic.InterfaceQoS{"eth0": qosOf(traffic.QdiscTBF, class)})
	live := ch.policers["ze/eth0/c1"].config
	if live.Cir != 2000 {
		t.Errorf("committed rate = %d kbps, want 2000", live.Cir)
	}
	if ch.outputs[5] != "ze/eth0/c1" {
		t.Errorf("output of eth0 has policer %q", ch.outputs[5])
	}
}

// VALIDATES: a class whose match and rate change polices the new traffic only.
// PREVENTS: a second table bind that VPP answers with success and ignores.
func TestScenarioChangedClass(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	mustApply(t, b, ch, eth0Of(matchClass("web", traffic.FilterProtocol, protocolTCP)))
	changed := matchClass("web", traffic.FilterProtocol, protocolUDP)
	changed.Rate = 3_000_000
	mustApply(t, b, ch, eth0Of(changed))
	mustPolice(t, ch, 5, 0, protocolUDP, 0, webPolicer)
	mustPolice(t, ch, 5, 0, protocolTCP, 0, "")
	if got := ch.policers[webPolicer].config.Cir; got != 3000 {
		t.Errorf("committed rate = %d kbps, want 3000", got)
	}
	mustHoldTables(t, ch, 2)
}

// VALIDATES: a removed class loses its policer and its traffic is not policed,
// while the class beside it keeps policing.
// PREVENTS: a policer deleted while a session of a bound table still names it.
func TestScenarioRemovedClass(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	web := matchClass("web", traffic.FilterProtocol, protocolTCP)
	mustApply(t, b, ch, eth0Of(web, matchClass("dns", traffic.FilterProtocol, protocolUDP)))
	mustPolice(t, ch, 5, 0, protocolUDP, 0, dnsPolicer)
	mustApply(t, b, ch, eth0Of(web))
	mustPolice(t, ch, 5, 0, protocolTCP, 0, webPolicer)
	mustPolice(t, ch, 5, 0, protocolUDP, 0, "")
	if got := eth0Policers(ch); !slices.Equal(got, []string{webPolicer}) {
		t.Errorf("policers of eth0 = %v, want only %s", got, webPolicer)
	}
	mustHoldTables(t, ch, 2)
}

// VALIDATES: the removal of the last class leaves nothing of Ze in VPP.
// PREVENTS: an unbind that names no table, which VPP skips, and a table delete
// whose vector count VPP refuses.
func TestScenarioLastClassRemoved(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	mustApply(t, b, ch, eth0Of(matchClass("web", traffic.FilterProtocol, protocolTCP)))
	mustApply(t, b, ch, map[string]traffic.InterfaceQoS{})
	mustHoldTables(t, ch, 0)
	if len(ch.classify) != 0 {
		t.Errorf("classify slots still in use: %v", ch.classify)
	}
	if got := eth0Policers(ch); len(got) != 0 {
		t.Errorf("policers of eth0 = %v, want none", got)
	}
}

// VALIDATES: a class that loses its match moves to the output and keeps its
// policer, and no classify table stays.
func TestScenarioClassLosesItsMatch(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	mustApply(t, b, ch, eth0Of(matchClass("web", traffic.FilterProtocol, protocolTCP)))
	index := ch.policers[webPolicer].index
	mustApply(t, b, ch, eth0Of(traffic.TrafficClass{Name: "web", Rate: 1_000_000}))
	mustPolice(t, ch, 5, 0, protocolTCP, 0, "")
	if ch.outputs[5] != webPolicer {
		t.Errorf("output of eth0 has policer %q, want %q", ch.outputs[5], webPolicer)
	}
	if got := ch.policers[webPolicer].index; got != index {
		t.Errorf("policer index = %d, want the first one, %d", got, index)
	}
	mustHoldTables(t, ch, 0)
}

// VALIDATES: each apply leaves the policer node once on each output arc.
// PREVENTS: one more pass through the policer per apply, which divides the rate.
func TestScenarioReappliesKeepOneOutputPass(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	for range 3 {
		mustApply(t, b, ch, eth0OneClassHTB())
	}
	for _, arc := range policerOutputArcs {
		if got := ch.arcs[outputArc{arc, 5}]; got != 1 {
			t.Errorf("a packet meets the policer %d times on %s, want 1", got, arc)
		}
	}
}

// VALIDATES: an apply binds the tables again when VPP lost the slot.
func TestScenarioRebindAfterALostSlot(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	desired := eth0Of(matchClass("web", traffic.FilterProtocol, protocolTCP))
	mustApply(t, b, ch, desired)
	delete(ch.classify, 5)
	mustPolice(t, ch, 5, 0, protocolTCP, 0, "")
	mustApply(t, b, ch, desired)
	mustPolice(t, ch, 5, 0, protocolTCP, 0, webPolicer)
	mustHoldTables(t, ch, 2)
}

// VALIDATES: a new Ze on a VPP that kept running polices with its own tables,
// removes those of the Ze before it, and leaves another owner's alone.
// PREVENTS: classify tables of the old Ze that police for ever.
func TestScenarioZeRestartOnALiveVPP(t *testing.T) {
	ch := newRestartChannel()
	foreign := addForeignTable(ch, 8)
	desired := eth0Of(matchClass("web", traffic.FilterProtocol, protocolTCP))
	mustApply(t, newOpsBackend(), ch, desired)
	mustApply(t, newOpsBackend(), ch, desired)
	mustPolice(t, ch, 5, 0, protocolTCP, 0, webPolicer)
	mustHoldTables(t, ch, 3)

	mustApply(t, newOpsBackend(), ch, map[string]traffic.InterfaceQoS{})
	mustPolice(t, ch, 5, 0, protocolTCP, 0, "")
	mustHoldTables(t, ch, 1)
	if ch.classify[8] != [2]uint32{foreign, noTable} {
		t.Errorf("slots of eth1 = %v, want the table of the other owner", ch.classify[8])
	}
	if got := eth0Policers(ch); len(got) != 0 {
		t.Errorf("policers of eth0 = %v, want none", got)
	}
}

// VALIDATES: a match on a VLAN sub-interface reads the IP header behind the tags.
// PREVENTS: a mask laid out for an untagged frame, which reads other octets.
func TestScenarioVLANSubInterface(t *testing.T) {
	for tags, name := range map[int]string{1: "eth0.100", 2: "eth0.200.300"} {
		t.Run(name, func(t *testing.T) {
			ch := newRestartChannel()
			sub := ethernetInterface(name, 12)
			sub.SupSwIfIndex, sub.SubNumberOfTags = 5, uint8(tags)
			ch.interfaces = append(ch.interfaces, sub)
			mustApply(t, newOpsBackend(), ch, map[string]traffic.InterfaceQoS{name: qosOf(traffic.QdiscHTB,
				matchClass("web", traffic.FilterProtocol, protocolTCP),
				matchClass("voice", traffic.FilterDSCP, dscpEF),
			)})
			mustPolice(t, ch, 12, tags, protocolTCP, 0, "ze/"+name+"/web")
			mustPolice(t, ch, 12, tags, protocolUDP, dscpEF, "ze/"+name+"/voice")
			mustPolice(t, ch, 12, tags, protocolUDP, 0, "")
		})
	}
}

// VALIDATES: default-class takes what no match took, and nothing else.
// PREVENTS: a default-class that Ze accepts and that polices nothing.
func TestScenarioDefaultClassBesideMatches(t *testing.T) {
	ch := newRestartChannel()
	qos := qosOf(traffic.QdiscHTB,
		matchClass("web", traffic.FilterProtocol, protocolTCP),
		matchClass("voice", traffic.FilterDSCP, dscpEF),
		matchClass("dns", traffic.FilterProtocol, protocolUDP))
	qos.Qdisc.DefaultClass = "dns"
	mustApply(t, newOpsBackend(), ch, map[string]traffic.InterfaceQoS{"eth0": qos})
	mustPolice(t, ch, 5, 0, protocolICMP, 0, dnsPolicer)
	mustPolice(t, ch, 5, 0, protocolUDP, 0, dnsPolicer)
	mustPolice(t, ch, 5, 0, protocolTCP, 0, webPolicer)
	mustPolice(t, ch, 5, 0, protocolICMP, dscpEF, "ze/eth0/voice")
}

// VALIDATES: a packet that matches a protocol class and a dscp class goes to the
// protocol class, whatever the order of the classes.
func TestScenarioProtocolBeforeDSCP(t *testing.T) {
	web := matchClass("web", traffic.FilterProtocol, protocolTCP)
	voice := matchClass("voice", traffic.FilterDSCP, dscpEF)
	for _, classes := range [][]traffic.TrafficClass{{web, voice}, {voice, web}} {
		ch := newRestartChannel()
		mustApply(t, newOpsBackend(), ch, eth0Of(classes...))
		mustPolice(t, ch, 5, 0, protocolTCP, dscpEF, webPolicer)
	}
}

// VALIDATES: a slot that holds another owner's table fails the apply, names the
// interface, and leaves VPP as it was.
// PREVENTS: a bind that VPP ignored, reported as a success.
func TestScenarioForeignTableInTheSlot(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	foreign := addForeignTable(ch, 5)
	err := applyWithOpsLocked(b, newGovppOps(ch), eth0Of(matchClass("web", traffic.FilterProtocol, protocolTCP)))
	if err == nil {
		t.Fatal("apply over the table of another owner succeeded")
	}
	if !strings.Contains(err.Error(), "interface eth0 already has a policer classify table") {
		t.Errorf("error does not say what holds the slot: %v", err)
	}
	mustFreeNothingInUse(t, ch)
	if ch.classify[5] != [2]uint32{foreign, noTable} {
		t.Errorf("slots of eth0 = %v, want only the table of the other owner", ch.classify[5])
	}
	mustHoldTables(t, ch, 1)
	if got := eth0Policers(ch); len(got) != 0 {
		t.Errorf("policers of eth0 = %v, want none", got)
	}
}

// VALIDATES: an interface that was deleted and made again is policed, with the
// index it had and with another one. The tables in the slot of an index that is
// gone are removed once an interface has that index.
// PREVENTS: a slot VPP kept from the deleted interface, which ignores a bind.
func TestScenarioInterfaceMadeAgain(t *testing.T) {
	desired := eth0Of(matchClass("web", traffic.FilterProtocol, protocolTCP))
	t.Run("same index", func(t *testing.T) {
		ch, b := newRestartChannel(), newOpsBackend()
		mustApply(t, b, ch, desired)
		ch.deleteInterface(5)
		ch.interfaces = append(ch.interfaces, ethernetInterface("eth0", 5))
		mustApply(t, b, ch, desired)
		mustPolice(t, ch, 5, 0, protocolTCP, 0, webPolicer)
		mustHoldTables(t, ch, 2)
	})
	t.Run("another index", func(t *testing.T) {
		ch, b := newRestartChannel(), newOpsBackend()
		mustApply(t, b, ch, desired)
		ch.deleteInterface(5)
		ch.interfaces = append(ch.interfaces, ethernetInterface("eth0", 9))
		mustApply(t, b, ch, desired)
		mustPolice(t, ch, 9, 0, protocolTCP, 0, webPolicer)
		mustHoldTables(t, ch, 4)

		ch.interfaces = append(ch.interfaces, ethernetInterface("eth7", 5))
		mustApply(t, b, ch, desired)
		mustPolice(t, ch, 5, 0, protocolTCP, 0, "")
		mustPolice(t, ch, 9, 0, protocolTCP, 0, webPolicer)
		mustHoldTables(t, ch, 2)
	})
}

// VALIDATES: the output policer of an interface that is made again with another
// index is not unbound at an index that never had one.
// PREVENTS: a write outside VPP's vector of output slots.
func TestScenarioOutputRemovedAfterTheIndexChanged(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	mustApply(t, b, ch, eth0OneClassHTB())
	ch.deleteInterface(5)
	ch.interfaces = append(ch.interfaces, ethernetInterface("eth0", 9))
	mustApply(t, b, ch, map[string]traffic.InterfaceQoS{})
	if got := eth0Policers(ch); len(got) != 0 {
		t.Errorf("policers of eth0 = %v, want none", got)
	}
}

// VALIDATES: a failed apply unbinds what it bound at the new index of an
// interface, so the removal that follows deletes a policer nothing uses.
// PREVENTS: a binding at an index the tracker does not hold.
func TestScenarioFailedApplyAfterTheIndexChanged(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	mustApply(t, b, ch, eth0OneClassHTB())
	ch.deleteInterface(5)
	ch.interfaces = append(ch.interfaces, ethernetInterface("eth0", 9))

	// The first class is bound before the second one fails.
	want := errors.New("no room for another policer")
	ch.fail["policer_add_del"] = want
	err := applyWithOpsLocked(b, newGovppOps(ch), eth0Of(
		traffic.TrafficClass{Name: "c1", Rate: 1_000_000}, traffic.TrafficClass{Name: "c2", Rate: 1_000_000}))
	if !errors.Is(err, want) {
		t.Fatalf("apply error = %v, want %v", err, want)
	}
	if name, bound := ch.outputs[9]; bound {
		t.Errorf("the failed apply left policer %q on the output of index 9", name)
	}
	delete(ch.fail, "policer_add_del")
	mustApply(t, b, ch, map[string]traffic.InterfaceQoS{})
	if got := eth0Policers(ch); len(got) != 0 {
		t.Errorf("policers of eth0 = %v, want none", got)
	}
}

// VALIDATES: an output bind that VPP carried out in part, or whose answer did
// not come in time, is released before its policer is deleted.
// PREVENTS: an output slot that names a deleted policer.
func TestScenarioOutputBindOfUnknownResult(t *testing.T) {
	refused := errors.New("the arc takes no feature")
	for name, tt := range map[string]struct {
		want   error
		breaks func(*restartChannel, api.Message) bool
	}{
		"half bound": {want: refused, breaks: func(_ *restartChannel, request api.Message) bool {
			req, isFeature := request.(*feature.FeatureEnableDisable)
			return isFeature && req.Enable
		}},
		"answer lost": {want: core.ErrReplyTimeout, breaks: func(ch *restartChannel, request api.Message) bool {
			req, isOutput := request.(*policer.PolicerOutput)
			// The startup cleanup binds too, before the class is created.
			if !isOutput || !req.Apply || ch.adds == 0 {
				return false
			}
			return ch.setOutput(req) == 0
		}},
	} {
		t.Run(name, func(t *testing.T) {
			ch, b := newRestartChannel(), newOpsBackend()
			broken := false
			ch.refuse = func(request api.Message) error {
				if broken || !tt.breaks(ch, request) {
					return nil
				}
				broken = true
				return tt.want
			}
			err := applyWithOpsLocked(b, newGovppOps(ch), eth0OneClassHTB())
			if !errors.Is(err, tt.want) {
				t.Fatalf("apply error = %v, want %v", err, tt.want)
			}
			mustFreeNothingInUse(t, ch)
			if bound, held := ch.outputs[5]; held {
				t.Errorf("output of eth0 has policer %q after the rollback", bound)
			}
			if got := eth0Policers(ch); len(got) != 0 {
				t.Errorf("policers of eth0 = %v, want none", got)
			}
			mustApply(t, b, ch, eth0OneClassHTB())
			if got := ch.arcs[outputArc{"ip4-output", 5}]; got != 1 {
				t.Errorf("a packet meets the policer %d times after the next apply, want 1", got)
			}
		})
	}
}

// VALIDATES: a removal VPP refuses fails the apply, and the next apply finishes it.
// PREVENTS: a policer deleted although the table that names it stayed.
func TestScenarioFailedRemovalIsFinishedNextTime(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	mustApply(t, b, ch, eth0Of(matchClass("web", traffic.FilterProtocol, protocolTCP)))
	want := errors.New("the table does not go")
	ch.refuse = func(request api.Message) error {
		if req, isTable := request.(*classify.ClassifyAddDelTable); isTable && !req.IsAdd {
			return want
		}
		return nil
	}
	if err := applyWithOpsLocked(b, newGovppOps(ch), map[string]traffic.InterfaceQoS{}); !errors.Is(err, want) {
		t.Fatalf("apply error = %v, want %v", err, want)
	}
	if got := eth0Policers(ch); !slices.Equal(got, []string{webPolicer}) {
		t.Errorf("policers of eth0 = %v, want %s while its table stays", got, webPolicer)
	}
	ch.refuse = nil
	mustApply(t, b, ch, map[string]traffic.InterfaceQoS{})
	mustHoldTables(t, ch, 0)
	if got := eth0Policers(ch); len(got) != 0 {
		t.Errorf("policers of eth0 = %v, want none", got)
	}
}

// VALIDATES: tables and a policer that someone removed from VPP by hand do not
// fail the removal of their class.
func TestScenarioRemovalOfWhatIsAlreadyGone(t *testing.T) {
	ch, b := newRestartChannel(), newOpsBackend()
	mustApply(t, b, ch, eth0Of(matchClass("web", traffic.FilterProtocol, protocolTCP)))
	delete(ch.classify, 5)
	clear(ch.tables)
	delete(ch.policers, webPolicer)
	mustApply(t, b, ch, map[string]traffic.InterfaceQoS{})
	if len(b.interfaceClassifyBindings) != 0 {
		t.Errorf("Ze still tracks %v", b.interfaceClassifyBindings)
	}
}
