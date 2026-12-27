// Design: docs/architecture/web-workbench-pages.md -- every workbench form posts valid schema leaves
// Related: handler_config_form.go -- parseConfigFormFields, resolveConfigFormField
// Related: workbench_form.go -- renderConfigForm, workbenchForm

package web

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// workbenchFormCaller maps each non-test caller of workbenchForm or
// renderConfigForm to the workbench path that renders it. The wrapper
// renderConfigForm itself is listed with nil path.
type workbenchFormCaller struct {
	fn       string
	path     []string
	optional bool // true only for build-tagged pages absent without their tag
}

var workbenchFormCallers = []workbenchFormCaller{
	{fn: "renderConfigForm"},
	{fn: "handleSSHPage", path: []string{segSSH}},
	{fn: "handleWebServicePage", path: []string{segWeb}},
	{fn: "handleTelemetryPage", path: []string{segTelemetry}},
	{fn: "handleTACACSPage", path: []string{segTACACS}},
	{fn: "handleMCPPage", path: []string{segMCP}},
	{fn: "handleLookingGlassPage", path: []string{segLG}},
	{fn: "handleAPIPage", path: []string{segAPI}},
	{fn: "handleSystemIdentityPage", path: []string{segSystem, "identity"}},
	{fn: "handleDNSPage", path: []string{"ip", segDNS}},
	{fn: "handleL2TPConfigPage", path: []string{segL2TP}, optional: true},
}

// TestServiceFormFieldsResolve renders every workbench form with the compiled
// schema, collects each field: name it posts, and resolves it through
// resolveConfigFormField (the resolver parseConfigFormFields uses). It also
// scans every non-test Go file in this package so a new caller of
// workbenchForm or renderConfigForm cannot escape coverage.
//
// VALIDATES: AC-35 -- every workbench form posts only leaves present in the schema.
// PREVENTS: a removed or moved YANG leaf staying in a hand-written form, which
// causes parseConfigFormFields to refuse the entire save.
func TestServiceFormFieldsResolve(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err, "the YANG schema must load")
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	// 1. Every caller of workbenchForm or renderConfigForm must be in workbenchFormCallers.
	known := make(map[string]bool, len(workbenchFormCallers))
	for _, caller := range workbenchFormCallers {
		known[caller.fn] = true
	}
	found := discoverWorkbenchFormCallers(t)
	require.NotEmpty(t, found, "AST scan must discover workbench form callers")
	for _, fn := range found {
		assert.True(t, known[fn], "caller %s invokes workbenchForm or renderConfigForm but is not in workbenchFormCallers", fn)
	}

	// 2. Render every form and resolve every posted field: name.
	for _, caller := range workbenchFormCallers {
		if len(caller.path) == 0 {
			continue
		}
		t.Run(caller.fn, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/"+strings.Join(caller.path, "/")+"/", http.NoBody)
			content, handled := renderPageContent(renderer, req, caller.path, config.NewTree(), schema, nil, nil, nil, nil)
			if !handled && caller.optional {
				return
			}
			require.True(t, handled, "workbench must serve %s", caller.fn)

			action, form := browserForm(t, string(content))
			require.True(t, strings.HasPrefix(action, "/config/form/"), "unexpected save URL %q", action)
			basePath := splitConfigPath(strings.TrimPrefix(action, "/config/form/"))

			checked := 0
			for key := range form {
				if !strings.HasPrefix(key, "field:") {
					continue
				}
				fieldPath := strings.TrimPrefix(key, "field:")
				_, _, leaf, resolveErr := resolveConfigFormField(schema, basePath, fieldPath)
				require.NoError(t, resolveErr, "%s posts field %q under %q which does not resolve in schema", caller.fn, key, action)
				require.NotNil(t, leaf)
				checked++
			}
			require.Positive(t, checked, "%s rendered no field: inputs to validate", caller.fn)
		})
	}

	// 3. Negative control: an unknown leaf (including removed TACACS+ block-level source-address) fails.
	t.Run("unknown-leaf-refused", func(t *testing.T) {
		_, _, _, resolveErr := resolveConfigFormField(schema, []string{"system", "authentication", "tacacs"}, "source-address")
		require.Error(t, resolveErr, "removed block-level TACACS+ source-address must not resolve")
	})
}

func discoverWorkbenchFormCallers(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	require.NoError(t, err)

	fset := token.NewFileSet()
	var callers []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, "_templ.go") {
			continue
		}
		file, parseErr := parser.ParseFile(fset, filepath.Clean(name), nil, 0)
		require.NoError(t, parseErr, "parse %s", name)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, isCall := node.(*ast.CallExpr)
				if !isCall {
					return true
				}
				ident, isIdent := call.Fun.(*ast.Ident)
				if !isIdent {
					return true
				}
				if ident.Name == "workbenchForm" || ident.Name == "renderConfigForm" {
					callers = append(callers, fn.Name.Name)
					return false
				}
				return true
			})
		}
	}
	slices.Sort(callers)
	return slices.Compact(callers)
}
