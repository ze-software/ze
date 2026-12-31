// Design: docs/architecture/testing/interop.md -- real VPP MPLS LCP TAP and index-reuse proof
// Overview: vppifacestandalone.go -- standalone veth/AF_PACKET VPP lab
// Related: internal/plugins/iface/vpp/lcp_taps.go -- lcpHostTAPs
// Related: internal/plugins/iface/vpp/mplsinput.go -- ReplaceMPLSInput
// Related: internal/plugins/iface/vpp/delete.go -- releaseInputFeatures before removePairs

package testdeployment

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	ethTypeMPLS     uint16 = 0x8847
	mplsLabelMin    uint32 = 16
	mplsLabelMax    uint32 = (1 << 20) - 1
	mplsMinFrameLen        = 18

	mplsVethKeepDev    = "veth-keep"
	mplsVethNewDev     = "veth-new"
	mplsPeerKeepDev    = "peer-keep0"
	mplsPeerNewDev     = "peer-new0"
	mplsVPPKeepMAC     = "02:fe:00:00:30:01"
	mplsPeerKeepMAC    = "02:fe:00:00:30:02"
	mplsVPPNewMAC      = "02:fe:00:00:40:01"
	mplsConfigFile     = "mpls-tap-reuse.conf"
	mplsKeepIface      = "keep0"
	mplsGoneIface      = "gone0"
	mplsNewIface       = "new0"
	mplsKeepAddr       = "10.88.1.1/24"
	mplsKeepPeerIP     = "10.88.1.2"
	mplsGoneAddrFirst  = "10.88.2.1/24"
	mplsGoneAddrSecond = "10.88.3.1/24"
	mplsNewAddr        = "10.88.4.1/24"

	mplsTapLabel     uint32 = 300
	mplsReuseInLabel uint32 = 400
	mplsReuseOutLbl  uint32 = 401
)

var (
	mplsVPPKeepMACBytes  = [6]byte{0x02, 0xfe, 0x00, 0x00, 0x30, 0x01}
	mplsPeerKeepMACBytes = [6]byte{0x02, 0xfe, 0x00, 0x00, 0x30, 0x02}
	mplsVPPNewMACBytes   = [6]byte{0x02, 0xfe, 0x00, 0x00, 0x40, 0x01}
	mplsPeerNewMACBytes  = [6]byte{0x02, 0xfe, 0x00, 0x00, 0x40, 0x02}
	mplsTapSrcIP         = [4]byte{10, 88, 1, 1}
	mplsTapDstIP         = [4]byte{10, 88, 1, 2}
	mplsNewSrcIP         = [4]byte{10, 88, 4, 2}
	mplsNewDstIP         = [4]byte{10, 88, 1, 2}
)

// buildMPLSFrame crafts an Ethernet frame carrying EtherType 0x8847, one
// bottom-of-stack MPLS label stack entry (RFC 3032 Section 2.1), and an
// IPv4/UDP payload holding tag.
func buildMPLSFrame(dst, src [6]byte, label uint32, ttl uint8, srcIP, dstIP [4]byte, tag []byte) ([]byte, error) {
	if label < mplsLabelMin {
		return nil, fmt.Errorf("MPLS label %d out of range (%d..%d)", label, mplsLabelMin, mplsLabelMax)
	}
	if label > mplsLabelMax {
		return nil, fmt.Errorf("MPLS label %d out of range (%d..%d)", label, mplsLabelMin, mplsLabelMax)
	}
	if ttl == 0 {
		return nil, errors.New("MPLS TTL must be positive")
	}
	udpLen := max(8+len(tag), 22)
	ipLen := 20 + udpLen
	frame := make([]byte, 18+ipLen)
	copy(frame[0:6], dst[:])
	copy(frame[6:12], src[:])
	binary.BigEndian.PutUint16(frame[12:14], ethTypeMPLS)
	binary.BigEndian.PutUint32(frame[14:18], label<<12|1<<8|uint32(ttl))

	ip := frame[18:38]
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:4], uint16(ipLen))
	ip[8] = 64
	ip[9] = 17
	copy(ip[12:16], srcIP[:])
	copy(ip[16:20], dstIP[:])
	binary.BigEndian.PutUint16(ip[10:12], ipv4HeaderChecksum(ip))

	udp := frame[38:]
	binary.BigEndian.PutUint16(udp[0:2], 5300)
	binary.BigEndian.PutUint16(udp[2:4], 5400)
	binary.BigEndian.PutUint16(udp[4:6], uint16(udpLen))
	copy(udp[8:], tag)
	return frame, nil
}

// decodedMPLSFrame holds the parsed top MPLS label stack entry and inner
// payload of a raw 0x8847 Ethernet frame.
type decodedMPLSFrame struct {
	label   uint32
	tc      uint8
	bos     bool
	ttl     uint8
	payload []byte
}

// decodeMPLSFrame parses the Ethernet 0x8847 header and top MPLS label stack
// entry directly from raw frame bytes.
func decodeMPLSFrame(frame []byte) (decodedMPLSFrame, error) {
	if len(frame) < mplsMinFrameLen {
		return decodedMPLSFrame{}, fmt.Errorf("frame too short for MPLS: %d bytes, need %d", len(frame), mplsMinFrameLen)
	}
	ethType := binary.BigEndian.Uint16(frame[12:14])
	if ethType != ethTypeMPLS {
		return decodedMPLSFrame{}, fmt.Errorf("not MPLS: EtherType=0x%04x, want 0x%04x", ethType, ethTypeMPLS)
	}
	lse := binary.BigEndian.Uint32(frame[14:18])
	return decodedMPLSFrame{
		label:   lse >> 12,
		tc:      uint8((lse >> 9) & 0x7),
		bos:     (lse & 0x100) != 0,
		ttl:     uint8(lse & 0xFF),
		payload: frame[18:],
	}, nil
}

// matchMPLSFrame reports whether frame carries EtherType 0x8847 with
// bottom-of-stack label wantLabel and payload containing wantTag.
func matchMPLSFrame(frame []byte, wantLabel uint32, wantTag []byte) (bool, error) {
	decoded, err := decodeMPLSFrame(frame)
	if err != nil {
		return false, err
	}
	if !decoded.bos {
		return false, nil
	}
	if decoded.label != wantLabel {
		return false, nil
	}
	return bytes.Contains(decoded.payload, wantTag), nil
}

// verifyReusedTAPIndex enforces strict non-vacuity for AC-5: newIface MUST hold
// the exact VPP sw_if_index previously owned by gone0's deleted LCP host TAP.
func verifyReusedTAPIndex(indexes map[string]uint32, newIface string, oldGoneTapIndex uint32) error {
	got, ok := indexes[newIface]
	if !ok {
		return fmt.Errorf("VPP lists no sw_if_index for %s", newIface)
	}
	if got != oldGoneTapIndex {
		return fmt.Errorf("VPP assigned %s sw_if_index %d, want reused deleted TAP index %d; proof is vacuous without exact TAP index reuse",
			newIface, got, oldGoneTapIndex)
	}
	return nil
}

func mplsTapReuseConfig(goneAddr string, withNew bool) string {
	var text textbuf.Buffer
	text.Str(vppManagedBlock(standalonePortsCLI, true, true, true)).Str(`interface {
    backend vpp;
    ethernet keep0 {
        os-name host-`).Str(mplsVethKeepDev).Str(`;
        unit default {
            ipv4 { address [ `).Str(mplsKeepAddr).Str(` ]; }
            mpls { enabled true; }
        }
    }
`)
	if goneAddr != "" {
		text.Str(`    dummy gone0 {
        unit default {
            ipv4 { address [ `).Str(goneAddr).Str(` ]; }
            mpls { enabled true; }
        }
    }
`)
	}
	if withNew {
		text.Str(`    ethernet new0 {
        os-name host-`).Str(mplsVethNewDev).Str(`;
        unit default {
            ipv4 { address [ `).Str(mplsNewAddr).Str(` ]; }
            mpls { enabled true; }
        }
    }
`)
	}
	return text.Str("}\n").String()
}

// proveMPLSTAPReuse proves both halves of AC-5 on real VPP v26.06:
//  1. Linux-originated 0x8847 frames sent out keep0's LCP TAP arrive on
//     keep0's peer veth before and after two commits modifying and deleting
//     gone0 (verifying ReplaceMPLSInput skips LCP host TAPs).
//  2. Deleting gone0 frees gone0.tap's sw_if_index (oldGoneTapIndex); creating
//     host-veth-new on that exact index (asserted via verifyReusedTAPIndex)
//     and enabling MPLS via Ze forwards incoming 0x8847 frames from new0's
//     peer veth out keep0's peer veth (verifying pre-pair-delete MPLS release).
func (l *standaloneLab) proveMPLSTAPReuse() error {
	if err := l.createVethToPeer(mplsVethKeepDev, mplsPeerKeepDev, l.peerA); err != nil {
		return err
	}
	if err := l.createVethToPeer(mplsVethNewDev, mplsPeerNewDev, l.peerB); err != nil {
		return err
	}
	keepVPP := "host-" + mplsVethKeepDev
	if err := l.writePortsCLI(
		joined("create host-interface name ", mplsVethKeepDev, " hw-addr ", mplsVPPKeepMAC),
		joined("set interface state ", keepVPP, " up"),
	); err != nil {
		return err
	}

	// Stage 0: start Ze with keep0 (AF_PACKET + LCP + MPLS) and gone0 (dummy + LCP + MPLS).
	if err := l.startZe(mplsConfigFile, mplsTapReuseConfig(mplsGoneAddrFirst, false)); err != nil {
		return err
	}

	var keepPair, gonePair lcpPair
	var oldGonePhyIndex, oldGoneTapIndex uint32
	if err := l.awaitCondition("initial keep0 and gone0 LCP + MPLS", func() (string, error) {
		view, err := l.readDeleteView(l.vpp)
		if err != nil {
			return "", err
		}
		var ok bool
		// refuse-by-default: guards awaitCondition -- the text is the reason to poll again, and the scenario fails when it stays
		if keepPair, ok = view.pairs[mplsKeepIface]; !ok {
			return "VPP has no LCP pair for keep0", nil
		}
		// refuse-by-default: guards awaitCondition -- the text is the reason to poll again, and the scenario fails when it stays
		if gonePair, ok = view.pairs[mplsGoneIface]; !ok {
			return "VPP has no LCP pair for gone0", nil
		}
		if !slices.Contains(view.addrs[keepPair.phy], mplsKeepAddr) {
			return joined("VPP has no address ", mplsKeepAddr, " on ", keepPair.phy), nil
		}
		if !slices.Contains(view.addrs[gonePair.phy], mplsGoneAddrFirst) {
			return joined("VPP has no address ", mplsGoneAddrFirst, " on ", gonePair.phy), nil
		}
		// refuse-by-default: guards awaitCondition -- the text is the reason to poll again, and the scenario fails when it stays
		if oldGonePhyIndex, ok = view.index[gonePair.phy]; !ok {
			return joined("VPP lists no index for ", gonePair.phy), nil
		}
		// refuse-by-default: guards awaitCondition -- the text is the reason to poll again, and the scenario fails when it stays
		if oldGoneTapIndex, ok = view.index[gonePair.tap]; !ok {
			return joined("VPP lists no index for ", gonePair.tap), nil
		}
		// Ensure keep0's Linux TAP exists and is up in the VPP container.
		linkOut, linkOK := l.containerText(l.vpp, "ip", "link", "show", "dev", mplsKeepIface)
		// refuse-by-default: guards awaitCondition -- the text is the reason to poll again, and the scenario fails when it stays
		if !linkOK {
			return joined("Linux LCP TAP keep0 not ready: ", strings.TrimSpace(linkOut)), nil
		}
		if !strings.Contains(linkOut, "UP") {
			return joined("Linux LCP TAP keep0 is not UP: ", strings.TrimSpace(linkOut)), nil
		}
		return "", nil
	}); err != nil {
		return err
	}

	// Program static neighbor on host-veth-keep and MPLS swap routes in table 0.
	if err := l.configure(
		joined("set ip neighbor ", keepVPP, " ", mplsKeepPeerIP, " ", mplsPeerKeepMAC, " static"),
		joined("mpls local-label add eos ", textbuf.StringUint32(mplsTapLabel), " via ", mplsKeepPeerIP, " ", keepVPP, " out-labels ", textbuf.StringUint32(mplsTapLabel)),
		joined("mpls local-label add eos ", textbuf.StringUint32(mplsReuseInLabel), " via ", mplsKeepPeerIP, " ", keepVPP, " out-labels ", textbuf.StringUint32(mplsReuseOutLbl)),
	); err != nil {
		return err
	}

	// Baseline: Linux-originated 0x8847 frame sent on keep0's TAP arrives on peer-keep0.
	if err := l.probeKeepTAPMPLS("baseline keep0 TAP 0x8847", "ze-mpls-tap-before"); err != nil {
		return err
	}
	l.pass(joined("baseline keep0 TAP forwarded 0x8847; recorded gone0.tap ", gonePair.tap, " sw_if_index=", textbuf.StringUint32(oldGoneTapIndex)))

	// Commit 1: modify gone0's address while leaving keep0 untouched.
	if err := l.reloadZe(mplsConfigFile, mplsTapReuseConfig(mplsGoneAddrSecond, false)); err != nil {
		return err
	}
	if err := l.awaitCondition("commit 1 modified gone0", func() (string, error) {
		view, err := l.readDeleteView(l.vpp)
		if err != nil {
			return "", err
		}
		if !slices.Contains(view.addrs[gonePair.phy], mplsGoneAddrSecond) {
			return joined("VPP has no updated address ", mplsGoneAddrSecond, " on ", gonePair.phy), nil
		}
		return "", nil
	}); err != nil {
		return err
	}
	if err := l.probeKeepTAPMPLS("after commit 1 keep0 TAP 0x8847", "ze-mpls-tap-commit1"); err != nil {
		return err
	}
	l.pass("commit 1 (modify gone0) preserved keep0 TAP 0x8847 forwarding")

	// Commit 2: delete gone0 while leaving keep0 untouched.
	if err := l.reloadZe(mplsConfigFile, mplsTapReuseConfig("", false)); err != nil {
		return err
	}
	if err := l.awaitCondition("commit 2 deleted gone0", func() (string, error) {
		view, err := l.readDeleteView(l.vpp)
		if err != nil {
			return "", err
		}
		if _, exists := view.index[gonePair.phy]; exists {
			return joined("VPP still holds ", gonePair.phy), nil
		}
		if _, exists := view.index[gonePair.tap]; exists {
			return joined("VPP still holds ", gonePair.tap), nil
		}
		if _, exists := view.pairs[mplsGoneIface]; exists {
			return "VPP still holds LCP pair for gone0", nil
		}
		return "", nil
	}); err != nil {
		return err
	}
	if err := l.probeKeepTAPMPLS("after commit 2 keep0 TAP 0x8847", "ze-mpls-tap-commit2"); err != nil {
		return err
	}
	l.pass("commit 2 (delete gone0) preserved keep0 TAP 0x8847 forwarding")

	// Stage 2: allocate host-veth-new onto gone0.tap's exact freed sw_if_index
	// (accounting for VPP's LIFO free-index pool where gone0.phy is freed after gone0.tap).
	newVPP, err := l.createHostOnFreedTAPIndex(oldGonePhyIndex, oldGoneTapIndex)
	if err != nil {
		return err
	}
	l.pass(joined("created ", newVPP, " on exact reused deleted TAP sw_if_index=", textbuf.StringUint32(oldGoneTapIndex)))

	// Commit 3: add new0 with mpls { enabled true } in Ze.
	if err := l.reloadZe(mplsConfigFile, mplsTapReuseConfig("", true)); err != nil {
		return err
	}
	if err := l.awaitCondition("commit 3 configured new0", func() (string, error) {
		view, err := l.readDeleteView(l.vpp)
		if err != nil {
			return "", err
		}
		// refuse-by-default: guards awaitCondition -- the text is the reason to poll again, and the scenario fails when it stays
		if _, ok := view.pairs[mplsNewIface]; !ok {
			return "VPP has no LCP pair for new0", nil
		}
		if !slices.Contains(view.addrs[newVPP], mplsNewAddr) {
			return joined("VPP has no address ", mplsNewAddr, " on ", newVPP), nil
		}
		if err := verifyReusedTAPIndex(view.index, newVPP, oldGoneTapIndex); err != nil {
			return "", err
		}
		return "", nil
	}); err != nil {
		return err
	}

	// Inject 0x8847 label 400 on peer-new0 -> VPP host-veth-new (at oldGoneTapIndex)
	// -> swap to label 401 out host-veth-keep -> capture on peer-keep0.
	inFrame, err := buildMPLSFrame(mplsVPPNewMACBytes, mplsPeerNewMACBytes, mplsReuseInLabel, 64, mplsNewSrcIP, mplsNewDstIP, []byte("ze-mpls-reuse-new0"))
	if err != nil {
		return err
	}
	captured, err := l.captureAndSendWireFrame(l.peerA, mplsPeerKeepDev, l.peerB, mplsPeerNewDev, inFrame, "ze-mpls-reuse-new0")
	if err != nil {
		return err
	}
	matched, err := matchMPLSFrame(captured, mplsReuseOutLbl, []byte("ze-mpls-reuse-new0"))
	if err != nil {
		return &standaloneUnmet{step: "new0 reused-TAP-index 0x8847", pending: err.Error()}
	}
	if !matched {
		decoded, _ := decodeMPLSFrame(captured)
		var tb textbuf.Buffer
		return &standaloneUnmet{
			step: "new0 reused-TAP-index 0x8847",
			pending: tb.Str("captured MPLS label=").Uint32(decoded.label).Str(" bos=").Bool(decoded.bos).
				Str(" ttl=").Uint32(uint32(decoded.ttl)).Str(", want label=").Uint32(mplsReuseOutLbl).Str(" bos=true").String(),
		}
	}
	l.pass(joined("new0 on reused TAP sw_if_index=", textbuf.StringUint32(oldGoneTapIndex), " forwarded 0x8847 label 400->401 out keep0"))
	return nil
}

func (l *standaloneLab) probeKeepTAPMPLS(step, tag string) error {
	frame, err := buildMPLSFrame(mplsPeerKeepMACBytes, mplsVPPKeepMACBytes, mplsTapLabel, 64, mplsTapSrcIP, mplsTapDstIP, []byte(tag))
	if err != nil {
		return err
	}
	captured, err := l.captureAndSendWireFrame(l.peerA, mplsPeerKeepDev, l.vpp, mplsKeepIface, frame, tag)
	if err != nil {
		return err
	}
	matched, err := matchMPLSFrame(captured, mplsTapLabel, []byte(tag))
	if err != nil {
		return &standaloneUnmet{step: step, pending: err.Error()}
	}
	if !matched {
		decoded, _ := decodeMPLSFrame(captured)
		var tb textbuf.Buffer
		return &standaloneUnmet{
			step: step,
			pending: tb.Str("captured MPLS label=").Uint32(decoded.label).Str(" bos=").Bool(decoded.bos).
				Str(" ttl=").Uint32(uint32(decoded.ttl)).Str(", want label=").Uint32(mplsTapLabel).Str(" bos=true").String(),
		}
	}
	return nil
}

// createHostOnFreedTAPIndex creates host-veth-new on VPP and explicitly asserts
// it received oldGoneTapIndex. Because DeleteInterface removes gone0's LCP pair
// (freeing oldGoneTapIndex) before deleting gone0's loopback (freeing
// oldGonePhyIndex onto the top of VPP's LIFO free pool), a single filler
// loopback consumes oldGonePhyIndex so host-veth-new lands on oldGoneTapIndex.
func (l *standaloneLab) createHostOnFreedTAPIndex(oldGonePhyIndex, oldGoneTapIndex uint32) (string, error) {
	fillerOut, ok := l.vppctl(l.vpp, "create loopback interface")
	if !ok {
		return "", errors.New("create filler loopback for LIFO pool alignment failed: " + strings.TrimSpace(fillerOut))
	}
	fillerName := parseVPPInterface(fillerOut)
	table, ok := l.vppctl(l.vpp, "show interface")
	if !ok {
		return "", errors.New("VPP interface query failed after filler loopback creation")
	}
	fillerIdx, ok := vppInterfaceIndexes(table)[fillerName]
	if !ok {
		return "", errors.New("VPP did not list filler loopback " + fillerName)
	}
	// If VPP already handed oldGoneTapIndex to the filler, delete the filler so
	// oldGoneTapIndex returns to the top of VPP's LIFO pool.
	if fillerIdx == oldGoneTapIndex {
		if err := l.configure(joined("delete loopback interface intfc ", fillerName)); err != nil {
			return "", err
		}
	} else if fillerIdx != oldGonePhyIndex {
		return "", fmt.Errorf("filler loopback %s received unexpected sw_if_index %d (expected %d or %d)",
			fillerName, fillerIdx, oldGonePhyIndex, oldGoneTapIndex)
	}

	newVPP, err := l.createHostInterface(mplsVethNewDev, mplsVPPNewMAC)
	if err != nil {
		return "", err
	}
	afterTable, ok := l.vppctl(l.vpp, "show interface")
	if !ok {
		return "", errors.New("VPP interface query failed after creating " + newVPP)
	}
	if err := verifyReusedTAPIndex(vppInterfaceIndexes(afterTable), newVPP, oldGoneTapIndex); err != nil {
		return "", err
	}
	return newVPP, nil
}
