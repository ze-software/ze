package fixture

import "testing"

// TestCLIVerbDaemonDispatchMasksOnlyNumbers asks which differences between two
// renderings of live counters the fixture's readers let pass.
//
// VALIDATES: counters that moved, and the column width they change, compare
// equal, as text and as JSON.
// PREVENTS: a mask that also hides another interface, field or row, so the two
// forms of one command could differ and the fixture still pass.
func TestCLIVerbDaemonDispatchMasksOnlyNumbers(t *testing.T) {
	for _, test := range []struct {
		name         string
		reads        func(string) (string, error)
		first, later string
		equal        bool
	}{
		{"text counter", uiCliVerbDaemonDispatchMaskedText, "name  rx-errors\neth0  9\n", "name  rx-errors\neth0  10\n", true},
		{"text column width", uiCliVerbDaemonDispatchMaskedText, "eth0  9   1\n", "eth0  9999  1\n", true},
		{"text interface", uiCliVerbDaemonDispatchMaskedText, "eth0  9\n", "eth1  9\n", false},
		{"text row", uiCliVerbDaemonDispatchMaskedText, "eth0  9\n", "eth0  9\neth1  9\n", false},
		{"text column", uiCliVerbDaemonDispatchMaskedText, "eth0  9\n", "eth0  9  9\n", false},
		{"json counter", uiCliVerbDaemonDispatchMaskedJSON, `[{"name":"lo","rx":1}]`, `[{"name":"lo","rx":22}]`, true},
		{"json interface", uiCliVerbDaemonDispatchMaskedJSON, `[{"name":"lo","rx":1}]`, `[{"name":"eth0","rx":1}]`, false},
		{"json field", uiCliVerbDaemonDispatchMaskedJSON, `[{"name":"lo","rx":1}]`, `[{"name":"lo","tx":1}]`, false},
		{"json nested field", uiCliVerbDaemonDispatchMaskedJSON, `{"a":{"rx":1}}`, `{"a":{"rx":1,"tx":1}}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			first, err := test.reads(test.first)
			if err != nil {
				t.Fatal(err)
			}
			later, err := test.reads(test.later)
			if err != nil {
				t.Fatal(err)
			}
			if (first == later) != test.equal {
				t.Errorf("equal = %v, want %v:\n%s\n%s", first == later, test.equal, first, later)
			}
		})
	}
	if _, err := uiCliVerbDaemonDispatchMaskedText(" \n"); err == nil {
		t.Error("a command that printed nothing was read as an answer")
	}
}
