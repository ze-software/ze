// VALIDATES: every registered redistribute PRODUCER protocol also has a
// registered config SOURCE (so `import <name>` resolves), and the sources for
// plugins that historically registered only when their engine ran
// (connected/kernel/l2tp/static) are now registered at init() — visible to
// `ze config validate`, which imports plugins but never starts engines. This
// test runs in the all package, which blank-imports the full plugin set, so the
// registries are complete WITHOUT any engine running.
// PREVENTS: a producer shipped without its config source (the static-source
// bug), and regression to run-time-only source registration that `ze config
// validate` cannot see.
package all

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/redistevents"
)

func TestEveryRedistributeProducerHasSource(t *testing.T) {
	producers := redistevents.Producers()
	require.NotEmpty(t, producers, "expected redistribute producers registered via all.go imports")

	// protocol -> has a registered config source
	hasSource := map[string]bool{}
	for _, name := range configredist.SourceNames() {
		if src, ok := configredist.LookupSource(name); ok {
			hasSource[src.Protocol] = true
		}
	}

	for _, id := range producers {
		proto := redistevents.ProtocolName(id)
		require.NotEmptyf(t, proto, "producer id %d has no protocol name", id)
		assert.Truef(t, hasSource[proto],
			"redistribute producer %q has no registered config source; `import %s` would be rejected", proto, proto)
	}
}

func TestRunTimePluginsRegisterSourceAtInit(t *testing.T) {
	// These plugins historically registered their source only when their engine
	// ran (runConnectedPlugin / runKernelPlugin / l2tp Subsystem.Start), leaving
	// them invisible to `ze config validate`. They must now register at init();
	// no engine is started in this test, so import alone must suffice.
	for _, name := range []string{"connected", "kernel", "l2tp", "static"} {
		_, ok := configredist.LookupSource(name)
		assert.Truef(t, ok, "redistribute source %q not registered at init; `import %s` would fail config validate", name, name)
	}
}

// TestInstanceRouteSourcesAreThoseThatStateThem compares the registered sources that
// state InstanceRoutes with the producers that give the routes of a network instance,
// and asks the config door about a rule of the instance red for each source.
//
// VALIDATES: spec-vrf-4a AC-36, spec-vrf-4g, spec-vrf-4f -- every source that
// declares InstanceRoutes (`connected`, `static`, `isis`, `ospf`) is accepted inside
// a named instance, and every other source this binary registers is refused there.
// PREVENTS: a source that states instance routes and offers none, whose rule a commit
// then accepts and which moves no route, and the reverse, a rule that would work refused.
//
// MUTATION: remove InstanceRoutes from the source of static or of connected, or set it
// in the source of as112, and it is red.
func TestInstanceRouteSourcesAreThoseThatStateThem(t *testing.T) {
	// A source joins this list with the test that it offers the routes of an instance:
	// TestBGPProducerEmitsInstanceTables, TestConnectedEmitsInstanceTables,
	// TestKernelImporterNamesInstanceTable, TestStaticInstanceRouteUsesItsLocRIB,
	// TestISISInstanceRedistributionIsolation, and TestOSPFInstanceRedistributionIsolation.
	proved := []string{"bgp", "connected", "ebgp", "ibgp", "isis", "kernel", "ospf", "static"}

	names := configredist.SourceNames()
	require.Contains(t, names, "as112", "a source with no route in an instance")
	var stated []string
	for _, name := range names {
		source, ok := configredist.LookupSource(name)
		require.True(t, ok, name)
		if source.InstanceRoutes {
			stated = append(stated, name)
		}

		destination := config.NewTree()
		destination.AddListEntry("import", name, config.NewTree())
		red := config.NewTree()
		red.Set("table", "1001")
		red.GetOrCreateContainer("redistribute").AddListEntry("destination", "bgp", destination)
		tree := config.NewTree()
		tree.GetOrCreateContainer("network").AddListEntry("instance", "red", red)

		// Every rule is refused for its destination, which has no block in red. The
		// refusal of the source is the one judged here.
		err := config.RefuseRedistributeRules(tree)
		require.Error(t, err, name)
		refusal := "the source " + name + " has no route in the table of a network instance"
		if slices.Contains(proved, name) {
			assert.NotContains(t, err.Error(), refusal)
			continue
		}
		assert.Contains(t, err.Error(), refusal)
	}
	assert.ElementsMatch(t, proved, stated)
}

// TestEveryRedistributeProducerHasMainTableTest compares the registered producers
// with the list of those that a test proves to state the main table.
//
// VALIDATES: AC-102 -- every producer has a test that its routes state table 254.
// PREVENTS: a new producer that states no table. The orchestrator drops its
// routes, so nothing it announces is ever redistributed.
//
// MUTATION: remove one line of the list, or rename one of the tests it names, and
// it is red.
func TestEveryRedistributeProducerHasMainTableTest(t *testing.T) {
	proved := map[string]struct{ dir, test string }{
		"as112":      {"internal/plugins/as112", "TestAS112StatesMainTable"},
		"bgp":        {"internal/component/bgp/redistribute", "TestBGPProducerStatesMainTable"},
		"connected":  {"internal/plugins/connected", "TestConnectedStatesMainTable"},
		"fakeredist": {"internal/test/plugins/fakeredist", "TestFakeredistStatesMainTable"},
		"ipsec":      {"internal/component/ike/engine", "TestChildSARoutesStateMainTable"},
		"isis":       {"internal/plugins/isis/redistribute", "TestISISStatesMainTable"},
		"kernel":     {"internal/plugins/kernel", "TestKernelStatesMainTable"},
		"l2tp":       {"internal/component/l2tp", "TestSubscriberRouteEventsKeepAccessAndLifetimeApart"},
		"ospf":       {"internal/plugins/ospf/redistribute", "TestOSPFStatesMainTable"},
		"pppoe":      {"internal/component/l2tp", "TestSubscriberRouteEventsKeepAccessAndLifetimeApart"},
		"static":     {"internal/plugins/static", "TestStaticStatesMainTable"},
	}
	for _, id := range redistevents.Producers() {
		name := redistevents.ProtocolName(id)
		proof, listed := proved[name]
		if !assert.Truef(t, listed, "no test proves that producer %q states a routing table; write one, and add it to this list", name) {
			continue
		}
		assert.Truef(t, declaresTest(t, proof.dir, proof.test), "%s has no %s, so nothing proves that producer %q states a routing table", proof.dir, proof.test, name)
	}
}

// declaresTest reports whether a test file of dir, a path from the root of the
// repository, declares the test.
func declaresTest(t *testing.T, dir, test string) bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "..", filepath.FromSlash(dir), "*_test.go"))
	require.NoError(t, err)
	for _, file := range files {
		text, err := os.ReadFile(file) //nolint:gosec // a test file of this repository
		require.NoError(t, err)
		if bytes.Contains(text, []byte("\nfunc "+test+"(t *testing.T)")) {
			return true
		}
	}
	return false
}
