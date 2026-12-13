// Design: docs/architecture/mrt.md -- MRT-to-BGP UPDATE hex dump
//
// Dumps MRT records as BGP UPDATE hex, one per line.
// Useful for piping into ze bgp decode or other analysis tools.
package analyze

import (
	"encoding/hex"
	"fmt"
	"os"

	"github.com/ze-software/ze/internal/mrt"
)

func runMRTDump(args []string) int {
	if len(args) == 0 || helpAsked(args) {
		fmt.Fprintf(os.Stderr, `le mrt mrt-dump -- dump MRT records as BGP UPDATE hex

Reads MRT files (RIB dumps or BGP4MP updates) and outputs each route as a
BGP UPDATE message body in hex encoding, one per line. This is useful for
piping into 'ze bgp decode' or other tools that process raw UPDATE hex.

For RIB dumps: each RIB entry is wrapped in an UPDATE (withdrawn=0 + attrs + NLRI).
For BGP4MP: the UPDATE body is extracted directly.

Usage:
  le mrt mrt-dump <file.gz> [file2.gz ...]

Examples:
  le mrt mrt-dump test/internet/latest-bview.gz | head -10
  le mrt mrt-dump test/internet/ripe-updates.*.gz | ze bgp decode -
`)
		return usageExit(args)
	}

	var damaged malformedCounter
	defer damaged.report(os.Stderr)

	for _, fname := range args {
		if err := processMRTFile(fname, mrtHandler{
			OnRIB: func(data []byte, subtype uint16) {
				nlri := getRIBPrefix(data)
				if nlri == nil {
					// A record too short to carry a prefix is damaged, not
					// empty. Returning here without counting it emitted a
					// short dump that looked complete -- the exact silence
					// the counter exists to break.
					damaged.note(errShortRIBRecord)
					return
				}
				damaged.note(forEachRIBEntry(data, subtype, func(_ uint16, attrs []byte) {
					update := buildUpdate(nil, attrs, nlri)
					fmt.Println(hex.EncodeToString(update))
				}))
			},
			OnBGP4MP: func(data []byte, subtype uint16, _ uint32, _ mrt.BGPMessage) {
				body, _ := extractBGP4MPUpdate(subtype, data)
				if body != nil {
					fmt.Println(hex.EncodeToString(body))
				}
			},
		}); err != nil {
			fmt.Fprintf(os.Stderr, "error processing %s: %v\n", fname, err)
			return 1
		}
	}

	return 0
}
