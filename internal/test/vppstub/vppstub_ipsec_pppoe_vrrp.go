// Design: docs/functional-tests.md -- VPP stub PPPoE and VRRP state, and the IPsec dumps.
// Related: vppstub_ipsec.go -- the IPsec state and its mutations.
// Related: vppstub_protocols.go -- dispatches shared protocol mutations and dumps.
// Related: vppstub_interfaces.go -- registers synthetic PPPoE sw_if_index entries.
// Upstream: https://github.com/FDio/vpp/blob/v26.06/src/vnet/ipsec/ipsec.api,
// src/plugins/pppoe/pppoe.api, and src/plugins/vrrp/vrrp.api.

package vppstub

import (
	"fmt"
	"io"
	"net"
	"slices"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
	"go.fd.io/govpp/binapi/vrrp"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/pppoe"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func (table *vppStubProtocolTable) pppoeAddDelSession(
	body []byte,
	ifaces *vppStubInterfaceTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request pppoe.PppoeAddDelSession
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short pppoe_add_del_session body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := pppoe.PppoeAddDelSessionReply{SwIfIndex: ^interface_types.InterfaceIndex(0)}
	var deleted interface_types.InterfaceIndex

	if !request.IsAdd {
		table.mu.Lock()
		var target interface_types.InterfaceIndex
		var found bool
		for idx, sess := range table.pppoeSess {
			if sess.SessionID == request.SessionID && sess.ClientMac == request.ClientMac {
				target = idx
				found = true
				break
			}
		}
		if found {
			delete(table.pppoeSess, target)
			deleted = target
			reply.SwIfIndex = target
		} else {
			reply.Retval = int32(api.NO_SUCH_ENTRY)
		}
		table.mu.Unlock()
		if found {
			ifaces.unregisterSynthetic(target)
		}
		encoded, err := reply.Marshal(nil)
		return map[string]any{vppStubFieldIsAdd: false, vppStubFieldSessionID: request.SessionID, vppStubFieldSwIfIndex: reply.SwIfIndex}, encoded, deleted, err
	}

	table.mu.Lock()
	if len(table.pppoeSess) >= vppStubProtocolsMax {
		table.mu.Unlock()
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		encoded, err := reply.Marshal(nil)
		return map[string]any{vppStubFieldIsAdd: true, vppStubFieldSessionID: request.SessionID, vppStubFieldSwIfIndex: reply.SwIfIndex}, encoded, 0, err
	}
	table.mu.Unlock()

	var tb textbuf.Buffer
	ifName := tb.Str("pppoe_session").Uint(uint64(request.SessionID)).String()
	swIdx, ok := ifaces.registerSynthetic(ifName, "pppoe")
	if !ok {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		encoded, err := reply.Marshal(nil)
		return map[string]any{vppStubFieldIsAdd: true, vppStubFieldSessionID: request.SessionID, vppStubFieldSwIfIndex: reply.SwIfIndex}, encoded, 0, err
	}

	table.mu.Lock()
	if table.pppoeSess == nil {
		table.pppoeSess = make(map[interface_types.InterfaceIndex]pppoe.PppoeSessionDetails)
	}
	table.pppoeSess[swIdx] = pppoe.PppoeSessionDetails{
		SwIfIndex:  swIdx,
		SessionID:  request.SessionID,
		ClientIP:   request.ClientIP,
		DecapVrfID: request.DecapVrfID,
		ClientMac:  request.ClientMac,
	}
	table.mu.Unlock()

	reply.SwIfIndex = swIdx
	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldIsAdd: true, vppStubFieldSessionID: request.SessionID, vppStubFieldSwIfIndex: swIdx}, encoded, 0, err
}

func (table *vppStubProtocolTable) pppoeAddDelCP(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request pppoe.PppoeAddDelCp
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short pppoe_add_del_cp body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := pppoe.PppoeAddDelCpReply{}

	table.mu.Lock()
	if table.pppoeCP == nil {
		table.pppoeCP = make(map[interface_types.InterfaceIndex]interface_types.InterfaceIndex)
	}
	if request.IsAdd == 0 {
		delete(table.pppoeCP, request.DpSwIfIndex)
	} else if _, exists := table.pppoeCP[request.DpSwIfIndex]; !exists && len(table.pppoeCP) >= vppStubProtocolsMax {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	} else {
		table.pppoeCP[request.DpSwIfIndex] = request.CpSwIfIndex
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldIsAdd: request.IsAdd != 0, "dp_sw_if_index": request.DpSwIfIndex, "cp_sw_if_index": request.CpSwIfIndex}, encoded, 0, err
}

func (table *vppStubProtocolTable) vrrpVRAddDel(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	if len(body) < vppStubVRRPAddDelHeader {
		return nil, nil, 0, fmt.Errorf("short vrrp_vr_add_del body: %d", len(body))
	}
	nAddrs := int(body[13])
	if len(body)-vppStubVRRPAddDelHeader < nAddrs*vppStubVRRPAddrWireSize {
		return nil, nil, 0, fmt.Errorf("short vrrp_vr_add_del addrs: need %d bytes, have %d", nAddrs*vppStubVRRPAddrWireSize, len(body)-vppStubVRRPAddDelHeader)
	}
	var request vrrp.VrrpVrAddDel
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	var isIPv6 uint8
	if request.Flags&vrrp.VRRP_API_VR_IPV6 != 0 {
		isIPv6 = 1
	}
	key := vppStubVRRPKey{swIfIndex: request.SwIfIndex, vrID: request.VrID, isIPv6: isIPv6}
	reply := vrrp.VrrpVrAddDelReply{}

	table.mu.Lock()
	if table.vrrps == nil {
		table.vrrps = make(map[vppStubVRRPKey]vrrp.VrrpVrDetails)
	}
	if request.IsAdd == 0 {
		if _, exists := table.vrrps[key]; exists {
			delete(table.vrrps, key)
			delete(table.vrrpTracked, key)
		} else {
			reply.Retval = int32(api.NO_SUCH_ENTRY)
		}
	} else if _, exists := table.vrrps[key]; !exists && len(table.vrrps) >= vppStubProtocolsMax {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	} else {
		table.vrrps[key] = vrrp.VrrpVrDetails{
			Config: vrrp.VrrpVrConf{
				SwIfIndex: request.SwIfIndex,
				VrID:      request.VrID,
				Priority:  request.Priority,
				Interval:  request.Interval,
				Flags:     request.Flags,
			},
			Runtime: vrrp.VrrpVrRuntime{
				State: vrrp.VRRP_API_VR_STATE_INIT,
			},
			NAddrs: request.NAddrs,
			Addrs:  slices.Clone(request.Addrs),
		}
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldIsAdd: request.IsAdd != 0, vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldVrID: request.VrID, "n_addrs": nAddrs}, encoded, 0, err
}

func (table *vppStubProtocolTable) vrrpVRStartStop(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request vrrp.VrrpVrStartStop
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short vrrp_vr_start_stop body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	key := vppStubVRRPKey{swIfIndex: request.SwIfIndex, vrID: request.VrID, isIPv6: request.IsIPv6}
	reply := vrrp.VrrpVrStartStopReply{}

	table.mu.Lock()
	if vr, exists := table.vrrps[key]; exists {
		if request.IsStart == 0 {
			vr.Runtime.State = vrrp.VRRP_API_VR_STATE_INIT
		} else {
			vr.Runtime.State = vrrp.VRRP_API_VR_STATE_BACKUP
		}
		table.vrrps[key] = vr
	} else {
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldVrID: request.VrID, "is_start": request.IsStart != 0}, encoded, 0, err
}

func (table *vppStubProtocolTable) vrrpVRTrackIfAddDel(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	if len(body) < vppStubVRRPTrackHeader {
		return nil, nil, 0, fmt.Errorf("short vrrp_vr_track_if_add_del body: %d", len(body))
	}
	nIfs := int(body[7])
	if len(body)-vppStubVRRPTrackHeader < nIfs*vppStubVRRPTrackIfWireSize {
		return nil, nil, 0, fmt.Errorf("short vrrp_vr_track_if_add_del ifs: need %d bytes, have %d", nIfs*vppStubVRRPTrackIfWireSize, len(body)-vppStubVRRPTrackHeader)
	}
	var request vrrp.VrrpVrTrackIfAddDel
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	key := vppStubVRRPKey{swIfIndex: request.SwIfIndex, vrID: request.VrID, isIPv6: request.IsIPv6}
	reply := vrrp.VrrpVrTrackIfAddDelReply{}

	table.mu.Lock()
	if _, exists := table.vrrps[key]; exists {
		if table.vrrpTracked == nil {
			table.vrrpTracked = make(map[vppStubVRRPKey][]vrrp.VrrpVrTrackIf)
		}
		if request.IsAdd == 0 {
			cur := table.vrrpTracked[key]
			cur = slices.DeleteFunc(cur, func(ti vrrp.VrrpVrTrackIf) bool {
				return slices.Contains(request.Ifs, ti)
			})
			table.vrrpTracked[key] = cur
		} else {
			table.vrrpTracked[key] = slices.Clone(request.Ifs)
		}
	} else {
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldVrID: request.VrID, vppStubFieldIsAdd: request.IsAdd != 0, "n_ifs": nIfs}, encoded, 0, err
}

func (state *vppStubState) handleWantVRRPVREvents(conn net.Conn, contextID uint32, body []byte) ([]byte, error) {
	var request vrrp.WantVrrpVrEvents
	if len(body) < request.Size() {
		return nil, fmt.Errorf("short want_vrrp_vr_events body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, err
	}
	return state.replyWantEvents(&state.vrrpEvents, conn, "want_vrrp_vr_events", contextID, request.EnableDisable, request.PID)
}

func (state *vppStubState) serveIPsecPPPoEVRRPDump(
	writer io.Writer,
	name string,
	contextID uint32,
	body []byte,
) error {
	switch name {
	case "ipsec_sa_v3_dump":
		var request ipsec.IpsecSaV3Dump
		if len(body) < request.Size() {
			return fmt.Errorf("short ipsec_sa_v3_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []ipsec.IpsecSaV3Details
		for saID, sa := range state.protocols.sadEntries {
			if request.SaID != ^uint32(0) && request.SaID != saID {
				continue
			}
			entry := &sa.entry
			rows = append(rows, ipsec.IpsecSaV3Details{
				Entry:     *entry,
				SwIfIndex: entry.Tunnel.SwIfIndex,
				StatIndex: saID,
			})
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "ipsec_sa_v3_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "ipsec_sa_v5_dump":
		var request ipsec.IpsecSaV5Dump
		if len(body) < request.Size() {
			return fmt.Errorf("short ipsec_sa_v5_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []ipsec.IpsecSaV5Details
		for saID, sa := range state.protocols.sadEntries {
			if request.SaID != ^uint32(0) && request.SaID != saID {
				continue
			}
			entry := &sa.entry
			rows = append(rows, ipsec.IpsecSaV5Details{
				Entry: ipsec_types.IpsecSadEntryV4{
					SadID:              entry.SadID,
					Spi:                entry.Spi,
					Protocol:           entry.Protocol,
					CryptoAlgorithm:    entry.CryptoAlgorithm,
					CryptoKey:          entry.CryptoKey,
					IntegrityAlgorithm: entry.IntegrityAlgorithm,
					IntegrityKey:       entry.IntegrityKey,
					Flags:              entry.Flags,
					Tunnel:             entry.Tunnel,
					Salt:               entry.Salt,
					UDPSrcPort:         entry.UDPSrcPort,
					UDPDstPort:         entry.UDPDstPort,
				},
				SwIfIndex: entry.Tunnel.SwIfIndex,
				StatIndex: saID,
			})
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "ipsec_sa_v5_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "ipsec_spd_dump":
		var request ipsec.IpsecSpdDump
		if len(body) < request.Size() {
			return fmt.Errorf("short ipsec_spd_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []ipsec.IpsecSpdDetails
		if spd := state.protocols.spds[request.SpdID]; spd != nil {
			for i := range spd.entries {
				entry := &spd.entries[i].content
				if request.SaID != ^uint32(0) && entry.SaID != request.SaID {
					continue
				}
				rows = append(rows, ipsec.IpsecSpdDetails{Entry: vppStubEntryAsDumped(entry)})
			}
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "ipsec_spd_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "ipsec_spds_dump":
		var request ipsec.IpsecSpdsDump
		if len(body) < request.Size() {
			return fmt.Errorf("short ipsec_spds_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []ipsec.IpsecSpdsDetails
		for spdID, spd := range state.protocols.spds {
			rows = append(rows, ipsec.IpsecSpdsDetails{
				SpdID:     spdID,
				Npolicies: uint32(len(spd.entries)), //nolint:gosec // bounded by vppStubProtocolsMax
			})
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "ipsec_spds_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "ipsec_spd_interface_dump":
		return state.serveIPsecSPDInterfaceDump(writer, name, contextID, body)
	case "pppoe_session_dump":
		var request pppoe.PppoeSessionDump
		if len(body) < request.Size() {
			return fmt.Errorf("short pppoe_session_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []pppoe.PppoeSessionDetails
		for idx, sess := range state.protocols.pppoeSess {
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) && request.SwIfIndex != idx {
				continue
			}
			rows = append(rows, sess)
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "pppoe_session_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "pppoe_cp_binding_dump":
		var request pppoe.PppoeCpBindingDump
		if len(body) < request.Size() {
			return fmt.Errorf("short pppoe_cp_binding_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []pppoe.PppoeCpBindingDetails
		for dpIdx, cpIdx := range state.protocols.pppoeCP {
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) && request.SwIfIndex != dpIdx {
				continue
			}
			rows = append(rows, pppoe.PppoeCpBindingDetails{
				DpSwIfIndex: dpIdx,
				CpSwIfIndex: cpIdx,
			})
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "pppoe_cp_binding_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "vrrp_vr_dump":
		var request vrrp.VrrpVrDump
		if len(body) < request.Size() {
			return fmt.Errorf("short vrrp_vr_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []vrrp.VrrpVrDetails
		for key, details := range state.protocols.vrrps {
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) && request.SwIfIndex != key.swIfIndex {
				continue
			}
			cp := details
			cp.Addrs = slices.Clone(details.Addrs)
			rows = append(rows, cp)
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "vrrp_vr_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported stub protocol dump %q", name)
	}
}
