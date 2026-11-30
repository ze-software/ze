//go:build ze_l2tp

package pppoe

import (
	"strings"
	"testing"
)

const judgeAccessText = `Mon Nov 30 10:00:00 2026
	Packet-Type = Access-Request
	User-Name = "alice"
	NAS-Port = 7
	NAS-Port-Id = "bng1:3.7"
	Timestamp = 1764496800

`

func judgeRecordText(status, counters, tail string) string {
	return "Mon Nov 30 10:00:01 2026\n" +
		"\tAcct-Status-Type = " + status + "\n" +
		"\tAcct-Session-Id = \"3-7-1a2b3c-1\"\n" +
		"\tNAS-Port = 7\n" +
		"\tNAS-Port-Id = \"bng1:3.7\"\n" +
		"\tCalling-Station-Id = \"02:42:ac:1e:00:04\"\n" +
		"\tClass = 0x7a652d7070706f652d636c617373\n" +
		"\tClass = 0x00ff7f80\n" +
		counters + tail +
		"\tTimestamp = 1764496801\n\n"
}

func judgeCountersText(octets, packets string) string {
	return "\tAcct-Input-Octets = " + octets + "\n\tAcct-Output-Octets = " + octets +
		"\n\tAcct-Input-Packets = " + packets + "\n\tAcct-Output-Packets = " + packets + "\n"
}

func judgeGoodText() string {
	return judgeRecordText(acctStatusStart, "", "") +
		judgeRecordText(acctStatusInterim, judgeCountersText("10300", "11"), "") +
		judgeRecordText(acctStatusStop, judgeCountersText("20600", "21"), "\tAcct-Terminate-Cause = User-Request\n")
}

// VALIDATES: judgeAccounting accepts the one accounting session FreeRADIUS
// records for a PPPoE subscriber, and refuses each way the session can be
// wrong: no counters (the counter source PPPoE registers is gone), two
// Starts, a Class rewritten, another session's id, a label other than the
// Access-Request's, a Gigawords attribute with no wrap, a Stop that counts no
// second round, and a Stop with another cause.
// PREVENTS: a checker that passes a red lab run, judged here on detail text
// in the format rlm_detail writes, so a wrong checker shows in one unit run.
func TestJudgeAccountingFreeRADIUSDetail(t *testing.T) {
	facts := accountingFacts{sid: 7, ifindex: 3, clientMAC: "02:42:ac:1e:00:04"}
	good := judgeGoodText()
	cases := []struct {
		name, text, want string
	}{
		{"one session", good, ""},
		{"no counters", judgeRecordText(acctStatusStart, "", "") +
			judgeRecordText(acctStatusInterim, "", "") +
			judgeRecordText(acctStatusStop, "", "\tAcct-Terminate-Cause = User-Request\n"),
			"carries no Acct-Input-Octets"},
		{"two starts", judgeRecordText(acctStatusStart, "", "") + good, "want one Start"},
		{"class rewritten", strings.Replace(good, "0x00ff7f80", "0x3f3f", 1), "carried Class"},
		{"another session", strings.Replace(good, `"3-7-1a2b3c-1"`, `"3-7-1a2b3c-2"`, 2), "two accounting sessions"},
		{"label", strings.Replace(good, `"bng1:3.7"`, `"bng1:3.8"`, 1), "NAS-Port-Id"},
		{"gigawords", strings.Replace(good, "\tAcct-Terminate-Cause",
			"\tAcct-Input-Gigawords = 1\n\tAcct-Terminate-Cause", 1), "no count reached"},
		{"stop counts one round", strings.Replace(good, `20600`, `10300`, 2), "fewer than the 20560"},
		{"cause", strings.Replace(good, "User-Request", "NAS-Request", 1), "Acct-Terminate-Cause"},
	}
	access := parseDetailRecords(judgeAccessText)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := judgeAccounting(facts, parseDetailRecords(tc.text), access)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("judgeAccounting = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("judgeAccounting = %v, want an error containing %q", err, tc.want)
			}
		})
	}
}
