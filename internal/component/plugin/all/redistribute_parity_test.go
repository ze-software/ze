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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
