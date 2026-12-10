// VALIDATES: the packet-capture pure formatters — formatTCPFlags decodes the TCP
// flag byte into a fixed-order name list, captureFirstCount pulls a positive
// "| first N" from the pipe chain, and joinFilterParts space-joins BPF parts.
// PREVENTS: a mis-decoded TCP flag set in capture output, a bad/zero count filter
// silently disabling the limit, or a malformed joined filter expression.

//go:build linux

package cmd

import (
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

func TestFormatTCPFlags(t *testing.T) {
	for _, tc := range []struct {
		b    byte
		want string
	}{
		{0x00, "[]"},
		{0x02, "[SYN]"},
		{0x10, "[ACK]"},
		{0x12, "[SYN,ACK]"},     // SYN|ACK
		{0x11, "[ACK,FIN]"},     // ACK|FIN (0x10|0x01)
		{0x13, "[SYN,ACK,FIN]"}, // SYN|ACK|FIN (0x02|0x10|0x01)
		{0x18, "[ACK,PSH]"},     // ACK|PSH
		{0xFF, "[SYN,ACK,FIN,RST,PSH,URG]"},
	} {
		if got := formatTCPFlags(tc.b); got != tc.want {
			t.Errorf("formatTCPFlags(%#02x) = %q, want %q", tc.b, got, tc.want)
		}
	}
}

func TestCaptureFirstCount(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		want    int
		refused bool
	}{
		{"present", []string{"5"}, 5, false},
		{"large", []string{"42"}, 42, false},
		{"missing count", nil, 0, true},
		{"non-numeric", []string{"abc"}, 0, true},
		{"zero", []string{"0"}, 0, true},
		{"negative", []string{"-3"}, 0, true},
	} {
		ops := []command.PipeOperation{{Name: pipeOpFirst, Args: tc.args}}
		got, present, err := captureFirstCount(ops, "show capture")
		if tc.refused {
			if err == nil {
				t.Errorf("%s: captureFirstCount(| first %v) = %d, want a refusal", tc.name, tc.args, got)
				continue
			}
			// The refusal is an operator error whose fix is the command with a
			// count it accepts.
			if fix := err.Fix(); fix != "show capture | first 100" {
				t.Errorf("%s: refusal fix = %q, want %q", tc.name, fix, "show capture | first 100")
			}
			continue
		}
		if err != nil || !present || got != tc.want {
			t.Errorf("%s: captureFirstCount(| first %v) = %d, %v, %v; want %d, true, nil", tc.name, tc.args, got, present, err, tc.want)
		}
	}
	if got, present, err := captureFirstCount(nil, "show capture"); err != nil || present || got != 0 {
		t.Errorf("absent: captureFirstCount(nil) = %d, %v, %v; want 0, false, nil (every message)", got, present, err)
	}
}

func TestJoinFilterParts(t *testing.T) {
	if got := joinFilterParts(nil); got != "" {
		t.Errorf("empty = %q, want \"\"", got)
	}
	if got := joinFilterParts([]string{"tcp", "and", "port", "179"}); got != "tcp and port 179" {
		t.Errorf("join = %q, want %q", got, "tcp and port 179")
	}
}
