// Related: inject_v3.go -- debugInjectV3, the command these tests give
// Related: lsdb/injected.go -- the record of injected LSAs
// Related: inject_link_scope_test.go -- eachOSPFVersion and linkScopeRouter
//
// VALIDATES: an injected LSA stays in the database, with the contents the operator gave, through
// every pass that originates Ze's own LSAs, until the operator withdraws it, its link is removed
// or the Router ID changes. After that Ze originates and flushes the LSA under that key as it does any other.
// PREVENTS: an OSPFv3 origination pass that flushes an injected LSA a second later as a stale one
// of its own, or replaces it, and a record that outlives the injection.
package ospf

import (
	"encoding/hex"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

// craftedBody is the body the tests inject. No Ze origination builds it.
const craftedBody = "0001000401020304"

// injectionOf is one LSA the operator can inject: the command arguments and the LSDB key.
type injectionOf struct {
	name string
	args []string
	typ  types.LSType
}

// v3Injections name an LS type of each flooding scope. Each area and AS type is one that an
// origination pass sweeps, so without the record the pass flushes the LSA.
func v3Injections() []injectionOf {
	return []injectionOf{
		{"link scope", []string{"type", "0ffa"}, linkScopeLSType},
		{"area scope, swept by the router's own pass", []string{"type", "2009"}, types.LSType(ospfv3types.LSTypeIntraAreaPrefix)},
		{"area scope, swept by the summary pass", []string{"type", "2003"}, types.LSType(ospfv3types.LSTypeInterAreaPrefix)},
		{"AS scope, swept by the router's own pass", []string{"type", "c00c"}, types.LSType(ospfv3types.LSTypeRouterInformationAS)},
		{"AS scope, swept by the external pass", []string{"type", "4005"}, types.LSType(ospfv3types.LSTypeASExternal)},
	}
}

func v2Injections() []injectionOf {
	return []injectionOf{
		{"link scope", []string{"scope", "link"}, types.LSTypeOpaqueLink},
		{"area scope", []string{"scope", "area"}, types.LSTypeOpaqueArea},
		{"AS scope", []string{"scope", "as"}, types.LSTypeOpaqueAS},
	}
}

// injections are the LSAs the operator can inject on this router.
func (r *linkScopeRouter) injections() []injectionOf {
	if r.set == nil {
		return v2Injections()
	}
	return v3Injections()
}

// inject gives the router the inject command of in for LSA id, with the crafted body.
func (in injectionOf) inject(t *testing.T, r *linkScopeRouter, id uint32) {
	t.Helper()
	r.args = in.args
	installed, err := r.run(id, "hex", craftedBody)
	require.NoError(t, err)
	require.True(t, installed, "%s: LSA %d was not injected", in.name, id)
}

// withdraw gives the router the withdrawal of LSA id, and answers whether it withdrew one.
func (in injectionOf) withdraw(t *testing.T, r *linkScopeRouter, id uint32) bool {
	t.Helper()
	r.args = in.args
	withdrawn, err := r.run(id, "withdraw")
	require.NoError(t, err)
	return withdrawn
}

// body answers the body of LSA id in the database of eth0, of the backbone or of the AS, in
// hexadecimal digits, and "" when the database holds none or has flushed it.
func (in injectionOf) body(r *linkScopeRouter, id uint32) string {
	key := r.keyOf(id)
	key.Type = in.typ
	lsa, ok := r.eng.lsdb.LookupLSA(types.BackboneArea, key)
	if in.typ.LinkLocal() {
		lsa, ok = r.eng.lsdb.LookupLinkLSA("eth0", key)
	}
	if !ok {
		return ""
	}
	if lsa.Header.Age.IsMaxAge() {
		return ""
	}
	return hex.EncodeToString(lsa.RawBytes[types.LSAHeaderLen:])
}

// enroll makes eth0 an interface the origination passes read, and starts it, so that a
// link-scope injection chooses it. The LSDB does not pace an origination.
func (r *linkScopeRouter) enroll(t *testing.T) {
	t.Helper()
	r.eng.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
	r.up(t, "eth0")
	r.eng.mu.Lock()
	defer r.eng.mu.Unlock()
	r.eng.running["eth0"] = interfaceConfig{
		Name: "eth0", AreaID: types.BackboneArea, Enabled: true, NetworkType: types.NetworkPointToPoint,
	}
}

// originate runs the passes that originate and flush Ze's own LSAs. The first is the one the
// maintenance worker runs every second. An SPF run starts the second, and the withdrawal of a
// redistributed prefix the third.
func (r *linkScopeRouter) originate(t *testing.T) {
	t.Helper()
	r.eng.originateSelfLSAs()
	if r.set == nil {
		return
	}
	r.eng.v6OriginateSummaries(ospfspf.SummaryInput{Root: r.eng.cfg.RouterID})
	r.eng.nssaMu.Lock()
	defer r.eng.nssaMu.Unlock()
	_, err := r.eng.v6WithdrawExternal(netip.MustParsePrefix("2001:db8::/64"))
	require.NoError(t, err)
}

// onOSPFv3 runs test on the OSPFv3 router of eachOSPFVersion.
func onOSPFv3(t *testing.T, test func(t *testing.T, r *linkScopeRouter)) {
	t.Helper()
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		if r.set == nil {
			t.Skip("OSPFv2 injects opaque LSAs of a Private-Use type only, and no OSPFv2 pass touches one")
		}
		test(t, r)
	})
}

// TestInjectedLSAStaysUntilItIsWithdrawn covers every flooding scope of both versions. OSPFv2
// has no pass that sweeps an opaque LSA, so its cases pass without the record too.
func TestInjectedLSAStaysUntilItIsWithdrawn(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		for _, in := range r.injections() {
			t.Run(in.name, func(t *testing.T) {
				in.inject(t, r, 7)
				for range 3 {
					r.originate(t)
					require.Equal(t, craftedBody, in.body(r, 7), "a pass touched the injected LSA")
				}
				assert.Equal(t, 1, r.metrics.get(r.gauge), r.gauge)

				assert.True(t, in.withdraw(t, r, 7), "the withdrawal found no LSA")
				r.originate(t)
				assert.Empty(t, in.body(r, 7))
				assert.Zero(t, r.metrics.get(r.gauge), r.gauge)
			})
		}
	})
}

// TestPassFlushesAStaleLSABesideAnInjectedOne proves the passes still withdraw what Ze itself
// no longer originates.
func TestPassFlushesAStaleLSABesideAnInjectedOne(t *testing.T) {
	onOSPFv3(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		for _, in := range v3Injections() {
			t.Run(in.name, func(t *testing.T) {
				require.True(t, r.originateOwn(t, in, 8))
				in.inject(t, r, 7)
				require.Equal(t, craftedBody, in.body(r, 8), "Ze holds no LSA to flush")

				r.originate(t)
				assert.Empty(t, in.body(r, 8), "a stale LSA of Ze's own stays")
				assert.Equal(t, craftedBody, in.body(r, 7))
			})
		}
	})
}

// originateOwn originates LSA id as Ze does its own, and answers whether the LSDB took it.
func (r *linkScopeRouter) originateOwn(t *testing.T, in injectionOf, id uint32) bool {
	t.Helper()
	body, err := hex.DecodeString(craftedBody)
	require.NoError(t, err)
	key := r.keyOf(id)
	key.Type = in.typ
	enc := func(seq types.LSSequenceNumber, purge bool) packet.LSA {
		return v6SelfLSA(ospfv3packet.LSA{
			Header: v6OriginHeader(ospfv3types.LSType(in.typ), ospfv3types.LinkStateID(key.LinkStateID), key.AdvertisingRouter, seq, purge),
			Body:   body,
		})
	}
	if in.typ.LinkLocal() {
		_, ok := r.eng.lsdb.OriginateLinkSelf("eth0", types.BackboneArea, key, body, enc)
		return ok
	}
	_, ok := r.eng.lsdb.OriginateSelf(types.BackboneArea, key, body, enc)
	return ok
}

// TestWithdrawnInjectionGivesTheKeyBack injects over the Router-LSA the pass originates.
func TestWithdrawnInjectionGivesTheKeyBack(t *testing.T) {
	routerLSA := injectionOf{"Router-LSA", []string{"type", "2001"}, types.LSType(ospfv3types.LSTypeRouter)}
	for _, tc := range []struct {
		name string
		// originates says whether Ze still originates a Router-LSA at the withdrawal.
		originates bool
	}{
		{"Ze originates the LSA again", true},
		{"Ze originates it no longer", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			onOSPFv3(t, func(t *testing.T, r *linkScopeRouter) {
				r.enroll(t)
				r.originate(t)
				own := routerLSA.body(r, 0)
				require.NotEmpty(t, own, "the pass originated no Router-LSA")
				require.NotEqual(t, craftedBody, own)

				routerLSA.inject(t, r, 0)
				if !tc.originates {
					r.eng.mu.Lock()
					delete(r.eng.running, "eth0")
					r.eng.mu.Unlock()
					own = ""
				}
				r.originate(t)
				require.Equal(t, craftedBody, routerLSA.body(r, 0), "a pass touched the injected LSA")

				assert.True(t, routerLSA.withdraw(t, r, 0))
				r.originate(t)
				assert.Equal(t, own, routerLSA.body(r, 0))
			})
		})
	}
}

// TestLinkRemovalEndsAnInjection removes the link through the step a reload takes. Ze then
// originates an LSA under the key of the injected one, and flushes it when it is stale.
func TestLinkRemovalEndsAnInjection(t *testing.T) {
	onOSPFv3(t, func(t *testing.T, r *linkScopeRouter) {
		link := v3Injections()[0]
		r.enroll(t)
		link.inject(t, r, 7)

		r.eng.mu.Lock()
		r.eng.stopInterfaceLocked("eth0")
		r.eng.mu.Unlock()
		require.Empty(t, link.body(r, 7))

		require.True(t, r.originateOwn(t, link, 7), "the removed link still holds the key")
		r.originate(t)
		assert.Empty(t, link.body(r, 7), "a stale LSA of Ze's own stays")
	})
}

// TestWithdrawalRefusesAnLSANobodyInjected withdraws an LSA of Ze's own.
func TestWithdrawalRefusesAnLSANobodyInjected(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		own, show := v2Injections()[1], cmdShowDatabase
		id := uint32(8)
		if r.set == nil {
			body, err := hex.DecodeString(craftedBody)
			require.NoError(t, err)
			_, ok := r.eng.lsdb.OriginateOpaque(ospflsdb.OpaqueOriginateInput{
				Router: r.eng.cfg.RouterID, OpaqueType: debugPrivateOpaqueType, OpaqueID: id,
				Scope: own.typ, Area: types.BackboneArea, Options: types.OptionO, Body: body,
			})
			require.True(t, ok)
		} else {
			own, show, id = injectionOf{"Router-LSA", []string{"type", "2001"}, types.LSType(ospfv3types.LSTypeRouter)}, cmdShowIPv6Database, 0
			r.originate(t)
		}
		before := own.body(r, id)
		require.NotEmpty(t, before, "Ze originated no LSA")

		r.args = own.args
		_, err := r.run(id, "withdraw")
		require.ErrorContains(t, err, "no such LSA was injected")
		assert.ErrorContains(t, err, show)
		assert.Equal(t, before, own.body(r, id), "the withdrawal reached an LSA of Ze's own")
		assert.Zero(t, r.metrics.get(r.gauge), r.gauge)
	})
}

// TestGraceLSAIsNotInjectable proves the refusal leaves the key to Ze's graceful restart.
func TestGraceLSAIsNotInjectable(t *testing.T) {
	onOSPFv3(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		// 800b is the type under which the database keeps a Grace-LSA. As an LS Type from the
		// operator it would take the same key.
		for _, lsType := range []string{"0x000b", "800b"} {
			r.args = []string{"type", lsType}
			_, err := r.run(1, "hex", craftedBody)
			require.ErrorContains(t, err, "a Grace-LSA (LS Type 0x000b) cannot be injected", lsType)
			assert.Empty(t, r.eng.lsdb.LinkLSAs("eth0"), lsType)
			assert.Zero(t, r.metrics.get(r.gauge), r.gauge)
		}
	})
}

// TestInjectionOnALinkRemovedMeanwhile removes eth0 after the command chose it and before the
// database holds the LSA. The removal releases nothing then, because nothing is there yet.
func TestInjectionOnALinkRemovedMeanwhile(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		r.eng.lsdb.SetInjectedObserver(func(key types.LSAKey, delta float64) {
			r.eng.countInjectedLSA(key, delta)
			if delta > 0 {
				r.eng.mu.Lock()
				defer r.eng.mu.Unlock()
				delete(r.eng.interfaces, "eth0")
			}
		})
		_, err := r.run(7, "hex", craftedBody)
		require.ErrorContains(t, err, "no OSPF interface is up for a link-scope injection")
		assert.Empty(t, r.linksHolding(7), "the database keeps an LSA of a link that is gone")
		assert.Zero(t, r.metrics.get(r.gauge), r.gauge)
	})
}

// TestInjectedGaugeCountsTheRecord takes the gauge through each event that changes the record
// and is no withdrawal.
func TestInjectedGaugeCountsTheRecord(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		for i, in := range r.injections() {
			in.inject(t, r, 7)
			assert.Equal(t, i+1, r.metrics.get(r.gauge), "%s: injected", in.name)
			again, err := r.run(7, "hex", "00010004aabbccdd")
			require.NoError(t, err)
			require.True(t, again)
			assert.Equal(t, i+1, r.metrics.get(r.gauge), "%s: injected again with another body", in.name)
		}
		total := len(r.injections())

		r.eng.mu.Lock()
		r.eng.stopInterfaceLocked("eth0")
		r.eng.mu.Unlock()
		assert.Equal(t, total-1, r.metrics.get(r.gauge), "the link of one LSA was removed")

		r.eng.shutdown()
		assert.Zero(t, r.metrics.get(r.gauge), "the engine stopped")
	})
}

// TestRouterIDChangeFlushesTheLSAsOfTheOldOne changes the Router ID through the reload path.
//
// RFC 2328 Appendix C.1: "Before restarting in order to change its Router ID, the router should
// flush its self-originated LSAs from the routing domain (see Section 14.1), or they will persist
// for up to MaxAge minutes."
func TestRouterIDChangeFlushesTheLSAsOfTheOldOne(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		r.originate(t)
		old, renamed := r.eng.cfg.RouterID, types.RouterID{10, 0, 0, 9}
		// own is an LSA Ze itself originates: the Router-LSA on OSPFv3, an external one on OSPFv2,
		// where no interface of this router has an IPv4 address.
		own := v6RouterKey(old)
		if r.set == nil {
			_, _, err := r.eng.lsdb.OriginateExternal(old, [4]byte{192, 0, 2, 0}, [4]byte{255, 255, 255, 0}, 0, false, 10, [4]byte{}, 0)
			require.NoError(t, err)
			own = types.LSAKey{Type: types.LSTypeASExternal, LinkStateID: types.LinkStateID{192, 0, 2, 0}, AdvertisingRouter: old}
		}
		live := func(key types.LSAKey) bool {
			h, ok := r.eng.lsdb.Lookup(types.BackboneArea, key)
			return ok && !h.Age.IsMaxAge()
		}
		require.True(t, live(own), "Ze originated no LSA")
		for _, in := range r.injections() {
			in.inject(t, r, 7)
		}

		reloaded := r.eng.cfg
		reloaded.RouterID = renamed
		reloaded.Areas = []areaConfig{{AreaID: types.BackboneArea, AreaType: types.AreaTypeNormal}}
		reloaded.Interfaces = []interfaceConfig{r.eng.running["eth0"]}
		r.eng.reconcile(reloaded)

		requireNothingOfTheOldOne := func(step string) {
			t.Helper()
			assert.False(t, live(own), "%s: an LSA of Ze's own stays", step)
			for _, in := range r.injections() {
				assert.Empty(t, in.body(r, 7), "%s: %s stays", step, in.name)
			}
		}
		requireNothingOfTheOldOne("after the reload")
		assert.Zero(t, r.metrics.get(r.gauge), r.gauge)

		r.eng.lsdb.RefreshSelf(time.Now().Add(2 * time.Duration(types.LSRefreshTime) * time.Second))
		requireNothingOfTheOldOne("after the refresh")

		if r.set == nil {
			return
		}
		assert.True(t, live(v6RouterKey(renamed)), "Ze originates nothing under the new Router ID")
		// A pass that read the configuration before the reload can end after it.
		r.eng.v6OriginateSelf(old, false, false)
		requireNothingOfTheOldOne("after a late pass")
	})
}
