package vpp

import (
	"bytes"
	"strings"
	"testing"
)

// VALIDATES: AC-15: `ze vpp bundle unpack` gets the refusal of any unknown action,
// which names exec and info, exits 1 and prints nothing to standard output.
// PREVENTS: an unpack action that comes back, or one that has a refusal of its own.
func TestUnpackIsAnUnknownAction(t *testing.T) {
	for _, action := range []string{"unpack", "no-such-action"} {
		t.Run(action, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runVPPCommand([]string{"bundle", action}, &stdout, &stderr); code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			want := "error: unknown vpp bundle action \"" + action + "\"\n" +
				"only 'exec' and 'info' are supported under 'ze vpp bundle'\n" +
				"fix: ze vpp bundle info\n"
			if !strings.HasPrefix(stderr.String(), want) {
				t.Errorf("the command says:\n%s\nwant:\n%s", stderr.String(), want)
			}
			if stdout.Len() != 0 {
				t.Errorf("standard output holds %q", stdout.String())
			}
		})
	}
}
