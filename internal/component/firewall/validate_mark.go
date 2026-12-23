// Design: docs/architecture/firewall/README.md -- commit-time checks of the configured tables
// Related: validate.go -- the checks that hold for the tables of every owner
// Related: engine.go -- validateConfiguredFirewallTables, the one caller

package firewall

import (
	"encoding/binary"
	"strings"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	wholeMark = ^uint32(0)
	// exampleFreeMark is the mark a refusal proposes when the operator wrote one of
	// Ze's with no mask. TestMarkSetRefusedInZeRanges checks that it is accepted.
	exampleFreeMark uint32 = 0x10
)

// refuseZeMarkSets refuses each `mark-set` that can give a packet a mark of one of
// Ze's ranges (iprule.ZeMarkRanges). Such a packet takes the route of a policy or
// of an MPLS bypass that the operator did not name.
//
// The caller MUST pass the tables of the firewall config only, and only for the
// kernel backend. The tables of Ze's own producers set these marks on purpose, and
// VPP has no routing rule that reads a mark. The hook does not matter: a routing
// rule reads the mark whichever chain wrote it.
func refuseZeMarkSets(tables []Table) error {
	for t := range tables {
		for c := range tables[t].Chains {
			chain := &tables[t].Chains[c]
			for i := range chain.Terms {
				for _, action := range chain.Terms[i].Actions {
					set, ok := action.(SetMark)
					if !ok {
						continue
					}
					if _, reserved := iprule.ReservedMark(set.Value, set.Mask); reserved {
						return zeMarkSetRefusal(tables[t].OperatorName(), chain.Name, chain.Terms[i].Name, set)
					}
				}
			}
		}
	}
	return nil
}

func zeMarkSetRefusal(table, chain, term string, set SetMark) error {
	var why textbuf.Buffer
	why.Str("Ze routes packets by these marks, so the packet would follow a policy or a bypass that this term does not name. ")
	fix := markSetText(exampleFreeMark, wholeMark)
	if set.Mask == wholeMark {
		// The zero SetMark has the mask 0, which every range matches.
		why.Str("Any mark that is not in ").Str(zeMarkRangesText(SetMark{})).Str(" is free.")
	} else {
		why.Str("With a mask the packet keeps the other bits of the mark it has, and they can be those of a mark of Ze's. " +
			"A mark with one of the bits ").Str(iprule.FreeMarkBitsText()).
			Str(" set is never one of Ze's, so set such a bit in the value and in the mask")
		value := set.Value & set.Mask
		if _, reserved := iprule.ReservedMark(value, wholeMark); !reserved {
			why.Str(", or write value ").Str(markSetText(value, wholeMark)).Str(" with no mask")
		}
		why.Byte('.')
		bit := uint32(1) << iprule.FreeMarkBits()[0]
		fix = markSetText(value|bit, set.Mask|bit)
	}

	var problem, change textbuf.Buffer
	return opererr.New(
		problem.Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(chain).Str(" term ").Quoted(term).
			Str(": mark-set ").Str(markSetText(set.Value, set.Mask)).Str(" can give a packet a mark of ").
			Str(zeMarkRangesText(set)).String(),
		why.String(),
		change.Str("set firewall table ").Str(table).Str(" chain ").Str(chain).Str(" term ").Str(term).
			Str(" then mark-set value ").Str(fix).String(),
	)
}

// zeMarkRangesText names each range that set can give a mark of, with its owner.
func zeMarkRangesText(set SetMark) string {
	parts := make([]string, 0, 2)
	for _, r := range iprule.ZeMarkRanges() {
		if !r.Matches(set.Value, set.Mask) {
			continue
		}
		owner := " (MPLS bypass)"
		if r == iprule.PolicyRouteMarks {
			owner = " (policy routing)"
		}
		parts = append(parts, markText(r.First)+" to "+markText(r.Last)+owner)
	}
	return strings.Join(parts, " or ")
}

// markSetText writes a mark as the leaf `mark-set value` takes it, with the mask
// left out when it is the whole mark.
func markSetText(value, mask uint32) string {
	if mask == wholeMark {
		return markText(value)
	}
	return markText(value) + "/" + markText(mask)
}

func markText(mark uint32) string {
	digits := strings.TrimLeft(textbuf.StringHex(binary.BigEndian.AppendUint32(nil, mark)), "0")
	if digits == "" {
		digits = "0"
	}
	return "0x" + digits
}
