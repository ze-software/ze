package plugin

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// defaultScopeCaller is a file that names the default network instance for a
// plugin, with the number of its calls and the reason why it may.
type defaultScopeCaller struct {
	calls int
	why   string
}

// The reasons. Each phase of plan/post-release/features/
// spec-vrf-4e-1-plugin-by-instance.md takes its files out of the list.
const (
	untilCommit   = "Phase 5: a commit names its participants by name"
	untilDeclared = "Phase 6: what a plugin declares is held under its name"
	untilReplay   = "Phase 8: the replay fence holds names"
	untilOperator = "Phase 9: an operator command names no instance yet"
	untilCopies   = "Phase 9: no plugin starts in a named instance yet"
	untilBGP      = "Phase 13: the configured owners of a BGP peer are names"
	definition    = "defines the helper that the other files call"
	testPlugin    = "a test plugin that runs in the default instance only"
)

var defaultScopeCallers = map[string]defaultScopeCaller{
	"cmd/ze/hub/filter_restore.go":                                {1, untilDeclared},
	"internal/component/bgp/plugins/cmd/peer/create.go":           {1, untilOperator},
	"internal/component/bgp/reactor/delivery_graph.go":            {1, untilBGP},
	"internal/component/bgp/reactor/destination_marker.go":        {1, untilBGP},
	"internal/component/bgp/reactor/dissemination_revoke.go":      {1, untilBGP},
	"internal/component/bgp/reactor/dissemination_snapshot.go":    {1, untilBGP},
	"internal/component/bgp/reactor/origin_grants.go":             {3, untilBGP},
	"internal/component/bgp/reactor/origin_intake.go":             {1, untilBGP},
	"internal/component/bgp/reactor/origin_registry.go":           {1, untilBGP},
	"internal/component/bgp/reactor/peer_forward_facts.go":        {1, untilBGP},
	"internal/component/bgp/reactor/policy_final_kinds.go":        {1, untilBGP},
	"internal/component/bgp/reactor/policy_reload.go":             {2, untilBGP},
	"internal/component/bgp/reactor/process_key.go":               {3, definition},
	"internal/component/bgp/reactor/relay_bound.go":               {1, untilBGP},
	"internal/component/bgp/reactor/replay_transition.go":         {1, untilBGP},
	"internal/component/bgp/reactor/send_permission.go":           {1, untilBGP},
	"internal/component/bgp/reactor/source_policy_reload.go":      {1, untilBGP},
	"internal/component/bgp/server/events.go":                     {1, untilBGP},
	"internal/component/bgp/server/export_policy_event.go":        {1, untilBGP},
	"internal/component/plugin/instance_key.go":                   {2, definition},
	"internal/component/plugin/ipc/tls.go":                        {1, "a connection with the hub secret proves no copy, so it is the default one"},
	"internal/component/plugin/process/instance_key.go":           {1, untilCopies},
	"internal/component/plugin/server/adhoc.go":                   {1, untilDeclared},
	"internal/component/plugin/server/autoload_required.go":       {3, untilCommit},
	"internal/component/plugin/server/bus_op_gate.go":             {1, untilDeclared},
	"internal/component/plugin/server/config_tx_bridge.go":        {1, untilCommit},
	"internal/component/plugin/server/doctor_worker.go":           {1, untilOperator},
	"internal/component/plugin/server/events.go":                  {3, untilDeclared},
	"internal/component/plugin/server/grant_key.go":               {1, untilCopies},
	"internal/component/plugin/server/instance_record.go":         {1, definition},
	"internal/component/plugin/server/interactive_plugin.go":      {1, untilOperator},
	"internal/component/plugin/server/plugin_command_failure.go":  {1, untilOperator},
	"internal/component/plugin/server/plugin_graph.go":            {1, "a plugin with one process for every instance runs in the default one"},
	"internal/component/plugin/server/poststartup.go":             {1, untilCommit},
	"internal/component/plugin/server/register_plugin_restart.go": {4, untilOperator},
	"internal/component/plugin/server/reload.go":                  {2, untilCommit},
	"internal/component/plugin/server/reload_compensation.go":     {1, untilCommit},
	"internal/component/plugin/server/reload_dataplane_writer.go": {3, untilCommit},
	"internal/component/plugin/server/reload_tx.go":               {4, untilCommit},
	"internal/component/plugin/server/replay_fence.go":            {1, untilReplay},
	"internal/component/plugin/server/resolver_cache.go":          {1, untilOperator},
	"internal/component/plugin/server/routing_activate.go":        {1, untilCommit},
	"internal/component/plugin/server/runtime_inspect.go":         {2, untilOperator},
	"internal/component/plugin/server/server.go":                  {2, untilDeclared},
	"internal/component/plugin/server/startup_api_count.go":       {1, "Phase 8: one coordinator starts every instance, and it holds names"},
	"internal/component/plugin/server/startup_autoload.go":        {10, untilCommit},
	"internal/component/plugin/server/startup_optional.go":        {1, untilCommit},
	"internal/component/plugin/server/startup_removal.go":         {2, untilCommit},
	"internal/core/instancekey/keytest/keytest.go":                {1, definition},
	"internal/core/network/instance_endpoints.go":                 {1, "a service that opens its listeners in the default instance only names them there"},
	"internal/test/plugins/flowspecdisconnect/register.go":        {1, testPlugin},
}

// TestDefaultScopeCallersAreNamed compares the calls that name the default
// network instance for a plugin, in each file that is not a test, with the list
// above.
//
// VALIDATES: the default instance is written only where it is meant (R-1).
// PREVENTS: a caller that writes the default instance because the compiler
// asked for a value, so that a route or a report of the instance red shows up
// in the default one.
// MUTATION: add a call of DefaultKey to a file, listed or not.
func TestDefaultScopeCallersAreNamed(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	found := map[string]int{}
	for _, tree := range []string{"cmd", "internal", "pkg"} {
		err := filepath.WalkDir(filepath.Join(root, tree), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			if strings.HasSuffix(path, "_test.go") {
				return nil
			}
			calls, err := defaultScopeCalls(path)
			if err != nil {
				return err
			}
			if calls == 0 {
				return nil
			}
			name, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			found[filepath.ToSlash(name)] = calls
			return nil
		})
		require.NoError(t, err)
	}
	require.NotEmpty(t, found, "the search read no file")
	for name, calls := range found {
		listed, ok := defaultScopeCallers[name]
		if !assert.True(t, ok, "%s names the default network instance (%d calls) and is not in the list: name the instance the caller means", name, calls) {
			continue
		}
		assert.Equal(t, listed.calls, calls, "%s: another number of calls that name the default network instance", name)
	}
	for name := range defaultScopeCallers {
		assert.Contains(t, found, name, "names the default network instance no more: take it out of the list")
	}
}

// defaultScopeCalls counts the calls in one file that name the default network
// instance: instancekey.Default, DefaultKey, and the helpers that call it.
func defaultScopeCalls(path string) (int, error) {
	source, err := os.ReadFile(path) //nolint:gosec // A path of this repository, from the walk above.
	if err != nil {
		return 0, err
	}
	// Most files name none, and parsing each one takes seconds.
	if !bytes.Contains(source, []byte("Key(")) {
		if !bytes.Contains(source, []byte("instancekey.Default(")) {
			return 0, nil
		}
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, source, parser.SkipObjectResolution)
	if err != nil {
		return 0, err
	}
	helpers := map[string]bool{"DefaultKey": true, "reloadKey": true, "commandKey": true, "processKey": true, "processKeys": true}
	calls := 0
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch called := call.Fun.(type) {
		case *ast.Ident:
			if helpers[called.Name] {
				calls++
			}
		case *ast.SelectorExpr:
			if helpers[called.Sel.Name] {
				calls++
				return true
			}
			owner, ok := called.X.(*ast.Ident)
			if !ok {
				return true
			}
			if owner.Name == "instancekey" {
				if called.Sel.Name == "Default" {
					calls++
				}
			}
		}
		return true
	})
	return calls, nil
}
