// Design: docs/architecture/testing/interop.md -- real VPP RSVP-TE transit swap proof
// Overview: vppifacestandalone.go -- standalone veth/AF_PACKET VPP lab
// Related: vppifacersvpte_wire.go -- RSVP/MPLS wire encoders, decoders, and VPP swap matchers
// Related: vppevidencempls.go -- vppMPLSInterfaceEnabled, labelHasEntry, queryMPLSForwarding
// Related: vppifacempls.go -- buildMPLSFrame

package testdeployment

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	rsvpteConfigFile = "rsvpte-transit-swap.conf"

	rsvpteVethUp    = "veth-up"
	rsvpteVethDn    = "veth-dn"
	rsvptePeerUpDev = "peer-up0"
	rsvptePeerDnDev = "peer-dn0"

	rsvpteVPPUpMAC  = "02:fe:00:00:91:01"
	rsvptePeerUpMAC = "02:fe:00:00:91:02"
	rsvpteVPPDnMAC  = "02:fe:00:00:92:01"
	rsvptePeerDnMAC = "02:fe:00:00:92:02"

	rsvpteUpIface = "up0"
	rsvpteDnIface = "dn0"

	rsvpteUpAddr     = "10.91.1.1/24"
	rsvptePeerUpAddr = "10.91.1.2/24"
	rsvpteDnAddr     = "10.91.2.1/24"
	rsvptePeerDnAddr = "10.91.2.2/24"

	rsvpteRouterID     = "10.91.1.1"
	rsvptePeerUpIP     = "10.91.1.2"
	rsvptePeerDnIP     = "10.91.2.2"
	rsvpteDnLocalIP    = "10.91.2.1"
	rsvpteEgressPrefix = "10.91.9.1/32"

	rsvpteTunnelID        uint16 = 1
	rsvpteLSPID           uint16 = 1
	rsvpteDownstreamLabel uint32 = 5000
	rsvpteInnerLabel      uint32 = 9000
	rsvpteOuterTTL        uint8  = 64
	rsvpteInnerTTL        uint8  = 32
	rsvpteRefreshMS       uint32 = 30000
	rsvpteNegativeWait           = 2 * vppQueryWait / 15

	rsvpWireVersion               uint8  = 1
	rsvpWireIPProto               uint8  = 46
	rsvpWireMsgPath               uint8  = 1
	rsvpWireMsgResv               uint8  = 2
	rsvpWireMsgPathTear           uint8  = 5
	rsvpWireHdrLen                       = 8
	rsvpObjHdrLen                        = 4
	rsvpClassSession              uint8  = 1
	rsvpClassHop                  uint8  = 3
	rsvpClassTimeValues           uint8  = 5
	rsvpClassStyle                uint8  = 8
	rsvpClassFlowSpec             uint8  = 9
	rsvpClassFilterSpec           uint8  = 10
	rsvpClassSenderTmpl           uint8  = 11
	rsvpClassSenderTSpec          uint8  = 12
	rsvpClassLabel                uint8  = 16
	rsvpClassLabelRequest         uint8  = 19
	rsvpClassERO                  uint8  = 20
	rsvpStyleFF                   uint32 = 10
	rsvpServiceGeneral            uint8  = 1
	rsvpServiceCtrlLoad           uint8  = 5
	rsvpETHL3PIDIPv4              uint16 = 0x0800
	rsvpLabelsPrefix                     = "labels:[["
	rsvpteUnexpectedSessionPrefix        = "unexpected SESSION "
	rsvpteSysctlCmd                      = "sysctl"
	rsvpteStepUpstreamRESVLabel          = "upstream RESV label"
)

var (
	rsvpteVPPUpMACBytes  = [6]byte{0x02, 0xfe, 0x00, 0x00, 0x91, 0x01}
	rsvptePeerUpMACBytes = [6]byte{0x02, 0xfe, 0x00, 0x00, 0x91, 0x02}
	rsvpteVPPDnMACBytes  = [6]byte{0x02, 0xfe, 0x00, 0x00, 0x92, 0x01}
	rsvptePeerDnMACBytes = [6]byte{0x02, 0xfe, 0x00, 0x00, 0x92, 0x02}
	rsvpteUpLocalBytes   = [4]byte{10, 91, 1, 1}
	rsvptePeerUpIPBytes  = [4]byte{10, 91, 1, 2}
	rsvpteDnLocalBytes   = [4]byte{10, 91, 2, 1}
	rsvptePeerDnIPBytes  = [4]byte{10, 91, 2, 2}
	rsvpteEgressIPBytes  = [4]byte{10, 91, 9, 1}
)

// mplsStackEntry holds one 4-octet MPLS label stack entry (RFC 3032 Section 2.1).
type mplsStackEntry struct {
	label uint32
	tc    uint8
	bos   bool
	ttl   uint8
}

// decodedRSVPWire holds the parsed Ethernet, IPv4, and RSVP fields of a wire
// RSVP frame captured over AF_PACKET.
type decodedRSVPWire struct {
	srcIP          netip.Addr
	dstIP          netip.Addr
	ipTTL          uint8
	hasRouterAlert bool
	msgType        uint8
	rsvpTTL        uint8
	hasSession     bool
	tunnelEndpoint netip.Addr
	tunnelID       uint16
	extTunnelID    uint32
	hasHop         bool
	hopNextHop     netip.Addr
	hopLIH         uint32
	hasSender      bool
	senderAddr     netip.Addr
	lspID          uint16
	hasLabel       bool
	label          uint32
}

func rsvpteTransitSwapConfig(login string) string {
	var text textbuf.Buffer
	return text.Str(vppManagedBlock(standalonePortsCLI, true, true, true)).Str(`interface {
    backend vpp;
    ethernet `).Str(rsvpteUpIface).Str(` {
        os-name host-`).Str(rsvpteVethUp).Str(`;
        unit default {
            ipv4 { address [ `).Str(rsvpteUpAddr).Str(` ]; }
            mpls { enabled true; }
        }
    }
    ethernet `).Str(rsvpteDnIface).Str(` {
        os-name host-`).Str(rsvpteVethDn).Str(`;
        unit default {
            ipv4 { address [ `).Str(rsvpteDnAddr).Str(` ]; }
            mpls { enabled true; }
        }
    }
}
rsvp-te {
    router-id `).Str(rsvpteRouterID).Str(`;
    refresh-period 2;
    interface `).Str(rsvpteUpIface).Str(` {
        address `).Str(rsvpteUpAddr).Str(`;
        max-bandwidth 1000000000;
        max-reservable-bandwidth 1000000000;
    }
    interface `).Str(rsvpteDnIface).Str(` {
        address `).Str(rsvpteDnAddr).Str(`;
        max-bandwidth 1000000000;
        max-reservable-bandwidth 1000000000;
    }
}
`).Str(login).String()
}

// proveRSVPTESwap proves AC-4 end-to-end on real VPP v26.06:
//  1. peerA sends Router Alert PATH -> Ze relays PATH out dn0 to peerB.
//  2. peerB sends RESV (label 5000) -> Ze installs L_in:eos and L_in:neos
//     swapping to 5000 via 10.91.2.2 in VPP MPLS table 0 and ze show mpls
//     forwarding, and sends upstream RESV carrying L_in to peerA.
//  3. VPP swaps EOS=1 frame [L_in, TTL=64] -> [5000, TTL=63] and two-label
//     EOS=0 frame [L_in(64), 9000(32)] -> [5000(63), 9000(32)].
//  4. VPP drops unprogrammed [L_in+1, S=1, TTL=64].
//  5. Router Alert PathTear from peerA relays to peerB, removes both VPP
//     MPLS entries and ze show mpls forwarding entry, and drops [L_in, S=1, TTL=64].
func (l *standaloneLab) proveRSVPTESwap() error {
	if err := l.setupRSVPTELabTopology(); err != nil {
		return err
	}
	login, err := l.vppShowLogin(l.vpp)
	if err != nil {
		return err
	}
	configDir := filepath.Join(zeRunDir, rsvpteConfigFile)
	sshAddrPath := filepath.Join(configDir, "ssh.addr")
	if err := l.startZeWithEnv(rsvpteConfigFile, rsvpteTransitSwapConfig(login),
		interoplab.EnvironmentVariable{Name: vppSSHEphemeralEnv, Value: sshAddrPath},
		interoplab.EnvironmentVariable{Name: "ZE_LOG_RSVP_TE", Value: zeLogDebug},
		interoplab.EnvironmentVariable{Name: "ZE_LOG_FIB_VPP", Value: zeLogDebug},
	); err != nil {
		return err
	}

	upVPP := "host-" + rsvpteVethUp
	dnVPP := "host-" + rsvpteVethDn
	if err := l.awaitRSVPTELinksReady(upVPP, dnVPP); err != nil {
		return err
	}
	host, port, err := l.awaitContainerAddress(l.vpp, sshAddrPath)
	if err != nil {
		return err
	}
	if err := l.configureRSVPTELinuxAndVPPNeighbors(upVPP, dnVPP); err != nil {
		return err
	}

	lIn, err := l.proveRSVPTESignalingSetup()
	if err != nil {
		return err
	}
	if err := l.proveRSVPTESwapTables(lIn, host, port, configDir); err != nil {
		return err
	}
	if err := l.proveRSVPTESwapForwarding(lIn); err != nil {
		return err
	}
	return l.proveRSVPTETeardown(lIn, host, port, configDir)
}

func (l *standaloneLab) setupRSVPTELabTopology() error {
	if err := l.createVethToPeer(rsvpteVethUp, rsvptePeerUpDev, l.peerA); err != nil {
		return err
	}
	if err := l.createVethToPeer(rsvpteVethDn, rsvptePeerDnDev, l.peerB); err != nil {
		return err
	}
	if err := l.configurePeerLink(l.peerA, rsvptePeerUpDev, rsvptePeerUpMAC, rsvptePeerUpAddr, rsvpteRouterID, rsvpteVPPUpMAC); err != nil {
		return err
	}
	if err := l.configurePeerLink(l.peerB, rsvptePeerDnDev, rsvptePeerDnMAC, rsvptePeerDnAddr, rsvpteDnLocalIP, rsvpteVPPDnMAC); err != nil {
		return err
	}
	return l.writePortsCLI(
		joined("create host-interface name ", rsvpteVethUp, " hw-addr ", rsvpteVPPUpMAC),
		joined("set interface state host-", rsvpteVethUp, " up"),
		joined("create host-interface name ", rsvpteVethDn, " hw-addr ", rsvpteVPPDnMAC),
		joined("set interface state host-", rsvpteVethDn, " up"),
	)
}

func (l *standaloneLab) configurePeerLink(container, dev, localMAC, localAddr, peerIP, peerMAC string) error {
	for _, argv := range [][]string{
		{"ip", ipLink, ipSet, ipDev, dev, "down"},
		{"ip", ipLink, ipSet, ipDev, dev, "address", localMAC},
		{"ip", ipLink, ipSet, ipDev, dev, "up"},
		{"ip", ipAddr, fwWaitIPReplace, localAddr, ipDev, dev},
		{"ip", fwWaitIPNeigh, fwWaitIPReplace, peerIP, fwWaitIPLladdr, peerMAC, ipDev, dev, fwWaitIPNud, fwWaitIPPerm},
	} {
		if err := l.run(container, argv...); err != nil {
			return err
		}
	}
	return nil
}

func (l *standaloneLab) awaitRSVPTELinksReady(upVPP, dnVPP string) error {
	return l.awaitCondition("initial up0 and dn0 LCP + MPLS", func() (string, error) {
		view, err := l.readDeleteView(l.vpp)
		if err != nil {
			return "", err
		}
		// refuse-by-default: guards awaitCondition -- pending string causes retry until deadline
		if _, ok := view.pairs[rsvpteUpIface]; !ok {
			return "VPP has no LCP pair for up0", nil
		}
		// refuse-by-default: guards awaitCondition -- pending string causes retry until deadline
		if _, ok := view.pairs[rsvpteDnIface]; !ok {
			return "VPP has no LCP pair for dn0", nil
		}
		if !slices.Contains(view.addrs[upVPP], rsvpteUpAddr) {
			return joined("VPP has no address ", rsvpteUpAddr, " on ", upVPP), nil
		}
		if !slices.Contains(view.addrs[dnVPP], rsvpteDnAddr) {
			return joined("VPP has no address ", rsvpteDnAddr, " on ", dnVPP), nil
		}
		mplsText, mplsOK := l.vppctl(l.vpp, "show mpls interface")
		if !mplsOK {
			return "", errors.New("VPP show mpls interface failed")
		}
		if !vppMPLSInterfaceEnabled(mplsText, upVPP) {
			return joined("VPP MPLS not yet enabled on ", upVPP), nil
		}
		if !vppMPLSInterfaceEnabled(mplsText, dnVPP) {
			return joined("VPP MPLS not yet enabled on ", dnVPP), nil
		}
		for _, tap := range []struct{ dev, addr string }{
			{rsvpteUpIface, rsvpteUpAddr},
			{rsvpteDnIface, rsvpteDnAddr},
		} {
			linkOut, linkOK := l.containerText(l.vpp, "ip", ipLink, ipShow, ipDev, tap.dev)
			// refuse-by-default: guards awaitCondition -- pending string causes retry until deadline
			if !linkOK {
				return joined("Linux LCP TAP ", tap.dev, " not ready: ", strings.TrimSpace(linkOut)), nil
			}
			if !strings.Contains(linkOut, "UP") {
				return joined("Linux LCP TAP ", tap.dev, " not UP: ", strings.TrimSpace(linkOut)), nil
			}
			addrOut, addrOK := l.containerText(l.vpp, "ip", ipAddr, ipShow, ipDev, tap.dev)
			// refuse-by-default: guards awaitCondition -- pending string causes retry until deadline
			if !addrOK {
				return joined("Linux LCP TAP ", tap.dev, " address check failed: ", strings.TrimSpace(addrOut)), nil
			}
			if !strings.Contains(addrOut, tap.addr) {
				return joined("Linux LCP TAP ", tap.dev, " missing ", tap.addr, ": ", strings.TrimSpace(addrOut)), nil
			}
		}
		rawOut, rawOK := l.containerText(l.vpp, "cat", "/proc/net/raw")
		// refuse-by-default: guards awaitCondition -- pending string causes retry until deadline
		if !rawOK {
			return joined("read /proc/net/raw failed: ", strings.TrimSpace(rawOut)), nil
		}
		if strings.Count(rawOut, ":002E ") < 2 {
			return joined("rsvp-te protocol-46 raw sockets not yet bound (<2 :002E entries): ", strings.TrimSpace(rawOut)), nil
		}
		return "", nil
	})
}

func (l *standaloneLab) configureRSVPTELinuxAndVPPNeighbors(upVPP, dnVPP string) error {
	if err := l.configure(
		joined("set ip neighbor ", upVPP, " ", rsvptePeerUpIP, " ", rsvptePeerUpMAC, " static"),
		joined("set ip neighbor ", dnVPP, " ", rsvptePeerDnIP, " ", rsvptePeerDnMAC, " static"),
	); err != nil {
		return err
	}
	for _, argv := range [][]string{
		{rsvpteSysctlCmd, "-w", "net.ipv4.ip_forward=1"},
		{rsvpteSysctlCmd, "-w", "net.ipv4.conf.all.rp_filter=0"},
		{rsvpteSysctlCmd, "-w", "net.ipv4.conf." + rsvpteUpIface + ".rp_filter=0"},
		{rsvpteSysctlCmd, "-w", "net.ipv4.conf." + rsvpteDnIface + ".rp_filter=0"},
		{"ip", fwWaitIPRoute, fwWaitIPReplace, rsvpteEgressPrefix, fwWaitIPVia, rsvptePeerDnIP, ipDev, rsvpteDnIface},
		{"ip", fwWaitIPNeigh, fwWaitIPReplace, rsvptePeerUpIP, fwWaitIPLladdr, rsvptePeerUpMAC, ipDev, rsvpteUpIface, fwWaitIPNud, fwWaitIPPerm},
		{"ip", fwWaitIPNeigh, fwWaitIPReplace, rsvptePeerDnIP, fwWaitIPLladdr, rsvptePeerDnMAC, ipDev, rsvpteDnIface, fwWaitIPNud, fwWaitIPPerm},
	} {
		if err := l.run(l.vpp, argv...); err != nil {
			return err
		}
	}
	return nil
}

func (l *standaloneLab) rsvpteWireFailureDiag(step string, err error) error {
	var tb textbuf.Buffer
	tb.Str("VPP/Linux wire failure diagnostics for ").Str(step).Str(":\n")
	for _, cmd := range []string{"show trace max 20", "show errors", joined(ipShow, " interface"), joined(ipShow, " lcp"), "show ip fib 10.91.9.1/32"} {
		out, ok := l.vppctl(l.vpp, cmd)
		tb.Str("--- vppctl ").Str(cmd).Str(" (ok=").Bool(ok).Str(") ---\n").Str(strings.TrimSpace(out)).Byte('\n')
	}
	for _, argv := range [][]string{
		{"ip", "-s", ipLink, ipShow, ipDev, rsvpteUpIface},
		{"ip", "-s", ipLink, ipShow, ipDev, rsvpteDnIface},
		{"ip", fwWaitIPRoute, ipShow},
		{"ip", fwWaitIPNeigh, ipShow},
		{"head", "-n", "200", "/proc/net/raw", "/proc/net/snmp", "/proc/net/netstat"},
		{rsvpteSysctlCmd, "net.ipv4.ip_forward", "net.ipv4.conf.all.rp_filter",
			"net.ipv4.conf." + rsvpteUpIface + ".rp_filter",
			"net.ipv4.conf." + rsvpteUpIface + ".forwarding",
			"net.ipv4.conf." + rsvpteDnIface + ".forwarding"},
	} {
		out, ok := l.containerText(l.vpp, argv...)
		tb.Str("--- ").Str(strings.Join(argv, " ")).Str(" (ok=").Bool(ok).Str(") ---\n").Str(strings.TrimSpace(out)).Byte('\n')
	}
	peerOut, peerOK := l.containerText(l.peerB, "ip", "-s", ipLink, ipShow, ipDev, rsvptePeerDnDev)
	tb.Str("--- peerB ip -s link show dev ").Str(rsvptePeerDnDev).Str(" (ok=").Bool(peerOK).Str(") ---\n").Str(strings.TrimSpace(peerOut)).Byte('\n')
	diag := tb.String()
	l.note(diag)
	if unmet, ok := errors.AsType[*standaloneUnmet](err); ok {
		unmet.pending = joined(unmet.pending, "\n", diag)
		return unmet
	}
	return errors.New(joined(err.Error(), "\n", diag))
}

func (l *standaloneLab) proveRSVPTESignalingSetup() (uint32, error) {
	pathFrame, err := buildRSVPPathFrame()
	if err != nil {
		return 0, err
	}
	l.vppctl(l.vpp, "clear trace")
	l.vppctl(l.vpp, "trace add af-packet-input 10")
	l.vppctl(l.vpp, "trace add virtio-input 20")
	relayedPath, err := l.captureAndSendRSVPFrame(l.peerB, rsvptePeerDnDev, l.peerA, rsvptePeerUpDev, pathFrame, rsvpWireMsgPath)
	if err != nil {
		return 0, l.rsvpteWireFailureDiag("relayed PATH", err)
	}
	decodedPath, err := decodeRSVPWireFrame(relayedPath)
	if err != nil {
		return 0, &standaloneUnmet{step: "relayed PATH decode", pending: err.Error()}
	}
	if problem := verifyRelayedRSVPMessage(decodedPath, rsvpWireMsgPath, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, rsvpteDnLocalBytes); problem != "" {
		return 0, &standaloneUnmet{step: "relayed PATH validation", pending: problem}
	}
	l.pass("peerB captured relayed RFC 3209 PATH from Ze (RSVP_HOP=10.91.2.1)")

	resvFrame, err := buildRSVPResvFrame(rsvpteDownstreamLabel)
	if err != nil {
		return 0, err
	}
	upstreamResv, err := l.captureAndSendRSVPFrame(l.peerA, rsvptePeerUpDev, l.peerB, rsvptePeerDnDev, resvFrame, rsvpWireMsgResv)
	if err != nil {
		return 0, l.rsvpteWireFailureDiag("upstream RESV", err)
	}
	decodedResv, err := decodeRSVPWireFrame(upstreamResv)
	if err != nil {
		return 0, &standaloneUnmet{step: "upstream RESV decode", pending: err.Error()}
	}
	if problem := verifyRelayedRSVPMessage(decodedResv, rsvpWireMsgResv, rsvpteUpLocalBytes, rsvptePeerUpIPBytes, rsvpteUpLocalBytes); problem != "" {
		return 0, &standaloneUnmet{step: "upstream RESV validation", pending: problem}
	}
	if !decodedResv.hasLabel {
		return 0, &standaloneUnmet{step: rsvpteStepUpstreamRESVLabel, pending: "upstream RESV carried no LABEL object"}
	}
	if decodedResv.label < mplsLabelMin {
		return 0, &standaloneUnmet{
			step:    rsvpteStepUpstreamRESVLabel,
			pending: joined("upstream RESV allocated reserved label ", textbuf.StringUint32(decodedResv.label)),
		}
	}
	if decodedResv.label > mplsLabelMax {
		return 0, &standaloneUnmet{
			step:    rsvpteStepUpstreamRESVLabel,
			pending: joined("upstream RESV allocated out-of-range label ", textbuf.StringUint32(decodedResv.label)),
		}
	}
	l.pass(joined("peerA captured upstream RESV with transit label L_in=", textbuf.StringUint32(decodedResv.label)))
	return decodedResv.label, nil
}

func (l *standaloneLab) proveRSVPTESwapTables(lIn uint32, host, port, configDir string) error {
	var lastFIB string
	if err := l.awaitCondition("VPP MPLS table 0 swap entry", func() (string, error) {
		out, ok := l.vppctl(l.vpp, vppMPLSFIBQuery)
		if !ok {
			return "", errors.New("VPP show mpls fib table 0 failed")
		}
		lastFIB = out
		if !vppMPLSFIBHasSwap(out, lIn, rsvpteDownstreamLabel, rsvptePeerDnIP) {
			return joined("VPP MPLS table 0 missing eos+neos swap ", textbuf.StringUint32(lIn),
				" -> [5000] via ", rsvptePeerDnIP, ":\n", strings.Join(tailLines(lastFIB), "\n")), nil
		}
		return "", nil
	}); err != nil {
		return err
	}

	entries, rawForwarding, err := l.queryMPLSForwarding(l.vpp, host, port, configDir)
	if err != nil {
		return err
	}
	if !mplsForwardingListsSwap(entries, lIn, rsvpteDownstreamLabel, rsvptePeerDnIP) {
		return &standaloneUnmet{
			step: "ze show mpls forwarding swap",
			pending: joined("missing swap ", textbuf.StringUint32(lIn), " -> [5000] via ", rsvptePeerDnIP,
				" in: ", rawForwarding),
		}
	}
	l.pass(joined("VPP MPLS table 0 (eos+neos) and ze show mpls forwarding hold swap ",
		textbuf.StringUint32(lIn), " -> [5000] via ", rsvptePeerDnIP))
	return nil
}

func (l *standaloneLab) proveRSVPTESwapForwarding(lIn uint32) error {
	eos1Tag := []byte("ze-rsvpte-eos1")
	eos1Frame, err := buildMPLSFrame(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, lIn, rsvpteOuterTTL,
		rsvptePeerUpIPBytes, rsvpteEgressIPBytes, eos1Tag)
	if err != nil {
		return err
	}
	capturedEOS1, err := l.captureAndSendWireFrame(l.peerB, rsvptePeerDnDev, l.peerA, rsvptePeerUpDev, eos1Frame, string(eos1Tag))
	if err != nil {
		return err
	}
	stackEOS1, payloadEOS1, err := decodeMPLSStack(capturedEOS1)
	if err != nil {
		return &standaloneUnmet{step: "EOS=1 swap decode", pending: err.Error()}
	}
	if !singleSwapMatches(stackEOS1, payloadEOS1, rsvpteDownstreamLabel, rsvpteOuterTTL-1, eos1Tag) {
		return &standaloneUnmet{
			step:    "EOS=1 swap assertion",
			pending: formatStackMismatch(stackEOS1, rsvpteDownstreamLabel, rsvpteOuterTTL-1, 0, 0),
		}
	}
	l.pass(joined("VPP swapped EOS=1 frame ", textbuf.StringUint32(lIn), "->5000 with TTL 64->63"))

	eos0Tag := []byte("ze-rsvpte-eos0")
	eos0Frame, err := buildMPLSStackFrame(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, []mplsStackEntry{
		{label: lIn, bos: false, ttl: rsvpteOuterTTL},
		{label: rsvpteInnerLabel, bos: true, ttl: rsvpteInnerTTL},
	}, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, eos0Tag)
	if err != nil {
		return err
	}
	capturedEOS0, err := l.captureAndSendWireFrame(l.peerB, rsvptePeerDnDev, l.peerA, rsvptePeerUpDev, eos0Frame, string(eos0Tag))
	if err != nil {
		return err
	}
	stackEOS0, payloadEOS0, err := decodeMPLSStack(capturedEOS0)
	if err != nil {
		return &standaloneUnmet{step: "EOS=0 two-label swap decode", pending: err.Error()}
	}
	if !twoLabelSwapMatches(stackEOS0, payloadEOS0, rsvpteDownstreamLabel, rsvpteOuterTTL-1, rsvpteInnerLabel, rsvpteInnerTTL, eos0Tag) {
		return &standaloneUnmet{
			step:    "EOS=0 two-label swap assertion",
			pending: formatStackMismatch(stackEOS0, rsvpteDownstreamLabel, rsvpteOuterTTL-1, rsvpteInnerLabel, rsvpteInnerTTL),
		}
	}
	l.pass(joined("VPP swapped EOS=0 two-label frame [", textbuf.StringUint32(lIn), "(64),9000(32)]->[5000(63),9000(32)]"))

	unprogTag := []byte("ze-rsvpte-unprog")
	unprogFrame, err := buildMPLSFrame(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, lIn+1, rsvpteOuterTTL,
		rsvptePeerUpIPBytes, rsvpteEgressIPBytes, unprogTag)
	if err != nil {
		return err
	}
	if err := l.assertNoWireFrame("drop unprogrammed label", l.peerB, rsvptePeerDnDev, l.peerA, rsvptePeerUpDev,
		unprogFrame, string(unprogTag), rsvpteNegativeWait); err != nil {
		return err
	}
	l.pass(joined("VPP dropped unprogrammed label ", textbuf.StringUint32(lIn+1)))
	return nil
}

func singleSwapMatches(stack []mplsStackEntry, payload []byte, wantLabel uint32, wantTTL uint8, tag []byte) bool {
	if len(stack) != 1 {
		return false
	}
	if stack[0].label != wantLabel {
		return false
	}
	if !stack[0].bos {
		return false
	}
	if stack[0].ttl != wantTTL {
		return false
	}
	return bytes.Contains(payload, tag)
}

func twoLabelSwapMatches(stack []mplsStackEntry, payload []byte, wantOuter uint32, wantOuterTTL uint8, wantInner uint32, wantInnerTTL uint8, tag []byte) bool {
	if len(stack) != 2 {
		return false
	}
	if stack[0].label != wantOuter {
		return false
	}
	if stack[0].bos {
		return false
	}
	if stack[0].ttl != wantOuterTTL {
		return false
	}
	if stack[1].label != wantInner {
		return false
	}
	if !stack[1].bos {
		return false
	}
	if stack[1].ttl != wantInnerTTL {
		return false
	}
	return bytes.Contains(payload, tag)
}

func formatStackMismatch(got []mplsStackEntry, wantOuter uint32, wantOuterTTL uint8, wantInner uint32, wantInnerTTL uint8) string {
	var tb textbuf.Buffer
	tb.Str("captured stack [")
	for i, entry := range got {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Uint32(entry.label).Str("(bos=").Bool(entry.bos).Str(",ttl=").Uint32(uint32(entry.ttl)).Byte(')')
	}
	tb.Str("], want [").Uint32(wantOuter).Str("(ttl=").Uint32(uint32(wantOuterTTL)).Byte(')')
	if wantInner != 0 {
		tb.Str(", ").Uint32(wantInner).Str("(ttl=").Uint32(uint32(wantInnerTTL)).Byte(')')
	}
	return tb.Byte(']').String()
}

func (l *standaloneLab) proveRSVPTETeardown(lIn uint32, host, port, configDir string) error {
	tearFrame, err := buildRSVPPathTearFrame()
	if err != nil {
		return err
	}
	relayedTear, err := l.captureAndSendRSVPFrame(l.peerB, rsvptePeerDnDev, l.peerA, rsvptePeerUpDev, tearFrame, rsvpWireMsgPathTear)
	if err != nil {
		return err
	}
	decodedTear, err := decodeRSVPWireFrame(relayedTear)
	if err != nil {
		return &standaloneUnmet{step: "relayed PathTear decode", pending: err.Error()}
	}
	if problem := verifyRelayedRSVPMessage(decodedTear, rsvpWireMsgPathTear, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, rsvpteDnLocalBytes); problem != "" {
		return &standaloneUnmet{step: "relayed PathTear validation", pending: problem}
	}
	l.pass("peerB captured relayed RFC 3209 PathTear from Ze")

	if err := l.awaitCondition("VPP MPLS table 0 PathTear removal", func() (string, error) {
		out, ok := l.vppctl(l.vpp, vppMPLSFIBQuery)
		if !ok {
			return "", errors.New("VPP show mpls fib table 0 failed during PathTear poll")
		}
		if labelHasEntry(out, lIn) {
			return joined("VPP MPLS table 0 still holds label ", textbuf.StringUint32(lIn)), nil
		}
		return "", nil
	}); err != nil {
		return err
	}

	if err := l.awaitCondition("ze show mpls forwarding PathTear removal", func() (string, error) {
		entries, raw, err := l.queryMPLSForwarding(l.vpp, host, port, configDir)
		if err != nil {
			return "", err
		}
		if mplsForwardingListsLabel(entries, lIn) {
			return joined("ze show mpls forwarding still lists label ", textbuf.StringUint32(lIn), ": ", raw), nil
		}
		return "", nil
	}); err != nil {
		return err
	}

	postTag := []byte("ze-rsvpte-post-tear")
	postFrame, err := buildMPLSFrame(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, lIn, rsvpteOuterTTL,
		rsvptePeerUpIPBytes, rsvpteEgressIPBytes, postTag)
	if err != nil {
		return err
	}
	if err := l.assertNoWireFrame("drop post-PathTear label", l.peerB, rsvptePeerDnDev, l.peerA, rsvptePeerUpDev,
		postFrame, string(postTag), rsvpteNegativeWait); err != nil {
		return err
	}
	l.pass(joined("PathTear withdrew VPP MPLS table 0 and ze show mpls forwarding for L_in=", textbuf.StringUint32(lIn), " and dropped post-tear frames"))
	return nil
}

func verifyRelayedRSVPMessage(msg decodedRSVPWire, wantType uint8, wantSrc, wantDst, wantHop [4]byte) string {
	var tb textbuf.Buffer
	if msg.msgType != wantType {
		return tb.Str("RSVP msgType=").Uint32(uint32(msg.msgType)).Str(", want ").Uint32(uint32(wantType)).String()
	}
	if wantType != rsvpWireMsgResv && !msg.hasRouterAlert {
		return "IPv4 Router Alert option missing on relayed PATH/PathTear"
	}
	if msg.srcIP != netip.AddrFrom4(wantSrc) {
		return tb.Str("IPv4 src=").Str(msg.srcIP.String()).Str(", want ").Str(netip.AddrFrom4(wantSrc).String()).String()
	}
	if msg.dstIP != netip.AddrFrom4(wantDst) {
		return tb.Str("IPv4 dst=").Str(msg.dstIP.String()).Str(", want ").Str(netip.AddrFrom4(wantDst).String()).String()
	}
	if !msg.hasSession {
		return "RSVP SESSION object missing"
	}
	if msg.tunnelEndpoint != netip.AddrFrom4(rsvpteEgressIPBytes) {
		return tb.Str(rsvpteUnexpectedSessionPrefix).Str(msg.tunnelEndpoint.String()).Str(" tunnel-id=").Uint32(uint32(msg.tunnelID)).String()
	}
	if msg.tunnelID != rsvpteTunnelID {
		return tb.Str(rsvpteUnexpectedSessionPrefix).Str(msg.tunnelEndpoint.String()).Str(" tunnel-id=").Uint32(uint32(msg.tunnelID)).String()
	}
	if msg.extTunnelID != binary.BigEndian.Uint32(rsvptePeerUpIPBytes[:]) {
		return tb.Str(rsvpteUnexpectedSessionPrefix).Str(msg.tunnelEndpoint.String()).Str(" tunnel-id=").Uint32(uint32(msg.tunnelID)).String()
	}
	if !msg.hasHop {
		return "RSVP_HOP object missing"
	}
	if msg.hopNextHop != netip.AddrFrom4(wantHop) {
		return tb.Str("RSVP_HOP=").Str(msg.hopNextHop.String()).Str(", want ").Str(netip.AddrFrom4(wantHop).String()).String()
	}
	if !msg.hasSender {
		return "SENDER_TEMPLATE/FILTER_SPEC object missing"
	}
	if msg.senderAddr != netip.AddrFrom4(rsvptePeerUpIPBytes) {
		return tb.Str("unexpected sender ").Str(msg.senderAddr.String()).Str(" lsp-id=").Uint32(uint32(msg.lspID)).String()
	}
	if msg.lspID != rsvpteLSPID {
		return tb.Str("unexpected sender ").Str(msg.senderAddr.String()).Str(" lsp-id=").Uint32(uint32(msg.lspID)).String()
	}
	return ""
}
