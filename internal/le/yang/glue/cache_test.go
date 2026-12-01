// Design: docs/architecture/config/yang-config-design.md -- cold and warm YANG caches.

package yangglue

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/compiler"
)

// VALIDATES: Concurrent builders of a source-only checkout compile YANG once.
// PREVENTS: Each builder running the complete source compiler on the same miss.
func TestEnsureCompiledSharesColdGeneration(t *testing.T) {
	root := compiledFixture(t)
	created := compiler.LoaderCreations()
	const builders = 4
	results := make(chan error, builders)
	var workers sync.WaitGroup
	start := make(chan struct{})
	for range builders {
		workers.Go(func() {
			<-start
			_, err := EnsureCompiled(root)
			results <- err
		})
	}
	close(start)
	workers.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	// The daemon and isolated ExaBGP source units each open one loader.
	require.Equal(t, created+2, compiler.LoaderCreations())
	_, refusal := CheckDaemonYANGInputs(root)
	require.Nil(t, refusal)
}

// VALIDATES: Inventory over captured YANG reconstructs the exact derived Go.
// PREVENTS: A source-only Git export observing a different module or dependency.
func TestRenderCompiledGoFromSourcesMatchesCheckoutCache(t *testing.T) {
	root := compiledFixture(t)
	blobs := map[string][]byte{}
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !strings.HasSuffix(file, ".yang") {
			return nil
		}
		body, err := os.ReadFile(file) //nolint:gosec // the test creates this fixture tree
		if err != nil {
			return err
		}
		blobs[relativeTo(root, file)] = body
		return nil
	})
	require.NoError(t, err)
	generated, err := RenderCompiledGoFromSources("example.test/glue", blobs)
	require.NoError(t, err)
	report, err := WriteCompiled(root)
	require.NoError(t, err)
	require.Len(t, report.Written, len(generated)+1, "only the on-disk writer owes a hash manifest")
	require.Contains(t, generated, compiledHostGo)
	require.Contains(t, generated, compiledHostReg)
	for file, body := range generated {
		require.Equal(t, readCompiledFixtureFile(t, root, file), string(body), file)
	}
}

// VALIDATES: A handwritten registration occupying a generator output is kept.
// PREVENTS: Regenerating a cache from overwriting code the checkout owns.
func TestEnsureCompiledPreservesHandwrittenRegistration(t *testing.T) {
	root := compiledFixture(t)
	const handwritten = "package yang\n\n// Local registration.\n"
	write(t, root, compiledHostReg, handwritten)
	_, err := EnsureCompiled(root)
	require.ErrorContains(t, err, "cannot overwrite non-generated file "+compiledHostReg)
	require.Equal(t, handwritten, readCompiledFixtureFile(t, root, compiledHostReg))
	require.NoFileExists(t, filepath.Join(root, compiledHostGo))
	require.NoFileExists(t, filepath.Join(root, compiledManifestPath))
}
