// Design: docs/architecture/testing/interop.md -- real VPP VLAN QoS wire reload proof
// Related: internal/plugins/iface/vpp/qos_vlan.go -- UpdateVLANQoSMap
// Related: docs/architecture/iface/vlan-qos-map.md -- raw 802.1Q TCI wire decoding

package testdeployment

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// This VLAN ID suffix is used by qosVLANInterface for unit tests and .100 matching.
	qosVLANNameSuffix = ".100"
	qosOutVLANSuffix  = ".200"
	qosCtrlInSuffix   = ".101"
	qosCtrlOutSuffix  = ".201"

	ethType8021Q    uint16 = 0x8100
	ethTypeIPv4     uint16 = 0x0800
	vlanQoSMinFrame        = 18
	vlanIDMin       uint16 = 1
	vlanIDMax       uint16 = 4094
	vlanPCPMax      uint8  = 7
	qosProbeInPCP   uint8  = 5

	qosVethInDev   = "veth-in"
	qosVethOutDev  = "veth-out"
	qosPeerInDev   = "peer-in0"
	qosPeerOutDev  = "peer-out0"
	qosVPPInMAC    = "02:fe:00:00:10:01"
	qosVPPOutMAC   = "02:fe:00:00:20:01"
	qosPeerOutMAC  = "02:fe:00:00:20:02"
	qosConfigFile  = "qos.conf"
	qosCtrlInAddr  = "10.101.0.1/24"
	qosCtrlOutAddr = "10.201.0.1/24"
	qosInAddr      = "10.100.0.1/24"
	qosOutAddr     = "10.200.0.1/24"
	qosCtrlOutPeer = "10.201.0.2"
	qosOutPeer     = "10.200.0.2"
)

var (
	qosVPPInMACBytes  = [6]byte{0x02, 0xfe, 0x00, 0x00, 0x10, 0x01}
	qosPeerInMACBytes = [6]byte{0x02, 0xfe, 0x00, 0x00, 0x10, 0x02}
	qosCtrlSrcIP      = [4]byte{10, 101, 0, 2}
	qosCtrlDstIP      = [4]byte{10, 201, 0, 2}
	qosReloadSrcIP    = [4]byte{10, 100, 0, 2}
	qosReloadDstIP    = [4]byte{10, 200, 0, 2}
)

// vlanQoSControlConfig builds the initial config containing the directly created
// control pair (v101 with ingress 5->5 and v201 with egress 5->3).
func vlanQoSControlConfig() string {
	var text textbuf.Buffer
	return text.Str(vppManagedBlock(standalonePortsCLI, false, true, true)).Str(`interface {
    backend vpp;
    ethernet in {
        os-name host-`).Str(qosVethInDev).Str(`;
        unit v101 {
            vlan-id 101;
            ipv4 { address [ `).Str(qosCtrlInAddr).Str(` ]; }
            ingress-qos-map 5 { priority 5; }
        }
    }
    ethernet out {
        os-name host-`).Str(qosVethOutDev).Str(`;
        unit v201 {
            vlan-id 201;
            ipv4 { address [ `).Str(qosCtrlOutAddr).Str(` ]; }
            egress-qos-map 5 { pcp 3; }
        }
    }
}
`).String()
}

// vlanQoSStageConfig builds the reloadable config carrying in.100 and out.200
// (with or without QoS maps) while clearing the control pair's QoS maps so VPP's
// egress map pool stays clean for single-map verification.
func vlanQoSStageConfig(withMaps bool) string {
	inMap := ""
	outMap := ""
	if withMaps {
		inMap = "            ingress-qos-map 5 { priority 5; }\n"
		outMap = "            egress-qos-map 5 { pcp 3; }\n"
	}
	var text textbuf.Buffer
	return text.Str(vppManagedBlock(standalonePortsCLI, false, true, true)).Str(`interface {
    backend vpp;
    ethernet in {
        os-name host-`).Str(qosVethInDev).Str(`;
        unit v100 {
            vlan-id 100;
            ipv4 { address [ `).Str(qosInAddr).Str(` ]; }
`).Str(inMap).Str(`        }
        unit v101 {
            vlan-id 101;
            ipv4 { address [ `).Str(qosCtrlInAddr).Str(` ]; }
        }
    }
    ethernet out {
        os-name host-`).Str(qosVethOutDev).Str(`;
        unit v200 {
            vlan-id 200;
            ipv4 { address [ `).Str(qosOutAddr).Str(` ]; }
`).Str(outMap).Str(`        }
        unit v201 {
            vlan-id 201;
            ipv4 { address [ `).Str(qosCtrlOutAddr).Str(` ]; }
        }
    }
}
`).String()
}

// buildVLANQoSFrame builds a raw Ethernet frame carrying an 802.1Q tag
// (TPID 0x8100, TCI = PCP(3) | DEI(0) | VID(12)) and an IPv4/UDP payload.
func buildVLANQoSFrame(dst, src [6]byte, vid uint16, pcp uint8, srcIP, dstIP [4]byte, tag []byte) ([]byte, error) {
	if pcp > vlanPCPMax {
		return nil, fmt.Errorf("802.1Q PCP %d out of range (0..%d)", pcp, vlanPCPMax)
	}
	if vid < vlanIDMin {
		return nil, fmt.Errorf("802.1Q VID %d out of range (%d..%d)", vid, vlanIDMin, vlanIDMax)
	}
	if vid > vlanIDMax {
		return nil, fmt.Errorf("802.1Q VID %d out of range (%d..%d)", vid, vlanIDMin, vlanIDMax)
	}
	udpLen := max(8+len(tag), 22)
	ipLen := 20 + udpLen
	frame := make([]byte, 18+ipLen)
	copy(frame[0:6], dst[:])
	copy(frame[6:12], src[:])
	binary.BigEndian.PutUint16(frame[12:14], ethType8021Q)
	tci := uint16(pcp)<<13 | (vid & 0x0FFF)
	binary.BigEndian.PutUint16(frame[14:16], tci)
	binary.BigEndian.PutUint16(frame[16:18], ethTypeIPv4)

	ip := frame[18:38]
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:4], uint16(ipLen))
	ip[8] = 64
	ip[9] = 17
	copy(ip[12:16], srcIP[:])
	copy(ip[16:20], dstIP[:])
	binary.BigEndian.PutUint16(ip[10:12], ipv4HeaderChecksum(ip))

	udp := frame[38:]
	binary.BigEndian.PutUint16(udp[0:2], 5100)
	binary.BigEndian.PutUint16(udp[2:4], 5200)
	binary.BigEndian.PutUint16(udp[4:6], uint16(udpLen))
	copy(udp[8:], tag)
	return frame, nil
}

// decodeVLAN8021Q extracts PCP, DEI, VID, and inner EtherType directly from
// raw 802.1Q Ethernet bytes without parsing tcpdump text.
func decodeVLAN8021Q(frame []byte) (pcp, dei uint8, vid, innerEtherType uint16, err error) {
	if len(frame) < vlanQoSMinFrame {
		return 0, 0, 0, 0, fmt.Errorf("frame too short for 802.1Q: %d bytes, need %d", len(frame), vlanQoSMinFrame)
	}
	tpid := binary.BigEndian.Uint16(frame[12:14])
	if tpid != ethType8021Q {
		return 0, 0, 0, 0, fmt.Errorf("not 802.1Q: TPID=0x%04x, want 0x%04x", tpid, ethType8021Q)
	}
	tci := binary.BigEndian.Uint16(frame[14:16])
	pcp = uint8(tci >> 13)
	dei = uint8((tci >> 12) & 1)
	vid = tci & 0x0FFF
	if vid < vlanIDMin {
		return 0, 0, 0, 0, fmt.Errorf("802.1Q VID %d out of range (%d..%d)", vid, vlanIDMin, vlanIDMax)
	}
	if vid > vlanIDMax {
		return 0, 0, 0, 0, fmt.Errorf("802.1Q VID %d out of range (%d..%d)", vid, vlanIDMin, vlanIDMax)
	}
	innerEtherType = binary.BigEndian.Uint16(frame[16:18])
	return pcp, dei, vid, innerEtherType, nil
}

// reconstructAuxVLANFrame reinserts an 802.1Q tag stripped by Linux VLAN RX
// offload (PACKET_AUXDATA) so decodeVLAN8021Q always reads raw wire bytes.
func reconstructAuxVLANFrame(frame []byte, tpid, tci uint16) []byte {
	if len(frame) < 14 {
		return frame
	}
	if binary.BigEndian.Uint16(frame[12:14]) == tpid {
		return frame
	}
	out := make([]byte, len(frame)+4)
	copy(out[0:12], frame[0:12])
	binary.BigEndian.PutUint16(out[12:14], tpid)
	binary.BigEndian.PutUint16(out[14:16], tci)
	copy(out[16:], frame[12:])
	return out
}

// proveVLANQoSReload proves AC-2 on real VPP v26.06 with two peer containers
// connected by veth/AF_PACKET:
//  1. Control pair (v101/v201) created directly with QoS maps rewrites PCP 5 -> 3.
//  2. Reload creates in.100/out.200 without QoS maps (clearing control maps),
//     proving baseline forwarding leaves PCP 0 on the wire.
//  3. Reload attaches ingress 5->5 on in.100 and egress 5->3 on out.200 on the
//     unchanged sub-interface indexes; wire capture decodes VID=200, PCP=3.
//  4. Reload removes both maps; VPP QoS tables are empty and wire capture
//     decodes VID=200, PCP=0.
func (l *standaloneLab) proveVLANQoSReload() error {
	if err := l.createVethToPeer(qosVethInDev, qosPeerInDev, l.peerA); err != nil {
		return err
	}
	if err := l.createVethToPeer(qosVethOutDev, qosPeerOutDev, l.peerB); err != nil {
		return err
	}
	if err := l.writePortsCLI(
		joined("create host-interface name ", qosVethInDev, " hw-addr ", qosVPPInMAC),
		joined("set interface state host-", qosVethInDev, " up"),
		joined("create host-interface name ", qosVethOutDev, " hw-addr ", qosVPPOutMAC),
		joined("set interface state host-", qosVethOutDev, " up"),
	); err != nil {
		return err
	}

	// Sub-phase A: control pair created directly with QoS maps. Managed startZe
	// launches a fresh VPP process with no prior QoS map pool; empty QoS tables
	// are verified in Sub-phase B and Stage 2 via vlanQoSPairPending.
	if err := l.startZe(qosConfigFile, vlanQoSControlConfig()); err != nil {
		return err
	}
	var ctrlExpected [256]byte
	ctrlExpected[5<<1] = 3 << 1
	ctrlExpected[5<<1|1] = 3<<1 | 1
	ctrlInName, _, ctrlOutName, _, err := l.awaitVLANQoSPair("control created", qosCtrlInSuffix, qosCtrlOutSuffix, qosCtrlInAddr, qosCtrlOutAddr, 0, 0, &ctrlExpected, true)
	if err != nil {
		return err
	}
	if err := l.configure(joined("set ip neighbor ", ctrlOutName, " ", qosCtrlOutPeer, " ", qosPeerOutMAC, " static")); err != nil {
		return err
	}
	ctrlPCP, err := l.probeVLANQoSWire("control PCP 5->3", 101, 201, 3, qosCtrlSrcIP, qosCtrlDstIP, "ze-vlan-qos-ctrl-01")
	if err != nil {
		return err
	}
	l.pass(joined("control ", ctrlInName, "->", ctrlOutName, " rewrote PCP 5->", textbuf.StringUint32(uint32(ctrlPCP))))

	// Sub-phase B: create in.100 & out.200 without QoS maps (and clear control maps).
	if err := l.reloadZe(qosConfigFile, vlanQoSStageConfig(false)); err != nil {
		return err
	}
	var emptyExpected [256]byte
	inName, inIdx, outName, outIdx, err := l.awaitVLANQoSPair("unmapped initial", qosVLANNameSuffix, qosOutVLANSuffix, qosInAddr, qosOutAddr, 0, 0, &emptyExpected, false)
	if err != nil {
		return err
	}
	if err := l.configure(joined("set ip neighbor ", outName, " ", qosOutPeer, " ", qosPeerOutMAC, " static")); err != nil {
		return err
	}
	if _, err := l.probeVLANQoSWire("unmapped baseline PCP 5->0", 100, 200, 0, qosReloadSrcIP, qosReloadDstIP, "ze-vlan-qos-base-01"); err != nil {
		return err
	}
	l.pass(joined("unmapped ", inName, "(", textbuf.StringUint32(inIdx), ")->", outName, "(", textbuf.StringUint32(outIdx), ") forwarded PCP 0"))

	// Stage 1: reload attaching ingress 5->5 on in.100 and egress 5->3 on out.200.
	if err := l.reloadZe(qosConfigFile, vlanQoSStageConfig(true)); err != nil {
		return err
	}
	if _, _, _, _, err := l.awaitVLANQoSPair("reload attached QoS maps", qosVLANNameSuffix, qosOutVLANSuffix, qosInAddr, qosOutAddr, inIdx, outIdx, &ctrlExpected, true); err != nil {
		return err
	}
	gotPCP, err := l.probeVLANQoSWire("reloaded PCP 5->3", 100, 200, ctrlPCP, qosReloadSrcIP, qosReloadDstIP, "ze-vlan-qos-reload-01")
	if err != nil {
		return err
	}
	l.pass(joined("reloaded ", inName, "->", outName, " rewrote PCP 5->", textbuf.StringUint32(uint32(gotPCP)), " matching control"))

	// Stage 2: reload removing both maps.
	if err := l.reloadZe(qosConfigFile, vlanQoSStageConfig(false)); err != nil {
		return err
	}
	if _, _, _, _, err := l.awaitVLANQoSPair("reload removed QoS maps", qosVLANNameSuffix, qosOutVLANSuffix, qosInAddr, qosOutAddr, inIdx, outIdx, &emptyExpected, false); err != nil {
		return err
	}
	if _, err := l.probeVLANQoSWire("cleared PCP 5->0", 100, 200, 0, qosReloadSrcIP, qosReloadDstIP, "ze-vlan-qos-clear-01"); err != nil {
		return err
	}
	l.pass(joined("cleared ", inName, "->", outName, " returned empty QoS tables and PCP 0"))
	return nil
}

func (l *standaloneLab) probeVLANQoSWire(step string, inVID, wantVID uint16, wantPCP uint8, srcIP, dstIP [4]byte, tag string) (uint8, error) {
	frame, err := buildVLANQoSFrame(qosVPPInMACBytes, qosPeerInMACBytes, inVID, qosProbeInPCP, srcIP, dstIP, []byte(tag))
	if err != nil {
		return 0, err
	}
	captured, err := l.captureAndSendWireFrame(l.peerB, qosPeerOutDev, l.peerA, qosPeerInDev, frame, tag)
	if err != nil {
		return 0, err
	}
	pcp, _, vid, innerType, err := decodeVLAN8021Q(captured)
	if err != nil {
		return 0, &standaloneUnmet{step: step, pending: err.Error()}
	}
	if innerType != ethTypeIPv4 {
		var tb textbuf.Buffer
		gotBytes := [2]byte{byte(innerType >> 8), byte(innerType)}
		wantBytes := [2]byte{byte(ethTypeIPv4 >> 8), byte(ethTypeIPv4 & 0xff)}
		return 0, &standaloneUnmet{step: step, pending: tb.Str("captured inner EtherType 0x").Hex(gotBytes[:]).Str(", want 0x").Hex(wantBytes[:]).String()}
	}
	if vid != wantVID {
		var tb textbuf.Buffer
		return 0, &standaloneUnmet{step: step, pending: tb.Str("captured VID=").Uint32(uint32(vid)).Str(", want ").Uint32(uint32(wantVID)).String()}
	}
	if pcp != wantPCP {
		var tb textbuf.Buffer
		return 0, &standaloneUnmet{step: step, pending: tb.Str("captured VID=").Uint32(uint32(vid)).Str(" PCP=").Uint32(uint32(pcp)).Str(", want PCP=").Uint32(uint32(wantPCP)).String()}
	}
	return pcp, nil
}

// awaitVLANQoSPair waits until both VLAN sub-interfaces exist with their
// expected addresses, unchanged indexes (when wantInIdx/wantOutIdx != 0), and
// expected VPP QoS record, egress map, and mark state.
func (l *standaloneLab) awaitVLANQoSPair(step, inSuffix, outSuffix, inAddr, outAddr string, wantInIdx, wantOutIdx uint32, expected *[256]byte, marked bool) (inName string, inIdx uint32, outName string, outIdx uint32, err error) {
	err = l.awaitCondition(step, func() (string, error) {
		interfaces, ok := l.vppctl(l.vpp, "show interface")
		if !ok {
			return "", errors.New("VPP interface query failed during QoS proof")
		}
		var findErr error
		if inSuffix == qosVLANNameSuffix {
			inName, inIdx, findErr = qosVLANInterface(interfaces)
		} else {
			inName, inIdx, findErr = qosVLANInterfaceBySuffix(interfaces, inSuffix)
		}
		if findErr != nil {
			return findErr.Error(), nil //nolint:nilerr // polling helper returns pending text until deadline
		}
		outName, outIdx, findErr = qosVLANInterfaceBySuffix(interfaces, outSuffix)
		if findErr != nil {
			return findErr.Error(), nil //nolint:nilerr // polling helper returns pending text until deadline
		}
		if wantInIdx != 0 && inIdx != wantInIdx {
			return "", fmt.Errorf("QoS ingress VLAN %s index changed from %d to %d during reload", inName, wantInIdx, inIdx)
		}
		if wantOutIdx != 0 && outIdx != wantOutIdx {
			return "", fmt.Errorf("QoS egress VLAN %s index changed from %d to %d during reload", outName, wantOutIdx, outIdx)
		}
		addrs, ok := l.vppctl(l.vpp, "show interface addr")
		if !ok {
			return "", errors.New("VPP interface addr query failed during QoS proof")
		}
		if !vppInterfaceHasAddr(addrs, inName, inAddr) {
			return joined("VPP has no address ", inAddr, " on ", inName), nil
		}
		if !vppInterfaceHasAddr(addrs, outName, outAddr) {
			return joined("VPP has no address ", outAddr, " on ", outName), nil
		}
		return l.vlanQoSPairPending(inName, outName, outIdx, expected, marked)
	})
	return inName, inIdx, outName, outIdx, err
}

func (l *standaloneLab) vlanQoSPairPending(inName, outName string, outIdx uint32, expected *[256]byte, marked bool) (string, error) {
	inRecord, ok := l.vppctl(l.vpp, "show qos record "+inName)
	if !ok {
		return "", errors.New("VPP QoS ingress record query failed")
	}
	outRecord, ok := l.vppctl(l.vpp, "show qos record "+outName)
	if !ok {
		return "", errors.New("VPP QoS egress record query failed")
	}
	inMark, ok := l.vppctl(l.vpp, "show qos mark "+inName)
	if !ok {
		return "", errors.New("VPP QoS ingress mark query failed")
	}
	outMark, ok := l.vppctl(l.vpp, "show qos mark "+outName)
	if !ok {
		return "", errors.New("VPP QoS egress mark query failed")
	}
	maps, ok := l.vppctl(l.vpp, "show qos egress map")
	if !ok {
		return "", errors.New("VPP QoS egress map query failed")
	}
	if !marked {
		if strings.TrimSpace(inRecord+outRecord+inMark+outMark+maps) != "" {
			return joined("expected empty QoS state, got: ", strings.TrimSpace(inRecord+outRecord+inMark+outMark+maps)), nil
		}
		return "", nil
	}
	if strings.TrimSpace(outMark) == "" {
		return "egress VLAN exists but has no mark yet", nil
	}
	if err := qosOnlyMap(maps, outIdx); err != nil {
		return err.Error(), nil //nolint:nilerr // polling helper returns pending text until deadline
	}
	actual, err := qosVLANRow(maps)
	if err != nil {
		return err.Error(), nil //nolint:nilerr // polling helper returns pending text until deadline
	}
	if actual != *expected {
		return joined("egress map row mismatch: ", strings.TrimSpace(maps)), nil
	}
	if !qosVLANRecorded(inRecord, inName) {
		return joined("ingress VLAN record missing on ", inName, ": ", strings.TrimSpace(inRecord)), nil
	}
	if !qosVLANRecorded(outRecord, outName) {
		return joined("egress VLAN record missing on ", outName, ": ", strings.TrimSpace(outRecord)), nil
	}
	if !qosVLANMarked(outMark, outName) {
		return joined("egress VLAN mark mismatch on ", outName, ": ", strings.TrimSpace(outMark)), nil
	}
	return "", nil
}

// qosVLANInterface reads VPP's Name/Idx table for the .100 VLAN, never Ze's config or cache.
func qosVLANInterface(output string) (string, uint32, error) {
	return qosVLANInterfaceBySuffix(output, qosVLANNameSuffix)
}

func qosVLANInterfaceBySuffix(output, suffix string) (string, uint32, error) {
	name := ""
	var index uint32
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if !strings.HasSuffix(fields[0], suffix) {
			continue
		}
		if name != "" {
			return "", 0, errors.New("VPP reported multiple QoS VLAN candidates")
		}
		parsed, err := strconv.ParseUint(fields[1], 10, 32)
		if err != nil {
			return "", 0, fmt.Errorf("VPP VLAN interface index: %w", err)
		}
		name, index = fields[0], uint32(parsed)
	}
	if name == "" {
		return "", 0, errors.New("VPP has no QoS VLAN interface")
	}
	return name, index, nil
}

// FDio src/vnet/qos/qos_egress_map.c formats each source as source:[256 values].
// Missing, duplicate or truncated VLAN rows are errors, not all-zero maps.
func qosVLANRow(output string) ([256]byte, error) {
	var row [256]byte
	found := false
	for line := range strings.SplitSeq(output, "\n") {
		source, values, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		if !strings.EqualFold(source, "vlan") {
			continue
		}
		if found {
			return row, errors.New("VPP reported duplicate VLAN QoS rows")
		}
		found = true
		values = strings.TrimSpace(values)
		if !strings.HasPrefix(values, "[") {
			return row, errors.New("VPP VLAN QoS row has no brackets")
		}
		if !strings.HasSuffix(values, "]") {
			return row, errors.New("VPP VLAN QoS row has no brackets")
		}
		entries := strings.Split(values[1:len(values)-1], ",")
		if len(entries) != len(row) {
			return row, errors.New("VPP VLAN QoS row does not contain 256 entries")
		}
		for i, value := range entries {
			parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 8)
			if err != nil {
				return row, fmt.Errorf("VPP VLAN QoS value: %w", err)
			}
			row[i] = byte(parsed)
		}
	}
	if !found {
		return row, errors.New("VPP reported no VLAN QoS row")
	}
	return row, nil
}

// qosVLANRecorded reads qos_record_show_one_interface
// (src/vnet/qos/qos_record.c): the interface's name, then one line per source
// recorded, and nothing at all for an interface with no record.
func qosVLANRecorded(output, name string) bool {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) != 2 {
		return false
	}
	if strings.TrimSpace(lines[0]) != name+":" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(lines[1]), "vlan")
}

func qosVLANMarked(output, name string) bool {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) != 2 {
		return false
	}
	if strings.TrimSpace(lines[0]) != name+":" {
		return false
	}
	fields := strings.Fields(lines[1])
	if len(fields) != 2 {
		return false
	}
	if !strings.EqualFold(fields[0], "vlan:") {
		return false
	}
	value, ok := strings.CutPrefix(fields[1], "map:")
	if !ok {
		return false
	}
	poolIndex, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return false
	}
	return poolIndex == 0
}

// qosOnlyMap ties the external map ID to the sole first allocation whose
// internal pool index show qos mark prints. An extra map invalidates that proof.
func qosOnlyMap(output string, expected uint32) error {
	found := false
	for line := range strings.SplitSeq(output, "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "Map-ID:")
		if !ok {
			continue
		}
		if found {
			return errors.New("VPP QoS proof found more than one map")
		}
		found = true
		id, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32)
		if err != nil {
			return fmt.Errorf("VPP QoS map ID: %w", err)
		}
		if id != uint64(expected) {
			return errors.New("VPP QoS map ID differs from the VLAN index")
		}
	}
	if !found {
		return errors.New("VPP QoS proof found no map ID")
	}
	return nil
}
