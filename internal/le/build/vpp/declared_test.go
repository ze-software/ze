//go:build ze_vpp && ze_l2tp && ze_vrrp

// Design: docs/research/vpp-deployment-reference.md -- every VPP plugin a backend uses is loaded by Ze

// The constraint names the gates of the packages that register startup
// features: a build without one of them links fewer registrations than the
// source tree holds, and would report a declared plugin as missing.

package buildvpp_test

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/component/plugin/all" // The startup features the daemon registers.
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const zeModule = "github.com/ze-software/ze/"

// coreAPIsWithoutSource holds the VPP core APIs whose bindings Ze generated
// itself. GoVPP's vendored bindings carry a `// source:` line that says whether
// VPP's core or a plugin serves the API; Ze's own carry none, so one that is
// absent here is judged as a plugin's.
var coreAPIsWithoutSource = map[string]bool{"feature": true, "memclnt": true}

// componentPluginFiles names the plugin of an API whose plugin file does not
// carry the API's name, for the plugins the vpp block itself switches on. Every
// other one is <api>_plugin.so.
var componentPluginFiles = map[string]string{"lcp": "linux_cp_plugin.so"}

// comparedVPPCommit is the VPP v26.06 source whose .api locations were compared
// with the headers of every binding a product package imports, on 2026-12-22.
const comparedVPPCommit = "c3200b88dc46bd380f00a49ca3392a102cc1980b"

// movedToPlugin names each API that comparedVPPCommit serves from a plugin while
// the header of its binding says core, with the place that shows it. GoVPP's
// bindings were generated from VPP v25.10.
var movedToPlugin = map[string]string{
	"policer":       "src/plugins/policer/policer.api, moved by VPP commit 68c2966f1",
	"policer_types": "src/plugins/policer/policer_types.api, moved by VPP commit 68c2966f1",
}

var errMessageNameShape = errors.New("GetMessageName does not have the generated shape, so its message is unknown")

// vppBinding is one generated binary API package.
type vppBinding struct {
	api      string
	plugin   bool
	messages map[string]string // Go type name to VPP message name
}

// vppAPIUse is one package's use of one plugin API.
type vppAPIUse struct {
	consumer string
	binding  *vppBinding
	messages map[string]bool
}

// Ze writes `plugin default { disable }`, so a VPP that Ze starts answers for a
// plugin's messages only when something names the plugin. This reads every
// product package that imports a generated binding, takes from the binding's own
// header whether a plugin serves it, and requires each message the package uses
// to be declared by a registered startup feature.
//
// VALIDATES: AC-13.
// PREVENTS: a backend that programs a VPP plugin no generated startup.conf
// loads, which fails at the first apply with an unknown message.
//
// The limit: the header is the one of the VPP release the bindings were
// generated from. An API that VPP moved from its core into a plugin later is
// read as core unless movedToPlugin names it, and this checkout holds no VPP
// source to find such a move in. comparedVPPCommit makes a change of the VPP
// that Ze builds fail here until somebody compares the locations again.
//
// Messages are declared for the whole VPP and not for one package: a package
// whose own registration is missing passes when another one declares the same
// messages. The startup test of each package covers its own registration.
func TestBackendPluginAPIsAreDeclared(t *testing.T) {
	requireComparedVPP(t)
	uses := readVPPPluginAPIUses(t)
	features := vppcomp.RegisteredStartupFeatures()
	loaded := componentLoadedPlugins(t)
	for _, finding := range undeclaredPluginAPIs(uses, features, loaded) {
		t.Error(finding)
	}

	// Each registration is withdrawn in turn: the judge must then name the
	// package and the API, or the clean answer above proves nothing.
	for _, probe := range []struct{ plugin, consumer, api string }{
		{plugin: "acl_plugin.so", consumer: "internal/plugins/firewall/vpp", api: "acl"},
		{plugin: "nat_plugin.so", consumer: "internal/plugins/firewall/vpp", api: "nat44_ed"},
		{plugin: "vxlan_plugin.so", consumer: "internal/plugins/iface/vpp", api: "vxlan"},
		{plugin: "gre_plugin.so", consumer: "internal/plugins/iface/vpp", api: "gre"},
		{plugin: "pppoe_plugin.so", consumer: "internal/component/l2tp/pppoe/dataplane/vpp", api: "pppoe"},
		{plugin: "policer_plugin.so", consumer: "internal/plugins/traffic/vpp", api: "policer"},
		{plugin: "policer_plugin.so", consumer: "internal/plugins/firewall/vpp", api: "policer"},
		{plugin: "policer_plugin.so", consumer: "internal/component/l2tp/pppoe/dataplane/vpp", api: "policer"},
		{plugin: "vrrp_plugin.so", consumer: "internal/plugins/vrrp/vpp", api: "vrrp"},
	} {
		t.Run(probe.api+" in "+strings.ReplaceAll(probe.consumer, "/", "-"), func(t *testing.T) {
			without := slices.DeleteFunc(slices.Clone(features), func(feature vppcomp.StartupFeatureAPI) bool {
				return feature.Plugin == probe.plugin
			})
			if len(without) == len(features) {
				t.Fatalf("no registered startup feature loads %s", probe.plugin)
			}
			want := probe.consumer + " uses VPP plugin API " + probe.api + " "
			findings := undeclaredPluginAPIs(uses, without, loaded)
			if !slices.ContainsFunc(findings, func(finding string) bool { return strings.HasPrefix(finding, want) }) {
				t.Fatalf("a missing %s registration is not reported as %q: %v", probe.plugin, want, findings)
			}
		})
	}
}

// requireComparedVPP fails when the VPP that Ze builds is not the one the
// locations were compared with, because movedToPlugin says nothing about it.
func requireComparedVPP(t *testing.T) {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	const dockerfile = "third_party/vpp-patches-v26.06/Dockerfile"
	source, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(dockerfile))) //nolint:gosec // a fixed path of this checkout
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(source, []byte("\nARG VPP_COMMIT="+comparedVPPCommit+"\n")) {
		t.Fatalf("%s does not build VPP %s: compare the location of each .api file Ze binds with the new source, then update movedToPlugin and comparedVPPCommit",
			dockerfile, comparedVPPCommit)
	}
}

// undeclaredPluginAPIs answers one line for each plugin API a package uses and
// no registered feature, nor the VPP component's own switches, loads.
func undeclaredPluginAPIs(uses []vppAPIUse, features []vppcomp.StartupFeatureAPI, loaded string) []string {
	declared := make(map[string]bool)
	for _, feature := range features {
		for _, message := range feature.Messages {
			declared[message] = true
		}
	}
	isDeclared := func(message string) bool { return declared[message] }
	var findings []string
	for _, use := range uses {
		file, renamed := componentPluginFiles[use.binding.api]
		if !renamed {
			file = use.binding.api + "_plugin.so"
		}
		if strings.Contains(loaded, "plugin "+file+" {") {
			continue
		}
		required := slices.Sorted(maps.Keys(use.messages))
		if len(required) == 0 {
			// The package links the API without naming a message type, so one
			// declared message of the API is the most that can be asked.
			required = slices.Sorted(maps.Values(use.binding.messages))
			if slices.ContainsFunc(required, isDeclared) {
				continue
			}
		}
		missing := slices.DeleteFunc(required, isDeclared)
		if len(missing) == 0 {
			continue
		}
		findings = append(findings, fmt.Sprintf(
			"%s uses VPP plugin API %s and no registered startup feature declares %s: declare them with vpp.RegisterStartupFeature in that package",
			use.consumer, use.binding.api, strings.Join(missing, ", ")))
	}
	return findings
}

// componentLoadedPlugins renders the startup.conf of a config that turns on
// every plugin switch of the vpp block and uses no registered feature.
func componentLoadedPlugins(t *testing.T) string {
	t.Helper()
	settings, err := vppcomp.ParseConfigSections([]sdk.ConfigSection{{Root: "vpp",
		Data: `{"vpp":{"enabled":"true","lcp":{"enabled":"true"},"plugins":{"wireguard":"true","lacp":"true"}}}`}})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := vppcomp.GenerateStartupConf(&out, settings, vppcomp.CPUInventory{}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// readVPPPluginAPIUses reads the product source. Test files and the test
// harness (internal/le, internal/test) program no operator's VPP.
func readVPPPluginAPIUses(t *testing.T) []vppAPIUse {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	bindings := make(map[string]*vppBinding)
	uses := make(map[string]*vppAPIUse)
	for _, tree := range []string{"cmd", "internal", "pkg"} {
		err := filepath.WalkDir(filepath.Join(root, tree), func(file string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			relative, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			relative = filepath.ToSlash(relative)
			if entry.IsDir() {
				if slices.Contains([]string{"internal/le", "internal/test"}, relative) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(relative, ".go") {
				return nil
			}
			if strings.HasSuffix(relative, "_test.go") {
				return nil
			}
			if strings.HasSuffix(relative, ".ba.go") {
				return nil
			}
			return readFileAPIUses(root, relative, bindings, uses)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	answer := make([]vppAPIUse, 0, len(uses))
	for _, key := range slices.Sorted(maps.Keys(uses)) {
		answer = append(answer, *uses[key])
	}
	return answer
}

func readFileAPIUses(root, relative string, bindings map[string]*vppBinding, uses map[string]*vppAPIUse) error {
	source, err := os.ReadFile(filepath.Join(root, relative)) //nolint:gosec // a path the walk of this checkout answered
	if err != nil {
		return err
	}
	if !bytes.Contains(source, []byte("/binapi/")) {
		return nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), relative, source, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	consumer := path.Dir(relative)
	named := make(map[string]*vppAPIUse)
	for _, spec := range file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return err
		}
		if !strings.Contains(imported, "/binapi/") {
			continue
		}
		binding, seen := bindings[imported]
		if !seen {
			binding, err = readVPPBinding(root, imported)
			if err != nil {
				return err
			}
			bindings[imported] = binding
		}
		if !binding.plugin {
			continue
		}
		// A package of types alone has no message a VPP could lack.
		if len(binding.messages) == 0 {
			continue
		}
		key := consumer + " " + imported
		use, seen := uses[key]
		if !seen {
			use = &vppAPIUse{consumer: consumer, binding: binding, messages: make(map[string]bool)}
			uses[key] = use
		}
		name := binding.api
		if spec.Name != nil {
			name = spec.Name.Name
		}
		named[name] = use
	}
	if len(named) == 0 {
		return nil
	}
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		qualifier, ok := selector.X.(*ast.Ident)
		if !ok {
			return true
		}
		use, ok := named[qualifier.Name]
		if !ok {
			return true
		}
		if message, ok := use.binding.messages[selector.Sel.Name]; ok {
			use.messages[message] = true
		}
		return true
	})
	return nil
}

// readVPPBinding reads one generated package: the API it binds, whether a
// plugin serves that API, and the message each Go type stands for.
func readVPPBinding(root, imported string) (*vppBinding, error) {
	directory := filepath.Join(root, "vendor", filepath.FromSlash(imported))
	if local, ours := strings.CutPrefix(imported, zeModule); ours {
		directory = filepath.Join(root, filepath.FromSlash(local))
	}
	name := path.Base(imported)
	source, err := os.ReadFile(filepath.Join(directory, name+".ba.go")) //nolint:gosec // a generated binding of this checkout
	if err != nil {
		return nil, err
	}
	file, err := parser.ParseFile(token.NewFileSet(), name, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	binding := &vppBinding{api: name, plugin: !coreAPIsWithoutSource[name], messages: make(map[string]string)}
	if bytes.Contains(source, []byte("\n// source: ")) {
		binding.plugin = bytes.Contains(source, []byte("\n// source: plugins/"))
	}
	if place, moved := movedToPlugin[name]; moved {
		if binding.plugin {
			return nil, fmt.Errorf("%s: its header names a plugin now, so delete its movedToPlugin entry (%s)", imported, place)
		}
		binding.plugin = true
	}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if function.Recv == nil {
			continue
		}
		if function.Name.Name != "GetMessageName" {
			continue
		}
		typeName, message, err := bindingMessage(function)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", imported, err)
		}
		binding.messages[typeName] = message
	}
	return binding, nil
}

// bindingMessage reads `func (*T) GetMessageName() string { return "name" }`.
func bindingMessage(function *ast.FuncDecl) (typeName, message string, err error) {
	pointer, ok := function.Recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return "", "", errMessageNameShape
	}
	receiver, ok := pointer.X.(*ast.Ident)
	if !ok {
		return "", "", errMessageNameShape
	}
	if len(function.Body.List) != 1 {
		return "", "", errMessageNameShape
	}
	answer, ok := function.Body.List[0].(*ast.ReturnStmt)
	if !ok {
		return "", "", errMessageNameShape
	}
	if len(answer.Results) != 1 {
		return "", "", errMessageNameShape
	}
	literal, ok := answer.Results[0].(*ast.BasicLit)
	if !ok {
		return "", "", errMessageNameShape
	}
	message, err = strconv.Unquote(literal.Value)
	return receiver.Name, message, err
}
