// Design: docs/architecture/policyroute/policy-routing.md -- the packet marks Ze reserves
// Overview: config.go -- parseWireguardEntry, the one caller

package iface

import (
	"encoding/binary"
	"strings"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	wholeWireguardMark = ^uint32(0)
	// exampleWireguardMark is the mark a refusal proposes. TestWireguardMarkRefused
	// checks that it is accepted.
	exampleWireguardMark uint32 = 16
)

// checkWireguardMark refuses a mark of one of Ze's ranges (iprule.ZeMarkRanges) for
// the encapsulated packets of the wireguard interface name. The kernel looks such a
// packet up in the table of a policy or of an MPLS bypass, so the tunnel would leave
// by a route nobody chose for it.
//
// It holds on every router, whatever else the config has: a later commit that adds
// a policy must not take the packets of a tunnel that worked until then.
func checkWireguardMark(name string, mark uint32) error {
	reserved, matches := iprule.ReservedMark(mark, wholeWireguardMark)
	// refuse-by-default: guards parseWireguardEntry -- a mark outside Ze's ranges is the operator's to use.
	if !matches {
		return nil
	}
	owner := "policy routing"
	if reserved == iprule.MPLSContextMarks {
		owner = "the MPLS bypass"
	}
	var problem, why, fix textbuf.Buffer
	problem.Str("interface wireguard ").Str(name).Str(": fwmark ").Uint32(mark).
		Str(" (").Str(hexMark(mark)).Str(") is in the range ").Str(hexMark(reserved.First)).
		Str(" to ").Str(hexMark(reserved.Last)).Str(" of ").Str(owner)
	why.Str("Ze routes packets by the marks of that range, so the encapsulated packets of this tunnel could follow a route of ").
		Str(owner).Str(" and never reach the peer. Any mark outside Ze's ranges is accepted, and 0 sets none.")
	fix.Str("set interface wireguard ").Str(name).Str(" fwmark ").Uint32(exampleWireguardMark)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// hexMark writes a mark of one of Ze's ranges, none of which is 0.
func hexMark(mark uint32) string {
	return "0x" + strings.TrimLeft(textbuf.StringHex(binary.BigEndian.AppendUint32(nil, mark)), "0")
}
