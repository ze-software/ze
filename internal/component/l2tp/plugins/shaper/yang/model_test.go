// Design: docs/architecture/config/yang-config-design.md -- separate config and command schemas.
// Related: ze-l2tp-shaper-conf.yang -- persistent shaping settings.
// Related: ../register.go -- the runtime transaction declaration.
// Related: ze-l2tp-shaper-cmd.yang -- the hidden runtime transaction node.

package yang_test

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	l2tpshaper "github.com/ze-software/ze/internal/component/l2tp/plugins/shaper"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// rateCommandPath is the shaper's hidden runtime transaction command.
const rateCommandPath = "request l2tp shaper rate"

// TestShaperRateCommandStaysOutsideConfiguration loads the registered models
// through the real configuration builder and checks the real plugin declaration
// and the command node of the registered models. Persistent shaping remains
// configurable under policy shaper and transport references, while the runtime
// operation retains its transaction argument and hidden status, both read from
// its node, outside configuration navigation.
func TestShaperRateCommandStaysOutsideConfiguration(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatal(err)
	}
	schema, err := config.SchemaOf(resolved)
	if err != nil {
		t.Fatal(err)
	}
	policy, ok := schema.Get("policy").(*config.ContainerNode)
	if !ok {
		t.Fatal("registered model lost the policy configuration container")
	}
	shaperList, ok := policy.Get("shaper").(*config.ListNode)
	if !ok {
		t.Fatal("registered model lost the policy shaper list")
	}
	for _, leaf := range []string{"mode", "download-rate", "upload-rate"} {
		if shaperList.Get(leaf) == nil {
			t.Errorf("policy shaper configuration lost %s", leaf)
		}
	}
	l2tp, ok := schema.Get("l2tp").(*config.ContainerNode)
	if !ok {
		t.Fatal("registered model lost the L2TP configuration container")
	}
	if _, ok := l2tp.Get("shaper").(*config.LeafNode); !ok {
		t.Error("registered model lost the l2tp shaper reference leaf")
	}
	pppoe, ok := schema.Get("pppoe").(*config.ContainerNode)
	if !ok {
		t.Fatal("registered model lost the PPPoE configuration container")
	}
	if _, ok := pppoe.Get("shaper").(*config.LeafNode); !ok {
		t.Error("registered model lost the pppoe shaper reference leaf")
	}
	pppoeIface, ok := pppoe.Get("interface").(*config.ListNode)
	if !ok {
		t.Fatal("registered model lost the pppoe interface list")
	}
	if _, ok := pppoeIface.Get("shaper").(*config.LeafNode); !ok {
		t.Error("registered model lost the pppoe interface shaper reference leaf")
	}
	if schema.Get("request") != nil {
		t.Error("runtime request operation leaked into the configuration schema")
	}
	registered := registry.Lookup(l2tpshaper.Name)
	if registered == nil {
		t.Fatal("registered model lost the real shaper plugin declaration")
	}
	found := false
	for _, declaration := range registered.Commands {
		if declaration.Name != rateCommandPath {
			continue
		}
		if found {
			t.Fatal("rate transaction command is declared more than once")
		}
		found = true
	}
	if !found {
		t.Fatal("plugin declaration lost request l2tp shaper rate")
	}

	// The argument and the hidden flag are the node's: its leaves and its
	// ze:hidden in ze-l2tp-shaper-cmd.yang are their only declaration.
	tree := configyang.BuildCommandTree(resolved)
	path := strings.Fields(rateCommandPath)
	node := command.FindNode(tree, path)
	if node == nil {
		t.Fatal("registered command tree lost the request l2tp shaper rate node")
	}
	wantUsage := rateCommandPath + " transaction <transaction>"
	if usage := command.UsageLine(command.Usage(path, node)); usage != wantUsage {
		t.Errorf("rate command usage = %q, want %q", usage, wantUsage)
	}
	hidden := command.HiddenAtPath(tree, path)
	if !hidden {
		t.Error("internal rate transaction command is no longer hidden")
	}
	listed, err := command.ListedOnDaemonSurfaces(command.CommandRegistration{
		Path: rateCommandPath, Kind: command.KindPlugin, Hidden: hidden,
	})
	if err != nil {
		t.Fatal(err)
	}
	if listed {
		t.Error("internal rate transaction command is offered on a daemon surface")
	}
}
