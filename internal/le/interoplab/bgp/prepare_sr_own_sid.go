// Design: docs/architecture/testing/interop.md -- labelled traffic to Ze's own Prefix-SID.
// Related: register_ospf_sr.go -- the ospf-sr-frr registration.
// Related: check_ospfv3_sr_freertr.go -- the OSPFv3 scenario that reads the capture.
// Related: check_extras.go -- the ospf-sr-frr operations that read it.
// Related: prepare_ze_sysctls.go -- the MPLS label space, which needs no run-time write.
package bgp

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	ospfSRScenario = "ospf-sr-frr"

	// ospfSROwnPrefix is Ze's loopback and the prefix of its no-PHP Prefix-SID, index
	// 201, and ospfSROwnLabel the label that SID asks for: Ze's SRGB base 16000 plus 201.
	// Both are as the scenario's ze.conf has them.
	ospfSROwnPrefix = "10.255.255.2/32"
	ospfSROwnHost   = "10.255.255.2"
	ospfSROwnLabel  = "16201"

	// srOwnSIDCapture is the text tcpdump writes in Ze's container, one line per packet.
	srOwnSIDCapture = "/tmp/ze-sr-own-sid.txt"
)

// srOwnSIDSetup is what Ze's container needs before a peer can send it a labelled packet.
type srOwnSIDSetup struct {
	// address is the `ip` command line that puts the Prefix-SID's prefix on lo.
	address string
	// filter is the tcpdump expression for the packets the checker judges.
	filter string
}

// prepareZeOwnSID puts the Prefix-SID's prefix on Ze's loopback, lets eth0 take labelled
// packets, and captures them. The kernel drops every labelled packet on an interface whose
// net.mpls.conf.<interface>.input is unset. An operator sets it with the interface's `mpls`
// block, and these scenarios leave eth0 to Docker. eth0 does not exist when Docker applies
// `--sysctl`, so the container writes the value itself and takes the lab's sysctl grant.
// The core start wrapper runs a Prestart under sh -e, so a refused address or sysctl stops
// the container instead of becoming a missing packet.
func prepareZeOwnSID(peers []interoplab.PeerConfig, scenario string, setup srOwnSIDSetup) ([]interoplab.PeerConfig, error) {
	at := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })
	if at < 0 {
		return peers, errors.New(scenario + " starts no ze peer to carry its Prefix-SID prefix")
	}
	ze := &peers[at]
	ze.Arguments = append(slices.Clone(ze.Arguments), interoplab.NetSysctlWriteArguments()...)
	ze.AppArmorProfile = interoplab.NetSysctlAppArmorProfileName
	ze.Prestart += setup.address + "\n" +
		"sysctl -w net.mpls.conf." + containerInterface + ".input=1\n" +
		"tcpdump -i " + containerInterface + " -nn -l '" + setup.filter + "' > " + srOwnSIDCapture + " 2> " + srOwnSIDCapture + ".err &\n"
	return peers, nil
}

// prepareOSPFSR prepares ospf-sr-frr. The capture holds labelled packets alone, so any
// echo request in it arrived with a label.
func prepareOSPFSR(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
	return prepareZeOwnSID(peers, ospfSRScenario, srOwnSIDSetup{
		address: "ip address add " + ospfSROwnPrefix + " dev lo",
		filter:  ipFamilyMPLS,
	})
}

// srOwnSIDEchoVerdict judges the lines tcpdump printed in Ze's container: every echo
// request from source to target MUST have arrived with label on top, at least one MUST
// have, and Ze MUST have answered one. Ze answers only a request that reached target, so
// the answer is the proof that the kernel popped the label and delivered the packet.
// tcpdump's print-mpls.c prints "MPLS (label 16200, tc 0, [S], ttl 64)" ahead of the
// payload, on the same line when it runs without -v.
func srOwnSIDEchoVerdict(capture, label, source, target string) error {
	request := " " + source + " > " + target + ":"
	reply := " " + target + " > " + source + ":"
	asked, answered := false, false
	for line := range strings.Lines(capture) {
		if strings.Contains(line, request) && strings.Contains(line, "echo request") {
			if !strings.Contains(line, "(label "+label+",") {
				return fmt.Errorf("an echo request reached Ze without label %s: %s", label, strings.TrimSpace(line))
			}
			asked = true
		}
		if strings.Contains(line, reply) && strings.Contains(line, "echo reply") {
			answered = true
		}
	}
	if !asked {
		return fmt.Errorf("no echo request from %s to %s reached Ze", source, target)
	}
	if !answered {
		return fmt.Errorf("the echo requests with label %s reached Ze and it answered none, so the label was not popped to %s", label, target)
	}
	return nil
}
