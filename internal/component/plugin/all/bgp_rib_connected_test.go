//go:build ze_bgp

package all

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestWrittenBGPRIBEndpointImpliesConnected asks the offline `| implied`
// producer about a config that writes the BGP RIB as a `bus` endpoint and
// holds no `connected { }` block, against the real registrations.
//
// VALIDATES: where the interface component has an OS backend, connected is
// listed as implied, with bgp-rib as its reason, although the operator wrote
// bgp-rib rather than leaving the `bgp` root to load it; bgp-rib itself, being
// written, is not listed. Elsewhere connected is not listed, because the RIB
// pulls nothing there.
// PREVENTS: the connected routes plugin running at start, pulled by a written
// bgp-rib endpoint, while `| implied` lists no dependency of an endpoint the
// operator wrote (plan/records/ruling-bgp-rib-loads-connected.md, requirement 4).
func TestWrittenBGPRIBEndpointImpliesConnected(t *testing.T) {
	const owner, provider = "bgp-rib", "connected"
	tree := config.NewTree()
	endpoint := config.NewTree()
	endpoint.Set("internal", owner)
	tree.GetOrCreateContainer("bus").AddListEntry("endpoint", owner, endpoint)

	var found *config.ImpliedEndpoint
	for _, ep := range pluginserver.EvaluateImpliedEndpoints(tree) {
		if ep.Name == owner {
			t.Fatalf("written endpoint %s listed as implied: %+v", owner, ep)
		}
		if ep.Name == provider {
			found = &ep
		}
	}
	if iface.DefaultBackendName() == "" {
		if found != nil {
			t.Fatalf("%s listed with no interface backend: %+v", provider, *found)
		}
		return
	}
	if found == nil {
		t.Fatalf("%s not listed as implied by a written %s endpoint", provider, owner)
	}
	if found.ImpliedBy != "optional dependency of "+owner {
		t.Fatalf("%s implied by %q, want %q", provider, found.ImpliedBy, "optional dependency of "+owner)
	}
}

// TestBGPRIBPullsConnectedWhereAnInterfaceBackendExists resolves the BGP RIB
// against its real registration in a full build.
//
// VALIDATES: a config that holds BGP and no `connected { }` block still loads
// the connected routes plugin, ordered before the BGP RIB, on every system
// whose interface component has an OS backend, so a next hop on a directly
// connected subnet resolves (RFC 4271 Section 9.1.2.1). Where the interface
// component has no backend the RIB pulls nothing, and a BGP config boots as
// before. A config that also writes the block resolves to one connected
// instance.
// PREVENTS: the BGP RIB selecting no best path for a next hop on a connected
// subnet because nothing published connected routes, the per-system
// declaration in bgp-rib drifting from the interface component's own default,
// and a written block starting a second connected plugin.
// METHOD: config.ConfigNeedHolds over the lowered tree, handed to
// registry.ResolveDependencies exactly as config.ExpandDependencies and boot
// auto-load hand it.
func TestBGPRIBPullsConnectedWhereAnInterfaceBackendExists(t *testing.T) {
	const owner, provider = "bgp-rib", "connected"
	for _, name := range []string{owner, provider} {
		if !registry.Has(name) {
			t.Fatalf("composition root did not register %s", name)
		}
	}

	bgpOnly := config.ConfigNeedHolds(map[string]any{"bgp": map[string]any{}})
	resolved, err := registry.ResolveDependencies([]string{owner}, nil, bgpOnly)
	if err != nil {
		t.Fatalf("ResolveDependencies: %v", err)
	}
	// The interface component declares which systems have a backend. The BGP
	// RIB restates it in a pair of build-constrained files, and this is the
	// comparison that keeps the two from drifting.
	wantPulled := iface.DefaultBackendName() != ""
	if got := slices.Contains(resolved, provider); got != wantPulled {
		t.Fatalf("%s pulled = %v, want %v (interface default backend %q): %v",
			provider, got, wantPulled, iface.DefaultBackendName(), resolved)
	}
	if !wantPulled {
		return
	}

	tiers, err := registry.TopologicalTiers(resolved, nil)
	if err != nil {
		t.Fatalf("TopologicalTiers: %v", err)
	}
	if tierIndex(tiers, provider) >= tierIndex(tiers, owner) {
		t.Fatalf("%s not ordered before %s: %v", provider, owner, tiers)
	}

	withBlock := config.ConfigNeedHolds(map[string]any{"bgp": map[string]any{}, provider: map[string]any{}})
	both, err := registry.ResolveDependencies([]string{provider, owner}, nil, withBlock)
	if err != nil {
		t.Fatalf("ResolveDependencies with a written block: %v", err)
	}
	instances := 0
	for _, name := range both {
		if name == provider {
			instances++
		}
	}
	if instances != 1 {
		t.Fatalf("%s resolved %d times with a written block, want 1: %v", provider, instances, both)
	}
}

// recordingSpawner records every config the daemon's startup asks it to start,
// in every phase, and starts none. It accepts each phase that does not hold the
// plugin named refuse, so the interface stage that starts first passes, and it
// refuses the phase that does, so the startup ends there. pm holds no process,
// because none was started. refuse and pm MUST be set before the server starts.
type recordingSpawner struct {
	refuse  string
	pm      *process.ProcessManager
	mu      sync.Mutex
	spawned []plugin.PluginConfig
}

func (r *recordingSpawner) SpawnMore(configs []plugin.PluginConfig) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.spawned = append(r.spawned, configs...)
	for i := range configs {
		if configs[i].CompiledIdentity() == r.refuse {
			return errRecordedOnly
		}
	}
	return nil
}

func (r *recordingSpawner) SealProcessAdmission() func() { return func() {} }

func (r *recordingSpawner) GetProcessManager() any { return r.pm }

var errRecordedOnly = errors.New("recording spawner: the configs were recorded, none was started")

// TestWrittenConnectedBlockStartsOneConnectedProcess runs the daemon's plugin
// startup over a config that holds `bgp { }` and a written `connected { }`
// block, against the real registrations, and records what it hands the
// process spawner.
//
// VALIDATES: the config-path phase asks for exactly one connected process, so
// the block and bgp-rib's optional dependency on Linux, both reaching the
// same plugin, start it once (plan/records/ruling-bgp-rib-loads-connected.md,
// requirement 3). The test above proves the resolution answers one name; this
// one proves the startup that builds the process configs from it does too.
// PREVENTS: a second connected process, which would publish every connected
// route into the Loc-RIB twice and race the first one on its bus topics.
// METHOD: pluginserver.NewServer with a spawner that records every phase and
// refuses the one that holds connected, so no plugin starts and the startup
// error is the spawner's.
func TestWrittenConnectedBlockStartsOneConnectedProcess(t *testing.T) {
	const provider = "connected"
	tree := map[string]any{"bgp": map[string]any{}, provider: map[string]any{}}
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		ConfiguredPaths: []string{"bgp", provider},
		ConfigNeedHolds: config.ConfigNeedHolds(tree),
	}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	spawner := &recordingSpawner{refuse: provider, pm: process.NewProcessManager(nil)}
	srv.SetProcessSpawner(spawner)
	if err := srv.StartWithContext(context.Background()); err != nil {
		t.Fatalf("StartWithContext: %v", err)
	}
	t.Cleanup(srv.Stop)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.WaitForStartupComplete(ctx); !errors.Is(err, errRecordedOnly) {
		t.Fatalf("startup ended with %v, want the recording spawner's refusal", err)
	}

	spawner.mu.Lock()
	defer spawner.mu.Unlock()
	instances := 0
	for _, cfg := range spawner.spawned {
		if cfg.CompiledIdentity() == provider {
			instances++
		}
	}
	if instances != 1 {
		t.Fatalf("startup asked for %d %s processes, want 1: %+v", instances, provider, spawner.spawned)
	}
}
