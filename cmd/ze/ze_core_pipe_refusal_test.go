// Design: docs/architecture/api/commands.md -- ze pipe tests
// Related: ze_core_pipe.go -- runPipe, pipeShellArg

//go:build ze_core

package main

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
)

// VALIDATES: with no DNS server, `ze pipe resolve` names commands that act on
// a pipe, and a chain holding `|` is quoted so the shell passes it to ze whole.
// PREVENTS: the refusal sending a pipe user to `ze cli --host`, or printing a
// chain that the shell would split into another program.
func TestRunPipeResolveRefusalNamesPipeCommands(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"one operator", []string{"resolve"}, `auto" pipe resolve` + "\n"},
		{"chain", []string{"resolve", "|", "json", "compact"}, `auto" pipe 'resolve | json compact'` + "\n"},
		{"chain holding quotes", []string{"resolve | match 'edge one'"}, `auto" pipe 'resolve | match '"'"'edge one'"'"''` + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ze.config.dir", t.TempDir())
			unsetEnvForTest(t, "ZE_CONFIG_DIR")
			unsetEnvForTest(t, "ze.system.name-server")
			unsetEnvForTest(t, "ZE_SYSTEM_NAME_SERVER")
			env.ResetCache()
			t.Cleanup(env.ResetCache)
			command.SetPTRResolver(nil)
			t.Cleanup(func() { command.SetPTRResolver(nil) })
			t.Cleanup(network.RegisterDNSClient(nil))

			stdout, stderr, code := runPipeCaptured(t, `{"ip":"192.0.2.1"}`, tc.args)
			if code != 1 || stdout != "" {
				t.Fatalf("unexpected result: code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			for _, want := range []string{
				"reverse lookup does not resolve: no DNS server is configured\n",
				"fix: " + pipeWithoutNames + "\n",
				tc.want,
				"ze config import-host-dns",
			} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr = %q, want %q", stderr, want)
				}
			}
			if strings.Contains(stderr, "ze cli") {
				t.Errorf("stderr = %q names a command that acts on no pipe", stderr)
			}
		})
	}
}
