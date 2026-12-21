// VALIDATES: a link-scope injection goes out on the first configured interface, in name order,
// that is up, and a withdrawal flushes the LSA on every link this router originates it on. Both
// commands do the same: `debug ip ospf inject opaque` and `debug ipv6 ospf inject lsa`.
// PREVENTS: an LSA put on a link that is down, passive or a loopback, where no neighbor hears
// it, and a withdrawal that looks on another link than the injection used and flushes nothing.
package ospf

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ospfiface "github.com/ze-software/ze/internal/plugins/ospf/iface"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// linkScopeLSType is the OSPFv3 LS Type these tests inject: link-local scope (S2/S1 bits 00)
// and a function code no RFC defines, so no Ze code but the injection originates it.
const linkScopeLSType = 0x0ffa

// linkScopeRouter is one router of one OSPF version, driven by its inject command.
type linkScopeRouter struct {
	eng     *engine
	set     *v6EngineSet
	command string
	args    []string
	gauge   string
	metrics *countingRegistry
	keyOf   func(id uint32) types.LSAKey
}

// eachOSPFVersion runs test on a router of each OSPF version. Both configure eth0, eth1 and
// eth3, given here out of name order, and run none of them yet.
func eachOSPFVersion(t *testing.T, test func(t *testing.T, r *linkScopeRouter)) {
	t.Helper()
	const header = `{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}}`
	cfg, err := parseOSPFConfig(ospfSec(header+`,"interfaces":{"interface":{`+
		`"eth3":{"area":"0"},"eth1":{"area":"0"},"eth0":{"area":"0"}}}}}`), nil)
	require.NoError(t, err)

	t.Run("OSPFv2", func(t *testing.T) {
		injectEnabled(t)
		eng, router := newRedistEngine(t, header+`}}`)
		eng.cfg.Interfaces = cfg.Interfaces
		test(t, &linkScopeRouter{
			eng: eng, command: cmdDebugInjectOpaque, args: []string{"scope", "link"},
			gauge: "ze_ospf_debug_injected_lsas", metrics: withDebugMetrics(t),
			keyOf: func(id uint32) types.LSAKey {
				return types.LSAKey{Type: types.LSTypeOpaqueLink, LinkStateID: packet.OpaqueLinkStateID(debugPrivateOpaqueType, id), AdvertisingRouter: router}
			},
		})
	})
	t.Run("OSPFv3", func(t *testing.T) {
		injectEnabled(t)
		router := types.RouterID{10, 0, 0, 1}
		eng := newV6DecodeEngine(t, router)
		eng.installInstanceEncoders(eng.cfg.InstanceID) // a configured engine sends OSPFv3 packets
		t.Cleanup(eng.shutdown)
		eng.cfg.Interfaces = cfg.Interfaces
		test(t, &linkScopeRouter{
			eng: eng, set: &v6EngineSet{engines: map[addressFamily]*engine{afIPv6Unicast: eng}},
			command: cmdDebugInjectLSA, args: []string{"type", strconv.FormatUint(linkScopeLSType, 16)},
			gauge: "ze_ospfv3_debug_injected_lsas", metrics: withDebugMetrics(t),
			keyOf: func(id uint32) types.LSAKey {
				return types.LSAKey{Type: types.LSType(linkScopeLSType), LinkStateID: types.LinkStateID(lsidBytes(id)), AdvertisingRouter: router}
			},
		})
	})
}

// start gives the engine a started runtime for an interface, as startInterfaceLocked does when
// a link comes up. With no Hello and no dead interval the runtime starts no timer.
func (r *linkScopeRouter) start(t *testing.T, cfg ospfiface.Config) {
	t.Helper()
	cfg.RouterID = r.eng.cfg.RouterID
	if cfg.NetworkType == "" {
		cfg.NetworkType = types.NetworkPointToPoint
	}
	runtime := ospfiface.New(cfg, nil, ospfiface.NopMetrics())
	runtime.Start()
	t.Cleanup(runtime.Stop)
	r.eng.mu.Lock()
	defer r.eng.mu.Unlock()
	r.eng.interfaces[cfg.Name] = runtime
}

func (r *linkScopeRouter) up(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		r.start(t, ospfiface.Config{Name: name})
	}
}

// down takes eth0 down through the step onInterfaceDown takes, and proves what makes the
// case real: the stopped runtime is still in the map the injection chooses from.
func (r *linkScopeRouter) down(t *testing.T) {
	t.Helper()
	const name = "eth0"
	r.eng.mu.Lock()
	defer r.eng.mu.Unlock()
	r.eng.markInterfaceDownLocked(name)
	require.Contains(t, r.eng.interfaces, name, "a link-down dropped the runtime")
	require.Equal(t, ospfiface.StateDown, r.eng.interfaces[name].State())
}

// run gives the inject command with id and words to the plugin's command dispatch, and answers
// the installed field.
func (r *linkScopeRouter) run(id uint32, words ...string) (bool, error) {
	args := slices.Concat(r.args, []string{"id", strconv.FormatUint(uint64(id), 10)}, words)
	_, answer, err := executeOSPFCommand(r.eng, nil, r.set, r.command, args, nil)
	if err != nil {
		return false, err
	}
	switch res := answer.(type) {
	case injectResult:
		return res.Installed, nil
	case v3InjectResult:
		return res.Installed, nil
	}
	return false, assert.AnError
}

func (r *linkScopeRouter) inject(t *testing.T, id uint32) {
	t.Helper()
	installed, err := r.run(id, "hex", "00010004c0000201")
	require.NoError(t, err)
	require.True(t, installed, "LSA %d was not injected", id)
}

// linksHolding names the links whose database holds LSA id and has not flushed it.
func (r *linkScopeRouter) linksHolding(id uint32) []string {
	links := []string{}
	for _, name := range []string{"a-virtual-link", "eth0", "eth1", "eth3"} {
		if held, ok := r.eng.lsdb.LookupLink(name, r.keyOf(id)); ok && !held.Age.IsMaxAge() {
			links = append(links, name)
		}
	}
	return links
}

// TestLinkScopeInjectionUsesTheFirstRunningInterface injects several LSAs, because one choice
// read from an unordered map can be the right one by chance.
func TestLinkScopeInjectionUsesTheFirstRunningInterface(t *testing.T) {
	for _, tc := range []struct {
		name  string
		links func(t *testing.T, r *linkScopeRouter)
		want  string
	}{
		{"every link is up", func(t *testing.T, r *linkScopeRouter) {
			r.up(t, "eth3", "eth1", "eth0")
		}, "eth0"},
		{"the first link is down", func(t *testing.T, r *linkScopeRouter) {
			r.up(t, "eth3", "eth1", "eth0")
			r.down(t)
		}, "eth1"},
		{"the first link is passive", func(t *testing.T, r *linkScopeRouter) {
			r.start(t, ospfiface.Config{Name: "eth0", Passive: true})
			r.up(t, "eth3", "eth1")
		}, "eth1"},
		{"the first link is a loopback", func(t *testing.T, r *linkScopeRouter) {
			r.start(t, ospfiface.Config{Name: "eth0", NetworkType: types.NetworkLoopback})
			r.up(t, "eth3", "eth1")
		}, "eth1"},
		{"a virtual link is up", func(t *testing.T, r *linkScopeRouter) {
			r.up(t, "a-virtual-link", "eth3")
		}, "eth3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
				tc.links(t, r)
				for id := range uint32(5) {
					r.inject(t, id+1)
					assert.Equal(t, []string{tc.want}, r.linksHolding(id+1), "LSA %d", id+1)
				}
			})
		})
	}
}

// TestLinkScopeInjectionNeedsARunningInterface proves the command says why it injected nothing.
func TestLinkScopeInjectionNeedsARunningInterface(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.up(t, "eth0")
		r.down(t)
		_, err := r.run(1, "hex", "00010004c0000201")
		require.ErrorContains(t, err, "no OSPF interface is up for a link-scope injection")
		assert.Empty(t, r.linksHolding(1))
	})
}

// TestLinkScopeWithdrawalFindsTheLink withdraws after the choice of the injection has changed.
func TestLinkScopeWithdrawalFindsTheLink(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps func(t *testing.T, r *linkScopeRouter)
		held  []string
	}{
		{"an earlier link came back", func(t *testing.T, r *linkScopeRouter) {
			r.up(t, "eth0", "eth1")
			r.down(t)
			r.inject(t, 7)
			r.up(t, "eth0")
		}, []string{"eth1"}},
		{"the link of the LSA went down", func(t *testing.T, r *linkScopeRouter) {
			r.up(t, "eth0", "eth1")
			r.inject(t, 7)
			r.down(t)
		}, []string{"eth0"}},
		{"no link is up", func(t *testing.T, r *linkScopeRouter) {
			r.up(t, "eth0")
			r.inject(t, 7)
			r.down(t)
		}, []string{"eth0"}},
		{"two links hold it", func(t *testing.T, r *linkScopeRouter) {
			r.up(t, "eth0", "eth1")
			r.down(t)
			r.inject(t, 7)
			r.up(t, "eth0")
			r.inject(t, 7)
		}, []string{"eth0", "eth1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
				tc.steps(t, r)
				require.Equal(t, tc.held, r.linksHolding(7))
				require.Equal(t, len(tc.held), r.metrics.get(r.gauge))

				_, err := r.run(8, "withdraw")
				require.ErrorContains(t, err, "no such LSA was injected")
				assert.Equal(t, tc.held, r.linksHolding(7), "the withdrawal of LSA 8 reached LSA 7")

				withdrawn, err := r.run(7, "withdraw")
				require.NoError(t, err)
				assert.True(t, withdrawn, "the withdrawal found no LSA")
				assert.Empty(t, r.linksHolding(7))
				assert.Zero(t, r.metrics.get(r.gauge), r.gauge)
			})
		})
	}
}

// TestLinkScopeInjectionNamesTheAreaOfItsLink puts eth0 in area 0.0.0.1 and reads the area from
// the packets that leave there: the one of the injection, and the one of the refresh, which takes
// the area the database recorded for the link.
func TestLinkScopeInjectionNamesTheAreaOfItsLink(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		area := types.AreaID{0, 0, 0, 1}
		r.enroll(t)
		r.eng.mu.Lock()
		r.eng.cfg.Interfaces = slices.Clone(r.eng.cfg.Interfaces)
		require.Equal(t, "eth0", r.eng.cfg.Interfaces[0].Name)
		r.eng.cfg.Interfaces[0].AreaID = area
		enrolled := r.eng.running["eth0"]
		enrolled.AreaID = area
		r.eng.running["eth0"] = enrolled
		r.eng.mu.Unlock()
		r.neighborFull(t)

		sent := r.capture()
		r.inject(t, 7)
		require.Equal(t, 1, r.eng.lsdb.RefreshSelf(time.Now().Add(time.Duration(types.LSRefreshTime)*time.Second)))

		updates := sent.all()
		require.Len(t, updates, 2, "the injection and its refresh")
		for _, lsa := range updates {
			assert.Equal(t, r.keyOf(7), lsa.key)
			assert.Equal(t, area, lsa.area)
		}
	})
}
