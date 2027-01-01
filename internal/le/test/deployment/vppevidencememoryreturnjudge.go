// Design: docs/architecture/testing/interop.md -- a new ze beside the VPP of the one that was killed
// Overview: vppevidencememoryreturn.go -- the checks whose answers these functions judge
// Related: vppevidencememoryjudge.go -- the judges of the other checks of this lab
//
// A verdict is the empty string, or what is wrong.
package testdeployment

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// spdLookupGroup is how many outbound IPv4 entries VPP v26.06 reads at a time
	// (docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md, "Facts").
	spdLookupGroup = 4

	// The first and the last address of ipsecTunnelLanSubnet, as VPP prints the range.
	ipsecTunnelLanFirst = "10.151.1.0"
	ipsecTunnelLanLast  = "10.151.1.255"
)

// spdConflictCodes are the two codes of internal/component/ike/engine/register_doctor_codes.go
// under which ze reports that it has no SPD on the WAN interface. A ze from before its SPD
// had a fixed number reports the refusal of VPP under the second one.
var spdConflictCodes = []string{"doctor-ipsec-spd-interface-conflict", "doctor-ipsec-spd-interface-unresolvable"}

var (
	vppSPDHeadRe    = regexp.MustCompile(`^spd (\d+)\b`)
	vppSPDBindingRe = regexp.MustCompile(`^(\d+) -> (\S+)$`)
)

// spdConflictFault answers a fault when `show doctor` reports that the new ze has no SPD
// on the WAN interface, and adds what ze says about it. An answer without one of the codes
// is no proof that there is no conflict: that is noSPDConflictFault.
func spdConflictFault(doctor string) string {
	for _, code := range spdConflictCodes {
		if !strings.Contains(doctor, code) {
			continue
		}
		return tbDetail("the IPsec rules of the new ze are not in force. VPP takes one SPD (the list of IPsec rules) for each interface, ",
			"and refuses the one of the new ze while ", ipsecTunnelWanVPPIf, " holds the SPD of the ze that was killed. ",
			"No IPsec tunnel comes up until VPP restarts. Ze reports ", code, ": ", doctorMessage(doctor, code))
	}
	return ""
}

// doctorMessage answers the message of the finding with code. A finding without one is
// said to have none, because the code alone is the fault.
func doctorMessage(doctor, code string) string {
	var answer any
	if err := json.Unmarshal([]byte(doctor), &answer); err != nil {
		return "(the answer of `show doctor` is no JSON)"
	}
	if message := findDoctorMessage(answer, code); message != "" {
		return message
	}
	return "(no message)"
}

// findDoctorMessage walks the decoded answer. Its depth is that of the answer of ze.
func findDoctorMessage(node any, code string) string {
	switch value := node.(type) {
	case []any:
		for _, one := range value {
			if message := findDoctorMessage(one, code); message != "" {
				return message
			}
		}
	case map[string]any:
		if value["code"] == code {
			message, _ := value["message"].(string)
			return message
		}
		for _, one := range value {
			if message := findDoctorMessage(one, code); message != "" {
				return message
			}
		}
	}
	return ""
}

// noSPDConflictFault judges that `show doctor` answered, and reports no conflict.
func noSPDConflictFault(doctor string) string {
	if fault := spdConflictFault(doctor); fault != "" {
		return fault
	}
	if !json.Valid([]byte(doctor)) {
		return "`show doctor` gave no JSON, so nobody knows whether ze reports a conflict"
	}
	return ""
}

// tunnelBackFault reads `show vpn ipsec` of the new ze. Its tunnel MUST have SAs of its
// own: those of old belong to an IKE session that ended with the ze that was killed.
func tunnelBackFault(old ipsecTunnelShowSA, raw []byte) (ipsecTunnelShowSA, string) {
	now, err := parseIPsecTunnelShowJSON(raw, ipsecTunnelGWPeerName, false, 0)
	if err != nil {
		return ipsecTunnelShowSA{}, err.Error()
	}
	if now.InboundSPI == old.InboundSPI {
		return ipsecTunnelShowSA{}, "the new ze reports the inbound SA of the ze that was killed"
	}
	if now.OutboundSPI == old.OutboundSPI {
		return ipsecTunnelShowSA{}, "the new ze reports the outbound SA of the ze that was killed"
	}
	return now, ""
}

// oneSPDFault judges that `show ipsec all` holds one SPD, bound to the WAN interface and
// to no other. Any number will do, and both places must have the same one.
func oneSPDFault(all string) string {
	var numbers, bindings []string
	bound := ""
	for line := range strings.Lines(all) {
		line = strings.TrimSpace(line)
		if head := vppSPDHeadRe.FindStringSubmatch(line); head != nil {
			numbers = append(numbers, head[1])
			continue
		}
		if binding := vppSPDBindingRe.FindStringSubmatch(line); binding != nil {
			bindings = append(bindings, line)
			if binding[2] == ipsecTunnelWanVPPIf {
				bound = binding[1]
			}
		}
	}
	if len(numbers) != 1 {
		return tbDetail("VPP holds ", strconv.Itoa(len(numbers)), " SPDs (", strings.Join(numbers, ", "), "), want the one of ze")
	}
	if len(bindings) != 1 {
		return tbDetail("VPP binds ", strconv.Itoa(len(bindings)), " interfaces to an SPD (", strings.Join(bindings, ", "), "), want ", ipsecTunnelWanVPPIf, " alone")
	}
	if bound != numbers[0] {
		return tbDetail("VPP holds the SPD ", numbers[0], " and the binding ", bindings[0], ", want that SPD on ", ipsecTunnelWanVPPIf)
	}
	return ""
}

// tunnelSAsOnlyFault judges that `show ipsec sa` holds the two SAs of tunnel and no other.
// Another one is an SA of the ze that was killed, and its key is still in VPP.
func tunnelSAsOnlyFault(summary string, tunnel *ipsecTunnelShowSA) string {
	for _, spi := range []uint32{tunnel.OutboundSPI, tunnel.InboundSPI} {
		if _, err := findVPPSAIndexBySPI(summary, spi); err != nil {
			return err.Error()
		}
	}
	if held := len(vppSAIndexes(summary)); held != 2 {
		return tbDetail("VPP holds ", strconv.Itoa(held), " SAs, want the two of the new tunnel: an SA of the ze that was killed is still there")
	}
	return ""
}

// returnWireFault judges the cable from before the new ze started until its tunnel was
// judged. Both tunnels owe packets only when tunnelBack says that the tunnel came back.
// Cleartext is a fault in either case.
func returnWireFault(wire *wireTraffic, tunnelBack bool) string {
	floor := 0
	if tunnelBack {
		floor = memoryDirectionFloor
	}
	return wireEncryptedFault(wire, floor)
}

// sharedGroupPosition answers the place of the tunnel entry in the outbound list of VPP.
// It is an error when no entry of the same group of four stands before it with the same
// local addresses, because nothing could then make VPP pass over the tunnel entry. Only
// the tunnel entry and those of memoryOperatorEntries have these local addresses, and they
// have the same remote ones.
func sharedGroupPosition(entries []vppSPDEntry) (int, error) {
	local := tbDetail("local addr range ", ipsecTunnelLanFirst, " - ", ipsecTunnelLanLast, " ")
	tunnel := -1
	for i, entry := range entries {
		if !strings.Contains(entry.head, ipsecTunnelActionProtStr) {
			continue
		}
		if tunnel >= 0 {
			return 0, errors.New("VPP holds two outbound tunnel entries")
		}
		tunnel = i
	}
	if tunnel < 0 {
		return 0, errors.New("VPP holds no outbound tunnel entry")
	}
	if !strings.HasPrefix(entries[tunnel].local, local) {
		return 0, errors.New(tbDetail("the outbound tunnel entry does not have the addresses of the LAN: ", entries[tunnel].local))
	}
	for i := tunnel - tunnel%spdLookupGroup; i < tunnel; i++ {
		if strings.HasPrefix(entries[i].local, local) {
			return tunnel, nil
		}
	}
	return 0, errors.New(tbDetail("the outbound tunnel entry is at place ", strconv.Itoa(tunnel),
		" of the list, and no entry of its group of four stands before it with the same addresses"))
}

// skippedEntryFault judges a ping of memoryBurst packets whose tunnel entry stands behind
// an entry for another protocol.
func skippedEntryFault(wire *wireTraffic, received int) string {
	const cause = "VPP passes over an IPsec entry: the tunnel entry stands in one group of four with an earlier entry " +
		"of the same addresses and another protocol, and VPP does not try it. "
	var tb textbuf.Buffer
	if leaked := wire.ClearOut + wire.ClearIn; leaked > 0 {
		return tb.Str(cause).Int(int64(leaked)).Str(" packets of a protected network were on the cable in the clear").String()
	}
	if wire.ESPOut < memoryBurst {
		return tb.Str(cause).Str("Of ").Int(memoryBurst).Str(" packets for the tunnel, ").Int(int64(wire.ESPOut)).Str(" left encrypted").String()
	}
	// VPP encrypted each packet, so this fault has another cause.
	if received != memoryBurst {
		return tb.Int(int64(received)).Str(" of ").Int(memoryBurst).Str(" packets were answered, and VPP encrypted each of them").String()
	}
	return ""
}
