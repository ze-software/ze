// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- what holds between two steps of an apply
// Related: reconcile_linux.go -- the steps and their undo
// Related: limit_fake_linux_test.go -- limitVPP, which calls watch after each write

//go:build linux

package firewallvpp

import (
	"errors"
	"testing"

	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// arrivals holds the packets the tests below follow, each with no tag and with a
// tag of VLAN id 0 of two types: packets with ports, and later fragments.
var arrivals = func() []arrival {
	const tcp, udp = ip_types.IP_API_PROTO_TCP, ip_types.IP_API_PROTO_UDP
	var packets []arrival
	for _, tag := range []uint16{0, 0x8100, 0x88a8} {
		packets = append(packets,
			arrival{protocol: tcp, port: 22, tag: tag},
			arrival{protocol: tcp, port: 53, tag: tag},
			arrival{protocol: tcp, port: 80, tag: tag},
			arrival{protocol: udp, port: 53, tag: tag},
			arrival{protocol: tcp, later: true, tag: tag},
			arrival{protocol: udp, later: true, tag: tag},
		)
	}
	return packets
}()

// termTakes reports whether VPP takes a packet for a term. A later fragment has no
// port, and VPP takes it for a term that names one.
func termTakes(term *firewall.Term, packet arrival) bool {
	for _, m := range term.Matches {
		switch v := m.(type) {
		case firewall.MatchProtocol:
			if protocol, known := firewall.ProtocolNumber(v.Protocol); !known || protocol != byte(packet.protocol) {
				return false
			}
		case firewall.MatchDestinationPort:
			if !packet.later && v.Ranges[0].Lo != packet.port {
				return false
			}
		default:
			panic("BUG: these tests use a match that termTakes does not know")
		}
	}
	return true
}

// owed answers what a config owes a packet: whether it accepts it, and the
// policer that limits it, which is empty for a packet without a limit.
func owed(terms []firewall.Term, packet arrival) (policerName string, accepted bool) {
	for i := range terms {
		if !termTakes(&terms[i], packet) {
			continue
		}
		if accepts, _ := termVerdicts(&terms[i]); !accepts {
			return "", false
		}
		if termHasLimit(&terms[i]) {
			return limitPolicerName("wan", "input", terms[i].Name), true
		}
		return "", true
	}
	return "", false
}

// breach answers the first packet that VPP accepts and does not treat as one of
// the configs says. A packet that one of them limits and another accepts without
// a limit may get either.
func breach(vpp *limitVPP, configs ...[]firewall.Term) string {
	for name, swIfIndex := range vpp.ifaces {
		for _, packet := range arrivals {
			if !vpp.takes(swIfIndex, packet) {
				continue
			}
			withLimit, without := false, false
			for _, terms := range configs {
				policerName, accepted := owed(terms, packet)
				if !accepted {
					continue
				}
				if policerName == "" {
					without = true
				} else {
					withLimit = true
				}
			}
			if withLimit && without {
				continue
			}
			met, limited := vpp.policerFor(swIfIndex, packet.frame())
			switch {
			case !withLimit && !without:
				return name + ": " + packet.String() + " is accepted, and no config accepts it"
			case withLimit && !limited:
				return name + ": " + packet.String() + " is accepted at any rate"
			case without && limited:
				return name + ": " + packet.String() + " has no limit in the config, and meets " + met
			}
		}
	}
	return ""
}

// assertHolds checks that VPP does with every packet what terms say, and names
// the policer of each limit.
func assertHolds(t *testing.T, vpp *limitVPP, terms []firewall.Term) {
	t.Helper()
	for name, swIfIndex := range vpp.ifaces {
		for _, packet := range arrivals {
			want, accepted := owed(terms, packet)
			if got := vpp.takes(swIfIndex, packet); got != accepted {
				t.Errorf("%s: %s accepted = %v, want %v", name, packet, got, accepted)
				continue
			}
			if !accepted {
				continue
			}
			met, limited := vpp.policerFor(swIfIndex, packet.frame())
			if limited != (want != "") {
				t.Errorf("%s: %s limited = %v by %q, want policer %q", name, packet, limited, met, want)
				continue
			}
			if limited && met != want {
				t.Errorf("%s: %s meets %q, want %q", name, packet, met, want)
			}
		}
	}
}

// verdicts answers which packets VPP accepts on each interface.
func verdicts(vpp *limitVPP) map[string]bool {
	answers := make(map[string]bool)
	for name, swIfIndex := range vpp.ifaces {
		for _, packet := range arrivals {
			answers[name+": "+packet.String()] = vpp.takes(swIfIndex, packet)
		}
	}
	return answers
}

// configChange is an apply over a VPP that holds before. An empty before is a VPP
// with no firewall.
type configChange struct {
	name          string
	before, after []firewall.Term
}

func configChanges() []configChange {
	ssh, dns := sshTerm(1_000_000), dnsTerm(500_000)
	web := acceptTerm("web", protocolPort("tcp", 80)...)
	openSSH := acceptTerm("ssh", protocolPort("tcp", 22)...)
	openDNS := acceptTerm("dns", protocolPort("udp", 53)...)
	return []configChange{
		{name: "first apply", after: []firewall.Term{ssh, web}},
		{name: "unchanged", before: []firewall.Term{ssh, web}, after: []firewall.Term{ssh, web}},
		{name: "another rate", before: []firewall.Term{ssh}, after: []firewall.Term{sshTerm(2_000_000)}},
		{
			name:   "another port under the same name",
			before: []firewall.Term{ssh, web},
			after:  []firewall.Term{limitTerm("ssh", 1_000_000, protocolPort("tcp", 53)...), web},
		},
		{name: "a term more", before: []firewall.Term{ssh}, after: []firewall.Term{dns, ssh}},
		{name: "a term less", before: []firewall.Term{ssh, dns}, after: []firewall.Term{dns}},
		{name: "a limit more", before: []firewall.Term{ssh, openDNS}, after: []firewall.Term{ssh, dns}},
		{name: "a limit less", before: []firewall.Term{ssh, dns}, after: []firewall.Term{ssh, openDNS}},
		{name: "every limit removed", before: []firewall.Term{ssh, web}, after: []firewall.Term{openSSH, web}},
		// smtp takes every later TCP fragment, so web accepts none before ssh.
		{
			name:   "an accept of the same protocol before the limit",
			before: []firewall.Term{ssh},
			after:  []firewall.Term{{Name: "smtp", Matches: protocolPort("tcp", 25), Actions: []firewall.Action{firewall.Drop{}}}, web, ssh},
		},
		{name: "every accept removed", before: []firewall.Term{ssh}, after: []firewall.Term{{Name: "none", Actions: []firewall.Action{firewall.Drop{}}}}},
	}
}

// writeFailure is one way a write can fail.
type writeFailure struct {
	name   string
	script func(vpp *limitVPP, write int)
	want   error
}

var writeFailures = []writeFailure{
	{name: "refused", want: errScripted, script: func(vpp *limitVPP, write int) { vpp.failWrite = write }},
	{name: "answer lost", want: core.ErrReplyTimeout, script: func(vpp *limitVPP, write int) { vpp.loseReply = write }},
	{
		name: "answer lost, then silence", want: core.ErrReplyTimeout,
		script: func(vpp *limitVPP, write int) { vpp.loseReply, vpp.goesSilent = write, true },
	},
}

// failEachWrite makes the apply of change once for each of its writes, with that
// write failing, and hands check the VPP it leaves. watch runs after each write
// that VPP carried out, those of the undo included.
func failEachWrite(
	t *testing.T,
	change configChange,
	failure writeFailure,
	watch func(vpp *limitVPP, failing int),
	check func(b *backend, vpp *limitVPP, failing int, before map[string]bool, err error),
) {
	t.Helper()
	for failing := 1; ; failing++ {
		vpp := newLimitVPP(map[string]interface_types.InterfaceIndex{"eth0": 5, "eth1": 6})
		b := newOpsBackend()
		if len(change.before) != 0 {
			mustApplyLimits(t, b, vpp, change.before...)
		}
		before := verdicts(vpp)

		vpp.writes = 0
		failure.script(vpp, failing)
		vpp.watch = func() { watch(vpp, failing) }
		err := applyWithOpsLocked(b, vpp, inputTable(change.after...))
		vpp.watch = nil
		if vpp.writes < failing {
			if err != nil {
				t.Fatalf("apply with no failure: %v", err)
			}
			if failing == 1 {
				t.Fatal("the apply made no write")
			}
			return // Each write has failed once.
		}
		if !errors.Is(err, failure.want) {
			t.Fatalf("failing write %d: apply = %v, want %v", failing, err, failure.want)
		}
		vpp.failWrite, vpp.loseReply, vpp.goesSilent, vpp.silent = 0, 0, false, false
		check(b, vpp, failing, before, err)
	}
}

// VALIDATES: after every single write of an apply, and of the undo that follows
// a failure at any of them, an accepted packet of a limited term meets a limit,
// and an accepted packet of any other term passes. This holds for packets with
// ports and for later fragments, with and without a VLAN tag of id 0. An apply
// that failed left the previous verdicts, or reported the running config lost,
// and no table goes on to a deleted one.
// PREVENTS: an ACL that goes live before the limit of its term, a reload that
// takes an unchanged limit out for a moment, a removed term whose limit goes
// before its accept, and a limit that takes the packets of another term.
func TestNoAcceptWithoutItsLimit(t *testing.T) {
	for _, change := range configChanges() {
		for _, failure := range writeFailures {
			t.Run(change.name+"/"+failure.name, func(t *testing.T) {
				watch := func(vpp *limitVPP, failing int) {
					if found := breach(vpp, change.before, change.after); found != "" {
						t.Errorf("failing write %d: after write %d, %s", failing, vpp.writes, found)
					}
				}
				failEachWrite(t, change, failure, watch, func(_ *backend, vpp *limitVPP, failing int, before map[string]bool, err error) {
					if len(vpp.harm) != 0 {
						t.Errorf("failing write %d: %v", failing, errors.Join(vpp.harm...))
					}
					if errors.Is(err, sdk.ErrRunningConfigLost) {
						return
					}
					for packet, accepted := range verdicts(vpp) {
						if accepted != before[packet] {
							t.Errorf("failing write %d: %s accepted = %v, want %v as before", failing, packet, accepted, before[packet])
						}
					}
				})
			})
		}
	}
}

// VALIDATES: the apply after a failed one gives every packet what the config
// says, and leaves in VPP only what the two applies leave when neither fails.
// PREVENTS: a root, a table or a policer whose create VPP did not answer staying
// in VPP for good, because no later apply finds it.
func TestApplyAfterAFailedOne(t *testing.T) {
	for _, change := range configChanges() {
		fresh := newLimitVPP(map[string]interface_types.InterfaceIndex{"eth0": 5, "eth1": 6})
		steady := newOpsBackend()
		if len(change.before) != 0 {
			mustApplyLimits(t, steady, fresh, change.before...)
		}
		mustApplyLimits(t, steady, fresh, change.after...)
		assertHolds(t, fresh, change.after)
		for _, failure := range writeFailures {
			t.Run(change.name+"/"+failure.name, func(t *testing.T) {
				failEachWrite(t, change, failure, func(*limitVPP, int) {}, func(b *backend, vpp *limitVPP, failing int, _ map[string]bool, _ error) {
					mustApplyLimits(t, b, vpp, change.after...)
					assertHolds(t, vpp, change.after)
					if len(vpp.harm) != 0 {
						t.Errorf("after failing write %d: %v", failing, errors.Join(vpp.harm...))
					}
					for object, counts := range map[string][2]int{
						"classify tables": {len(vpp.tables), len(fresh.tables)},
						"policers":        {len(vpp.policers), len(fresh.policers)},
						"bound slots":     {len(vpp.slots), len(fresh.slots)},
						"ACLs":            {len(vpp.existingACL), len(fresh.existingACL)},
					} {
						if counts[0] != counts[1] {
							t.Errorf("after failing write %d: %d %s, want %d", failing, counts[0], object, counts[1])
						}
					}
				})
			})
		}
	}
}

// VALIDATES: the two known packets that miss their limit pass and are not
// dropped: IPv4 behind an LLC and SNAP header, and a packet that IPsec in policy
// mode took out of an IPv6 packet. The ACL accepts both, and no table hits them.
// PREVENTS: a chain of tables that drops, or gives to another limit, a packet
// that the ACL accepted.
func TestPacketsThatMissTheirLimitPass(t *testing.T) {
	vpp := oneLimitVPP()
	mustApplyLimits(t, newOpsBackend(), vpp, sshTerm(1_000_000))
	ssh := arrival{protocol: ip_types.IP_API_PROTO_TCP, port: 22}
	assertPolicedBy(t, vpp, limitIface, ssh.frame(), sshLimit)

	snap, decrypted := ssh, ssh
	snap.snap, decrypted.decrypted = true, true
	for _, packet := range []arrival{snap, decrypted} {
		if !vpp.takes(limitIface, packet) {
			t.Errorf("%s: the ACL does not accept it", packet)
		}
		if met, limited := vpp.policerFor(limitIface, packet.frame()); met != "" || limited {
			t.Errorf("%s: meets policer %q, want none", packet, met)
		}
	}
}

// VALIDATES: a config that puts NAT in the place of a limit, and whose NAT fails
// with a complete undo, brings the accept of the limited term back with its limit,
// takes its own accept back, and does not report the running config lost (AC-9).
// A limit and NAT in one config are refused before this.
// PREVENTS: a NAT error that leaves the accept of a limited term live without the
// limit, or the accept of the failed config live.
func TestNATFailureLeavesNoAcceptWithoutItsLimit(t *testing.T) {
	vpp := oneLimitVPP()
	b := newOpsBackend()
	mustApplyLimits(t, b, vpp, sshTerm(1_000_000))
	vpp.natStaticFailOn["ze/nat/prerouting/forward-web"] = errScripted
	preTable := inputTable(acceptTerm("web", protocolPort("tcp", 80)...))
	preTable[0].Chains[0].Hook = firewall.HookPrerouting
	preTable[0].Chains[0].Priority = -101
	preTable = append(preTable, natDNATTable()...)

	err := applyWithOpsLocked(b, vpp, preTable)
	if !errors.Is(err, errScripted) {
		t.Fatalf("apply = %v, want the scripted failure", err)
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Errorf("apply = %v, want previous configuration reported active on complete NAT undo", err)
	}
	if vpp.accepts(limitIface, ip_types.IP_API_PROTO_TCP, 80) {
		t.Error("the ACL of the failed apply is still live")
	}
	if !vpp.accepts(limitIface, ip_types.IP_API_PROTO_TCP, 22) {
		t.Error("the ACL of the earlier config is gone")
	}
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
	if len(vpp.harm) != 0 {
		t.Error(errors.Join(vpp.harm...))
	}
}

// VALIDATES: a new Ze whose first apply is refused leaves the limits and the ACLs
// of the one before it.
// PREVENTS: the limits of an earlier Ze removed before the new ones are known to
// fit, while the ACLs that need them stay.
func TestRefusedFirstApplyKeepsTheLimitsOfAnEarlierZe(t *testing.T) {
	vpp := oneLimitVPP()
	mustApplyLimits(t, newOpsBackend(), vpp, sshTerm(1_000_000))
	vpp.ifaces["vxlan1"] = 7

	requireRefusal(t, applyWithOpsLocked(newOpsBackend(), vpp, inputTable(sshTerm(1_000_000), dnsTerm(500_000))),
		"cannot apply limit-rate to interface vxlan1", "fix: ")
	assertPolicedBy(t, vpp, limitIface, frameTo(0, 6, "192.0.2.1", 22), sshLimit)
	if !vpp.accepts(limitIface, ip_types.IP_API_PROTO_TCP, 22) {
		t.Error("the ACL of the earlier Ze is gone")
	}
	if vpp.accepts(limitIface, ip_types.IP_API_PROTO_UDP, 53) {
		t.Error("the refused apply left an accept")
	}
}

// VALIDATES: a limit is placed on the device types whose buffers start with the
// received frame, and on their VLANs that match one id exactly, and on no other.
// PREVENTS: a limit on a VXLAN or GRE interface, where VPP compares the octets of
// the outer packet, and one on a sub-interface whose frames have another number
// of tags than VPP says, so the limit never applies.
func TestIPHeaderOffset(t *testing.T) {
	mac := ethernet_types.MacAddress{2, 0, 0, 0, 0, 1}
	hardware, sub, tunnel := interface_types.IF_API_TYPE_HARDWARE, interface_types.IF_API_TYPE_SUB, interface_types.IF_API_TYPE_P2P
	const exact, byDefault = interface_types.SUB_IF_API_FLAG_EXACT_MATCH, interface_types.SUB_IF_API_FLAG_DEFAULT
	for _, tc := range []struct {
		name   string
		device string
		kind   interface_types.IfType
		tags   uint8
		flags  interface_types.SubIfFlags
		outer  uint16 // The outer VLAN id of a sub-interface.
		mac    ethernet_types.MacAddress
		want   uint8 // Zero for an interface that can have no limit.
	}{
		{name: "dpdk", device: "dpdk", kind: hardware, mac: mac, want: 14},
		{name: "af_packet", device: "af-packet", kind: hardware, mac: mac, want: 14},
		{name: "tap", device: "tap", kind: hardware, mac: mac, want: 14},
		{name: "bond", device: "bond", kind: hardware, mac: mac, want: 14},
		{name: "padded device name", device: "dpdk\x00\x00", kind: hardware, mac: mac, want: 14},
		{name: "vlan on dpdk", device: "dpdk", kind: sub, tags: 1, flags: exact, outer: 100, want: 18},
		{name: "qinq on a bond", device: "bond", kind: sub, tags: 2, flags: exact, outer: 100, want: 22},
		{name: "vlan that also takes more tags", device: "dpdk", kind: sub, tags: 1, outer: 100},
		{name: "default sub-interface", device: "dpdk", kind: sub, tags: 1, flags: exact | byDefault, outer: 100},
		{name: "vlan 0, or any outer vlan", device: "dpdk", kind: sub, tags: 1, flags: exact},
		{name: "sub-interface without a tag", device: "dpdk", kind: sub, flags: exact, outer: 100},
		{name: "vxlan", device: "VXLAN", kind: hardware, mac: mac},
		{name: "vlan on vxlan", device: "VXLAN", kind: sub, tags: 1, flags: exact, outer: 100},
		{name: "gretap", device: "GRE tunnel device", kind: hardware, mac: mac},
		{name: "gre", device: "GRE tunnel device", kind: tunnel},
		{name: "wireguard", device: "Wireguard Tunnel", kind: tunnel},
		{name: "loopback", device: "Loopback", kind: hardware, mac: mac},
		{name: "bridge interface", device: "BVI", kind: hardware, mac: mac},
		{name: "a type Ze does not know", device: "memif", kind: hardware, mac: mac},
		{name: "no Ethernet", device: "tap", kind: hardware},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, known := ipHeaderOffset(&interfaces.SwInterfaceDetails{
				InterfaceDevType: tc.device, Type: tc.kind, L2Address: tc.mac,
				SubNumberOfTags: tc.tags, SubIfFlags: tc.flags, SubOuterVlanID: tc.outer,
			})
			if known != (tc.want != 0) {
				t.Fatalf("known = %v, offset %d, want offset %d", known, got, tc.want)
			}
			if known && got != tc.want {
				t.Errorf("offset = %d, want %d", got, tc.want)
			}
		})
	}
}
