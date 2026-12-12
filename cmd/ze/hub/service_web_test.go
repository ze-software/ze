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
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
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

// TestAdminTreeFillsPluginHelpFromTheRegistry checks the web admin console's
// tree producer against a live plugin registry, in the state every daemon
// holds: each plugin command is the path of a ze:command node, so the YANG
// tree holds its node whether or not its plugin runs. The console offers the
// node before the plugin registers and after it goes away. While the plugin is
// registered, the help it declared fills the node's empty summary on the tree
// answered for the next request, the text of a hidden command is not read,
// and the shared YANG tree is never written.
//
// VALIDATES: adminCommandTrees reads the registry per request only for the
// help a node does not declare (command.OverlayCommandPaths of
// VisibleCommandEntries), and adds no node.
// PREVENTS: a plugin command's Stage 1 summary missing from the console when
// its node declares no ze:help, a departed plugin's text staying on the
// console, and a request writing the shared tree.
func TestAdminTreeFillsPluginHelpFromTheRegistry(t *testing.T) {
	const visible = "show zz-admin-fixture visible"
	const hidden = "show zz-admin-fixture hidden"
	base := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", Children: map[string]*command.Node{
			"version": {Name: "version", WireMethod: "ze-system:version"},
			"zz-admin-fixture": {Name: "zz-admin-fixture", Children: map[string]*command.Node{
				"visible": {Name: "visible", WireMethod: "ze-zz-admin-fixture:visible"},
				"hidden":  {Name: "hidden", Hidden: true, WireMethod: "ze-zz-admin-fixture:hidden"},
			}},
		}},
	}}
	d := pluginserver.NewDispatcher()
	trees := adminCommandTrees(base, func() []command.CommandEntry { return d.Registry().VisibleCommandEntries() })

	before := adminNode(trees(), visible)
	if before == nil {
		t.Fatalf("the console does not offer %q before its plugin registered, though the YANG tree holds its node", visible)
	}
	if before.ShortHelp != "" {
		t.Fatalf("%q carries help %q before any plugin declared it", visible, before.ShortHelp)
	}
	fixture := process.NewProcess(plugin.PluginConfig{Name: "zz-admin-fixture"})
	for _, res := range d.Registry().Register(fixture, []pluginserver.CommandDef{
		{Name: visible, ShortHelp: "A fixture command whose node declares no summary."},
		{Name: hidden, ShortHelp: "A hidden fixture command.", Hidden: true},
	}) {
		if !res.OK {
			t.Fatalf("fixture command %q: %s", res.Name, res.Error)
		}
	}

	tree := trees()
	if got := adminNode(tree, visible).ShortHelp; got != "A fixture command whose node declares no summary." {
		t.Errorf("%q help = %q, want the summary its plugin declared", visible, got)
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

	d.Registry().Unregister(fixture, []string{visible, hidden})
	after := adminNode(trees(), visible)
	if after == nil {
		t.Fatalf("%q left the console when its plugin went away, though the YANG tree holds its node", visible)
	}
	if after.ShortHelp != "" {
		t.Errorf("%q kept its departed plugin's text %q", visible, after.ShortHelp)
	}

	if static := adminCommandTrees(base, nil)(); static != base {
		t.Error("with no plugin registry the producer did not answer the YANG tree itself")
	}
}

// adminNode answers the node path names in tree, or nil when tree holds none.
func adminNode(tree *command.Node, path string) *command.Node {
	return command.FindNode(tree, strings.Fields(path))
}
