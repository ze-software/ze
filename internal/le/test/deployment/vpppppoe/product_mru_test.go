// Design: docs/labs/pppoe-interop.md -- refuse a capture that does not show the MRU.
// Related: product_mru.go -- the judge of the subscriber's capture.
package testvpppppoe

import (
	"strings"
	"testing"
)

const (
	mruWhole    = "IP (tos 0x0, ttl 63, id 10, offset 0, flags [none], proto ICMP (1), length 1400)\n    198.19.40.4 > 10.20.0.2: ICMP echo request, id 1, seq 1, length 1380\n"
	mruFirst    = "IP (tos 0x0, ttl 63, id 11, offset 0, flags [+], proto ICMP (1), length 1396)\n    198.19.40.4 > 10.20.0.2: ICMP echo request, id 2, seq 1, length 1376\n"
	mruSecond   = "IP (tos 0x0, ttl 63, id 11, offset 1376, flags [none], proto ICMP (1), length 25)\n    198.19.40.4 > 10.20.0.2: icmp\n"
	mruOver     = "IP (tos 0x0, ttl 63, id 11, offset 0, flags [none], proto ICMP (1), length 1401)\n    198.19.40.4 > 10.20.0.2: ICMP echo request, id 2, seq 1, length 1381\n"
	mruOverDF   = "IP (tos 0x0, ttl 63, id 12, offset 0, flags [DF], proto ICMP (1), length 1401)\n    198.19.40.4 > 10.20.0.2: ICMP echo request, id 3, seq 1, length 1381\n"
	mruWholeDF  = "IP (tos 0x0, ttl 63, id 13, offset 0, flags [DF], proto ICMP (1), length 1400)\n    198.19.40.4 > 10.20.0.2: ICMP echo request, id 4, seq 1, length 1380\n"
	mruListened = "tcpdump: listening on ppp0, link-type LINUX_SLL (Linux cooked v1), snapshot length 262144 bytes\n"
)

// TestProductMRUPackets accepts one capture, and refuses each that shows a
// packet above the MRU, a cut that was not owed, or a datagram with a hole.
func TestProductMRUPackets(t *testing.T) {
	if err := productMRUPackets(mruListened + mruWhole + mruFirst + mruSecond + mruWholeDF); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, log, want string }{
		{"no packet", mruListened, "received 0 packets"},
		{"above the MRU", mruWhole + mruOver + mruWholeDF, "1401 octets reached"},
		{"above the MRU with DF", mruWhole + mruFirst + mruSecond + mruOverDF + mruWholeDF, "1401 octets reached"},
		{"cut although it fits", mruFirst + mruSecond + mruFirst + mruSecond + mruWholeDF, "the datagram that fits"},
		{"a lost fragment", mruWhole + mruFirst + mruFirst + mruWholeDF, "fragment 1 starts"},
		{"another datagram", mruWhole + mruFirst + strings.Replace(mruSecond, "id 11", "id 14", 1) + mruWholeDF, "Identification"},
		{"a short end", mruWhole + mruFirst + strings.Replace(mruSecond, "length 25", "length 24", 1) + mruWholeDF, "hold 1380 octets"},
		{"no packet after the refusal", mruWhole + mruFirst + mruSecond + mruSecond, "the packet after the refused one"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := productMRUPackets(test.log)
			if err == nil {
				t.Fatal("the capture was accepted")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("refused with %q, want %q", err, test.want)
			}
		})
	}
}

// TestProductNoPathMTU refuses the route of a traffic host that would fragment
// in the place of VPP.
func TestProductNoPathMTU(t *testing.T) {
	const clean = `[{"dst":"10.20.0.2","gateway":"198.19.40.2","dev":"eth0","prefsrc":"198.19.40.4","flags":[],"uid":0,"cache":[]}]`
	if err := productNoPathMTU(clean, "198.19.40.2"); err != nil {
		t.Fatal(err)
	}
	learned := strings.Replace(clean, `"cache":[]`, `"cache":[],"metrics":[{"mtu":1400}]`, 1)
	if err := productNoPathMTU(learned, "198.19.40.2"); err == nil {
		t.Fatal("a learned path MTU was accepted")
	}
	if err := productNoPathMTU(clean, "198.19.40.3"); err == nil {
		t.Fatal("a route around VPP was accepted")
	}
}
