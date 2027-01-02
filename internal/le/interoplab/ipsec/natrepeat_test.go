package ipsec

import (
	"strings"
	"testing"
)

// natAnswerListing is the box's raw PREROUTING chain while the drop is in place, in the
// form of `iptables -L -v -x -n`: a rule with no target leaves that column blank. The
// first port saw two answers of 89 octets and one NAT keepalive.
const natAnswerListing = `Chain PREROUTING (policy ACCEPT 40 packets, 5120 bytes)
    pkts      bytes target     prot opt in     out     source               destination
       3      207            udp  --  *      *       172.28.0.2           172.28.0.7           udp dpt:14500
       1       29            udp  --  *      *       172.28.0.2           172.28.0.7           udp dpt:14501
       9      999 DROP       udp  --  *      *       172.28.0.2           172.28.0.7           udp dpt:14500
`

// VALIDATES: each port's counting rule is read, never the drop rule beside it, and a NAT
// keepalive alone is not an IKE message.
// PREVENTS: a listing without the rule reading as zero packets at the old port, which is
// the very thing the scenario asserts.
func TestParseNATPortCounter(t *testing.T) {
	first, err := parseNATPortCounter(natAnswerListing, natFirstPort)
	if err != nil {
		t.Fatal(err)
	}
	if want := (natPortCounter{packets: 3, octets: 207}); first != want {
		t.Fatalf("first port = %s, want %s", first, want)
	}
	if !first.carriesIKE() {
		t.Fatalf("%s holds two answers and was read as keepalives alone", first)
	}
	second, err := parseNATPortCounter(natAnswerListing, natSecondPort)
	if err != nil {
		t.Fatal(err)
	}
	if want := (natPortCounter{packets: 1, octets: 29}); second != want {
		t.Fatalf("second port = %s, want %s", second, want)
	}
	if second.carriesIKE() {
		t.Fatalf("one keepalive (%s) was read as an IKE message", second)
	}
	rows := strings.Split(natAnswerListing, "\n")
	for name, refused := range map[string]string{
		"empty answer":        "",
		"no rule":             strings.Join(rows[:2], "\n"),
		"drop rule alone":     strings.Join([]string{rows[0], rows[1], rows[4]}, "\n"),
		"unreadable counters": strings.ReplaceAll(natAnswerListing, "       3      207", "       x      207"),
	} {
		if counter, err := parseNATPortCounter(refused, natFirstPort); err == nil {
			t.Errorf("%s: read as %s", name, counter)
		}
	}
}

// VALIDATES: the held request is the first one charon repeats after the mark, and only
// its own repeats are counted.
// PREVENTS: a repeat from before the drop, or of another request, standing for it.
func TestHeldRequestID(t *testing.T) {
	const logs = "06[IKE] retransmit 1 of request with message ID 1\n" +
		"07[IKE] retransmit 1 of request with message ID 12\n" +
		"08[IKE] retransmit 2 of request with message ID 12\n"
	if id := heldRequestID(logs, 1); id != "12" {
		t.Fatalf("held request = %q, want 12", id)
	}
	if id := heldRequestID(logs, 3); id != "" {
		t.Fatalf("held request = %q with no repeat after the mark", id)
	}
	if count := repeatsOf(logs, "12"); count != 2 {
		t.Fatalf("repeats of 12 = %d, want 2", count)
	}
	if count := repeatsOf(logs, "1"); count != 1 {
		t.Fatalf("repeats of 1 = %d, want 1", count)
	}
}

// VALIDATES: the verdict passes only when charon read response N and the box counted an
// IKE message toward the new port and none toward the old one.
// PREVENTS: a keepalive toward the old port reading as the defect, and the defect, or a
// request of Ze's own that carries the same ID, reading as a pass.
func TestRepeatOutcomeVerdict(t *testing.T) {
	const (
		repeat      = "06[IKE] retransmit 1 of request with message ID 7\n08[IKE] retransmit 2 of request with message ID 7\n"
		answer      = "09[ENC] parsed INFORMATIONAL response 7 [ ]\n"
		otherAnswer = "09[ENC] parsed INFORMATIONAL response 71 [ ]\n"
		zeRequest   = "09[ENC] parsed INFORMATIONAL request 7 [ ]\n"
		givesUp     = "10[IKE] giving up after 5 retransmits\n"

		pass     = ""
		oldPort  = "at port 14500, which strongSwan left"
		noAnswer = "read no answer to request 7"
	)
	none := natPortCounter{}
	keepalive := natPortCounter{packets: 1, octets: natKeepaliveOctets}
	message := natPortCounter{packets: 1, octets: 89}
	both := natPortCounter{packets: 2, octets: 89 + natKeepaliveOctets}

	for _, tc := range []struct {
		name          string
		logs          string
		first, second natPortCounter
		settled       bool
		want          string
	}{
		{"answered at the new port", repeat + answer, none, message, true, pass},
		{"answered, with a keepalive to the old port", repeat + answer, keepalive, message, true, pass},
		{"answered at the old port", repeat, message, none, true, oldPort},
		{"answered at the old port beside a keepalive", repeat, both, none, true, oldPort},
		{"answered at both ports", repeat + answer, message, message, true, oldPort},
		{"answered, but never counted", repeat + answer, none, keepalive, true, "counted none toward port 14501"},
		{"nothing yet", repeat, keepalive, none, false, noAnswer},
		{"the answer to another request", repeat + otherAnswer, none, message, false, noAnswer},
		{"a request of Ze's own with the same ID", repeat + zeRequest, none, message, false, noAnswer},
		{"charon gave up", repeat + givesUp, none, none, true, "gave up on request 7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outcome := readRepeatOutcome(tc.logs, "7", 1, tc.first, tc.second)
			if outcome.repeats != 1 {
				t.Fatalf("repeats = %d, want the one after the move", outcome.repeats)
			}
			if outcome.settled() != tc.settled {
				t.Errorf("settled = %t, want %t: %s", outcome.settled(), tc.settled, outcome)
			}
			err := outcome.verdict()
			if tc.want == pass {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("passed, want a refusal that says %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("refusal %q does not say %q", err, tc.want)
			}
		})
	}
	unrepeated := readRepeatOutcome(repeat, "7", 2, message, none)
	if unrepeated.settled() {
		t.Errorf("an answer to the old port settled the outcome before any repeat after the move: %s", unrepeated)
	}
}

// VALIDATES: the moved mapping is found at its own port, and a listing of the old mapping
// does not stand for it.
// PREVENTS: a repeat that still left from the old port being judged as one from the new.
func TestConntrackMappingMatchesThePort(t *testing.T) {
	const moved = "udp      17 29 src=172.28.0.3 dst=172.28.0.2 sport=4500 dport=4500 src=172.28.0.2 dst=172.28.0.7 sport=4500 dport=14501 mark=0 use=1"
	const listing = moved + "\nconntrack v1.4.8 (conntrack-tools): 1 flow entries have been shown.\n"
	mapped, err := conntrackMapping(listing, natSecondPort)
	if err != nil {
		t.Fatal(err)
	}
	if mapped != moved {
		t.Fatalf("mapping = %q, want the moved flow", mapped)
	}
	mapped, err = conntrackMapping(strings.ReplaceAll(listing, "14501", "14500"), natSecondPort)
	if err != nil {
		t.Fatal(err)
	}
	if mapped != "" {
		t.Fatalf("mapping = %q, want none for a flow on the old port", mapped)
	}
}
