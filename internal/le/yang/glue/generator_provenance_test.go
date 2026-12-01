// Design: docs/architecture/config/yang-config-design.md -- compiled YANG cache admission.

package yangglue

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: Both native actions execute the generator in the selected checkout and retain its typed verdict.
// PREVENTS: A launcher linked against an older compiler from generating or checking the cache with that compiler.
func TestGlueActionsUseCheckoutGenerator(t *testing.T) {
	root := compiledFixtureWithGenerator(t, `package main

import (
	"fmt"
	"os"
)

func main() {
	switch os.Args[1] {
	case "update-report":
		fmt.Print("{\"dirs\":7,\"written\":[\"checkout-generated.go\"]}")
	case "check-report":
		fmt.Print("{\"dirs\":7,\"stale\":[\"checkout-generated.go\"]}")
	default:
		os.Exit(2)
	}
}
`)

	written, code := runWrite(root)
	require.Zero(t, code)
	require.Equal(t, WriteReport{Dirs: 7, Written: []string{"checkout-generated.go"}}, written)

	checked, code := runCheck(root)
	require.Equal(t, 1, code)
	require.Equal(t, CheckReport{Dirs: 7, Stale: []string{"checkout-generated.go"}}, checked)
}

// VALIDATES: A warm cache needs evidence it was compiled by the checkout's standalone generator.
// PREVENTS: A legacy writer attaching current compiler digests to its old compiler's output and bypassing new validation.
func TestEnsureBuildCacheRefusesLegacyProducer(t *testing.T) {
	root := compiledFixtureWithGenerator(t, `package main

import (
	"fmt"
	"os"
)

func main() {
	if os.Args[1] != "ensure" {
		os.Exit(2)
	}
	fmt.Fprintln(os.Stderr, "current compiler refuses the source")
	os.Exit(1)
}
`)
	_, err := WriteCompiled(root)
	require.NoError(t, err)
	_, refusal := CheckDaemonYANGInputs(root)
	require.Nil(t, refusal)

	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(readCompiledFixtureFile(t, root, compiledManifestPath)), &fields))
	delete(fields, "format")
	legacyManifest, err := json.Marshal(fields)
	require.NoError(t, err)
	write(t, root, compiledManifestPath, string(legacyManifest))
	previousGo := readCompiledFixtureFile(t, root, compiledHostGo)

	_, err = EnsureBuildCache(t.Context(), root)
	require.ErrorContains(t, err, "current compiler refuses the source")
	require.Equal(t, string(legacyManifest), readCompiledFixtureFile(t, root, compiledManifestPath))
	require.Equal(t, previousGo, readCompiledFixtureFile(t, root, compiledHostGo))
}

func compiledFixtureWithGenerator(t *testing.T, source string) string {
	t.Helper()
	root := compiledFixture(t)
	write(t, root, CompilerCacheMarker, "package yangglue\n")
	write(t, root, "internal/le/yang/glue/gen/main.go", source)
	return root
}
