// Design: docs/architecture/plugin/plugin-system.md -- the data-plane writer boot adds
// Related: main.go -- runYANGConfig reads the data plane for the plugin server

package hub

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestStartReadsTheRegisteredDataPlaneSelector starts the daemon with a route
// producer whose data plane has no writer, so the start always refuses and says
// which data plane it read. The NUL sentinel stops a start that wrongly
// succeeds, so it fails the test instead of hanging it.
//
// VALIDATES: the start reads the data plane through the registered selector, as
// a reload does, and reports a selector nobody registered.
// PREVENTS: a start that chooses the FIB plugin from another reader than reload.
// MUTATION: in runYANGConfig, set DataPlane to "kernel" (first case red) or
// leave DataPlaneRefusal out (second case red).
func TestStartReadsTheRegisteredDataPlaneSelector(t *testing.T) {
	const plane = "hub-fixture-plane"
	for _, tc := range []struct {
		name     string
		selector bool
		want     string
	}{
		{"registered selector", true, `data plane "` + plane + `"`},
		{"no registered selector", false, config.ErrNoPrimaryDataPlane.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previousServer := registry.GetPluginServer()
			isolateRegistry(t)
			t.Cleanup(func() { registry.SetPluginServer(previousServer) })
			pinLogEnv(t)
			pinConfigDir(t)

			producer := registry.Registration{
				Name: "hub-route-producer", Description: "route producer of the data-plane start test",
				RunEngine: func(net.Conn) int { return 0 }, CLIHandler: func([]string) int { return 0 },
				NeedsDataPlane: true, ConfigRoots: []string{"interface"},
			}
			if tc.selector {
				producer.DataPlaneSelector = &registry.DataPlaneSelector{
					LeafPath: "/interface/backend", Roots: []string{"interface"}, SelectsDataPlane: true,
					RegisteredBackends: func() []string { return []string{plane} },
				}
			}
			if err := registry.Register(producer); err != nil {
				t.Fatal(err)
			}

			path := filepath.Join(t.TempDir(), "stdin.conf")
			if err := os.WriteFile(path, []byte("interface { backend "+plane+"; }\n\x00"), 0o600); err != nil {
				t.Fatal(err)
			}
			input, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			original := os.Stdin
			os.Stdin = input
			t.Cleanup(func() {
				os.Stdin = original
				if err := input.Close(); err != nil {
					t.Errorf("close test stdin: %v", err)
				}
			})

			store := storage.BindConfigSource(newTestStore(t), "-", storage.ConfigSourceStdin)
			code, written := stderrDuringRun(t, func() int {
				return Run(store, "-", nil, 0, -1, false, "", false, "", "")
			})
			if code != 1 {
				t.Errorf("Run returned %d, want 1: %s", code, written)
			}
			if !strings.Contains(written, tc.want) {
				t.Errorf("the refused start does not say %q: %s", tc.want, written)
			}
		})
	}
}
