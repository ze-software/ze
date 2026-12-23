package sysctl

import "testing"

// VALIDATES: ParseInteger reads what Linux reads as a number under /proc/sys, and refuses the
// other forms that Go reads (kernel/sysctl.c proc_get_long, v7.3).
// PREVENTS: `ip_forward 0x1`, which the kernel takes, refused at a commit, and 0b1 accepted.
// MUTATION: strconv.ParseInt(text, 0, 64) in its place accepts the last four; strconv.Atoi
// refuses 0x1 and reads 010 as 10.
func TestParseIntegerReadsWhatLinuxReads(t *testing.T) {
	for text, want := range map[string]int64{
		"0": 0, "1": 1, "-1": -1, "0x1": 1, "0XfF": 255, "-0x10": -16, "010": 8, "00": 0,
		" 2 ": 2, //nolint:gocritic // mapKey: the spaces are what this case tests.
	} {
		got, err := ParseInteger(text)
		if err != nil {
			t.Errorf("ParseInteger(%q): %v", text, err)
			continue
		}
		if got != want {
			t.Errorf("ParseInteger(%q) = %d, want %d", text, got, want)
		}
	}
	for _, text := range []string{"", "-", "yes", "1 2", "0x", "08", "0x-1", "9223372036854775808", "+1", "0b1", "0o1", "1_0"} {
		if got, err := ParseInteger(text); err == nil {
			t.Errorf("ParseInteger(%q) = %d, want an error", text, got)
		}
	}
}
