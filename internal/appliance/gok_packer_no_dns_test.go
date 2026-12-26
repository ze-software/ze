// Design: docs/architecture/appliance/builder.md -- embedded packer DNS lookup removal

package appliance

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGokrazyPackerAsksNoName proves the vendored gokrazy packer carries no
// build-host DNS lookup (net.LookupHost / net.DefaultResolver) or DNS warning,
// and that Ze's stamped vendor patch records the removal so re-vendoring keeps
// it in place.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-34 -- `ze appliance build`
// never resolves the build machine's hostname or prints a broken-DNS warning.
// PREVENTS: a vendor refresh or patch regression reintroducing net.LookupHost
// into vendor/github.com/gokrazy/tools/internal/packer/packer.go.
func TestGokrazyPackerAsksNoName(t *testing.T) {
	root := findApplianceRepoRoot(t)

	packerFiles := []string{
		filepath.Join("vendor", "github.com", "gokrazy", "tools", "internal", "packer", "packer.go"),
		filepath.Join("vendor", "github.com", "gokrazy", "tools", "internal", "packer", "packerwrite.go"),
	}
	for _, rel := range packerFiles {
		full := filepath.Join(root, rel)
		src, err := os.ReadFile(full)
		require.NoError(t, err)

		file, err := parser.ParseFile(token.NewFileSet(), full, src, 0)
		require.NoError(t, err)

		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if ident.Name == "net" {
				switch sel.Sel.Name {
				case "LookupHost", "DefaultResolver":
					t.Errorf("%s references net.%s; gokrazy packer must perform no host DNS lookup", rel, sel.Sel.Name)
				}
			}
			return true
		})

		assert.NotContains(t, string(src), "Resolving your hostname failed",
			"%s must not carry the build-host DNS warning", rel)
	}

	patchPath := filepath.Join(root, "internal", "le", "vendorpatch", "patches", "gokrazy-packer-return-errors.patch")
	patchBytes, err := os.ReadFile(patchPath)
	require.NoError(t, err)
	patchText := string(patchBytes)

	assert.True(t, strings.HasPrefix(patchText, "Ze-Reviewed-Against: github.com/gokrazy/tools "),
		"packer patch must preserve its Ze-Reviewed-Against review stamp")
	assert.Contains(t, patchText, "-\t\tif _, err := net.LookupHost(host); err != nil {",
		"packer patch must record removal of net.LookupHost")
	assert.Contains(t, patchText, "-\t\tlog.Printf(\"in your local network? Resolving your hostname failed: %v\", err)",
		"packer patch must record removal of the broken-DNS warning")
}

func findApplianceRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "vendor")); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("cannot locate Ze repository root above test directory")
		}
		dir = parent
	}
}
