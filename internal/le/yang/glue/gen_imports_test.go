// Design: docs/architecture/config/yang-config-design.md -- bootstrap the compiled YANG generator.
// Related: gen/main.go -- does not link a generated schema package.

package yangglue

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestGeneratorImportsNoGeneratedPackage checks the standalone dependency
// graph and every selected Go source file in Ze's own packages.
// VALIDATES: R-1, the compiler builds without using its generated output.
// PREVENTS: an absent or stale generated package blocking regeneration.
func TestGeneratorImportsNoGeneratedPackage(t *testing.T) {
	command := exec.CommandContext(t.Context(), "go", "list", "-deps", "-json", "./gen")
	command.Env = append(os.Environ(), "CGO_ENABLED=0")
	body, err := command.Output()
	require.NoError(t, err)
	dependencies := json.NewDecoder(bytes.NewReader(body))
	const repoPrefix = "github.com/ze-software/ze/"
	seenGenerator := false
	for {
		var dependency struct {
			ImportPath string
			Dir        string
			GoFiles    []string
		}
		err := dependencies.Decode(&dependency)
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		if !strings.HasPrefix(dependency.ImportPath, repoPrefix) {
			continue
		}
		if dependency.ImportPath == repoPrefix+"internal/le/yang/glue/gen" {
			seenGenerator = true
		}
		require.NotEqual(t, repoPrefix+"internal/component/plugin/all", dependency.ImportPath)
		require.NotEqual(t, repoPrefix+"internal/component/config/yang/coreyang", dependency.ImportPath)
		if dependency.ImportPath != repoPrefix+"internal/component/config/yang" {
			require.False(t, strings.HasSuffix(dependency.ImportPath, "/yang"), "generator imports %s", dependency.ImportPath)
		}
		for _, name := range dependency.GoFiles {
			path := filepath.Join(dependency.Dir, name)
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.False(t, bytes.HasPrefix(data, []byte(generatedHeader)), "generator requires generated YANG glue at %s", path)
		}
	}
	require.True(t, seenGenerator, "go list did not include the generator")
}
