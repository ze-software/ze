// Design: docs/architecture/cli/output-and-pipes.md -- SSH exec clients forward TTY width via ZE_CLI_WIDTH.
package sshclient

import (
	"strings"
	"testing"
)

// TestExecClientsSendCLIWidthOnlyOnTTY proves both ExecCommandStream and
// ExecCommand send EnvCLIWidth via SSH session env requests when a screen shows
// stdout, clamp values above CLIWidthMax, and omit EnvCLIWidth when none does,
// so output with no reader at a terminal keeps unbounded horizontal width.
//
// VALIDATES: AC-6 sshclient ZE_CLI_WIDTH forwarding contract.
// PREVENTS: ExecCommand or ExecCommandStream sending ZE_CLI_WIDTH when no
// screen shows stdout, or omitting it when one does.
func TestExecClientsSendCLIWidthOnlyOnTTY(t *testing.T) {
	restore := stdoutTTYWidth
	t.Cleanup(func() { stdoutTTYWidth = restore })

	t.Run("non-TTY omits ZE_CLI_WIDTH", func(t *testing.T) {
		stdoutTTYWidth = func() (int, bool) { return 0, false }

		creds, envCh := startFrameEnvServer(t, true)
		var body strings.Builder
		if _, err := ExecCommandStream(creds, frameOptInCommand, &body); err != nil {
			t.Fatalf("ExecCommandStream: %v", err)
		}
		sawEnv := <-envCh
		if got, present := sawEnv[EnvCLIWidth]; present {
			t.Errorf("ExecCommandStream sent %s=%q on non-TTY, want absent", EnvCLIWidth, got)
		}

		creds2, envCh2 := startFrameEnvServer(t, true)
		if _, err := ExecCommand(creds2, frameOptInCommand); err != nil {
			t.Fatalf("ExecCommand: %v", err)
		}
		sawEnv2 := <-envCh2
		if got, present := sawEnv2[EnvCLIWidth]; present {
			t.Errorf("ExecCommand sent %s=%q on non-TTY, want absent", EnvCLIWidth, got)
		}
	})

	t.Run("TTY forwards ZE_CLI_WIDTH on both exec paths", func(t *testing.T) {
		stdoutTTYWidth = func() (int, bool) { return 72, true }

		creds, envCh := startFrameEnvServer(t, true)
		var body strings.Builder
		if _, err := ExecCommandStream(creds, frameOptInCommand, &body); err != nil {
			t.Fatalf("ExecCommandStream: %v", err)
		}
		sawEnv := <-envCh
		if sawEnv[EnvCLIWidth] != "72" {
			t.Errorf("ExecCommandStream sent %s=%q, want 72", EnvCLIWidth, sawEnv[EnvCLIWidth])
		}

		creds2, envCh2 := startFrameEnvServer(t, true)
		if _, err := ExecCommand(creds2, frameOptInCommand); err != nil {
			t.Fatalf("ExecCommand: %v", err)
		}
		sawEnv2 := <-envCh2
		if sawEnv2[EnvCLIWidth] != "72" {
			t.Errorf("ExecCommand sent %s=%q, want 72", EnvCLIWidth, sawEnv2[EnvCLIWidth])
		}
	})

	t.Run("TTY width above CLIWidthMax clamps to CLIWidthMax", func(t *testing.T) {
		stdoutTTYWidth = func() (int, bool) { return CLIWidthMax + 500, true }

		creds, envCh := startFrameEnvServer(t, true)
		if _, err := ExecCommand(creds, frameOptInCommand); err != nil {
			t.Fatalf("ExecCommand: %v", err)
		}
		sawEnv := <-envCh
		if sawEnv[EnvCLIWidth] != "10000" {
			t.Errorf("ExecCommand sent %s=%q, want 10000", EnvCLIWidth, sawEnv[EnvCLIWidth])
		}
	})
}
