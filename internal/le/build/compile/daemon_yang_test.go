// Design: docs/architecture/config/yang-config-design.md -- built-in YANG build freshness.

package buildcompile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

const (
	dependencyYANG = "internal/component/base/yang/ze-base-conf.yang"
	daemonYANG     = "internal/component/edge/yang/ze-edge-conf.yang"
	includedYANG   = "internal/component/edge/yang/edge-extra.yang"
	obsoleteValue  = "internal/component/edge/yang/compiled.go"
	obsoleteReg    = "internal/component/edge/yang/register.go"
	newDaemonYANG  = "internal/component/other/yang/ze-other-conf.yang"
	cacheManifest  = "internal/component/config/yang/compiled-sources.json"
	compilerSource = "internal/le/yang/glue/cache-fixture.go"
)

// TestDaemonBuildRefusesStaleCompiledYANG checks the build's own compiler
// callback with a real compiled cache.
// VALIDATES: AC-4, the compiler only sees freshly verified YANG outputs.
// PREVENTS: invalid edits and retired generated modules silently reaching ze.
func TestDaemonBuildRefusesStaleCompiledYANG(t *testing.T) {
	// EnvironmentContext can resolve GOFLAGS locally. The test's compiler is
	// the callback below and needs no executable on PATH.
	t.Setenv("GOFLAGS", "-trimpath")
	root := t.TempDir()
	writeDaemonYANGFile(t, root, "go.mod", "module example.test/daemon\n\ngo 1.26\n")
	const dependency = `module ze-base-conf {
		yang-version 1.1;
		namespace "urn:ze:base";
		prefix base;
		typedef label { type string; }
	}`
	const edge = `module ze-edge-conf {
		yang-version 1.1;
		namespace "urn:ze:edge";
		prefix edge;
		import ze-base-conf { prefix base; }
		include edge-extra;
		leaf name { type base:label; }
	}`
	const included = `submodule edge-extra {
		yang-version 1.1;
		belongs-to ze-edge-conf { prefix edge; }
		leaf purpose { type string; }
	}`
	writeDaemonYANGFile(t, root, dependencyYANG, dependency)
	writeDaemonYANGFile(t, root, daemonYANG, edge)
	writeDaemonYANGFile(t, root, includedYANG, included)
	writeDaemonYANGFile(t, root, compilerSource, "package yangglue\n")

	toolchain := parityToolchain(root)
	plan := daemonPlan(toolchain, "amd64", filepath.Join(root, "ze"), "ze_core ze_distro")
	build := func(t *testing.T, wantCode int) {
		t.Helper()
		called := false
		report, code := execute(t.Context(), plan, toolchain, root,
			func(string, []string, string, []string) int {
				called = true
				inputs, refusal := yangglue.CheckDaemonYANGInputs(root)
				require.Nil(t, refusal, "cache at compiler admission")
				require.Contains(t, inputs.Sources, dependencyYANG)
				require.Contains(t, inputs.Sources, compilerSource)
				require.NotContains(t, inputs.Sources, cacheManifest)
				require.NotContains(t, inputs.Sources, obsoleteValue)
				return 0
			})
		require.Equal(t, wantCode, code)
		require.Equal(t, wantCode, report.Code)
		require.Equal(t, wantCode == 0, called, "the daemon compiler callback was invoked")
	}

	t.Run("cold", func(t *testing.T) {
		require.NoFileExists(t, filepath.Join(root, cacheManifest))
		created := compiler.LoaderCreations()
		build(t, 0)
		require.Equal(t, created+1, compiler.LoaderCreations())
	})
	t.Run("current", func(t *testing.T) {
		created := compiler.LoaderCreations()
		build(t, 0)
		require.Equal(t, created, compiler.LoaderCreations())
	})
	t.Run("source and closure changes", func(t *testing.T) {
		for _, path := range []string{daemonYANG, dependencyYANG, includedYANG, newDaemonYANG} {
			t.Run(path, func(t *testing.T) {
				old, err := os.ReadFile(filepath.Join(root, path))
				if path == newDaemonYANG {
					require.ErrorIs(t, err, os.ErrNotExist)
					t.Cleanup(func() {
						require.NoError(t, os.Remove(filepath.Join(root, path)))
					})
				} else {
					require.NoError(t, err)
					t.Cleanup(func() {
						writeDaemonYANGFile(t, root, path, string(old))
					})
				}
				previous := map[string][]byte{}
				for _, output := range []string{obsoleteValue, obsoleteReg, cacheManifest} {
					contents, err := os.ReadFile(filepath.Join(root, output))
					require.NoError(t, err)
					previous[output] = contents
				}
				writeDaemonYANGFile(t, root, path, "module {")
				_, err = yangglue.CheckDaemonYANGInputs(root)
				require.ErrorContains(t, err, path)
				build(t, 1)
				for output, want := range previous {
					contents, err := os.ReadFile(filepath.Join(root, output))
					require.NoError(t, err)
					require.Equal(t, want, contents, output)
				}
				_, err = yangglue.WriteCompiled(root)
				require.ErrorContains(t, err, path)
				build(t, 1)
			})
		}
	})
	t.Run("generated Go changed without source changes", func(t *testing.T) {
		contents, err := os.ReadFile(filepath.Join(root, obsoleteValue))
		require.NoError(t, err)
		writeDaemonYANGFile(t, root, obsoleteValue, string(contents)+"\n// A hand edit.\n")
		_, err = yangglue.CheckDaemonYANGInputs(root)
		require.ErrorContains(t, err, obsoleteValue)
		build(t, 0)
		restored, err := os.ReadFile(filepath.Join(root, obsoleteValue))
		require.NoError(t, err)
		require.Equal(t, contents, restored)
	})
	t.Run("cached registration lost its header", func(t *testing.T) {
		contents, err := os.ReadFile(filepath.Join(root, obsoleteReg))
		require.NoError(t, err)
		writeDaemonYANGFile(t, root, obsoleteReg, "package yang\n")
		_, refusal := yangglue.CheckDaemonYANGInputs(root)
		require.ErrorContains(t, refusal, obsoleteReg)
		build(t, 0)
		restored, err := os.ReadFile(filepath.Join(root, obsoleteReg))
		require.NoError(t, err)
		require.Equal(t, contents, restored)
	})
	t.Run("regeneration after a valid edit", func(t *testing.T) {
		writeDaemonYANGFile(t, root, dependencyYANG, dependency+"\n")
		_, refusal := yangglue.CheckDaemonYANGInputs(root)
		require.ErrorContains(t, refusal, dependencyYANG)
		build(t, 0)
	})
	t.Run("regeneration after a compiler edit", func(t *testing.T) {
		created := compiler.LoaderCreations()
		writeDaemonYANGFile(t, root, compilerSource, "package yangglue\n\n// Edited producer.\n")
		_, refusal := yangglue.CheckDaemonYANGInputs(root)
		require.ErrorContains(t, refusal, compilerSource)
		build(t, 0)
		require.Equal(t, created+1, compiler.LoaderCreations())
	})
	t.Run("regeneration after a whole package removal", func(t *testing.T) {
		require.NoError(t, os.Remove(filepath.Join(root, daemonYANG)))
		require.NoError(t, os.Remove(filepath.Join(root, includedYANG)))
		_, refusal := yangglue.CheckDaemonYANGInputs(root)
		require.ErrorContains(t, refusal, daemonYANG)
		retired := map[string]string{}
		for _, output := range []string{obsoleteValue, obsoleteReg} {
			contents, err := os.ReadFile(filepath.Join(root, output))
			require.NoError(t, err)
			retired[output] = string(contents)
		}

		// The generator removes the retired package's files itself.
		_, err := yangglue.WriteCompiled(root)
		require.NoError(t, err)
		for output := range retired {
			require.NoFileExists(t, filepath.Join(root, output))
		}

		// The same files come back beside a current manifest, as a copy from
		// an older checkout would leave them. They still register the module
		// whose source is gone, so every check names them.
		for output, contents := range retired {
			writeDaemonYANGFile(t, root, output, contents)
		}
		report, err := yangglue.CheckCompiled(root)
		require.NoError(t, err)
		require.Equal(t, []string{obsoleteValue, obsoleteReg}, report.Stale)
		_, refusal = yangglue.CheckDaemonYANGInputs(root)
		require.ErrorContains(t, refusal, obsoleteValue)
		require.ErrorContains(t, refusal, obsoleteReg)
		build(t, 0)
		require.NoFileExists(t, filepath.Join(root, obsoleteValue))
		require.NoFileExists(t, filepath.Join(root, obsoleteReg))
	})
}

func writeDaemonYANGFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}
