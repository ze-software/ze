// Design: docs/functional-tests.md -- VPP stub IPsec state: SAs, SPDs, entries and bindings.
// Related: vppstub_protocols.go -- dispatches these mutations, and holds their state.
// Related: vppstub_ipsec_pppoe_vrrp.go -- dispatches the dumps.
// Related: vppstub_traffic_nat.go -- holds the features that say whether VPP judges packets.

package vppstub

import (
	"cmp"
	"fmt"
	"io"
	"slices"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
)

// The refusals and answers below are those that the Facts of
// docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md record for VPP v26.06. Three answers
// are not in those Facts: -6 for an entry or a binding that names an unknown SPD, -6 for
// the delete of an entry that is not there, and 0 for the unbind of an interface that
// exists and has no SPD.

// vppStubIPsecSA is one SA. references counts its creator and each PROTECT entry that
// names it, and VPP frees the SA, and its number, with the last one.
type vppStubIPsecSA struct {
	entry      ipsec_types.IpsecSadEntryV3
	references int
}

// vppStubIPsecSPD is one SPD. place is its index in the pool of VPP, which
// ipsec_spd_interface_dump answers where a reader expects the number of the SPD.
type vppStubIPsecSPD struct {
	place   uint32
	entries []vppStubIPsecSPDEntry
}

// vppStubIPsecSPDEntry is one entry of an SPD. sa is the SA that a PROTECT entry holds,
// and nil for the other actions.
type vppStubIPsecSPDEntry struct {
	content ipsec_types.IpsecSpdEntryV2
	sa      *vppStubIPsecSA
}

func (table *vppStubProtocolTable) ipsecSADAddDel(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request ipsec.IpsecSadEntryAddDelV3
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short ipsec_sad_entry_add_del_v3 body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := ipsec.IpsecSadEntryAddDelV3Reply{}

	table.mu.Lock()
	if table.sadEntries == nil {
		table.sadEntries = make(map[uint32]*vppStubIPsecSA)
	}
	held := table.sadEntries[request.Entry.SadID]
	switch {
	case !request.IsAdd && held == nil:
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	case !request.IsAdd:
		// VPP does not check whose reference goes, so a second delete takes the one of
		// an entry that still uses the SA.
		table.releaseIPsecSALocked(held)
	case held != nil:
		reply.Retval = int32(api.ENTRY_ALREADY_EXISTS)
	case len(table.sadEntries) >= vppStubProtocolsMax:
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	default:
		sa := &vppStubIPsecSA{entry: request.Entry, references: 1}
		sa.entry.CryptoKey.Data = slices.Clone(request.Entry.CryptoKey.Data)
		sa.entry.IntegrityKey.Data = slices.Clone(request.Entry.IntegrityKey.Data)
		table.sadEntries[request.Entry.SadID] = sa
		reply.StatIndex = request.Entry.SadID
	}
	table.mu.Unlock()

	// Omit IPsec crypto and integrity key material from stub logs.
	fields := map[string]any{
		vppStubFieldIsAdd:   request.IsAdd,
		"sad_id":            request.Entry.SadID,
		"spi":               request.Entry.Spi,
		"has_crypto_key":    request.Entry.CryptoKey.Length > 0,
		"has_integrity_key": request.Entry.IntegrityKey.Length > 0,
		vppStubFieldRetval:  reply.Retval,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, 0, err
}

// releaseIPsecSALocked drops one reference to sa, and frees its number with the last one.
// An entry can release an SA that is gone already, because a second delete took its
// reference. That leaves a new SA of the same number alone. Caller MUST hold table.mu.
func (table *vppStubProtocolTable) releaseIPsecSALocked(sa *vppStubIPsecSA) {
	sa.references--
	if sa.references > 0 {
		return
	}
	if table.sadEntries[sa.entry.SadID] == sa {
		delete(table.sadEntries, sa.entry.SadID)
	}
}

func (table *vppStubProtocolTable) ipsecSPDAddDel(
	body []byte,
	traffic *vppStubTrafficTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request ipsec.IpsecSpdAddDel
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short ipsec_spd_add_del body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := ipsec.IpsecSpdAddDelReply{}

	table.mu.Lock()
	if table.spds == nil {
		table.spds = make(map[uint32]*vppStubIPsecSPD)
	}
	held := table.spds[request.SpdID]
	switch {
	case !request.IsAdd && held == nil:
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	case !request.IsAdd:
		// VPP takes the SPD off each interface first. It drops the entries without
		// releasing their SAs, which therefore stay.
		for swIfIndex, spdID := range table.spdIfaces {
			if spdID == request.SpdID {
				delete(table.spdIfaces, swIfIndex)
				traffic.setIPsecFeatures(swIfIndex, false)
			}
		}
		delete(table.spds, request.SpdID)
	case held != nil:
		reply.Retval = int32(api.ENTRY_ALREADY_EXISTS)
	case len(table.spds) >= vppStubProtocolsMax:
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	default:
		table.spds[request.SpdID] = &vppStubIPsecSPD{place: table.freeSPDPlaceLocked()}
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{
		vppStubFieldIsAdd:  request.IsAdd,
		vppStubFieldSpdID:  request.SpdID,
		vppStubFieldRetval: reply.Retval,
	}, encoded, 0, err
}

// freeSPDPlaceLocked returns the lowest place that no SPD has. Caller MUST hold table.mu.
func (table *vppStubProtocolTable) freeSPDPlaceLocked() uint32 {
	taken := make(map[uint32]bool, len(table.spds))
	for _, spd := range table.spds {
		taken[spd.place] = true
	}
	var place uint32
	for taken[place] {
		place++
	}
	return place
}

func (table *vppStubProtocolTable) ipsecSPDEntryAddDel(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request ipsec.IpsecSpdEntryAddDelV2
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short ipsec_spd_entry_add_del_v2 body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := ipsec.IpsecSpdEntryAddDelV2Reply{}

	table.mu.Lock()
	spd := table.spds[request.Entry.SpdID]
	switch {
	case spd == nil:
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	case request.IsAdd:
		reply.Retval = table.addSPDEntryLocked(spd, &request.Entry)
	default:
		reply.Retval = table.deleteSPDEntryLocked(spd, &request.Entry)
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{
		vppStubFieldIsAdd:  request.IsAdd,
		vppStubFieldSpdID:  request.Entry.SpdID,
		"sa_id":            request.Entry.SaID,
		vppStubFieldRetval: reply.Retval,
	}, encoded, 0, err
}

// addSPDEntryLocked adds entry to spd and returns the retval of VPP. An entry that is
// there already goes in once more. Caller MUST hold table.mu.
func (table *vppStubProtocolTable) addSPDEntryLocked(spd *vppStubIPsecSPD, entry *ipsec_types.IpsecSpdEntryV2) int32 {
	if len(spd.entries) >= vppStubProtocolsMax {
		return int32(api.LIMIT_EXCEEDED)
	}
	if entry.Policy == ipsec_types.IPSEC_API_SPD_ACTION_RESOLVE {
		return int32(api.UNIMPLEMENTED)
	}
	added := vppStubIPsecSPDEntry{content: *entry}
	if entry.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		added.sa = table.sadEntries[entry.SaID]
		if added.sa == nil {
			return int32(api.SYSCALL_ERROR_1)
		}
		added.sa.references++
	}
	spd.entries = append(spd.entries, added)
	return 0
}

// deleteSPDEntryLocked removes one entry whose whole content is that of entry, and returns
// the retval of VPP. Caller MUST hold table.mu.
func (table *vppStubProtocolTable) deleteSPDEntryLocked(spd *vppStubIPsecSPD, entry *ipsec_types.IpsecSpdEntryV2) int32 {
	at := -1
	for i := range spd.entries {
		if spd.entries[i].content == *entry {
			at = i
			break
		}
	}
	if at < 0 {
		return int32(api.NO_SUCH_ENTRY)
	}
	if sa := spd.entries[at].sa; sa != nil {
		table.releaseIPsecSALocked(sa)
	}
	spd.entries = slices.Delete(spd.entries, at, at+1)
	return 0
}

func (table *vppStubProtocolTable) ipsecInterfaceAddDelSPD(
	body []byte,
	ifaces *vppStubInterfaceTable,
	traffic *vppStubTrafficTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request ipsec.IpsecInterfaceAddDelSpd
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short ipsec_interface_add_del_spd body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := ipsec.IpsecInterfaceAddDelSpdReply{}
	exists := ifaces.exists(request.SwIfIndex)

	table.mu.Lock()
	if table.spdIfaces == nil {
		table.spdIfaces = make(map[interface_types.InterfaceIndex]uint32)
	}
	_, bound := table.spdIfaces[request.SwIfIndex]
	switch {
	case !exists:
		reply.Retval = int32(api.INVALID_SW_IF_INDEX)
	case !request.IsAdd:
		if bound {
			delete(table.spdIfaces, request.SwIfIndex)
			traffic.setIPsecFeatures(request.SwIfIndex, false)
		}
	case table.spds[request.SpdID] == nil:
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	case bound:
		// One SPD for each interface: VPP refuses the same one too.
		reply.Retval = int32(api.SYSCALL_ERROR_2)
	case len(table.spdIfaces) >= vppStubProtocolsMax:
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	default:
		table.spdIfaces[request.SwIfIndex] = request.SpdID
		traffic.setIPsecFeatures(request.SwIfIndex, true)
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{
		vppStubFieldIsAdd:     request.IsAdd,
		vppStubFieldSwIfIndex: request.SwIfIndex,
		vppStubFieldSpdID:     request.SpdID,
		vppStubFieldRetval:    reply.Retval,
	}, encoded, 0, err
}

func (state *vppStubState) serveIPsecSPDInterfaceDump(writer io.Writer, name string, contextID uint32, body []byte) error {
	var request ipsec.IpsecSpdInterfaceDump
	if len(body) < request.Size() {
		return fmt.Errorf("short ipsec_spd_interface_dump body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return err
	}
	state.protocols.mu.Lock()
	var rows []ipsec.IpsecSpdInterfaceDetails
	for swIfIndex, spdID := range state.protocols.spdIfaces {
		place := state.protocols.spds[spdID].place // The delete of an SPD takes its bindings too.
		if request.SpdIndexValid != 0 && request.SpdIndex != place {
			continue
		}
		rows = append(rows, ipsec.IpsecSpdInterfaceDetails{SpdIndex: place, SwIfIndex: swIfIndex})
	}
	state.protocols.mu.Unlock()
	slices.SortFunc(rows, func(a, b ipsec.IpsecSpdInterfaceDetails) int { return cmp.Compare(a.SwIfIndex, b.SwIfIndex) })
	if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
		return err
	}
	for i := range rows {
		if err := state.writeDumpReply(writer, "ipsec_spd_interface_details", contextID, &rows[i]); err != nil {
			return err
		}
	}
	return nil
}

// vppStubEntryAsDumped returns entry in the form of ipsec_spd_details, which carries no
// address family: VPP answers "IPv4" for an IPv6 address whose first 12 octets are zero.
// Ze puts the family back (vppRestoreSPDFamily in internal/component/ike/dataplane).
func vppStubEntryAsDumped(entry *ipsec_types.IpsecSpdEntryV2) ipsec_types.IpsecSpdEntry {
	dumped := ipsec_types.IpsecSpdEntry(*entry)
	dumped.LocalAddressStart = vppStubAddressAsDumped(entry.LocalAddressStart)
	dumped.LocalAddressStop = vppStubAddressAsDumped(entry.LocalAddressStop)
	dumped.RemoteAddressStart = vppStubAddressAsDumped(entry.RemoteAddressStart)
	dumped.RemoteAddressStop = vppStubAddressAsDumped(entry.RemoteAddressStop)
	return dumped
}

func vppStubAddressAsDumped(addr ip_types.Address) ip_types.Address {
	if addr.Af != ip_types.ADDRESS_IP6 {
		return addr
	}
	v6 := addr.Un.GetIP6()
	if [12]byte(v6[:12]) != [12]byte{} {
		return addr
	}
	return ip_types.Address{Af: ip_types.ADDRESS_IP4, Un: ip_types.AddressUnionIP4(ip_types.IP4Address(v6[12:]))}
}
