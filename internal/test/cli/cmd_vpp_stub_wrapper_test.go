// Design: docs/functional-tests.md -- CmdVPPStub CLI wrapper contract.

package cli

import "testing"

func TestCmdVPPStubCLIValidation(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want int
	}{
		{name: "missing required flags", args: nil, want: 2},
		{name: "missing log flag", args: []string{"--socket", "s.sock"}, want: 2},
		{name: "extra positional arg", args: []string{"--socket", "s.sock", "--log", "l.jsonl", "extra"}, want: 2},
		{name: "stats per-node without socket", args: []string{"--socket", "s.sock", "--log", "l.jsonl", "--stats-per-node-counters"}, want: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CmdVPPStub(tc.args); got != tc.want {
				t.Fatalf("CmdVPPStub(%v) = %d, want %d", tc.args, got, tc.want)
			}
		})
	}
}
