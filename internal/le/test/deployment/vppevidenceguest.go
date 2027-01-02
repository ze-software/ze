// Design: docs/architecture/testing/interop.md -- a restart of ze beside a VPP in its systemd unit
// Detail: vppevidenceguestjudge.go -- what the capture of such a restart has to show
// Related: vppevidenceipsec_tunnel.go -- the gateway, its ports and its links, which this reuses
// Related: vppevidencememoryreturnjudge.go -- the judges of the tunnel, the SPD and the SAs, which this reuses
// Related: ../qemu/vppunitipsec.go -- the guest that runs all of this
//
// The container of the other scenarios has no systemd, so a VPP there ends with ze at a
// planned restart. The guest of `./le test qemu vpp-unit` has it. That guest runs the same
// gateway on the same networks:
//
//	ipsec-lan           [ ze.service, ze-vpp@ ]   ipsec-wire           ipsec-peer
//	ipsec-lan0 -- tap51               tap52 -- ipsec-wan0 | ipsec-wire0 -- ipsec-wan0
//	                                              bridge, tcpdump       strongSwan
//
// The peer is strongSwan and no second ze: the guest runs the kernel of its distribution,
// and ze installs no Child SA in a kernel without XFRMA_ZE_CAPS.
package testdeployment

import (
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// GuestTunnelPeerNamespace is the network namespace of strongSwan.
	GuestTunnelPeerNamespace = ipsecTunnelNSPeer
	// GuestTunnelWANPort is the Linux end of the WAN port of VPP. VPP makes it as it starts.
	GuestTunnelWANPort = ipsecTunnelWanHostIf
	// GuestTunnelShowCommand is the command of ze whose answer Learn and Back read.
	GuestTunnelShowCommand = ipsecTunnelShowCmd
	// GuestTunnelDoctorCommand, GuestTunnelSPDCommand and GuestTunnelSACommand give the three
	// answers of StateFault, the first one by ze and the others by VPP.
	GuestTunnelDoctorCommand = ipsecTunnelShowDoctorCmd
	GuestTunnelSPDCommand    = ipsecTunnelShowIPsecAllCmd
	GuestTunnelSACommand     = vppShowIPsecSACmd

	// guestPeerBlockPriority is the last place among the outbound policies of the peer.
	guestPeerBlockPriority = "4294967295"
)

// GuestTunnel is the tunnel between the packaged ze and strongSwan in one guest, and the SAs
// it had when it was last read. NOT safe for concurrent use.
type GuestTunnel struct {
	established ipsecTunnelShowSA
}

// GatewayConfig is what the configuration of ze needs on top of its SSH listener. portsFile is
// the path of the file with PortsCLI, which ze reads at each start. `unmatched` is `bypass`, so
// a packet that no rule of VPP stops leaves in the clear.
func (t *GuestTunnel) GatewayConfig(portsFile string) string {
	var tb textbuf.Buffer
	tb.Str(bgpManagedVPPBlockWithPorts(portsFile, "", "vpp { }"))
	tb.Str(bgpInterfaces(
		bgpEntry("ethernet", ipsecTunnelLanVPPIf, bgpUnit("", ipsecTunnelLanVPPAddr+"/24")),
		bgpEntry("ethernet", ipsecTunnelWanVPPIf, bgpUnit("", ipsecTunnelGWAddr+"/24")),
	))
	renderStaticFIBRoutes(&tb, []vppStaticRoute{
		{prefix: ipsecTunnelPeerSubnet, nextHops: []string{ipsecTunnelPeerAddr}},
		{prefix: memoryControlSubnet, nextHops: []string{ipsecTunnelPeerAddr}},
	})
	return tb.Byte('\n').Str(vppIPsecTunnelGWVPN()).String()
}

// PortsCLI is what VPP runs as it starts.
func (t *GuestTunnel) PortsCLI() string { return ipsecTunnelPortsCLI() }

// SwanctlConfig is the connection of the peer for /etc/swanctl/conf.d. The peer never starts
// the tunnel itself, and a new IKE SA of ze replaces the one before it.
func (t *GuestTunnel) SwanctlConfig() string {
	return joined(`connections {
    `, ipsecTunnelRemotePeerName, ` {
        version = 2
        local_addrs = `, ipsecTunnelPeerAddr, `
        remote_addrs = `, ipsecTunnelGWAddr, `
        mobike = no
        unique = replace
        proposals = aes256gcm16-sha256-modp2048
        local {
            auth = psk
            id = `, ipsecTunnelPeerAddr, `
        }
        remote {
            auth = psk
            id = `, ipsecTunnelGWAddr, `
        }
        children {
            lan {
                local_ts = `, ipsecTunnelPeerSubnet, `
                remote_ts = `, ipsecTunnelLanSubnet, `
                esp_proposals = aes256gcm16
                mode = tunnel
                start_action = none
            }
        }
    }
}
secrets {
    ike-vpp-gw {
        secret = "`, ipsecTunnelPSK, `"
    }
}
`)
}

// StrongSwanConfig is for /etc/strongswan.d. Without it bypass-lan exempts the attached
// networks from IPsec, and a route of charon takes the place of the one in FarLinks.
func (t *GuestTunnel) StrongSwanConfig() string {
	const settings = ` {
    install_routes = no
    plugins {
        bypass-lan {
            load = no
        }
    }
}
`
	return joined("charon", settings, "charon-systemd", settings)
}

// FarLinks makes the namespaces, the cable from the bridge to the peer, and the addresses of
// the peer. They need nothing of VPP.
func (t *GuestTunnel) FarLinks() [][]string {
	return append(ipsecTunnelFarLinks(),
		[]string{"ip", "-n", ipsecTunnelNSPeer, ipAddr, ipAdd, memoryControlIP + "/32", ipDev, ipsecTunnelDstHostIf})
}

// PeerBlock drops what the peer would send to the LAN outside the tunnel, for example an answer
// to a clear ping. So each clear packet of a protected network comes from VPP.
func (t *GuestTunnel) PeerBlock() []string {
	return []string{"ip", "-n", ipsecTunnelNSPeer, ipsecTunnelXFRMWord, ipsecTunnelPolicyWord, ipAdd,
		"src", ipsecTunnelPeerSubnet, "dst", ipsecTunnelLanSubnet, "dir", ipsecTunnelDirOut,
		"priority", guestPeerBlockPriority, "action", "block"}
}

// CableLinks plugs in the two ports of VPP, once VPP made them.
func (t *GuestTunnel) CableLinks() [][]string { return ipsecTunnelCableLinks() }

// TunnelPing is count packets of the LAN host through the tunnel, one each gap seconds.
func (t *GuestTunnel) TunnelPing(count int, gap string) []string {
	return memoryPings[0].argv(count, gap)
}

// ControlPing is the same outside the tunnel. VPP sends its packets in the clear on purpose.
func (t *GuestTunnel) ControlPing(count int, gap string) []string {
	control := memoryPing{"the control", ipsecTunnelNSLan, ipsecTunnelLanHostIP, memoryControlIP}
	return control.argv(count, gap)
}

// Capture listens on the cable between VPP and the peer, and writes file.
func (t *GuestTunnel) Capture(file string) []string {
	return []string{"ip", ipNetns, fwWaitIPExec, ipsecTunnelNSWire, tcpdumpProgram, "--immediate-mode",
		"-i", ipsecTunnelWanHostIf, "-n", "-U", "-Z", "root", "-w", file}
}

// ReadCapture prints file as WireFault reads it, with the time of each packet.
func (t *GuestTunnel) ReadCapture(file string) []string {
	return []string{tcpdumpProgram, "-n", "-tt", "-r", file}
}

// Learn reads the SAs of a tunnel that is up, from the answer of GuestTunnelShowCommand.
func (t *GuestTunnel) Learn(answer string) (fault string) {
	t.established = ipsecTunnelShowSA{}
	return t.Back(answer)
}

// Back reads the SAs of a tunnel that came back. Both MUST be others than the ones that were
// read last.
func (t *GuestTunnel) Back(answer string) (fault string) {
	now, fault := tunnelBackFault(t.established, []byte(answer))
	if fault == "" {
		t.established = now
	}
	return fault
}

// BurstFault judges the output of a ping of count packets.
func (t *GuestTunnel) BurstFault(output string, count int) string {
	received, err := parsePingReceivedCount(output)
	if err != nil {
		return err.Error()
	}
	if received != count {
		var tb textbuf.Buffer
		return tb.Int(int64(received)).Str(" of ").Int(int64(count)).Str(" packets through the tunnel were answered").String()
	}
	return ""
}

// StateFault judges what ze and VPP hold once the tunnel is back: no conflict that ze reports,
// one SPD, bound to the WAN port alone, and the two SAs of the tunnel and no other.
func (t *GuestTunnel) StateFault(doctor, spd, sas string) string {
	return firstFault(noSPDConflictFault(doctor), oneSPDFault(spd), tunnelSAsOnlyFault(sas, &t.established))
}

func firstFault(faults ...string) string {
	if at := slices.IndexFunc(faults, func(fault string) bool { return fault != "" }); at >= 0 {
		return faults[at]
	}
	return ""
}
