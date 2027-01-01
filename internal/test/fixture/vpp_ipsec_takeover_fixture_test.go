package fixture

import (
	"strings"
	"testing"
)

func takeoverSPD(isAdd bool, spdID, retval float64) plugin16VPPEntry {
	return plugin16VPPEntry{Message: vppMsgIPsecSPDAddDel, Fields: map[string]any{
		"is_add": isAdd, "spd_id": spdID, vppFieldRetval: retval,
	}}
}

func takeoverBinding(isAdd bool, swIfIndex, spdID, retval float64) plugin16VPPEntry {
	return plugin16VPPEntry{Message: vppMsgIPsecSPDBinding, Fields: map[string]any{
		"is_add": isAdd, "sw_if_index": swIfIndex, "spd_id": spdID, vppFieldRetval: retval,
	}}
}

func takeoverWantError(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		return
	}
	if err == nil {
		t.Fatalf("accepted, want an error with %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q, want %q in it", err, want)
	}
}

// VALIDATES: the log judge accepts only a next ze that keeps the one SPD, on its interface.
// PREVENTS: a second SPD, an unbind or a move of the SPD passing as a takeover.
func TestJudgeVPPTakeoverLog(t *testing.T) {
	const ze = 1_000_000_000
	first := []plugin16VPPEntry{
		{Message: "create_loopback", Fields: map[string]any{"sw_if_index": float64(1)}},
		takeoverSPD(true, ze, 0),
		takeoverBinding(true, 1, ze, 0),
	}
	for _, tc := range []struct {
		name     string
		next     []plugin16VPPEntry
		killedAt int
		want     string
	}{
		{"nothing sent", nil, 3, ""},
		{"a refused add changes nothing", []plugin16VPPEntry{takeoverSPD(true, ze, -116)}, 3, ""},
		{"a second SPD", []plugin16VPPEntry{takeoverSPD(true, 2, 0)}, 3, "VPP holds the SPDs"},
		{"an unbind and a bind", []plugin16VPPEntry{takeoverBinding(false, 1, ze, 0), takeoverBinding(true, 1, ze, 0)}, 3, "took the SPD off"},
		{"the SPD deleted and made again", []plugin16VPPEntry{takeoverSPD(false, ze, 0), takeoverSPD(true, ze, 0), takeoverBinding(true, 1, ze, 0)}, 3, "took the SPD off"},
		{"another interface too", []plugin16VPPEntry{takeoverBinding(true, 2, ze, 0)}, 3, "VPP has SPDs on the interfaces"},
		{"no binding at the kill", nil, 2, "when ze was killed, want one"},
		{"a log of another VPP", nil, 4, "another VPP wrote it"},
		{"a line without its retval", []plugin16VPPEntry{{Message: vppMsgIPsecSPDAddDel, Fields: map[string]any{"is_add": true, "spd_id": float64(ze)}}}, 3, "without retval"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := append(append([]plugin16VPPEntry{}, first...), tc.next...)
			takeoverWantError(t, judgeVPPTakeoverLog(entries, tc.killedAt), tc.want)
		})
	}
}

// VALIDATES: the refusal that the test reports is one that VPP gave.
// PREVENTS: a red that blames VPP for an SPD that it accepted.
func TestLastVPPSPDRefusal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []plugin16VPPEntry
		want    string
	}{
		{"none", []plugin16VPPEntry{takeoverSPD(true, 1, 0), takeoverBinding(true, 1, 1, 0)}, ""},
		{"a refused delete is no refused add", []plugin16VPPEntry{takeoverSPD(false, 1, -6)}, ""},
		{"the number is in use", []plugin16VPPEntry{takeoverSPD(true, 1_000_000_000, -116)}, "VPP refused ipsec_spd_add_del for SPD 1000000000 with retval -116"},
		{"the interface has an SPD", []plugin16VPPEntry{takeoverSPD(true, 2, 0), takeoverBinding(true, 1, 2, -12)}, "VPP refused ipsec_interface_add_del_spd for SPD 2 with retval -12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := lastVPPSPDRefusal(tc.entries)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("refusal = %q, want %q", got, tc.want)
			}
		})
	}
}

// VALIDATES: the view is accepted with the four final entries on the WAN interface alone.
// PREVENTS: rules that ze lists but does not hold passing as rules in force.
func TestJudgeVPPTakeoverPolicies(t *testing.T) {
	final := `{"spd":"loop0","role":"catch-all"}`
	three := final + "," + final + "," + final
	for _, tc := range []struct{ name, answer, want string }{
		{"four finals and an IKE entry", `[` + three + `,` + final + `,{"spd":"loop0","role":"ike-bypass"}]`, ""},
		{"no entry", `[]`, "0 final entries"},
		{"one final short", `[` + three + `]`, "3 final entries"},
		{"an SPD that is not bound", `[` + three + `,{"spd":"vpp-spd-1000000000","role":"catch-all"}]`, "not on loop0"},
		{"an entry ze does not know", `[` + three + `,` + final + `,{"spd":"loop0","role":"unknown"}]`, "does not know"},
		{"not JSON", `cannot read`, "read the policy view"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			takeoverWantError(t, judgeVPPTakeoverPolicies(tc.answer), tc.want)
		})
	}
}
