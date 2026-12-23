// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- rate limits across applies
// Related: classify_linux.go -- addLimits and removeLimits
// Related: limit_fake_linux_test.go -- limitVPP, the VPP these tests apply to
// Related: limit_order_linux_test.go -- what holds between two steps of an apply

//go:build linux

package firewallvpp

import (
	"context"
	"encoding/binary"
	"errors"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/nat44_ed"
	"go.fd.io/govpp/binapi/policer"

	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	limitIface = interface_types.InterfaceIndex(5)
	sshLimit   = "ze-fw/wan/input/ssh"
	dnsLimit   = "ze-fw/wan/input/dns"
)

func oneLimitVPP() *limitVPP {
	return newLimitVPP(map[string]interface_types.InterfaceIndex{"eth0": limitIface})
}

func protocolPort(protocol string, port uint16) []firewall.Match {
	return []firewall.Match{
		firewall.MatchProtocol{Protocol: protocol},
		firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: port, Hi: port}}},
	}
}

func limitTerm(name string, bytesPerSecond uint64, matches ...firewall.Match) firewall.Term {
	return firewall.Term{
		Name:    name,
		Matches: matches,
		Actions: []firewall.Action{
			firewall.Limit{Rate: bytesPerSecond, Unit: "second", Dimension: firewall.RateDimensionBytes},
			firewall.Accept{},
		},
	}
}

func sshTerm(bytesPerSecond uint64) firewall.Term {
	return limitTerm("ssh", bytesPerSecond, protocolPort("tcp", 22)...)
}

func dnsTerm(bytesPerSecond uint64) firewall.Term {
	return limitTerm("dns", bytesPerSecond, protocolPort("udp", 53)...)
}

// inputTable is of family ip: the verifier refuses a limit in an inet table on a
// term that names no IPv4 address.
func inputTable(terms ...firewall.Term) []firewall.Table {
	return []firewall.Table{{
		Name:   "wan",
		Family: firewall.FamilyIP,
		Chains: []firewall.Chain{{
			Name: "input", IsBase: true, Type: firewall.ChainFilter,
			Hook: firewall.HookInput, Policy: firewall.PolicyDrop, Terms: terms,
		}},
	}}
}

// oneMaskTables is the number of tables of a main interface whose limits all
// compare the same octets: the root, and for each of the two frame layouts one
// table in each of the steps first, gate and later.
const oneMaskTables = 1 + 2*3

// frameTo builds the octets a session reads: an Ethernet header, the VLAN tags,
// an IPv4 header without options, and the two ports.
func frameTo(vlanTags int, protocol byte, source string, port uint16) []byte {
	ip := ethernetHeaderOctets + vlanTagOctets*vlanTags
	frame := make([]byte, ip+ipv4WindowOctets)
	for tag := range vlanTags {
		binary.BigEndian.PutUint16(frame[12+4*tag:], 0x8100)
		binary.BigEndian.PutUint16(frame[14+4*tag:], uint16(100+tag))
	}
	binary.BigEndian.PutUint16(frame[ip-2:], 0x0800)
	frame[ip] = 0x45
	frame[ip+ipv4ProtocolOctet] = protocol
	address := netip.MustParseAddr(source).As4()
	copy(frame[ip+ipv4SourceOctet:], address[:])
	binary.BigEndian.PutUint16(frame[ip+sourcePortOctet:], 40000)
	binary.BigEndian.PutUint16(frame[ip+destinationPortOctet:], port)
	return frame
}

func mustApplyLimits(t *testing.T, b *backend, vpp *limitVPP, terms ...firewall.Term) {
	t.Helper()
	if err := applyWithOpsLocked(b, vpp, inputTable(terms...)); err != nil {
		t.Fatalf("apply: %v", err)
	}
}

// assertPolicedBy checks which policer limits a frame. An empty want is a frame no
// limit applies to: it can still meet the policer that lets every packet through.
func assertPolicedBy(t *testing.T, vpp *limitVPP, swIfIndex interface_types.InterfaceIndex, frame []byte, want string) {
	t.Helper()
	got, limited := vpp.policerFor(swIfIndex, frame)
	if limited != (want != "") {
		t.Errorf("frame limited = %v by %q, want policer %q", limited, got, want)
		return
	}
	if limited && got != want {
		t.Errorf("frame meets policer %q, want %q", got, want)
	}
}

// assertNoLimits checks that VPP limits nothing. roots is the number of roots that
// earlier limits left, which hold no session and go on to no table.
func assertNoLimits(t *testing.T, vpp *limitVPP, roots int) {
	t.Helper()
	if len(vpp.slots) != 0 {
		t.Errorf("interfaces still bound: %v", vpp.slots)
	}
	if len(vpp.tables) != roots {
		t.Errorf("%d classify table(s) left, want %d", len(vpp.tables), roots)
	}
	for index, table := range vpp.tables {
		if len(table.sessions) != 0 || table.next != noTable {
			t.Errorf("classify table %d has %d sessions and goes on to table %d, want an empty root", index, len(table.sessions), table.next)
		}
	}
	if len(vpp.policers) != 0 {
		t.Errorf("policers left: %v", vpp.policers)
	}
}

// VALIDATES: a limit sends its packets to its own policer.
// PREVENTS: the index of VPP's reply being dropped, so that every limit used
// policer 0, here one that traffic control owns.
func TestLimitUsesThePolicerVPPNumbered(t *testing.T) {
	vpp := oneLimitVPP()
	vpp.policers[0] = policer.PolicerAddDel{Name: "ze/eth0/gold", Cir: 9}

	mustApplyLimits(t, newOpsBackend(), vpp, sshTerm(1_000_000))

	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 80), "")
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 17, "192.0.2.1", 22), "")
}

// VALIDATES: an apply of the same configuration changes no policer, which would
// empty its counters and fill its bucket, and leaves no second table.
// PREVENTS: VPP's refusal of a policer name it already holds, which failed every
// apply after the first and raised doctor-firewall-reapply after a lost connection.
func TestLimitAppliedTwice(t *testing.T) {
	vpp := oneLimitVPP()
	b := newOpsBackend()
	mustApplyLimits(t, b, vpp, sshTerm(1_000_000))
	mustApplyLimits(t, b, vpp, sshTerm(1_000_000))

	if vpp.created != 2 {
		t.Errorf("policers created = %d, want the one of ssh and the pass policer", vpp.created)
	}
	if vpp.updated != 0 {
		t.Errorf("policers updated = %d, want 0", vpp.updated)
	}
	if len(vpp.tables) != oneMaskTables {
		t.Errorf("classify tables = %d, want %d", len(vpp.tables), oneMaskTables)
	}
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
}

// VALIDATES: a changed rate reaches the policer VPP already holds.
// PREVENTS: a second create, which VPP refuses.
func TestLimitRateChanged(t *testing.T) {
	vpp := oneLimitVPP()
	b := newOpsBackend()
	mustApplyLimits(t, b, vpp, sshTerm(1_000_000))
	mustApplyLimits(t, b, vpp, sshTerm(2_000_000))

	if len(vpp.policers) != 2 {
		t.Fatalf("policers = %v, want the one of ssh and the pass policer", vpp.policers)
	}
	if got := vpp.policers[0].Cir; got != 16000 {
		t.Errorf("rate = %d kbit/s, want 16000", got)
	}
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
}

// VALIDATES: a removed term takes its policer and its session with it, the last
// one leaves an empty root and nothing else, and the next limit uses that root.
// PREVENTS: limits, tables and policers that stay after the configuration
// dropped them.
func TestLimitRemoved(t *testing.T) {
	vpp := oneLimitVPP()
	b := newOpsBackend()
	mustApplyLimits(t, b, vpp, sshTerm(1_000_000), dnsTerm(500_000))
	mustApplyLimits(t, b, vpp, dnsTerm(500_000))

	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), "")
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 17, "192.0.2.1", 53), dnsLimit)
	if len(vpp.policers) != 2 {
		t.Errorf("policers = %v, want the one of dns and the pass policer", vpp.policers)
	}

	if err := applyWithOpsLocked(b, vpp, oneChainTable()); err != nil {
		t.Fatalf("apply without a limit: %v", err)
	}
	assertNoLimits(t, vpp, 1)

	mustApplyLimits(t, b, vpp, sshTerm(1_000_000))
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
	if len(vpp.tables) != oneMaskTables {
		t.Errorf("classify tables = %d, want %d", len(vpp.tables), oneMaskTables)
	}
}

// VALIDATES: each term of an interface limits its own packets, in term order.
// The first and the third term compare the same octets, so putting them in one
// table would let the third take packets of the second. Terms that share a packet
// are refused before the apply (planTerm), so this programs them directly.
// PREVENTS: one binding per term. The slot of an interface holds one table, so
// only the first term limited anything.
func TestLimitSeveralTermsOnOneInterface(t *testing.T) {
	var limits []termLimit
	for _, term := range []firewall.Term{
		limitTerm("ten", 1_000_000, sourceTerm("", "10.0.0.0/8").Matches...),
		sshTerm(1_000_000),
		limitTerm("eleven", 1_000_000, sourceTerm("", "11.0.0.0/8").Matches...),
	} {
		alone := inputTable(term)
		limit, _, err := planTerm(&alone[0], &alone[0].Chains[0], 0)
		if err != nil {
			t.Fatal(err)
		}
		limits = append(limits, limit)
	}
	vpp := oneLimitVPP()
	var undo []func() error
	if err := addLimits(vpp, vpp.ifaces, limits, newLimitState(), newLimitState(), &undo); err != nil {
		t.Fatal(err)
	}

	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "10.0.0.1", 22), "ze-fw/wan/input/ten")
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "11.0.0.1", 22), sshLimit)
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "11.0.0.1", 80), "ze-fw/wan/input/eleven")
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "12.0.0.1", 80), "")
}

// VALIDATES: an apply of three terms that share no packet, of which the first
// and the third compare the same octets, limits the packets of each.
// PREVENTS: a config the check accepts and of which one term limits nothing.
func TestLimitDisjointTermsApplied(t *testing.T) {
	sshFrom := func(name, prefix string) firewall.Term {
		return limitTerm(name, 1_000_000, append(protocolPort("tcp", 22), sourceTerm("", prefix).Matches...)...)
	}
	vpp := oneLimitVPP()
	mustApplyLimits(t, newOpsBackend(), vpp, sshFrom("ten", "10.0.0.0/8"), dnsTerm(500_000), sshFrom("eleven", "11.0.0.0/8"))

	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "10.0.0.1", 22), "ze-fw/wan/input/ten")
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 17, "10.0.0.1", 53), dnsLimit)
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "11.0.0.1", 22), "ze-fw/wan/input/eleven")
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "12.0.0.1", 22), "")
}

// VALIDATES: a VLAN sub-interface reads the same header fields four octets
// further on.
// PREVENTS: a mask laid out from the start of the IP header, while the VPP node
// reads from the start of the frame.
func TestLimitOnAVLANSubInterface(t *testing.T) {
	const vlan = interface_types.InterfaceIndex(6)
	vpp := newLimitVPP(map[string]interface_types.InterfaceIndex{"local0": 0, "eth0": limitIface, "eth0.100": vlan})
	delete(vpp.offsets, 0)
	vpp.offsets[vlan] = ethernetHeaderOctets + vlanTagOctets

	mustApplyLimits(t, newOpsBackend(), vpp, sshTerm(1_000_000))

	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
	assertPolicedBy(t, vpp, vlan, frameTo(1, 6, "192.0.2.1", 22), sshLimit)
	assertPolicedBy(t, vpp, vlan, frameTo(1, 6, "192.0.2.1", 80), "")
}

// VALIDATES: an apply that fails at any write before the removal of the previous
// limits leaves VPP as it was, says so by not reporting the running config lost,
// and the next apply succeeds. A failure in the removal reports it lost.
// PREVENTS: a half programmed interface after a failed commit.
func TestLimitFailedApplyKeepsThePrevious(t *testing.T) {
	restored, lost := 0, 0
	for failing := 1; ; failing++ {
		vpp := oneLimitVPP()
		b := newOpsBackend()
		mustApplyLimits(t, b, vpp, sshTerm(1_000_000))
		policers := maps.Clone(vpp.policers)
		slots := maps.Clone(vpp.slots)
		tables := cloneTables(vpp.tables)
		acls := slices.Clone(vpp.existingACL)

		vpp.writes, vpp.failWrite = 0, failing
		err := applyWithOpsLocked(b, vpp, inputTable(sshTerm(2_000_000), dnsTerm(500_000)))
		if vpp.writes < failing {
			if err != nil {
				t.Fatalf("apply with no scripted failure: %v", err)
			}
			break
		}
		if !errors.Is(err, errScripted) {
			t.Fatalf("write %d: apply = %v, want the scripted failure", failing, err)
		}
		if errors.Is(err, sdk.ErrRunningConfigLost) {
			lost++
		} else {
			restored++
			if !reflect.DeepEqual(vpp.policers, policers) {
				t.Errorf("write %d: policers = %v, want %v", failing, vpp.policers, policers)
			}
			if !maps.Equal(vpp.slots, slots) {
				t.Errorf("write %d: slots = %v, want %v", failing, vpp.slots, slots)
			}
			if !reflect.DeepEqual(vpp.tables, tables) {
				t.Errorf("write %d: classify tables = %v, want %v", failing, vpp.tables, tables)
			}
			if !reflect.DeepEqual(vpp.existingACL, acls) {
				t.Errorf("write %d: ACLs = %v, want %v", failing, vpp.existingACL, acls)
			}
		}

		mustApplyLimits(t, b, vpp, dnsTerm(500_000))
		assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), "")
		assertPolicedBy(t, vpp, limitIface, frameTo(0, 17, "192.0.2.1", 53), dnsLimit)
		if len(vpp.tables) != oneMaskTables || len(vpp.policers) != 2 {
			t.Errorf("write %d: the next apply left %d tables and policers %v, want %d tables, the policer of dns and the pass policer", failing, len(vpp.tables), vpp.policers, oneMaskTables)
		}
	}
	if restored == 0 || lost == 0 {
		t.Errorf("%d failures restored the config and %d lost it, want some of each", restored, lost)
	}
}

func cloneTables(tables map[uint32]*fakeTable) map[uint32]*fakeTable {
	copied := make(map[uint32]*fakeTable, len(tables))
	for index, table := range tables {
		held := *table
		held.sessions = slices.Clone(table.sessions)
		copied[index] = &held
	}
	return copied
}

// VALIDATES: when the rollback fails too, the packets stay limited, the error
// reports the running config lost, and the next apply clears what is left and
// programs the limits.
// PREVENTS: an apply that trusts a state VPP does not hold, and a rollback that
// takes the limits away from an ACL it could not take away.
func TestLimitAfterAFailedRollback(t *testing.T) {
	vpp := oneLimitVPP()
	b := newOpsBackend()
	mustApplyLimits(t, b, vpp, sshTerm(1_000_000))

	vpp.bindFailOn[limitIface] = errScripted
	err := applyWithOpsLocked(b, vpp, inputTable(sshTerm(2_000_000)))
	if !errors.Is(err, errScripted) {
		t.Fatalf("apply = %v, want the scripted failure", err)
	}
	if !errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Errorf("apply = %v, and it does not report the running config lost", err)
	}
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), sshLimit)

	delete(vpp.bindFailOn, limitIface)
	mustApplyLimits(t, b, vpp, sshTerm(2_000_000))

	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
	if len(vpp.tables) != oneMaskTables {
		t.Errorf("classify tables = %d, want %d", len(vpp.tables), oneMaskTables)
	}
	if len(vpp.policers) != 2 {
		t.Errorf("policers = %v, want the one of ssh and the pass policer", vpp.policers)
	}
}

var errNoProcessIdentity = errors.New("the connected process has no identity")

// unidentifiedVPP is a connection whose process cannot be told from the last.
// A process lease needs a live VPP peer, so a unit test has no other one.
type unidentifiedVPP struct{}

func (unidentifiedVPP) ConnectionGeneration() (uint64, error) { return 1, nil }

func (unidentifiedVPP) RetainProcessForGeneration(uint64) (*vppcomp.ProcessLease, error) {
	return nil, errNoProcessIdentity
}

// VALIDATES: a VPP that restarted empty gets every limit again.
// PREVENTS: indexes of the old process used in the new one, where they name
// nothing or an object of another owner.
func TestLimitAfterVPPRestartedEmpty(t *testing.T) {
	b := newOpsBackend()
	mustApplyLimits(t, b, oneLimitVPP(), sshTerm(1_000_000))

	b.mu.Lock()
	b.forgetRestartedProcess(unidentifiedVPP{})
	b.mu.Unlock()

	after := oneLimitVPP()
	after.tables[0] = &fakeTable{mask: make([]byte, classifyVectorOctets), next: noTable}
	mustApplyLimits(t, b, after, sshTerm(1_000_000))

	assertPolicedBy(t, after, limitIface, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
	if _, kept := after.tables[0]; !kept {
		t.Error("the apply deleted a table of another owner")
	}
}

// VALIDATES: a new Ze removes the limits an earlier one left in the same VPP,
// and touches nothing else.
// PREVENTS: a refused policer name after a Ze restart, and the policers of
// traffic control or the tables of another owner taken for the firewall's.
func TestLimitAfterZeRestarted(t *testing.T) {
	vpp := oneLimitVPP()
	vpp.policers[0] = policer.PolicerAddDel{Name: "ze/eth0/gold", Cir: 9}
	vpp.tables[0] = &fakeTable{
		mask: make([]byte, classifyVectorOctets), next: noTable,
		sessions: []fakeSession{{match: make([]byte, classifyVectorOctets), policer: 0, tag: 0}},
	}
	mustApplyLimits(t, newOpsBackend(), vpp, sshTerm(1_000_000), dnsTerm(500_000))

	restarted := newOpsBackend()
	mustApplyLimits(t, restarted, vpp, dnsTerm(500_000))
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), "")
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 17, "192.0.2.1", 53), dnsLimit)

	if err := applyWithOpsLocked(newOpsBackend(), vpp, oneChainTable()); err != nil {
		t.Fatalf("apply without a limit: %v", err)
	}
	if len(vpp.slots) != 0 {
		t.Errorf("interfaces still bound: %v", vpp.slots)
	}
	if len(vpp.tables) != 2 || vpp.tables[0] == nil {
		t.Errorf("classify tables = %v, want only the other owner's table 0 and one empty root", vpp.tables)
	}
	if len(vpp.policers) != 1 || vpp.policers[0].Name != "ze/eth0/gold" {
		t.Errorf("policers = %v, want only the one of traffic control", vpp.policers)
	}
}

// VALIDATES: a slot another owner holds is refused by name and left alone.
// PREVENTS: a commit that succeeds while VPP ignored the binding, which it
// answers with success.
func TestLimitRefusesASlotOfAnotherOwner(t *testing.T) {
	vpp := oneLimitVPP()
	vpp.tables[0] = &fakeTable{mask: make([]byte, classifyVectorOctets), next: noTable}
	vpp.slots[limitIface] = 0

	err := applyWithOpsLocked(newOpsBackend(), vpp, inputTable(sshTerm(1_000_000)))
	if err == nil {
		t.Fatal("a slot of another owner was accepted")
	}
	if !strings.Contains(err.Error(), "eth0") {
		t.Errorf("the refusal does not name the interface: %v", err)
	}
	if table, bound := vpp.slots[limitIface]; !bound || table != 0 {
		t.Errorf("the slot holds table %d (bound %v), want table 0 of its owner", table, bound)
	}
	if len(vpp.tables) != 1 {
		t.Errorf("classify tables = %d, want 1", len(vpp.tables))
	}
	if len(vpp.policers) != 0 {
		t.Errorf("policers left: %v", vpp.policers)
	}
}

// VALIDATES: an interface that takes the index of a deleted one gets the limits.
// PREVENTS: a slot that keeps the table of the deleted interface, which VPP does
// not clear, and that would read as another owner's.
func TestLimitOnAReusedInterfaceIndex(t *testing.T) {
	vpp := newLimitVPP(map[string]interface_types.InterfaceIndex{"eth0": limitIface, "eth1": 6})
	b := newOpsBackend()
	mustApplyLimits(t, b, vpp, sshTerm(1_000_000))

	vpp.deleteInterface("eth1")
	mustApplyLimits(t, b, vpp, sshTerm(1_000_000))
	if table, bound := vpp.slots[6]; bound && vpp.tables[table] == nil {
		t.Fatalf("the slot of the deleted interface names table %d, which is gone", table)
	}

	vpp.ifaces["eth2"] = 6
	mustApplyLimits(t, b, vpp, sshTerm(1_000_000))
	assertPolicedBy(t, vpp, 6, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
	if len(vpp.tables) != oneMaskTables {
		t.Errorf("classify tables = %d, want %d", len(vpp.tables), oneMaskTables)
	}

	// The interface was replaced between two applies, so its slot still names the
	// root and polices nothing.
	vpp.deleteInterface("eth2")
	vpp.ifaces["eth3"] = 6
	mustApplyLimits(t, b, vpp, sshTerm(1_000_000))
	assertPolicedBy(t, vpp, 6, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
}

// VALIDATES: a new Ze puts the limits on an interface that took the index of a
// deleted VLAN, whose slot names a root of an earlier Ze for another IP offset. An
// apply that fails at any write and does not report the running config lost leaves
// every slot as it was, and the next apply succeeds.
// PREVENTS: every commit refused, because Ze reads its own root in the slot as the
// table of another owner.
func TestLimitOnAReusedInterfaceIndexAfterZeRestarted(t *testing.T) {
	const reused = interface_types.InterfaceIndex(6)
	restored := 0
	for failing := 1; ; failing++ {
		vpp := newLimitVPP(map[string]interface_types.InterfaceIndex{"eth0": limitIface, "eth0.100": reused})
		vpp.offsets[reused] = ethernetHeaderOctets + vlanTagOctets
		mustApplyLimits(t, newOpsBackend(), vpp, sshTerm(1_000_000))
		vpp.deleteInterface("eth0.100")
		vpp.ifaces["eth2"], vpp.offsets[reused] = reused, ethernetHeaderOctets
		slots := maps.Clone(vpp.slots)

		b := newOpsBackend()
		vpp.writes, vpp.failWrite = 0, failing
		err := applyWithOpsLocked(b, vpp, inputTable(sshTerm(1_000_000)))
		done := vpp.writes < failing
		if done && err != nil {
			t.Fatalf("apply with no scripted failure: %v", err)
		}
		if !done {
			if !errors.Is(err, errScripted) {
				t.Fatalf("write %d: apply = %v, want the scripted failure", failing, err)
			}
			if !errors.Is(err, sdk.ErrRunningConfigLost) {
				restored++
				if !maps.Equal(vpp.slots, slots) {
					t.Errorf("write %d: slots = %v, want %v", failing, vpp.slots, slots)
				}
			}
			vpp.failWrite = 0
			mustApplyLimits(t, b, vpp, sshTerm(1_000_000))
		}

		for _, swIfIndex := range vpp.ifaces {
			assertPolicedBy(t, vpp, swIfIndex, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
		}
		if want := oneMaskTables + 1; len(vpp.tables) != want {
			t.Errorf("write %d: classify tables = %d, want %d with the empty root of the VLAN", failing, len(vpp.tables), want)
		}
		if len(vpp.harm) != 0 {
			t.Errorf("write %d: %v", failing, errors.Join(vpp.harm...))
		}
		if done {
			break
		}
	}
	if restored == 0 {
		t.Error("no failure restored the slots, so none was checked")
	}
}

// VALIDATES: a new Ze that removes the limits leaves the root that the slot of a
// deleted interface can still name, and a later Ze puts limits on the interface
// that gets the index.
// PREVENTS: a slot that names a deleted table. VPP then refuses to clear it, and
// the interface can have no limit.
func TestLimitsRemovedAfterZeRestartedKeepTheRoot(t *testing.T) {
	const deleted = interface_types.InterfaceIndex(6)
	vpp := newLimitVPP(map[string]interface_types.InterfaceIndex{"eth0": limitIface, "eth1": deleted})
	mustApplyLimits(t, newOpsBackend(), vpp, sshTerm(1_000_000))
	vpp.deleteInterface("eth1")

	if err := applyWithOpsLocked(newOpsBackend(), vpp, oneChainTable()); err != nil {
		t.Fatalf("apply without a limit: %v", err)
	}
	if len(vpp.tables) != 1 {
		t.Errorf("classify tables = %d, want the empty root", len(vpp.tables))
	}
	if table, bound := vpp.slots[deleted]; !bound || vpp.tables[table] == nil {
		t.Fatalf("the slot of the deleted interface names table %d (bound %v), which is gone", table, bound)
	}

	vpp.ifaces["eth2"] = deleted
	mustApplyLimits(t, newOpsBackend(), vpp, sshTerm(1_000_000))
	assertPolicedBy(t, vpp, deleted, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
	if len(vpp.harm) != 0 {
		t.Error(errors.Join(vpp.harm...))
	}
}

// VALIDATES: a limit is refused, before any write, while an interface has NAT44 or
// is in a bridge domain or a cross-connect. The refusal names the interface and a
// fix, and rules without a limit are still applied.
// PREVENTS: a limit that VPP never applies to a packet the ACL accepted, because
// the packet takes the layer 2 path or has another address at the policer.
func TestLimitRefusedOnAnInterfaceVPPSwitchesOrTranslates(t *testing.T) {
	only := map[interface_types.InterfaceIndex]bool{limitIface: true}
	for _, tc := range []struct {
		name string
		set  func(vpp *limitVPP)
		want []string
	}{
		{
			name: "nat44", set: func(vpp *limitVPP) { vpp.translated = only },
			want: []string{"interface eth0, where VPP does NAT44", "fix: run vppctl nat44 plugin disable"},
		},
		{
			name: "bridge or cross-connect", set: func(vpp *limitVPP) { vpp.switched = only },
			want: []string{"interface eth0, which is in a VPP bridge domain or cross-connect", "fix: take interface eth0 out of"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vpp := oneLimitVPP()
			tc.set(vpp)
			requireRefusal(t, applyWithOpsLocked(newOpsBackend(), vpp, inputTable(sshTerm(1_000_000))), tc.want...)
			if vpp.writes != 0 {
				t.Errorf("the refused apply made %d writes", vpp.writes)
			}
			mustApplyLimits(t, newOpsBackend(), vpp, acceptTerm("web", protocolPort("tcp", 80)...))
		})
	}
}

// outputInterfaceStream answers Nat44EdOutputInterfaceGet as VPP does: some
// interfaces, then a reply whose cursor says where the next request starts.
type outputInterfaceStream struct {
	pages  map[uint32][]api.Message
	queue  []api.Message
	closed bool
}

func (*outputInterfaceStream) Context() context.Context { return context.Background() }

func (s *outputInterfaceStream) SendMsg(message api.Message) error {
	request, ok := message.(*nat44_ed.Nat44EdOutputInterfaceGet)
	if !ok {
		return errScripted
	}
	s.queue = append(s.queue, s.pages[request.Cursor]...)
	return nil
}

func (s *outputInterfaceStream) RecvMsg() (api.Message, error) {
	if len(s.queue) == 0 {
		return nil, errScripted
	}
	message := s.queue[0]
	s.queue = s.queue[1:]
	return message, nil
}

func (s *outputInterfaceStream) Close() error {
	s.closed = true
	return nil
}

// VALIDATES: the interfaces of masquerade are read to the last page, an error of
// VPP is returned, and the stream is closed.
// PREVENTS: a limit accepted on an interface with NAT that VPP listed on a later
// page.
func TestNATOutputInterfaces(t *testing.T) {
	const again, internal = int32(api.EAGAIN), int32(api.UNSPECIFIED)
	details := func(index interface_types.InterfaceIndex) api.Message {
		return &nat44_ed.Nat44EdOutputInterfaceDetails{SwIfIndex: index}
	}
	end := func(retval int32, cursor uint32) api.Message {
		return &nat44_ed.Nat44EdOutputInterfaceGetReply{Retval: retval, Cursor: cursor}
	}
	for _, tc := range []struct {
		name  string
		pages map[uint32][]api.Message
		found []interface_types.InterfaceIndex
		want  error
	}{
		{name: "none", pages: map[uint32][]api.Message{0: {end(0, noTable)}}},
		{
			name:  "two pages",
			pages: map[uint32][]api.Message{0: {details(5), end(again, 7)}, 7: {details(6), end(0, noTable)}},
			found: []interface_types.InterfaceIndex{5, 6},
		},
		{name: "refused", pages: map[uint32][]api.Message{0: {end(internal, 0)}}, want: api.UNSPECIFIED},
		{name: "connection lost", pages: map[uint32][]api.Message{0: {details(5)}}, found: []interface_types.InterfaceIndex{5}, want: errScripted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := &outputInterfaceStream{pages: tc.pages}
			ops := &govppOps{openStream: func(context.Context, ...api.StreamOption) (api.Stream, error) { return stream, nil }}
			translated := make(map[interface_types.InterfaceIndex]bool)
			if err := ops.natOutputInterfaces(translated); !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
			if got := slices.Sorted(maps.Keys(translated)); !slices.Equal(got, tc.found) {
				t.Errorf("interfaces = %v, want %v", got, tc.found)
			}
			if !stream.closed {
				t.Error("the stream is still open")
			}
		})
	}
}

// VALIDATES: an interface without Ethernet frames refuses the limit by name.
// PREVENTS: a session that compares the wrong octets of a tunnelled packet.
func TestLimitRefusesAnInterfaceWithoutEthernet(t *testing.T) {
	vpp := oneLimitVPP()
	delete(vpp.offsets, limitIface)

	err := applyWithOpsLocked(newOpsBackend(), vpp, inputTable(sshTerm(1_000_000)))
	if err == nil {
		t.Fatal("a limit on an interface without Ethernet frames was accepted")
	}
	if !strings.Contains(err.Error(), "eth0") {
		t.Errorf("the refusal does not name the interface: %v", err)
	}
	assertNoLimits(t, vpp, 0)
}

// VALIDATES: a mark-set is refused and binds no classify table.
// PREVENTS: the IP classify table it used to bind, which drops the packets sent
// to the router's own address.
func TestApplyRefusesMarkSet(t *testing.T) {
	vpp := oneLimitVPP()
	err := applyWithOpsLocked(newOpsBackend(), vpp, inputTable(firewall.Term{
		Name:    "voip",
		Matches: protocolPort("udp", 5060),
		Actions: []firewall.Action{firewall.SetMark{Value: 0x10}, firewall.Accept{}},
	}))
	if err == nil {
		t.Fatal("mark-set was accepted")
	}
	if !strings.Contains(err.Error(), "mark-set is not supported by backend vpp") {
		t.Errorf("refusal = %v, want one that names mark-set", err)
	}
	assertNoLimits(t, vpp, 0)
}

// VALIDATES: the slot claim tells an occupied slot from a free one through the
// delete, the one call for which VPP compares the table.
func TestClaimPolicerSlot(t *testing.T) {
	cases := []struct {
		name    string
		answers []error
		held    bool
		calls   int
		want    error
	}{
		{name: "free", answers: []error{nil, nil, nil}, held: true, calls: 3},
		{name: "another owner", answers: []error{nil, api.NO_SUCH_TABLE}, calls: 2},
		{name: "add fails", answers: []error{errScripted}, calls: 1, want: errScripted},
		{name: "compare fails", answers: []error{nil, errScripted}, calls: 2, want: errScripted},
		{name: "second add fails", answers: []error{nil, nil, errScripted}, calls: 3, want: errScripted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			held, err := claimPolicerSlot(func(bool) error {
				answer := tc.answers[calls]
				calls++
				return answer
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
			if held != tc.held {
				t.Errorf("held = %v, want %v", held, tc.held)
			}
			if calls != tc.calls {
				t.Errorf("calls = %d, want %d", calls, tc.calls)
			}
		})
	}
}
