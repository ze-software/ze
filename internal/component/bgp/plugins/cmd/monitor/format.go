// Design: docs/architecture/api/commands.md — BGP monitor visual text formatting
// Overview: doc.go — package doc + YANG import
// Related: monitor.go — monitor command handler

package monitor

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"unicode"

	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const maxDisplayPrefixes = 5

// formatMonitorLine renders a JSON event into a visual one-liner for terminal display.
// Returns the raw string unchanged if JSON parsing fails or the type has no rendering.
// A rendered line carries no control character: the JSON decoder turns an escaped one
// into the character itself, a relayed monitor shows what another device wrote, and a
// terminal would obey it.
func formatMonitorLine(raw string) string {
	var ev monitorEvent
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		return raw
	}
	line, rendered := renderMonitorEvent(ev)
	if !rendered {
		return raw
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, line)
}

// renderMonitorEvent answers the line of an event, and false for a type it does not know.
func renderMonitorEvent(ev monitorEvent) (string, bool) {
	dir := formatDirection(ev.BGP.Message.Direction)
	peer := ev.BGP.Peer.Remote.Address
	asn := "AS unknown"
	if remoteAS, known := ev.BGP.Peer.Remote.AS.ASN(); known {
		asn = textbuf.StrInt("AS", int64(remoteAS))
	}

	switch ev.BGP.Message.Type {
	case bgpevents.EventUpdate:
		return formatUpdate(dir, peer, asn, ev), true
	case bgpevents.EventState:
		return formatState(peer, asn, ev), true
	case bgpevents.EventKeepalive:
		var tb textbuf.Buffer
		return tb.Str(dir).Str(" KALIVE ").Str(peer).Byte(' ').Str(asn).String(), true
	case bgpevents.EventEOR:
		fam := ev.BGP.EOR.Family
		var tb textbuf.Buffer
		return tb.Str("---- EOR    ").Str(peer).Byte(' ').Str(asn).Byte(' ').Str(fam).String(), true
	case bgpevents.EventOpen:
		return formatOpen(dir, peer, asn, ev), true
	case bgpevents.EventNotification:
		return formatNotification(dir, peer, asn, ev), true
	case bgpevents.EventRefresh:
		var tb textbuf.Buffer
		return tb.Str(dir).Str(" RFRSH  ").Str(peer).Byte(' ').Str(asn).String(), true
	// The RFC 7313 Section 3.2 markers arrive on the refresh subscription, each
	// under its own type.
	case "borr":
		var tb textbuf.Buffer
		return tb.Str(dir).Str(" BORR   ").Str(peer).Byte(' ').Str(asn).String(), true
	case "eorr":
		var tb textbuf.Buffer
		return tb.Str(dir).Str(" EORR   ").Str(peer).Byte(' ').Str(asn).String(), true
	case bgpevents.EventNegotiated:
		var tb textbuf.Buffer
		return tb.Str("---- NEGOT  ").Str(peer).Byte(' ').Str(asn).String(), true
	}

	return "", false
}

func formatDirection(dir string) string {
	switch dir {
	case "received":
		return "recv"
	case "sent":
		return "sent"
	}
	return "----"
}

func formatUpdate(dir, peer, asn string, ev monitorEvent) string {
	var parts []string

	for _, fam := range knownFamilies() {
		entries, ok := ev.BGP.Update.NLRI[fam]
		if !ok {
			continue
		}
		for _, entry := range entries {
			prefix := "+"
			if entry.Action == "del" {
				prefix = "-"
			}

			nlris := entry.NLRI
			truncated := 0
			if len(nlris) > maxDisplayPrefixes {
				truncated = len(nlris) - maxDisplayPrefixes
				nlris = nlris[:maxDisplayPrefixes]
			}

			var tb textbuf.Buffer
			for _, n := range nlris {
				parts = append(parts, tb.Reset().Str(prefix).Str(n).String())
			}
			if truncated > 0 {
				parts = append(parts, textbuf.StrIntStr("(+", int64(truncated), " more)"))
			}

			if entry.NextHop != "" {
				parts = append(parts, tb.Reset().Str("nhop=").Str(entry.NextHop).String())
			}
		}
	}

	var tb textbuf.Buffer
	return tb.Str(dir).Str(" UPDATE ").Str(peer).Byte(' ').Str(asn).Byte(' ').Join(parts, " ").String()
}

func formatState(peer, asn string, ev monitorEvent) string {
	var tb textbuf.Buffer
	tb.Str("---- STATE  ").Str(peer).Byte(' ').Str(asn).Byte(' ').Str(ev.BGP.State)
	if ev.BGP.Reason != "" {
		tb.Str(" (").Str(ev.BGP.Reason).Byte(')')
	}
	return tb.String()
}

func formatOpen(dir, peer, asn string, ev monitorEvent) string {
	hold := ev.BGP.Open.Timer.HoldTime
	id := ev.BGP.Open.RouterID
	var b textbuf.Buffer
	return b.Reset().Str(dir).Str(" OPEN   ").Str(peer).Byte(' ').Str(asn).Str(" hold=").Int(int64(hold)).Str(" id=").Str(id).String()
}

func formatNotification(dir, peer, asn string, ev monitorEvent) string {
	code := ev.BGP.Notification.Code
	subcode := ev.BGP.Notification.Subcode
	var b textbuf.Buffer
	return b.Reset().Str(dir).Str(" NOTIF  ").Str(peer).Byte(' ').Str(asn).Byte(' ').Int(int64(code)).Byte('/').Int(int64(subcode)).String()
}

// knownFamilies answers the family names to scan for in a JSON event's NLRI
// map. It reads the family registry, so a family a plugin registers is
// displayed without an edit here: the eight names written out before this
// omitted MVPN, MUP, SR-Policy, RTC, VPLS, labeled unicast and both VPN
// variants, and an UPDATE carrying one of those printed no prefix at all.
//
// The names are sorted because the scan order is the order the prefixes appear
// on the monitor line, and the registry answers in map order.
//
// Resolved once on first use rather than at package init. The NLRI plugins
// register their families in their own init(), and nothing orders those
// against this package's.
var knownFamilies = sync.OnceValue(func() []string {
	names := family.RegisteredFamilyNames()
	slices.Sort(names)
	return names
})

// monitorEvent is the minimal structure for parsing ze-bgp JSON events.
// Only fields needed for text rendering are included.
// All detail fields (state, reason, eor, open, notification, update.nlri)
// are inside the "bgp" wrapper, matching production ze-bgp JSON format.
type monitorEvent struct {
	BGP struct {
		Peer struct {
			Remote struct {
				Address string       `json:"address"`
				AS      rpc.RemoteAS `json:"as"`
			} `json:"remote"`
		} `json:"peer"`
		Message struct {
			Direction string `json:"direction"`
			Type      string `json:"type"`
		} `json:"message"`

		State  string `json:"state,omitempty"`
		Reason string `json:"reason,omitempty"`

		EOR struct {
			Family string `json:"family"`
		} `json:"eor"`

		Open struct {
			Timer struct {
				HoldTime int `json:"hold-time"`
			} `json:"timer"`
			RouterID string `json:"router-id"`
		} `json:"open"`

		Notification struct {
			Code    int `json:"code"`
			Subcode int `json:"subcode"`
		} `json:"notification"`

		Update struct {
			NLRI map[string][]nlriEntry `json:"nlri"`
		} `json:"update"`
	} `json:"bgp"`
}

type nlriEntry struct {
	Action  string   `json:"action"`
	NLRI    []string `json:"nlri"`
	NextHop string   `json:"next-hop,omitempty"`
}
