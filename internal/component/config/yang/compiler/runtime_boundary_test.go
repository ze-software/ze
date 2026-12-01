// Design: docs/architecture/config/yang-config-design.md -- runtime and compiler packages.

package compiler

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRuntimeSchemaPackageImportsNoGoyang checks the transitive dependency
// list of the routine schema graph and its readers, excluding test imports.
func TestRuntimeSchemaPackageImportsNoGoyang(t *testing.T) {
	const runtime = "github.com/ze-software/ze/internal/component/config/yang"
	command := exec.CommandContext(t.Context(), "go", "list", "-deps", runtime)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	dependencies := strings.Fields(string(output))
	require.Contains(t, dependencies, runtime)
	for _, dependency := range dependencies {
		assert.False(t, strings.HasPrefix(dependency, "github.com/openconfig/goyang"), "%s", dependency)
		assert.NotEqual(t, runtime+"/compiler", dependency)
	}
}
