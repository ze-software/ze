//go:build linux

// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- kernel XFRM drop stats (Linux).
// RFC: standards/rfc/short/rfc4552.md (§3/§4 silent discard of unprotected/failed packets).
//
// /proc/net/xfrm_stat holds node-global XFRM counters. The ones mapped here count the
// packets RFC 4552 §3/§4 has a receiver silently discard: a packet without the required
// protection, and a packet that fails the check of its SA. The kernel drops them below
// the socket, so OSPF never sees them.

package ospf

import (
	"bufio"
	"os"
	"strconv"
)

// xfrmStatPath is the procfs XFRM counters file; overridable in tests.
var xfrmStatPath = "/proc/net/xfrm_stat"

// xfrmDropReasons maps /proc/net/xfrm_stat field names to the metric reason label.
//
// XfrmInTmplMismatch is the counter an unprotected packet raises. A policy of Ze's matches
// that packet, the inbound one for multicast and the OSPF socket's for unicast, and the
// packet then fails the policy's template. XfrmInNoPols means that no policy matched at
// all, so it does not count that packet.
//
// The counters left out are for other faults: malformed or oversized input
// (XfrmInHdrError, XfrmInBufferError), the block policy of another subsystem
// (XfrmInPolBlock), and states Ze never installs for OSPF (XfrmInStateExpired, because a
// manual SA has no lifetime, and XfrmInStateModeError, because it is transport mode).
var xfrmDropReasons = map[string]string{
	"XfrmInTmplMismatch":    reasonUnprotected, // policy matched, packet clear or under another SA
	"XfrmInNoStates":        reasonNoSA,        // no SA for the destination, SPI and protocol
	"XfrmInStateInvalid":    reasonNoSA,        // the SA found is no longer valid
	"XfrmInStateProtoError": reasonAuthFailed,  // AH or ESP refused the packet, a wrong ICV included
	"XfrmInStateSeqError":   reasonReplayed,    // repeated, or left of the anti-replay window
	"XfrmInStateMismatch":   reasonSAMismatch,  // outside the SA's selector, or wrong encapsulation
	"XfrmInNoPols":          reasonNoPolicy,    // no policy matched and the default is block
}

func readXfrmDropsPlatform() (map[string]uint64, error) {
	f, err := os.Open(xfrmStatPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	out := make(map[string]uint64)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := splitFields(sc.Text())
		if len(fields) != 2 {
			continue
		}
		reason, ok := xfrmDropReasons[fields[0]]
		if !ok {
			continue
		}
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		out[reason] += v
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// splitFields splits a whitespace-separated line into its non-empty fields.
func splitFields(line string) []string {
	var out []string
	start := -1
	for i := 0; i <= len(line); i++ {
		if i == len(line) || line[i] == ' ' || line[i] == '\t' {
			if start >= 0 {
				out = append(out, line[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	return out
}
