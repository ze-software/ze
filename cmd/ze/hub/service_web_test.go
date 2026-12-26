//go:build ze_web

package hub

// VALIDATES: the ze_web-gated web factory is registered through the service
// construction registry and can build a running web service from generic deps.
// PREVENTS: reintroducing a direct always-on web.NewWebServer construction path.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/test/externalyang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestServiceRegistry_BuildsWeb(t *testing.T) {
	withCleanRegistry(t)
	registerService("web", buildWebService, nil)

	store, err := storage.Create(t.TempDir())
	if err != nil {
		t.Fatalf("blob storage: %v", err)
	}

	services := buildServices(&serviceDeps{
		Store:      store,
		ConfigPath: "config.conf",
		Dispatch: func(context.Context, plugin.CallerIdentity, string) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, nil), nil
		},
		WebEnabled:  true,
		WebAddrs:    []string{"127.0.0.1:0"},
		InsecureWeb: true,
	})
	if len(services) != 1 {
		t.Fatalf("buildServices built %d services, want 1", len(services))
	}
	if services[0].Name() != "web" {
		t.Fatalf("service name = %q, want web", services[0].Name())
	}
	if len(services[0].Addresses()) != 1 {
		t.Fatalf("web service addresses = %v, want one bound address", services[0].Addresses())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := services[0].Shutdown(ctx); err != nil {
		t.Fatalf("shutdown web service: %v", err)
	}
}

// TestAdminTreeShowsTheNodeTexts checks the web admin console's tree producer
// in the state every daemon holds: each plugin command is the path of a
// ze:command node, so the YANG tree holds its node whether or not its plugin
// runs. The console offers the node before the plugin registers and after it
// goes away. It shows the summary and the explanation a node declares, and no
// text a plugin's registration carries: a node that declares a summary shows
// it in place of a different one registered for its path, and a node that
// declares none shows none, while the plugin is registered and after it went.
//
// VALIDATES: adminCommandTrees answers the YANG tree's own nodes with their
// ze:help and description, reads nothing from the plugin command registry,
// and adds no node (spec cli-command-rationalization-families AC-99, AC-102).
// PREVENTS: a node's declared texts missing from the console, a text a
// plugin registered shown on the console, and a request writing the shared
// YANG tree.
func TestAdminTreeShowsTheNodeTexts(t *testing.T) {
	const visible = "show zz-admin-fixture visible"
	const hidden = "show zz-admin-fixture hidden"
	const described = "show zz-admin-fixture described"
	const nodeSummary = "Show the state the admin fixture's node declares."
	const nodeExplanation = "The explanation the admin fixture's node declares."
	base := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", Children: map[string]*command.Node{
			"version": {Name: "version", WireMethod: "ze-system:version"},
			"zz-admin-fixture": {Name: "zz-admin-fixture", Children: map[string]*command.Node{
				"visible": {Name: "visible", WireMethod: "ze-zz-admin-fixture:visible"},
				"hidden":  {Name: "hidden", Hidden: true, WireMethod: "ze-zz-admin-fixture:hidden"},
				"described": {
					Name: "described", WireMethod: "ze-zz-admin-fixture:described",
					ShortHelp: nodeSummary, Description: nodeExplanation,
				},
			}},
		}},
	}}
	// Give the registry different node texts to detect any fallback from
	// the console tree to the registered command.
	const otherSummary = "A registered summary the node does not carry."
	const otherExplanation = "A registered explanation the node does not carry."
	publishFixtureCommands(t, "zz-admin-fixture", []rpc.CommandDecl{{Name: visible}, {Name: hidden}, {Name: described}}, map[string]externalyang.FixtureNode{
		visible:   {Summary: "A fixture command whose node declares no summary."},
		hidden:    {Summary: "A hidden fixture command.", Hidden: true},
		described: {Summary: otherSummary, Explanation: otherExplanation},
	})
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Stop)
	d := server.Dispatcher()
	trees := adminCommandTrees(base)

	before := adminNode(trees(), visible)
	if before == nil {
		t.Fatalf("the console does not offer %q before its plugin registered, though the YANG tree holds its node", visible)
	}
	if before.ShortHelp != "" {
		t.Fatalf("%q carries help %q its node does not declare", visible, before.ShortHelp)
	}
	fixture := process.NewProcess(plugin.PluginConfig{Name: "zz-admin-fixture"})
	for _, res := range d.Registry().Register(fixture, []plugindispatch.CommandDef{
		{Name: visible}, {Name: hidden}, {Name: described},
	}) {
		if !res.OK {
			t.Fatalf("fixture command %q: %s", res.Name, res.Error)
		}
	}

	if registered := d.Registry().Lookup(described); registered == nil || registered.ShortHelp != otherSummary || registered.Description != otherExplanation {
		t.Fatalf("registry lacks the competing texts for %q", described)
	}

	// The node is the one source of a command's help (spec
	// cli-command-rationalization-families AC-99, AC-102): the node's texts
	// reach the console, and the texts registered above reach nothing.
	tree := trees()
	shown := adminNode(tree, described)
	if shown == nil {
		t.Fatalf("the console does not offer %q, though the YANG tree holds its node", described)
	}
	if shown.ShortHelp != nodeSummary {
		t.Errorf("%q help = %q, want the summary its node declares, %q", described, shown.ShortHelp, nodeSummary)
	}
	if shown.Description != nodeExplanation {
		t.Errorf("%q explanation = %q, want the one its node declares, %q", described, shown.Description, nodeExplanation)
	}
	if got := adminNode(tree, visible).ShortHelp; got != "" {
		t.Errorf("%q help = %q, want none: its node declares none", visible, got)
	}
	if got := adminNode(tree, hidden).ShortHelp; got != "" {
		t.Errorf("hidden %q took the registry's text %q", hidden, got)
	}
	if adminNode(tree, "show version") == nil {
		t.Error("the YANG command show version is missing from the tree")
	}
	if got := adminNode(base, visible).ShortHelp; got != "" {
		t.Errorf("the producer wrote %q into the shared YANG tree", got)
	}

	d.Registry().Unregister(fixture, []string{visible, hidden, described})
	after := adminNode(trees(), visible)
	if after == nil {
		t.Fatalf("%q left the console when its plugin went away, though the YANG tree holds its node", visible)
	}
	if after.ShortHelp != "" {
		t.Errorf("%q kept its departed plugin's text %q", visible, after.ShortHelp)
	}

	if static := adminCommandTrees(base)(); static != base {
		t.Error("the producer answered a copy of a YANG tree that holds no streaming-only path to remove, want the tree itself")
	}
}

// adminNode answers the node path names in tree, or nil when tree holds none.
func adminNode(tree *command.Node, path string) *command.Node {
	return command.FindNode(tree, strings.Fields(path))
}
