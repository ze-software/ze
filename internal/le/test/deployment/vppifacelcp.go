// Design: docs/architecture/testing/interop.md -- real VPP loopback MAC and LCP pair proof
// Overview: vppiface.go -- the run that drives this proof

package testdeployment

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// lcpLoopbackHostName is the Ze dummy interface name configured by lcpBlock
	// and mirrored into Linux by VPP's linux-cp plugin.
	lcpLoopbackHostName = "loop0"

	// vppLoopbackMACDomain matches internal/plugins/iface/vpp's derivation
	// domain prefix so the deployment proof verifies the exact derived MAC.
	vppLoopbackMACDomain = "ze:vpp:loopback-mac:v1"
)

// linuxLinkAddress is the subset of `ip -j link show dev <name>` needed to
// verify the Linux LCP TAP's link type and Ethernet MAC address.
type linuxLinkAddress struct {
	Name    string `json:"ifname"`
	Kind    string `json:"link_type"`
	Address string `json:"address"`
}

// proveLCPPair starts ze with LCP enabled on dummy loop0, waits for the LCP
// pair to appear in VPP, and verifies that both the VPP loopback and its
// paired Linux TAP carry the exact locally-administered unicast MAC derived
// from the container's machine ID and "loop0" rather than VPP's default
// de:ad:00:00:00:<n>.
func (v *vppIface) proveLCPPair(container string, one *vppScenario) (ScenarioResult, error) {
	result := ScenarioResult{Feature: one.feature, Outcome: OutcomeFail, Detail: one.missingDetail}
	machineID, err := v.resolveContainerMachineID(container)
	if err != nil {
		return result, err
	}
	wantMAC := expectedVPPLoopbackMAC(machineID, lcpLoopbackHostName)

	if err := v.stageConfig(container, one.file); err != nil {
		return result, err
	}
	daemon, seen, err := v.startReloadable(container, one.file)
	if err != nil {
		return result, err
	}
	defer v.stopVPPProcess(daemon, seen)

	if !await(seen, vppDaemonReadyLine, daemon, v.vppReadyWait()) {
		result.LogTail = seen.tailLines()
		return result, nil
	}

	pair, lastLCP, err := v.awaitLCPPair(container, lcpLoopbackHostName, daemon)
	if err != nil {
		result.LogTail = seen.tailLines()
		return result, err
	}
	if pair.phy == "" {
		result.Evidence = tailLines(lastLCP)
		result.LogTail = seen.tailLines()
		return result, nil
	}

	hwOut, ok := v.vppctl(container, joined("show hardware-interfaces ", pair.phy))
	if !ok {
		result.LogTail = seen.tailLines()
		return result, errors.New("VPP hardware-interfaces query failed for " + pair.phy + ": " + strings.TrimSpace(hwOut))
	}
	vppMAC, err := parseVPPHardwareInterfaceMAC(hwOut, pair.phy)
	if err != nil {
		result.Evidence = tailLines(hwOut)
		result.LogTail = seen.tailLines()
		return result, err
	}

	linkOut, ok := v.containerText(container, "ip", "-j", "link", "show", "dev", lcpLoopbackHostName)
	if !ok {
		result.LogTail = seen.tailLines()
		return result, errors.New("Linux link query failed for LCP TAP " + lcpLoopbackHostName + ": " + strings.TrimSpace(linkOut))
	}
	tapMAC, err := parseLinuxLinkMAC(linkOut, lcpLoopbackHostName)
	if err != nil {
		result.Evidence = tailLines(linkOut)
		result.LogTail = seen.tailLines()
		return result, err
	}

	if problem := verifyLoopbackLCPMACs(vppMAC, tapMAC, wantMAC); problem != "" {
		result.Detail = problem
		result.Evidence = []string{
			joined("machine-id=", machineID, " want=", wantMAC.String()),
			joined("vpp ", pair.phy, " mac=", vppMAC.String(), " linux ", lcpLoopbackHostName, " mac=", tapMAC.String()),
		}
		result.LogTail = seen.tailLines()
		return result, nil
	}

	result.Outcome = OutcomePass
	result.Detail = one.provenDetail
	result.Evidence = []string{
		joined("vpp=", pair.phy, " tap=", pair.tap, " linux=", lcpLoopbackHostName, " mac=", vppMAC.String()),
	}
	return result, nil
}

// resolveContainerMachineID reads the same host machine identity that
// identity.Resolve picks inside a fresh container: /etc/machine-id when present
// and non-empty, otherwise hostname.
func (v *vppIface) resolveContainerMachineID(container string) (string, error) {
	if raw, ok := v.containerText(container, "cat", "/etc/machine-id"); ok {
		if id := strings.TrimSpace(raw); id != "" {
			return id, nil
		}
	}
	raw, ok := v.containerText(container, "hostname")
	if !ok {
		return "", errors.New("read container hostname for loopback MAC verification: " + strings.TrimSpace(raw))
	}
	id := strings.TrimSpace(raw)
	if id == "" {
		return "", errors.New("container reported an empty /etc/machine-id and an empty hostname")
	}
	return id, nil
}

// awaitLCPPair polls `show lcp` until hostName appears as a paired Linux device
// or ScenarioWait expires.
func (v *vppIface) awaitLCPPair(container, hostName string, daemon *running) (lcpPair, string, error) {
	deadline := time.Now().Add(v.ScenarioWait)
	last := ""
	for {
		if daemon.exited() {
			return lcpPair{}, last, errors.New("the daemon exited while waiting for LCP pair " + hostName)
		}
		text, ok := v.vppctl(container, "show lcp")
		if ok {
			last = text
			if pair, found := lcpPairs(text)[hostName]; found {
				return pair, text, nil
			}
		}
		if err := v.ctx.Err(); err != nil {
			return lcpPair{}, last, err
		}
		if !time.Now().Before(deadline) {
			return lcpPair{}, last, nil
		}
		select {
		case <-v.ctx.Done():
			return lcpPair{}, last, v.ctx.Err()
		case <-time.After(scenarioPoll):
		}
	}
}

// expectedVPPLoopbackMAC computes the deterministic locally-administered unicast
// MAC Ze assigns to a VPP dummy interface for (machineID, ifaceName).
func expectedVPPLoopbackMAC(machineID, ifaceName string) net.HardwareAddr {
	var tb textbuf.Buffer
	tb.Str(vppLoopbackMACDomain).Byte(0).Str(machineID).Byte(0).Str(ifaceName)
	sum := sha256.Sum256(tb.Bytes())
	mac := make(net.HardwareAddr, 6)
	copy(mac, sum[:6])
	mac[0] = (mac[0] | 0x02) &^ 0x01
	return mac
}

// parseVPPHardwareInterfaceMAC extracts the 6-byte Ethernet address reported
// for ifaceName by VPP's `show hardware-interfaces`.
func parseVPPHardwareInterfaceMAC(output, ifaceName string) (net.HardwareAddr, error) {
	const prefix = "Ethernet address "
	current := ""
	foundIface := false
	for line := range strings.SplitSeq(output, "\n") {
		if line == "" {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] != "Name" {
				current = fields[0]
				if current == ifaceName {
					foundIface = true
				}
			} else {
				current = ""
			}
			continue
		}
		if current != ifaceName {
			continue
		}
		trimmed := strings.TrimSpace(line)
		raw, ok := strings.CutPrefix(trimmed, prefix)
		if !ok {
			continue
		}
		fields := strings.Fields(raw)
		if len(fields) == 0 {
			return nil, errors.New("show hardware-interfaces reported an empty Ethernet address for " + ifaceName)
		}
		mac, err := net.ParseMAC(fields[0])
		if err != nil {
			return nil, fmt.Errorf("parse VPP Ethernet address %q for %s: %w", fields[0], ifaceName, err)
		}
		if len(mac) != 6 {
			return nil, fmt.Errorf("VPP Ethernet address %q for %s has %d octets, want 6", fields[0], ifaceName, len(mac))
		}
		return mac, nil
	}
	if !foundIface {
		return nil, errors.New("show hardware-interfaces did not list " + ifaceName)
	}
	return nil, errors.New("show hardware-interfaces listed " + ifaceName + " without an Ethernet address")
}

// parseLinuxLinkMAC extracts the 6-byte Ethernet MAC for devName from
// `ip -j link show dev <devName>`.
func parseLinuxLinkMAC(output, devName string) (net.HardwareAddr, error) {
	var rows []linuxLinkAddress
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return nil, fmt.Errorf("decode Linux link JSON for %s: %w", devName, err)
	}
	for i := range rows {
		row := &rows[i]
		if row.Name != devName {
			continue
		}
		if row.Kind != "ether" {
			return nil, fmt.Errorf("linux device %s has link_type %q, want \"ether\"", devName, row.Kind)
		}
		if row.Address == "" {
			return nil, errors.New("linux device " + devName + " has an empty MAC address")
		}
		mac, err := net.ParseMAC(row.Address)
		if err != nil {
			return nil, fmt.Errorf("parse Linux MAC %q for %s: %w", row.Address, devName, err)
		}
		if len(mac) != 6 {
			return nil, fmt.Errorf("linux MAC %q for %s has %d octets, want 6", row.Address, devName, len(mac))
		}
		return mac, nil
	}
	return nil, errors.New("linux link listing did not include " + devName)
}

// isVPPDefaultLoopbackMAC reports whether mac matches VPP's default loopback
// pattern de:ad:00:00:00:<instance>.
func isVPPDefaultLoopbackMAC(mac net.HardwareAddr) bool {
	if len(mac) != 6 {
		return false
	}
	return mac[0] == 0xde && mac[1] == 0xad && mac[2] == 0x00 && mac[3] == 0x00 && mac[4] == 0x00
}

// isAllZeroMAC reports whether mac is a non-empty all-zero hardware address.
func isAllZeroMAC(mac net.HardwareAddr) bool {
	for _, b := range mac {
		if b != 0 {
			return false
		}
	}
	return len(mac) > 0
}

// validateDerivedLoopbackMAC checks that got is a 6-byte non-zero
// locally-administered unicast MAC outside VPP's de:ad:00:00:00:* default and
// equals want. It answers an empty string when all checks pass.
func validateDerivedLoopbackMAC(label string, got, want net.HardwareAddr) string {
	if len(got) != 6 {
		return joined(label, " has non-EUI-48 MAC ", got.String())
	}
	if isAllZeroMAC(got) {
		return joined(label, " has all-zero MAC ", got.String())
	}
	if isVPPDefaultLoopbackMAC(got) {
		return joined(label, " still carries VPP default loopback MAC ", got.String(), ", want ", want.String())
	}
	if got[0]&0x02 == 0 {
		return joined(label, " MAC ", got.String(), " does not set the locally-administered bit")
	}
	if got[0]&0x01 != 0 {
		return joined(label, " MAC ", got.String(), " sets the multicast bit")
	}
	if !bytes.Equal(got, want) {
		return joined(label, " MAC ", got.String(), " does not match derived MAC ", want.String())
	}
	return ""
}

// verifyLoopbackLCPMACs validates both the VPP loopback MAC and its paired
// Linux LCP TAP MAC against wantMAC and against each other.
func verifyLoopbackLCPMACs(vppMAC, tapMAC, wantMAC net.HardwareAddr) string {
	if problem := validateDerivedLoopbackMAC("VPP loopback", vppMAC, wantMAC); problem != "" {
		return problem
	}
	if problem := validateDerivedLoopbackMAC("Linux LCP TAP", tapMAC, wantMAC); problem != "" {
		return problem
	}
	if !bytes.Equal(vppMAC, tapMAC) {
		return joined("Linux LCP TAP MAC ", tapMAC.String(), " does not match VPP loopback MAC ", vppMAC.String())
	}
	return ""
}
