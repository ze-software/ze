// Design: docs/architecture/appliance/on-device-installer.md -- shared reformat kernel argument

package installarg

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/gptdisk"
)

func TestInstallargParsesIntoTheGptdiskAnswer(t *testing.T) {
	cases := []struct {
		raw      string
		wantMode Mode
		wantAns  gptdisk.ReformatAnswer
		wantOK   bool
		wantStr  string
	}{
		{raw: "", wantMode: ModeRefuse, wantAns: gptdisk.ReformatRefuse, wantOK: true, wantStr: "ze.reformat=refuse"},
		{raw: ValueAccept, wantMode: ModeAccept, wantAns: gptdisk.ReformatAccept, wantOK: true, wantStr: "ze.reformat=accept"},
		{raw: ValueRefuse, wantMode: ModeRefuse, wantAns: gptdisk.ReformatRefuse, wantOK: true, wantStr: "ze.reformat=refuse"},
		{raw: ValueAsk, wantMode: ModeAsk, wantAns: gptdisk.ReformatAnswerUnspecified, wantOK: false, wantStr: "ze.reformat=ask"},
	}

	for _, tc := range cases {
		got, err := Parse(tc.raw)
		if err != nil {
			t.Fatalf("Parse(%q): unexpected error: %v", tc.raw, err)
		}
		if got == ModeUnspecified {
			t.Fatalf("Parse(%q) returned ModeUnspecified", tc.raw)
		}
		if got != tc.wantMode {
			t.Fatalf("Parse(%q) = %v, want %v", tc.raw, got, tc.wantMode)
		}
		ans, ok := got.ToReformatAnswer()
		if ok != tc.wantOK {
			t.Fatalf("Parse(%q).ToReformatAnswer() ok = %v, want %v", tc.raw, ok, tc.wantOK)
		}
		if ans != tc.wantAns {
			t.Fatalf("Parse(%q).ToReformatAnswer() = %v, want %v", tc.raw, ans, tc.wantAns)
		}
		if tc.wantOK && ans == gptdisk.ReformatAnswerUnspecified {
			t.Fatalf("Parse(%q) yielded zero gptdisk.ReformatAnswer", tc.raw)
		}
		if cmd := FormatCmdline(got); cmd != tc.wantStr {
			t.Fatalf("FormatCmdline(%v) = %q, want %q", got, cmd, tc.wantStr)
		}
	}

	// ParseFlag defaults.
	isoDefault, err := ParseFlag("", DefaultISO)
	if err != nil || isoDefault != ModeAsk {
		t.Fatalf("ParseFlag(\"\", DefaultISO) = (%v, %v), want (ModeAsk, nil)", isoDefault, err)
	}
	pxeDefault, err := ParseFlag("", DefaultPXE)
	if err != nil || pxeDefault != ModeRefuse {
		t.Fatalf("ParseFlag(\"\", DefaultPXE) = (%v, %v), want (ModeRefuse, nil)", pxeDefault, err)
	}
	if _, err := ParseFlag("", ModeUnspecified); !errors.Is(err, ErrInvalidMode) {
		t.Fatalf("ParseFlag(\"\", ModeUnspecified) err = %v, want ErrInvalidMode", err)
	}

	// FormatCmdline never emits empty value for ModeUnspecified.
	if got := FormatCmdline(ModeUnspecified); got != "ze.reformat=refuse" {
		t.Fatalf("FormatCmdline(ModeUnspecified) = %q, want ze.reformat=refuse", got)
	}

	// Invalid spellings refused with fix listing all three values.
	for _, bad := range []string{"maybe", "yes", "no", "ACCEPT", " accept"} {
		_, err := Parse(bad)
		if !errors.Is(err, ErrInvalidMode) {
			t.Fatalf("Parse(%q) err = %v, want ErrInvalidMode", bad, err)
		}
		for _, word := range []string{ValueAccept, ValueRefuse, ValueAsk} {
			if !strings.Contains(err.Error(), word) {
				t.Fatalf("Parse(%q) err = %q, missing %q", bad, err.Error(), word)
			}
		}
	}
}
