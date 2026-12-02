// Design: docs/architecture/config/yang-config-design.md -- compiled YANG cache admission.

package yangglue

import (
	"encoding/json"
	"runtime"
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

// VALIDATES: HostGeneratorEnv and runCheckoutGenerator strip ambient GOFLAGS,
// GOWORK, GOENV, and cross-target CPU architecture variables before pinning
// host CGO_ENABLED=0, GOOS, and GOARCH.
// PREVENTS: Ambient GOFLAGS=-race or GOAMD64=v4 breaking the standalone YANG
// generator invoked by EnsureBuildCache or native yang glue actions.
func TestRunCheckoutGeneratorStripsTargetAndAmbientGoEnv(t *testing.T) {
	input := []string{
		"PATH=/keep",
		"CGO_ENABLED=1",
		"GOOS=plan9",
		"GOARCH=386",
		"GOARM=7",
		"GOARM64=v8.2",
		"GOAMD64=v4",
		"GO386=softfloat",
		"GOMIPS=softfloat",
		"GOMIPS64=softfloat",
		"GOPPC64=power10",
		"GORISCV64=rva22u64",
		"GOWASM=satconv",
		"GOFLAGS=-race",
		"GOWORK=/nonexistent/go.work",
		"GOENV=/nonexistent/go.env",
	}
	gotEnv := HostGeneratorEnv(input)
	require.Equal(t, []string{
		"PATH=/keep",
		"CGO_ENABLED=0",
		"GOOS=" + runtime.GOOS,
		"GOARCH=" + runtime.GOARCH,
	}, gotEnv)

	root := compiledFixtureWithGenerator(t, `package main

import (
	"fmt"
	"os"
	"runtime"
)

func main() {
	for _, banned := range []string{
		"GOFLAGS", "GOARM", "GOARM64", "GOAMD64",
		"GO386", "GOMIPS", "GOMIPS64", "GOPPC64", "GORISCV64", "GOWASM",
	} {
		if val, set := os.LookupEnv(banned); set {
			fmt.Fprintf(os.Stderr, "%s leaked as %q\n", banned, val)
			os.Exit(1)
		}
	}
	want := map[string]string{
		"CGO_ENABLED": "0",
		"GOOS":        runtime.GOOS,
		"GOARCH":      runtime.GOARCH,
		"GOWORK":      "off",
		"GOENV":       "off",
	}
	for key, expected := range want {
		if got := os.Getenv(key); got != expected {
			fmt.Fprintf(os.Stderr, "%s = %q, want %q\n", key, got, expected)
			os.Exit(1)
		}
	}
	fmt.Print("ok")
}
`)

	for _, kv := range []struct{ key, val string }{
		{"CGO_ENABLED", "1"},
		{"GOOS", "plan9"},
		{"GOARCH", "386"},
		{"GOARM", "7"},
		{"GOARM64", "v8.2"},
		{"GOAMD64", "v4"},
		{"GO386", "softfloat"},
		{"GOMIPS", "softfloat"},
		{"GOMIPS64", "softfloat"},
		{"GOPPC64", "power10"},
		{"GORISCV64", "rva22u64"},
		{"GOWASM", "satconv"},
		{"GOFLAGS", "-race"},
		{"GOWORK", "/nonexistent/go.work"},
		{"GOENV", "/nonexistent/go.env"},
	} {
		t.Setenv(kv.key, kv.val)
	}

	out, err := runCheckoutGenerator(t.Context(), root, "ensure")
	require.NoError(t, err)
	require.Equal(t, "ok", string(out))
}

func compiledFixtureWithGenerator(t *testing.T, source string) string {
	t.Helper()
	root := compiledFixture(t)
	write(t, root, CompilerCacheMarker, "package yangglue\n")
	write(t, root, "internal/le/yang/glue/gen/main.go", source)
	return root
}
