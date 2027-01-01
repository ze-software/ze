// Design: docs/architecture/ike/ipsec-dataplane-inspection.md -- the role of each policy ze installs
// Overview: vppevidenceipsec_tunnel.go -- the tunnel whose policies these functions judge
// Related: vppevidenceipsec_teardown.go -- what is left of the policies as the tunnel ends
//
// Ze ends its SPD on VPP with a final entry, which decides about each packet that no
// other entry matches. VPP looks up inbound and outbound packets apart, and IPv4 and
// IPv6 apart, and has no lookup of its own for forwarded packets. So there are four
// final entries, and each of them has the action of `vpn ipsec unmatched`.
package testdeployment

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// ipsecTunnelUnmatched is `vpn ipsec unmatched` in the configuration of the gateway,
	// and so the action of each final entry.
	ipsecTunnelUnmatched = ipsecTunnelActionBypass

	ipsecTunnelRoleCatchAll = "catch-all"
	ipsecTunnelAllIPv4      = "0.0.0.0/0"
	ipsecTunnelAllIPv6      = "::/0"

	// ipsecTunnelFinalPriority is PriorityUnmatched of
	// internal/component/ike/dataplane/dataplane.go. The lowest number is matched first,
	// and no other entry may have this one.
	ipsecTunnelFinalPriority int64 = 1<<32 - 1
)

// decodeIPsecTunnelPolicies decodes `show vpn ipsec dataplane policy | json`. Each row
// MUST be in the SPD that VPP binds to wantSPD.
func decodeIPsecTunnelPolicies(data []byte, wantSPD string, wantIfIndex int) ([]ipsecTunnelDataplanePolicy, error) {
	if wantIfIndex <= 0 {
		return nil, errors.New("expected VPP interface index must be positive")
	}
	var rows []ipsecTunnelDataplanePolicy
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("decode show vpn ipsec dataplane policy JSON: %w", err)
	}
	if len(rows) == 0 {
		return nil, errors.New("show vpn ipsec dataplane policy JSON returned no policies")
	}
	for i := range rows {
		row := &rows[i]
		if row.SPD != wantSPD {
			return nil, errors.New(tbDetail("dataplane policy row has spd=", row.SPD, ", want ", wantSPD))
		}
		if row.IfID != 0 {
			var tb textbuf.Buffer
			return nil, errors.New(tb.Str("dataplane policy row has if-id=").Uint32(row.IfID).Str(", want 0").String())
		}
		if row.IfIndex != wantIfIndex {
			var tb textbuf.Buffer
			return nil, errors.New(tb.Str("dataplane policy row has if-index=").Int(int64(row.IfIndex)).
				Str(", want ").Int(int64(wantIfIndex)).String())
		}
	}
	return rows, nil
}

// ipsecTunnelFinalEntry is the lookup of VPP that a final entry ends.
type ipsecTunnelFinalEntry struct{ direction, prefix string }

// ipsecTunnelFinalEntries names the four final entries that ze installs on VPP.
var ipsecTunnelFinalEntries = []ipsecTunnelFinalEntry{
	{ipsecTunnelDirOut, ipsecTunnelAllIPv4},
	{ipsecTunnelDirOut, ipsecTunnelAllIPv6},
	{ipsecTunnelDirIn, ipsecTunnelAllIPv4},
	{ipsecTunnelDirIn, ipsecTunnelAllIPv6},
}

// ipsecTunnelFinalEntriesFault judges that rows hold each final entry once, with the
// action of the configuration, and that every other row is matched before them.
func ipsecTunnelFinalEntriesFault(rows []ipsecTunnelDataplanePolicy) error {
	found := make(map[ipsecTunnelFinalEntry]bool, len(ipsecTunnelFinalEntries))
	for i := range rows {
		row := &rows[i]
		if row.Priority == nil {
			return errors.New(tbDetail(row.Role, " policy row has no priority"))
		}
		if row.Role != ipsecTunnelRoleCatchAll {
			if *row.Priority >= ipsecTunnelFinalPriority {
				return errors.New(tbDetail(row.Role, " policy row is not matched before the final entry"))
			}
			continue
		}
		entry, err := readIPsecTunnelFinalEntry(row)
		if err != nil {
			return err
		}
		if found[entry] {
			return errors.New(tbDetail("show vpn ipsec dataplane policy has the catch-all twice: ", entry.direction, " ", entry.prefix))
		}
		found[entry] = true
	}
	for _, want := range ipsecTunnelFinalEntries {
		if !found[want] {
			return errors.New(tbDetail("show vpn ipsec dataplane policy missing the catch-all: ", want.direction, " ", want.prefix))
		}
	}
	return nil
}

// readIPsecTunnelFinalEntry answers which final entry a catch-all row is.
func readIPsecTunnelFinalEntry(row *ipsecTunnelDataplanePolicy) (ipsecTunnelFinalEntry, error) {
	name := tbDetail("catch-all policy row ", row.Direction, " ", row.Src, " -> ", row.Dst)
	if *row.Priority != ipsecTunnelFinalPriority {
		var tb textbuf.Buffer
		return ipsecTunnelFinalEntry{}, errors.New(tb.Str(name).Str(" has priority=").Int(*row.Priority).
			Str(", want ").Int(ipsecTunnelFinalPriority).String())
	}
	if row.Action != ipsecTunnelUnmatched {
		return ipsecTunnelFinalEntry{}, errors.New(tbDetail(name, " has action=", row.Action, ", want ", ipsecTunnelUnmatched))
	}
	if row.UpperProto != 0 {
		return ipsecTunnelFinalEntry{}, errors.New(name + " is limited to one protocol")
	}
	if row.SrcPort != ipsecTunnelPortAny {
		return ipsecTunnelFinalEntry{}, errors.New(tbDetail(name, " has src-port=", row.SrcPort, ", want ", ipsecTunnelPortAny))
	}
	if row.DstPort != ipsecTunnelPortAny {
		return ipsecTunnelFinalEntry{}, errors.New(tbDetail(name, " has dst-port=", row.DstPort, ", want ", ipsecTunnelPortAny))
	}
	if row.Src != row.Dst {
		return ipsecTunnelFinalEntry{}, errors.New(name + " does not have one address family")
	}
	entry := ipsecTunnelFinalEntry{direction: row.Direction, prefix: row.Src}
	if !slices.Contains(ipsecTunnelFinalEntries, entry) {
		return ipsecTunnelFinalEntry{}, errors.New(name + " is no final entry that ze installs on VPP")
	}
	return entry, nil
}

// ipsecTunnelIKEBypasses records which of the four entries that let IKE through were
// seen. The zero value has seen none.
type ipsecTunnelIKEBypasses struct{ out500, in500, out4500, in4500 bool }

// unexpectedIPsecTunnelRow is the fault of a row that carries a known role and is none of
// the entries ze installs for this tunnel. A bypass of everything MUST NOT pass because
// its role is one that the list holds.
func unexpectedIPsecTunnelRow(row *ipsecTunnelDataplanePolicy) error {
	return errors.New(tbDetail("unexpected ", row.Role, " policy ", row.Direction, " ", row.Src, " port ", row.SrcPort,
		" -> ", row.Dst, " port ", row.DstPort))
}

// add judges one ike-bypass row and records it. Any other row is an error.
func (b *ipsecTunnelIKEBypasses) add(row *ipsecTunnelDataplanePolicy) error {
	if row.Action != ipsecTunnelActionBypass {
		return errors.New(tbDetail("ike-bypass policy row has action=", row.Action, ", want ", ipsecTunnelActionBypass))
	}
	if row.UpperProto != 17 {
		var tb textbuf.Buffer
		return errors.New(tb.Str("ike-bypass policy row has upper-proto=").Uint8(row.UpperProto).Str(", want 17").String())
	}
	switch {
	case isTunnelIKEBypassRow(row, ipsecTunnelDirOut, ipsecTunnelPort500, ipsecTunnelPortAny):
		b.out500 = true
	case isTunnelIKEBypassRow(row, ipsecTunnelDirOut, ipsecTunnelPort4500, ipsecTunnelPortAny):
		b.out4500 = true
	case isTunnelIKEBypassRow(row, ipsecTunnelDirIn, ipsecTunnelPortAny, ipsecTunnelPort500):
		b.in500 = true
	case isTunnelIKEBypassRow(row, ipsecTunnelDirIn, ipsecTunnelPortAny, ipsecTunnelPort4500):
		b.in4500 = true
	default:
		return unexpectedIPsecTunnelRow(row)
	}
	return nil
}

// missing answers an error for the first entry that no row was.
func (b *ipsecTunnelIKEBypasses) missing() error {
	if !b.out500 {
		return errors.New("show vpn ipsec dataplane policy missing outbound UDP 500 ike-bypass policy")
	}
	if !b.in500 {
		return errors.New("show vpn ipsec dataplane policy missing inbound UDP 500 ike-bypass policy")
	}
	if !b.out4500 {
		return errors.New("show vpn ipsec dataplane policy missing outbound UDP 4500 ike-bypass policy")
	}
	if !b.in4500 {
		return errors.New("show vpn ipsec dataplane policy missing inbound UDP 4500 ike-bypass policy")
	}
	return nil
}

// ipsecTunnelPeerGoneFault judges the policies after the peer was deleted and
// `vpn ipsec` kept. The entries for IKE and the final entries belong to the interface,
// and stay. Those of the tunnel MUST be gone.
func ipsecTunnelPeerGoneFault(data []byte, wantSPD string, wantIfIndex int) error {
	rows, err := decodeIPsecTunnelPolicies(data, wantSPD, wantIfIndex)
	if err != nil {
		return err
	}
	var ike ipsecTunnelIKEBypasses
	for i := range rows {
		row := &rows[i]
		switch row.Role {
		case ipsecTunnelRoleIKEBypass:
			if err := ike.add(row); err != nil {
				return err
			}
		case ipsecTunnelRoleCatchAll:
			// Judged together below.
		default:
			return errors.New(tbDetail("VPP still holds a ", row.Role, " policy after the peer was deleted"))
		}
	}
	if err := ike.missing(); err != nil {
		return err
	}
	return ipsecTunnelFinalEntriesFault(rows)
}
