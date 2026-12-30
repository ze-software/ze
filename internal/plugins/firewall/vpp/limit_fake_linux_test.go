// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- a VPP that answers rate limit calls as v26.06 does
// Related: apply_test.go -- fakeOps, the ACL and NAT half this wraps
// Upstream: https://github.com/FDio/vpp/tree/v26.06, src/plugins/policer/policer_op.c,
// src/plugins/policer/xlate.c, src/vnet/classify/vnet_classify.c and
// src/vnet/classify/policer_classify.c.

//go:build linux

package firewallvpp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/acl_types"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/binapi/policer_types"
	"go.fd.io/govpp/core"
)

var errScripted = errors.New("scripted VPP failure")

// The methods below let the recording fake stand in for a VPP that holds no
// limit yet. limitVPP is the one that keeps state.

func (f *fakeOps) ipOffsets() (map[interface_types.InterfaceIndex]uint8, error) {
	offsets := make(map[interface_types.InterfaceIndex]uint8, len(f.ifaces))
	for _, index := range f.ifaces {
		offsets[index] = ethernetHeaderOctets
	}
	return offsets, nil
}

func (f *fakeOps) natInterfaces() (map[interface_types.InterfaceIndex]bool, error) {
	return map[interface_types.InterfaceIndex]bool{}, nil
}

func (f *fakeOps) switchedInterfaces() (map[interface_types.InterfaceIndex]bool, error) {
	return map[interface_types.InterfaceIndex]bool{}, nil
}

func (f *fakeOps) dumpPolicers() ([]string, error) { return nil, nil }

func (f *fakeOps) policerAt(uint32) (policer.PolicerAddDel, bool, error) {
	return policer.PolicerAddDel{}, false, nil
}

func (f *fakeOps) policerCreate(want *policer.PolicerAddDel) (uint32, error) {
	f.calls = append(f.calls, "policerAddDel:"+want.Name)
	f.nextIdx++
	return f.nextIdx, nil
}

func (f *fakeOps) policerUpdate(uint32, *policer.PolicerAddDel) error { return nil }

func (f *fakeOps) policerDel(uint32) error { return nil }

func (f *fakeOps) policerDeleteByName(string) error { return nil }

func (f *fakeOps) heldLimits() ([]heldLimitTable, error) { return nil, nil }

func (f *fakeOps) classifySetNext(table, next uint32) error {
	f.calls = append(f.calls, fmt.Sprintf("classifyNext:table=%d:next=%d", table, next))
	return nil
}

func (f *fakeOps) classifyAddTable(mask []byte, next uint32) (uint32, error) {
	f.calls = append(f.calls, fmt.Sprintf("classifyTable:next=%d:maskLen=%d", next, len(mask)))
	f.nextIdx++
	return f.nextIdx, nil
}

func (f *fakeOps) classifyDelTable(uint32) error { return nil }

func (f *fakeOps) classifyAddSession(table uint32, _ []byte, policerIndex uint32) error {
	f.calls = append(f.calls, fmt.Sprintf("classifySession:table=%d:policer=%d", table, policerIndex))
	return nil
}

func (f *fakeOps) policerClassifyBind(swIfIndex interface_types.InterfaceIndex, table uint32) (bool, error) {
	f.calls = append(f.calls, fmt.Sprintf("policerClassify:%d:table=%d", swIfIndex, table))
	return true, nil
}

func (f *fakeOps) policerClassifyUnbind(interface_types.InterfaceIndex, uint32) (bool, error) {
	return true, nil
}

type fakeSession struct {
	match   []byte
	policer uint32
	tag     uint32
}

type fakeTable struct {
	mask     []byte
	next     uint32
	sessions []fakeSession
}

func (t *fakeTable) limitPolicers() []uint32 {
	var policers []uint32
	for _, session := range t.sessions {
		if session.tag == limitSessionTag {
			policers = append(policers, session.policer)
		}
	}
	return policers
}

// limitVPP keeps the policers, the classify tables and the policer-classify
// slots of one VPP process, and refuses what VPP refuses: a duplicate policer
// name, a one-rate policer with an excess rate or burst, and the delete of a
// table that is not bound where the caller says. It also refuses the calls VPP
// accepts and that break its dataplane: deleting a table that is bound or that
// another table goes on to, and deleting a policer that a session still names.
type limitVPP struct {
	*fakeOps
	offsets  map[interface_types.InterfaceIndex]uint8
	policers map[uint32]policer.PolicerAddDel
	tables   map[uint32]*fakeTable
	slots    map[interface_types.InterfaceIndex]uint32

	// disabled holds the indexes of deleted interfaces. Their slot still names a
	// table, and polices nothing until it is set again.
	disabled map[interface_types.InterfaceIndex]bool

	// translated holds the interfaces with NAT44, and switched those in a bridge
	// domain or a cross-connect.
	translated, switched map[interface_types.InterfaceIndex]bool

	created, updated int

	// writes counts the calls that change VPP. Call number failWrite is refused
	// and changes nothing. Call number loseReply takes effect, and its answer
	// never arrives.
	writes, failWrite, loseReply int

	// goesSilent makes VPP answer nothing and change nothing after call number
	// loseReply, until silent is cleared.
	goesSilent, silent bool

	// harm holds the calls that VPP accepts and that break its dataplane. They are
	// refused here, and an undo can hide a refusal behind the first error.
	harm []error

	// watch runs after each call that changed VPP.
	watch func()
}

func newLimitVPP(ifaces map[string]interface_types.InterfaceIndex) *limitVPP {
	offsets := make(map[interface_types.InterfaceIndex]uint8, len(ifaces))
	for _, index := range ifaces {
		offsets[index] = ethernetHeaderOctets
	}
	return &limitVPP{
		fakeOps:  newFakeOps(ifaces),
		offsets:  offsets,
		policers: make(map[uint32]policer.PolicerAddDel),
		tables:   make(map[uint32]*fakeTable),
		slots:    make(map[interface_types.InterfaceIndex]uint32),
		disabled: make(map[interface_types.InterfaceIndex]bool),
	}
}

func (v *limitVPP) harmful(format string, args ...any) error {
	err := fmt.Errorf(format, args...)
	v.harm = append(v.harm, err)
	return err
}

// write runs one call that changes VPP.
func (v *limitVPP) write(change func() error) error {
	if v.silent {
		return core.ErrReplyTimeout
	}
	v.writes++
	if v.writes == v.failWrite {
		return errScripted
	}
	if err := change(); err != nil {
		return err
	}
	if v.watch != nil {
		v.watch()
	}
	if v.writes == v.loseReply {
		v.silent = v.goesSilent
		return core.ErrReplyTimeout
	}
	return nil
}

func (v *limitVPP) aclAddReplace(req *acl.ACLAddReplace) (index uint32, err error) {
	err = v.write(func() error {
		index, err = v.fakeOps.aclAddReplace(req)
		return err
	})
	return index, err
}

func (v *limitVPP) aclDel(index uint32) error {
	return v.write(func() error { return v.fakeOps.aclDel(index) })
}

func (v *limitVPP) aclInterfaceSetACLList(swIfIndex interface_types.InterfaceIndex, nInput uint8, acls []uint32) error {
	return v.write(func() error { return v.fakeOps.aclInterfaceSetACLList(swIfIndex, nInput, acls) })
}

// deleteInterface is VPP deleting an interface: its ACLs come off, the policer
// feature goes, and the slot keeps its table.
func (v *limitVPP) deleteInterface(name string) {
	index := v.ifaces[name]
	delete(v.ifaces, name)
	delete(v.ifaceLists, index)
	v.disabled[index] = true
}

// arrival is one IPv4 packet that VPP hands to a main interface.
type arrival struct {
	protocol ip_types.IPProto
	port     uint16 // The destination port, or the ICMP type.
	source   string // Empty for 192.0.2.1.

	// later is a fragment that is not the first: it holds no port.
	later bool
	// tag is the type of a VLAN tag of id 0. VPP gives such a frame to the main
	// interface and leaves the tag in the buffer (eth_input_tag_lookup, and
	// eth_identify_subint for the types of the slow path).
	tag uint16
	// snap is IPv4 behind an LLC and SNAP header, which llc-input and snap-input
	// hand back to ethernet-input.
	snap bool
	// decrypted is a packet that IPsec in policy mode took out of an IPv6 packet.
	// It arrives a second time, and the buffer still starts with the outer frame.
	decrypted bool
}

func (a arrival) String() string {
	return fmt.Sprintf("%s port %d later=%v tag=%#x snap=%v decrypted=%v",
		a.protocol, a.port, a.later, a.tag, a.snap, a.decrypted)
}

func (a arrival) address() netip.Addr {
	if a.source == "" {
		return netip.MustParseAddr("192.0.2.1")
	}
	return netip.MustParseAddr(a.source)
}

// frame answers the octets of the packet as the policer-classify node reads them.
func (a arrival) frame() []byte {
	const sourcePort = 40000
	frame := make([]byte, 14+48)
	if a.decrypted {
		binary.BigEndian.PutUint16(frame[12:], 0x86dd)
		frame[14] = 0x60
		frame[14+6] = 50 // ESP
		return frame
	}
	binary.BigEndian.PutUint16(frame[12:], 0x0800)
	ip := frame[14:]
	ip[0] = 0x45
	ip[9] = byte(a.protocol)
	address := a.address().As4()
	copy(ip[12:], address[:])
	switch {
	case a.later:
		binary.BigEndian.PutUint16(ip[6:], 185) // In units of 8 octets.
		copy(ip[20:], bytes.Repeat([]byte{0xa5}, 28))
	case a.protocol == ip_types.IP_API_PROTO_ICMP:
		ip[20] = byte(a.port)
	default:
		binary.BigEndian.PutUint16(ip[20:], sourcePort)
		binary.BigEndian.PutUint16(ip[22:], a.port)
	}
	if a.snap {
		frame = slices.Insert(frame, 12, 0, 56, 0xaa, 0xaa, 3, 0, 0, 0)
	}
	if a.tag != 0 {
		// Priority 7, so a mask that forgets those bits is found.
		frame = slices.Insert(frame, 12, byte(a.tag>>8), byte(a.tag), 0xe0, 0)
	}
	return frame
}

// matches is single_acl_match_5tuple: the addresses, then the protocol, then the
// ports. A rule with no protocol compares no port, and with
// l4_match_nonfirst_fragment, which acl_init sets, a later fragment matches
// before any port is read. The type of an ICMP packet stands for its source port.
func (a arrival) matches(rule *acl_types.ACLRule) bool {
	if rule.SrcPrefix.Address.Af != ip_types.ADDRESS_IP4 {
		return false
	}
	from := netip.PrefixFrom(netip.AddrFrom4(rule.SrcPrefix.Address.Un.GetIP4()), int(rule.SrcPrefix.Len))
	if !from.Contains(a.address()) {
		return false
	}
	if rule.Proto == 0 {
		return true
	}
	if rule.Proto != a.protocol {
		return false
	}
	if a.later {
		return true
	}
	source, destination := uint16(40000), a.port
	if a.protocol == ip_types.IP_API_PROTO_ICMP {
		source, destination = a.port, 0
	}
	if source < rule.SrcportOrIcmptypeFirst || source > rule.SrcportOrIcmptypeLast {
		return false
	}
	return destination >= rule.DstportOrIcmpcodeFirst && destination <= rule.DstportOrIcmpcodeLast
}

// takes reports whether the input ACLs of the interface accept a packet. The
// first rule that matches decides, and VPP drops what no rule matches.
func (v *limitVPP) takes(swIfIndex interface_types.InterfaceIndex, packet arrival) bool {
	list := v.ifaceLists[swIfIndex]
	for _, index := range list.acls[:list.nInput] {
		for i := range v.existingACL {
			if v.existingACL[i].Index != index {
				continue
			}
			for j := range v.existingACL[i].Rules {
				rule := &v.existingACL[i].Rules[j]
				if packet.matches(rule) {
					return rule.IsPermit == acl_types.ACL_ACTION_API_PERMIT
				}
			}
		}
	}
	return false
}

func (v *limitVPP) accepts(swIfIndex interface_types.InterfaceIndex, protocol ip_types.IPProto, port uint16) bool {
	return v.takes(swIfIndex, arrival{protocol: protocol, port: port})
}

func (v *limitVPP) ipOffsets() (map[interface_types.InterfaceIndex]uint8, error) {
	return maps.Clone(v.offsets), nil
}

func (v *limitVPP) natInterfaces() (map[interface_types.InterfaceIndex]bool, error) {
	return maps.Clone(v.translated), nil
}

func (v *limitVPP) switchedInterfaces() (map[interface_types.InterfaceIndex]bool, error) {
	return maps.Clone(v.switched), nil
}

func (v *limitVPP) dumpPolicers() ([]string, error) {
	names := make([]string, 0, len(v.policers))
	for _, held := range v.policers {
		names = append(names, held.Name)
	}
	slices.Sort(names)
	return names, nil
}

func (v *limitVPP) policerAt(index uint32) (policer.PolicerAddDel, bool, error) {
	held, found := v.policers[index]
	return held, found, nil
}

func (v *limitVPP) checkPolicer(want *policer.PolicerAddDel) error {
	if want.Type != policer_types.SSE2_QOS_POLICER_TYPE_API_1R2C {
		return fmt.Errorf("the test expects a one-rate policer, got %v", want.Type)
	}
	if want.Eir != 0 {
		return api.INVALID_VALUE
	}
	if want.Eb != 0 {
		return api.INVALID_VALUE
	}
	if want.Cir == 0 {
		return api.INVALID_VALUE
	}
	return nil
}

// freeIndex answers the lowest index not in use, as a VPP pool does.
func freeIndex[V any](pool map[uint32]V) uint32 {
	for index := uint32(0); ; index++ {
		if _, used := pool[index]; !used {
			return index
		}
	}
}

func (v *limitVPP) policerCreate(want *policer.PolicerAddDel) (index uint32, err error) {
	err = v.write(func() error {
		for _, held := range v.policers {
			if held.Name == want.Name {
				return api.VALUE_EXIST
			}
		}
		if err := v.checkPolicer(want); err != nil {
			return err
		}
		index = freeIndex(v.policers)
		v.policers[index] = *want
		v.created++
		return nil
	})
	return index, err
}

func (v *limitVPP) policerUpdate(index uint32, want *policer.PolicerAddDel) error {
	return v.write(func() error {
		if _, found := v.policers[index]; !found {
			return api.NO_SUCH_ENTRY
		}
		if err := v.checkPolicer(want); err != nil {
			return err
		}
		v.policers[index] = *want
		v.updated++
		return nil
	})
}

func (v *limitVPP) policerDel(index uint32) error {
	return v.write(func() error {
		if _, found := v.policers[index]; !found {
			return api.NO_SUCH_ENTRY
		}
		for number, table := range v.tables {
			for _, session := range table.sessions {
				if session.policer == index {
					return v.harmful("policer %d deleted while a session of table %d names it", index, number)
				}
			}
		}
		delete(v.policers, index)
		return nil
	})
}

func (v *limitVPP) policerDeleteByName(name string) error {
	for index, held := range v.policers {
		if held.Name == name {
			return v.policerDel(index)
		}
	}
	return api.NO_SUCH_ENTRY
}

// heldLimits hands every table to the code that recognizes Ze's own, as the
// dump of a real VPP does.
func (v *limitVPP) heldLimits() ([]heldLimitTable, error) {
	if v.silent {
		return nil, core.ErrReplyTimeout
	}
	var tables []classifyTable
	for _, number := range slices.Sorted(maps.Keys(v.tables)) {
		table := v.tables[number]
		tables = append(tables, classifyTable{
			index: number, next: table.next, mask: table.mask,
			sessions: len(table.sessions), policers: table.limitPolicers(),
		})
	}
	return recognizeLimitTables(tables), nil
}

// classifySetNext is the update half of vnet_classify_add_del_table.
func (v *limitVPP) classifySetNext(index, next uint32) error {
	return v.write(func() error {
		table, found := v.tables[index]
		if !found {
			return api.INVALID_VALUE
		}
		if next != noTable && v.tables[next] == nil {
			return fmt.Errorf("table %d chained to absent table %d", index, next)
		}
		table.next = next
		return nil
	})
}

func (v *limitVPP) classifyAddTable(mask []byte, next uint32) (index uint32, err error) {
	err = v.write(func() error {
		vectors := len(mask) / classifyVectorOctets
		if len(mask)%classifyVectorOctets != 0 {
			return api.INVALID_VALUE
		}
		if vectors < 1 {
			return api.INVALID_VALUE
		}
		if vectors > 5 {
			return api.INVALID_VALUE
		}
		if next != noTable && v.tables[next] == nil {
			return fmt.Errorf("table chained to absent table %d", next)
		}
		index = freeIndex(v.tables)
		v.tables[index] = &fakeTable{mask: slices.Clone(mask), next: next}
		return nil
	})
	if err != nil {
		return 0, err // A lost answer holds no index.
	}
	return index, nil
}

func (v *limitVPP) classifyDelTable(index uint32) error {
	return v.write(func() error {
		if _, found := v.tables[index]; !found {
			return api.NO_SUCH_TABLE
		}
		for number, table := range v.tables {
			if number != index && table.next == index {
				return v.harmful("table %d deleted while table %d goes on to it", index, number)
			}
		}
		for swIfIndex, bound := range v.slots {
			if bound == index {
				return v.harmful("table %d deleted while interface %d uses it", index, swIfIndex)
			}
		}
		delete(v.tables, index)
		return nil
	})
}

func (v *limitVPP) classifyAddSession(index uint32, match []byte, policerIndex uint32) error {
	return v.write(func() error {
		table, found := v.tables[index]
		if !found {
			return api.NO_SUCH_TABLE
		}
		if len(match) != len(table.mask) {
			return api.INVALID_VALUE
		}
		table.sessions = append(table.sessions, fakeSession{
			match: slices.Clone(match), policer: policerIndex, tag: limitSessionTag,
		})
		return nil
	})
}

// setSlot is vnet_set_policer_classify_intfc for the IPv4 family.
func (v *limitVPP) setSlot(swIfIndex interface_types.InterfaceIndex, table uint32, isAdd bool) error {
	return v.write(func() error {
		if _, found := v.tables[table]; !found {
			return api.NO_SUCH_TABLE
		}
		bound, used := v.slots[swIfIndex]
		if isAdd {
			if !used {
				v.slots[swIfIndex] = table
				delete(v.disabled, swIfIndex)
			}
			return nil
		}
		if !used {
			return api.NO_SUCH_TABLE
		}
		if bound != table {
			return api.NO_SUCH_TABLE
		}
		delete(v.slots, swIfIndex)
		return nil
	})
}

func (v *limitVPP) policerClassifyBind(swIfIndex interface_types.InterfaceIndex, table uint32) (bool, error) {
	return claimPolicerSlot(func(isAdd bool) error { return v.setSlot(swIfIndex, table, isAdd) })
}

func (v *limitVPP) policerClassifyUnbind(swIfIndex interface_types.InterfaceIndex, table uint32) (bool, error) {
	return releasePolicerSlot(func(isAdd bool) error { return v.setSlot(swIfIndex, table, isAdd) })
}

// polices reports whether a policer can drop a packet. The one whose three actions
// transmit stands for "no limit".
func polices(held *policer.PolicerAddDel) bool {
	for _, action := range []policer_types.Sse2QosAction{held.ConformAction, held.ExceedAction, held.ViolateAction} {
		if action.Type != policer_types.SSE2_QOS_ACTION_API_TRANSMIT {
			return true
		}
	}
	return false
}

// policerFor walks the tables as the policer-classify node does and answers the
// policer a frame meets. false is a frame no limit applies to: it hit nothing, or
// a policer that lets every packet through.
func (v *limitVPP) policerFor(swIfIndex interface_types.InterfaceIndex, frame []byte) (string, bool) {
	index, bound := v.slots[swIfIndex]
	if !bound {
		return "", false
	}
	if v.disabled[swIfIndex] {
		return "", false
	}
	for index != noTable {
		table, found := v.tables[index]
		if !found {
			return "a deleted table", true
		}
		window := make([]byte, len(table.mask))
		copy(window, frame)
		for i := range window {
			window[i] &= table.mask[i]
		}
		for _, session := range table.sessions {
			if bytes.Equal(window, session.match) {
				held := v.policers[session.policer]
				return held.Name, polices(&held)
			}
		}
		index = table.next
	}
	return "", false
}
