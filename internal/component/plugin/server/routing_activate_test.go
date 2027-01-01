// Design: docs/architecture/hub-architecture.md -- management-before-routing boot staging and distance-ordered staggered routing activation
// Design: docs/architecture/config/apply-ordering.md -- management and routing apply order
// Related: routing_activate.go -- Stage-1 validation, boot stage partition, distance-ordered staggered activation

package server

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/syncutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// routingFakeClock is a deterministic virtual clock for stagger tests. Each
// NewTimer(d) records d, advances virtual time by d, and fires immediately so
// tests run without wall-clock sleeps while proving exact start-to-start math.
type routingFakeClock struct {
	mu    sync.Mutex
	now   time.Time
	waits []time.Duration
}

func newRoutingFakeClock() *routingFakeClock {
	return &routingFakeClock{now: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)}
}

func (c *routingFakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *routingFakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func (c *routingFakeClock) Waits() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]time.Duration, len(c.waits))
	copy(out, c.waits)
	return out
}

func (c *routingFakeClock) Sleep(d time.Duration) {
	c.Advance(d)
}

func (c *routingFakeClock) After(d time.Duration) <-chan time.Time {
	return c.NewTimer(d).C()
}

func (c *routingFakeClock) AfterFunc(d time.Duration, f func()) clock.Timer {
	c.Advance(d)
	if f != nil {
		f()
	}
	return &routingFakeTimer{}
}

func (c *routingFakeClock) NewTimer(d time.Duration) clock.Timer {
	c.mu.Lock()
	c.waits = append(c.waits, d)
	c.now = c.now.Add(d)
	fired := c.now
	c.mu.Unlock()
	ch := make(chan time.Time, 1)
	ch <- fired
	return &routingFakeTimer{ch: ch}
}

func (c *routingFakeClock) NewTicker(d time.Duration) clock.Ticker {
	return &routingFakeTicker{ch: make(chan time.Time)}
}

type routingFakeTimer struct {
	ch chan time.Time
}

func (t *routingFakeTimer) Stop() bool               { return false }
func (t *routingFakeTimer) Reset(time.Duration) bool { return false }
func (t *routingFakeTimer) C() <-chan time.Time      { return t.ch }

type routingFakeTicker struct {
	ch chan time.Time
}

func (t *routingFakeTicker) Stop()               {}
func (t *routingFakeTicker) C() <-chan time.Time { return t.ch }

// publishTestRIBDistanceSchema ensures config.YANGSchema() carries rib/distance
// leaves (plus an optional custom-proto leaf for external-plugin tests) without
// requiring the ze_rib build tag. Restores process schema state in t.Cleanup.
func publishTestRIBDistanceSchema(t *testing.T, includeCustom bool) {
	t.Helper()
	t.Cleanup(config.ResetDeclaredSchemasForTest())

	schema, err := config.YANGSchema()
	require.NoError(t, err)
	if schema.LookupTokenPath([]string{"rib", "distance"}) == nil {
		extraLeaf := ""
		if includeCustom {
			extraLeaf = `
            leaf custom-proto {
                type uint8;
                default 42;
            }`
		}
		yangText := `module test-rib-distance-conf {
    namespace "urn:ze:test:rib-distance:conf";
    prefix testrib;

    container rib {
        container distance {
            leaf connected { type uint8; default 5; }
            leaf static    { type uint8; default 10; }
            leaf ebgp      { type uint8; default 20; }
            leaf rsvp-te   { type uint8; default 100; }
            leaf ospf      { type uint8; default 110; }
            leaf isis      { type uint8; default 115; }
            leaf ibgp      { type uint8; default 200; }` + extraLeaf + `
        }
    }
}`
		modules := stage1.DeclaredModules("test-rib-distance", []rpc.SchemaDecl{{
			Module:    "test-rib-distance-conf",
			Namespace: "urn:ze:test:rib-distance:conf",
			YANGText:  yangText,
		}})
		require.NoError(t, config.PublishExternalModules(modules))
		return
	}

	if includeCustom {
		augmentText := `module test-custom-distance-conf {
    namespace "urn:ze:test:custom-distance:conf";
    prefix testcustom;
    import ze-rib-conf { prefix rib; }

    augment "/rib:rib/rib:distance" {
        leaf custom-proto {
            type uint8;
            default 42;
        }
    }
}`
		modules := stage1.DeclaredModules("test-custom-distance", []rpc.SchemaDecl{{
			Module:    "test-custom-distance-conf",
			Namespace: "urn:ze:test:custom-distance:conf",
			YANGText:  augmentText,
		}})
		require.NoError(t, config.PublishExternalModules(modules))
	}
}

// newBootTestServer creates a Server backed by a real Coordinator and
// lifecycleTestSpawner, ready for StartWithContext and cleaned up on test end.
func newBootTestServer(t *testing.T, cfg *ServerConfig, tree map[string]any) (*Server, *lifecycleTestSpawner) {
	t.Helper()
	if cfg == nil {
		cfg = &ServerConfig{}
	}
	if cfg.ConfigNeedHolds == nil {
		cfg.ConfigNeedHolds = holdsForEmptyConfig
	}
	coord := plugin.NewCoordinator(tree)
	s, err := NewServer(cfg, coord)
	require.NoError(t, err)
	spawner := &lifecycleTestSpawner{ctx: context.Background()}
	s.SetProcessSpawner(spawner)

	t.Cleanup(func() {
		s.Stop()
		if pm := s.procManager.Load(); pm != nil {
			pm.Stop()
		}
		joinCtx, cancel := context.WithTimeout(context.Background(), lifecycleServerJoinBound)
		defer cancel()
		if err := syncutil.WaitGroupWait(joinCtx, &s.wg); err != nil {
			t.Errorf("server goroutine leaked past cleanup: %v", err)
		}
	})
	return s, spawner
}

func startBootTestServer(t *testing.T, s *Server, spawner *lifecycleTestSpawner) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	spawner.ctx = ctx
	require.NoError(t, s.StartWithContext(ctx))
	return s.WaitForStartupComplete(ctx)
}

func registerRoutingTestPlugin(reg *registry.Registration) error {
	if reg.RunEngine == nil {
		reg.RunEngine = func(net.Conn) int { return 0 }
	}
	if reg.CLIHandler == nil {
		reg.CLIHandler = func([]string) int { return 0 }
	}
	return registry.Register(*reg)
}

// TestStage1RoutingDistanceValidation verifies Stage-1 validation of
// RoutingDistanceKey and DeferRoutingActivate: syntax, YANG rib/distance leaf
// membership, fail-closed refusal of DeferRoutingActivate without a key, and
// the compiled dynamic ResolveKey exception (used by BGP).
func TestStage1RoutingDistanceValidation(t *testing.T) {
	publishTestRIBDistanceSchema(t, false)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:        "test-dynamic-bgp",
		Description: "compiled plugin with dynamic routing distance resolver",
		RoutingDistance: registry.RoutingDistanceDecl{
			ResolveKey: func(map[string]any) (string, error) { return "ebgp", nil },
		},
	}))
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:        "test-static-only",
		Description: "compiled plugin without ResolveKey",
	}))

	t.Run("valid static routing-distance-key accepted", func(t *testing.T) {
		err := stage1.ValidateRoutingDistanceDecl("ospf", &rpc.DeclareRegistrationInput{
			ProtocolVersion:      rpc.ProtocolVersion,
			RoutingDistanceKey:   "ospf",
			DeferRoutingActivate: true,
		}, stage1.ProgramAlone())
		require.NoError(t, err)
	})

	t.Run("non-routing plugin with empty declaration accepted", func(t *testing.T) {
		err := stage1.ValidateRoutingDistanceDecl("firewall", &rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
		}, stage1.ProgramAlone())
		require.NoError(t, err)
	})

	t.Run("invalid routing-distance-key syntax refused fail-closed with opererr", func(t *testing.T) {
		for _, badKey := range []string{"OSPF", "1bad", "bad_key", "-leading", strings.Repeat("a", 65)} {
			err := stage1.ValidateRoutingDistanceDecl("my-proto", &rpc.DeclareRegistrationInput{
				ProtocolVersion:      rpc.ProtocolVersion,
				RoutingDistanceKey:   badKey,
				DeferRoutingActivate: true,
			}, stage1.ProgramAlone())
			require.Error(t, err, "bad key %q must fail", badKey)
			oe, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "error for %q must be *opererr.Error, got %T", badKey, err)
			assert.Contains(t, oe.Error(), "my-proto")
			assert.Contains(t, oe.Error(), badKey)
			assert.NotEmpty(t, oe.Fix)
		}
	})

	t.Run("unknown rib/distance leaf refused fail-closed with opererr", func(t *testing.T) {
		err := stage1.ValidateRoutingDistanceDecl("acme-proto", &rpc.DeclareRegistrationInput{
			ProtocolVersion:      rpc.ProtocolVersion,
			RoutingDistanceKey:   "no-such-proto",
			DeferRoutingActivate: true,
		}, stage1.ProgramAlone())
		require.Error(t, err)
		oe, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T", err)
		assert.Contains(t, oe.Error(), "acme-proto")
		assert.Contains(t, oe.Error(), "no-such-proto")
		assert.Contains(t, oe.Why(), "ospf")
	})

	t.Run("defer-routing-activate without key refused for external plugin", func(t *testing.T) {
		err := stage1.ValidateRoutingDistanceDecl("ext-proto", &rpc.DeclareRegistrationInput{
			ProtocolVersion:      rpc.ProtocolVersion,
			DeferRoutingActivate: true,
		}, stage1.ProgramAlone())
		require.Error(t, err)
		oe, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T", err)
		assert.Contains(t, oe.Error(), "ext-proto")
		assert.NotEmpty(t, oe.Fix)
	})

	t.Run("defer-routing-activate without key refused for compiled plugin lacking ResolveKey", func(t *testing.T) {
		err := stage1.ValidateRoutingDistanceDecl("test-static-only", &rpc.DeclareRegistrationInput{
			ProtocolVersion:      rpc.ProtocolVersion,
			DeferRoutingActivate: true,
		}, stage1.Site{CompiledIn: true, CompiledIdentity: "test-static-only"})
		require.Error(t, err)
		_, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T", err)
	})

	t.Run("defer-routing-activate without key allowed for compiled plugin with ResolveKey", func(t *testing.T) {
		err := stage1.ValidateRoutingDistanceDecl("bgp-alias", &rpc.DeclareRegistrationInput{
			ProtocolVersion:      rpc.ProtocolVersion,
			DeferRoutingActivate: true,
		}, stage1.Site{CompiledIn: true, CompiledIdentity: "test-dynamic-bgp"})
		require.NoError(t, err)
	})
}

// TestBootStagePartitionExcludesFirewallAndRouting verifies partitionBootStages
// pulls ApplyStageInterface plugins plus their transitive prerequisites (such
// as sysctl and optional vpp when selected) into Stage 1, and strictly excludes
// firewall, routing protocols, and external plugins into Stage 3.
func TestBootStagePartitionExcludesFirewallAndRouting(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	for _, reg := range []registry.Registration{
		{Name: "sysctl", Description: "sysctl"},
		{Name: "vpp", Description: "vpp"},
		{
			Name:                 "interface",
			Description:          "interface",
			ApplyStage:           registry.ApplyStageInterface,
			Dependencies:         []string{"sysctl"},
			OptionalDependencies: []string{"vpp"},
		},
		{
			Name:        "firewall",
			Description: "firewall",
			StartAfter:  []string{"interface"},
		},
		{
			Name:            "ospf",
			Description:     "ospf",
			RoutingDistance: registry.RoutingDistanceDecl{Key: "ospf"},
		},
		{
			Name:            "bgp",
			Description:     "bgp",
			RoutingDistance: registry.RoutingDistanceDecl{Key: "ebgp"},
		},
	} {
		require.NoError(t, registerRoutingTestPlugin(&reg))
	}

	configPhase := []plugin.PluginConfig{
		{Name: "sysctl", Internal: true},
		{Name: "vpp", Internal: true},
		{Name: "interface", Internal: true},
		{Name: "firewall", Internal: true},
		{Name: "ospf", Internal: true},
		{Name: "bgp", Internal: true},
	}
	explicitPhase := []plugin.PluginConfig{
		{Name: "ext-router", Run: "/usr/bin/fake-router"},
	}

	stage1, stage3Config, stage3Explicit := partitionBootStages(configPhase, explicitPhase)
	assert.Equal(t, []string{"sysctl", "vpp", "interface"}, configNames(stage1),
		"Stage 1 must include ApplyStageInterface plugins and their transitive prerequisites")
	assert.Equal(t, []string{"firewall", "ospf", "bgp"}, configNames(stage3Config),
		"Stage 3 config phase must hold firewall and routing protocols")
	assert.Equal(t, []string{"ext-router"}, configNames(stage3Explicit),
		"Stage 3 explicit phase must hold external plugins")

	// When optional prerequisite vpp is not selected, Stage 1 contains only sysctl + interface.
	stage1NoVPP, stage3NoVPP, _ := partitionBootStages([]plugin.PluginConfig{
		{Name: "sysctl", Internal: true},
		{Name: "interface", Internal: true},
		{Name: "firewall", Internal: true},
		{Name: "ospf", Internal: true},
	}, nil)
	assert.Equal(t, []string{"sysctl", "interface"}, configNames(stage1NoVPP))
	assert.Equal(t, []string{"firewall", "ospf"}, configNames(stage3NoVPP))
}

// TestBootManagementBeforeRoutingAndDistanceStagger proves the full 3-stage
// boot timeline: Stage 1 interfaces complete -> Stage 2 OnManagementReady runs
// -> Stage 3 firewall + routing handshakes -> routing protocols activate in
// ascending (distance, name) order with 1s start-to-start stagger ->
// OnAllPluginsReady runs last. Also proves start-to-start clamping when a
// protocol's own activation takes >= stagger.
func TestBootManagementBeforeRoutingAndDistanceStagger(t *testing.T) {
	publishTestRIBDistanceSchema(t, false)

	t.Run("interfaces before management before firewall and distance-staggered routing", func(t *testing.T) {
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })

		var mu sync.Mutex
		var timeline []string
		var activateOrder []string
		record := func(ev string) {
			mu.Lock()
			timeline = append(timeline, ev)
			mu.Unlock()
		}

		registerSimple := func(name, root string, stage registry.ApplyStage) {
			require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
				Name:        name,
				Description: name,
				ApplyStage:  stage,
				ConfigRoots: []string{root},
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(name, conn)
					p.OnConfigure(func([]sdk.ConfigSection) error {
						record("configure:" + name)
						return nil
					})
					p.OnAllPluginsReady(func() error {
						record("post-startup:" + name)
						return nil
					})
					if err := p.Run(context.Background(), &sdk.Registration{WantsConfig: []string{root}}); err != nil {
						return 1
					}
					return 0
				},
			}))
		}

		registerRouting := func(name, root, distKey string, slowAdvance time.Duration, clk *routingFakeClock) {
			require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
				Name:            name,
				Description:     name,
				ConfigRoots:     []string{root},
				RoutingDistance: registry.RoutingDistanceDecl{Key: distKey},
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(name, conn)
					p.OnConfigure(func([]sdk.ConfigSection) error {
						record("configure:" + name)
						return nil
					})
					p.OnRoutingActivate(func(context.Context) error {
						if slowAdvance > 0 {
							clk.Advance(slowAdvance)
						}
						mu.Lock()
						timeline = append(timeline, "activate:"+name)
						activateOrder = append(activateOrder, name)
						mu.Unlock()
						return nil
					})
					p.OnAllPluginsReady(func() error {
						record("post-startup:" + name)
						return nil
					})
					if err := p.Run(context.Background(), &sdk.Registration{
						WantsConfig:        []string{root},
						RoutingDistanceKey: distKey,
					}); err != nil {
						return 1
					}
					return 0
				},
			}))
		}

		fakeClk := newRoutingFakeClock()
		registerSimple("test-iface", "interface", registry.ApplyStageInterface)
		registerSimple("test-firewall", "firewall", registry.ApplyStageDefault)
		// Deliberately register in reverse distance order (isis=115, ospf=110, static=10).
		registerRouting("test-isis", "isis", "isis", 0, fakeClk)
		registerRouting("test-ospf", "ospf", "ospf", 0, fakeClk)
		registerRouting("test-static", "static", "static", 0, fakeClk)

		tree := map[string]any{
			"interface": map[string]any{},
			"firewall":  map[string]any{},
			"isis":      map[string]any{},
			"ospf":      map[string]any{},
			"static":    map[string]any{},
		}
		s, spawner := newBootTestServer(t, &ServerConfig{
			ConfiguredPaths: []string{"interface", "firewall", "isis", "ospf", "static"},
		}, tree)
		s.SetClock(fakeClk)
		s.SetRoutingStagger(time.Second)
		s.SetOnManagementReady(func(context.Context) error {
			record("stage2:management")
			return nil
		})

		require.NoError(t, startBootTestServer(t, s, spawner))

		mu.Lock()
		gotTimeline := append([]string(nil), timeline...)
		gotOrder := append([]string(nil), activateOrder...)
		mu.Unlock()

		idx := func(ev string) int {
			for i, item := range gotTimeline {
				if item == ev {
					return i
				}
			}
			return -1
		}

		ifaceIdx := idx("configure:test-iface")
		mgmtIdx := idx("stage2:management")
		fwIdx := idx("configure:test-firewall")
		staticCfgIdx := idx("configure:test-static")
		ospfCfgIdx := idx("configure:test-ospf")
		isisCfgIdx := idx("configure:test-isis")
		staticActIdx := idx("activate:test-static")
		ospfActIdx := idx("activate:test-ospf")
		isisActIdx := idx("activate:test-isis")

		require.GreaterOrEqual(t, ifaceIdx, 0)
		require.Greater(t, mgmtIdx, ifaceIdx, "Stage 1 interface must configure before Stage 2 management")
		require.Greater(t, fwIdx, mgmtIdx, "Stage 2 management must complete before Stage 3 firewall")
		require.Greater(t, staticCfgIdx, mgmtIdx, "Stage 2 management must complete before Stage 3 routing")
		require.Greater(t, ospfCfgIdx, mgmtIdx, "Stage 2 management must complete before Stage 3 routing")
		require.Greater(t, isisCfgIdx, mgmtIdx, "Stage 2 management must complete before Stage 3 routing")

		assert.Equal(t, []string{"test-static", "test-ospf", "test-isis"}, gotOrder,
			"routing activation must follow ascending rib/distance (static=10, ospf=110, isis=115)")
		assert.Equal(t, []time.Duration{time.Second, time.Second}, fakeClk.Waits(),
			"start-to-start stagger must wait 1s between each pair of fast activations")
		assert.Less(t, staticActIdx, ospfActIdx)
		assert.Less(t, ospfActIdx, isisActIdx)

		for _, name := range []string{"test-iface", "test-firewall", "test-static", "test-ospf", "test-isis"} {
			if postIdx := idx("post-startup:" + name); postIdx >= 0 {
				assert.Greater(t, postIdx, isisActIdx,
					"post-startup for %s must run after all routing activations", name)
			}
		}
	})

	t.Run("slow protocol exceeding stagger triggers zero extra wait for next protocol", func(t *testing.T) {
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })

		fakeClk := newRoutingFakeClock()
		var order []string
		var mu sync.Mutex
		for _, tc := range []struct {
			name    string
			root    string
			key     string
			advance time.Duration
		}{
			{name: "slow-static", root: "static", key: "static", advance: 1500 * time.Millisecond},
			{name: "fast-ospf", root: "ospf", key: "ospf", advance: 200 * time.Millisecond},
			{name: "fast-isis", root: "isis", key: "isis", advance: 0},
		} {
			require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
				Name:            tc.name,
				Description:     tc.name,
				ConfigRoots:     []string{tc.root},
				RoutingDistance: registry.RoutingDistanceDecl{Key: tc.key},
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(tc.name, conn)
					p.OnRoutingActivate(func(context.Context) error {
						if tc.advance > 0 {
							fakeClk.Advance(tc.advance)
						}
						mu.Lock()
						order = append(order, tc.name)
						mu.Unlock()
						return nil
					})
					if err := p.Run(context.Background(), &sdk.Registration{
						WantsConfig:        []string{tc.root},
						RoutingDistanceKey: tc.key,
					}); err != nil {
						return 1
					}
					return 0
				},
			}))
		}

		tree := map[string]any{"static": map[string]any{}, "ospf": map[string]any{}, "isis": map[string]any{}}
		s, spawner := newBootTestServer(t, &ServerConfig{
			ConfiguredPaths: []string{"static", "ospf", "isis"},
		}, tree)
		s.SetClock(fakeClk)
		s.SetRoutingStagger(time.Second)

		require.NoError(t, startBootTestServer(t, s, spawner))
		assert.Equal(t, []string{"slow-static", "fast-ospf", "fast-isis"}, order)
		// slow-static took 1500ms (>= 1s) -> 0s wait before fast-ospf (no timer created);
		// fast-ospf took 200ms -> 800ms remaining wait before fast-isis!
		assert.Equal(t, []time.Duration{800 * time.Millisecond}, fakeClk.Waits(),
			"start-to-start stagger must subtract prior activation elapsed duration")
	})
}

// TestBootBGPDistanceEBGPvsIBGPOrder proves that a compiled BGP plugin using
// dynamic ResolveKey activates ahead of OSPF when eBGP peers exist (distance 20
// vs 110), after OSPF when only iBGP peers exist (distance 200 vs 110), and
// honors explicit rib/distance config overrides.
func TestBootBGPDistanceEBGPvsIBGPOrder(t *testing.T) {
	publishTestRIBDistanceSchema(t, false)

	resolveBGP := func(tree map[string]any) (string, error) {
		bgpSection, _ := tree["bgp"].(map[string]any)
		if ebgp, _ := bgpSection["has-ebgp"].(bool); ebgp {
			return "ebgp", nil
		}
		return "ibgp", nil
	}

	runCase := func(t *testing.T, tree map[string]any) []string {
		t.Helper()
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })

		var mu sync.Mutex
		var order []string
		record := func(name string) {
			mu.Lock()
			order = append(order, name)
			mu.Unlock()
		}

		require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
			Name:            "test-bgp",
			Description:     "dynamic eBGP/iBGP distance test plugin",
			ConfigRoots:     []string{"bgp"},
			RoutingDistance: registry.RoutingDistanceDecl{ResolveKey: resolveBGP},
			RunEngine: func(conn net.Conn) int {
				p := sdk.NewWithConn("test-bgp", conn)
				p.OnRoutingActivate(func(context.Context) error {
					record("test-bgp")
					return nil
				})
				if err := p.Run(context.Background(), &sdk.Registration{
					WantsConfig: []string{"bgp"},
				}); err != nil {
					return 1
				}
				return 0
			},
		}))
		require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
			Name:            "test-ospf",
			Description:     "OSPF distance test plugin",
			ConfigRoots:     []string{"ospf"},
			RoutingDistance: registry.RoutingDistanceDecl{Key: "ospf"},
			RunEngine: func(conn net.Conn) int {
				p := sdk.NewWithConn("test-ospf", conn)
				p.OnRoutingActivate(func(context.Context) error {
					record("test-ospf")
					return nil
				})
				if err := p.Run(context.Background(), &sdk.Registration{
					WantsConfig:        []string{"ospf"},
					RoutingDistanceKey: "ospf",
				}); err != nil {
					return 1
				}
				return 0
			},
		}))

		fakeClk := newRoutingFakeClock()
		s, spawner := newBootTestServer(t, &ServerConfig{
			ConfiguredPaths: []string{"bgp", "ospf"},
		}, tree)
		s.SetClock(fakeClk)
		s.SetRoutingStagger(time.Second)

		require.NoError(t, startBootTestServer(t, s, spawner))
		return order
	}

	t.Run("eBGP peer activates before OSPF (20 < 110)", func(t *testing.T) {
		order := runCase(t, map[string]any{
			"bgp":  map[string]any{"has-ebgp": true},
			"ospf": map[string]any{},
		})
		assert.Equal(t, []string{"test-bgp", "test-ospf"}, order)
	})

	t.Run("iBGP-only peers activate after OSPF (200 > 110)", func(t *testing.T) {
		order := runCase(t, map[string]any{
			"bgp":  map[string]any{"has-ebgp": false},
			"ospf": map[string]any{},
		})
		assert.Equal(t, []string{"test-ospf", "test-bgp"}, order)
	})

	t.Run("explicit rib/distance override flips order (ospf=15 < ebgp=25)", func(t *testing.T) {
		order := runCase(t, map[string]any{
			"bgp":  map[string]any{"has-ebgp": true},
			"ospf": map[string]any{},
			"rib": map[string]any{
				"distance": map[string]any{
					"ospf": "15",
					"ebgp": "25",
				},
			},
		})
		assert.Equal(t, []string{"test-ospf", "test-bgp"}, order)
	})
}

// TestBootRoutingActivateRefusalAbortsStartup proves that a refusal returned by
// any plugin's OnRoutingActivate (such as BGP filter-insertion refusal) aborts
// startup cleanly, surfaces through WaitForStartupComplete, prevents higher-
// distance routing protocols from activating, and skips post-startup fan-out.
func TestBootRoutingActivateRefusalAbortsStartup(t *testing.T) {
	publishTestRIBDistanceSchema(t, false)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const refusalText = "peer peer1: required filter insertion bgp-role:otc-ingress refused"
	var ospfActivated atomic.Bool
	var postStartupFired atomic.Bool

	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:            "test-bgp-refuse",
		Description:     "refusing routing plugin",
		ConfigRoots:     []string{"bgp"},
		RoutingDistance: registry.RoutingDistanceDecl{Key: "ebgp"},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn("test-bgp-refuse", conn)
			p.OnRoutingActivate(func(context.Context) error {
				return errors.New(refusalText)
			})
			p.OnAllPluginsReady(func() error { postStartupFired.Store(true); return nil })
			if err := p.Run(context.Background(), &sdk.Registration{
				WantsConfig:        []string{"bgp"},
				RoutingDistanceKey: "ebgp",
			}); err != nil {
				return 1
			}
			return 0
		},
	}))
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:            "test-ospf-later",
		Description:     "higher-distance routing plugin",
		ConfigRoots:     []string{"ospf"},
		RoutingDistance: registry.RoutingDistanceDecl{Key: "ospf"},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn("test-ospf-later", conn)
			p.OnRoutingActivate(func(context.Context) error {
				ospfActivated.Store(true)
				return nil
			})
			p.OnAllPluginsReady(func() error { postStartupFired.Store(true); return nil })
			if err := p.Run(context.Background(), &sdk.Registration{
				WantsConfig:        []string{"ospf"},
				RoutingDistanceKey: "ospf",
			}); err != nil {
				return 1
			}
			return 0
		},
	}))

	tree := map[string]any{"bgp": map[string]any{}, "ospf": map[string]any{}}
	s, spawner := newBootTestServer(t, &ServerConfig{
		ConfiguredPaths: []string{"bgp", "ospf"},
	}, tree)
	s.SetClock(newRoutingFakeClock())
	s.SetRoutingStagger(time.Second)

	err := startBootTestServer(t, s, spawner)
	require.Error(t, err)
	assert.Contains(t, err.Error(), refusalText)
	assert.False(t, ospfActivated.Load(), "higher-distance routing plugin must not activate after an earlier refusal")
	assert.False(t, postStartupFired.Load(), "post-startup fan-out must not fire after routing activation refusal")
}

// TestBootRoutingActivateThatNeverAnswersEndsTheStartup boots a routing plugin
// whose OnRoutingActivate never returns.
//
// VALIDATES: the startup ends at the limit of the activation, with an operator
// error that names the plugin.
// PREVENTS: a start that hangs for ever on one plugin, with every
// configuration change waiting for it.
func TestBootRoutingActivateThatNeverAnswersEndsTheStartup(t *testing.T) {
	publishTestRIBDistanceSchema(t, false)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "test-silent-activation"
	release := make(chan struct{})
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:            name,
		Description:     "routing plugin that never answers its activation",
		ConfigRoots:     []string{"ospf"},
		RoutingDistance: registry.RoutingDistanceDecl{Key: "ospf"},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			p.OnRoutingActivate(func(context.Context) error {
				<-release
				return nil
			})
			if err := p.Run(context.Background(), &sdk.Registration{
				WantsConfig:        []string{"ospf"},
				RoutingDistanceKey: "ospf",
			}); err != nil {
				return 1
			}
			return 0
		},
	}))
	s, spawner := newBootTestServer(t, &ServerConfig{
		ConfiguredPaths: []string{"ospf"},
	}, map[string]any{"ospf": map[string]any{}})
	// Registered after the server, so the plugin is free before the server's
	// own cleanup joins it.
	t.Cleanup(func() { close(release) })
	s.bootActivateLimit = 50 * time.Millisecond

	err := startBootTestServer(t, s, spawner)

	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "the startup must end with an operator error, got %v", err)
	require.Contains(t, refusal.Problem(), "routing plugin \""+name+"\" did not start its routing within 50ms")
}

// TestRestartedRoutingPluginActivatesImmediately verifies that a single
// mid-life routing plugin restart delivers SendRoutingActivate immediately
// after Stage 5 runtime-ready with zero stagger wait.
func TestRestartedRoutingPluginActivatesImmediately(t *testing.T) {
	publishTestRIBDistanceSchema(t, false)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	var activations atomic.Int64
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:            "test-ospf-restart",
		Description:     "restarting routing plugin",
		ConfigRoots:     []string{"ospf"},
		RoutingDistance: registry.RoutingDistanceDecl{Key: "ospf"},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn("test-ospf-restart", conn)
			p.OnRoutingActivate(func(context.Context) error {
				activations.Add(1)
				return nil
			})
			if err := p.Run(context.Background(), &sdk.Registration{
				WantsConfig:        []string{"ospf"},
				RoutingDistanceKey: "ospf",
			}); err != nil {
				return 1
			}
			return 0
		},
	}))

	tree := map[string]any{"ospf": map[string]any{}}
	s, spawner := newBootTestServer(t, &ServerConfig{
		ConfiguredPaths: []string{"ospf"},
	}, tree)
	fakeClk := newRoutingFakeClock()
	s.SetClock(fakeClk)
	s.SetRoutingStagger(10 * time.Second)

	require.NoError(t, startBootTestServer(t, s, spawner))
	require.Equal(t, int64(1), activations.Load(), "boot must activate routing plugin once")

	require.NoError(t, s.restartPlugin("test-ospf-restart"))
	assert.Equal(t, int64(2), activations.Load(), "restarted routing plugin must activate immediately after Stage 5")
	assert.Empty(t, fakeClk.Waits(), "single-plugin restart must incur zero stagger wait")
}

// TestReloadAutoLoadRoutingProtocolsStaggeredByDistance proves that a live
// reload adding multiple routing protocols runs ManagementApplyHook before
// activating the newly auto-loaded routing plugins, activates them in ascending
// (distance, name) order with start-to-start stagger, computes the outer
// timeout allowance, and rolls back management + auto-loaded plugins on failure.
func TestReloadAutoLoadRoutingProtocolsStaggeredByDistance(t *testing.T) {
	publishTestRIBDistanceSchema(t, false)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	var mu sync.Mutex
	var events []string
	record := func(ev string) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:        "interface",
		Description: "base interface plugin",
		ApplyStage:  registry.ApplyStageInterface,
		ConfigRoots: []string{"interface"},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn("interface", conn)
			p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
				record("apply:interface")
				return nil
			})
			p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
			p.OnConfigOperationApply(func(sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
				record("apply:interface")
				return &sdk.ConfigOperationApplyOutput{}, nil
			})
			p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
			p.OnConfigOperationRollback(func(sdk.ConfigOperationRollbackInput) error { return nil })
			if err := p.Run(context.Background(), &sdk.Registration{
				WantsConfig: []string{"interface"},
				ConfigOperations: []sdk.ConfigOperationDecl{{
					Root:       "interface",
					Decompose:  true,
					Operations: []sdk.ConfigOperationType{"configure-interfaces"},
				}},
			}); err != nil {
				return 1
			}
			return 0
		},
	}))

	var refuseISIS atomic.Bool
	for _, tc := range []struct {
		name string
		root string
		key  string
	}{
		{name: "test-isis-reload", root: "isis", key: "isis"},
		{name: "test-ospf-reload", root: "ospf", key: "ospf"},
	} {
		require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
			Name:            tc.name,
			Description:     tc.name,
			ConfigRoots:     []string{tc.root},
			RoutingDistance: registry.RoutingDistanceDecl{Key: tc.key},
			RunEngine: func(conn net.Conn) int {
				p := sdk.NewWithConn(tc.name, conn)
				p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
				p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
				p.OnRoutingActivate(func(context.Context) error {
					record("activate:" + tc.name)
					if tc.name == "test-isis-reload" && refuseISIS.Load() {
						return errors.New("isis activation refused")
					}
					return nil
				})
				if err := p.Run(context.Background(), &sdk.Registration{
					WantsConfig:        []string{tc.root},
					RoutingDistanceKey: tc.key,
				}); err != nil {
					return 1
				}
				return 0
			},
		}))
	}

	initialTree := map[string]any{"interface": map[string]any{"eth0": map[string]any{"mtu": "1500"}}}
	s, spawner := newBootTestServer(t, &ServerConfig{
		ConfiguredPaths: []string{"interface"},
	}, initialTree)
	fakeClk := newRoutingFakeClock()
	s.SetClock(fakeClk)
	s.SetRoutingStagger(time.Second)

	require.NoError(t, startBootTestServer(t, s, spawner))

	candidateTree := map[string]any{
		"interface": map[string]any{"eth0": map[string]any{"mtu": "9000"}},
		"isis":      map[string]any{"net": "49.0001.0000.0000.0001.00"},
		"ospf":      map[string]any{"router-id": "192.0.2.1"},
	}
	assert.Equal(t, time.Second, s.ReloadRoutingStaggerAllowance(candidateTree),
		"two routing protocols owe 1 * stagger allowance")
	assert.Equal(t, time.Duration(0), s.ReloadRoutingStaggerAllowance(map[string]any{"ospf": map[string]any{}}),
		"one routing protocol owes zero stagger allowance")

	t.Run("management hook runs before staggered distance-ordered activation", func(t *testing.T) {
		ctx := WithManagementApplyHook(context.Background(), func(context.Context) (func(context.Context) error, error) {
			record("hook:management")
			return func(context.Context) error {
				record("undo:management")
				return nil
			}, nil
		})
		reloadCtx, finish := s.DeferReloadAcceptance(ctx)
		require.NoError(t, s.ReloadConfig(reloadCtx, candidateTree))
		require.NoError(t, finish(true))

		mu.Lock()
		gotEvents := append([]string(nil), events...)
		mu.Unlock()
		assert.Equal(t, []string{
			"apply:interface",
			"hook:management",
			"activate:test-ospf-reload",
			"activate:test-isis-reload",
		}, gotEvents)
		assert.Equal(t, []time.Duration{time.Second}, fakeClk.Waits(),
			"newly auto-loaded routing protocols must stagger start-to-start by 1s")
	})

	t.Run("activation refusal rolls back newly auto-loaded plugins and management hook", func(t *testing.T) {
		// Remove ospf and isis first so the next reload auto-loads them again.
		removeCtx, finishRemove := s.DeferReloadAcceptance(context.Background())
		require.NoError(t, s.ReloadConfig(removeCtx, initialTree))
		require.NoError(t, finishRemove(true))

		mu.Lock()
		events = nil
		mu.Unlock()
		refuseISIS.Store(true)
		t.Cleanup(func() { refuseISIS.Store(false) })

		var undoRan atomic.Bool
		ctx := WithManagementApplyHook(context.Background(), func(context.Context) (func(context.Context) error, error) {
			record("hook:management")
			return func(context.Context) error {
				undoRan.Store(true)
				record("undo:management")
				return nil
			}, nil
		})
		reloadCtx, finish := s.DeferReloadAcceptance(ctx)
		err := s.ReloadConfig(reloadCtx, candidateTree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "isis activation refused")
		_ = finish(false)

		assert.True(t, undoRan.Load(), "management undo must run when newly auto-loaded routing activation fails")
		pm := s.procManager.Load()
		require.NotNil(t, pm)
		assert.Nil(t, pm.Get("test-ospf-reload"), "auto-loaded ospf must be stopped on activation failure")
		assert.Nil(t, pm.Get("test-isis-reload"), "auto-loaded isis must be stopped on activation failure")
	})
}

// TestExternalPluginRoutingDistanceActivation proves that a foreign external
// plugin declaring a YANG-augmented RoutingDistanceKey ("custom-proto",
// default 42) and DeferRoutingActivate at Stage 1 is accepted, activates ahead
// of OSPF (110) with start-to-start stagger at boot, and receives
// IsRouting=true / RoutingPriority=42 in live-reload buildTxInputs with zero
// hardcoded protocol names.
func TestExternalPluginRoutingDistanceActivation(t *testing.T) {
	publishTestRIBDistanceSchema(t, true)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	var mu sync.Mutex
	var activateOrder []string
	record := func(name string) {
		mu.Lock()
		activateOrder = append(activateOrder, name)
		mu.Unlock()
	}

	// Register compiled-in OSPF (distance 110) so we can verify external
	// custom-proto (distance 42) activates strictly before it.
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:            "test-ospf-ext",
		Description:     "OSPF alongside external routing plugin",
		ConfigRoots:     []string{"ospf"},
		RoutingDistance: registry.RoutingDistanceDecl{Key: "ospf"},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn("test-ospf-ext", conn)
			p.OnRoutingActivate(func(context.Context) error {
				record("test-ospf-ext")
				return nil
			})
			if err := p.Run(context.Background(), &sdk.Registration{
				WantsConfig:        []string{"ospf"},
				RoutingDistanceKey: "ospf",
			}); err != nil {
				return 1
			}
			return 0
		},
	}))

	tree := map[string]any{"ospf": map[string]any{}}
	s, spawner := newBootTestServer(t, &ServerConfig{
		ConfiguredPaths: []string{"ospf"},
	}, tree)
	fakeClk := newRoutingFakeClock()
	s.SetClock(fakeClk)
	s.SetRoutingStagger(time.Second)

	// Start the compiled-in OSPF plugin via a normal phase, and attach a
	// foreign external plugin (Internal: false, Run: "/usr/bin/fake-custom")
	// over net.Pipe() running the real SDK handshake.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	s.ctx = ctx
	spawner.ctx = ctx

	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: "test-ospf-ext", Internal: true, Encoder: plugin.EncodingJSON},
	}))

	pm := s.procManager.Load()
	require.NotNil(t, pm)
	extCfg := plugin.PluginConfig{
		Name:    "acme-custom-routing",
		Run:     "/usr/bin/fake-custom-proto",
		Encoder: plugin.EncodingJSON,
	}
	extProc, extPluginSide := heldPlugin(t, pm, extCfg)

	extDone := make(chan error, 1)
	go func() {
		p := sdk.NewWithConn(extCfg.Name, extPluginSide)
		p.OnRoutingActivate(func(context.Context) error {
			record(extCfg.Name)
			return nil
		})
		extDone <- p.Run(ctx, &sdk.Registration{
			WantsConfig:        []string{"rib"},
			RoutingDistanceKey: "custom-proto",
		})
	}()
	t.Cleanup(func() {
		_ = extPluginSide.Close()
		<-extDone //nolint:errcheck // The closed connection ends Run; a failed startup failed the stage assertion below.
	})

	s.runUnbarrieredStartupHandshake(ctx, extProc)
	require.Equal(t, plugin.StageRunning, extProc.Stage(),
		"external plugin with augmented rib/distance key must pass Stage-1 validation and reach StageRunning")
	require.NotNil(t, extProc.Registration())
	assert.Equal(t, "custom-proto", extProc.Registration().RoutingDistanceKey)
	assert.True(t, extProc.Registration().DeferRoutingActivate)

	// Keep the external plugin's RPC loop served while boot routing activation runs.
	s.wg.Go(func() { s.superviseProcess(extProc) })

	// Trigger boot completion -> activates custom-proto (42) before test-ospf-ext (110).
	s.signalStartupComplete()
	require.NoError(t, s.WaitForStartupComplete(ctx))

	mu.Lock()
	gotOrder := append([]string(nil), activateOrder...)
	mu.Unlock()
	assert.Equal(t, []string{"acme-custom-routing", "test-ospf-ext"}, gotOrder,
		"external plugin (distance 42) must activate before OSPF (distance 110)")
	assert.Equal(t, []time.Duration{time.Second}, fakeClk.Waits(),
		"external routing plugin must participate in start-to-start stagger")

	// Also prove buildTxInputs resolves the external plugin's routing priority
	// for live reload without any hardcoded protocol name.
	participants, _, _, err := buildTxInputs([]affectedPlugin{
		{proc: extProc},
		{proc: pm.Get("test-ospf-ext")},
	}, &config.ConfigDiff{}, tree, tree)
	require.NoError(t, err)
	require.Len(t, participants, 2)
	assert.True(t, participants[0].IsRouting)
	assert.Equal(t, 42, participants[0].RoutingPriority)
	assert.True(t, participants[1].IsRouting)
	assert.Equal(t, 110, participants[1].RoutingPriority)
}

// TestReloadMixedRunningAndAutoLoadedRoutingProtocolsOrderedUnified proves that
// a live reload simultaneously modifying a higher-distance running routing
// protocol (isis=115) and auto-loading lower-distance routing protocols
// (static=10, ospf=110) executes ManagementApplyHook first and then runs all
// routing protocols in ONE unified ascending (distance, name) sequence
// (static -> ospf -> isis) with ONE continuous start-to-start stagger.
func TestReloadMixedRunningAndAutoLoadedRoutingProtocolsOrderedUnified(t *testing.T) {
	publishTestRIBDistanceSchema(t, false)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	var mu sync.Mutex
	var events []string
	record := func(ev string) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	registerProto := func(name, root, distKey string) {
		require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
			Name:            name,
			Description:     name + " routing plugin",
			ConfigRoots:     []string{root},
			RoutingDistance: registry.RoutingDistanceDecl{Key: distKey},
			RunEngine: func(conn net.Conn) int {
				p := sdk.NewWithConn(name, conn)
				p.OnRoutingActivate(func(context.Context) error {
					record("activate:" + name)
					return nil
				})
				p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
				p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
					record("apply:" + name)
					return nil
				})
				if err := p.Run(context.Background(), &sdk.Registration{
					WantsConfig:        []string{root},
					RoutingDistanceKey: distKey,
				}); err != nil {
					return 1
				}
				return 0
			},
		}))
	}

	registerProto("test-isis", "isis", "isis")
	registerProto("test-ospf", "ospf", "ospf")
	registerProto("test-static", "static", "static")

	initialTree := map[string]any{
		"isis": map[string]any{"net": "49.0001.0000.0000.0001.00"},
	}
	s, spawner := newBootTestServer(t, &ServerConfig{
		ConfiguredPaths: []string{"isis"},
	}, initialTree)
	fakeClk := newRoutingFakeClock()
	s.SetClock(fakeClk)
	s.SetRoutingStagger(time.Second)

	require.NoError(t, startBootTestServer(t, s, spawner))

	// Clear boot events/waits before running the mixed live reload.
	mu.Lock()
	events = nil
	mu.Unlock()
	fakeClk.mu.Lock()
	fakeClk.waits = nil
	fakeClk.mu.Unlock()

	candidateTree := map[string]any{
		"isis":   map[string]any{"net": "49.0001.0000.0000.0002.00"},
		"ospf":   map[string]any{"router-id": "10.0.0.1"},
		"static": map[string]any{"route": map[string]any{}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ctx, finish := s.DeferReloadAcceptance(ctx)
	ctx = WithManagementApplyHook(ctx, func(context.Context) (func(context.Context) error, error) {
		record("mgmt-apply")
		return func(context.Context) error {
			record("mgmt-undo")
			return nil
		}, nil
	})
	require.NoError(t, s.ReloadConfig(ctx, candidateTree))
	require.NoError(t, finish(true))

	mu.Lock()
	gotEvents := append([]string(nil), events...)
	mu.Unlock()
	assert.Equal(t, []string{
		"mgmt-apply",
		"activate:test-static",
		"activate:test-ospf",
		"apply:test-isis",
	}, gotEvents, "running higher-distance routing plugin must wait behind auto-loaded lower-distance protocols in unified Phase 5b order")
	assert.Equal(t, []time.Duration{time.Second, time.Second}, fakeClk.Waits(),
		"mixed auto-loaded and running routing protocols must share one continuous 1s start-to-start stagger")
}

// TestReloadActivatesAutoLoadedRoutingProtocolThatDecomposes drives a live
// reload that adds one config root owned by a routing protocol and held by a
// second plugin too, the shape of `bgp { }` added to a running daemon. The
// protocol declares that it decomposes the root, and an in-process decomposer
// answers for it, as the bgp package registers one.
//
// VALIDATES: the started protocol receives its routing activation exactly once,
// after the other plugin of the root applied, and no apply of its own.
// PREVENTS: the protocol joining the transaction as a decomposing plugin and
// losing its activation, so the reload completes and no peer is ever dialed
// (test/reload/reload-add-bgp.ci).
func TestReloadActivatesAutoLoadedRoutingProtocolThatDecomposes(t *testing.T) {
	publishTestRIBDistanceSchema(t, false)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	savedOperations := transaction.SnapshotOperationRegistry()
	t.Cleanup(func() { transaction.RestoreOperationRegistry(savedOperations) })

	const (
		root      = "activate-decompose"
		protocol  = "test-activate-protocol"
		reader    = "test-activate-reader"
		operation = transaction.ConfigOperationType("add-neighbor")
	)

	var mu sync.Mutex
	var events []string
	record := func(ev string) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	var decomposed atomic.Int64
	require.NoError(t, transaction.RegisterOperationDecomposer(root, func(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
		decomposed.Add(1)
		return []transaction.ConfigOperation{{
			ID: "add-neighbor-edge", Root: req.Root, Owner: protocol, Type: operation, Verb: transaction.VerbCreate,
			Target:   transaction.ResourceRef{Kind: transaction.ResourcePeer, Peer: "edge"},
			Produces: []transaction.ResourceRef{{Kind: transaction.ResourcePeer, Peer: "edge"}},
		}}, nil
	}))

	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:            protocol,
		Description:     "routing protocol that decomposes its root",
		ConfigRoots:     []string{root},
		RoutingDistance: registry.RoutingDistanceDecl{Key: "ospf"},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(protocol, conn)
			p.OnRoutingActivate(func(context.Context) error {
				record("activate:" + protocol)
				return nil
			})
			p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
				record("apply:" + protocol)
				return nil
			})
			p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
			p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
				record("operation:" + input.Operation.ID)
				return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
			})
			p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
			if err := p.Run(context.Background(), &sdk.Registration{
				WantsConfig:        []string{root},
				RoutingDistanceKey: "ospf",
				ConfigOperations: []sdk.ConfigOperationDecl{{
					Root: root, Decompose: true, Operations: []sdk.ConfigOperationType{operation},
				}},
			}); err != nil {
				return 1
			}
			return 0
		},
	}))
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:        reader,
		Description: "second plugin holding the same root",
		ConfigRoots: []string{root},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(reader, conn)
			p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
				record("apply:" + reader)
				return nil
			})
			if err := p.Run(context.Background(), &sdk.Registration{WantsConfig: []string{root}}); err != nil {
				return 1
			}
			return 0
		},
	}))

	s, spawner := newBootTestServer(t, &ServerConfig{}, map[string]any{})
	s.SetClock(newRoutingFakeClock())
	require.NoError(t, startBootTestServer(t, s, spawner))

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ctx, finish := s.DeferReloadAcceptance(ctx)
	require.NoError(t, s.ReloadConfig(ctx, map[string]any{
		root: map[string]any{"neighbor": map[string]any{"edge": map[string]any{}}},
	}))
	require.NoError(t, finish(true))

	mu.Lock()
	got := append([]string(nil), events...)
	mu.Unlock()
	assert.Equal(t, []string{"apply:" + reader, "activate:" + protocol}, got)
	assert.Positive(t, decomposed.Load(), "the decomposer never answered, so the reload did not take the path under test")
}

// TestCompensateReloadRunsManagementUndoWhenRestoreReloadFailsEarly proves that
// even if restoreReload returns an error early (leaving undo.err non-nil),
// compensateReload still invokes pending.runManagementUndo so rejected
// candidate SSH credentials/access lists/ports never remain live.
func TestCompensateReloadRunsManagementUndoWhenRestoreReloadFailsEarly(t *testing.T) {
	s, err := NewServer(&ServerConfig{}, plugin.NewCoordinator(map[string]any{}))
	require.NoError(t, err)
	s.ctx = context.Background()

	var mgmtUndoCalls atomic.Int64
	ctx, _ := s.DeferReloadAcceptance(context.Background())
	pending, ok := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	require.True(t, ok)
	pending.setManagementUndo(func(context.Context) error {
		mgmtUndoCalls.Add(1)
		return nil
	})
	// Attach a compensation whose before/after trees are equal so restoreReload
	// reaches RestoreCreatedPeers, with a reactor stub that fails immediately.
	s.reactor = &failingRestorePeersCoordinator{
		Coordinator: plugin.NewCoordinator(map[string]any{}),
		err:         errors.New("injected restore failure"),
	}
	pending.compensation = &reloadCompensation{
		before: map[string]any{"system": map[string]any{"hostname": "old"}},
		after:  map[string]any{"system": map[string]any{"hostname": "old"}},
	}
	s.reload.setConfigOwner(pending)

	compErr := s.compensateReload(ctx)
	require.Error(t, compErr)
	var incomplete *transaction.IncompleteRollbackError
	assert.ErrorAs(t, compErr, &incomplete)
	assert.Equal(t, int64(1), mgmtUndoCalls.Load(),
		"compensateReload must still run management undo when restoreReload returns an early error")
}

type failingRestorePeersCoordinator struct {
	*plugin.Coordinator
	err error
}

func (f *failingRestorePeersCoordinator) RestoreCreatedPeers(map[string]any, map[netip.Addr]string) error {
	return f.err
}
