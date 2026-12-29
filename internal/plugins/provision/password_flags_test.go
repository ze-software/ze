// Design: docs/architecture/provisioning/pxe-staging.md -- remote install credentials

package provision

import (
	"strings"
	"testing"
)

// VALIDATES: the parser refuses both ways to supply an inline password.
// PREVENTS: exposing a target credential in the process list or the refusal.
func TestProvisionRefusesPasswordArguments(t *testing.T) {
	t.Parallel()

	const marker = "synthetic-argv-marker"
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"separate", []string{"--ssh-password", marker}},
		{"attached", []string{"--ssh-password=" + marker}},
		{"stdin-positional", []string{"--ssh-password-stdin", marker}},
		{"stdin-attached", []string{"--ssh-password-stdin=" + marker}},
		{"stdin-true", []string{"--ssh-password-stdin=true"}},
		{"stdin-false", []string{"--ssh-password-stdin=false"}},
		{"stdin-empty", []string{"--ssh-password-stdin="}},
		{"after-separator", []string{"--ssh-password-stdin", "--", marker}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseFlags(tc.args)
			if err == nil {
				t.Fatal("accepted a password in the command arguments")
			}
			if strings.Contains(err.Error(), marker) {
				t.Error("the refusal echoed the supplied password")
			}
			if !strings.Contains(err.Error(), "--ssh-password-stdin") {
				t.Error("the refusal did not name --ssh-password-stdin")
			}
		})
	}
}

// VALIDATES: --ssh-password-stdin takes no argument.
// PREVENTS: consuming the following --ipxe-dir option as a password.
func TestProvisionPasswordStdinFlags(t *testing.T) {
	t.Parallel()

	flags, err := parseFlags([]string{"--ssh-password-stdin", "--ipxe-dir", "images", "--pxe-dir", "serve"})
	if err != nil {
		t.Fatal(err)
	}
	if flags.pxeDir != "serve" {
		t.Errorf("parser stopped before --pxe-dir, got %q", flags.pxeDir)
	}
	if !flags.passwordStdin {
		t.Error("missing request to read the password from stdin")
	}
	if flags.ipxeDir != "images" {
		t.Errorf("--ipxe-dir = %q, want images", flags.ipxeDir)
	}
}
