// Design: docs/architecture/config/yang-config-design.md -- separate configuration and runtime commands.
// Related: ../session_transaction.go -- the subscriber transaction declaration.
// Related: ze-cos-cmd.yang -- the hidden subscriber transaction node.

//go:build ze_l2tp

package yang_test

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/plugins/cos"
)

// sessionCommandPath is the hidden subscriber transaction command of the
// class-of-service plugin.
const sessionCommandPath = "request class-of-service session"

// TestCoSSessionCommandStaysOutsideConfiguration loads the real configuration
// schema, plugin declaration and command node. Profiles remain configurable,
// while the subscriber transaction retains its argument and hidden status,
// both read from its node, outside the configuration navigation tree.
func TestCoSSessionCommandStaysOutsideConfiguration(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatal(err)
	}
	schema, err := config.SchemaOf(resolved)
	if err != nil {
		t.Fatal(err)
	}
	profiles, ok := schema.Get("class-of-service").(*config.ContainerNode)
	if !ok {
		t.Fatal("registered model lost the class-of-service configuration")
	}
	if profiles.Get("ieee-802.1p") == nil {
		t.Error("persistent class-of-service configuration lost its profile list")
	}
	if schema.Get("request") != nil {
		t.Error("runtime request operation leaked into the configuration schema")
	}
	registered := registry.Lookup(cos.Name)
	if registered == nil {
		t.Fatal("registered model lost the real class-of-service plugin declaration")
	}
	found := false
	for _, declaration := range registered.Commands {
		if declaration.Name != sessionCommandPath {
			continue
		}
		if found {
			t.Fatal("subscriber class-of-service transaction is declared more than once")
		}
		found = true
	}
	if !found {
		t.Fatal("plugin declaration lost request class-of-service session")
	}

	// The argument and the hidden flag are the node's: its leaves and its
	// ze:hidden in ze-cos-cmd.yang are their only declaration.
	tree := configyang.BuildCommandTree(resolved)
	path := strings.Fields(sessionCommandPath)
	node := command.FindNode(tree, path)
	if node == nil {
		t.Fatal("registered command tree lost the request class-of-service session node")
	}
	wantUsage := sessionCommandPath + " transaction <transaction>"
	if usage := command.UsageLine(command.Usage(path, node)); usage != wantUsage {
		t.Errorf("session command usage = %q, want %q", usage, wantUsage)
	}
	hidden := command.HiddenAtPath(tree, path)
	if !hidden {
		t.Error("internal subscriber transaction command is no longer hidden")
	}
	listed, err := command.ListedOnDaemonSurfaces(command.CommandRegistration{
		Path: sessionCommandPath, Kind: command.KindPlugin, Hidden: hidden,
	})
	if err != nil {
		t.Fatal(err)
	}
	if listed {
		t.Error("internal subscriber transaction command is offered on a daemon surface")
	}
}
