//go:build ze_bgp && ze_ssh && ze_telemetry && ze_web

// Design: docs/contributing/gh-pages.md -- a lab config is appended to the one ze init wrote
// Related: scenarios.go -- importScenarioConfig, which merges the two

// The constraint names the gate of each block the lab configs hold: a build
// without one of them has no schema for its block and cannot parse the file.

package siteterminaldemo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // registers ze init and the schema of every block
	"github.com/ze-software/ze/internal/core/env"
)

// initializedConfig answers the ze.conf that `ze init` writes for the answers
// every demo gives it, through ze's own root handler.
func initializedConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZE_CONFIG_DIR", dir)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	inputPath := filepath.Join(t.TempDir(), "init.input")
	if err := os.WriteFile(inputPath, []byte(initText(demoPassword)), 0o600); err != nil {
		t.Fatal(err)
	}
	input, err := os.Open(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	terminal := os.Stdin
	os.Stdin = input
	t.Cleanup(func() {
		os.Stdin = terminal
		_ = input.Close()
	})

	handler := registry.LookupRoot(commandInit)
	if handler == nil {
		t.Fatalf("ze has no %q root command", commandInit)
	}
	if code := handler(nil, nil); code != 0 {
		t.Fatalf("ze init exited %d", code)
	}
	store, err := storage.Open(dir)
	if err != nil {
		t.Fatalf("open the initialized store: %v", err)
	}
	defer store.Close() //nolint:errcheck // test read handle
	active, err := storage.ReadActiveConfig(store, zeConfigFile)
	if err != nil {
		t.Fatalf("read the initialized %s: %v", zeConfigFile, err)
	}
	return string(active)
}

// VALIDATES: the config each lab starts its daemon with holds one SSH listener,
// the one `ze init` wrote, and no listener conflict.
// PREVENTS: a lab config that names the same endpoint `server main` beside the
// `server local` of ze init, which the daemon refuses ("listener conflict: ssh
// local and ssh main"). zefs-config, traceroute and health-reports stopped
// there.
// Method: append each lab config to the one ze init writes, as
// importScenarioConfig does, and collect the listeners of the merged config.
func TestScenarioConfigsKeepTheInitializedSSHListener(t *testing.T) {
	initialized := initializedConfig(t)
	paths, err := filepath.Glob(filepath.Join(repoDemoRoot, "*", "ze.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatalf("no lab ze.conf under %s", repoDemoRoot)
	}
	paths = append(paths, filepath.Join(repoDemoRoot, "rbac", "rbac.conf"))
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(filepath.Dir(path)), func(t *testing.T) {
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			tree, err := config.ParseTreeForValidation(initialized + string(source))
			if err != nil {
				t.Fatalf("parse the merged config: %v", err)
			}
			listeners := config.CollectListeners(tree, schema)
			if err := config.ValidateListenerConflicts(listeners); err != nil {
				t.Errorf("the daemon refuses the merged config: %v", err)
			}
			// Port 2222 is the one initText answers: a merged config that lost
			// the listener would have no conflict either.
			const sshPort = 2222
			held := 0
			for i := range listeners {
				if listeners[i].Port == sshPort {
					held++
				}
			}
			if held != 1 {
				t.Errorf("the merged config holds %d listeners on port %d, want the one ze init wrote", held, sshPort)
			}
		})
	}
}
